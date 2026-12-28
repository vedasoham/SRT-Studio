// Package core ties the parts together for both front ends, the window and srt: where the data
// lives, the gates at start, and opening a server step by step (Figure 3 of the requirements).
package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"srtstudio/internal/account"
	"srtstudio/internal/keyring"
	"srtstudio/internal/logs"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/store"
	"srtstudio/internal/usage"
	"srtstudio/internal/vault"
	"srtstudio/internal/vpn"
)

// DataDir is where rc.db lives: ~/.local/share/srt-studio on Ubuntu, %LOCALAPPDATA%\Remote
// Connect on Windows. SRT_DATA overrides it (tests, a second profile).
func DataDir() string {
	if d := os.Getenv("SRT_DATA"); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "SRT Studio")
		}
	}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "srt-studio")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "srt-studio")
}

// KeyringService is the OS keyring's service name. SRT_KEYRING_SERVICE overrides it.
func KeyringService() string {
	if s := os.Getenv("SRT_KEYRING_SERVICE"); s != "" {
		return s
	}
	return keyring.DefaultService
}

// KnownHosts is the known_hosts file shared with ssh. SRT_KNOWN_HOSTS overrides it.
func KnownHosts() string {
	if p := os.Getenv("SRT_KNOWN_HOSTS"); p != "" {
		return p
	}
	return sshx.DefaultKnownHosts()
}

// App is the data file, the account gates and the log, before the vault is open.
type App struct {
	DB   *store.DB
	Acct *account.Manager
	Log  *logs.Logger
}

// Open opens the data file and prunes old log lines. It doesn't check the seal: Acct.Start does.
func Open() (*App, error) {
	db, err := store.Open(filepath.Join(DataDir(), "rc.db"))
	if err != nil {
		return nil, err
	}
	a := &App{DB: db, Log: logs.New(db, nil)}
	a.Acct = account.New(db, keyring.System{Service: KeyringService()}, account.Options{
		OnEvent: func(level, msg string) { a.Log.Log(level, "account", "", msg, "") },
	})
	_, _ = a.Log.Prune()
	return a, nil
}

// Close closes everything.
func (a *App) Close() {
	a.Acct.Close()
	a.DB.Close()
}

// Session is the open app: past every gate, with the vault open.
type Session struct {
	*App
	Vault *vault.Vault
	Book  *servers.Book
	// Rules gives the connection settings (Settings › Connections); nil means the defaults.
	Rules func() ConnRules
	// Health is told each login's result (Keys & passwords); nil: not recorded.
	Health func(serverID string, r ConnResult)
	// HostKeyChanged is told when a saved server shows a host key other than the known one.
	HostKeyChanged func(serverID string, port int, ck *sshx.ChangedKey)
	// Via opens a jump host's connection for a server that goes through it, and gives a release
	// for when that server's connection ends. Unset, the jump host gets a connection of its own.
	Via func(ctx context.Context, jump vault.Item[servers.Server], ui UI) (*sshx.Client, func(), error)

	routes   sync.Map // server id → the last Office/Away choice (RouteDirect or RouteVPN), for RouteAsk servers
	vpnLocks sync.Map // VPN profile id → chan struct{} (1 slot): one start of a profile at a time
}

// ErrDeclined is in a StepError's chain when you chose not to go on (office or away not chosen, a
// VPN login switch refused): not a failure of the server or its VPN.
var ErrDeclined = errors.New("you chose not to go on")

// declined marks err (an answer that was no, or no answer) as ErrDeclined.
func declined(err error) error {
	if err == nil {
		return ErrDeclined
	}
	return errors.Join(ErrDeclined, err)
}

// hintAway is the fix after Office when the server doesn't answer: nothing in its form to change.
const hintAway = "Away from the office? Open it again and choose Away (VPN)."

// LastRoute is the last Office/Away choice for a server that asks (RouteDirect or RouteVPN), or "".
func (s *Session) LastRoute(id string) string {
	if v, ok := s.routes.Load(id); ok {
		return v.(string)
	}
	return ""
}

// RememberRoute records an Office/Away choice made before the server had an id (Add server's test,
// whose connection is kept when it is saved), so the next question names it.
func (s *Session) RememberRoute(id, route string) {
	if id != "" && (route == servers.RouteDirect || route == servers.RouteVPN) {
		s.routes.Store(id, route)
	}
}

