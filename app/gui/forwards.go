//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"srtstudio/internal/core"
	"srtstudio/internal/servers"
	"srtstudio/internal/vault"
)

// Port forwards (requirement C8): 127.0.0.1:local on this computer to host:port as the server sees
// it, inside the server's shared SSH connection, so there is no second login. A forward listens
// only on this computer. It keeps the connection open while it runs, and after a drop it takes the
// next connection to the server (reconnecting by itself, like transfers, when that is on).

type forwards struct {
	mu   sync.Mutex
	runs map[string]*fwdRun // by server id + "/" + forward id
}

type fwdRun struct {
	a        *App
	serverID string
	name     string // the server's
	f        servers.Forward
	ln       net.Listener
	ctx      context.Context
	cancel   context.CancelFunc
	since    time.Time
	bytes    atomic.Int64
	open     atomic.Int32 // links open now
	total    atomic.Int64 // links so far

	mu    sync.Mutex
	lease *core.Lease
	conns map[net.Conn]bool
	state string // on, waiting (no connection now) or no-answer (nothing listens on the target)
	msg   string
}

func fwdKey(serverID, fid string) string { return serverID + "/" + fid }

// FwdView is one forward for the window.
type FwdView struct {
	servers.Forward
	On      bool   `json:"on"`
	State   string `json:"state,omitempty"` // on, waiting, no-answer
	Msg     string `json:"msg,omitempty"`
	Since   int64  `json:"since,omitempty"`
	Open    int    `json:"open"`  // links open now
	Total   int64  `json:"total"` // links since it started
	Bytes   int64  `json:"bytes"`
	URL     string `json:"url"`               // http://127.0.0.1:local/
	Running string `json:"running,omitempty"` // another server's forward has this local port now
}

// Forwards lists a server's forwards, with what each is doing now.
func (a *App) Forwards(serverID string) ([]FwdView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return nil, errors.New("That server isn't saved any more.")
	}
	return a.fwdViews(it), nil
}

func (a *App) fwdViews(it vault.Item[servers.Server]) []FwdView {
	out := []FwdView{}
	a.fwd.mu.Lock()
	defer a.fwd.mu.Unlock()
	for _, f := range it.Value.Forwards {
		v := FwdView{Forward: f, URL: fmt.Sprintf("http://127.0.0.1:%d/", f.Local)}
		if r := a.fwd.runs[fwdKey(it.ID, f.ID)]; r != nil {
			r.mu.Lock()
			v.On, v.State, v.Msg = true, r.state, r.msg
			r.mu.Unlock()
			v.Since, v.Open, v.Total, v.Bytes = r.since.UnixMilli(), int(r.open.Load()), r.total.Load(), r.bytes.Load()
		} else {
			for _, r := range a.fwd.runs {
				if r.f.Local == f.Local {
					v.Running = r.name
				}
			}
		}
		out = append(out, v)
	}
	return out
}

// FwdForm is a forward being added or changed.
type FwdForm struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Local int    `json:"local"`
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Auto  bool   `json:"auto"`
}

// FwdSave is the answer to SaveForward.
type FwdSave struct {
	Field    string    `json:"field,omitempty"`
	Msg      string    `json:"msg,omitempty"`
	ID       string    `json:"id,omitempty"`
	Forwards []FwdView `json:"forwards,omitempty"`
}

