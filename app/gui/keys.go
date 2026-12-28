//go:build desktop

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/crypto/ssh"

	"srtstudio/internal/account"
	"srtstudio/internal/core"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/vault"
	"srtstudio/internal/xfer"
)

// The Keys & passwords page (section 5.10): every connection's VPN and SSH login with its last
// test; showing a saved password needs the PIN and lasts 30 s; SSH keys in the vault; known host keys.

// LoginRow is one server on the page, with its VPN login (when it has a route) and its SSH login.
type LoginRow struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Addr  string `json:"addr"`
	Color string `json:"color"`
	Group string `json:"group"`
	// VPN login
	VPN       string `json:"vpn"`       // profile id, "" for none
	VPNUser   string `json:"vpnUser"`   // this server's own VPN ID
	VPNSecret bool   `json:"vpnSecret"` // a VPN password is saved
	VPNMark   Mark   `json:"vpnMark"`
	// SSH login
	User      string `json:"user"`
	Auth      string `json:"auth"`      // password, key or prompts
	Key       string `json:"key"`       // the key: a vault key's name, or a file name
	KeyType   string `json:"keyType"`   // ED25519, RSA ...
	KeyID     string `json:"keyId"`     // a vault key
	SSHSecret string `json:"sshSecret"` // "password" or "passphrase" when one is saved
	SSHMark   Mark   `json:"sshMark"`
}

// LoginGroup is a VPN profile (or the same network) and its servers.
type LoginGroup struct {
	VPN  string     `json:"vpn"` // "" for the same network
	Name string     `json:"name"`
	Kind string     `json:"kind"`
	File string     `json:"file"`
	Rows []LoginRow `json:"rows"`
}

// LoginsView is the whole table, and the counts the chips show (one per login, VPN and SSH apart).
type LoginsView struct {
	Groups    []LoginGroup `json:"groups"`
	All       int          `json:"all"`
	Works     int          `json:"works"`
	Failed    int          `json:"failed"`
	NotTested int          `json:"notTested"`
	LastAll   int64        `json:"lastAll"` // the last Test all, Unix ms
}

var lastTestAll struct {
	sync.Mutex
	at int64
}

func keyLabel(t string) string {
	switch t {
	case ssh.KeyAlgoED25519:
		return "ED25519"
	case ssh.KeyAlgoRSA:
		return "RSA"
	case ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521:
		return "ECDSA"
	}
	return strings.TrimPrefix(t, "ssh-")
}

// fileKeyType reads a key file's type from its .pub (or the key itself when it has no passphrase).
func fileKeyType(p string) string {
	p = expandHome(p)
	if b, err := os.ReadFile(p + ".pub"); err == nil {
		if k, _, _, _, err := ssh.ParseAuthorizedKey(b); err == nil {
			return keyLabel(k.Type())
		}
	}
	if b, err := os.ReadFile(p); err == nil {
		if s, err := ssh.ParsePrivateKey(b); err == nil {
			return keyLabel(s.PublicKey().Type())
		}
	}
	return ""
}

