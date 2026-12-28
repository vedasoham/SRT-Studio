// Package xfer is the transfer engine behind Files (section 5.7): a queue that runs 1 to 3 uploads or
// downloads at a time over the server's own SSH connection.
//
//   - Big files go over SFTP with many requests in flight; folders of many small files go as one tar
//     stream, when the server has tar and the folder isn't there yet.
//   - Every file is written under a temporary name of its own (a new hidden .name.rc-….part, or a
//     hidden staging folder for a tar stream) and only takes its real name once its SHA-256 matches on
//     both sides: computed here as it is read or written, and by the server's own sha256sum.
//   - A file that is already there is replaced, kept beside the new one ("name (2)"), or skipped, as
//     the person chose when the transfer was queued. Nothing else is ever overwritten or deleted: the
//     only things removed are the .part files and staging folders this transfer made, when it is
//     cancelled or its check fails. Inside a folder it merges into, links are left alone.
package xfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"srtstudio/internal/files"
)

// Spec is one transfer as the person asked for it.
type Spec struct {
	Up         bool     `json:"up"` // true: this computer → the server
	ServerID   string   `json:"serverId"`
	ServerName string   `json:"serverName"`
	Route      string   `json:"route"` // the VPN it goes through, or ""
	SrcDir     string   `json:"srcDir"`
	Names      []string `json:"names"`
	DstDir     string   `json:"dstDir"`
	Exists     string   `json:"exists"` // replace, keep or skip, for items already there
	// Into is set for a Retry: per name, where the earlier try put it ("" decides again). Files go
	// on in there; what arrived already isn't sent again.
	Into []string `json:"into,omitempty"`
	// Old is set for a Retry: the earlier try's tag. Its unfinished .part files are removed.
	Old string `json:"old,omitempty"`
}

// Exists choices.
const (
	Replace = "replace"
	Keep    = "keep" // keep both: the new one gets "name (2)"
	Skip    = "skip"
)

// States of a transfer.
const (
	Waiting   = "waiting"
	Running   = "running"
	Paused    = "paused"
	Offline   = "offline" // the link dropped: it waits, and goes on when the link is back
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// ExecFunc runs a command on the server with stdin and stdout, until it ends or ctx is done.
type ExecFunc func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error

// Remote is what a transfer needs from the server: its files, a way to run tar and sha256sum, and
// whether the link is still up. Release gives the connection back when the transfer ends.
type Remote struct {
	FS      files.FS
	Exec    ExecFunc
	Alive   func() bool
	Release func()
}

// Rules are the settings of Settings › Files & transfers.
type Rules struct {
	AtATime int   // 1, 2 or 3
	Verify  bool  // SHA-256 on both sides
	Pack    bool  // folders of many small files as one tar stream
	Limit   int64 // bytes per second for each transfer; 0: no limit
	Resume  bool  // after a drop, wait for the link and go on (otherwise stop; Retry sends the rest)
}

// Status is a transfer as the window shows it.
type Status struct {
	ID         string  `json:"id"`
	Spec       Spec    `json:"spec"`
	State      string  `json:"state"`
	Phase      string  `json:"phase"` // planning, copying, checking, finishing
	Bytes      int64   `json:"bytes"`
	Total      int64   `json:"total"`
	Files      int     `json:"files"`
	FilesTotal int     `json:"filesTotal"`
	Rate       float64 `json:"rate"` // bytes per second, lately
	Current    string  `json:"current"`
	Started    int64   `json:"started"` // Unix ms; 0 while waiting
	Ended      int64   `json:"ended"`
	Msg        string  `json:"msg"`
	Tar        bool    `json:"tar"`     // sent as one tar stream
	Checked    string  `json:"checked"` // sha256 (both sides), here (this side only) or off
	Skipped    int     `json:"skipped"` // items left alone (already there, links to folders)
	Dropped    bool    `json:"dropped"` // the link dropped: what arrived stays as .part for later
	NextTry    int64   `json:"nextTry"` // while offline: when it tries to reconnect next (Unix ms)
	Tries      int     `json:"tries"`   // reconnect tries since the drop
	Resumed    int     `json:"resumed"` // how many times it went on after a drop
	Needs      string  `json:"needs"`   // while offline: why reconnecting by itself didn't work
	// Dst is, per name, the name it got at the destination ("" when left alone or not planned yet).
	Dst []string `json:"dst,omitempty"`
	Tag string   `json:"tag,omitempty"` // in the names of its .part files, for a Retry (Spec.Old)
}

// Engine is the queue.
type Engine struct {
	Local    files.FS
	Rules    func() Rules
	OnChange func(Status)       // progress (a few times a second) and every change of state
	OnEnd    func(Status, Spec) // once, when a transfer is done, failed or cancelled
	// Reconnect gives a transfer whose link dropped a new way to its server (nil: it can't resume).
	Reconnect func(ctx context.Context, serverID string) (*Remote, error)

	mu      sync.Mutex
	jobs    []*job
	seq     atomic.Int64
	started bool
	wg      sync.WaitGroup
	quit    chan struct{}
}

type job struct {
	e      *Engine
	spec   Spec
	remote *Remote
	ctx    context.Context
	cancel context.CancelFunc

	stage     string // the hidden staging folder of a tar stream, once made
	stageMade bool

	items   []*item // the plan, kept across a drop
	planned bool
	resumed bool          // it went on after a drop: some files may be half there
	kick    chan struct{} // a connection to its server opened: try now
	tag     string        // random, in the names of its .part files

	mu       sync.Mutex
	st       Status
	offline  bool
	paused   bool
	resume   chan struct{} // closed when a pause ends
	sentAt   int64         // bytes when last reported
	samples  [9]sample     // for the rate
	sampleAt int
}

type sample struct {
	at    time.Time
	bytes int64
}

func (e *Engine) rules() Rules {
	r := Rules{AtATime: 1, Verify: true, Pack: true, Resume: true}
	if e.Rules != nil {
		r = e.Rules()
	}
	r.AtATime = min(max(r.AtATime, 1), 3)
	return r
}

// Add queues a transfer. The remote is held until it ends.
func (e *Engine) Add(spec Spec, r *Remote) (string, error) {
	if len(spec.Names) == 0 {
		r.Release()
		return "", errors.New("nothing to send")
	}
	for _, n := range spec.Names {
		if err := files.CheckName(n); err != nil {
			r.Release()
			return "", fmt.Errorf("%q: %v", n, err)
		}
	}
	switch spec.Exists {
	case Replace, Keep, Skip:
	default:
		spec.Exists = Keep
	}
	if !isTag(spec.Old) {
		spec.Old = ""
	}
	seen := map[string]bool{}
	for _, n := range spec.Into {
		if n != "" && seen[n] {
			spec.Into = nil // two items can't go into one: decide again
			break
		}
		seen[n] = true
	}
	id := fmt.Sprintf("t%d", e.seq.Add(1))
	ctx, cancel := context.WithCancel(context.Background())
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	j := &job{e: e, spec: spec, remote: r, ctx: ctx, cancel: cancel, kick: make(chan struct{}, 1), tag: hex.EncodeToString(b)}
	j.st = Status{ID: id, Spec: spec, State: Waiting, Phase: "planning", Current: spec.Names[0], Tag: j.tag}
	e.mu.Lock()
	if !e.started {
		e.started = true
		e.quit = make(chan struct{})
		go e.ticker()
	}
	e.jobs = append(e.jobs, j)
	e.mu.Unlock()
	e.emit(j)
	e.schedule()
	return id, nil
}

// List returns the queue: running, paused and waiting transfers, in order.
func (e *Engine) List() []Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Status, 0, len(e.jobs))
	for _, j := range e.jobs {
		out = append(out, j.status())
	}
	return out
}

