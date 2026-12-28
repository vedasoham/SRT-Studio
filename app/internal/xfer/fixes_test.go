package xfer

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"srtstudio/internal/files"
)

func TestAFileOfYoursNamedLikeAPartIsLeftAlone(t *testing.T) {
	for _, fail := range []bool{false, true} {
		r := newRig(t)
		if fail {
			real := r.exec
			r.exec = func(ctx context.Context, cmd string, stdin io.Reader, stdout io.Writer) error {
				if strings.Contains(cmd, "sha256sum") {
					var buf bytes.Buffer
					if err := real(ctx, cmd, stdin, &buf); err != nil {
						return err
					}
					stdout.Write(bytes.Repeat([]byte("0"), 64))
					stdout.Write(buf.Bytes()[64:])
					return nil
				}
				return real(ctx, cmd, stdin, stdout)
			}
		}
		write(t, filepath.Join(r.server, "movie.mkv"), random(70000))
		write(t, filepath.Join(r.local, "movie.mkv.part"), []byte("yours"))
		r.add(Spec{SrcDir: r.server, Names: []string{"movie.mkv"}, DstDir: r.local})
		s := r.wait()
		if (s.State == Done) == fail {
			t.Fatalf("fail=%v: %+v", fail, s)
		}
		if b, err := os.ReadFile(filepath.Join(r.local, "movie.mkv.part")); err != nil || string(b) != "yours" {
			t.Fatalf("fail=%v: your movie.mkv.part changed: %v", fail, err)
		}
		if l := leftovers(r.local); len(l) != 1 {
			t.Fatalf("fail=%v: left over: %v", fail, l)
		}
		if fail && strings.Contains(s.Msg, ".rc-") {
			t.Fatal("the message names the .part:", s.Msg)
		}
	}
}

func TestRetryGoesOnInWhereTheFirstTryWent(t *testing.T) {
	r := newRig(t)
	r.rules.Pack = false
	src := filepath.Join(r.local, "d")
	for _, n := range []string{"a", "b", "c"} {
		write(t, filepath.Join(src, n), random(5000))
	}
	write(t, filepath.Join(r.server, "d", "yours"), []byte("old d")) // so the first try went to "d (2)"
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"d"}, DstDir: r.server, Exists: Keep})
	s := r.wait()
	if s.State != Done || len(s.Dst) != 1 || s.Dst[0] != "d (2)" {
		t.Fatalf("%+v", s)
	}
	// as if the first try had failed after a and b: c is missing, b is different (changed here since)
	os.Remove(filepath.Join(r.server, "d (2)", "c"))
	write(t, filepath.Join(src, "b"), random(6000))
	for _, exists := range []string{Keep, Replace} {
		r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"d"}, DstDir: r.server, Exists: exists, Into: s.Dst})
		s2 := r.wait()
		if s2.State != Done || s2.Dst[0] != "d (2)" {
			t.Fatalf("%s: %+v", exists, s2)
		}
		if _, err := os.Stat(filepath.Join(r.server, "d (3)")); err == nil {
			t.Fatalf("%s: a Retry made another copy", exists)
		}
		want, _ := os.ReadFile(filepath.Join(src, "c"))
		if got, _ := os.ReadFile(filepath.Join(r.server, "d (2)", "c")); !bytes.Equal(got, want) {
			t.Fatalf("%s: c didn't arrive", exists)
		}
		if exists == Keep {
			// a different b is kept beside, never replaced, with keep both
			if _, err := os.Stat(filepath.Join(r.server, "d (2)", "b (2)")); err != nil {
				t.Fatal("keep: b (2) isn't there")
			}
		} else {
			want, _ := os.ReadFile(filepath.Join(src, "b"))
			if got, _ := os.ReadFile(filepath.Join(r.server, "d (2)", "b")); !bytes.Equal(got, want) {
				t.Fatal("replace: b wasn't replaced")
			}
		}
		if b, _ := os.ReadFile(filepath.Join(r.server, "d", "yours")); string(b) != "old d" {
			t.Fatal("the other d changed")
		}
		if l := leftovers(r.server); len(l) > 0 {
			t.Fatal("left over:", l)
		}
	}
	// a file that arrived isn't sent again
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"d"}, DstDir: r.server, Exists: Replace, Into: s.Dst})
	if s3 := r.wait(); s3.State != Done || s3.Files != 3 || s3.Bytes != s3.Total {
		t.Fatalf("%+v", s3)
	}
}

