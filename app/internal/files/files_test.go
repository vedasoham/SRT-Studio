package files

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pkg/sftp"
)

func both(t *testing.T) map[string]FS {
	t.Helper()
	c1, c2 := net.Pipe()
	srv, err := sftp.NewServer(c1)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve()
	cl, err := sftp.NewClientPipe(c2, c2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close(); srv.Close() })
	return map[string]FS{"local": Local{}, "remote": Remote{C: cl}}
}

func TestOperationsOnBothSides(t *testing.T) {
	for name, f := range both(t) {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			os.WriteFile(filepath.Join(d, "b.txt"), []byte("bb"), 0o644)
			os.WriteFile(filepath.Join(d, "A.txt"), []byte("a"), 0o644)
			os.Mkdir(filepath.Join(d, "zdir"), 0o755)
			os.WriteFile(filepath.Join(d, "zdir", "in"), []byte("12345"), 0o644)
			if os.Symlink(filepath.Join(d, "zdir"), filepath.Join(d, "link")) != nil || !listed(d, "link") {
				t.Skip("links need more rights here (Windows without developer mode)")
			}
			os.Symlink(filepath.Join(d, "nothing"), filepath.Join(d, "broken"))

			es, err := f.List(d)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range es {
				names = append(names, e.Name)
			}
			// folders (and links to folders) first, then a case-blind order
			if got := strings.Join(names, ","); got != "link,zdir,A.txt,b.txt,broken" {
				t.Fatal("order:", got)
			}
			for _, e := range es {
				switch e.Name {
				case "link":
					if !e.Link || !e.Dir || e.Broken {
						t.Errorf("link: %+v", e)
					}
				case "broken":
					if !e.Link || !e.Broken {
						t.Errorf("broken: %+v", e)
					}
				case "b.txt":
					if e.Size != 2 || e.Mode != "-rw-r--r--" {
						t.Errorf("b.txt: %+v", e)
					}
				}
			}
			if err := f.Mkdir(filepath.Join(d, "zdir")); err != ErrExists {
				t.Errorf("mkdir over a folder: %v", err)
			}
			if err := f.Rename(filepath.Join(d, "A.txt"), filepath.Join(d, "b.txt")); err != ErrExists {
				t.Errorf("rename over a file: %v", err)
			}
			if b, _ := os.ReadFile(filepath.Join(d, "b.txt")); string(b) != "bb" {
				t.Fatal("rename overwrote b.txt")
			}
			if n, _ := FreeName(f, d, "b.txt"); n != "b (2).txt" {
				t.Errorf("free name: %s", n)
			}
			tr, more, err := Measure(f, d, []string{"zdir", "link", "b.txt"}, 0)
			if err != nil || more || tr.Files != 2 || tr.Dirs != 1 || tr.Links != 1 || tr.Bytes != 7 {
				t.Errorf("measure: %+v %v %v", tr, more, err)
			}
			// removing a link to a folder removes the link, never the folder's files
			if err := RemoveTree(f, filepath.Join(d, "link")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(d, "zdir", "in")); err != nil {
				t.Fatal("removing the link removed what it pointed to")
			}
			if err := RemoveTree(f, filepath.Join(d, "zdir")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(d, "zdir")); !os.IsNotExist(err) {
				t.Fatal("the folder is still there")
			}
		})
	}
}

// listed: the folder's listing has the name (Wine makes links that listings leave out)
func listed(dir, name string) bool {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.Name() == name {
			return true
		}
	}
	return false
}

func TestTrashCanBePutBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the freedesktop Trash: Windows has the Recycle Bin (trash_windows_test.go)")
	}
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	d := t.TempDir()
	p := filepath.Join(d, "notes 100%.txt")
	os.WriteFile(p, []byte("keep me"), 0o644)
	if err := Trash(p); err != nil {
		t.Skip("the temp folder is on another disk than the trash:", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
	got, err := os.ReadFile(filepath.Join(data, "Trash", "files", "notes 100%.txt"))
	if err != nil || string(got) != "keep me" {
		t.Fatal("not in the trash:", err)
	}
	info, _ := os.ReadFile(filepath.Join(data, "Trash", "info", "notes 100%.txt.trashinfo"))
	if !strings.Contains(string(info), "Path="+strings.ReplaceAll(filepath.Join(d, "notes%20100%25.txt"), " ", "%20")) ||
		!strings.Contains(string(info), "DeletionDate=") {
		t.Fatalf("trashinfo:\n%s", info)
	}
	// a second item of the same name gets its own place
	os.WriteFile(p, []byte("two"), 0o644)
	if err := Trash(p); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(data, "Trash", "files", "notes 100%.txt.2")); string(got) != "two" {
		t.Fatal("the second one overwrote the first")
	}
}

func TestNames(t *testing.T) {
	for _, bad := range []string{"", " ", ".", "..", "a/b", "x\x00"} {
		if CheckName(bad) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if CheckName("ok name.txt") != nil {
		t.Error("a plain name was refused")
	}
}

func TestCreateNeverTouchesAFileThatIsThere(t *testing.T) {
	for name, f := range both(t) {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "x.part")
			os.WriteFile(p, []byte("yours"), 0o644)
			if w, err := f.Create(p); err == nil {
				w.Close()
				t.Fatal("Create opened a file that was there")
			}
			if b, _ := os.ReadFile(p); string(b) != "yours" {
				t.Fatal("the file changed")
			}
		})
	}
}

// renames is a server without posix-rename, on this computer's files; fail makes one rename fail.
type renames struct{ fail func(from, to string) bool }

func (renames) Lstat(p string) (fs.FileInfo, error) { return os.Lstat(p) }
func (r renames) Rename(from, to string) error {
	if r.fail != nil && r.fail(from, to) {
		return errors.New("refused")
	}
	if _, err := os.Lstat(to); err == nil {
		return errors.New("SFTP rename doesn't replace")
	}
	return os.Rename(from, to)
}
func (renames) Remove(p string) error { return os.Remove(p) }

func TestReplaceWithoutPosixRenameKeepsTheOriginal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("server paths: they use /")
	}
	d := t.TempDir()
	to, from := filepath.Join(d, "a.txt"), filepath.Join(d, "new.part")
	os.WriteFile(to, []byte("old"), 0o644)
	os.WriteFile(from, []byte("new"), 0o644)
	// the new file can't take the name: the old one is put back
	err := replaceAside(renames{fail: func(f, _ string) bool { return f == from }}, from, to)
	if err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(to); string(b) != "old" {
		t.Fatal("the original was lost")
	}
	if es, _ := os.ReadDir(d); len(es) != 2 {
		t.Fatalf("left over: %v", es)
	}
	if err := replaceAside(renames{}, from, to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to); string(b) != "new" {
		t.Fatal("not replaced")
	}
	if es, _ := os.ReadDir(d); len(es) != 1 {
		t.Fatalf("left over: %v", es)
	}
	// nothing there: a plain rename
	os.WriteFile(from, []byte("b"), 0o644)
	if err := replaceAside(renames{}, from, filepath.Join(d, "b.txt")); err != nil {
		t.Fatal(err)
	}
	// a name near the 255-byte limit: the aside name stays within it
	long := filepath.Join(d, strings.Repeat("é", 125)+".txt")
	os.WriteFile(long, []byte("old"), 0o644)
	os.WriteFile(from, []byte("new"), 0o644)
	if err := replaceAside(renames{}, from, long); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(long); string(b) != "new" {
		t.Fatal("not replaced")
	}
}

func TestCutName(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{{"abc", 5, "abc"}, {"abcdef", 3, "abc"}, {"aé", 2, "a"}, {"éé", 3, "é"}, {"éé", 4, "éé"}} {
		if got := CutName(c.in, c.n); got != c.want {
			t.Errorf("CutName(%q, %d) = %q", c.in, c.n, got)
		}
	}
}
