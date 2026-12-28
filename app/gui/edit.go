//go:build desktop

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"srtstudio/internal/core"
	"srtstudio/internal/files"
	"srtstudio/internal/private"
	"srtstudio/internal/servers"
	"srtstudio/internal/vault"
)

// Editing a server's file here (requirement F9): Edit copies it to a private folder in the app's
// data folder and opens it in your editor; each time the editor saves, the app sends it back. If the
// file changed on the server meanwhile, it asks first. A copy with changes not sent yet is never
// deleted by itself: it stays (after a restart too) until it is sent or you discard it.

const editMax = 20 << 20 // 20 MB: bigger files are for transfers

type editState struct {
	mu   sync.Mutex
	a    *App
	jobs map[string]*editJob
}

type editMeta struct {
	ServerID string `json:"serverId"`
	Server   string `json:"server"`
	Remote   string `json:"remote"`
	Size     int64  `json:"size"`  // the server's copy when last read or sent
	MTime    int64  `json:"mtime"` // Unix s
	Mode     uint32 `json:"mode"`
	Hash     string `json:"hash"` // of what the server has: the copy here matches it when unchanged
	Opened   int64  `json:"opened"`
}

type editJob struct {
	id    string
	dir   string // edits/<id>
	local string // edits/<id>/<name>
	stop  chan struct{}
	kickC chan struct{}

	mu      sync.Mutex
	m       editMeta
	state   string // open, saving, saved, waiting, conflict, failed
	msg     string
	savedAt int64
	saves   int
	seen    [2]int64 // the local file's size and mtime (ns) last looked at
}

// EditView is one file being edited, for the window.
type EditView struct {
	ID       string `json:"id"`
	ServerID string `json:"serverId"`
	Server   string `json:"server"`
	Remote   string `json:"remote"`
	Name     string `json:"name"`
	Local    string `json:"local"`
	State    string `json:"state"`
	Msg      string `json:"msg,omitempty"`
	SavedAt  int64  `json:"savedAt,omitempty"`
	Saves    int    `json:"saves"`
	Changed  bool   `json:"changed"` // the copy here has changes the server doesn't have
	Opened   int64  `json:"opened"`
}

func editsDir() string { return filepath.Join(core.DataDir(), "edits") }

func (j *editJob) view() EditView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := EditView{ID: j.id, ServerID: j.m.ServerID, Server: j.m.Server, Remote: j.m.Remote, Name: path.Base(j.m.Remote),
		Local: j.local, State: j.state, Msg: j.msg, SavedAt: j.savedAt, Saves: j.saves, Opened: j.m.Opened}
	if h, err := hashFile(j.local); err == nil {
		v.Changed = h != j.m.Hash
	}
	return v
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, editMax+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (e *editState) emit(j *editJob) { e.a.emit("edit:update", j.view()) }