// Active counts transfers that aren't finished.
func (e *Engine) Active() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.jobs)
}

func (e *Engine) find(id string) *job {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, j := range e.jobs {
		if j.st.ID == id {
			return j
		}
	}
	return nil
}

// Pause holds a transfer where it is; Resume lets it go on.
func (e *Engine) Pause(id string) {
	j := e.find(id)
	if j == nil {
		return
	}
	j.mu.Lock()
	if !j.paused && (j.st.State == Waiting || j.st.State == Running || j.st.State == Offline) {
		j.paused = true
		j.resume = make(chan struct{})
		j.st.State = Paused
	}
	j.mu.Unlock()
	e.emit(j)
	e.schedule()
}

// Resume ends a pause.
func (e *Engine) Resume(id string) {
	j := e.find(id)
	if j == nil {
		return
	}
	j.mu.Lock()
	if j.paused {
		j.paused = false
		close(j.resume)
		if j.offline {
			j.st.State = Offline
		} else if j.st.Started > 0 {
			j.st.State = Running
		} else {
			j.st.State = Waiting
		}
	}
	j.mu.Unlock()
	e.emit(j)
	e.schedule()
}

// Cancel stops a transfer and removes what it left half-done (its own .part files only).
func (e *Engine) Cancel(id string) {
	j := e.find(id)
	if j == nil {
		return
	}
	j.mu.Lock()
	notStarted := j.st.Started == 0
	j.mu.Unlock()
	j.cancel()
	if notStarted {
		e.finish(j, Cancelled, "Cancelled before it started.")
	}
}

// Kick tells transfers waiting for a server that a connection to it opened: they try at once.
func (e *Engine) Kick(serverID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, j := range e.jobs {
		if j.spec.ServerID != serverID {
			continue
		}
		select {
		case j.kick <- struct{}{}:
		default:
		}
	}
}

// PauseAll and ResumeAll hold or free every transfer (Files › Keep running is off).
func (e *Engine) PauseAll() {
	for _, s := range e.List() {
		e.Pause(s.ID)
	}
}

// ResumeAll ends every pause.
func (e *Engine) ResumeAll() {
	for _, s := range e.List() {
		e.Resume(s.ID)
	}
}

// CancelAll cancels every transfer (the app quits, or you sign out) and waits up to d for them.
func (e *Engine) CancelAll(d time.Duration) {
	for _, s := range e.List() {
		e.Cancel(s.ID)
	}
	done := make(chan struct{})
	go func() { e.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
	}
}

// schedule starts waiting transfers while fewer than AtATime run. Paused ones don't count.
func (e *Engine) schedule() {
	n := e.rules().AtATime
	e.mu.Lock()
	running := 0
	for _, j := range e.jobs {
		j.mu.Lock()
		if j.st.State == Running && !j.paused {
			running++
		}
		j.mu.Unlock()
	}
	var start []*job
	for _, j := range e.jobs {
		if running >= n {
			break
		}
		j.mu.Lock()
		if j.st.State == Waiting && !j.paused && j.st.Started == 0 {
			j.st.State, j.st.Started = Running, time.Now().UnixMilli()
			start = append(start, j)
			running++
		}
		j.mu.Unlock()
	}
	e.mu.Unlock()
	for _, j := range start {
		e.wg.Add(1)
		e.emit(j)
		go j.run()
	}
}

func (e *Engine) emit(j *job) {
	if e.OnChange != nil {
		e.OnChange(j.status())
	}
}

