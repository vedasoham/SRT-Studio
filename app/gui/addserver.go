//go:build desktop

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/crypto/ssh"

	"srtstudio/internal/core"
	"srtstudio/internal/files"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/vault"
	"srtstudio/internal/vpn"
)

// Add server (and Edit): four steps, then a real test (requirement C4). Save is refused unless the
// last test of exactly this form passed: the form's hash is kept with the test, and the connection
// it opened is handed to the pool, so "Save and connect" needs no second login.

// ServerForm is the wizard's form. Secrets left empty while editing keep the saved ones (Keep*).
type ServerForm struct {
	ID    string `json:"id"` // "" for a new server
	Name  string `json:"name"`
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Group string `json:"group"`
	Color string `json:"color"`
	IP    string `json:"ip"` // the name's IP, kept here instead of a hosts-file line; "" looks it up

	VPN          string `json:"vpn"`      // VPN profile id; "" for the same network
	AskRoute     bool   `json:"askRoute"` // with a VPN: ask office (direct) or away (VPN) at each connect
	VPNIP        string `json:"vpnIp"`    // the IP through the VPN, when it isn't the same
	VPNUser      string `json:"vpnUser"`
	VPNPass      string `json:"vpnPass"`
	KeepVPNPass  bool   `json:"keepVpnPass"`
	User         string `json:"user"`
	Auth         string `json:"auth"` // password, key or prompts
	Password     string `json:"password"`
	KeepPassword bool   `json:"keepPassword"`
	KeyPath      string `json:"keyPath"`
	KeyID        string `json:"keyId"` // a key kept in the vault (instead of a key file)
	Passphrase   string `json:"passphrase"`
	KeepPhrase   bool   `json:"keepPassphrase"`

	Jump      string `json:"jump"` // the jump host's id; "" goes straight there
	StartDir  string `json:"startDir"`
	Command   string `json:"command"`
	KeepAlive int    `json:"keepAlive"`
	Legacy    bool   `json:"legacy"`
}

type testState struct {
	mu   sync.Mutex
	runs map[string]*testRun
}

type testRun struct {
	cancel context.CancelFunc
	hash   [32]byte
	passed bool
	conn   *core.Conn // kept open a little while, for Save and connect
	timer  *time.Timer
}

// server builds the profile the form describes (with the saved secrets where they are kept).
func (a *App) server(s *core.Session, f ServerForm) (servers.Server, error) {
	v := servers.Server{Name: f.Name, Host: f.Host, Port: f.Port, Group: strings.TrimSpace(f.Group), Color: f.Color,
		VPN: f.VPN, VPNUser: strings.TrimSpace(f.VPNUser), VPNPass: f.VPNPass, User: f.User, Auth: f.Auth,
		Password: f.Password, KeyPath: strings.TrimSpace(f.KeyPath), KeyID: f.KeyID, Passphrase: f.Passphrase,
		StartDir: strings.TrimSpace(f.StartDir), Command: strings.TrimSpace(f.Command), KeepAlive: f.KeepAlive, Legacy: f.Legacy,
		Jump: f.Jump, IP: strings.TrimSpace(f.IP), AskRoute: f.AskRoute, VPNIP: strings.TrimSpace(f.VPNIP)}
	if f.ID != "" {
		old, err := vault.Get[servers.Server](s.Vault, servers.KindServer, f.ID)
		if err != nil {
			return v, errors.New("That server isn't saved any more.")
		}
		o := old.Value
		if f.KeepPassword && v.Password == "" && v.Auth == o.Auth {
			v.Password = o.Password
		}
		if f.KeepPhrase && v.Passphrase == "" && v.KeyPath == o.KeyPath {
			v.Passphrase = o.Passphrase
		}
		if f.KeepVPNPass && v.VPNPass == "" && v.VPN == o.VPN && v.VPNUser == o.VPNUser {
			v.VPNPass = o.VPNPass
		}
		if v.Auth == servers.AuthKey && v.KeyPath == "" && o.KeyPEM != "" {
			v.KeyPEM = o.KeyPEM
		}
		v.Pins, v.Created, v.Forwards, v.Display = o.Pins, o.Created, o.Forwards, o.Display
	}
	if v.KeyID != "" {
		v.KeyPath, v.KeyPEM, v.Passphrase = "", "", "" // the vault key needs nothing else
	}
	if v.Auth != servers.AuthKey {
		v.KeyPath, v.KeyPEM, v.KeyID, v.Passphrase = "", "", "", ""
	}
	if v.Auth != servers.AuthPassword {
		v.Password = ""
	}
	return v, nil
}

