package xfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"

	"srtstudio/internal/files"
)

// A link that drops after a set number of bytes, then a new one when the transfer asks for it.

type cutConn struct {
	net.Conn
	left *atomic.Int64 // bytes until the cut
	cut  func()
}

func (c cutConn) count(n int) {
	if c.left.Add(-int64(n)) <= 0 {
		c.cut()
	}
}
func (c cutConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.count(n)
	return n, err
}
func (c cutConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.count(n)
	return n, err
}

type link struct {
	t      *testing.T
	r      *rig
	mu     sync.Mutex
	alive  atomic.Bool
	closes []func()
	// bytes the server side handled on each connection, and Resume offsets asked for
	resumes []int64
	dials   int
}

// dial opens a connection to the rig's server. cutAfter > 0 drops it after that many bytes.
func (l *link) dial(cutAfter int64) *Remote {
	c1, c2 := net.Pipe()
	var once sync.Once
	alive := &atomic.Bool{}
	alive.Store(true)
	cut := func() {
		once.Do(func() {
			alive.Store(false)
			go func() { c1.Close(); c2.Close() }()
		})
	}
	var srvConn net.Conn = c1
	left := &atomic.Int64{}
	left.Store(1 << 62)
	if cutAfter > 0 {
		left.Store(cutAfter)
		srvConn = cutConn{Conn: c1, left: left, cut: cut}
	}
	srv, err := sftp.NewServer(srvConn)
	if err != nil {
		l.t.Fatal(err)
	}
	go srv.Serve()
	cl, err := sftp.NewClientPipe(c2, c2, sftp.UseConcurrentWrites(true), sftp.UseConcurrentReads(true))
	if err != nil {
		l.t.Fatal(err)
	}
	l.mu.Lock()
	l.dials++
	l.closes = append(l.closes, func() { cl.Close(); srv.Close() })
	l.mu.Unlock()
	// commands (tar, sha256sum) use the same link: they stop with it
	exec := func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
		if !alive.Load() {
			return errors.New("connection lost")
		}
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		count := func(n int) {
			if cutAfter > 0 && left.Add(-int64(n)) <= 0 {
				cut()
			}
		}
		if stdin != nil {
			stdin = countReader{stdin, count}
		}
		if stdout != nil {
			stdout = countWriter{stdout, count}
		}
		done := make(chan struct{})
		go func() {
			for alive.Load() {
				select {
				case <-done:
					return
				case <-time.After(5 * time.Millisecond):
				}
			}
			stop()
		}()
		err := l.r.exec(ctx, cmd, stdin, stdout)
		close(done)
		if !alive.Load() {
			return errors.New("connection lost")
		}
		return err
	}
	fs := resumeFS{FS: files.Remote{C: cl}, l: l}
	return &Remote{FS: fs, Exec: exec, Alive: alive.Load, Release: func() {}}
}

type countReader struct {
	r io.Reader
	n func(int)
}

func (c countReader) Read(p []byte) (int, error) { n, err := c.r.Read(p); c.n(n); return n, err }

type countWriter struct {
	w io.Writer
	n func(int)
}

func (c countWriter) Write(p []byte) (int, error) { c.n(len(p)); return c.w.Write(p) }

// resumeFS notes where uploads go on from.
type resumeFS struct {
	files.FS
	l *link
}

func (f resumeFS) Resume(p string, off int64) (io.WriteCloser, error) {
	f.l.mu.Lock()
	f.l.resumes = append(f.l.resumes, off)
	f.l.mu.Unlock()
	return f.FS.Resume(p, off)
}

func newLink(t *testing.T) (*rig, *link) {
	r := newRig(t)
	r.rules.Resume = true
	l := &link{t: t, r: r}
	t.Cleanup(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, c := range l.closes {
			c()
		}
	})
	r.eng.Reconnect = func(ctx context.Context, serverID string) (*Remote, error) { return l.dial(0), nil }
	return r, l
}