// ConnRules are the settings every connection follows.
type ConnRules struct {
	KeepAlive time.Duration // how often the link is checked; negative: never. A server may set its own.
	GiveUp    time.Duration // how long a server has to answer and finish the SSH handshake
}

// ConnResult is what one connection learnt about a server's logins. Each is "ok", "fail", "blocked"
// (it couldn't be tried: an earlier step failed) or "" (nothing learnt, as when the network failed).
type ConnResult struct {
	VPN, SSH string
	Why      string // for a failure: what happened, in plain words
	At       time.Time
}

func (s *Session) health(id string, r ConnResult) {
	if s.Health != nil && id != "" {
		r.At = time.Now()
		s.Health(id, r)
	}
}

func (s *Session) rules() ConnRules {
	r := ConnRules{KeepAlive: 30 * time.Second, GiveUp: 10 * time.Second}
	if s.Rules != nil {
		x := s.Rules()
		if x.KeepAlive != 0 {
			r.KeepAlive = x.KeepAlive
		}
		if x.GiveUp > 0 {
			r.GiveUp = x.GiveUp
		}
	}
	return r
}

// NewSession wraps an open vault.
func (a *App) NewSession(v *vault.Vault) *Session {
	return &Session{App: a, Vault: v, Book: &servers.Book{V: v}}
}

// Lock wipes the vault key. Open connections keep running.
func (s *Session) Lock() { s.Vault.Close() }

// UI is what opening a server needs from the person.
type UI interface {
	sshx.Prompter
	// Step reports progress: status is "start", "ok", "skip" or "fail".
	Step(step sshx.Step, status, detail string)
	// ConfirmSwitch asks before a shared VPN profile changes from one login to another.
	ConfirmSwitch(vpnName, current, wanted string) (bool, error)
	// ChooseRoute asks, for a server whose route is RouteAsk, whether to go straight there (in the
	// office) or through its VPN (away). last is the choice made before (RouteDirect, RouteVPN or "").
	ChooseRoute(server, vpnName, last string) (viaVPN bool, err error)
}

// Conn is an open server.
type Conn struct {
	Client *sshx.Client
	Server vault.Item[servers.Server]
	Usage  *usage.Session // only from ConnectServer; the window keeps one per tab instead
	Jump   string         // the jump host's name, when it goes through one

	VPN        string      // the VPN profile id it routes through; "" for the same network
	VPNProfile vpn.Profile // that profile, so the VPN can be stopped while the vault is locked
	VPNStarted bool        // this connect started the VPN (it wasn't up before)
}

// Close closes the connection and its usage record, if it has one.
func (c *Conn) Close(reason string) {
	c.Client.Close()
	c.Usage.End(reason)
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}

// Login builds the SSH login of a server.
func Login(s *servers.Server) (sshx.Login, error) {
	l := sshx.Login{User: s.User, Method: s.Auth, Password: s.Password, Passphrase: s.Passphrase}
	if s.Auth == servers.AuthKey {
		if s.KeyPEM != "" {
			l.Key = []byte(s.KeyPEM)
		} else {
			b, err := os.ReadFile(expandHome(s.KeyPath))
			if err != nil {
				return l, &sshx.StepError{Step: sshx.StepLogin, Msg: "The SSH key file can't be read: " + err.Error(),
					Hint: "Choose another key file for this server.", Err: err}
			}
			l.Key = b
		}
	}
	return l, nil
}

// Connect opens a server by name: its VPN if it has one, a probe of host:port, then the SSH login.
// Every failure is an *sshx.StepError and is logged (masked).
func (s *Session) Connect(ctx context.Context, name string, ui UI) (*Conn, error) {
	it, err := s.Book.Find(name)
	if err != nil {
		return nil, err
	}
	return s.ConnectServer(ctx, it, ui)
}

// ConnectServer opens a server with a usage record (srt: one connection, one session).
func (s *Session) ConnectServer(ctx context.Context, it vault.Item[servers.Server], ui UI) (*Conn, error) {
	c, err := s.DialServer(ctx, it, ui)
	if err != nil || it.ID == "" {
		return c, err
	}
	if c.Usage, err = usage.Start(s.DB, it.ID, nil); err != nil {
		c.Client.Close()
		return nil, err
	}
	return c, nil
}