// EditFile copies a server's file here and opens it in the editor. The server must be open in Files.
func (a *App) EditFile(serverID, remotePath string) (*EditView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return nil, errors.New("That server isn't saved any more.")
	}
	a.edits.mu.Lock()
	for _, j := range a.edits.jobs {
		if j.m.ServerID == serverID && j.m.Remote == remotePath {
			a.edits.mu.Unlock()
			if err := a.openEditor(j.local); err != nil {
				return nil, err
			}
			v := j.view()
			return &v, nil
		}
	}
	a.edits.mu.Unlock()
	l, ok := a.pool.Hold(serverID)
	if !ok {
		return nil, errors.New("Open " + it.Value.Name + " in Files first.")
	}
	defer l.Release()
	c, err := l.SFTP()
	if err != nil {
		return nil, err
	}
	// a link is edited where it points, so a save changes that file and the link stays
	if real := realFile(c, remotePath); real != remotePath {
		remotePath = real
		a.edits.mu.Lock()
		for _, j := range a.edits.jobs {
			if j.m.ServerID == serverID && j.m.Remote == remotePath {
				a.edits.mu.Unlock()
				if err := a.openEditor(j.local); err != nil {
					return nil, err
				}
				v := j.view()
				return &v, nil
			}
		}
		a.edits.mu.Unlock()
	}
	st, err := c.Stat(remotePath)
	if err != nil {
		return nil, errors.New("The file can't be read: " + files.Plain(err))
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("Only files can be edited.")
	}
	if st.Size() > editMax {
		return nil, fmt.Errorf("%s is %s: files over 20 MB can't be edited here. Download it instead.", path.Base(remotePath), humanBytes(st.Size()))
	}
	id := newID()
	dir := filepath.Join(editsDir(), id)
	if err := private.Dir(editsDir()); err != nil {
		return nil, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	local := filepath.Join(dir, safeName(path.Base(remotePath)))
	h, err := download(c, remotePath, local)
	if err != nil {
		os.RemoveAll(dir)
		return nil, errors.New("The file can't be copied here: " + files.Plain(err))
	}
	j := &editJob{id: id, dir: dir, local: local, stop: make(chan struct{}), kickC: make(chan struct{}, 1), state: "open",
		m: editMeta{ServerID: serverID, Server: it.Value.Name, Remote: remotePath, Size: st.Size(), MTime: st.ModTime().Unix(),
			Mode: uint32(st.Mode().Perm()), Hash: h, Opened: time.Now().UnixMilli()}}
	if fi, err := os.Stat(local); err == nil {
		j.seen = [2]int64{fi.Size(), fi.ModTime().UnixNano()}
	}
	if err := j.writeMeta(); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	a.edits.add(j)
	s.Log.Info("files", it.Value.Name, "Editing "+remotePath+" here: each save is sent back")
	if err := a.openEditor(local); err != nil {
		j.set("open", err.Error())
	}
	a.edits.emit(j)
	v := j.view()
	return &v, nil
}

// safeName keeps a file name usable here: no slashes or control characters, and on Windows none
// of the characters or device names it refuses (files.LocalName).
func safeName(n string) string { return files.LocalName(plainName(n)) }

// plainName is the name as copies made before Windows names were mapped have it.
func plainName(n string) string {
	n = strings.Map(func(r rune) rune {
		if r < 32 || r == '/' || r == '\\' || r == 0x7f {
			return '_'
		}
		return r
	}, n)
	if n == "" || n == "." || n == ".." {
		n = "file"
	}
	return n
}

// realFile is where a server path points, when it is a link; otherwise the path itself.
func realFile(c *sftp.Client, p string) string {
	if fi, err := c.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return p
	}
	if rp, err := c.RealPath(p); err == nil && rp != "" {
		return rp
	}
	return p
}