func randomFile(t *testing.T, p string, n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	write(t, p, b)
	return b
}

func TestUploadGoesOnAfterADrop(t *testing.T) {
	r, l := newLink(t)
	data := randomFile(t, filepath.Join(r.local, "big.bin"), 24<<20)
	id, err := r.eng.Add(Spec{Up: true, ServerID: "s1", ServerName: "lab", SrcDir: r.local, Names: []string{"big.bin"},
		DstDir: r.server, Exists: Keep}, l.dial(10<<20))
	if err != nil {
		t.Fatal(err)
	}
	st := r.wait()
	if st.ID != id || st.State != Done {
		t.Fatalf("%s: %s", st.State, st.Msg)
	}
	if st.Resumed != 1 || !strings.Contains(st.Msg, "went on after 1 drop") {
		t.Fatalf("resumed %d: %s", st.Resumed, st.Msg)
	}
	got, _ := os.ReadFile(filepath.Join(r.server, "big.bin"))
	if !bytes.Equal(got, data) {
		t.Fatal("the file on the server differs")
	}
	if fi, _ := os.Stat(filepath.Join(r.server, "big.bin")); len(l.resumes) != 1 || l.resumes[0] < 4<<20 || fi == nil {
		t.Fatalf("it should go on from what arrived, not from the start: %v", l.resumes)
	}
	if l := leftovers(r.server); len(l) > 0 {
		t.Fatal(".part left behind:", l)
	}
}

func TestDownloadGoesOnAfterADrop(t *testing.T) {
	r, l := newLink(t)
	data := randomFile(t, filepath.Join(r.server, "big.bin"), 24<<20)
	var offline atomic.Bool
	r.eng.OnChange = func(s Status) {
		if s.State == Offline {
			offline.Store(true)
		}
	}
	if _, err := r.eng.Add(Spec{ServerID: "s1", ServerName: "lab", SrcDir: r.server, Names: []string{"big.bin"},
		DstDir: r.local, Exists: Keep}, l.dial(10<<20)); err != nil {
		t.Fatal(err)
	}
	st := r.wait()
	if st.State != Done || st.Resumed != 1 || !offline.Load() {
		t.Fatalf("%s (resumed %d, offline seen %v): %s", st.State, st.Resumed, offline.Load(), st.Msg)
	}
	got, _ := os.ReadFile(filepath.Join(r.local, "big.bin"))
	if !bytes.Equal(got, data) {
		t.Fatal("the downloaded file differs")
	}
}

func smallFiles(t *testing.T, dir string, n int) map[string][]byte {
	out := map[string][]byte{}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("d%d/sub%d/f%03d.txt", i%3, i%2, i)
		out[name] = randomFile(t, filepath.Join(dir, "many", name), 20<<10+i)
	}
	return out
}

func checkTree(t *testing.T, dir string, want map[string][]byte) {
	t.Helper()
	n := 0
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			n++
		}
		return nil
	})
	if n != len(want) {
		t.Fatalf("%d files in %s, want %d", n, dir, len(want))
	}
	for name, b := range want {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, b) {
			t.Fatalf("%s differs (%v)", name, err)
		}
	}
}

func TestTarFolderGoesOnAfterADrop(t *testing.T) {
	for _, up := range []bool{true, false} {
		name := map[bool]string{true: "up", false: "down"}[up]
		t.Run(name, func(t *testing.T) {
			r, l := newLink(t)
			src, dst := r.local, r.server
			if !up {
				src, dst = r.server, r.local
			}
			want := smallFiles(t, src, 80)
			if _, err := r.eng.Add(Spec{Up: up, ServerID: "s1", ServerName: "lab", SrcDir: src, Names: []string{"many"},
				DstDir: dst, Exists: Keep}, l.dial(900<<10)); err != nil {
				t.Fatal(err)
			}
			st := r.wait()
			if st.State != Done || st.Resumed != 1 || !st.Tar {
				t.Fatalf("%s (resumed %d, tar %v): %s", st.State, st.Resumed, st.Tar, st.Msg)
			}
			checkTree(t, filepath.Join(dst, "many"), want)
			left, _ := filepath.Glob(filepath.Join(dst, ".rc-part-*"))
			if len(left) != 0 {
				t.Fatalf("staging folder left: %v", left)
			}
		})
	}
}