// SaveForward adds a forward (no id) or changes one. A running forward that changed starts again.
func (a *App) SaveForward(serverID string, f FwdForm) FwdSave {
	s, err := a.unlocked()
	if err != nil {
		return FwdSave{Msg: err.Error()}
	}
	serversMu.Lock()
	defer serversMu.Unlock()
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return FwdSave{Msg: "That server isn't saved any more."}
	}
	nf := servers.Forward{ID: f.ID, Name: f.Name, Local: f.Local, Host: f.Host, Port: f.Port, Auto: f.Auto}
	if err := nf.Check(); err != nil {
		var fe *servers.FieldError
		if errors.As(err, &fe) {
			return FwdSave{Field: fe.Field, Msg: fe.Msg}
		}
		return FwdSave{Msg: err.Error()}
	}
	srv := it.Value
	list := append([]servers.Forward{}, srv.Forwards...)
	var was *servers.Forward
	if nf.ID == "" {
		if len(list) >= 32 {
			return FwdSave{Msg: "A server keeps at most 32 forwards."}
		}
		nf.ID = newID()
		list = append(list, nf)
	} else {
		i := indexFwd(list, nf.ID)
		if i < 0 {
			return FwdSave{Msg: "That forward isn't saved any more."}
		}
		old := list[i]
		was = &old
		list[i] = nf
	}
	srv.Forwards = list
	if _, err := s.Book.Save(it.ID, srv); err != nil {
		var fe *servers.FieldError
		if errors.As(err, &fe) {
			return FwdSave{Field: fe.Field, Msg: fe.Msg}
		}
		return FwdSave{Msg: err.Error()}
	}
	it.Value = srv
	restart := false
	if was != nil && (was.Local != nf.Local || was.Host != nf.Host || was.Port != nf.Port) {
		restart = a.fwd.stop(it.ID, nf.ID)
	}
	what := "Added"
	if was != nil {
		what = "Changed"
	}
	s.Log.Info("ssh", srv.Name, fmt.Sprintf("%s the port forward %s: this computer's port %d to %s", what, fwdName(nf), nf.Local, nf.Target()))
	if restart {
		if err := a.startForward(context.Background(), s, it, nf, nil); err != nil {
			a.emitFwd(it.ID)
			return FwdSave{ID: nf.ID, Msg: err.Error(), Forwards: a.fwdViews(it)}
		}
	}
	a.emitFwd(it.ID)
	return FwdSave{ID: nf.ID, Forwards: a.fwdViews(it)}
}

// serversMu orders changes to a server's saved profile made from different places (forwards, pins).
var serversMu sync.Mutex

func indexFwd(list []servers.Forward, id string) int {
	for i := range list {
		if list[i].ID == id {
			return i
		}
	}
	return -1
}

func fwdName(f servers.Forward) string {
	if f.Name != "" {
		return f.Name
	}
	return strconv.Itoa(f.Port)
}

// RemoveForward stops a forward and deletes it from the server.
func (a *App) RemoveForward(serverID, fid string) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	serversMu.Lock()
	defer serversMu.Unlock()
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return errors.New("That server isn't saved any more.")
	}
	i := indexFwd(it.Value.Forwards, fid)
	if i < 0 {
		return nil
	}
	f := it.Value.Forwards[i]
	a.fwd.stop(serverID, fid)
	srv := it.Value
	srv.Forwards = append(append([]servers.Forward{}, srv.Forwards[:i]...), srv.Forwards[i+1:]...)
	if _, err := s.Book.Save(it.ID, srv); err != nil {
		return err
	}
	s.Log.Info("ssh", srv.Name, "Removed the port forward "+fwdName(f))
	a.emitFwd(serverID)
	return nil
}

// StartForward starts a forward. When the server has no connection open, it opens one, with its
// steps and questions sent to the window under paneID.
func (a *App) StartForward(paneID, serverID, fid string) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return errors.New("That server isn't saved any more.")
	}
	i := indexFwd(it.Value.Forwards, fid)
	if i < 0 {
		return errors.New("That forward isn't saved any more.")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	var u core.UI
	if paneID != "" {
		u = ui{a.terms, paneID, ctx}
	}
	err = a.startForward(ctx, s, it, it.Value.Forwards[i], u)
	a.emitFwd(serverID)
	return err
}