// CheckServerStep checks one step of the form: 1 address, 2 route, 3 login.
func (a *App) CheckServerStep(step int, f ServerForm) FieldResult {
	s, err := a.unlocked()
	if err != nil {
		return FieldResult{Msg: err.Error()}
	}
	v, err := a.server(s, f)
	if err != nil {
		return FieldResult{Msg: err.Error()}
	}
	bad := func(field, msg string) FieldResult { return FieldResult{Field: field, Msg: msg} }
	switch step {
	case 1:
		if _, err := servers.CleanHost(v.Host); err != nil {
			return fieldResult(err)
		}
		if v.Port < 0 || v.Port > 65535 {
			return bad("port", "Ports go from 1 to 65535. Leave it empty for 22.")
		}
		if v.IP != "" {
			h, _ := servers.CleanHost(v.Host)
			if net.ParseIP(h) != nil {
				return bad("ip", "The address is an IP already: leave this empty.")
			}
			if net.ParseIP(strings.Trim(v.IP, "[]")) == nil {
				return bad("ip", "Enter an IP address, like 10.20.1.5.")
			}
		}
		name := strings.TrimSpace(v.Name)
		if name == "" {
			name, _ = servers.CleanHost(v.Host)
		}
		if len(name) > 64 {
			return bad("name", "Use a name of at most 64 characters.")
		}
		if all, err := s.Book.Servers(); err == nil {
			for _, it := range all {
				if it.ID != f.ID && strings.EqualFold(it.Value.Name, name) {
					return bad("name", fmt.Sprintf("A server is already called %q. Choose another name.", name))
				}
			}
		}
	case 2:
		if v.VPN == "" {
			return FieldResult{}
		}
		if _, err := vault.Get[servers.VPNProfile](s.Vault, servers.KindVPN, v.VPN); err != nil {
			return bad("vpn", "That VPN profile doesn't exist any more. Choose another.")
		}
		if v.VPNUser == "" {
			return bad("vpnUser", "Enter this server's VPN user ID.")
		}
		if v.VPNIP != "" && net.ParseIP(strings.Trim(v.VPNIP, "[]")) == nil {
			return bad("vpnIp", "Enter an IP address, like 172.16.0.5.")
		}
	case 3:
		if strings.TrimSpace(v.User) == "" {
			return bad("user", "Enter the user to log in as.")
		}
		if v.Auth == servers.AuthKey {
			if v.KeyID != "" {
				if _, err := vault.Get[servers.SSHKey](s.Vault, servers.KindKey, v.KeyID); err != nil {
					return bad("keyPath", "That key isn't in the vault any more. Choose another.")
				}
				break
			}
			if v.KeyPath == "" && v.KeyPEM == "" {
				return bad("keyPath", "Choose a key file.")
			}
			if v.KeyPath != "" {
				b, err := os.ReadFile(expandHome(v.KeyPath))
				if err != nil {
					return bad("keyPath", "That key file can't be read: "+files.Plain(err))
				}
				if _, err := ssh.ParsePrivateKey(b); err != nil {
					var pm *ssh.PassphraseMissingError
					if !errors.As(err, &pm) {
						return bad("keyPath", "That isn't an SSH private key (choose the file without .pub).")
					}
				}
			}
		}
	}
	return FieldResult{}
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}

func formHash(f ServerForm) [32]byte {
	b, _ := json.Marshal(f)
	return sha256.Sum256(b)
}

