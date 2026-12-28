//go:build desktop

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"srtstudio/internal/core"
	"srtstudio/internal/files"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
	"srtstudio/internal/xfer"
)

// Files: this computer on the left, one server on the right, over that server's shared connection
// (no second login), with the transfer queue below. Every call needs the open vault, except that
// transfers already queued go on behind the lock, like sessions.

type filesState struct {
	mu       sync.Mutex
	lease    *core.Lease
	server   vault.Item[servers.Server]
	remote   files.FS
	cancel   context.CancelFunc // a connect in progress
	paused   []string           // transfers paused because you left Files (Keep running is off)
	lastRTT  time.Duration
	lastStat time.Time
}

// stepFiles is the last step of opening a server in Files: its file channel.
const stepFiles sshx.Step = "Files"

// FilesHello is the server pane once it is connected.
type FilesHello struct {
	ServerID string   `json:"serverId"`
	Name     string   `json:"name"`
	Addr     string   `json:"addr"`
	User     string   `json:"user"`
	Route    string   `json:"route"`
	Kind     string   `json:"kind"`
	Home     string   `json:"home"`
	Start    string   `json:"start"`  // where it opens: the server's start folder, or home
	Reused   bool     `json:"reused"` // the server's connection was open already
	Pins     []string `json:"pins"`
}

// FilesConnect opens the server pane on a saved server: its shared connection (opened if needed,
// with the steps and questions sent to the window under paneID), then its file channel (SFTP).
func (a *App) FilesConnect(paneID, serverID string) (*FilesHello, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return nil, errors.New("That server isn't saved any more.")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.files.mu.Lock()
	if a.files.cancel != nil {
		a.files.cancel()
	}
	a.files.cancel = cancel
	a.files.mu.Unlock()
	defer cancel()

	u := ui{a.terms, paneID, ctx}
	lease, err := a.pool.Get(ctx, s, it, u)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("Cancelled.")
		}
		return nil, err
	}
	u.Step(stepFiles, "start", "opening the file channel (SFTP)")
	c, err := lease.SFTP()
	if err != nil {
		lease.Release()
		u.Step(stepFiles, "fail", err.Error())
		return nil, err
	}
	fs := files.Remote{C: c}
	home, err := fs.Home()
	if err != nil {
		lease.Release()
		return nil, errors.New("The server's file channel didn't answer: " + files.Plain(err))
	}
	u.Step(stepFiles, "ok", "SFTP ready · opens in "+home)
	a.files.mu.Lock()
	old := a.files.lease
	a.files.lease, a.files.server, a.files.remote = lease, it, fs
	a.files.cancel = nil
	a.files.mu.Unlock()
	if old != nil {
		old.Release()
	}
	v := it.Value
	h := &FilesHello{ServerID: it.ID, Name: v.Name, Addr: v.Addr(), User: v.User, Home: home, Start: home, Reused: lease.Reused, Pins: v.Pins}
	if v.StartDir != "" {
		if d, err := fs.Abs(v.StartDir); err == nil {
			if st, err := c.Stat(d); err == nil && st.IsDir() {
				h.Start = d
			}
		}
	}
	if lease.Conn.VPN != "" { // the route this connection takes (none when opened as Office)
		h.Route, h.Kind = lease.Conn.VPNProfile.Name, lease.Conn.VPNProfile.Kind
	}
	return h, nil
}

// FilesCancel stops a connect in progress.
func (a *App) FilesCancel() {
	a.files.mu.Lock()
	if a.files.cancel != nil {
		a.files.cancel()
	}
	a.files.mu.Unlock()
}

// FilesDisconnect lets the server pane go (the connection stays a while for others).
func (a *App) FilesDisconnect() { a.filesClose() }

func (a *App) filesClose() {
	a.files.mu.Lock()
	l := a.files.lease
	a.files.lease, a.files.remote = nil, nil
	if a.files.cancel != nil {
		a.files.cancel()
	}
	a.files.mu.Unlock()
	if l != nil {
		l.Release()
	}
}