// startForward listens on the local port, then takes the server's connection: the open one, or
// (with u) a new one.
func (a *App) startForward(ctx context.Context, s *core.Session, it vault.Item[servers.Server], f servers.Forward, u core.UI) error {
	key := fwdKey(it.ID, f.ID)
	a.fwd.mu.Lock()
	if a.fwd.runs == nil {
		a.fwd.runs = map[string]*fwdRun{}
	}
	if a.fwd.runs[key] != nil {
		a.fwd.mu.Unlock()
		return nil
	}
	for _, r := range a.fwd.runs {
		if r.f.Local == f.Local {
			a.fwd.mu.Unlock()
			return fmt.Errorf("Port %d on this computer is used by %s's forward %s now. Stop it, or choose another local port.", f.Local, r.name, fwdName(r.f))
		}
	}
	a.fwd.mu.Unlock()

	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(f.Local)))
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			return fmt.Errorf("Port %d on this computer is used by another program. Choose another local port for this forward.", f.Local)
		}
		return fmt.Errorf("Port %d on this computer can't be opened: %v", f.Local, err)
	}
	var lease *core.Lease
	if l, ok := a.pool.Hold(it.ID); ok {
		lease = l
	} else if u != nil {
		l, err := a.pool.Get(ctx, s, it, u)
		if err != nil {
			ln.Close()
			return err
		}
		lease = l
	} else {
		ln.Close()
		return fmt.Errorf("%s isn't connected: open a session first.", it.Value.Name)
	}
	rctx, cancel := context.WithCancel(context.Background())
	r := &fwdRun{a: a, serverID: it.ID, name: it.Value.Name, f: f, ln: ln, ctx: rctx, cancel: cancel, since: time.Now(),
		lease: lease, conns: map[net.Conn]bool{}, state: "on"}
	a.fwd.mu.Lock()
	if a.fwd.runs[key] != nil { // started meanwhile
		a.fwd.mu.Unlock()
		cancel()
		ln.Close()
		lease.Release()
		return nil
	}
	a.fwd.runs[key] = r
	a.fwd.mu.Unlock()
	go r.serve()
	s.Log.OK("ssh", it.Value.Name, fmt.Sprintf("Port forward %s on: 127.0.0.1:%d to %s, inside the SSH connection", fwdName(f), f.Local, f.Target()))
	return nil
}

// StopForward stops a forward. Links open through it close.
func (a *App) StopForward(serverID, fid string) {
	if a.fwd.stop(serverID, fid) {
		if c := a.core; c != nil {
			c.Log.Info("ssh", a.serverName(serverID), "Port forward stopped")
		}
	}
	a.emitFwd(serverID)
}

// run is a running forward, or nil.
func (fw *forwards) run(serverID, fid string) *fwdRun {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	return fw.runs[fwdKey(serverID, fid)]
}

func (fw *forwards) stop(serverID, fid string) bool {
	fw.mu.Lock()
	r := fw.runs[fwdKey(serverID, fid)]
	delete(fw.runs, fwdKey(serverID, fid))
	fw.mu.Unlock()
	if r == nil {
		return false
	}
	r.shut()
	return true
}

// stopAll stops every forward (sign-out, quit).
func (fw *forwards) stopAll() {
	fw.mu.Lock()
	all := fw.runs
	fw.runs = nil
	fw.mu.Unlock()
	for _, r := range all {
		r.shut()
	}
}

func (r *fwdRun) shut() {
	r.cancel()
	r.ln.Close()
	r.mu.Lock()
	l := r.lease
	r.lease = nil
	for c := range r.conns {
		c.Close()
	}
	r.mu.Unlock()
	if l != nil {
		l.Release()
	}
}

func (a *App) emitFwd(serverID string) { a.emit("fwd:update", serverID) }

func (r *fwdRun) set(state, msg string) {
	r.mu.Lock()
	changed := r.state != state || r.msg != msg
	r.state, r.msg = state, msg
	r.mu.Unlock()
	if changed {
		r.a.emitFwd(r.serverID)
	}
}

