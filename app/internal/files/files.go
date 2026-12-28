// Package files is the file side of Files: the same few operations on this computer and on a server
// (over SFTP, inside the server's one SSH connection), so the two panes and the transfer engine can
// treat both alike. Server paths always use "/"; local paths use the system's separator.
//
// Nothing here deletes by itself. Delete is only called after the person confirmed it; on this
// computer it moves to the Trash, on a server it can't be undone (SFTP has no trash) and the window
// says so before asking.
package files

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

// Entry is one item in a folder.
type Entry struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	MTime  int64  `json:"mtime"` // Unix ms
	Mode   string `json:"mode"`  // like ls: drwxr-xr-x
	Perm   uint32 `json:"perm"`  // the permission bits
	Dir    bool   `json:"dir"`   // a folder, or a link to one
	Link   bool   `json:"link"`  // a symbolic link: Size, MTime, Perm and Dir are its target's
	Target string `json:"target,omitempty"`
	Broken bool   `json:"broken,omitempty"` // a link to nothing
}

// follow fills a link's entry from what it points to.
func (e *Entry) follow(fi fs.FileInfo, err error) {
	if err != nil {
		e.Broken = true
		return
	}
	e.Dir, e.Size, e.MTime, e.Perm = fi.IsDir(), fi.Size(), fi.ModTime().UnixMilli(), uint32(fi.Mode().Perm())
}

// FS is a file system: this computer or a server.
type FS interface {
	Remote() bool
	Home() (string, error)
	List(dir string) ([]Entry, error)
	Lstat(p string) (Entry, error)
	Stat(p string) (Entry, error) // follows links
	Mkdir(p string) error         // one folder; fails if it exists
	MkdirAll(p string) error
	Rename(from, to string) error  // fails if to exists
	Replace(from, to string) error // to is replaced if it exists (a finished .part)
	Remove(p string) error         // one file, link or empty folder
	Open(p string) (io.ReadCloser, error)
	Create(p string) (io.WriteCloser, error) // a new file: fails if p is there
	OpenAt(p string, off int64) (io.ReadCloser, error)
	Resume(p string, off int64) (io.WriteCloser, error) // an existing file, cut to off, written on from there
	Chtimes(p string, mtime time.Time) error
	Chmod(p string, perm fs.FileMode) error
	Free(dir string) (free, total int64, err error)
	Join(elem ...string) string
	Dir(p string) string
	Base(p string) string
	Abs(p string) (string, error)
}

// ErrExists is returned when a new name is taken.
var ErrExists = errors.New("an item with that name is already there")

// CutName shortens a name to at most n bytes, on a character boundary, so a hidden name made from
// it stays within the 255 bytes a name may have.
func CutName(name string, n int) string {
	if len(name) <= n {
		return name
	}
	for n > 0 && !utf8.RuneStart(name[n]) {
		n--
	}
	return name[:n]
}

// CheckName refuses names that can't be a single item in a folder.
func CheckName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("Type a name.")
	case name == "." || name == "..":
		return errors.New("That name is reserved.")
	case strings.ContainsAny(name, "/\x00"):
		return errors.New("A name can't contain / .")
	case len(name) > 255:
		return errors.New("Use a name of at most 255 characters.")
	}
	return nil
}

func modeString(m fs.FileMode) string { return m.String() }

func entryOf(name string, fi fs.FileInfo) Entry {
	return Entry{Name: name, Size: fi.Size(), MTime: fi.ModTime().UnixMilli(), Mode: modeString(fi.Mode()),
		Perm: uint32(fi.Mode().Perm()), Dir: fi.IsDir(), Link: fi.Mode()&fs.ModeSymlink != 0}
}

// sortEntries puts folders first, then names in a natural, case-blind order.
func sortEntries(es []Entry) {
	sort.SliceStable(es, func(i, j int) bool {
		if es[i].Dir != es[j].Dir {
			return es[i].Dir
		}
		a, b := strings.ToLower(es[i].Name), strings.ToLower(es[j].Name)
		if a != b {
			return a < b
		}
		return es[i].Name < es[j].Name
	})
}

// ---------------------------------------------------------------- this computer

// Local is this computer's file system.
type Local struct{}

func (Local) Remote() bool { return false }

func (Local) Home() (string, error) { return os.UserHomeDir() }

func (l Local) List(dir string) ([]Entry, error) {
	ds, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(ds))
	for _, d := range ds {
		fi, err := d.Info()
		if err != nil {
			continue // gone since the listing
		}
		e := entryOf(d.Name(), fi)
		if e.Link {
			e.Target, _ = os.Readlink(filepath.Join(dir, d.Name()))
			e.follow(os.Stat(filepath.Join(dir, d.Name())))
		}
		out = append(out, e)
	}
	sortEntries(out)
	return out, nil
}

func (Local) Lstat(p string) (Entry, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return Entry{}, err
	}
	return entryOf(filepath.Base(p), fi), nil
}

func (Local) Stat(p string) (Entry, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return Entry{}, err
	}
	return entryOf(filepath.Base(p), fi), nil
}