// ticker reports progress of running transfers 4 times a second.
func (e *Engine) ticker() {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		e.mu.Lock()
		jobs := append([]*job(nil), e.jobs...)
		e.mu.Unlock()
		for _, j := range jobs {
			j.mu.Lock()
			changed := j.st.State == Running && j.st.Bytes != j.sentAt
			now := time.Now()
			j.samples[j.sampleAt%len(j.samples)] = sample{now, j.st.Bytes}
			j.sampleAt++
			oldest := j.samples[j.sampleAt%len(j.samples)]
			if j.sampleAt < len(j.samples) {
				oldest = j.samples[0]
			}
			if dt := now.Sub(oldest.at).Seconds(); dt > 0.2 && !oldest.at.IsZero() {
				j.st.Rate = float64(j.st.Bytes-oldest.bytes) / dt
			}
			if j.st.State == Running && j.st.Bytes == j.sentAt && j.st.Rate > 0 {
				changed = true // the rate falls to 0 when nothing moves
			}
			j.sentAt = j.st.Bytes
			j.mu.Unlock()
			if changed {
				e.emit(j)
			}
		}
	}
}

func (j *job) status() Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.st
	s.Spec.Names = append([]string(nil), j.st.Spec.Names...)
	s.Dst = append([]string(nil), j.st.Dst...)
	return s
}

func (e *Engine) finish(j *job, state, msg string) {
	e.mu.Lock()
	found := false
	for i, x := range e.jobs {
		if x == j {
			e.jobs = append(e.jobs[:i], e.jobs[i+1:]...)
			found = true
			break
		}
	}
	e.mu.Unlock()
	if !found {
		return
	}
	j.mu.Lock()
	j.st.State, j.st.Msg, j.st.Ended, j.st.Rate = state, msg, time.Now().UnixMilli(), 0
	if j.st.Started == 0 {
		j.st.Started = j.st.Ended
	}
	j.mu.Unlock()
	j.cancel()
	if j.remote.Release != nil {
		j.remote.Release()
	}
	st := j.status()
	e.emit(j)
	if e.OnEnd != nil {
		e.OnEnd(st, j.spec)
	}
	e.schedule()
}

// ---------------------------------------------------------------- one transfer

// gate blocks while the transfer is paused.
func (j *job) gate() error {
	j.mu.Lock()
	ch := j.resume
	p := j.paused
	j.mu.Unlock()
	if !p {
		return j.ctx.Err()
	}
	select {
	case <-ch:
		return j.ctx.Err()
	case <-j.ctx.Done():
		return j.ctx.Err()
	}
}

func (j *job) set(fn func(s *Status)) {
	j.mu.Lock()
	fn(&j.st)
	j.mu.Unlock()
}

func (j *job) add(n int64) {
	j.mu.Lock()
	j.st.Bytes += n
	j.mu.Unlock()
}

// item is one selected file or folder.
type item struct {
	idx           int // in Spec.Names
	name, dstName string
	dir           bool
	merge         bool // a folder that is already there: files go into it
	again         bool // a Retry into where the earlier try put it
	links         bool // links to files are inside (tar -c would send the links, not the files)
	tar           bool
	dirs          []string // folders inside, relative, parents first
	files         []*file
	bytes         int64
	done          bool   // in its place
	stage         string // a tar item's staging folder, once made (it goes on there after a drop)
	tarCut        bool   // its tar stream was cut: the sums of what it wrote aren't all known
}

type file struct {
	rel     string // "" for an item that is a file
	size    int64
	mtime   time.Time
	perm    fs.FileMode
	sum     string // SHA-256 of what was sent, as hex
	part    string // the .part path at the destination
	final   string
	replace bool // the final name is there already: replace it
	started bool // its .part was begun: after a drop it goes on from there
	made    bool // this transfer made its .part: only then may it be cut or removed
	left    bool // left alone: a link at the destination (counted in Skipped)
	done    bool
}

func (j *job) sides() (src, dst files.FS) {
	if j.spec.Up {
		return j.e.Local, j.remote.FS
	}
	return j.remote.FS, j.e.Local
}

func (j *job) run() {
	defer j.e.wg.Done()
	var err error
	for {
		err = j.work()
		if err == nil || j.ctx.Err() != nil || !j.canResume() {
			break
		}
		if !j.waitLink() {
			break
		}
	}
	var state, msg string
	switch {
	case err == nil:
		state = Done
		msg = j.summary()
		if n := j.status().Resumed; n > 0 {
			msg = strings.TrimPrefix(msg+fmt.Sprintf(" · went on after %s", plural(n, "drop")), " · ")
		}
	case j.ctx.Err() != nil:
		state, msg = Cancelled, "Cancelled. Its unfinished parts were removed; what had arrived complete stays."
		if j.isOffline() {
			msg = "Cancelled while the link was down. What had arrived complete stays; unfinished parts on the server stay too, as hidden .NAME.rc-….part files. Retry removes them."
			j.cleanup(j.items) // this computer's side, at least
		}
	default:
		state, msg = Failed, j.explain(err)
	}
	j.e.finish(j, state, msg)
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

// canResume says the last error was the link dropping, and the transfer may wait for it.
func (j *job) canResume() bool {
	return j.e.Reconnect != nil && j.e.rules().Resume && j.remote.Alive != nil && !j.remote.Alive()
}

func (j *job) isOffline() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.offline
}

// resumeDelays are the waits between reconnect tries: soon at first, then every 30 s.
var resumeDelays = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 15 * time.Second, 30 * time.Second}