func TestManyFilesGoOnWithoutSendingDoneOnesAgain(t *testing.T) {
	r, l := newLink(t)
	r.rules.Pack = false // file by file: done files must not be sent again
	want := smallFiles(t, r.local, 60)
	if _, err := r.eng.Add(Spec{Up: true, ServerID: "s1", ServerName: "lab", SrcDir: r.local, Names: []string{"many"},
		DstDir: r.server, Exists: Keep}, l.dial(700<<10)); err != nil {
		t.Fatal(err)
	}
	st := r.wait()
	if st.State != Done || st.Resumed != 1 {
		t.Fatalf("%s: %s", st.State, st.Msg)
	}
	checkTree(t, filepath.Join(r.server, "many"), want)
	if st.Bytes != st.Total || st.Files != st.FilesTotal {
		t.Fatalf("counted %d/%d bytes, %d/%d files", st.Bytes, st.Total, st.Files, st.FilesTotal)
	}
}

func TestWaitsUntilTheLinkIsBackAndCanBeCancelled(t *testing.T) {
	r, l := newLink(t)
	var tries atomic.Int32
	r.eng.Reconnect = func(ctx context.Context, serverID string) (*Remote, error) {
		tries.Add(1)
		return nil, errors.New("the VPN isn't back yet")
	}
	resumeDelays = []time.Duration{20 * time.Millisecond}
	defer func() {
		resumeDelays = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 15 * time.Second, 30 * time.Second}
	}()
	randomFile(t, filepath.Join(r.server, "big.bin"), 8<<20)
	id, _ := r.eng.Add(Spec{ServerID: "s1", ServerName: "lab", SrcDir: r.server, Names: []string{"big.bin"},
		DstDir: r.local, Exists: Keep}, l.dial(2<<20))
	deadline := time.Now().Add(10 * time.Second)
	for tries.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	q := r.eng.List()
	if len(q) != 1 || q[0].State != Offline || q[0].Needs != "the VPN isn't back yet" || !q[0].Dropped {
		t.Fatalf("queue: %+v", q)
	}
	r.eng.Cancel(id)
	st := r.wait()
	if st.State != Cancelled || !strings.Contains(st.Msg, "while the link was down") {
		t.Fatalf("%s: %s", st.State, st.Msg)
	}
	if l := leftovers(r.local); len(l) > 0 {
		t.Fatal("this computer's .part should go when it is cancelled:", l)
	}
}

func TestKickTriesAtOnce(t *testing.T) {
	r, l := newLink(t)
	var back atomic.Bool
	r.eng.Reconnect = func(ctx context.Context, serverID string) (*Remote, error) {
		if !back.Load() {
			return nil, errors.New("not yet")
		}
		return l.dial(0), nil
	}
	data := randomFile(t, filepath.Join(r.local, "a.bin"), 6<<20)
	r.eng.Add(Spec{Up: true, ServerID: "s1", ServerName: "lab", SrcDir: r.local, Names: []string{"a.bin"},
		DstDir: r.server, Exists: Keep}, l.dial(2<<20))
	time.Sleep(2500 * time.Millisecond) // the first try (after 2 s) fails
	back.Store(true)
	start := time.Now()
	r.eng.Kick("s1")
	st := r.wait()
	if st.State != Done || time.Since(start) > 4*time.Second {
		t.Fatalf("%s after %s: %s", st.State, time.Since(start), st.Msg)
	}
	got, _ := os.ReadFile(filepath.Join(r.server, "a.bin"))
	if !bytes.Equal(got, data) {
		t.Fatal("differs")
	}
}

