//go:build desktop

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"srtstudio/internal/core"
	"srtstudio/internal/display"
	"srtstudio/internal/private"
	"srtstudio/internal/servers"
	"srtstudio/internal/vault"
)

// Remote display (M8): a server's desktop, RDP or VNC, in this computer's own viewer (Remmina,
// Remote Desktop Connection, TigerVNC). The viewer reaches only 127.0.0.1:Local; a tunnel inside the
// server's SSH connection carries it to Host:Port as the server sees it, so the desktop's port stays
// closed to the network and reaching it takes the PIN, the SSH login (and the VPN) first. The
// desktop's password is never saved: the viewer asks for it each time.
//
// The viewer's window is not the app's, so the lock can't cover it: when the app locks, signs out or
// quits, the tunnel closes and the desktop goes with it. A viewer the app started for this display
// alone (mstsc, TigerVNC) is closed too. The tunnel also closes by itself once the viewer has
// disconnected, or never connected.

const displayFID = "display" // the display's tunnel, among the forwards

// displayIdle is how long the tunnel stays with no viewer connected before it closes, and
// displayFirst how long it waits for the first one. The smoke test's build shortens them.
var (
	displayIdle  = 30 * time.Second
	displayFirst = 3 * time.Minute
)

type displays struct {
	mu   sync.Mutex
	runs map[string]*dispRun // by server id
}

type dispRun struct {
	serverID string
	name     string
	d        servers.Display
	viewer   string
	since    time.Time
	proc     *os.Process // a viewer that is this display's alone, or nil
	base     int64       // the tunnel's links so far when the viewer started
	done     chan struct{}
	once     sync.Once
}

func (r *dispRun) end() { r.once.Do(func() { close(r.done) }) }

// DisplayView is a server's remote display for the window.
type DisplayView struct {
	Set    bool   `json:"set"` // the server has one
	Kind   string `json:"kind,omitempty"`
	Label  string `json:"label,omitempty"` // RDP or VNC
	Host   string `json:"host,omitempty"`
	Port   int    `json:"port,omitempty"` // as saved: 0 is the usual one
	Target string `json:"target,omitempty"`
	User   string `json:"user,omitempty"`
	Local  int    `json:"local,omitempty"`

	On     bool   `json:"on"`
	Since  int64  `json:"since,omitempty"`
	Viewer string `json:"viewer,omitempty"`
	Links  int    `json:"links"` // viewer connections open now
	State  string `json:"state,omitempty"`
	Msg    string `json:"msg,omitempty"`
}

// Display is a server's remote display and what it is doing.
func (a *App) Display(serverID string) (DisplayView, error) {
	s, err := a.unlocked()
	if err != nil {
		return DisplayView{}, err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return DisplayView{}, errors.New("That server isn't saved any more.")
	}
	return a.displayView(it), nil
}

func (a *App) displayView(it vault.Item[servers.Server]) DisplayView {
	d := it.Value.Display
	if d == nil {
		return DisplayView{}
	}
	v := DisplayView{Set: true, Kind: d.Kind, Label: d.KindLabel(), Host: d.Host, Port: d.Port, Target: d.Target(), User: d.User, Local: d.Local}
	a.disp.mu.Lock()
	r := a.disp.runs[it.ID]
	a.disp.mu.Unlock()
	if r != nil {
		v.On, v.Since, v.Viewer = true, r.since.UnixMilli(), r.viewer
		if fr := a.fwd.run(it.ID, displayFID); fr != nil {
			v.Links = int(fr.open.Load())
			fr.mu.Lock()
			v.State, v.Msg = fr.state, fr.msg
			fr.mu.Unlock()
		}
	}
	return v
}

// DisplayForm is a remote display being set. Kind "" removes it.
type DisplayForm struct {
	Kind string `json:"kind"`
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
}

// DisplaySave is the answer to SaveDisplay.
type DisplaySave struct {
	Field   string       `json:"field,omitempty"`
	Msg     string       `json:"msg,omitempty"`
	Display *DisplayView `json:"display,omitempty"`
}