// DialServer opens a server that may not be saved yet (Add server's test), without a usage record:
// the window shares one connection between tabs, Files and transfers, and records each tab.
func (s *Session) DialServer(ctx context.Context, it vault.Item[servers.Server], ui UI) (*Conn, error) {
	srv := it.Value
	s.Log.Hide(srv.Password, srv.Passphrase, srv.VPNPass)
	defer s.Log.Unhide(srv.Password, srv.Passphrase, srv.VPNPass)
	asker, _ := ui.(interface{ Asked() bool })
	orig := ui
	ui = &stepTracker{UI: ui, open: map[sshx.Step]bool{}}
	vpnOK := ""
	var release func() // the jump host's connection, when it goes through one
	fail := func(e *sshx.StepError, raw string) (*Conn, error) {
		if release != nil {
			release()
		}
		if asker != nil && asker.Asked() {
			ui.(*stepTracker).skipOpen()
			s.Log.Info(e.Step.Source(), srv.Name, srv.Name+": reconnecting by itself stopped at a question ("+e.Step.String()+"); it needs you")
			return nil, &sshx.StepError{Step: e.Step, Msg: "It asks a question, so it needs you: open it in a tab or in Files.", Err: ErrNeedsYou}
		}
		if ctx.Err() == nil && errors.Is(e.Err, ErrDeclined) { // your choice: no health mark, no error
			ui.Step(e.Step, "skip", e.Msg)
			ui.(*stepTracker).skipOpen()
			s.Log.Info(e.Step.Source(), srv.Name, srv.Name+": "+e.Msg)
			return nil, e
		}
		if ctx.Err() == nil {
			switch e.Step {
			case sshx.StepVPN:
				s.health(it.ID, ConnResult{VPN: "fail", SSH: "blocked", Why: e.Msg})
			case sshx.StepLogin:
				s.health(it.ID, ConnResult{VPN: vpnOK, SSH: "fail", Why: e.Msg})
			case sshx.StepHostKey:
				s.health(it.ID, ConnResult{VPN: vpnOK, SSH: "blocked", Why: e.Msg})
				var ck *sshx.ChangedKey
				if errors.As(e.Err, &ck) && s.HostKeyChanged != nil && it.ID != "" {
					s.HostKeyChanged(it.ID, srv.PortOr22(), ck)
				}
			default:
				s.health(it.ID, ConnResult{VPN: vpnOK})
			}
		}
		ui.Step(e.Step, "fail", e.Msg)
		ui.(*stepTracker).skipOpen()
		msg := e.Step.String() + ": " + e.Msg
		if e.Err != nil && e.Err.Error() != e.Msg {
			msg += " (" + e.Err.Error() + ")"
		}
		if ctx.Err() != nil {
			s.Log.Log("info", e.Step.Source(), srv.Name, srv.Name+": cancelled", raw) // what the VPN did so far, if anything
		} else {
			s.Log.LogFix("error", e.Step.Source(), srv.Name, msg, raw, FixFor(e, &srv, it.ID))
		}
		return nil, e
	}
	s.Log.Info("app", srv.Name, "Opening "+srv.Name)

	// 0. a server that asks: office (straight there) or away (through its VPN)
	asked := ""
	if srv.RouteKind() == servers.RouteAsk {
		last := ""
		if it.ID != "" {
			last = s.LastRoute(it.ID)
		}
		viaVPN := last == servers.RouteVPN
		if !isUnattended(orig) || last == "" { // reconnecting by itself keeps the choice made before
			vname := "its VPN"
			if p, err := vault.Get[servers.VPNProfile](s.Vault, servers.KindVPN, srv.VPN); err == nil {
				vname = p.Value.Name
			}
			var err error
			if viaVPN, err = ui.ChooseRoute(srv.Name, vname, last); err != nil {
				if errors.Is(err, ErrNeedsYou) {
					return fail(&sshx.StepError{Step: sshx.StepVPN, Msg: "It asks office or away, so it needs you.", Err: err}, "")
				}
				if ctx.Err() != nil {
					return fail(&sshx.StepError{Step: sshx.StepVPN, Msg: "Cancelled.", Err: err}, "")
				}
				return fail(&sshx.StepError{Step: sshx.StepVPN, Msg: "Stopped: office or away wasn't chosen.", Err: declined(err)}, "")
			}
		}
		asked = servers.RouteDirect
		if viaVPN {
			asked = servers.RouteVPN
		}
		if it.ID != "" {
			s.routes.Store(it.ID, asked)
		}
		if !viaVPN {
			srv.VPN = "" // this time: straight there
		}
	}

	// 1. VPN, when the server has a route through one
	started := false
	var prof vpn.Profile
	viaVPN := srv.VPN != ""
	dialHost := srv.DialHost(viaVPN)
	if srv.VPN != "" {
		var e *sshx.StepError
		var raw string
		if prof, started, e, raw = s.vpnUp(ctx, &srv, ui); e != nil {
			return fail(e, raw)
		}
		vpnOK = "ok"
	} else if asked == servers.RouteDirect {
		ui.Step(sshx.StepVPN, "skip", "Office: straight there, no VPN")
	} else {
		ui.Step(sshx.StepVPN, "skip", "no VPN: same network")
	}

	// 2. a jump host: its own route and login, then a link from it to this server
	var via func(context.Context, string) (net.Conn, error)
	jumpName := ""
	if srv.Jump != "" {
		jit, err := vault.Get[servers.Server](s.Vault, servers.KindServer, srv.Jump)
		if err != nil {
			return fail(&sshx.StepError{Step: sshx.StepNetwork, Msg: "This server's jump host isn't saved any more.",
				Hint: "Choose another jump host, or none, in this server's settings.", Err: err}, "")
		}
		if jit.Value.Jump != "" {
			return fail(&sshx.StepError{Step: sshx.StepNetwork, Msg: jit.Value.Name + " goes through a jump host itself: one hop only.",
				Hint: "Choose a jump host that is reached directly."}, "")
		}
		jumpName = jit.Value.Name
		ui.Step(sshx.StepNetwork, "start", "through the jump host "+jumpName)
		jc, rel, err := s.viaJump(ctx, jit, &jumpUI{UI: orig, name: jumpName})
		if err != nil {
			var se *sshx.StepError
			msg, hint := err.Error(), ""
			if errors.As(err, &se) {
				msg, hint = se.Msg, se.Hint
			}
			return fail(&sshx.StepError{Step: sshx.StepNetwork, Msg: fmt.Sprintf("The jump host %s didn't open: %s", jumpName, msg),
				Hint: hint, Err: err}, "")
		}
		release = rel
		dctx, cancel := context.WithTimeout(ctx, s.rules().GiveUp+5*time.Second)
		tcp, err := jc.DialContext(dctx, "tcp", net.JoinHostPort(dialHost, strconv.Itoa(srv.PortOr22())))
		cancel()
		if err != nil {
			e := &sshx.StepError{Step: sshx.StepNetwork, Msg: fmt.Sprintf("%s couldn't reach %s.", jumpName, srv.Addr()), Err: err}
			switch m := err.Error(); {
			case strings.Contains(m, "prohibited"):
				e.Msg = fmt.Sprintf("%s doesn't allow going on to other machines.", jumpName)
				e.Hint = "Its SSH server has AllowTcpForwarding off. Ask its admin, or choose another jump host."
			case strings.Contains(m, "refused"):
				e.Msg = fmt.Sprintf("%s reached %s, but nothing listens on port %d.", jumpName, srv.Host, srv.PortOr22())
				e.Hint = "Check the port."
			default:
				e.Hint = fmt.Sprintf("Check the address as %s sees it, and that %s can reach it.", jumpName, jumpName)
			}
			return fail(e, err.Error())
		}
		via = func(context.Context, string) (net.Conn, error) { return tcp, nil }
		ui.Step(sshx.StepNetwork, "ok", fmt.Sprintf("%s answers through %s", srv.Addr(), jumpName))
	}

	// 3. a hostname must resolve (through the VPN's DNS when the route has one); through a jump host,
	// the jump host resolves it
	if net.ParseIP(srv.Host) == nil && dialHost != srv.Host {
		ui.Step(sshx.StepAddress, "ok", fmt.Sprintf("%s is %s (saved with this server)", srv.Host, dialHost))
	} else if net.ParseIP(srv.Host) == nil && via == nil {
		ui.Step(sshx.StepAddress, "start", srv.Host)
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ips, err := net.DefaultResolver.LookupHost(rctx, srv.Host)
		cancel()
		if err != nil {
			e := &sshx.StepError{Step: sshx.StepAddress, Msg: fmt.Sprintf("Can't find %s: the name doesn't resolve.", srv.Host),
				Hint: "Check the hostname. If a hosts-file line gives its IP, enter that IP under Address › IP for this name. If it's an inside name, it needs its VPN: choose one in Route.", Err: err}
			if ctx.Err() != nil {
				e.Msg, e.Hint = "Cancelled.", ""
			} else if srv.VPN != "" {
				e.Hint = "The VPN is up, but its DNS doesn't know this name. Check the hostname, or use the IP address."
			} else if asked == servers.RouteDirect {
				e.Hint = "Check the hostname. Away from the office? Open it again and choose Away (VPN)."
			}
			return fail(e, "")
		}
		ui.Step(sshx.StepAddress, "ok", srv.Host+" is "+strings.Join(ips[:min(2, len(ips))], ", "))
	}

	// 4. does host:port answer?
	rules := s.rules()
	if via == nil {
		ui.Step(sshx.StepNetwork, "start", srv.Addr())
		if err := sshx.Probe(ctx, dialHost, srv.PortOr22(), rules.GiveUp); err != nil {
			var se *sshx.StepError
			errors.As(err, &se)
			switch {
			case srv.VPN != "" && srv.VPNIP == "" && srv.IP != "":
				se.Hint = "The VPN is up, but " + dialHost + " doesn't answer through it. If the server has another IP through the VPN, enter it in Route › IP through the VPN."
			case srv.VPN != "":
				se.Hint = "The VPN is up, but this address doesn't answer through it. Check the address, or the VPN's routes."
			case asked == servers.RouteDirect && !refused(se):
				se.Hint = hintAway // a refusal came from the machine: its port hint stays
			}
			return fail(se, "")
		}
		ui.Step(sshx.StepNetwork, "ok", srv.Addr()+" answers")
	}

	// 5. SSH: host key, then login
	ui.Step(sshx.StepHostKey, "start", "SSH handshake with "+srv.Addr())
	if srv.Auth == servers.AuthKey && srv.KeyID != "" {
		k, err := vault.Get[servers.SSHKey](s.Vault, servers.KindKey, srv.KeyID)
		if err != nil {
			return fail(&sshx.StepError{Step: sshx.StepLogin, Msg: "This server's key isn't in the vault any more.",
				Hint: "Choose its key again in its login.", Err: err}, "")
		}
		srv.KeyPEM = k.Value.PEM
		s.Log.Hide(srv.KeyPEM)
		defer s.Log.Unhide(srv.KeyPEM)
	}
	login, err := Login(&srv)
	if err != nil {
		var se *sshx.StepError
		errors.As(err, &se)
		return fail(se, "")
	}
	keep := rules.KeepAlive
	if srv.KeepAlive > 0 {
		keep = time.Duration(srv.KeepAlive) * time.Second
	}
	hostOK := func(typ, fp string, isNew bool) {
		how := "known"
		if isNew {
			how = "new, trusted just now"
		}
		ui.Step(sshx.StepHostKey, "ok", fmt.Sprintf("%s %s · %s", strings.TrimPrefix(typ, "ssh-"), fp, how))
		ui.Step(sshx.StepLogin, "start", fmt.Sprintf("%s@%s (%s)", srv.User, srv.Host, srv.Auth))
	}
	if dialHost == srv.Host {
		dialHost = ""
	}
	cl, err := sshx.Dial(ctx, sshx.Config{Host: srv.Host, DialHost: dialHost, Port: srv.Port, Login: login, KnownHosts: KnownHosts(),
		Prompter: ui, KeepAlive: keep, Timeout: rules.GiveUp, Legacy: srv.Legacy, HostKeyOK: hostOK, Via: via})
	if err != nil {
		var se *sshx.StepError
		if !errors.As(err, &se) {
			se = &sshx.StepError{Step: sshx.StepLogin, Msg: err.Error(), Err: err}
		}
		return fail(se, "")
	}
	ui.Step(sshx.StepLogin, "ok", "logged in as "+srv.User)
	s.health(it.ID, ConnResult{VPN: vpnOK, SSH: "ok"})
	through := ""
	if jumpName != "" {
		through = " through " + jumpName
		go func() { _ = cl.Wait(); release() }() // the jump host's connection is let go with this one
	}
	s.Log.Log("ok", "ssh", srv.Name, fmt.Sprintf("Logged in to %s%s as %s (%s)", srv.Addr(), through, srv.User, authName(&srv)), "")
	return &Conn{Client: cl, Server: it, Jump: jumpName, VPN: srv.VPN, VPNProfile: prof, VPNStarted: started}, nil
}