// waitLink waits until the server can be reached again (a try now and then, or at once when a
// connection to it opens), then hands the transfer its new link. false: cancelled meanwhile.
func (j *job) waitLink() bool {
	if j.remote.Release != nil {
		j.remote.Release() // the dropped connection goes
	}
	dead := *j.remote
	dead.Release = nil
	j.remote = &dead
	j.mu.Lock()
	j.offline = true
	if !j.paused {
		j.st.State = Offline
	}
	j.st.Dropped, j.st.Rate, j.st.Tries, j.st.Needs = true, 0, 0, ""
	pct := ""
	if j.st.Total > 0 {
		pct = fmt.Sprintf(" at %d %%", j.st.Bytes*100/j.st.Total)
	}
	j.st.Msg = fmt.Sprintf("The link to %s dropped%s. It goes on by itself when the link is back; nothing is sent twice.", j.spec.ServerName, pct)
	j.mu.Unlock()
	for try := 0; ; try++ {
		d := resumeDelays[min(try, len(resumeDelays)-1)]
		j.set(func(s *Status) { s.NextTry = time.Now().Add(d).UnixMilli() })
		j.e.emit(j)
		select {
		case <-time.After(d):
		case <-j.kick:
		case <-j.ctx.Done():
			return false
		}
		if err := j.gate(); err != nil { // paused meanwhile: wait for Resume
			return false
		}
		j.set(func(s *Status) { s.Tries++ })
		r, err := j.e.Reconnect(j.ctx, j.spec.ServerID)
		if err != nil {
			if j.ctx.Err() != nil {
				return false
			}
			j.set(func(s *Status) { s.Needs = err.Error() })
			continue
		}
		j.remote, j.resumed = r, true
		j.mu.Lock()
		j.offline = false
		if !j.paused {
			j.st.State = Running
		}
		j.st.Dropped, j.st.NextTry, j.st.Needs, j.st.Msg = false, 0, "", ""
		j.st.Resumed++
		j.mu.Unlock()
		j.e.emit(j)
		return true
	}
}

func (j *job) summary() string {
	s := j.status()
	var parts []string
	switch s.Checked {
	case "sha256":
		parts = append(parts, "SHA-256 matches on both sides")
	case "here":
		parts = append(parts, "checked here only: the server has no sha256sum")
	}
	if s.Tar {
		parts = append(parts, "sent as one tar stream")
	}
	if s.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d left alone", s.Skipped))
	}
	return strings.Join(parts, " · ")
}

func (j *job) explain(err error) string {
	if j.remote.Alive != nil && !j.remote.Alive() {
		j.set(func(s *Status) { s.Dropped = true })
		return fmt.Sprintf("The link to %s dropped. What arrived complete stays; send the rest again with Retry.", j.spec.ServerName)
	}
	var ce *checkError
	if errors.As(err, &ce) {
		return ce.Error()
	}
	return files.Plain(err)
}

type checkError struct{ name string }

func (e *checkError) Error() string {
	return fmt.Sprintf("SHA-256 didn't match for %s: the copy was removed. Try again.", e.name)
}

func (j *job) work() error {
	src, dst := j.sides()
	rules := j.e.rules()
	items := j.items
	if !j.planned {
		j.set(func(s *Status) { s.Phase = "planning" })
		var err error
		if items, err = j.plan(src, dst, rules); err != nil {
			return err
		}
		var total int64
		nfiles := 0
		for _, it := range items {
			total += it.bytes
			nfiles += len(it.files)
		}
		j.set(func(s *Status) { s.Total, s.FilesTotal, s.Phase = total, nfiles, "copying" })
		if free, _, err := dst.Free(j.spec.DstDir); err == nil && free >= 0 && free < total {
			return fmt.Errorf("Not enough space: it needs %s and %s is free there.", human(total), human(free))
		}
		j.items, j.planned = items, true
	} else {
		// after a drop: what is done stays counted; a half-sent file counts again from where it goes on
		var done int64
		nf := 0
		for _, it := range items {
			for _, f := range it.files {
				if f.left {
					continue
				}
				if f.done || (it.tar && f.sum != "" && !it.tarCut) {
					done += f.size
					nf++
				}
			}
		}
		j.set(func(s *Status) { s.Bytes, s.Files, s.Phase = done, nf, "copying" })
	}
	var err error
	checked := "off"
	if rules.Verify {
		checked = "sha256"
	}
	j.set(func(s *Status) { s.Checked = checked })
	for _, it := range items {
		if it.done {
			continue
		}
		if err := j.gate(); err != nil {
			return err
		}
		j.set(func(s *Status) { s.Current = it.name })
		if it.tar {
			j.set(func(s *Status) { s.Tar = true })
			switch {
			case it.stage != "" && j.spec.Up:
				err = j.tarUpAgain(it, rules)
			case it.stage != "":
				err = j.tarDownAgain(it, rules)
			case j.spec.Up:
				err = j.tarUp(it, rules)
			default:
				err = j.tarDown(it, rules)
			}
		} else {
			err = j.copyItem(it, src, dst, rules)
		}
		if err != nil {
			if j.ctx.Err() == nil && j.canResume() {
				return err // the .part files and the staging folder stay, to go on from
			}
			j.cleanup(items)
			return err
		}
		it.done = true
	}
	return nil
}

// plan walks the selection and decides, per item, where it goes and how.
func (j *job) plan(src, dst files.FS, rules Rules) ([]*item, error) {
	var items []*item
	skipped := 0
	tarOK := -1
	dsts := make([]string, len(j.spec.Names))
	for i, name := range j.spec.Names {
		p := src.Join(j.spec.SrcDir, name)
		e, err := src.Stat(p) // a link to a file sends the file
		if err != nil {
			return nil, fmt.Errorf("%s: %s", name, files.Plain(err))
		}
		it := &item{idx: i, name: name, dstName: name, dir: e.Dir}
		if l, err := src.Lstat(p); err == nil && l.Link {
			it.links = true
		}
		if skip, err := j.dest(dst, it); err != nil {
			return nil, err
		} else if skip {
			skipped++
			continue
		}
		if it.dir {
			n, err := j.walk(src, p, "", it)
			if err != nil {
				return nil, err
			}
			skipped += n
		} else {
			it.files = []*file{{size: e.Size, mtime: time.UnixMilli(e.MTime), perm: fs.FileMode(e.Perm)}}
			it.bytes = e.Size
		}
		if rules.Pack && it.dir && !it.merge && (j.spec.Up || !it.links) && len(it.files) >= 50 && it.bytes/int64(len(it.files)) <= 1<<20 {
			if tarOK < 0 {
				tarOK = 0
				if j.hasTools("tar") {
					tarOK = 1
				}
			}
			it.tar = tarOK == 1
		}
		items = append(items, it)
		dsts[i] = it.dstName
	}
	if !j.spec.Up && !dst.Remote() && files.CaseBlind {
		if err := oneNameHere(items); err != nil {
			return nil, err
		}
	}
	j.set(func(s *Status) { s.Skipped, s.Dst = skipped, dsts })
	return items, nil
}