// Logins lists every server's logins, grouped by route.
func (a *App) Logins() (*LoginsView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	srvs, err := s.Book.Servers()
	if err != nil {
		return nil, err
	}
	vpns, err := s.Book.VPNs()
	if err != nil {
		return nil, err
	}
	keys, _ := s.Book.Keys()
	keyByID := map[string]servers.SSHKey{}
	for _, k := range keys {
		keyByID[k.ID] = k.Value
	}
	groups := map[string]*LoginGroup{"": {Name: "Same network", Rows: []LoginRow{}}}
	order := []string{}
	for _, v := range vpns {
		groups[v.ID] = &LoginGroup{VPN: v.ID, Name: v.Value.Name, Kind: v.Value.Kind, File: fileName(v.Value.File), Rows: []LoginRow{}}
		order = append(order, v.ID)
	}
	order = append(order, "")
	view := &LoginsView{}
	count := func(m Mark) {
		view.All++
		switch m.R {
		case "ok":
			view.Works++
		case "fail":
			view.Failed++
		default:
			view.NotTested++
		}
	}
	for _, it := range srvs {
		v := it.Value
		h := a.health(s, it.ID)
		r := LoginRow{ID: it.ID, Name: v.Name, Addr: v.Addr(), Color: v.Color, Group: v.Group, VPN: v.VPN, VPNUser: v.VPNUser,
			VPNSecret: v.VPNPass != "", VPNMark: h.VPN, User: v.User, Auth: v.Auth, SSHMark: h.SSH}
		switch v.Auth {
		case servers.AuthPassword:
			if v.Password != "" {
				r.SSHSecret = "password"
			}
		case servers.AuthKey:
			if k, ok := keyByID[v.KeyID]; ok && v.KeyID != "" {
				r.Key, r.KeyType, r.KeyID = k.Name, keyLabel(k.Type), v.KeyID
			} else if v.KeyPath != "" {
				r.Key, r.KeyType = filepath.Base(v.KeyPath), fileKeyType(v.KeyPath)
			} else {
				r.Key = "key in the vault"
			}
			if v.Passphrase != "" {
				r.SSHSecret = "passphrase"
			}
		}
		g := groups[v.VPN]
		if g == nil {
			g = groups[""]
		}
		g.Rows = append(g.Rows, r)
		if v.VPN != "" {
			count(h.VPN)
		}
		count(h.SSH)
	}
	for _, id := range order {
		if g := groups[id]; len(g.Rows) > 0 {
			sort.Slice(g.Rows, func(i, j int) bool { return strings.ToLower(g.Rows[i].Name) < strings.ToLower(g.Rows[j].Name) })
			view.Groups = append(view.Groups, *g)
		}
	}
	if view.Groups == nil {
		view.Groups = []LoginGroup{}
	}
	lastTestAll.Lock()
	view.LastAll = lastTestAll.at
	lastTestAll.Unlock()
	return view, nil
}