func TestNoResumeStopsAsBefore(t *testing.T) {
	r, l := newLink(t)
	r.rules.Resume = false
	randomFile(t, filepath.Join(r.local, "a.bin"), 6<<20)
	r.eng.Add(Spec{Up: true, ServerID: "s1", ServerName: "lab", SrcDir: r.local, Names: []string{"a.bin"},
		DstDir: r.server, Exists: Keep}, l.dial(2<<20))
	st := r.wait()
	if st.State != Failed || !st.Dropped || !strings.Contains(st.Msg, "Retry") {
		t.Fatalf("%s: %s", st.State, st.Msg)
	}
	if l.dials != 1 {
		t.Fatalf("it reconnected %d times", l.dials-1)
	}
}

func TestUploadWithoutSha256sumBacksOff(t *testing.T) {
	r, l := newLink(t)
	base := r.exec
	r.exec = func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
		if strings.Contains(cmd, "sha256sum") {
			return errors.New("exit status 127")
		}
		return base(ctx, cmd, stdin, stdout)
	}
	data := randomFile(t, filepath.Join(r.local, "big.bin"), 30<<20)
	r.eng.Add(Spec{Up: true, ServerID: "s1", ServerName: "lab", SrcDir: r.local, Names: []string{"big.bin"},
		DstDir: r.server, Exists: Keep}, l.dial(16<<20))
	st := r.wait()
	if st.State != Done || st.Checked != "here" {
		t.Fatalf("%s (%s): %s", st.State, st.Checked, st.Msg)
	}
	if len(l.resumes) != 1 || l.resumes[0]%(32<<10) != 0 || l.resumes[0] > 16<<20-resumeBackoff {
		t.Fatalf("it should back off 8 MiB: %v", l.resumes)
	}
	got, _ := os.ReadFile(filepath.Join(r.server, "big.bin"))
	if !bytes.Equal(got, data) {
		t.Fatal("differs")
	}
}

// dropCreateFS drops the link right after the server made a .part, before the reply arrives.
type dropCreateFS struct {
	files.FS
	alive *atomic.Bool
	once  *sync.Once
}

func (f dropCreateFS) Create(p string) (io.WriteCloser, error) {
	if !strings.HasSuffix(p, ".part") {
		return f.FS.Create(p)
	}
	var err error
	f.once.Do(func() {
		var w io.WriteCloser
		if w, err = f.FS.Create(p); err == nil {
			w.Close()
			f.alive.Store(false)
			err = errors.New("connection lost")
		}
	})
	if err != nil {
		return nil, err
	}
	return f.FS.Create(p)
}

func TestADropRightAfterTheCreateGoesOn(t *testing.T) {
	r, l := newLink(t)
	data := randomFile(t, filepath.Join(r.local, "big.bin"), 1<<20)
	rem := l.dial(0)
	alive := &atomic.Bool{}
	alive.Store(true)
	rem.FS = dropCreateFS{FS: rem.FS, alive: alive, once: &sync.Once{}}
	rem.Alive = alive.Load
	r.rules.Pack = false
	if _, err := r.eng.Add(Spec{Up: true, ServerID: "s1", ServerName: "lab", SrcDir: r.local, Names: []string{"big.bin"},
		DstDir: r.server, Exists: Keep}, rem); err != nil {
		t.Fatal(err)
	}
	st := r.wait()
	if st.State != Done || st.Resumed != 1 {
		t.Fatalf("%s (resumed %d): %s", st.State, st.Resumed, st.Msg)
	}
	if got, _ := os.ReadFile(filepath.Join(r.server, "big.bin")); !bytes.Equal(got, data) {
		t.Fatal("the file on the server differs")
	}
	if l := leftovers(r.server); len(l) > 0 {
		t.Fatal(".part left behind:", l)
	}
}
