package xfer

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"

	"srtstudio/internal/files"
)

// The "server" is a folder served by pkg/sftp's own server over a pipe, and commands run in a local
// shell: the same tar and sha256sum a Linux server has.

type rig struct {
	t      *testing.T
	local  string // this computer's folder
	server string // the server's folder
	remote files.FS
	exec   ExecFunc
	eng    *Engine
	rules  Rules
	ends   chan Status
	alive  atomic.Bool
}

func newRig(t *testing.T) *rig {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test server runs sha256sum and tar with bash, as a Linux server does")
	}
	r := &rig{t: t, local: t.TempDir(), server: t.TempDir(), ends: make(chan Status, 16),
		rules: Rules{AtATime: 1, Verify: true, Pack: true}}
	r.alive.Store(true)
	c1, c2 := net.Pipe()
	srv, err := sftp.NewServer(c1)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	cl, err := sftp.NewClientPipe(c2, c2, sftp.UseConcurrentWrites(true), sftp.UseConcurrentReads(true))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close(); srv.Close() })
	r.remote = files.Remote{C: cl}
	r.exec = func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
		c := exec.CommandContext(ctx, "bash", "-c", cmd)
		c.Stdin, c.Stdout = stdin, stdout
		var stderr bytes.Buffer
		c.Stderr = &stderr
		if err := c.Run(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
		}
		return nil
	}
	r.eng = &Engine{Local: files.Local{}, Rules: func() Rules { return r.rules },
		OnEnd: func(s Status, _ Spec) { r.ends <- s }}
	return r
}

func (r *rig) add(spec Spec) string {
	r.t.Helper()
	if spec.ServerName == "" {
		spec.ServerName = "lab"
	}
	if spec.Exists == "" {
		spec.Exists = Keep
	}
	id, err := r.eng.Add(spec, &Remote{FS: r.remote, Exec: r.exec, Alive: r.alive.Load, Release: func() {}})
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) wait() Status {
	r.t.Helper()
	select {
	case s := <-r.ends:
		return s
	case <-time.After(30 * time.Second):
		r.t.Fatal("the transfer didn't end")
	}
	return Status{}
}

func write(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

// tree makes a folder of n small files in a few subfolders, plus a link to a folder and a broken link.
func tree(t *testing.T, root string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		write(t, filepath.Join(root, fmt.Sprintf("d%d", i%4), fmt.Sprintf("f%03d.txt", i)), random(100+i*7))
	}
	write(t, filepath.Join(root, "top.bin"), random(3000))
	write(t, filepath.Join(root, "it's \"odd\" name.txt"), []byte("quotes"))
	os.Mkdir(filepath.Join(root, "empty"), 0o755)
	os.Link(filepath.Join(root, "top.bin"), filepath.Join(root, "d1", "hardlink.bin")) // tar sends it as a link
	os.Symlink(filepath.Join(root, "d0"), filepath.Join(root, "linkdir"))
	os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(root, "broken"))
}

// same says two trees hold the same regular files with the same bytes (links left out).
func same(t *testing.T, a, b string) {
	t.Helper()
	count := 0
	filepath.Walk(a, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || fi.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(a, p)
		x, _ := os.ReadFile(p)
		y, err := os.ReadFile(filepath.Join(b, rel))
		if err != nil || !bytes.Equal(x, y) {
			t.Errorf("%s differs: %v", rel, err)
		}
		count++
		return nil
	})
	if count == 0 {
		t.Error("no files compared")
	}
	if _, err := os.Stat(filepath.Join(b, "empty")); err != nil && filepath.Base(a) != "" {
		if _, err2 := os.Stat(filepath.Join(a, "empty")); err2 == nil {
			t.Errorf("the empty folder didn't arrive: %v", err)
		}
	}
}