func (r *fwdRun) serve() {
	for {
		c, err := r.ln.Accept()
		if err != nil {
			return // stopped
		}
		go r.link(c)
	}
}

// client is the server's connection now: the one it has, or the next one after a drop.
func (r *fwdRun) client() (*core.Lease, error) {
	r.mu.Lock()
	l := r.lease
	r.mu.Unlock()
	if l != nil && !l.Conn.Client.Dropped() {
		return l, nil
	}
	if l != nil {
		r.mu.Lock()
		if r.lease == l {
			r.lease = nil
		}
		r.mu.Unlock()
		l.Release()
	}
	nl, ok := r.a.pool.Hold(r.serverID)
	if !ok {
		s, err := r.a.unlocked()
		if err != nil {
			return nil, errors.New("waiting for you to unlock the app")
		}
		r.a.mu.Lock()
		no := r.a.prefs.NoReconnect
		r.a.mu.Unlock()
		if no {
			return nil, errors.New("the link dropped; open a session to " + r.name + " again")
		}
		it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, r.serverID)
		if err != nil {
			return nil, errors.New("the server isn't saved any more")
		}
		ctx, cancel := context.WithTimeout(r.ctx, time.Minute)
		defer cancel()
		nl, err = r.a.pool.Get(ctx, s, it, &core.Unattended{})
		if err != nil {
			return nil, err
		}
	}
	r.mu.Lock()
	if r.ctx.Err() != nil {
		r.mu.Unlock()
		nl.Release()
		return nil, errors.New("stopped")
	}
	if r.lease != nil { // another link got one first
		r.mu.Unlock()
		nl.Release()
		return r.client()
	}
	r.lease = nl
	r.mu.Unlock()
	return nl, nil
}

func (r *fwdRun) link(c net.Conn) {
	r.mu.Lock()
	if r.ctx.Err() != nil {
		r.mu.Unlock()
		c.Close()
		return
	}
	r.conns[c] = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.conns, c)
		r.mu.Unlock()
		c.Close()
	}()
	l, err := r.client()
	if err != nil {
		r.set("waiting", "No connection to "+r.name+": "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
	rc, err := l.Conn.Client.DialContext(ctx, "tcp", r.f.Target())
	cancel()
	if err != nil {
		msg := fmt.Sprintf("Nothing answers on %s on %s.", r.f.Target(), r.name)
		if strings.Contains(err.Error(), "prohibited") {
			msg = r.name + "'s SSH server doesn't allow forwards (AllowTcpForwarding is off)."
		}
		r.set("no-answer", msg)
		return
	}
	r.set("on", "")
	r.open.Add(1)
	r.total.Add(1)
	r.a.emitFwd(r.serverID)
	r.mu.Lock()
	r.conns[rc] = true
	r.mu.Unlock()
	done := make(chan struct{}, 2)
	pipe := func(dst, src net.Conn) {
		n, _ := io.Copy(dst, src)
		r.bytes.Add(n)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			dst.Close()
		}
		done <- struct{}{}
	}
	go pipe(rc, c)
	go pipe(c, rc)
	<-done
	<-done
	rc.Close()
	r.mu.Lock()
	delete(r.conns, rc)
	r.mu.Unlock()
	r.open.Add(-1)
	r.a.emitFwd(r.serverID)
}

// autoForwards starts the forwards marked to start with a session, once the server is connected.
func (a *App) autoForwards(s *core.Session, serverID string) {
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return
	}
	n := 0
	for _, f := range it.Value.Forwards {
		if !f.Auto {
			continue
		}
		if err := a.startForward(context.Background(), s, it, f, nil); err != nil {
			s.Log.Warn("ssh", it.Value.Name, "The port forward "+fwdName(f)+" didn't start with the session: "+err.Error())
			continue
		}
		n++
	}
	if n > 0 {
		a.emitFwd(serverID)
	}
}

