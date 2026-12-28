package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"srtstudio/internal/core"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/usage"
	"srtstudio/internal/vault"
)

func cmdList(s *core.Session) error {
	all, err := s.Book.Servers()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		con.println("No servers yet. Add one with: srt add")
		return nil
	}
	vpns := map[string]string{}
	if vs, err := s.Book.VPNs(); err == nil {
		for _, v := range vs {
			vpns[v.ID] = v.Value.Name
		}
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NAME\tADDRESS\tROUTE\tLOGIN\tGROUP")
	for _, it := range all {
		v := it.Value
		route := "direct"
		if v.VPN != "" {
			route = vpns[v.VPN]
			if v.VPNUser != "" {
				route += " (" + v.VPNUser + ")"
			}
			if v.AskRoute {
				route = "office, or away: " + route
			}
		}
		addr := v.Host
		if v.Port != 0 && v.Port != 22 {
			addr = v.Addr()
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s · %s\t%s\n", v.Name, addr, route, v.User, v.Auth, v.Group)
	}
	return w.Flush()
}

// askServer walks through Add server's steps, with the current values as defaults when editing.
func askServer(s *core.Session, cur servers.Server, editing bool) (servers.Server, error) {
	srv := cur
	var err error
	con.printf("\n%s\n", con.bold("Step 1 of 3 · Address"))
	for {
		h, err := con.lineOr("  IP address or hostname:", cur.Host)
		if err != nil {
			return srv, err
		}
		if srv.Host, err = servers.CleanHost(h); err != nil {
			con.printf("  %s\n", con.warn(err.Error()))
			continue
		}
		break
	}
	defPort, portHint := "", "(empty for 22)"
	if cur.Port != 0 {
		defPort, portHint = strconv.Itoa(cur.Port), "(type 22 for the default)"
	}
	for {
		p, err := con.lineOr("  Port "+con.dim(portHint)+":", defPort)
		if err != nil {
			return srv, err
		}
		if p == "" {
			srv.Port = 0
			break
		}
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			con.printf("  %s\n", con.warn("Ports go from 1 to 65535."))
			continue
		}
		srv.Port = n
		break
	}
	srv.IP = ""
	if net.ParseIP(srv.Host) == nil {
		for {
			ip, err := con.optionalOr("  IP for this name "+con.dim("(optional: instead of a hosts-file line)")+":", cur.IP)
			if err != nil {
				return srv, err
			}
			ip = strings.Trim(strings.TrimSpace(ip), "[]")
			if ip != "" && net.ParseIP(ip) == nil {
				con.printf("  %s\n", con.warn("Enter an IP address, like 10.20.1.5, or leave it empty."))
				continue
			}
			srv.IP = ip
			break
		}
	}
	defName := cur.Name
	if defName == "" {
		defName = srv.Host
	}
	if srv.Name, err = con.lineOr("  Name:", defName); err != nil {
		return srv, err
	}
	if srv.Group, err = con.optionalOr("  Group "+con.dim("(optional)")+":", cur.Group); err != nil {
		return srv, err
	}

	con.printf("\n%s\n", con.bold("Step 2 of 3 · Route"))
	vpns, err := s.Book.VPNs()
	if err != nil {
		return srv, err
	}
	con.printf("  %s  No VPN · same network (lab servers)\n", con.dim("0"))
	def := 0
	for i, v := range vpns {
		con.printf("  %s  Through %s %s\n", con.dim(fmt.Sprint(i+1)), v.Value.Name, con.dim("("+v.Value.Kind+")"))
		if v.ID == cur.VPN {
			def = i + 1
		}
	}
	if len(vpns) == 0 {
		con.printf("  %s\n", con.dim("No VPN profiles yet. Import one with: srt vpn import file.ovpn"))
	}
	n, err := con.number("  Choose:", 0, len(vpns), def)
	if err != nil {
		return srv, err
	}
	if n == 0 {
		srv.VPN, srv.VPNUser, srv.VPNPass, srv.AskRoute, srv.VPNIP = "", "", "", false, ""
	} else {
		srv.VPN = vpns[n-1].ID
		con.printf("  %s  Always through the VPN\n  %s  Ask at each connect: office (straight there) or away (through the VPN)\n", con.dim("1"), con.dim("2"))
		defR := 1
		if cur.AskRoute {
			defR = 2
		}
		r, err := con.number("  Choose:", 1, 2, defR)
		if err != nil {
			return srv, err
		}
		srv.AskRoute = r == 2
		for {
			ip, err := con.optionalOr("  IP through the VPN "+con.dim("(optional: empty when it's the same)")+":", cur.VPNIP)
			if err != nil {
				return srv, err
			}
			ip = strings.Trim(strings.TrimSpace(ip), "[]")
			if ip != "" && net.ParseIP(ip) == nil {
				con.printf("  %s\n", con.warn("Enter an IP address, or leave it empty."))
				continue
			}
			srv.VPNIP = ip
			break
		}
		con.printf("  %s\n", con.dim("This server's own VPN login. Servers that share a profile can each have their own."))
		if srv.VPNUser, err = con.lineOr("  VPN user ID:", cur.VPNUser); err != nil {
			return srv, err
		}
		if srv.VPNPass, err = askSecretKeep("  VPN password", cur.VPNPass, editing && cur.VPN == srv.VPN); err != nil {
			return srv, err
		}
	}

	con.printf("\n%s\n", con.bold("Step 3 of 3 · SSH login"))
	if srv.User, err = con.lineOr("  User:", cur.User); err != nil {
		return srv, err
	}
	con.printf("  %s  a password\n  %s  an SSH key\n  %s  asked at each login (one-time codes)\n", con.dim("1"), con.dim("2"), con.dim("3"))
	methods := []string{servers.AuthPassword, servers.AuthKey, servers.AuthPrompts}
	def = 1
	for i, m := range methods {
		if m == cur.Auth {
			def = i + 1
		}
	}
	if n, err = con.number("  Log in with:", 1, 3, def); err != nil {
		return srv, err
	}
	srv.Auth = methods[n-1]
	srv.Password, srv.KeyPath, srv.Passphrase = "", "", ""
	switch srv.Auth {
	case servers.AuthPassword:
		if srv.Password, err = askSecretKeep("  Password "+con.dim("(empty: ask at each login)"), cur.Password, editing && cur.Auth == srv.Auth); err != nil {
			return srv, err
		}
	case servers.AuthKey:
		defKey := cur.KeyPath
		if defKey == "" {
			defKey = "~/.ssh/id_ed25519"
		}
		for {
			if srv.KeyPath, err = con.lineOr("  Key file:", defKey); err != nil {
				return srv, err
			}
			if _, e := os.Stat(expand(srv.KeyPath)); e != nil {
				con.printf("  %s\n", con.warn("That file can't be read: "+e.Error()))
				continue
			}
			break
		}
		if srv.Passphrase, err = askSecretKeep("  Key passphrase "+con.dim("(empty if none, or to ask each time)"), cur.Passphrase, editing && cur.Auth == srv.Auth); err != nil {
			return srv, err
		}
	}
	return srv, srv.Check()
}