// TestLogin runs a server's steps once (its VPN with its own login, then SSH) and records the
// result; nothing stays open. Questions go to the owner testID (the page shows them).
func (a *App) TestLogin(testID, serverID string, all bool) TestResult {
	s, err := a.unlocked()
	if err != nil {
		return TestResult{Msg: err.Error()}
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return TestResult{Msg: "That server isn't saved any more."}
	}
	if all {
		lastTestAll.Lock()
		lastTestAll.at = time.Now().UnixMilli()
		lastTestAll.Unlock()
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	a.tests.mu.Lock()
	if a.tests.runs == nil {
		a.tests.runs = map[string]*testRun{}
	}
	a.tests.runs[testID] = &testRun{cancel: cancel}
	a.tests.mu.Unlock()
	defer func() {
		a.tests.mu.Lock()
		delete(a.tests.runs, testID)
		a.tests.mu.Unlock()
	}()
	conn, err := s.DialServer(ctx, it, ui{a.terms, testID, ctx})
	if err != nil {
		res := TestResult{Msg: err.Error()}
		var se *sshx.StepError
		if errors.As(err, &se) {
			fix := core.FixFor(se, &it.Value, it.ID)
			res.Step, res.Msg, res.Hint, res.Field = string(se.Step), se.Msg, se.Hint, fix.Field
		}
		if ctx.Err() != nil {
			res.Msg, res.Hint, res.Field = "The test was cancelled.", "", ""
		}
		return res
	}
	conn.Client.Close()
	s.Log.OK("ssh", it.Value.Name, "Login test passed: "+loginSummary(&it.Value))
	return TestResult{OK: true}
}

func loginSummary(v *servers.Server) string {
	out := v.User + " with " + map[string]string{servers.AuthKey: "a key", servers.AuthPrompts: "questions"}[v.Auth]
	if v.Auth == servers.AuthPassword || v.Auth == "" {
		out = v.User + " with a password"
	}
	if v.VPN != "" {
		out = "VPN as " + orNone(v.VPNUser) + ", then SSH as " + out
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return "(asked)"
	}
	return s
}

// ---- showing and copying a saved secret: the PIN, then 30 seconds ----

const revealFor = 30 * time.Second

type grant struct {
	server, which string
	until         time.Time
}

var reveals struct {
	sync.Mutex
	g []grant
}

// secretOf reads one saved secret of a server: password, vpnPass or passphrase.
func secretOf(v *servers.Server, which string) (string, error) {
	var out string
	switch which {
	case "password":
		out = v.Password
	case "vpnPass":
		out = v.VPNPass
	case "passphrase":
		out = v.Passphrase
	default:
		return "", errors.New("no such secret")
	}
	if out == "" {
		return "", errors.New("Nothing is saved: it is asked at each login.")
	}
	return out, nil
}

// RevealResult is a secret shown for 30 s, or why not.
type RevealResult struct {
	Secret  string `json:"secret,omitempty"`
	Until   int64  `json:"until,omitempty"` // Unix ms: hide it then
	Msg     string `json:"msg,omitempty"`   // a wrong PIN: tries left
	SignOut bool   `json:"signOut,omitempty"`
}

// RevealSecret shows a saved password after the PIN (requirement S5). Wrong PINs count as at the
// lock screen; the 5th ends the sign-in.
func (a *App) RevealSecret(serverID, which, pin string) RevealResult {
	s, err := a.unlocked()
	if err != nil {
		return RevealResult{Msg: err.Error()}
	}
	if !sixDigits(pin) {
		return RevealResult{Msg: "Use 6 digits."}
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return RevealResult{Msg: "That server isn't saved any more."}
	}
	if err := a.core.Acct.CheckPIN(pin); err != nil {
		var wpin *account.WrongPINError
		switch {
		case errors.As(err, &wpin):
			return RevealResult{Msg: wpin.Error()}
		case errors.Is(err, account.ErrSignInEnded):
			a.pinsEnded(err) // the vault closes; the password is needed
			return RevealResult{Msg: err.Error(), SignOut: true}
		}
		return RevealResult{Msg: err.Error()}
	}
	sec, err := secretOf(&it.Value, which)
	if err != nil {
		return RevealResult{Msg: err.Error()}
	}
	until := time.Now().Add(revealFor)
	reveals.Lock()
	reveals.g = append(reveals.g, grant{serverID, which, until})
	reveals.Unlock()
	s.Log.Info("account", it.Value.Name, fmt.Sprintf("Showed %s's saved %s for 30 s (PIN given)", it.Value.Name, secretName(which)))
	return RevealResult{Secret: sec, Until: until.UnixMilli()}
}

// pinsEnded locks after the 5th wrong PIN (the sign-in ended) and shows the sign-in page.
func (a *App) pinsEnded(err error) {
	if a.isOpen() {
		a.beforeLock()
	}
	a.mu.Lock()
	a.lockLocked("pins")
	scr := a.signInScreen(err.Error())
	a.mu.Unlock()
	a.emit("app:screen", scr)
}

func secretName(which string) string {
	return map[string]string{"password": "SSH password", "vpnPass": "VPN password", "passphrase": "key passphrase"}[which]
}

// CopySecret copies a secret shown in the last 30 s, and clears the clipboard 30 s later (if it still
// holds it).
func (a *App) CopySecret(serverID, which string) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	now := time.Now()
	ok := false
	reveals.Lock()
	keep := reveals.g[:0]
	for _, g := range reveals.g {
		if now.Before(g.until) {
			keep = append(keep, g)
			if g.server == serverID && g.which == which {
				ok = true
			}
		}
	}
	reveals.g = keep
	reveals.Unlock()
	if !ok {
		return errors.New("Show it with your PIN first.")
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return err
	}
	sec, err := secretOf(&it.Value, which)
	if err != nil {
		return err
	}
	if err := runtime.ClipboardSetText(a.ctx, sec); err != nil {
		return err
	}
	a.clearClipboardLater(sec)
	s.Log.Info("account", it.Value.Name, fmt.Sprintf("Copied %s's %s; the clipboard is cleared in 30 s", it.Value.Name, secretName(which)))
	return nil
}

func (a *App) clearClipboardLater(sec string) {
	time.AfterFunc(revealFor, func() {
		if cur, err := runtime.ClipboardGetText(a.ctx); err == nil && cur == sec {
			_ = runtime.ClipboardSetText(a.ctx, "")
		}
	})
}

// ---- SSH keys in the vault ----

// KeyView is a vault key.
type KeyView struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	FP      string   `json:"fp"`
	Created int64    `json:"created"`
	UsedBy  []string `json:"usedBy"`
}

// KeysView lists the vault's keys and the key files servers use.
type KeysView struct {
	Vault []KeyView `json:"vault"`
	Files []KeyView `json:"files"` // key files on this computer, with the servers using them
}