// OpenForward opens a forward's page in the browser, starting the forward first when it is off.
// For Jupyter it adds the server's token, read from Jupyter's own runtime file on the server, so
// the page opens signed in: one click.
func (a *App) OpenForward(paneID, serverID, fid string) (string, error) {
	if err := a.StartForward(paneID, serverID, fid); err != nil {
		return "", err
	}
	a.fwd.mu.Lock()
	r := a.fwd.runs[fwdKey(serverID, fid)]
	a.fwd.mu.Unlock()
	if r == nil {
		return "", errors.New("The forward stopped.")
	}
	u := fmt.Sprintf("http://127.0.0.1:%d/", r.f.Local)
	how := ""
	if l, err := r.client(); err == nil {
		if j, ok := jupyterFor(l, r.f.Port); ok {
			base := j.BaseURL
			if base == "" || base[0] != '/' {
				base = "/" + base
			}
			if !strings.HasSuffix(base, "/") {
				base += "/"
			}
			u = fmt.Sprintf("http://127.0.0.1:%d%s", r.f.Local, base)
			if j.Token != "" {
				u += "?token=" + j.Token
				how = " (signed in with Jupyter's token)"
			}
		}
	}
	runtime.BrowserOpenURL(a.ctx, u)
	if c := a.core; c != nil {
		c.Log.Info("ssh", r.name, fmt.Sprintf("Opened 127.0.0.1:%d in the browser%s", r.f.Local, how))
	}
	return strings.SplitN(u, "?", 2)[0], nil
}

type jupyterInfo struct {
	Port    int    `json:"port"`
	Token   string `json:"token"`
	BaseURL string `json:"base_url"`
	PID     int    `json:"pid"`
}

// jupyterFor finds the Jupyter server on port in its runtime folder on the server
// (~/.local/share/jupyter/runtime/jpserver-*.json, or nbserver-* for the classic notebook): the
// newest file wins, since an old one may be left from a Jupyter that crashed.
func jupyterFor(l *core.Lease, port int) (jupyterInfo, bool) {
	c, err := l.SFTP()
	if err != nil {
		return jupyterInfo{}, false
	}
	home, err := c.Getwd()
	if err != nil {
		return jupyterInfo{}, false
	}
	dir := path.Join(home, ".local/share/jupyter/runtime")
	ents, err := c.ReadDir(dir)
	if err != nil {
		return jupyterInfo{}, false
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].ModTime().After(ents[j].ModTime()) })
	for _, e := range ents {
		n := e.Name()
		if !(strings.HasPrefix(n, "jpserver-") || strings.HasPrefix(n, "nbserver-")) || !strings.HasSuffix(n, ".json") || e.Size() > 64<<10 {
			continue
		}
		f, err := c.Open(path.Join(dir, n))
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
		f.Close()
		var j jupyterInfo
		if json.Unmarshal(b, &j) == nil && j.Port == port {
			return j, true
		}
	}
	return jupyterInfo{}, false
}

// Listening is a port something listens on, on the server.
type Listening struct {
	Port  int    `json:"port"`
	Addr  string `json:"addr"`  // the address it listens on
	Proc  string `json:"proc"`  // the program, when the server says
	Guess string `json:"guess"` // what it likely is: Jupyter, TensorBoard…
	Saved bool   `json:"saved"` // a forward to it is saved already
}

// FindPorts lists the ports programs listen on, on the server (its connection must be open), so a
// forward can be added with one click.
func (a *App) FindPorts(serverID string) ([]Listening, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return nil, errors.New("That server isn't saved any more.")
	}
	l, ok := a.pool.Hold(serverID)
	if !ok {
		return nil, fmt.Errorf("%s isn't connected: open a session first.", it.Value.Name)
	}
	defer l.Release()
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	out, _ := l.Conn.Client.Output(ctx, "ss -Hltnp 2>/dev/null || netstat -ltnp 2>/dev/null", 256<<10)
	found := parseListening(string(out))
	if len(found) == 0 { // no ss or netstat there: the kernel's own list, read over the file channel
		found = procListening(l)
	}
	for i := range found {
		if j, ok := jupyterFor(l, found[i].Port); ok && j.Port > 0 {
			found[i].Guess = "Jupyter"
		}
		for _, f := range it.Value.Forwards {
			if f.Port == found[i].Port {
				found[i].Saved = true
			}
		}
	}
	return found, nil
}