// dest decides where an item goes: under its own name, beside what is there ("name (2)"), into a
// folder of that name that is there (Replace), or nowhere (skip). A Retry goes where the earlier
// try put it, when that is still the same kind of item.
func (j *job) dest(dst files.FS, it *item) (skip bool, err error) {
	if it.idx < len(j.spec.Into) {
		if again := j.spec.Into[it.idx]; again != "" && files.CheckName(again) == nil {
			there, err := dst.Lstat(dst.Join(j.spec.DstDir, again))
			switch {
			case errors.Is(err, fs.ErrNotExist):
				it.dstName = again
				return false, nil
			case err == nil && there.Dir == it.dir && !there.Link:
				it.dstName, it.again, it.merge = again, true, it.dir
				return false, nil
			}
			// something else has that name now: decide again
		}
	}
	there, err := dst.Lstat(dst.Join(j.spec.DstDir, it.name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("%s: %s", it.name, files.Plain(err))
	}
	switch {
	case j.spec.Exists == Skip:
		return true, nil
	case j.spec.Exists == Replace && there.Dir == it.dir && !there.Link:
		it.merge = it.dir
	default: // keep both, or a file and a folder of the same name: never overwrite those
		if it.dstName, err = files.FreeName(dst, j.spec.DstDir, it.name); err != nil {
			return false, err
		}
	}
	return false, nil
}

// oneNameHere refuses a download whose names are different on the server but one name here
// (Windows: A.txt and a.txt, or two names that become the same Windows name): one would
// overwrite the other.
func oneNameHere(items []*item) error {
	key := func(p string) string {
		parts := strings.Split(p, "/")
		for i, x := range parts {
			parts[i] = files.LocalName(x)
		}
		return strings.ToLower(strings.Join(parts, "/"))
	}
	clash := func(a, b string) error {
		return fmt.Errorf("%s and %s are two names on the server but one here: this computer doesn't tell upper and lower case apart. Nothing was copied; rename one on the server first.", a, b)
	}
	tops := map[string]string{}
	for _, it := range items {
		k := key(it.dstName)
		if prev, ok := tops[k]; ok {
			return clash(prev, it.name)
		}
		tops[k] = it.name
		dirs := map[string]string{}
		for _, d := range it.dirs {
			dirs[key(d)] = d
		}
		seen := map[string]string{}
		for _, f := range it.files {
			if f.rel == "" {
				continue
			}
			k := key(f.rel)
			prev, ok := seen[k]
			if !ok {
				prev, ok = dirs[k]
			}
			if ok {
				return clash(path.Join(it.name, prev), path.Join(it.name, f.rel))
			}
			seen[k] = f.rel
		}
		for k, d := range dirs {
			if prev, ok := seen[k]; ok {
				return clash(path.Join(it.name, prev), path.Join(it.name, d))
			}
		}
	}
	return nil
}

// named notes the name an item got, for a Retry.
func (j *job) named(it *item) {
	j.set(func(s *Status) {
		if it.idx < len(s.Dst) {
			s.Dst[it.idx] = it.dstName
		}
	})
}

// walk lists a folder tree. Links to folders are left out (and counted); links to files send the file.
func (j *job) walk(src files.FS, root, rel string, it *item) (skipped int, err error) {
	if err := j.ctx.Err(); err != nil {
		return 0, err
	}
	kids, err := src.List(src.Join(root, rel))
	if err != nil {
		return 0, fmt.Errorf("%s: %s", path.Join(it.name, rel), files.Plain(err))
	}
	for _, k := range kids {
		if k.Name == "" || k.Name == "." || k.Name == ".." || strings.ContainsAny(k.Name, "/\x00") {
			return 0, fmt.Errorf("%s holds a name that can't be copied (%q).", path.Join(it.name, rel), k.Name)
		}
		r := path.Join(rel, k.Name)
		switch {
		case k.Link && k.Dir:
			skipped++
		case k.Dir:
			it.dirs = append(it.dirs, r)
			n, err := j.walk(src, root, r, it)
			if err != nil {
				return 0, err
			}
			skipped += n
		case k.Link && k.Broken:
			skipped++
		default:
			it.files = append(it.files, &file{rel: r, size: k.Size, mtime: time.UnixMilli(k.MTime), perm: fs.FileMode(k.Perm)})
			it.bytes += k.Size
			it.links = it.links || k.Link
		}
	}
	return skipped, nil
}

// hasTools checks that the server has these commands.
func (j *job) hasTools(names ...string) bool {
	var out bytes.Buffer
	cmd := ""
	for _, n := range names {
		cmd += "command -v " + n + " >/dev/null && "
	}
	err := j.remote.Exec(j.ctx, posix(cmd+"echo ok"), nil, &out)
	return err == nil && strings.TrimSpace(out.String()) == "ok"
}

func relJoin(f files.FS, base string, rel string) string {
	if rel == "" {
		return base
	}
	return f.Join(append([]string{base}, strings.Split(rel, "/")...)...)
}

// ---------------------------------------------------------------- file by file

func (j *job) copyItem(it *item, src, dst files.FS, rules Rules) error {
	srcBase := src.Join(j.spec.SrcDir, it.name)
	dstBase := dst.Join(j.spec.DstDir, it.dstName)
	var linked []string // folders inside that are links at the destination: left alone
	if it.dir {
		if !it.merge && !j.resumed {
			if err := dst.Mkdir(dstBase); err != nil {
				return fmt.Errorf("%s: %s", it.dstName, files.Plain(err))
			}
		} else if err := dst.MkdirAll(dstBase); err != nil {
			return fmt.Errorf("%s: %s", it.dstName, files.Plain(err))
		}
		for _, d := range it.dirs {
			if under(linked, d) {
				continue
			}
			p := relJoin(dst, dstBase, d)
			if it.merge {
				// a folder that is there: a link (or a file) in its place is left alone, never followed
				if e, err := dst.Lstat(p); err == nil && (e.Link || !e.Dir) {
					linked = append(linked, d)
					continue
				}
			}
			if err := dst.MkdirAll(p); err != nil {
				return fmt.Errorf("%s: %s", path.Join(it.dstName, d), files.Plain(err))
			}
		}
	}
	var todo []*file
	for _, f := range it.files {
		if f.done {
			continue
		}
		if f.part == "" { // otherwise planned before a drop
			f.final = relJoin(dst, dstBase, f.rel)
			at := f.final // where it was planned: the .part goes beside it
			j.dropOld(dst, at)
			if it.merge || !it.dir {
				if err := j.taken(dst, it, f, linked); err != nil {
					return err
				}
				if f.done {
					continue
				}
			}
			f.part = partName(dst, at, j.tag)
		}
		todo = append(todo, f)
	}
	// small files several at a time (each costs a few round trips), big ones one by one
	const batch = 256
	for start := 0; start < len(todo); start += batch {
		group := todo[start:min(start+batch, len(todo))]
		if err := j.copyGroup(it, group, src, dst, srcBase, rules); err != nil {
			return err
		}
		if err := j.verify(group, rules, func(f *file) string {
			if j.spec.Up {
				return f.part
			}
			return relJoin(src, srcBase, f.rel)
		}, func(f *file) (string, error) { return hashFile(dst, f.part) }); err != nil {
			return err
		}
		j.set(func(s *Status) { s.Phase = "finishing" })
		for _, f := range group {
			var err error
			if f.replace {
				err = dst.Replace(f.part, f.final)
			} else {
				err = dst.Rename(f.part, f.final)
			}
			if err != nil {
				return fmt.Errorf("%s: %s", path.Join(it.dstName, f.rel), files.Plain(err))
			}
			_ = dst.Chtimes(f.final, f.mtime)
			f.done = true
		}
		j.set(func(s *Status) { s.Phase = "copying" })
	}
	return nil
}

// under says rel is one of dirs or inside one.
func under(dirs []string, rel string) bool {
	for _, d := range dirs {
		if rel == d || strings.HasPrefix(rel, d+"/") {
			return true
		}
	}
	return false
}

// taken looks at a file's final name before it is sent. A link there (or in a linked folder) is
// left alone. Otherwise a file there is replaced; on a Retry, one that arrived already (same size
// and time) isn't sent again, and a different one is replaced, kept beside or skipped as first chosen.
func (j *job) taken(dst files.FS, it *item, f *file, linked []string) error {
	leave := func() {
		f.done, f.left = true, true
		j.set(func(s *Status) { s.Skipped, s.Total, s.FilesTotal = s.Skipped+1, s.Total-f.size, s.FilesTotal-1 })
	}
	if under(linked, f.rel) {
		leave()
		return nil
	}
	e, err := dst.Lstat(f.final)
	if err != nil {
		return nil // not there (anything else shows when it is placed)
	}
	switch {
	case e.Link:
		leave()
	case it.again && !e.Dir && e.Size == f.size && time.UnixMilli(e.MTime).Unix() == f.mtime.Unix():
		f.done = true // it arrived in the earlier try
		j.add(f.size)
		j.set(func(s *Status) { s.Files++ })
	case it.again && j.spec.Exists == Skip:
		leave()
	case it.again && j.spec.Exists == Keep:
		dir := dst.Dir(f.final)
		name, err := files.FreeName(dst, dir, dst.Base(f.final))
		if err != nil {
			return err
		}
		f.final = dst.Join(dir, name)
		if f.rel == "" {
			it.dstName = name
			j.named(it)
		}
	case j.spec.Exists == Replace:
		f.replace = true
	}
	// otherwise it came meanwhile: the rename into place fails rather than replace it
	return nil
}

// partName gives a file its own hidden temporary name beside where it goes: with the transfer's
// random tag, so it can never be a file of yours or another transfer's, and the same on every try
// of that transfer.
func partName(f files.FS, at, tag string) string {
	sum := sha256.Sum256([]byte(at))
	return f.Join(f.Dir(at), fmt.Sprintf(".%s.rc-%s-%s.part", files.CutName(f.Base(at), 200), tag,
		hex.EncodeToString(sum[:4])))
}

// dropOld removes the .part a Retry's earlier try left for a file (cancelled or failed while the
// link was down). Only a plain file with that try's tag in its name.
func (j *job) dropOld(f files.FS, at string) {
	if j.spec.Old == "" {
		return
	}
	old := partName(f, at, j.spec.Old)
	if e, err := f.Lstat(old); err == nil && !e.Dir && !e.Link {
		_ = f.Remove(old)
	}
}

// isTag reports whether s looks like a job tag (12 hex digits).
func isTag(s string) bool {
	if len(s) != 12 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (j *job) copyGroup(it *item, group []*file, src, dst files.FS, srcBase string, rules Rules) error {
	work := make(chan *file)
	errs := make(chan error, 4)
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(j.ctx)
	defer cancel()
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range work {
				if err := j.copyFile(ctx, f, src, dst, relJoin(src, srcBase, f.rel), rules); err != nil {
					errs <- fmt.Errorf("%s: %w", path.Join(it.name, f.rel), err)
					cancel()
					return
				}
			}
		}()
	}
	var sendErr error
	for i, f := range group {
		if ctx.Err() != nil {
			break
		}
		if f.size > 4<<20 && i > 0 {
			// a big file goes alone: wait for the small ones before it
			close(work)
			wg.Wait()
			select {
			case sendErr = <-errs:
				return sendErr
			default:
			}
			if err := j.copyFile(ctx, f, src, dst, relJoin(src, srcBase, f.rel), rules); err != nil {
				return fmt.Errorf("%s: %w", path.Join(it.name, f.rel), err)
			}
			return j.copyGroup(it, group[i+1:], src, dst, srcBase, rules)
		}
		select {
		case work <- f:
		case <-ctx.Done():
		}
	}
	close(work)
	wg.Wait()
	select {
	case sendErr = <-errs:
		return sendErr
	default:
	}
	return j.ctx.Err()
}