// TestResult is how the test ended. The steps came as conn:step events under the test's id.
type TestResult struct {
	OK    bool   `json:"ok"`
	Step  string `json:"step,omitempty"`  // the step that failed
	Field string `json:"field,omitempty"` // the field to fix
	Msg   string `json:"msg,omitempty"`
	Hint  string `json:"hint,omitempty"`
	Home  string `json:"home,omitempty"`
}

// TestServer runs the steps of Figure 3 once for the form: VPN, address, port, host key, login, then
// the file channel. Nothing is saved.
func (a *App) TestServer(testID string, f ServerForm) TestResult {
	s, err := a.unlocked()
	if err != nil {
		return TestResult{Msg: err.Error()}
	}
	for step := 1; step <= 3; step++ {
		if r := a.CheckServerStep(step, f); r.Msg != "" {
			return TestResult{Field: r.Field, Msg: r.Msg, Step: map[int]string{1: "Address", 2: "VPN", 3: "Login"}[step]}
		}
	}
	v, err := a.server(s, f)
	if err != nil {
		return TestResult{Msg: err.Error()}
	}
	if err := v.Check(); err != nil {
		var fe *servers.FieldError
		if errors.As(err, &fe) {
			return TestResult{Field: fe.Field, Msg: fe.Msg}
		}
		return TestResult{Msg: err.Error()}
	}
	ctx, cancel := context.WithCancel(a.ctx)
	run := &testRun{cancel: cancel, hash: formHash(f)}
	a.tests.mu.Lock()
	if a.tests.runs == nil {
		a.tests.runs = map[string]*testRun{}
	}
	if old := a.tests.runs[testID]; old != nil {
		old.drop()
	}
	a.tests.runs[testID] = run
	a.tests.mu.Unlock()

	u := ui{a.terms, testID, ctx}
	conn, err := s.DialServer(ctx, vault.Item[servers.Server]{ID: f.ID, Value: v}, u)
	if err != nil {
		cancelled := ctx.Err() != nil
		cancel()
		res := TestResult{Msg: err.Error()}
		var se *sshx.StepError
		if errors.As(err, &se) {
			res.Step, res.Msg, res.Hint = string(se.Step), se.Msg, se.Hint
			res.Field = core.FixFor(se, &v, f.ID).Field
		}
		if cancelled {
			res.Msg, res.Hint, res.Field = "The test was cancelled.", "", ""
			if ve := (*vpn.Error)(nil); errors.As(err, &ve) && ve.Raw != "" {
				res.Hint = "What OpenVPN did so far is in VPN & logs."
			}
		}
		return res
	}
	// the file channel, and the start folder
	u.Step(stepFiles, "start", "opening the file channel (SFTP)")
	sc, err := sftp.NewClient(conn.Client.Client)
	if err != nil {
		conn.Client.Close()
		cancel()
		msg := "The server has no file channel (SFTP): " + files.Plain(err)
		u.Step(stepFiles, "fail", msg)
		return TestResult{Step: string(stepFiles), Msg: msg, Hint: "Ask the server's admin to turn on SFTP."}
	}
	home, _ := sc.Getwd()
	where := home
	if v.StartDir != "" {
		fs := files.Remote{C: sc}
		dir, _ := fs.Abs(v.StartDir)
		if e, err := fs.Stat(dir); err != nil || !e.Dir {
			sc.Close()
			conn.Client.Close()
			cancel()
			msg := fmt.Sprintf("The start folder %s isn't there.", dir)
			u.Step(stepFiles, "fail", msg)
			return TestResult{Step: string(stepFiles), Field: "startDir", Msg: msg, Hint: "Fix it under More, or leave it empty."}
		}
		where = dir
	}
	sc.Close()
	u.Step(stepFiles, "ok", "SFTP ready · opens in "+where)

	a.tests.mu.Lock()
	if a.tests.runs[testID] == run {
		run.passed, run.conn = true, conn
		run.timer = time.AfterFunc(2*time.Minute, func() { // not saved in time: let it go
			a.tests.mu.Lock()
			if a.tests.runs[testID] == run {
				delete(a.tests.runs, testID)
			}
			a.tests.mu.Unlock()
			run.drop()
		})
	} else {
		conn.Client.Close()
	}
	a.tests.mu.Unlock()
	s.Log.Info("ssh", v.Name, fmt.Sprintf("Tested %s (%s@%s): every step passed", v.Name, v.User, v.Addr()))
	return TestResult{OK: true, Home: where}
}