// procListening reads /proc/net/tcp and tcp6 on the server: the ports in LISTEN state, without the
// programs' names.
func procListening(l *core.Lease) []Listening {
	c, err := l.SFTP()
	if err != nil {
		return nil
	}
	var b strings.Builder
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		fh, err := c.Open(f)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(fh, 4<<20))
		fh.Close()
		for _, line := range strings.Split(string(raw), "\n")[1:] {
			fs := strings.Fields(line)
			if len(fs) < 4 || fs[3] != "0A" { // 0A: LISTEN
				continue
			}
			addr, port := procAddr(fs[1])
			if port > 0 {
				fmt.Fprintf(&b, "LISTEN 0 0 %s:%d *:* \n", addr, port)
			}
		}
	}
	return parseListening(b.String())
}

// procAddr turns /proc/net/tcp's "0100007F:22B8" into 127.0.0.1 and 8888 (IPv6 shows as "::" or "::1").
func procAddr(s string) (string, int) {
	i := strings.IndexByte(s, ':')
	if i < 0 {
		return "", 0
	}
	p, err := strconv.ParseUint(s[i+1:], 16, 32)
	if err != nil {
		return "", 0
	}
	h := s[:i]
	switch len(h) {
	case 8:
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return "", 0
		}
		return fmt.Sprintf("%d.%d.%d.%d", v&0xff, v>>8&0xff, v>>16&0xff, v>>24), int(p)
	case 32:
		switch h {
		case "00000000000000000000000000000000":
			return "::", int(p)
		case "00000000000000000000000001000000":
			return "::1", int(p)
		}
		return "::", int(p)
	}
	return "", 0
}

var knownPorts = map[int]string{8888: "Jupyter", 8889: "Jupyter", 6006: "TensorBoard", 8501: "Streamlit", 7860: "Gradio",
	8265: "Ray dashboard", 5000: "Web app", 8000: "Web app", 8080: "Web app", 3000: "Web app", 9090: "Prometheus", 5432: "PostgreSQL",
	3306: "MySQL", 6379: "Redis", 27017: "MongoDB", 5601: "Kibana", 9200: "Elasticsearch", 8787: "RStudio", 4040: "Spark UI"}

func guessProc(proc string, port int) string {
	p := strings.ToLower(proc)
	switch {
	case strings.Contains(p, "jupyter"):
		return "Jupyter"
	case strings.Contains(p, "tensorboard"):
		return "TensorBoard"
	case strings.Contains(p, "streamlit"):
		return "Streamlit"
	case strings.Contains(p, "rserver"), strings.Contains(p, "rstudio"):
		return "RStudio"
	case strings.Contains(p, "postgres"):
		return "PostgreSQL"
	case strings.Contains(p, "mysqld"), strings.Contains(p, "mariadbd"):
		return "MySQL"
	case strings.Contains(p, "redis"):
		return "Redis"
	}
	return knownPorts[port]
}