func (j *job) copyFile(ctx context.Context, f *file, src, dst files.FS, from string, rules Rules) error {
	j.set(func(s *Status) {
		if f.rel != "" {
			s.Current = f.rel
		}
	})
	h := sha256.New()
	var off int64
	if f.started && j.resumed {
		var err error
		if off, h, err = j.goOnFrom(ctx, f, src, dst, from); err != nil {
			return plainErr(err)
		}
	}
	in, err := src.OpenAt(from, off)
	if err != nil {
		return plainErr(err)
	}
	defer in.Close()
	var out io.WriteCloser
	switch {
	case off > 0:
		out, err = dst.Resume(f.part, off)
	case f.made: // its own .part from before a drop: from the start again
		if out, err = dst.Resume(f.part, 0); err != nil {
			out, err = dst.Create(f.part)
		}
	default:
		out, err = dst.Create(f.part) // a new file: fails rather than touch one that is there
		if err != nil && j.resumed {
			// the link may have dropped after the create but before its reply: a file with this
			// transfer's tag in its name can only be that one
			if o, rerr := dst.Resume(f.part, 0); rerr == nil {
				out, err = o, nil
			}
		}
	}
	if err != nil {
		return plainErr(err)
	}
	f.started, f.made = true, true
	j.add(off)
	pw := &progressWriter{j: j, ctx: ctx, w: out, h: h, limit: rules.Limit, start: time.Now()}
	var n int64
	if j.spec.Up {
		// the server file (its ReadFrom) pipelines writes when it can see the size
		n, err = io.Copy(out, sized{io.TeeReader(&progressReader{pw: pw, r: in}, h), f.size - off})
	} else {
		n, err = io.Copy(pw, in) // the server file pipelines reads (WriteTo)
	}
	n += off
	cerr := out.Close()
	if err == nil {
		err = cerr
	}
	if err != nil {
		return plainErr(err)
	}
	f.size = n
	f.sum = hex.EncodeToString(h.Sum(nil))
	_ = dst.Chmod(f.part, f.perm|0o200) // keep the mode (an executable stays one); stay writable for us
	j.set(func(s *Status) { s.Files++ })
	return nil
}