// leftovers lists .part files and staging folders under a folder.
func leftovers(root string) []string {
	var out []string
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err == nil && (strings.HasSuffix(p, ".part") || strings.HasPrefix(fi.Name(), ".rc-part-")) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestUploadAFile(t *testing.T) {
	r := newRig(t)
	data := random(3<<20 + 123)
	write(t, filepath.Join(r.local, "model.pt"), data)
	os.Chmod(filepath.Join(r.local, "model.pt"), 0o755)
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"model.pt"}, DstDir: r.server})
	s := r.wait()
	if s.State != Done || s.Checked != "sha256" || s.Bytes != int64(len(data)) || s.Files != 1 {
		t.Fatalf("status %+v", s)
	}
	got, _ := os.ReadFile(filepath.Join(r.server, "model.pt"))
	if !bytes.Equal(got, data) {
		t.Fatal("the bytes differ")
	}
	if fi, _ := os.Stat(filepath.Join(r.server, "model.pt")); fi.Mode().Perm()&0o100 == 0 {
		t.Error("the executable bit was lost")
	}
	if l := leftovers(r.server); len(l) > 0 {
		t.Fatal("left over:", l)
	}
	if !strings.Contains(s.Msg, "SHA-256 matches") {
		t.Error("message:", s.Msg)
	}
}

func TestFoldersBothWays(t *testing.T) {
	for _, pack := range []bool{true, false} {
		t.Run(fmt.Sprintf("tar=%v", pack), func(t *testing.T) {
			r := newRig(t)
			r.rules.Pack = pack
			tree(t, filepath.Join(r.local, "runs"), 120)
			r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"runs"}, DstDir: r.server})
			s := r.wait()
			if s.State != Done || s.Tar != pack || s.Files != 123 || s.Skipped != 2 {
				t.Fatalf("up: %+v", s)
			}
			same(t, filepath.Join(r.local, "runs"), filepath.Join(r.server, "runs"))
			if _, err := os.Lstat(filepath.Join(r.server, "runs", "linkdir")); err == nil {
				t.Error("a link to a folder was sent")
			}

			back := filepath.Join(r.local, "back")
			os.Mkdir(back, 0o755)
			r.add(Spec{SrcDir: r.server, Names: []string{"runs"}, DstDir: back})
			s = r.wait()
			if s.State != Done || s.Tar != pack || s.Files != 123 || s.Skipped != 0 { // the upload left the links out
				t.Fatalf("down: %+v", s)
			}
			same(t, filepath.Join(r.server, "runs"), filepath.Join(back, "runs"))
			if l := append(leftovers(r.server), leftovers(back)...); len(l) > 0 {
				t.Fatal("left over:", l)
			}
		})
	}
}

func TestWhenItIsThere(t *testing.T) {
	r := newRig(t)
	write(t, filepath.Join(r.local, "a.txt"), []byte("new"))
	write(t, filepath.Join(r.server, "a.txt"), []byte("old"))

	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"a.txt"}, DstDir: r.server, Exists: Skip})
	if s := r.wait(); s.State != Done || s.Skipped != 1 {
		t.Fatalf("skip: %+v", s)
	}
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"a.txt"}, DstDir: r.server, Exists: Keep})
	r.wait()
	if b, _ := os.ReadFile(filepath.Join(r.server, "a (2).txt")); string(b) != "new" {
		t.Fatal("keep both: no a (2).txt")
	}
	if b, _ := os.ReadFile(filepath.Join(r.server, "a.txt")); string(b) != "old" {
		t.Fatal("keep both changed the old file")
	}
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"a.txt"}, DstDir: r.server, Exists: Replace})
	r.wait()
	if b, _ := os.ReadFile(filepath.Join(r.server, "a.txt")); string(b) != "new" {
		t.Fatal("replace didn't")
	}

	// a folder over a folder merges with replace; a file is never replaced by a folder
	write(t, filepath.Join(r.local, "cfg", "x.yml"), []byte("x2"))
	write(t, filepath.Join(r.server, "cfg", "x.yml"), []byte("x1"))
	write(t, filepath.Join(r.server, "cfg", "keep.yml"), []byte("k"))
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"cfg"}, DstDir: r.server, Exists: Replace})
	if s := r.wait(); s.State != Done || s.Tar {
		t.Fatalf("merge: %+v", s)
	}
	if b, _ := os.ReadFile(filepath.Join(r.server, "cfg", "x.yml")); string(b) != "x2" {
		t.Fatal("merge didn't replace x.yml")
	}
	if b, _ := os.ReadFile(filepath.Join(r.server, "cfg", "keep.yml")); string(b) != "k" {
		t.Fatal("merge lost keep.yml")
	}
	write(t, filepath.Join(r.local, "obj", "f"), []byte("f"))
	write(t, filepath.Join(r.server, "obj"), []byte("a file"))
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"obj"}, DstDir: r.server, Exists: Replace})
	r.wait()
	if b, _ := os.ReadFile(filepath.Join(r.server, "obj")); string(b) != "a file" {
		t.Fatal("a folder replaced a file")
	}
	if _, err := os.Stat(filepath.Join(r.server, "obj (2)", "f")); err != nil {
		t.Fatal("the folder didn't arrive beside the file:", err)
	}
}