// parseListening reads `ss -Hltnp` (or `netstat -ltnp`) lines. Ports below 1024 (system services)
// and SSH are left out.
func parseListening(out string) []Listening {
	byPort := map[int]*Listening{}
	for _, line := range strings.Split(out, "\n") {
		fs := strings.Fields(line)
		if len(fs) < 4 {
			continue
		}
		var local, procs string
		switch {
		case fs[0] == "LISTEN" && len(fs) >= 5: // ss: State Recv-Q Send-Q Local Peer [Process]
			local = fs[3]
			if len(fs) >= 6 {
				procs = strings.Join(fs[5:], " ")
			}
		case strings.HasPrefix(fs[0], "tcp") && len(fs) >= 6 && fs[5] == "LISTEN": // netstat
			local = fs[3]
			if len(fs) >= 7 {
				procs = fs[6]
			}
		default:
			continue
		}
		i := strings.LastIndex(local, ":")
		if i < 0 {
			continue
		}
		port, err := strconv.Atoi(local[i+1:])
		if err != nil || port < 1024 || port > 65535 {
			continue
		}
		addr := strings.Trim(local[:i], "[]")
		proc := ""
		if j := strings.Index(procs, `(("`); j >= 0 { // users:(("jupyter-lab",pid=1,fd=5))
			rest := procs[j+3:]
			if k := strings.Index(rest, `"`); k > 0 {
				proc = rest[:k]
			}
		} else if k := strings.Index(procs, "/"); k >= 0 { // netstat: 123/python3
			proc = procs[k+1:]
		}
		l := byPort[port]
		if l == nil {
			l = &Listening{Port: port, Addr: addr}
			byPort[port] = l
		}
		if l.Proc == "" {
			l.Proc = proc
		}
		if addr == "127.0.0.1" || addr == "::1" || addr == "localhost" {
			l.Addr = addr
		}
	}
	out2 := []Listening{}
	for _, l := range byPort {
		l.Guess = guessProc(l.Proc, l.Port)
		out2 = append(out2, *l)
	}
	sort.Slice(out2, func(i, j int) bool { return out2[i].Port < out2[j].Port })
	return out2
}

// FreeLocalPort is want when nothing on this computer uses it (and no forward has it), or the next
// free port after it.
func (a *App) FreeLocalPort(want int) int {
	if want < 1024 || want > 65535 {
		want = 8888
	}
	a.fwd.mu.Lock()
	used := map[int]bool{}
	for _, r := range a.fwd.runs {
		used[r.f.Local] = true
	}
	a.fwd.mu.Unlock()
	if s, err := a.unlocked(); err == nil {
		if all, err := s.Book.Servers(); err == nil {
			for _, it := range all {
				for _, f := range it.Value.Forwards {
					used[f.Local] = true
				}
				if d := it.Value.Display; d != nil {
					used[d.Local] = true
				}
			}
		}
	}
	for p := want; p <= 65535 && p < want+200; p++ {
		if used[p] {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)))
		if err != nil {
			continue
		}
		ln.Close()
		return p
	}
	return want
}

// connClosed is told when a server's connection closed: its running forwards wait for the next one.
func (fw *forwards) connClosed(c *core.Conn) {
	fw.mu.Lock()
	var hit []*fwdRun
	for _, r := range fw.runs {
		r.mu.Lock()
		if r.lease != nil && r.lease.Conn == c {
			hit = append(hit, r)
		}
		r.mu.Unlock()
	}
	fw.mu.Unlock()
	for _, r := range hit {
		r.mu.Lock()
		l := r.lease
		r.lease = nil
		r.mu.Unlock()
		if l != nil {
			l.Release()
		}
		r.set("waiting", "The link to "+r.name+" dropped: the forward waits for the next connection.")
	}
}

// connOpened is told when a server has a new connection: forwards that waited take it.
func (fw *forwards) connOpened(serverID string) {
	fw.mu.Lock()
	var hit []*fwdRun
	for _, r := range fw.runs {
		if r.serverID == serverID {
			hit = append(hit, r)
		}
	}
	fw.mu.Unlock()
	for _, r := range hit {
		r.mu.Lock()
		has := r.lease != nil
		r.mu.Unlock()
		if has {
			continue
		}
		if l, ok := r.a.pool.Hold(serverID); ok {
			r.mu.Lock()
			if r.lease == nil && r.ctx.Err() == nil {
				r.lease = l
				l = nil
			}
			r.mu.Unlock()
			if l != nil {
				l.Release()
			}
			r.set("on", "")
		}
	}
}