// resumeBackoff is how much of a half-sent upload is sent again when the server can't check it: the
// SFTP client writes up to 64 pieces of 32 KiB at once, so a drop can leave gaps that close to the end.
const resumeBackoff = 8 << 20

// goOnFrom finds where a half-sent file goes on, and the hash of what is there already. Every byte
// before that point is checked: by the server's sha256sum (uploads), or read here (downloads, where
// this computer wrote it in order). Without sha256sum, an upload backs off 8 MiB; the SHA-256 check
// at the end covers the whole file in any case.
func (j *job) goOnFrom(ctx context.Context, f *file, src, dst files.FS, from string) (int64, hash.Hash, error) {
	h := sha256.New()
	e, err := dst.Stat(f.part)
	if err != nil || e.Dir || e.Size <= 0 || e.Size > f.size {
		return 0, h, nil
	}
	size := e.Size
	if !j.spec.Up { // a download: the .part is here, written in order
		r, err := dst.Open(f.part)
		if err != nil {
			return 0, sha256.New(), nil
		}
		n, err := io.CopyN(h, r, size)
		r.Close()
		if err != nil || n != size {
			return 0, sha256.New(), nil
		}
		return size, h, nil
	}
	sums, err := remoteSums(ctx, j.remote.Exec, []string{f.part})
	switch {
	case err == nil:
		if err := hashPrefix(h, src, from, size); err != nil {
			return 0, sha256.New(), err
		}
		if sums[f.part] == hex.EncodeToString(h.Sum(nil)) {
			return size, h, nil
		}
		return 0, sha256.New(), nil // not what was sent: send it all again
	case errors.Is(err, errNoSum):
		off := max(0, size-resumeBackoff) &^ (32<<10 - 1)
		if err := hashPrefix(h, src, from, off); err != nil {
			return 0, sha256.New(), err
		}
		return off, h, nil
	default:
		return 0, h, err
	}
}

func hashPrefix(h hash.Hash, f files.FS, p string, n int64) error {
	if n == 0 {
		return nil
	}
	r, err := f.Open(p)
	if err != nil {
		return err
	}
	defer r.Close()
	got, err := io.CopyN(h, r, n)
	if err == nil && got != n {
		err = io.ErrUnexpectedEOF
	}
	return err
}