func (Local) Mkdir(p string) error {
	err := os.Mkdir(p, 0o755)
	if errors.Is(err, fs.ErrExist) {
		return ErrExists
	}
	return err
}

func (Local) MkdirAll(p string) error { return os.MkdirAll(p, 0o755) }

func (Local) Rename(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return ErrExists
	}
	return os.Rename(from, to)
}

func (Local) Replace(from, to string) error { return os.Rename(from, to) }

func (Local) Remove(p string) error { return os.Remove(p) }

func (Local) Open(p string) (io.ReadCloser, error) { return os.Open(p) }

func (Local) Create(p string) (io.WriteCloser, error) {
	return os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
}

func (Local) OpenAt(p string, off int64) (io.ReadCloser, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (Local) Resume(p string, off int64) (io.WriteCloser, error) {
	f, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	if err := f.Truncate(off); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (Local) Chtimes(p string, mtime time.Time) error { return os.Chtimes(p, mtime, mtime) }

func (Local) Chmod(p string, perm fs.FileMode) error { return os.Chmod(p, perm) }

func (Local) Free(dir string) (int64, int64, error) { return diskFree(dir) }

func (Local) Join(elem ...string) string { return localJoin(elem...) }
func (Local) Dir(p string) string        { return filepath.Dir(p) }
func (Local) Base(p string) string       { return filepath.Base(p) }

func (Local) Abs(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[1:])
	}
	return filepath.Abs(p)
}

// ---------------------------------------------------------------- a server, over SFTP

// Remote is a server's file system over SFTP.
type Remote struct{ C *sftp.Client }

func (Remote) Remote() bool { return true }

func (r Remote) Home() (string, error) { return r.C.Getwd() }

func (r Remote) List(dir string) ([]Entry, error) {
	fis, err := r.C.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(fis))
	for _, fi := range fis {
		e := entryOf(fi.Name(), fi)
		if e.Link {
			p := path.Join(dir, fi.Name())
			e.Target, _ = r.C.ReadLink(p)
			e.follow(r.C.Stat(p))
		}
		out = append(out, e)
	}
	sortEntries(out)
	return out, nil
}

func (r Remote) Lstat(p string) (Entry, error) {
	fi, err := r.C.Lstat(p)
	if err != nil {
		return Entry{}, err
	}
	return entryOf(path.Base(p), fi), nil
}

func (r Remote) Stat(p string) (Entry, error) {
	fi, err := r.C.Stat(p)
	if err != nil {
		return Entry{}, err
	}
	return entryOf(path.Base(p), fi), nil
}

func (r Remote) Mkdir(p string) error {
	if _, err := r.C.Lstat(p); err == nil {
		return ErrExists
	}
	return r.C.Mkdir(p)
}

func (r Remote) MkdirAll(p string) error { return r.C.MkdirAll(p) }

func (r Remote) Rename(from, to string) error {
	if _, err := r.C.Lstat(to); err == nil {
		return ErrExists
	}
	return r.C.Rename(from, to)
}

// Replace renames over an existing file: atomically where the server offers posix-rename (OpenSSH
// does), otherwise see replaceAside.
func (r Remote) Replace(from, to string) error {
	if _, ok := r.C.HasExtension("posix-rename@openssh.com"); ok {
		return r.C.PosixRename(from, to)
	}
	return replaceAside(r.C, from, to)
}

// renamer is what replaceAside needs from an SFTP client.
type renamer interface {
	Lstat(p string) (fs.FileInfo, error)
	Rename(from, to string) error
	Remove(p string) error
}

// replaceAside replaces a file where rename can't replace (plain SFTP): the old file is first
// renamed aside, then the new one takes its name, then the old one goes. If the new one can't take
// the name, the old one is put back, so the original is never lost.
func replaceAside(c renamer, from, to string) error {
	fi, err := c.Lstat(to)
	if err != nil || fi.IsDir() {
		return c.Rename(from, to) // nothing there to replace (or a folder: that rename fails)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	old := path.Join(path.Dir(to), "."+CutName(path.Base(to), 200)+".rc-old-"+hex.EncodeToString(b))
	if err := c.Rename(to, old); err != nil {
		return err
	}
	if err := c.Rename(from, to); err != nil {
		if berr := c.Rename(old, to); berr != nil {
			return fmt.Errorf("%w (the old file is kept as %s)", err, path.Base(old))
		}
		return err
	}
	_ = c.Remove(old)
	return nil
}

func (r Remote) Remove(p string) error {
	fi, err := r.C.Lstat(p)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return r.C.RemoveDirectory(p)
	}
	return r.C.Remove(p)
}

func (r Remote) Open(p string) (io.ReadCloser, error) { return r.C.Open(p) }

func (r Remote) Create(p string) (io.WriteCloser, error) {
	return r.C.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
}