func (a *App) side(side string) (files.FS, error) {
	if _, err := a.unlocked(); err != nil {
		return nil, err
	}
	if side == "local" {
		return files.Local{}, nil
	}
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	if a.files.remote == nil || a.files.lease == nil {
		return nil, errors.New("No server is open in Files.")
	}
	if a.files.lease.Conn.Client.Dropped() {
		return nil, errors.New("The link to " + a.files.server.Value.Name + " dropped. Open it again.")
	}
	return a.files.remote, nil
}

// DirView is one folder's listing.
type DirView struct {
	Path    string        `json:"path"`
	Entries []files.Entry `json:"entries"`
	Free    int64         `json:"free"`  // bytes free on that disk; -1 unknown
	Total   int64         `json:"total"` // the disk's size; -1 unknown
	Sep     string        `json:"sep"`
	Home    string        `json:"home"`
}

// ListDir lists a folder: side is "local" or "remote"; "" is the home folder.
func (a *App) ListDir(side, dir string) (*DirView, error) {
	f, err := a.side(side)
	if err != nil {
		return nil, err
	}
	home, _ := f.Home()
	if strings.TrimSpace(dir) == "" {
		dir = home
	}
	dir, err = f.Abs(dir)
	if err != nil {
		return nil, errors.New(files.Plain(err))
	}
	es, err := f.List(dir)
	if err != nil {
		return nil, fmt.Errorf("%s can't be opened: %s", dir, files.Plain(err))
	}
	free, total, _ := f.Free(dir)
	sep := "/"
	if !f.Remote() {
		sep = string(filepath.Separator)
	}
	return &DirView{Path: dir, Entries: es, Free: free, Total: total, Sep: sep, Home: home}, nil
}

// MakeDir makes a folder.
func (a *App) MakeDir(side, dir, name string) error {
	f, err := a.side(side)
	if err != nil {
		return err
	}
	if err := files.CheckName(name); err != nil {
		return err
	}
	if err := f.Mkdir(f.Join(dir, name)); err != nil {
		return errors.New(files.Plain(err))
	}
	return nil
}

// RenameItem renames one item in a folder. It never replaces another item.
func (a *App) RenameItem(side, dir, from, to string) error {
	f, err := a.side(side)
	if err != nil {
		return err
	}
	if err := files.CheckName(from); err != nil {
		return err
	}
	if err := files.CheckName(to); err != nil {
		return err
	}
	if from == to {
		return nil
	}
	if err := f.Rename(f.Join(dir, from), f.Join(dir, to)); err != nil {
		return errors.New(files.Plain(err))
	}
	return nil
}

// Measure is what a selection holds, for the delete question.
type Measure struct {
	Files int          `json:"files"`
	Dirs  int          `json:"dirs"`
	Links int          `json:"links"`
	Bytes int64        `json:"bytes"`
	More  bool         `json:"more"` // stopped counting at 100,000 files
	Trash bool         `json:"trash"`
	Each  []files.Tree `json:"each"`
}

// MeasureItems counts what a delete would take.
func (a *App) MeasureItems(side, dir string, names []string) (*Measure, error) {
	f, err := a.side(side)
	if err != nil {
		return nil, err
	}
	m := &Measure{Trash: !f.Remote()}
	for _, n := range names {
		t, more, err := files.Measure(f, dir, []string{n}, 100000)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", n, files.Plain(err))
		}
		m.Files, m.Dirs, m.Links, m.Bytes = m.Files+t.Files, m.Dirs+t.Dirs, m.Links+t.Links, m.Bytes+t.Bytes
		m.More = m.More || more
		m.Each = append(m.Each, t)
	}
	return m, nil
}

// DeleteResult says what a delete did.
type DeleteResult struct {
	Done   int    `json:"done"`
	Failed string `json:"failed,omitempty"` // the first item that couldn't go, and why
}