func TestAFolderWithLinksToFilesComesDown(t *testing.T) {
	r := newRig(t)
	want := smallFiles(t, r.server, 60)
	if err := os.Symlink(filepath.Join(r.server, "many", "d0", "sub0", "f000.txt"), filepath.Join(r.server, "many", "latest.txt")); err != nil {
		t.Fatal(err)
	}
	want["latest.txt"] = want["d0/sub0/f000.txt"]
	if err := os.Symlink(filepath.Join(r.server, "many"), filepath.Join(r.server, "manylink")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(r.local, "in")
	os.Mkdir(dst, 0o755)
	r.add(Spec{SrcDir: r.server, Names: []string{"many", "manylink"}, DstDir: dst})
	s := r.wait()
	if s.State != Done {
		t.Fatalf("%+v", s)
	}
	checkTree(t, filepath.Join(dst, "many"), want)
	checkTree(t, filepath.Join(dst, "manylink"), want)
}

func TestAMergeLeavesLinksOnTheServerAlone(t *testing.T) {
	r := newRig(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "x.txt"), []byte("outside"))
	write(t, filepath.Join(r.server, "proj", "keep.txt"), []byte("k"))
	os.Symlink(outside, filepath.Join(r.server, "proj", "data"))
	os.Symlink(filepath.Join(outside, "x.txt"), filepath.Join(r.server, "proj", "x.txt"))
	write(t, filepath.Join(r.local, "proj", "data", "x.txt"), []byte("new"))
	write(t, filepath.Join(r.local, "proj", "data", "deep", "y.txt"), []byte("new"))
	write(t, filepath.Join(r.local, "proj", "x.txt"), []byte("new"))
	write(t, filepath.Join(r.local, "proj", "z.txt"), []byte("z"))
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"proj"}, DstDir: r.server, Exists: Replace})
	s := r.wait()
	if s.State != Done || s.Skipped != 3 || s.Files != 1 || s.Bytes != s.Total {
		t.Fatalf("%+v", s)
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "x.txt")); string(b) != "outside" {
		t.Fatal("it wrote through a link")
	}
	if _, err := os.Stat(filepath.Join(outside, "deep")); err == nil {
		t.Fatal("it made a folder through a link")
	}
	if fi, err := os.Lstat(filepath.Join(r.server, "proj", "x.txt")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("a link was replaced")
	}
	if b, _ := os.ReadFile(filepath.Join(r.server, "proj", "z.txt")); string(b) != "z" {
		t.Fatal("z.txt didn't arrive")
	}
}

func TestOneNameHere(t *testing.T) {
	it := &item{name: "repo", dirs: []string{"src"}, files: []*file{{rel: "src/A.txt"}, {rel: "src/b.txt"}}}
	if err := oneNameHere([]*item{it}); err != nil {
		t.Fatal(err)
	}
	it.files = append(it.files, &file{rel: "src/a.txt"})
	if err := oneNameHere([]*item{it}); err == nil || !strings.Contains(err.Error(), "repo/src/A.txt and repo/src/a.txt") {
		t.Fatal(err)
	}
	it2 := &item{name: "x", dirs: []string{"Src"}, files: []*file{{rel: "src"}}}
	if err := oneNameHere([]*item{it2}); err == nil {
		t.Fatal("a file and a folder of one name here")
	}
	if err := oneNameHere([]*item{{name: "R", dstName: "R"}, {name: "r", dstName: "r"}}); err == nil {
		t.Fatal("two items of one name here")
	}
}

func TestAFileThatGrewWhileSentInTarFails(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "dir", "log"), []byte("12345678"))
	e, _ := files.Local{}.Stat(filepath.Join(d, "dir", "log"))
	j := &job{e: &Engine{Local: files.Local{}}, ctx: context.Background()}
	it := &item{name: "dir", dstName: "dir", files: []*file{{rel: "log", size: 5, mtime: time.UnixMilli(e.MTime)}}}
	err := j.writeTar(io.Discard, files.Local{}, filepath.Join(d, "dir"), it, Rules{})
	if err == nil || !strings.Contains(err.Error(), "changed while it was being sent") {
		t.Fatal(err)
	}
	it.files[0].size = 8
	if err := j.writeTar(io.Discard, files.Local{}, filepath.Join(d, "dir"), it, Rules{}); err != nil {
		t.Fatal(err)
	}
}

func TestRetryRemovesTheEarlierTrysParts(t *testing.T) {
	r := newRig(t)
	r.rules.Pack = false
	data := random(70000)
	write(t, filepath.Join(r.local, "x"), data)
	const old = "0123456789ab"
	at := r.remote.Join(r.server, "x")
	theirs := partName(r.remote, at, old)
	write(t, theirs, []byte("half of x"))
	mine := []string{
		partName(r.remote, at, "ba9876543210"), // another transfer's
		filepath.Join(r.server, "x.part"),
		filepath.Join(r.server, "y"),
	}
	for _, p := range mine {
		write(t, p, []byte("yours"))
	}
	write(t, filepath.Join(r.local, "z"), data)
	asDir := partName(r.remote, r.remote.Join(r.server, "z"), old) // not a plain file: left alone
	os.Mkdir(asDir, 0o755)
	r.add(Spec{Up: true, SrcDir: r.local, Names: []string{"x", "z"}, DstDir: r.server, Old: old})
	if s := r.wait(); s.State != Done || s.Tag == "" || s.Tag == old {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Lstat(theirs); err == nil {
		t.Fatal("the earlier try's .part is still there")
	}
	for _, p := range mine {
		if b, err := os.ReadFile(p); err != nil || string(b) != "yours" {
			t.Fatal("changed:", p)
		}
	}
	if fi, err := os.Lstat(asDir); err != nil || !fi.IsDir() {
		t.Fatal("a folder went")
	}
	if got, _ := os.ReadFile(filepath.Join(r.server, "x")); !bytes.Equal(got, data) {
		t.Fatal("x differs")
	}
	// a long name keeps its .part name within 255 bytes
	long := strings.Repeat("é", 120)
	if p := partName(r.remote, r.remote.Join(r.server, long), old); len(filepath.Base(p)) > 255 {
		t.Fatal("too long:", len(filepath.Base(p)))
	}
}