func (r Remote) OpenAt(p string, off int64) (io.ReadCloser, error) {
	f, err := r.C.Open(p)
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (r Remote) Resume(p string, off int64) (io.WriteCloser, error) {
	f, err := r.C.OpenFile(p, os.O_WRONLY)
	if err != nil {
		return nil, err
	}
	if err := f.Truncate(off); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (r Remote) Chtimes(p string, mtime time.Time) error { return r.C.Chtimes(p, mtime, mtime) }

func (r Remote) Chmod(p string, perm fs.FileMode) error { return r.C.Chmod(p, perm) }

// Free asks the server (statvfs@openssh.com); servers without it answer -1.
func (r Remote) Free(dir string) (int64, int64, error) {
	if _, ok := r.C.HasExtension("statvfs@openssh.com"); !ok {
		return -1, -1, nil
	}
	st, err := r.C.StatVFS(dir)
	if err != nil {
		return -1, -1, err
	}
	return int64(st.Frsize * st.Bavail), int64(st.Frsize * st.Blocks), nil
}

func (Remote) Join(elem ...string) string { return path.Join(elem...) }
func (Remote) Dir(p string) string        { return path.Dir(p) }
func (Remote) Base(p string) string       { return path.Base(p) }

func (r Remote) Abs(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := r.C.Getwd()
		if err != nil {
			return "", err
		}
		p = path.Join(home, p[1:])
	}
	if !path.IsAbs(p) {
		home, err := r.C.Getwd()
		if err != nil {
			return "", err
		}
		p = path.Join(home, p)
	}
	return path.Clean(p), nil
}

// ---------------------------------------------------------------- whole trees

// Tree is what a selection holds, for the delete question and the transfer plan.
type Tree struct {
	Files int   `json:"files"`
	Dirs  int   `json:"dirs"`
	Links int   `json:"links"`
	Bytes int64 `json:"bytes"`
}

// Measure counts the files, folders and bytes under some items of a folder. Links are counted, not
// followed. It stops at limit files (0: no limit) and says so with more.
func Measure(f FS, dir string, names []string, limit int) (t Tree, more bool, err error) {
	var walk func(p string, e Entry) error
	stop := errors.New("stop")
	walk = func(p string, e Entry) error {
		switch {
		case e.Link:
			t.Links++
			return nil
		case !e.Dir:
			t.Files++
			t.Bytes += e.Size
			if limit > 0 && t.Files >= limit {
				return stop
			}
			return nil
		}
		t.Dirs++
		kids, err := f.List(p)
		if err != nil {
			return err
		}
		for _, k := range kids {
			k.Dir = k.Dir && !k.Link
			if err := walk(f.Join(p, k.Name), k); err != nil {
				return err
			}
		}
		return nil
	}
	for _, n := range names {
		p := f.Join(dir, n)
		e, err := f.Lstat(p)
		if err != nil {
			return t, false, err
		}
		if err := walk(p, e); err != nil {
			if err == stop {
				return t, true, nil
			}
			return t, false, err
		}
	}
	return t, false, nil
}

// RemoveTree deletes an item and, for a folder, everything in it. A link is removed, never what it
// points to. Only for a delete the person confirmed (on a server; on this computer see Trash).
func RemoveTree(f FS, p string) error {
	e, err := f.Lstat(p)
	if err != nil {
		return err
	}
	if e.Dir && !e.Link {
		kids, err := f.List(p)
		if err != nil {
			return err
		}
		for _, k := range kids {
			if err := RemoveTree(f, f.Join(p, k.Name)); err != nil {
				return err
			}
		}
	}
	return f.Remove(p)
}

// FreeName finds "name (2).ext", "name (3).ext"… that isn't taken in dir.
func FreeName(f FS, dir, name string) (string, error) {
	base, ext := name, ""
	if i := strings.LastIndex(name, "."); i > 0 && !strings.HasPrefix(name, ".") {
		base, ext = name[:i], name[i:]
	}
	for n := 2; n < 10000; n++ {
		try := fmt.Sprintf("%s (%d)%s", base, n, ext)
		if _, err := f.Lstat(f.Join(dir, try)); errors.Is(err, fs.ErrNotExist) {
			return try, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("no free name for %s", name)
}

// Exists says whether p is there (as anything).
func Exists(f FS, p string) (bool, error) {
	_, err := f.Lstat(p)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// Plain turns a file system error into a sentence.
func Plain(err error) string {
	var se *sftp.StatusError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrExists), errors.Is(err, fs.ErrExist):
		return "An item with that name is already there."
	case errors.Is(err, fs.ErrNotExist):
		return "It isn't there any more."
	case errors.Is(err, fs.ErrPermission):
		return "Permission denied."
	case errors.As(err, &se):
		switch se.FxCode() {
		case sftp.ErrSSHFxPermissionDenied:
			return "Permission denied on the server."
		case sftp.ErrSSHFxNoSuchFile:
			return "It isn't there any more."
		case sftp.ErrSSHFxFailure:
			return "The server refused it (a folder that isn't empty, a full disk or a read-only place)."
		}
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return strings.TrimSuffix(pe.Err.Error(), ".") + "."
	}
	return err.Error()
}