// DeleteItems deletes what the person confirmed: on this computer to the Trash, on the server for good.
func (a *App) DeleteItems(side, dir string, names []string) (*DeleteResult, error) {
	f, err := a.side(side)
	if err != nil {
		return nil, err
	}
	s, _ := a.unlocked()
	r := &DeleteResult{}
	for _, n := range names {
		if err := files.CheckName(n); err != nil {
			r.Failed = fmt.Sprintf("%s: %v", n, err)
			break
		}
		p := f.Join(dir, n)
		if f.Remote() {
			err = files.RemoveTree(f, p)
		} else {
			err = files.Trash(p)
			if errors.Is(err, files.ErrNoTrash) {
				r.Failed = fmt.Sprintf("%s can't go to %s (it is on a disk without one), so it was left where it is.", n, platform().Trash)
				break
			}
		}
		if err != nil {
			r.Failed = fmt.Sprintf("%s: %s", n, files.Plain(err))
			break
		}
		r.Done++
	}
	if s != nil && r.Done > 0 {
		where := "this computer (to " + platform().Trash + ")"
		server := ""
		if f.Remote() {
			a.files.mu.Lock()
			server = a.files.server.Value.Name
			a.files.mu.Unlock()
			where = server
		}
		s.Log.Info("files", server, fmt.Sprintf("Deleted %s in %s on %s", plural(r.Done, "item"), dir, where))
	}
	return r, nil
}

// TogglePin pins or unpins a server folder in Places. The pins live in the server's profile.
func (a *App) TogglePin(serverID, dir string) ([]string, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	serversMu.Lock()
	defer serversMu.Unlock()
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return nil, err
	}
	v := it.Value
	var pins []string
	found := false
	for _, p := range v.Pins {
		if p == dir {
			found = true
			continue
		}
		pins = append(pins, p)
	}
	if !found {
		pins = append(pins, dir)
	}
	if len(pins) > 20 {
		return nil, errors.New("At most 20 pinned folders per server.")
	}
	v.Pins = pins
	if _, err := s.Book.Save(it.ID, v); err != nil {
		return nil, err
	}
	return pins, nil
}

// Places lists this computer's usual folders that exist.
func (a *App) Places() ([][2]string, error) {
	if _, err := a.unlocked(); err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	out := [][2]string{{"Home", home}}
	for _, d := range []struct{ key, name string }{{"DESKTOP", "Desktop"}, {"DOCUMENTS", "Documents"}, {"DOWNLOAD", "Downloads"}} {
		p := xdgDir(home, d.key, d.name)
		if st, err := os.Stat(p); err == nil && st.IsDir() && p != home {
			out = append(out, [2]string{d.name, p})
		}
	}
	return append(out, drives()...), nil
}

// ---------------------------------------------------------------- the cards beside the queue

// FilesStats is what the cards beside the queue show; -1 is unknown.
type FilesStats struct {
	LF    int64   `json:"localFree"`
	LT    int64   `json:"localTotal"`
	RF    int64   `json:"remoteFree"`
	RT    int64   `json:"remoteTotal"`
	LM    int64   `json:"localMem"` // in use
	LMT   int64   `json:"localMemTotal"`
	LS    int64   `json:"localSwap"`
	RM    int64   `json:"remoteMem"`
	RMT   int64   `json:"remoteMemTotal"`
	RS    int64   `json:"remoteSwap"`
	RTTms float64 `json:"rttMs"` // the round trip to the server, through its route
}

// Stats reads disk space, memory and the round trip, for the cards beside the queue.
func (a *App) Stats(localDir, remoteDir string) (*FilesStats, error) {
	if _, err := a.unlocked(); err != nil {
		return nil, err
	}
	st := &FilesStats{LF: -1, LT: -1, RF: -1, RT: -1, LM: -1, LMT: -1, LS: -1, RM: -1, RMT: -1, RS: -1, RTTms: -1}
	if localDir != "" {
		st.LF, st.LT, _ = files.Local{}.Free(localDir)
	}
	st.LMT, st.LM, st.LS = localMem()
	a.files.mu.Lock()
	lease, remote := a.files.lease, a.files.remote
	a.files.mu.Unlock()
	if lease == nil || lease.Conn.Client.Dropped() {
		return st, nil
	}
	if remoteDir != "" {
		st.RF, st.RT, _ = remote.Free(remoteDir)
	}
	ctx, cancel := context.WithTimeout(a.ctx, 4*time.Second)
	defer cancel()
	t0 := time.Now()
	if _, _, err := lease.Conn.Client.SendRequest("keepalive@openssh.com", true, nil); err == nil {
		st.RTTms = float64(time.Since(t0).Microseconds()) / 1000
	}
	var out bytes.Buffer
	if err := xfer.SSHExec(lease.Conn.Client.Client)(ctx, "cat /proc/meminfo", nil, &out); err == nil {
		st.RMT, st.RM, st.RS = meminfo(out.String())
	}
	return st, nil
}