// download copies a server's file here: into a new file beside local, renamed over it once whole,
// so a drop halfway leaves the copy here as it was.
func download(c *sftp.Client, remote, local string) (string, error) {
	rf, err := c.Open(remote)
	if err != nil {
		return "", err
	}
	defer rf.Close()
	lf, err := os.CreateTemp(filepath.Dir(local), ".take-*")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(lf, h), io.LimitReader(rf, editMax+1))
	if cerr := lf.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(lf.Name(), local)
	}
	if err != nil {
		os.Remove(lf.Name())
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (j *editJob) writeMeta() error {
	j.mu.Lock()
	b, err := json.Marshal(j.m)
	j.mu.Unlock()
	if err != nil {
		return err
	}
	tmp := filepath.Join(j.dir, ".meta.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(j.dir, ".meta.json"))
}

func (j *editJob) set(state, msg string) {
	j.mu.Lock()
	j.state, j.msg = state, msg
	j.mu.Unlock()
}

// splitCommand splits an editor command into words; double quotes keep a path with spaces in one
// ("C:\Program Files\Notepad++\notepad++.exe" -multiInst).
func splitCommand(s string) []string {
	var out []string
	var cur strings.Builder
	in, any := false, false
	for _, r := range s {
		switch {
		case r == '"':
			in, any = !in, true
		case (r == ' ' || r == '\t') && !in:
			if any {
				out = append(out, cur.String())
			}
			cur.Reset()
			any = false
		default:
			cur.WriteRune(r)
			any = true
		}
	}
	if any {
		out = append(out, cur.String())
	}
	return out
}

// openEditor opens a file in the editor of Settings › Files, or the system's app for it.
func (a *App) openEditor(p string) error {
	a.mu.Lock()
	ed := strings.TrimSpace(a.prefs.Editor)
	a.mu.Unlock()
	var err error
	if ed == "" {
		err = openWithSystem(p)
	} else if args := splitCommand(ed); len(args) > 0 {
		cmd := exec.Command(args[0], append(args[1:], p)...)
		if err = cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
		}
	}
	if err != nil {
		return errors.New("The editor didn't start: " + err.Error() + ". Choose another in Settings › Files.")
	}
	return nil
}

func (e *editState) add(j *editJob) {
	e.mu.Lock()
	if e.jobs == nil {
		e.jobs = map[string]*editJob{}
	}
	e.jobs[j.id] = j
	e.mu.Unlock()
	go e.watch(j)
}

// watch looks at the copy here; once a change has settled, it sends it.
func (e *editState) watch(j *editJob) {
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	var settling time.Time
	retry := time.Time{}
	for {
		select {
		case <-j.stop:
			return
		case <-j.kickC:
			retry = time.Now()
		case <-t.C:
		}
		fi, err := os.Stat(j.local)
		if err != nil {
			continue // the editor may be replacing it right now
		}
		cur := [2]int64{fi.Size(), fi.ModTime().UnixNano()}
		j.mu.Lock()
		changed := cur != j.seen
		if changed {
			j.seen = cur
		}
		state := j.state
		j.mu.Unlock()
		if changed {
			settling = time.Now()
			continue
		}
		due := !settling.IsZero() && time.Since(settling) >= 600*time.Millisecond
		if !due && (state == "waiting" || state == "failed") && !retry.IsZero() && time.Now().After(retry) {
			due = true
		}
		if state == "conflict" || !due {
			continue
		}
		settling = time.Time{}
		h, err := hashFile(j.local)
		if err != nil {
			continue
		}
		j.mu.Lock()
		same := h == j.m.Hash
		j.mu.Unlock()
		if same {
			if state == "waiting" || state == "failed" {
				j.set("saved", "")
				e.emit(j)
			}
			continue
		}
		switch e.send(j, false) {
		case "waiting", "failed":
			retry = time.Now().Add(10 * time.Second)
		default:
			retry = time.Time{}
		}
	}
}

// leaseFor is the server's connection now, or a new one (by itself) when reconnecting is on.
func (a *App) leaseFor(serverID string) (*core.Lease, error) {
	if l, ok := a.pool.Hold(serverID); ok {
		return l, nil
	}
	s, err := a.unlocked()
	if err != nil {
		return nil, errors.New("Waiting for you to unlock the app.")
	}
	a.mu.Lock()
	no := a.prefs.NoReconnect
	a.mu.Unlock()
	if no {
		return nil, errors.New("Not connected. Open the server in a tab or in Files.")
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return nil, errors.New("The server isn't saved any more.")
	}
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	return a.pool.Get(ctx, s, it, &core.Unattended{})
}

// send uploads the copy here. replace sends it even when the server's copy changed meanwhile.
// It returns the new state.
func (e *editState) send(j *editJob, replace bool) string {
	j.set("saving", "")
	e.emit(j)
	fail := func(state, msg string) string {
		j.set(state, msg)
		e.emit(j)
		return state
	}
	l, err := e.a.leaseFor(j.m.ServerID)
	if err != nil {
		return fail("waiting", "Not sent yet: "+err.Error())
	}
	defer l.Release()
	c, err := l.SFTP()
	if err != nil {
		return fail("waiting", "Not sent yet: the file channel didn't open.")
	}
	j.mu.Lock()
	m := j.m
	j.mu.Unlock()
	st, err := c.Stat(m.Remote)
	switch {
	case err == nil && !replace && (st.Size() != m.Size || st.ModTime().Unix() != m.MTime):
		return fail("conflict", "The file changed on "+m.Server+" since it was opened here.")
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return fail("failed", "Not sent: "+files.Plain(err))
	}
	data, err := os.ReadFile(j.local)
	if err != nil {
		return fail("failed", "The copy here can't be read: "+err.Error())
	}
	if len(data) > editMax {
		return fail("failed", "The file is over 20 MB now: send it with a transfer instead.")
	}
	if err := putFile(c, m.Remote, data, os.FileMode(m.Mode)); err != nil {
		return fail("failed", "Not sent: "+files.Plain(err))
	}
	sum := sha256.Sum256(data)
	j.mu.Lock()
	j.m.Hash = hex.EncodeToString(sum[:])
	if nst, err := c.Stat(m.Remote); err == nil {
		j.m.Size, j.m.MTime = nst.Size(), nst.ModTime().Unix()
	}
	j.state, j.msg, j.savedAt = "saved", "", time.Now().UnixMilli()
	j.saves++
	j.mu.Unlock()
	_ = j.writeMeta()
	if c := e.a.core; c != nil {
		c.Log.Info("files", m.Server, fmt.Sprintf("Saved %s on the server (%s), from the editor here", m.Remote, humanBytes(int64(len(data)))))
	}
	e.emit(j)
	return "saved"
}

// putFile writes a file on the server whole: into a new file next to it, then renamed over it, so a
// drop halfway leaves the old file as it was. A link is written where it points, and the file keeps
// its owner. When the folder can't take a new file, or the owner can't be kept, it writes in place.
func putFile(c *sftp.Client, p string, data []byte, mode os.FileMode) error {
	p = realFile(c, p) // copies opened before links were followed
	old, err := c.Lstat(p)
	if err == nil && old.Mode()&os.ModeSymlink == 0 {
		if done, err := putBeside(c, p, data, mode, old); done {
			return err
		}
	}
	f, err := c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, bytes.NewReader(data))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// putBeside is putFile's new file renamed over the old one. done false: it wasn't tried (the folder
// can't take a new file, or the owner can't be kept); write in place instead.
func putBeside(c *sftp.Client, p string, data []byte, mode os.FileMode, old os.FileInfo) (done bool, err error) {
	tmp := path.Join(path.Dir(p), "."+path.Base(p)+".rc-"+newID()[:8])
	f, err := c.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return false, nil
	}
	if want, ok := old.Sys().(*sftp.FileStat); ok {
		if got, err := c.Lstat(tmp); err == nil {
			if have, ok := got.Sys().(*sftp.FileStat); ok && (have.UID != want.UID || have.GID != want.GID) {
				if c.Chown(tmp, int(want.UID), int(want.GID)) != nil {
					f.Close()
					_ = c.Remove(tmp)
					return false, nil
				}
			}
		}
	}
	_, err = io.Copy(f, bytes.NewReader(data))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && mode != 0 {
		_ = c.Chmod(tmp, mode)
	}
	if err == nil {
		if err = c.PosixRename(tmp, p); err != nil {
			err = c.Rename(tmp, p)
		}
	}
	if err != nil {
		_ = c.Remove(tmp)
	}
	return true, err
}

