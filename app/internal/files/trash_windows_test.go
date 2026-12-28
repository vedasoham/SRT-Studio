package files

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The item leaves its folder for the Recycle Bin, or, on a drive without one, stays where it is.
func TestTrashNeverDeletes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "notes 100%.txt")
	if err := os.WriteFile(p, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Trash(p)
	if errors.Is(err, ErrNoTrash) {
		if _, err := os.Stat(p); err != nil {
			t.Fatal("no Recycle Bin, and the file is gone:", err)
		}
		t.Skip("no Recycle Bin on the test drive")
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("still there:", err)
	}
	if _, _, err := diskFree(filepath.Dir(p)); err != nil {
		t.Fatal(err)
	}
}