// SSHKeys lists the keys.
func (a *App) SSHKeys() (*KeysView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	keys, err := s.Book.Keys()
	if err != nil {
		return nil, err
	}
	srvs, err := s.Book.Servers()
	if err != nil {
		return nil, err
	}
	out := &KeysView{Vault: []KeyView{}, Files: []KeyView{}}
	for _, k := range keys {
		kv := KeyView{ID: k.ID, Name: k.Value.Name, Type: keyLabel(k.Value.Type), FP: k.Value.FP, Created: k.Value.Created, UsedBy: []string{}}
		for _, it := range srvs {
			if it.Value.Auth == servers.AuthKey && it.Value.KeyID == k.ID {
				kv.UsedBy = append(kv.UsedBy, it.Value.Name)
			}
		}
		out.Vault = append(out.Vault, kv)
	}
	files := map[string]*KeyView{}
	for _, it := range srvs {
		v := it.Value
		if v.Auth != servers.AuthKey || v.KeyID != "" || v.KeyPath == "" {
			continue
		}
		f := files[v.KeyPath]
		if f == nil {
			f = &KeyView{ID: v.KeyPath, Name: filepath.Base(v.KeyPath), Type: fileKeyType(v.KeyPath), UsedBy: []string{}}
			if b, err := os.ReadFile(expandHome(v.KeyPath) + ".pub"); err == nil {
				if pk, _, _, _, err := ssh.ParseAuthorizedKey(b); err == nil {
					f.FP = ssh.FingerprintSHA256(pk)
				}
			}
			files[v.KeyPath] = f
		}
		f.UsedBy = append(f.UsedBy, v.Name)
	}
	for _, f := range files {
		out.Files = append(out.Files, *f)
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Name < out.Files[j].Name })
	return out, nil
}

// NewSSHKey makes an ED25519 key in the vault.
func (a *App) NewSSHKey(name string) (*KeyView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	k, err := servers.NewEd25519(name, "srt-studio@"+host)
	if err != nil {
		return nil, err
	}
	id, err := s.Book.SaveKey("", k)
	if err != nil {
		return nil, plainField(err)
	}
	s.Log.Info("account", "", "Made a new ED25519 key in the vault: "+k.Name+" ("+k.FP+")")
	return &KeyView{ID: id, Name: k.Name, Type: keyLabel(k.Type), FP: k.FP, Created: k.Created, UsedBy: []string{}}, nil
}

func plainField(err error) error {
	var fe *servers.FieldError
	if errors.As(err, &fe) {
		return errors.New(fe.Msg)
	}
	return err
}

// ImportResult is a key read from a file, or that it needs its passphrase.
type ImportResult struct {
	Key        *KeyView `json:"key,omitempty"`
	Passphrase bool     `json:"passphrase,omitempty"` // ask for it, then call again
	Msg        string   `json:"msg,omitempty"`
}

// ImportSSHKey copies a private key file into the vault (with its passphrase, when it has one).
func (a *App) ImportSSHKey(path, name, passphrase string) ImportResult {
	s, err := a.unlocked()
	if err != nil {
		return ImportResult{Msg: err.Error()}
	}
	data, err := os.ReadFile(expandHome(path))
	if err != nil {
		return ImportResult{Msg: "The file can't be read: " + err.Error()}
	}
	defer func() {
		for i := range data {
			data[i] = 0
		}
	}()
	if name == "" {
		name = filepath.Base(path)
	}
	k, err := servers.ParseKey(name, data, passphrase)
	if errors.Is(err, servers.ErrNeedPassphrase) {
		return ImportResult{Passphrase: true}
	}
	if err != nil {
		return ImportResult{Msg: err.Error()}
	}
	id, err := s.Book.SaveKey("", k)
	if err != nil {
		return ImportResult{Msg: plainField(err).Error()}
	}
	s.Log.Info("account", "", "Imported the key "+k.Name+" ("+k.FP+") into the vault")
	return ImportResult{Key: &KeyView{ID: id, Name: k.Name, Type: keyLabel(k.Type), FP: k.FP, Created: k.Created, UsedBy: []string{}}}
}

// CopyPublicKey copies a vault key's public line (nothing secret: no clearing).
func (a *App) CopyPublicKey(id string) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	k, err := vault.Get[servers.SSHKey](s.Vault, servers.KindKey, id)
	if err != nil {
		return err
	}
	return runtime.ClipboardSetText(a.ctx, k.Value.Pub)
}