// meminfo reads total, in use (total − available) and swap in use, in bytes.
func meminfo(s string) (total, used, swap int64) {
	v := map[string]int64{}
	for _, line := range strings.Split(s, "\n") {
		k, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		n, _ := strconv.ParseInt(f[0], 10, 64)
		v[k] = n * 1024
	}
	total = v["MemTotal"]
	if total == 0 {
		return -1, -1, -1
	}
	return total, total - v["MemAvailable"], v["SwapTotal"] - v["SwapFree"]
}

// ---------------------------------------------------------------- transfers

func newEngine(a *App) *xfer.Engine {
	return &xfer.Engine{
		Local:    files.Local{},
		Rules:    a.xferRules,
		OnChange: func(s xfer.Status) { a.emit("xfer:update", s) },
		OnEnd:    a.xferEnded,
		// a dropped transfer waits for its server and goes on (Settings › Files & transfers)
		Reconnect: a.xferReconnect,
	}
}

func (a *App) xferRules() xfer.Rules {
	a.mu.Lock()
	p := a.prefs
	a.mu.Unlock()
	return xfer.Rules{AtATime: p.XferAtATime, Verify: !p.XferNoVerify, Pack: !p.XferNoPack, Limit: int64(p.XferLimit) * 1_000_000,
		Resume: !p.XferNoResume}
}

// hold takes another hold on the Files pane's server connection, for a transfer: it keeps the
// connection open until the transfer ends, even if Files moves to another server.
func (a *App) hold(serverID string) (*xfer.Remote, error) {
	if _, err := a.unlocked(); err != nil {
		return nil, err
	}
	a.files.mu.Lock()
	remote, it := a.files.remote, a.files.server
	a.files.mu.Unlock()
	if remote == nil || it.ID != serverID {
		return nil, errors.New("Open that server in Files first.")
	}
	l, ok := a.pool.Hold(serverID)
	if !ok {
		return nil, errors.New("The link to " + it.Value.Name + " dropped. Open it again in Files.")
	}
	return remoteOf(l, remote), nil
}

func remoteOf(l *core.Lease, fs files.FS) *xfer.Remote {
	cl := l.Conn.Client
	return &xfer.Remote{FS: fs, Exec: xfer.SSHExec(cl.Client), Alive: func() bool { return cl.Alive(3 * time.Second) }, Release: l.Release}
}

// QueueTransfer adds an upload or download between the two panes.
func (a *App) QueueTransfer(spec xfer.Spec) (string, error) {
	r, err := a.hold(spec.ServerID)
	if err != nil {
		return "", err
	}
	a.files.mu.Lock()
	spec.ServerName, spec.Route = a.files.server.Value.Name, ""
	if l := a.files.lease; l != nil && l.Conn.VPN != "" {
		spec.Route = l.Conn.VPNProfile.Name
	}
	a.files.mu.Unlock()
	if spec.Up {
		spec.SrcDir = filepath.Clean(spec.SrcDir)
	}
	return a.eng.Add(spec, r)
}

// Transfers lists the queue: running, paused and waiting.
func (a *App) Transfers() []xfer.Status { return a.eng.List() }

// PauseTransfer, ResumeTransfer and CancelTransfer act on one transfer of the queue.
func (a *App) PauseTransfer(id string)  { a.eng.Pause(id) }
func (a *App) ResumeTransfer(id string) { a.eng.Resume(id) }

// RetryTransfers makes the transfers waiting for a server try to reconnect now.
func (a *App) RetryTransfers(serverID string) { a.eng.Kick(serverID) }
func (a *App) CancelTransfer(id string)       { a.eng.Cancel(id) }