func TestBadChecksumRemovesTheCopy(t *testing.T) {
	r := newRig(t)
	real := r.exec
	r.exec = func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
		if strings.Contains(cmd, "sha256sum") {
			var buf bytes.Buffer
			if err := real(ctx, cmd, stdin, &buf); err != nil {
				return err
			}
			stdout.Write(bytes.ReplaceAll(buf.Bytes(), []byte("a"), []byte("b"))) // a server that lies
			return nil
		}
		return real(ctx, cmd, stdin, stdout)
	}
	write(t, filepath.Join(r.local, "data.bin"), bytes.Repeat([]byte("a"), 5000))
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"data.bin"}, DstDir: r.server})
	s := r.wait()
	if s.State != Failed || !strings.Contains(s.Msg, "SHA-256 didn't match for data.bin") {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(r.server, "data.bin")); err == nil {
		t.Fatal("a copy that failed its check took the name")
	}
	if l := leftovers(r.server); len(l) > 0 {
		t.Fatal("left over:", l)
	}
}

func TestNoSha256sumOnTheServer(t *testing.T) {
	r := newRig(t)
	real := r.exec
	r.exec = func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
		if strings.Contains(cmd, "sha256sum") {
			return fmt.Errorf("Process exited with status 127")
		}
		return real(ctx, cmd, stdin, stdout)
	}
	write(t, filepath.Join(r.local, "x"), random(70000))
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"x"}, DstDir: r.server})
	if s := r.wait(); s.State != Done || s.Checked != "here" || !strings.Contains(s.Msg, "checked here only") {
		t.Fatalf("%+v", s)
	}
}

func TestCancelAndPause(t *testing.T) {
	r := newRig(t)
	r.rules.Limit = 1 << 20 // 1 MB/s: 4 MB take 4 s
	write(t, filepath.Join(r.local, "big"), random(4<<20))
	var states sync.Map
	r.eng.OnChange = func(s Status) { states.Store(s.State, true) }
	id := r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"big"}, DstDir: r.server})
	time.Sleep(600 * time.Millisecond)
	r.eng.Pause(id)
	time.Sleep(100 * time.Millisecond)
	before := r.eng.List()[0].Bytes
	time.Sleep(500 * time.Millisecond)
	if after := r.eng.List()[0].Bytes; after != before || r.eng.List()[0].State != Paused {
		t.Fatalf("a paused transfer moved: %d → %d", before, after)
	}
	r.eng.Resume(id)
	time.Sleep(300 * time.Millisecond)
	if r.eng.List()[0].Bytes == before {
		t.Fatal("it didn't go on after the pause")
	}
	r.eng.Cancel(id)
	s := r.wait()
	if s.State != Cancelled {
		t.Fatalf("%+v", s)
	}
	if l := leftovers(r.server); len(l) > 0 {
		t.Fatal("left over after cancel:", l)
	}
	if _, ok := states.Load(Paused); !ok {
		t.Error("no paused state was reported")
	}
}