func (r *testRun) drop() {
	r.cancel()
	if r.timer != nil {
		r.timer.Stop()
	}
	if r.conn != nil {
		r.conn.Client.Close()
		r.conn = nil
	}
}

// CancelTest stops a test (or forgets a passed one: the wizard was closed).
func (a *App) CancelTest(testID string) {
	a.tests.mu.Lock()
	r := a.tests.runs[testID]
	delete(a.tests.runs, testID)
	a.tests.mu.Unlock()
	if r != nil {
		r.drop()
	}
}

func (a *App) closeTests() {
	a.tests.mu.Lock()
	runs := a.tests.runs
	a.tests.runs = nil
	a.tests.mu.Unlock()
	for _, r := range runs {
		r.drop()
	}
}

// SaveResult is the saved server.
type SaveResult struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SaveServer saves the form, only after its test passed (and nothing changed since).
func (a *App) SaveServer(testID string, f ServerForm) (*SaveResult, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	a.tests.mu.Lock()
	run := a.tests.runs[testID]
	ok := run != nil && run.passed && run.hash == formHash(f)
	if ok {
		delete(a.tests.runs, testID)
	}
	a.tests.mu.Unlock()
	if !ok {
		return nil, errors.New("Test it first: Save unlocks when the test passes, and the form hasn't changed since.")
	}
	v, err := a.server(s, f)
	if err != nil {
		run.drop()
		return nil, err
	}
	id, err := s.Book.Save(f.ID, v)
	if err != nil {
		run.drop()
		var fe *servers.FieldError
		if errors.As(err, &fe) {
			return nil, fmt.Errorf("%s", fe.Msg)
		}
		return nil, err
	}
	if run.timer != nil {
		run.timer.Stop()
	}
	if run.conn != nil {
		run.conn.Server = vault.Item[servers.Server]{ID: id, Value: v}
		if v.RouteKind() == servers.RouteAsk {
			s.RememberRoute(id, routeOf(run.conn)) // the test's Office or Away: the next question names it
		}
		a.terms.started(run.conn) // a VPN the test started is stopped like a tab's
		if !a.pool.Adopt(run.conn) {
			run.conn.Client.Close() // the server has a connection already (an edit)
			if run.conn.VPN != "" {
				a.terms.maybeStopVPN(run.conn.VPN, run.conn.VPNProfile)
			}
		}
		run.conn = nil
	}
	what := "Added"
	if f.ID != "" {
		what = "Changed"
	}
	route := map[string]string{servers.RouteDirect: "same network", servers.RouteVPN: "through a VPN",
		servers.RouteAsk: "office or away, asked at each connect"}[v.RouteKind()]
	s.Log.Info("app", v.Name, fmt.Sprintf("%s server %s (%s@%s, %s)", what, v.Name, v.User, v.Addr(), route))
	return &SaveResult{ID: id, Name: v.Name}, nil
}

// ServerFormOf fills the wizard to edit a saved server. Secrets stay in the vault (Keep* set).
func (a *App) ServerFormOf(id string) (*ServerForm, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, id)
	if err != nil {
		return nil, errors.New("That server isn't saved any more.")
	}
	v := it.Value
	return &ServerForm{ID: it.ID, Name: v.Name, Host: v.Host, Port: v.Port, Group: v.Group, Color: v.Color, VPN: v.VPN,
		VPNUser: v.VPNUser, KeepVPNPass: v.VPNPass != "", User: v.User, Auth: v.Auth, KeepPassword: v.Password != "",
		KeyPath: v.KeyPath, KeyID: v.KeyID, KeepPhrase: v.Passphrase != "", StartDir: v.StartDir, Command: v.Command,
		KeepAlive: v.KeepAlive, Legacy: v.Legacy, Jump: v.Jump, IP: v.IP, AskRoute: v.AskRoute, VPNIP: v.VPNIP}, nil
}