func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return home + p[1:]
	}
	return p
}

// askSecretKeep asks for a secret; when keep is true, an empty answer keeps the saved one.
func askSecretKeep(label, cur string, keep bool) (string, error) {
	if keep && cur != "" {
		s, err := con.secret(label + " " + con.dim("[Enter keeps the saved one]") + ": ")
		if err != nil || s == "" {
			return cur, err
		}
		return s, nil
	}
	return con.secret(label + ": ")
}

// testAndSave runs the connect steps once (Add server's test), then saves when asked.
func testAndSave(s *core.Session, id string, srv servers.Server) error {
	if err := srv.Check(); err != nil {
		return err
	}
	passed := false
	if ok, err := con.yes("\nTest it now (VPN, address, login)?", true); err != nil {
		return err
	} else if ok {
		conn, err := s.ConnectServer(context.Background(), vault.Item[servers.Server]{Value: srv}, &termUI{})
		var se *sshx.StepError
		switch {
		case err == nil:
			conn.Close(usage.Closed)
			passed = true
			con.printf("%s Every check passed.\n", con.good("✓"))
		case errors.As(err, &se):
			if se.Hint != "" {
				con.printf("  %s\n", con.dim(se.Hint))
			}
		default:
			con.fail(err.Error(), "")
		}
	}
	save, err := con.yes("Save it?", passed)
	if err != nil || !save {
		if err == nil {
			con.println("Not saved.")
		}
		return err
	}
	if _, err := s.Book.Save(id, srv); err != nil {
		return err
	}
	con.printf("%s Saved %q. Open it with: srt %s\n", con.good("✓"), srv.Name, quoteName(srv.Name))
	return nil
}

func quoteName(n string) string {
	if strings.ContainsAny(n, " \t'\"$`\\") {
		return strconv.Quote(n)
	}
	return n
}

func cmdAdd(s *core.Session) error {
	con.printf("%s\n", con.title("Add a server"))
	srv, err := askServer(s, servers.Server{}, false)
	if err != nil {
		return err
	}
	return testAndSave(s, "", srv)
}

func cmdEdit(s *core.Session, name string) error {
	it, err := s.Book.Find(name)
	if err != nil {
		return notFound(err)
	}
	con.printf("%s %s\n", con.title("Change"), it.Value.Name)
	srv, err := askServer(s, it.Value, true)
	if err != nil {
		return err
	}
	return testAndSave(s, it.ID, srv)
}

func cmdRemove(s *core.Session, name string) error {
	it, err := s.Book.Find(name)
	if err != nil {
		return notFound(err)
	}
	ok, err := con.yes(fmt.Sprintf("Delete %q and its saved logins? This can't be undone.", it.Value.Name), false)
	if err != nil || !ok {
		return err
	}
	if err := s.Book.Remove(it.ID); err != nil {
		return err
	}
	s.Log.Info("app", it.Value.Name, "Server deleted by you")
	con.printf("%s Deleted %q.\n", con.good("✓"), it.Value.Name)
	return nil
}

func notFound(err error) error {
	if errors.Is(err, servers.ErrNotFound) {
		return &userError{strings.TrimPrefix(err.Error(), "not found: ") + ".", "List them with: srt ls"}
	}
	return err
}
