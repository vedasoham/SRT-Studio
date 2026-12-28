package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"

	"srtstudio/internal/core"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/usage"
)

// termUI shows the steps of opening a server and asks what only the person can answer.
type termUI struct {
	route string // RouteDirect or RouteVPN from -office or -away; "" asks
}

func (termUI) Step(step sshx.Step, status, detail string) {
	label := fmt.Sprintf("%-9s", step)
	switch status {
	case "start":
		con.printf("%s %s %s\n", con.dim("→"), label, detail)
	case "ok":
		con.printf("%s %s %s\n", con.good("✓"), label, detail)
	case "skip":
		con.printf("%s %s %s\n", con.dim("·"), label, con.dim(detail))
	case "fail":
		con.printf("%s %s %s\n", con.bad("✗"), label, detail)
	}
}

func (termUI) Ask(q string, echo bool) (string, error) {
	q = strings.TrimSpace(q)
	if !strings.HasSuffix(q, ":") && !strings.HasSuffix(q, "?") {
		q += ":"
	}
	q = "  " + strings.ReplaceAll(q, "\n", "\n  ") + " "
	if echo {
		return con.line(q)
	}
	return con.secret(q)
}

func (termUI) TrustNewKey(host, typ, fp string) (bool, error) {
	con.printf("  %s The host key of %s is new to this computer:\n      %s %s\n", con.warn("!"), host, typ, con.bold(fp))
	con.printf("  %s\n", con.dim("If you can, compare it with the one the server's admin gives you."))
	return con.yes("  Trust it and save it to known_hosts?", false)
}

func (termUI) ConfirmSwitch(vpnName, current, wanted string) (bool, error) {
	con.printf("  %s %s is up with %s's login; this server uses %s's.\n", con.warn("!"), vpnName, current, wanted)
	con.printf("  %s\n", con.dim("Switching ends the other login: its sessions through this VPN will drop."))
	return con.yes("  Switch the VPN to this server's login?", false)
}

func (u termUI) ChooseRoute(server, vpnName, last string) (bool, error) {
	if u.route != "" {
		return u.route == servers.RouteVPN, nil
	}
	def := "o"
	if last == servers.RouteVPN {
		def = "a"
	}
	con.printf("  %s %s is reached straight from the office, or through %s when you're away.\n", con.warn("?"), server, vpnName)
	for {
		a, err := con.lineOr("  Office or away? "+con.dim("(o: office, no VPN · a: away, through the VPN)"), def)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(a)) {
		case "o", "office":
			return false, nil
		case "a", "away", "v", "vpn":
			return true, nil
		}
		con.printf("  %s\n", con.warn("Type o for office or a for away."))
	}
}

// routeNote says when -office or -away (route) doesn't apply to srv: it doesn't ask.
func routeNote(srv servers.Server, route string) string {
	given := "-office"
	if route == servers.RouteVPN {
		given = "-away"
	}
	switch srv.RouteKind() {
	case servers.RouteVPN:
		return fmt.Sprintf("%s always goes through its VPN: %s doesn't change that.", srv.Name, given)
	case servers.RouteDirect:
		return fmt.Sprintf("%s has no VPN: %s doesn't change that.", srv.Name, given)
	}
	return ""
}

// activity marks used minutes as bytes go by.
type activity struct {
	w io.Writer
	u *usage.Session
}

func (a activity) Write(p []byte) (int, error) {
	a.u.Activity()
	return a.w.Write(p)
}

func cmdConnect(s *core.Session, name, route string) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return &userError{"srt needs a terminal to open a server.", "Run it in a terminal window, not through a pipe."}
	}
	if route != "" {
		if it, err := s.Book.Find(name); err == nil {
			if note := routeNote(it.Value, route); note != "" {
				con.printf("%s %s\n", con.warn("!"), note)
			}
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	conn, err := s.Connect(ctx, name, termUI{route: route})
	cancel()
	// the vault isn't needed any more: wipe its key while the session runs
	s.Lock()
	if err != nil {
		var se *sshx.StepError
		if errors.As(err, &se) {
			return &userError{"", se.Hint} // the step line already said what failed
		}
		return notFound(err)
	}
	srv := conn.Server.Value
	cols, rows, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		cols, rows = 80, 24
	}
	termName := os.Getenv("TERM")
	if termName == "" || termName == "dumb" {
		termName = "xterm-256color"
	}
	env := map[string]string{}
	for _, k := range []string{"LANG", "LC_ALL", "LC_CTYPE", "COLORTERM"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	sh, err := conn.Client.Shell(termName, cols, rows, env)
	if err != nil {
		conn.Close(usage.Failed)
		return err
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		conn.Close(usage.Failed)
		return err
	}
	lastC, lastR := cols, rows
	stopResize := watchResize(func() {
		if c, r, err := term.GetSize(int(os.Stdout.Fd())); err == nil && (c != lastC || r != lastR) {
			lastC, lastR = c, r
			sh.Resize(c, r)
		}
	})
	started := time.Now()
	go func() {
		io.Copy(activity{sh.Stdin, conn.Usage}, os.Stdin)
		sh.Stdin.Close()
	}()
	io.Copy(activity{os.Stdout, conn.Usage}, sh.Stdout)
	werr := sh.Wait()
	stopResize()
	term.Restore(fd, old)

	reason, code := usage.Closed, 0
	var exit *ssh.ExitError
	switch {
	case conn.Client.Dropped():
		reason = usage.Dropped
	case werr == nil:
	case errors.As(werr, &exit):
		code = exit.ExitStatus()
	default:
		reason = usage.Dropped
	}
	used := conn.Usage.Used()
	conn.Close(reason)
	took := time.Since(started)
	if reason == usage.Dropped {
		con.printf("\n") // the remote prompt may have left the cursor mid-line
		s.Log.Warn("ssh", srv.Name, "The link dropped after "+minutes(took))
		return &userError{fmt.Sprintf("The link to %s dropped: the server stopped answering.", srv.Name),
			"Check the VPN and the network, then open it again."}
	}
	s.Log.Info("ssh", srv.Name, fmt.Sprintf("Session closed: open %s, in use %s", minutes(took), minutes(used)))
	con.printf("%s Closed %s. Used %s.\n", con.dim("·"), srv.Name, minutes(used))
	if code != 0 {
		os.Exit(code)
	}
	return nil
}

func minutes(d time.Duration) string {
	m := int(d.Minutes())
	switch {
	case m == 0:
		return "under a minute"
	case m == 1:
		return "1 minute"
	case m < 60:
		return fmt.Sprintf("%d minutes", m)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}