// viaJump opens the jump host: through the window's shared connections when Via is set, or a
// connection of its own.
func (s *Session) viaJump(ctx context.Context, jit vault.Item[servers.Server], ui UI) (*sshx.Client, func(), error) {
	if s.Via != nil {
		return s.Via(ctx, jit, ui)
	}
	c, err := s.DialServer(ctx, jit, ui)
	if err != nil {
		return nil, nil, err
	}
	return c.Client, func() { c.Client.Close() }, nil
}

// jumpUI is the UI of a jump host opened for another server: its steps show as that server's
// network step, and its questions say whose they are.
type jumpUI struct {
	UI
	name string
}

func (j *jumpUI) Step(step sshx.Step, status, detail string) {
	if status == "fail" || status == "skip" {
		return // the server's own network step reports the failure
	}
	j.UI.Step(sshx.StepNetwork, "start", j.name+": "+detail)
}

func (j *jumpUI) Ask(q string, echo bool) (string, error) { return j.UI.Ask(j.name+": "+q, echo) }

// isUnattended says nobody watches this connect (a jump host's UI is its server's).
func isUnattended(ui UI) bool {
	for {
		switch u := ui.(type) {
		case *Unattended:
			return true
		case *jumpUI:
			ui = u.UI
		default:
			return false
		}
	}
}