// SaveDisplay sets, changes or (kind "") removes a server's remote display. An open display whose
// target changed closes.
func (a *App) SaveDisplay(serverID string, f DisplayForm) DisplaySave {
	s, err := a.unlocked()
	if err != nil {
		return DisplaySave{Msg: err.Error()}
	}
	serversMu.Lock()
	defer serversMu.Unlock()
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return DisplaySave{Msg: "That server isn't saved any more."}
	}
	srv := it.Value
	old := srv.Display
	if f.Kind == "" {
		if old == nil {
			v := a.displayView(it)
			return DisplaySave{Display: &v}
		}
		a.closeDisplay(serverID, "its remote display was removed")
		srv.Display = nil
		if _, err := s.Book.Save(it.ID, srv); err != nil {
			return DisplaySave{Msg: err.Error()}
		}
		it.Value = srv
		s.Log.Info("ssh", srv.Name, "Removed the remote display")
		a.emitDisp(serverID)
		v := a.displayView(it)
		return DisplaySave{Display: &v}
	}
	nd := servers.Display{Kind: f.Kind, Host: f.Host, Port: f.Port, User: f.User}
	if old != nil && old.Kind == nd.Kind {
		nd.Local = old.Local // the viewer remembers the desktop's certificate by this address
	} else {
		nd.Local = a.FreeLocalPort(map[string]int{servers.DisplayRDP: 13389, servers.DisplayVNC: 15900}[nd.Kind])
	}
	if nd.Local == 0 {
		nd.Local = 13389
	}
	for _, fw := range srv.Forwards { // the first free port could be a forward's that is off
		if fw.Local == nd.Local {
			nd.Local = a.FreeLocalPort(nd.Local + 1)
		}
	}
	srv.Display = &nd
	if _, err := s.Book.Save(it.ID, srv); err != nil {
		var fe *servers.FieldError
		if errors.As(err, &fe) {
			return DisplaySave{Field: fe.Field, Msg: fe.Msg}
		}
		return DisplaySave{Msg: err.Error()}
	}
	saved, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return DisplaySave{Msg: err.Error()}
	}
	d := saved.Value.Display
	if old != nil && (old.Kind != d.Kind || old.Target() != d.Target() || old.Local != d.Local || old.User != d.User) {
		a.closeDisplay(serverID, "its settings changed")
	}
	what := "Set"
	if old != nil {
		what = "Changed"
	}
	s.Log.Info("ssh", srv.Name, fmt.Sprintf("%s the remote display: %s to %s, through 127.0.0.1:%d", what, d.KindLabel(), d.Target(), d.Local))
	a.emitDisp(serverID)
	v := a.displayView(saved)
	return DisplaySave{Display: &v}
}

// OpenDisplay opens the server's desktop in this computer's viewer: it starts the tunnel (opening
// the SSH connection when there is none, with its steps and questions shown under paneID), checks
// that the desktop answers on the server, then starts the viewer. It answers the viewer's name.
func (a *App) OpenDisplay(paneID, serverID string) (string, error) {
	s, err := a.unlocked()
	if err != nil {
		return "", err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return "", errors.New("That server isn't saved any more.")
	}
	d := it.Value.Display
	if d == nil {
		return "", errors.New(it.Value.Name + " has no remote display. Set one on its page first.")
	}
	dir := filepath.Join(core.DataDir(), "display")
	if err := private.Dir(dir); err != nil {
		return "", fmt.Errorf("The display's folder can't be made: %v", err)
	}
	cmd, err := display.Plan(display.Want{Kind: d.Kind, Title: it.Value.Name, User: d.User, Port: d.Local, ID: it.ID}, dir)
	if errors.Is(err, display.ErrNoViewer) {
		return "", errors.New(display.NoViewerHelp(d.Kind, goruntime.GOOS))
	}
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	var u core.UI
	if paneID != "" {
		u = ui{a.terms, paneID, ctx}
	}
	f := servers.Forward{ID: displayFID, Name: "Remote display", Local: d.Local, Host: d.Host, Port: d.PortOrDefault()}
	if err := a.startForward(ctx, s, it, f, u); err != nil {
		return "", err
	}
	fr := a.fwd.run(it.ID, displayFID)
	if fr == nil {
		return "", errors.New("The display's tunnel stopped.")
	}
	if err := probeDisplay(ctx, fr, d, it.Value.Name); err != nil {
		a.disp.mu.Lock()
		running := a.disp.runs[it.ID] != nil
		a.disp.mu.Unlock()
		if !running {
			a.fwd.stop(it.ID, displayFID)
		}
		s.Log.Error("ssh", it.Value.Name, err.Error())
		a.emitDisp(serverID)
		return "", err
	}

	// the viewer: started again when the display is open already (its window was closed or hidden)
	base := fr.total.Load()
	c := exec.Command(cmd.Path, cmd.Args...)
	if err := c.Start(); err != nil {
		a.disp.mu.Lock()
		running := a.disp.runs[it.ID] != nil
		a.disp.mu.Unlock()
		if !running {
			a.fwd.stop(it.ID, displayFID)
		}
		return "", fmt.Errorf("%s didn't start: %v", cmd.Viewer, err)
	}
	r := &dispRun{serverID: it.ID, name: it.Value.Name, d: *d, viewer: cmd.Viewer, since: time.Now(), done: make(chan struct{}), base: base}
	if cmd.Dedicated {
		r.proc = c.Process
	}
	a.disp.mu.Lock()
	if a.disp.runs == nil {
		a.disp.runs = map[string]*dispRun{}
	}
	prev := a.disp.runs[it.ID]
	if prev != nil {
		r.since = prev.since
		prev.end()
		if prev.proc != nil {
			_ = prev.proc.Kill()
		}
	}
	a.disp.runs[it.ID] = r
	a.disp.mu.Unlock()
	go func() {
		_ = c.Wait()
		if cmd.Dedicated {
			a.closeRun(r, "its viewer closed")
		}
	}()
	go a.watchDisplay(r)
	s.Log.OK("ssh", it.Value.Name, fmt.Sprintf("Remote display opened in %s: %s through 127.0.0.1:%d to %s, inside the SSH connection", cmd.Viewer, d.KindLabel(), d.Local, d.Target()))
	a.emitDisp(serverID)
	return cmd.Viewer, nil
}