// RemoveSSHKey deletes a vault key no server uses. The person chose it; the window asked first.
func (a *App) RemoveSSHKey(id string) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	k, err := vault.Get[servers.SSHKey](s.Vault, servers.KindKey, id)
	if err != nil {
		return err
	}
	if err := s.Book.RemoveKey(id); err != nil {
		return err
	}
	s.Log.Info("account", "", "Removed the key "+k.Value.Name+" from the vault")
	return nil
}

// InstallKey adds a vault key to a server's authorized_keys (over its connection, opening it if
// needed), then logs in with the key alone to prove it works. Nothing about the server's login
// changes until UseKey.
func (a *App) InstallKey(testID, serverID, keyID string) TestResult {
	s, err := a.unlocked()
	if err != nil {
		return TestResult{Msg: err.Error()}
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return TestResult{Msg: "That server isn't saved any more."}
	}
	k, err := vault.Get[servers.SSHKey](s.Vault, servers.KindKey, keyID)
	if err != nil {
		return TestResult{Msg: "That key isn't in the vault any more."}
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	l, err := a.pool.Get(ctx, s, it, ui{a.terms, testID, ctx})
	if err != nil {
		return stepResult(err)
	}
	defer l.Release()
	ui{a.terms, testID, ctx}.Step(stepInstall, "start", "adding "+k.Value.Name+" to ~/.ssh/authorized_keys")
	script := `umask 077; read -r K || exit 3; mkdir -p "$HOME/.ssh" && touch "$HOME/.ssh/authorized_keys" && ` +
		`{ grep -qxF -- "$K" "$HOME/.ssh/authorized_keys" || printf '%s\n' "$K" >> "$HOME/.ssh/authorized_keys"; }`
	var out bytes.Buffer
	if err := xfer.SSHExec(l.Conn.Client.Client)(ctx, "sh -c '"+strings.ReplaceAll(script, "'", `'\''`)+"'",
		strings.NewReader(k.Value.Pub+"\n"), &out); err != nil {
		msg := "The key couldn't be added: " + strings.TrimSpace(err.Error())
		ui{a.terms, testID, ctx}.Step(stepInstall, "fail", msg)
		return TestResult{Step: string(stepInstall), Msg: msg, Hint: "Check that your home folder on the server is yours and not full."}
	}
	ui{a.terms, testID, ctx}.Step(stepInstall, "ok", "in ~/.ssh/authorized_keys")
	// prove it: a second login with the key alone
	v := it.Value
	v.Auth, v.KeyID, v.KeyPath, v.KeyPEM, v.Password, v.Passphrase = servers.AuthKey, keyID, "", "", "", ""
	if v.AskRoute { // the same way as the login just made: office or away isn't asked twice
		v.AskRoute = false
		if l.Conn.VPN == "" {
			v.VPN = ""
		}
	}
	ui{a.terms, testID, ctx}.Step(stepKeyLogin, "start", "logging in with "+k.Value.Name+" only")
	tctx, tcancel := context.WithTimeout(ctx, time.Minute)
	defer tcancel()
	c, err := s.DialServer(tctx, vault.Item[servers.Server]{Value: v}, &core.Unattended{})
	if err != nil {
		msg := "The key was added, but the login with it failed: " + err.Error()
		ui{a.terms, testID, ctx}.Step(stepKeyLogin, "fail", msg)
		return TestResult{Step: string(stepKeyLogin), Msg: msg, Hint: "The server may not allow keys (PubkeyAuthentication), or ~/.ssh may be open to others."}
	}
	c.Client.Close()
	ui{a.terms, testID, ctx}.Step(stepKeyLogin, "ok", "the key works")
	s.Log.OK("ssh", v.Name, "Installed the key "+k.Value.Name+" on "+v.Name+"; a login with it alone works")
	return TestResult{OK: true}
}

const (
	stepInstall  sshx.Step = "Install"
	stepKeyLogin sshx.Step = "Key login"
)

func stepResult(err error) TestResult {
	var se *sshx.StepError
	if errors.As(err, &se) {
		return TestResult{Step: string(se.Step), Msg: se.Msg, Hint: se.Hint}
	}
	return TestResult{Msg: err.Error()}
}

// UseKey makes a server log in with a vault key from now on; forget drops its saved password.
func (a *App) UseKey(serverID, keyID string, forget bool) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return err
	}
	k, err := vault.Get[servers.SSHKey](s.Vault, servers.KindKey, keyID)
	if err != nil {
		return err
	}
	v := it.Value
	v.Auth, v.KeyID, v.KeyPath, v.KeyPEM, v.Passphrase = servers.AuthKey, keyID, "", "", ""
	if forget {
		v.Password = ""
	}
	if _, err := s.Book.Save(it.ID, v); err != nil {
		return plainField(err)
	}
	what := "logs in with the key " + k.Value.Name + " now"
	if forget {
		what += "; its saved password was removed"
	}
	s.Log.Info("app", v.Name, v.Name+" "+what)
	return nil
}