// Edits lists the files being edited, newest first.
func (a *App) Edits() ([]EditView, error) {
	if _, err := a.unlocked(); err != nil {
		return nil, err
	}
	a.edits.mu.Lock()
	var js []*editJob
	for _, j := range a.edits.jobs {
		js = append(js, j)
	}
	a.edits.mu.Unlock()
	out := make([]EditView, 0, len(js))
	for _, j := range js {
		out = append(out, j.view())
	}
	for i := 1; i < len(out); i++ {
		for k := i; k > 0 && out[k].Opened > out[k-1].Opened; k-- {
			out[k], out[k-1] = out[k-1], out[k]
		}
	}
	return out, nil
}

func (a *App) editJob(id string) (*editJob, error) {
	a.edits.mu.Lock()
	defer a.edits.mu.Unlock()
	j := a.edits.jobs[id]
	if j == nil {
		return nil, errors.New("That file isn't being edited any more.")
	}
	return j, nil
}

// EditSend sends the copy here now. replace sends it over a copy that changed on the server.
func (a *App) EditSend(id string, replace bool) (EditView, error) {
	if _, err := a.unlocked(); err != nil {
		return EditView{}, err
	}
	j, err := a.editJob(id)
	if err != nil {
		return EditView{}, err
	}
	a.edits.send(j, replace)
	return j.view(), nil
}