// probeDisplay checks that something answers on the desktop's port, as the server sees it.
func probeDisplay(ctx context.Context, fr *fwdRun, d *servers.Display, name string) error {
	l, err := fr.client()
	if err != nil {
		return fmt.Errorf("No connection to %s: %v", name, err)
	}
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, err := l.Conn.Client.DialContext(pctx, "tcp", d.Target())
	if err != nil {
		if strings.Contains(err.Error(), "prohibited") {
			return errors.New(name + "'s SSH server doesn't allow tunnels (AllowTcpForwarding is off), so the display can't reach it.")
		}
		how := "turn on Remote Desktop there (Ubuntu: Settings › System › Remote Desktop; Windows: Settings › System › Remote Desktop)"
		if d.Kind == servers.DisplayVNC {
			how = "start a VNC server there"
		}
		return fmt.Errorf("Nothing answers on %s as %s sees it: %s, or check the port.", d.Target(), name, how)
	}
	c.Close()
	return nil
}

// watchDisplay closes the tunnel once the viewer has gone: no connection for displayIdle after it
// had one, or none at all within displayFirst.
func (a *App) watchDisplay(r *dispRun) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	busy := time.Now()
	had := false
	seen := r.base // links so far, at the last look: one that came and went between looks counts too
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
		}
		fr := a.fwd.run(r.serverID, displayFID)
		if fr == nil {
			a.closeRun(r, "its tunnel stopped")
			return
		}
		total := fr.total.Load()
		if fr.open.Load() > 0 || total != seen {
			busy, had, seen = time.Now(), true, total
			continue
		}
		switch {
		case had && time.Since(busy) >= displayIdle:
			a.closeRun(r, "the viewer disconnected")
			return
		case !had && time.Since(r.since) >= displayFirst:
			a.closeRun(r, "the viewer didn't connect")
			return
		}
	}
}

// CloseDisplay closes a server's remote display: its tunnel, and a viewer started for it alone.
func (a *App) CloseDisplay(serverID string) {
	a.closeDisplay(serverID, "you closed it")
}

func (a *App) closeDisplay(serverID, why string) bool {
	a.disp.mu.Lock()
	r := a.disp.runs[serverID]
	a.disp.mu.Unlock()
	if r == nil {
		if a.fwd.stop(serverID, displayFID) { // a tunnel left from a failed start
			a.emitDisp(serverID)
		}
		return false
	}
	return a.closeRun(r, why)
}

// closeRun ends one display, unless a newer one took its place.
func (a *App) closeRun(r *dispRun, why string) bool {
	a.disp.mu.Lock()
	if a.disp.runs[r.serverID] != r {
		a.disp.mu.Unlock()
		return false
	}
	delete(a.disp.runs, r.serverID)
	a.disp.mu.Unlock()
	r.end()
	if r.proc != nil {
		_ = r.proc.Kill()
	}
	a.fwd.stop(r.serverID, displayFID)
	if c := a.core; c != nil {
		c.Log.Info("ssh", r.name, "Remote display closed: "+why)
	}
	a.emitDisp(r.serverID)
	return true
}

// closeDisplays closes every remote display (lock, sign-out, quit).
func (a *App) closeDisplays(why string) {
	a.disp.mu.Lock()
	all := make([]*dispRun, 0, len(a.disp.runs))
	for _, r := range a.disp.runs {
		all = append(all, r)
	}
	a.disp.mu.Unlock()
	for _, r := range all {
		a.closeRun(r, why)
	}
}

func (a *App) emitDisp(serverID string) { a.emit("disp:update", serverID) }