// ---- known host keys ----

// HostKeyView is a saved server's host key as known_hosts has it, and a change waiting to be checked.
type HostKeyView struct {
	Server  string          `json:"server"`
	Name    string          `json:"name"`
	Addr    string          `json:"addr"`
	Known   []sshx.KnownKey `json:"known"`
	Changed *HostKeyChange  `json:"changed,omitempty"`
}

// HostKeysView lists them, with how many match.
type HostKeysView struct {
	Rows  []HostKeyView `json:"rows"`
	Match int           `json:"match"`
	File  string        `json:"file"`
}

// HostKeys lists every saved server's known host key.
func (a *App) HostKeys() (*HostKeysView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	srvs, err := s.Book.Servers()
	if err != nil {
		return nil, err
	}
	out := &HostKeysView{Rows: []HostKeyView{}, File: core.KnownHosts()}
	for _, it := range srvs {
		v := it.Value
		known, _ := sshx.KnownKeys(core.KnownHosts(), v.Host, v.PortOr22())
		r := HostKeyView{Server: it.ID, Name: v.Name, Addr: v.Addr(), Known: known}
		if r.Known == nil {
			r.Known = []sshx.KnownKey{}
		}
		if c, err := vault.Get[HostKeyChange](s.Vault, kindHostKey, hostKeyID(it.ID)); err == nil {
			still := false
			for _, k := range known {
				if k.FP == c.Value.OldFP {
					still = true
				}
			}
			if still {
				cv := c.Value
				r.Changed = &cv
			} else {
				_ = s.Vault.Delete(hostKeyID(it.ID)) // fixed outside the app meanwhile
			}
		}
		if len(known) > 0 && r.Changed == nil {
			out.Match++
		}
		out.Rows = append(out.Rows, r)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		if (out.Rows[i].Changed != nil) != (out.Rows[j].Changed != nil) {
			return out.Rows[i].Changed != nil
		}
		return strings.ToLower(out.Rows[i].Name) < strings.ToLower(out.Rows[j].Name)
	})
	return out, nil
}

// TrustHostKey trusts a server's new host key after you compared it, with your PIN: the old line
// leaves known_hosts and the new key is added.
func (a *App) TrustHostKey(serverID, pin string) RevealResult {
	s, err := a.unlocked()
	if err != nil {
		return RevealResult{Msg: err.Error()}
	}
	if !sixDigits(pin) {
		return RevealResult{Msg: "Use 6 digits."}
	}
	c, err := vault.Get[HostKeyChange](s.Vault, kindHostKey, hostKeyID(serverID))
	if err != nil {
		return RevealResult{Msg: "No changed key is waiting for this server."}
	}
	if err := a.core.Acct.CheckPIN(pin); err != nil {
		var wpin *account.WrongPINError
		switch {
		case errors.As(err, &wpin):
			return RevealResult{Msg: wpin.Error()}
		case errors.Is(err, account.ErrSignInEnded):
			a.pinsEnded(err)
			return RevealResult{Msg: err.Error(), SignOut: true}
		}
		return RevealResult{Msg: err.Error()}
	}
	v := c.Value
	if err := sshx.ReplaceHostKey(core.KnownHosts(), v.Host, v.Port, v.OldFP, v.NewKey); err != nil {
		return RevealResult{Msg: "known_hosts couldn't be changed: " + err.Error()}
	}
	_ = s.Vault.Delete(hostKeyID(serverID))
	name := v.Host
	if it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID); err == nil {
		name = it.Value.Name
	}
	s.Log.Warn("ssh", name, fmt.Sprintf("You trusted %s's new host key %s %s (it was %s); known_hosts was changed", name, keyLabel(v.NewType), v.NewFP, v.OldFP))
	a.emit("health:changed", serverID)
	return RevealResult{}
}