// EditTakeServer drops the changes here and takes the server's copy (after a conflict).
func (a *App) EditTakeServer(id string) (EditView, error) {
	if _, err := a.unlocked(); err != nil {
		return EditView{}, err
	}
	j, err := a.editJob(id)
	if err != nil {
		return EditView{}, err
	}
	l, err := a.leaseFor(j.m.ServerID)
	if err != nil {
		return j.view(), err
	}
	defer l.Release()
	c, err := l.SFTP()
	if err != nil {
		return j.view(), err
	}
	st, err := c.Stat(j.m.Remote)
	if err != nil {
		return j.view(), errors.New("The server's copy can't be read: " + files.Plain(err))
	}
	h, err := download(c, j.m.Remote, j.local)
	if err != nil {
		return j.view(), errors.New("The server's copy can't be read: " + files.Plain(err))
	}
	j.mu.Lock()
	j.m.Hash, j.m.Size, j.m.MTime = h, st.Size(), st.ModTime().Unix()
	if fi, err := os.Stat(j.local); err == nil {
		j.seen = [2]int64{fi.Size(), fi.ModTime().UnixNano()}
	}
	j.state, j.msg = "open", "The server's copy is here now: reopen it in the editor if it still shows the old one."
	j.mu.Unlock()
	_ = j.writeMeta()
	a.edits.emit(j)
	return j.view(), nil
}

// EditReopen opens the copy in the editor again.
func (a *App) EditReopen(id string) error {
	if _, err := a.unlocked(); err != nil {
		return err
	}
	j, err := a.editJob(id)
	if err != nil {
		return err
	}
	return a.openEditor(j.local)
}

// EditDone stops editing a file and deletes the copy here. A copy with changes the server doesn't
// have stays unless discard says to drop them.
func (a *App) EditDone(id string, discard bool) (EditView, error) {
	if _, err := a.unlocked(); err != nil {
		return EditView{}, err
	}
	j, err := a.editJob(id)
	if err != nil {
		return EditView{}, err
	}
	v := j.view()
	if v.Changed && !discard {
		return v, errors.New("This copy has changes " + v.Server + " doesn't have yet. Send them, or discard them.")
	}
	a.edits.mu.Lock()
	delete(a.edits.jobs, id)
	a.edits.mu.Unlock()
	close(j.stop)
	if err := os.RemoveAll(j.dir); err != nil {
		return v, err
	}
	if c := a.core; c != nil {
		what := "Stopped editing " + j.m.Remote
		if v.Changed {
			what += "; the changes not sent were discarded"
		}
		c.Log.Info("files", j.m.Server, what)
	}
	a.emit("edit:update", EditView{ID: id, State: "done"})
	return v, nil
}

// kick tells the edits waiting for a server that it is connected again.
func (e *editState) kick(serverID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, j := range e.jobs {
		if j.m.ServerID == serverID {
			select {
			case j.kickC <- struct{}{}:
			default:
			}
		}
	}
}

// stopAll stops watching (sign-out, quit). The copies stay, and come back at the next unlock.
func (e *editState) stopAll() {
	e.mu.Lock()
	all := e.jobs
	e.jobs = nil
	e.mu.Unlock()
	for _, j := range all {
		close(j.stop)
	}
}

// restore picks up the copies left from before (after a restart or sign-out).
func (e *editState) restore() {
	ents, err := os.ReadDir(editsDir())
	if err != nil {
		return
	}
	for _, d := range ents {
		if !d.IsDir() || len(d.Name()) != 16 {
			continue
		}
		e.mu.Lock()
		_, have := e.jobs[d.Name()]
		e.mu.Unlock()
		if have {
			continue
		}
		dir := filepath.Join(editsDir(), d.Name())
		b, err := os.ReadFile(filepath.Join(dir, ".meta.json"))
		if err != nil {
			continue
		}
		var m editMeta
		if json.Unmarshal(b, &m) != nil || m.Remote == "" {
			continue
		}
		j := &editJob{id: d.Name(), dir: dir, local: filepath.Join(dir, safeName(path.Base(m.Remote))), stop: make(chan struct{}),
			kickC: make(chan struct{}, 1), m: m, state: "open"}
		fi, err := os.Stat(j.local)
		if err != nil { // a copy made before Windows names were mapped
			j.local = filepath.Join(dir, plainName(path.Base(m.Remote)))
			if fi, err = os.Stat(j.local); err != nil {
				continue
			}
		}
		j.seen = [2]int64{fi.Size(), fi.ModTime().UnixNano()}
		if h, _ := hashFile(j.local); h != m.Hash {
			j.state, j.msg = "waiting", "Changes from before aren't sent yet."
		}
		e.add(j)
		if j.state == "waiting" {
			select {
			case j.kickC <- struct{}{}:
			default:
			}
		}
	}
}