// FilesAway says the person left Files (or came back). With Keep running off, transfers wait.
func (a *App) FilesAway(away bool) {
	a.mu.Lock()
	pause := a.prefs.XferPauseAway
	a.mu.Unlock()
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	if away && pause {
		for _, s := range a.eng.List() {
			if s.State == xfer.Running || s.State == xfer.Waiting {
				a.eng.Pause(s.ID)
				a.files.paused = append(a.files.paused, s.ID)
			}
		}
		return
	}
	if !away {
		for _, id := range a.files.paused {
			a.eng.Resume(id)
		}
		a.files.paused = nil
	}
}

// historyBox is what a history row keeps, encrypted.
type historyBox struct {
	Spec    xfer.Spec `json:"spec"`
	Msg     string    `json:"msg"`
	Tar     bool      `json:"tar,omitempty"`
	Checked string    `json:"checked,omitempty"`
	Skipped int       `json:"skipped,omitempty"`
	Dst     []string  `json:"dst,omitempty"` // where each item went, for Retry (older rows have none)
	Tag     string    `json:"tag,omitempty"` // in its .part names, for Retry (older rows have none)
}

func (a *App) xferEnded(st xfer.Status, spec xfer.Spec) {
	a.mu.Lock()
	c := a.core
	a.mu.Unlock()
	if c == nil {
		return
	}
	box, _ := json.Marshal(historyBox{Spec: spec, Msg: st.Msg, Tar: st.Tar, Checked: st.Checked, Skipped: st.Skipped, Dst: st.Dst, Tag: st.Tag})
	id, err := c.DB.AddTransfer(store.TransferRow{Started: st.Started, Ended: st.Ended, Up: spec.Up, Server: spec.ServerID,
		Bytes: st.Bytes, Files: st.Files, Result: st.State, Box: box})
	if err != nil && !errors.Is(err, store.ErrNoRecordKey) {
		c.Log.Warn("files", spec.ServerName, "A transfer couldn't be added to the history: "+err.Error())
	}
	what := "Downloaded"
	where := "from " + spec.ServerName + ":" + spec.SrcDir
	if spec.Up {
		what, where = "Uploaded", "to "+spec.ServerName+":"+spec.DstDir
	}
	line := fmt.Sprintf("%s %s (%s, %s) %s", what, itemsName(spec.Names), plural(st.Files, "file"), humanBytes(st.Bytes), where)
	switch st.State {
	case xfer.Done:
		c.Log.Info("files", spec.ServerName, line+": "+st.Msg)
	case xfer.Failed:
		c.Log.Warn("files", spec.ServerName, line+" failed: "+st.Msg)
	default:
		c.Log.Info("files", spec.ServerName, line+": cancelled")
	}
	a.emit("xfer:end", st, id)
}

func itemsName(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return fmt.Sprintf("%s and %d more", names[0], len(names)-1)
}

func humanBytes(n int64) string {
	u := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1000 && i < len(u)-1 {
		f /= 1000
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, u[i])
}

// HistoryRow is one finished transfer in Queue & history.
type HistoryRow struct {
	ID         int64     `json:"id"`
	Started    int64     `json:"started"`
	Ended      int64     `json:"ended"`
	Up         bool      `json:"up"`
	ServerID   string    `json:"serverId"`
	ServerName string    `json:"serverName"`
	Names      []string  `json:"names"`
	Bytes      int64     `json:"bytes"`
	Files      int       `json:"files"`
	Result     string    `json:"result"`
	Msg        string    `json:"msg"`
	Tar        bool      `json:"tar"`
	SrcDir     string    `json:"srcDir"`
	DstDir     string    `json:"dstDir"`
	Spec       xfer.Spec `json:"-"`
	Dst        []string  `json:"-"`
	Tag        string    `json:"-"`
	Unreadable bool      `json:"unreadable"`
}