func (j *jumpUI) Asked() bool {
	if u, ok := j.UI.(interface{ Asked() bool }); ok {
		return u.Asked()
	}
	return false
}

func authName(s *servers.Server) string {
	switch s.Auth {
	case servers.AuthKey:
		return "key"
	case servers.AuthPrompts:
		return "questions"
	}
	return "password"
}

// stepTracker remembers which steps started, so a failure can mark the ones it cut short.
type stepTracker struct {
	UI
	mu   sync.Mutex
	open map[sshx.Step]bool
}

func (t *stepTracker) Step(step sshx.Step, status, detail string) {
	t.mu.Lock()
	t.open[step] = status == "start"
	t.mu.Unlock()
	t.UI.Step(step, status, detail)
}

func (t *stepTracker) skipOpen() {
	t.mu.Lock()
	var left []sshx.Step
	for st, open := range t.open {
		if open {
			left = append(left, st)
			t.open[st] = false
		}
	}
	t.mu.Unlock()
	for _, st := range left {
		t.UI.Step(st, "skip", "not reached")
	}
}

// vpnUp brings up the server's VPN with its own login. started says this call started it.
func (s *Session) vpnUp(ctx context.Context, srv *servers.Server, ui UI) (prof vpn.Profile, started bool, _ *sshx.StepError, raw string) {
	stepErr := func(msg, hint string, err error) *sshx.StepError {
		return &sshx.StepError{Step: sshx.StepVPN, Msg: msg, Hint: hint, Err: err}
	}
	// one start of a profile at a time: a second connect waits, then sees the VPN as the first left it
	unlock, err := s.lockVPN(ctx, srv.VPN, func() { ui.Step(sshx.StepVPN, "start", "waiting: this VPN is being started") })
	if err != nil {
		return prof, false, stepErr("Cancelled.", "", err), ""
	}
	defer unlock()
	p, err := vault.Get[servers.VPNProfile](s.Vault, servers.KindVPN, srv.VPN)
	if err != nil {
		return prof, false, stepErr("This server's VPN profile is missing.", "Choose its route again: srt edit "+srv.Name, err), ""
	}
	if p.Value.Config == "" && p.Value.File != "" && p.Value.Kind == servers.VPNOpenVPN {
		// imported before profiles kept their file: keep it now, while the file is still there,
		// so a back-up can take it to another computer
		if cfg, _, err := vpn.Bundle(p.Value.File); err == nil {
			p.Value.Config = cfg
			if _, err := s.Book.SaveVPN(srv.VPN, p.Value); err == nil {
				s.Log.Info("vpn", srv.Name, "Kept a copy of "+p.Value.Name+"'s profile file in the vault")
			}
		}
	}
	prof = p.Value.Run()
	vpn.RunDir = filepath.Join(DataDir(), "vpn")
	if changed, err := vpn.Prepare(&prof); err != nil {
		var ve *vpn.Error
		if errors.As(err, &ve) {
			return prof, false, stepErr(ve.Msg, ve.Hint, err), ve.Raw
		}
		return prof, false, stepErr("This VPN profile can't be set up on this computer: "+err.Error(), "Import its .ovpn file again in VPN & logs.", err), ""
	} else if changed {
		v := p.Value
		v.NMUUID = prof.NMUUID
		if _, err := s.Book.SaveVPN(srv.VPN, v); err != nil {
			return prof, false, stepErr("The VPN profile can't be saved: "+err.Error(), "", err), ""
		}
		s.Log.Info("vpn", srv.Name, "Added "+prof.Name+" to NetworkManager from its saved profile")
	}
	drv, err := vpn.For(prof.Kind)
	if err != nil {
		var ve *vpn.Error
		errors.As(err, &ve)
		return prof, false, stepErr(ve.Msg, ve.Hint, err), ""
	}
	ui.Step(sshx.StepVPN, "start", fmt.Sprintf("%s, as %s", prof.Name, orDash(srv.VPNUser)))
	st, err := drv.Status(ctx, prof)
	if err != nil {
		return prof, false, vpnStepErr(err), ""
	}
	if st.Up && (srv.VPNUser == "" || st.User == srv.VPNUser) {
		ui.Step(sshx.StepVPN, "skip", fmt.Sprintf("%s is already up with this server's login", prof.Name))
		return prof, false, nil, ""
	}
	// up, or starting, with another login: switching ends that login
	if st.Up || (st.Activating && srv.VPNUser != "" && st.User != "" && st.User != srv.VPNUser) {
		ok, err := ui.ConfirmSwitch(prof.Name, st.User, srv.VPNUser)
		if err != nil || !ok {
			if err == nil || !errors.Is(err, ErrNeedsYou) {
				err = declined(err)
			}
			how := "is up"
			if !st.Up {
				how = "is starting"
			}
			return prof, false, stepErr(fmt.Sprintf("Stopped: %s %s with %s's login, and you chose to keep it.", prof.Name, how, st.User),
				"Open this server once the other login is done.", err), ""
		}
		s.Log.Info("vpn", srv.Name, fmt.Sprintf("Switching %s from %s to %s", prof.Name, st.User, srv.VPNUser))
		if err := drv.Down(ctx, prof); err != nil {
			return prof, false, vpnStepErr(err), ""
		}
	}
	ask := func(q string, secret bool) (string, error) { return ui.Ask(q, !secret) }
	if err := drv.Up(ctx, prof, vpn.Login{User: srv.VPNUser, Password: srv.VPNPass}, ask); err != nil {
		var ve *vpn.Error
		raw := ""
		if errors.As(err, &ve) {
			raw = ve.Raw
		}
		return prof, false, vpnStepErr(err), raw
	}
	ui.Step(sshx.StepVPN, "ok", fmt.Sprintf("%s is up with %s's login", prof.Name, orDash(srv.VPNUser)))
	s.Log.OK("vpn", srv.Name, fmt.Sprintf("%s up with %s's own VPN login %s", prof.Name, srv.Name, orDash(srv.VPNUser)))
	return prof, true, nil, ""
}