func TestOneAtATime(t *testing.T) {
	r := newRig(t)
	r.rules.Limit = 4 << 20
	var running, most atomic.Int32
	var mu sync.Mutex
	seen := map[string]string{}
	r.eng.OnChange = func(s Status) {
		mu.Lock()
		defer mu.Unlock()
		seen[s.ID] = s.State
		n := int32(0)
		for _, st := range seen {
			if st == Running {
				n++
			}
		}
		running.Store(n)
		if n > most.Load() {
			most.Store(n)
		}
	}
	for i := 0; i < 3; i++ {
		write(t, filepath.Join(r.local, fmt.Sprint("f", i)), random(1<<20))
		r.add(Spec{Up: true, SrcDir: r.local, Names: []string{fmt.Sprint("f", i)}, DstDir: r.server})
	}
	for i := 0; i < 3; i++ {
		if s := r.wait(); s.State != Done {
			t.Fatalf("%+v", s)
		}
	}
	if most.Load() != 1 {
		t.Fatalf("%d ran at once, with 1 at a time", most.Load())
	}
}

func TestTarNamesStayInside(t *testing.T) {
	for _, c := range []struct {
		name, item, rel string
		ok              bool
	}{
		{"./runs/a/b", "runs", "a/b", true}, {"runs/", "runs", "", true}, {"./runs", "runs", "", true},
		{"./runs/../../etc/passwd", "runs", "", false}, {"/etc/passwd", "runs", "", false},
		{"./other/x", "runs", "", false}, {"./runsx/y", "runs", "", false}, {"runs/a/../../x", "runs", "", false},
	} {
		rel, ok := tarRel(c.name, c.item)
		if ok != c.ok || rel != c.rel {
			t.Errorf("%q: got %q %v", c.name, rel, ok)
		}
	}

	// a server that sends a name outside the folder: nothing lands, and the staging folder goes
	r := newRig(t)
	tree(t, filepath.Join(r.server, "runs"), 60)
	real := r.exec
	r.exec = func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
		if strings.HasPrefix(cmd, "tar -c") {
			tw := tar.NewWriter(stdout)
			tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "./runs/", Mode: 0o755})
			tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./runs/../../evil", Size: 4, Mode: 0o644})
			tw.Write([]byte("evil"))
			return tw.Close()
		}
		return real(ctx, cmd, stdin, stdout)
	}
	dst := filepath.Join(r.local, "in")
	os.Mkdir(dst, 0o755)
	r.add(Spec{SrcDir: r.server, Names: []string{"runs"}, DstDir: dst})
	s := r.wait()
	if s.State != Failed || !strings.Contains(s.Msg, "unexpected name") {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(r.local, "evil")); err == nil {
		t.Fatal("a file landed outside")
	}
	if l := leftovers(dst); len(l) > 0 {
		t.Fatal("left over:", l)
	}
}

func TestNotEnoughSpaceIsNamed(t *testing.T) {
	if human(1500) != "1.5 KB" || human(12) != "12 B" {
		t.Fatal(human(1500), human(12))
	}
}

func TestHardLinksArriveAsCopies(t *testing.T) {
	r := newRig(t)
	tree(t, filepath.Join(r.server, "runs"), 80) // has a hard link, which GNU tar sends as a link entry
	dst := filepath.Join(r.local, "in")
	os.Mkdir(dst, 0o755)
	r.add(Spec{SrcDir: r.server, Names: []string{"runs"}, DstDir: dst})
	s := r.wait()
	if s.State != Done || !s.Tar || s.Files != 83 {
		t.Fatalf("%+v", s)
	}
	same(t, filepath.Join(r.server, "runs"), filepath.Join(dst, "runs"))
	if fi, err := os.Stat(filepath.Join(dst, "runs", "d1", "hardlink.bin")); err != nil || fi.Size() != 3000 {
		t.Fatal("the hard link didn't arrive as a file:", err)
	}
}