// TransferHistory lists finished transfers, newest first: result "" (all), done or failed (with
// cancelled); query matches names, folders and the server.
func (a *App) TransferHistory(query, result string, limit int) ([]HistoryRow, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Transfers(0, 5000)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	if all, err := s.Book.Servers(); err == nil {
		for _, it := range all {
			names[it.ID] = it.Value.Name
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	out := []HistoryRow{}
	for _, r := range rows {
		h := historyRow(r, names)
		switch result {
		case "done":
			if h.Result != xfer.Done {
				continue
			}
		case "failed":
			if h.Result == xfer.Done {
				continue
			}
		}
		if q != "" {
			hay := strings.ToLower(strings.Join(append([]string{h.ServerName, h.SrcDir, h.DstDir, h.Msg}, h.Names...), "\x00"))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, h)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func historyRow(r store.TransferRow, names map[string]string) HistoryRow {
	h := HistoryRow{ID: r.ID, Started: r.Started, Ended: r.Ended, Up: r.Up, ServerID: r.Server, Bytes: r.Bytes,
		Files: r.Files, Result: r.Result, Unreadable: r.Unreadable}
	var b historyBox
	if !r.Unreadable && json.Unmarshal(r.Box, &b) == nil {
		h.Names, h.Msg, h.Tar, h.SrcDir, h.DstDir, h.Spec, h.Dst = b.Spec.Names, b.Msg, b.Tar, b.Spec.SrcDir, b.Spec.DstDir, b.Spec, b.Dst
		h.Tag = b.Tag
		h.ServerName = b.Spec.ServerName
	}
	if n, ok := names[r.Server]; ok {
		h.ServerName = n
	}
	return h
}

// RetryTransfer queues a finished transfer again. The server must be open in Files. A transfer that
// didn't finish goes on where its first try went ("name (2)" stays "name (2)"); what arrived then
// isn't sent again.
func (a *App) RetryTransfer(id int64) (string, error) {
	s, err := a.unlocked()
	if err != nil {
		return "", err
	}
	rows, err := s.DB.Transfers(id, 1)
	if err != nil || len(rows) == 0 || rows[0].Unreadable {
		return "", errors.New("That transfer isn't in the history any more.")
	}
	h := historyRow(rows[0], nil)
	spec := h.Spec
	spec.Into, spec.Old = nil, "" // the row may itself be a Retry: only this row's own try counts
	if h.Result != xfer.Done {
		if len(h.Dst) == len(spec.Names) {
			spec.Into = h.Dst
		}
		spec.Old = h.Tag // its unfinished .part files go
	}
	return a.QueueTransfer(spec)
}

// ClearTransferHistory deletes the whole history (after a yes in the window).
func (a *App) ClearTransferHistory() error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	if err := s.DB.ClearTransfers(); err != nil {
		return err
	}
	s.Log.Info("files", "", "Transfer history cleared")
	return nil
}

// pruneHistory drops history older than Settings › Files & transfers keeps it.
func (a *App) pruneHistory(s *core.Session, days int) {
	if days < 0 {
		return
	}
	_, _ = s.DB.PruneTransfers(time.Now().AddDate(0, 0, -days).UnixMilli())
}

// ChooseFolder opens the desktop's folder picker (the download folder).
func (a *App) ChooseFolder(title, start string) (string, error) {
	if _, err := a.unlocked(); err != nil {
		return "", err
	}
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: title, DefaultDirectory: start})
}

// beforeClose asks before quitting while transfers run.
func (a *App) beforeClose(ctx context.Context) bool {
	n := a.eng.Active()
	if n == 0 {
		return false
	}
	keep := "Keep running"
	if platform().OS == "windows" {
		keep = "No" // Windows shows Yes and No whatever the buttons say
	}
	res, err := wruntime.MessageDialog(ctx, wruntime.MessageDialogOptions{
		Type:          wruntime.QuestionDialog,
		Title:         "Transfers are running",
		Message:       fmt.Sprintf("%s still running or waiting. Quit anyway? They stop; what arrived complete stays.", map[bool]string{true: "1 transfer is", false: strconv.Itoa(n) + " transfers are"}[n == 1]),
		Buttons:       []string{"Quit", "Keep running"},
		DefaultButton: keep,
		CancelButton:  keep,
	})
	return err != nil || (res != "Quit" && res != "Yes")
}