// lockVPN takes the start lock of a VPN profile, waiting while another connect holds it (wait is
// told once, before waiting). It gives up when ctx ends.
func (s *Session) lockVPN(ctx context.Context, id string, wait func()) (unlock func(), _ error) {
	v, _ := s.vpnLocks.LoadOrStore(id, make(chan struct{}, 1))
	ch := v.(chan struct{})
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	default:
	}
	if wait != nil {
		wait()
	}
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// tryLockVPN takes the start lock of a VPN profile only when nobody holds it.
func (s *Session) tryLockVPN(id string) (unlock func(), ok bool) {
	v, _ := s.vpnLocks.LoadOrStore(id, make(chan struct{}, 1))
	ch := v.(chan struct{})
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, true
	default:
		return nil, false
	}
}

// VPNState is one VPN profile as the window shows it.
type VPNState struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Up         bool   `json:"up"`
	Activating bool   `json:"activating"`
	User       string `json:"user,omitempty"`  // the login it is up with
	Known      bool   `json:"known"`           // false when its state can't be read yet (Cisco, Fortinet: milestone 3)
	Error      string `json:"error,omitempty"` // why the state couldn't be read
}

// VPNStates reads the state of every saved VPN profile.
func (s *Session) VPNStates(ctx context.Context) ([]VPNState, error) {
	vs, err := s.Book.VPNs()
	if err != nil {
		return nil, err
	}
	out := make([]VPNState, 0, len(vs))
	for _, it := range vs {
		p := it.Value
		st := VPNState{ID: it.ID, Name: p.Name, Kind: p.Kind}
		drv, err := vpn.For(p.Kind)
		if err == nil {
			var vst vpn.State
			if vst, err = drv.Status(ctx, p.Run()); err == nil {
				st.Known, st.Up, st.Activating, st.User = true, vst.Up, vst.Activating, vst.User
			}
		}
		if err != nil {
			var ve *vpn.Error
			if errors.As(err, &ve) {
				st.Error = ve.Msg
			} else {
				st.Error = err.Error()
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// StartVPN brings a server's VPN up with that server's own login (the VPN & logs page's Connect).
func (s *Session) StartVPN(ctx context.Context, it vault.Item[servers.Server], ui UI) error {
	srv := it.Value
	if srv.VPN == "" {
		return errors.New(srv.Name + " needs no VPN.")
	}
	s.Log.Hide(srv.VPNPass)
	defer s.Log.Unhide(srv.VPNPass)
	_, _, e, raw := s.vpnUp(ctx, &srv, ui)
	if e != nil {
		if ctx.Err() == nil && errors.Is(e.Err, ErrDeclined) {
			s.Log.Info("vpn", srv.Name, "VPN: "+e.Msg)
		} else if ctx.Err() == nil {
			s.health(it.ID, ConnResult{VPN: "fail", Why: e.Msg})
			s.Log.LogFix("error", "vpn", srv.Name, "VPN: "+e.Msg, raw, FixFor(e, &srv, it.ID))
		}
		return e
	}
	s.health(it.ID, ConnResult{VPN: "ok"})
	return nil
}

// StopVPN stops a VPN profile by id (when the last session that needed it closed). It doesn't
// stop it while a connect is starting it.
func (s *Session) StopVPN(ctx context.Context, id string) error {
	it, err := vault.Get[servers.VPNProfile](s.Vault, servers.KindVPN, id)
	if err != nil {
		return err
	}
	p := it.Value
	stopped, err := s.StopVPNUnused(ctx, id, p.Run(), nil)
	if stopped {
		s.Log.Info("vpn", "", p.Name+" stopped: its last session closed")
	}
	return err
}

// StopVPNUnused stops a VPN after its last session closed, under the profile's start lock, so a
// connect that starts it meanwhile waits and then starts it again. unused (nil: always) is asked
// again under the lock. It doesn't stop it, and says stopped false, while a connect is starting it
// or when unused says it is in use again.
func (s *Session) StopVPNUnused(ctx context.Context, id string, prof vpn.Profile, unused func() bool) (stopped bool, _ error) {
	return s.stopUnused(id, unused, func() error {
		drv, err := vpn.For(prof.Kind)
		if err != nil {
			return err
		}
		return drv.Down(ctx, prof)
	})
}

// StopVPNIfUnused is StopVPNUnused with the stopping given (the GUI's driver, which a test swaps).
func (s *Session) StopVPNIfUnused(id string, unused func() bool, down func() error) (stopped bool, _ error) {
	return s.stopUnused(id, unused, down)
}

func (s *Session) stopUnused(id string, unused func() bool, down func() error) (bool, error) {
	unlock, ok := s.tryLockVPN(id)
	if !ok {
		return false, nil // a connect is starting it: it is wanted
	}
	defer unlock()
	if unused != nil && !unused() {
		return false, nil
	}
	if err := down(); err != nil {
		return false, err
	}
	return true, nil
}

// refused says the machine answered and turned the connection down (Linux and Windows wording).
func refused(e *sshx.StepError) bool {
	return strings.Contains(strings.ToLower(e.Msg), "refused")
}

func vpnStepErr(err error) *sshx.StepError {
	var ve *vpn.Error
	if errors.As(err, &ve) {
		return &sshx.StepError{Step: sshx.StepVPN, Msg: ve.Msg, Hint: ve.Hint, Err: err}
	}
	return &sshx.StepError{Step: sshx.StepVPN, Msg: "VPN failed: " + err.Error(), Err: err}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