func plainErr(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	return errors.New(files.Plain(err))
}

// sized lets the SFTP file see the size, so it sends many writes at once.
type sized struct {
	r    io.Reader
	size int64
}

func (s sized) Read(p []byte) (int, error) { return s.r.Read(p) }
func (s sized) Size() int64                { return s.size }

// progressWriter counts bytes, waits out a pause, keeps to the speed limit and hashes (downloads).
type progressWriter struct {
	j     *job
	ctx   context.Context
	w     io.Writer
	h     io.Writer
	limit int64
	start time.Time
	sent  int64
}

func (p *progressWriter) tick(n int) error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	if err := p.j.gate(); err != nil {
		return err
	}
	p.j.add(int64(n))
	p.sent += int64(n)
	if p.limit > 0 {
		want := time.Duration(float64(p.sent) / float64(p.limit) * float64(time.Second))
		if d := want - time.Since(p.start); d > 0 {
			select {
			case <-time.After(d):
			case <-p.ctx.Done():
				return p.ctx.Err()
			}
		}
	}
	return nil
}

func (p *progressWriter) Write(b []byte) (int, error) {
	if err := p.tick(0); err != nil {
		return 0, err
	}
	n, err := p.w.Write(b)
	if n > 0 {
		p.h.Write(b[:n])
		if terr := p.tick(n); terr != nil && err == nil {
			err = terr
		}
	}
	return n, err
}

type progressReader struct {
	pw *progressWriter
	r  io.Reader
}

func (p *progressReader) Read(b []byte) (int, error) {
	if err := p.pw.tick(0); err != nil {
		return 0, err
	}
	n, err := p.r.Read(b)
	if n > 0 {
		if terr := p.pw.tick(n); terr != nil && err == nil {
			err = terr
		}
	}
	return n, err
}

// ---------------------------------------------------------------- the check

// verify compares each file's SHA-256 with the server's: remotePath says which server file holds it,
// localSum hashes the copy here when the server can't (no sha256sum: then it reads its copy back).
func (j *job) verify(group []*file, rules Rules, remotePath func(*file) string, readBack func(*file) (string, error)) error {
	if !rules.Verify || len(group) == 0 {
		return nil
	}
	j.set(func(s *Status) { s.Phase = "checking" })
	paths := make([]string, len(group))
	for i, f := range group {
		paths[i] = remotePath(f)
	}
	sums, err := remoteSums(j.ctx, j.remote.Exec, paths)
	if errors.Is(err, errNoSum) {
		j.set(func(s *Status) { s.Checked = "here" })
		if !j.spec.Up {
			return nil // what arrived was hashed as it was written; the server can't say more
		}
		for _, f := range group {
			got, err := readBack(f)
			if err != nil {
				return err
			}
			if got != f.sum {
				return j.badSum(f)
			}
		}
		return nil
	}
	if err != nil {
		return err
	}
	for i, f := range group {
		if sums[paths[i]] != f.sum {
			return j.badSum(f)
		}
	}
	return nil
}

func (j *job) badSum(f *file) error {
	name := f.rel
	if name == "" {
		_, dst := j.sides()
		name = dst.Base(f.final)
	}
	return &checkError{name}
}

var errNoSum = errors.New("no sha256sum on the server")

// remoteSums runs sha256sum on the server for many files at once (names go NUL-separated on stdin).
func remoteSums(ctx context.Context, exec ExecFunc, paths []string) (map[string]string, error) {
	var in bytes.Buffer
	for _, p := range paths {
		in.WriteString(p)
		in.WriteByte(0)
	}
	var out bytes.Buffer
	err := exec(ctx, posix("command -v sha256sum >/dev/null || exit 127; xargs -0 -r sha256sum -z --"), &in, &out)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if strings.Contains(err.Error(), "127") || strings.Contains(err.Error(), "invalid option") ||
			strings.Contains(err.Error(), "unrecognized option") {
			return nil, errNoSum
		}
		return nil, fmt.Errorf("The server's SHA-256 check failed: %v", err)
	}
	sums := map[string]string{}
	for _, rec := range bytes.Split(out.Bytes(), []byte{0}) {
		if len(rec) < 66 {
			continue
		}
		sums[string(rec[66:])] = string(rec[:64])
	}
	return sums, nil
}

func hashFile(f files.FS, p string) (string, error) {
	r, err := f.Open(p)
	if err != nil {
		return "", err
	}
	defer r.Close()
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// cleanup removes this transfer's own unfinished work: .part files it made that didn't take their
// name, and staging folders. It never touches anything else. On a dropped link, the server's side stays.
func (j *job) cleanup(items []*item) {
	_, dst := j.sides()
	alive := j.remote.Alive == nil || j.remote.Alive()
	if dst.Remote() && !alive {
		return
	}
	for _, it := range items {
		for _, f := range it.files {
			if !f.done && f.made {
				_ = dst.Remove(f.part)
			}
		}
	}
	if j.stageMade {
		_ = files.RemoveTree(dst, j.stage)
	}
}

func human(n int64) string {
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

// newStage makes the hidden staging folder of a tar stream, beside where the item goes. Its name is
// random, so it can never be something of yours.
func (j *job) newStage(dst files.FS) (string, error) {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	j.stage = dst.Join(j.spec.DstDir, ".rc-part-"+hex.EncodeToString(b))
	if err := dst.Mkdir(j.stage); err != nil {
		return "", fmt.Errorf("The staging folder can't be made in %s: %s", j.spec.DstDir, files.Plain(err))
	}
	j.stageMade = true
	return j.stage, nil
}

// shq quotes a word for a POSIX shell.
func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// posix runs a script with sh, whatever the login shell is.
func posix(script string) string { return "sh -c " + shq(script) }
