//go:build unix

package files

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func diskFree(dir string) (int64, int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return -1, -1, err
	}
	return int64(st.Bavail) * int64(st.Bsize), int64(st.Blocks) * int64(st.Bsize), nil
}

// ErrNoTrash means an item can't go to the Trash (another disk without a trash folder).
var ErrNoTrash = errors.New("no trash on that disk")

// Trash moves an item on this computer to the desktop's Trash (the freedesktop.org Trash spec, as
// GNOME Files does), so it can be put back. It never deletes: when there is no trash on that disk
// it fails with ErrNoTrash.
func Trash(p string) error {
	abs, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	for _, t := range trashDirs(abs) {
		err := trashInto(t.dir, t.top, abs)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EXDEV) && !errors.Is(err, errNoDir) {
			return err
		}
	}
	return ErrNoTrash
}

var errNoDir = errors.New("trash folder can't be used")

type trashDir struct{ dir, top string } // top: "" for the home trash (absolute paths)

// trashDirs: the home trash first, then the trash at the top of the item's own disk.
func trashDirs(abs string) []trashDir {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, _ := os.UserHomeDir()
		data = filepath.Join(home, ".local", "share")
	}
	out := []trashDir{{dir: filepath.Join(data, "Trash")}}
	if top := mountTop(abs); top != "" {
		out = append(out, trashDir{dir: filepath.Join(top, fmt.Sprintf(".Trash-%d", os.Getuid())), top: top})
	}
	return out
}

// mountTop walks up from p while the parent is on the same device.
func mountTop(p string) string {
	var st syscall.Stat_t
	if syscall.Lstat(p, &st) != nil {
		return ""
	}
	dev := st.Dev
	cur := filepath.Dir(p)
	for {
		if syscall.Stat(cur, &st) != nil || st.Dev != dev {
			return ""
		}
		up := filepath.Dir(cur)
		if up == cur {
			return cur
		}
		var ust syscall.Stat_t
		if syscall.Stat(up, &ust) != nil || ust.Dev != dev {
			return cur
		}
		cur = up
	}
}

func trashInto(dir, top, abs string) error {
	files, info := filepath.Join(dir, "files"), filepath.Join(dir, "info")
	for _, d := range []string{dir, files, info} {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return errNoDir
		}
	}
	name := filepath.Base(abs)
	for n := 1; n < 10000; n++ {
		try := name
		if n > 1 {
			try = fmt.Sprintf("%s.%d", name, n)
		}
		// the .trashinfo file is made first, exclusively: it claims the name
		f, err := os.OpenFile(filepath.Join(info, try+".trashinfo"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return errNoDir
		}
		orig := abs
		if top != "" {
			if rel, err := filepath.Rel(top, abs); err == nil && !strings.HasPrefix(rel, "..") {
				orig = rel // a disk's own trash keeps paths relative to its top
			}
		}
		u := (&url.URL{Path: orig}).EscapedPath()
		_, werr := fmt.Fprintf(f, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", u, time.Now().Format("2006-01-02T15:04:05"))
		cerr := f.Close()
		if werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Rename(abs, filepath.Join(files, try))
		}
		if werr != nil {
			os.Remove(filepath.Join(info, try+".trashinfo"))
			return werr
		}
		return nil
	}
	return errNoDir
}