// RemoveServer deletes a saved server and its saved logins, after a yes in the window. Its past
// sessions and transfers stay in the history; open sessions go on until they close.
func (a *App) RemoveServer(id string) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, id)
	if err != nil {
		return errors.New("That server isn't saved any more.")
	}
	if err := s.Book.Remove(id); err != nil {
		return err
	}
	for _, f := range it.Value.Forwards {
		a.fwd.stop(id, f.ID)
	}
	a.closeDisplay(id, "the server was removed")
	a.forgetServer(s, id)
	s.Log.Info("app", it.Value.Name, "Removed server "+it.Value.Name+" and its saved logins")
	return nil
}

// VPNView is a VPN profile for the Route step.
type VPNView struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	File   string   `json:"file"`
	UsedBy []string `json:"usedBy"`
}

// VPNProfiles lists the VPN profiles with the servers that use them.
func (a *App) VPNProfiles() ([]VPNView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	vs, err := s.Book.VPNs()
	if err != nil {
		return nil, err
	}
	out := make([]VPNView, 0, len(vs))
	for _, it := range vs {
		v := VPNView{ID: it.ID, Name: it.Value.Name, Kind: it.Value.Kind, File: fileName(it.Value.File), UsedBy: []string{}}
		if used, err := s.Book.UsedBy(it.ID); err == nil {
			for _, u := range used {
				v.UsedBy = append(v.UsedBy, u.Value.Name)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// ImportVPN imports a VPN file. OpenVPN files are kept whole in the vault, and on Ubuntu also go to
// NetworkManager (no sudo); Cisco and Fortinet
// need their tools, which come next.
func (a *App) ImportVPN(path string) (*VPNView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ovpn", ".conf":
	default:
		return nil, errors.New("For now SRT Studio imports OpenVPN files (.ovpn). Cisco and Fortinet profiles come once their tools are installed.")
	}
	im, err := vpn.ImportOpenVPN(path)
	if err != nil {
		var ve *vpn.Error
		if errors.As(err, &ve) {
			return nil, errors.New(ve.Msg + " " + ve.Hint)
		}
		return nil, err
	}
	name := s.Book.FreeVPNName(im.Name)
	id, err := s.Book.SaveVPN("", servers.VPNProfile{Name: name, Kind: servers.VPNOpenVPN, NMUUID: im.UUID, File: path, Config: im.Config})
	if err != nil {
		vpn.ForgetNM(im.UUID) // not kept: don't leave its NetworkManager copy behind
		return nil, err
	}
	s.Log.Info("vpn", "", "Imported VPN profile "+name+" from "+filepath.Base(path)+leftOut(im.Dropped))
	return &VPNView{ID: id, Name: name, Kind: servers.VPNOpenVPN, File: filepath.Base(path), UsedBy: []string{}}, nil
}

// leftOut names the options an import left out, for the log.
func leftOut(d []string) string {
	if len(d) == 0 {
		return ""
	}
	return " (left out, as they run programs or the app sets them: " + strings.Join(d, ", ") + ")"
}

// ChooseFile opens the desktop's file picker: kind "key" (an SSH key, from ~/.ssh) or "vpn".
func (a *App) ChooseFile(kind string) (string, error) {
	if _, err := a.unlocked(); err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	o := wruntime.OpenDialogOptions{Title: "Choose a VPN file", DefaultDirectory: home,
		Filters: []wruntime.FileFilter{{DisplayName: "OpenVPN files (*.ovpn)", Pattern: "*.ovpn;*.conf"}}}
	if kind == "key" {
		o = wruntime.OpenDialogOptions{Title: "Choose your SSH private key", DefaultDirectory: filepath.Join(home, ".ssh"), ShowHiddenFiles: true}
	}
	return wruntime.OpenFileDialog(a.ctx, o)
}

// ThisComputer names this computer for the Route card.
func (a *App) ThisComputer() string {
	h, _ := os.Hostname()
	return h
}
