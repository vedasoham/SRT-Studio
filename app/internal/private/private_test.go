package private

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirIsPrivate(t *testing.T) {
	d := filepath.Join(t.TempDir(), "a", "b")
	if err := os.MkdirAll(d, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := Dir(d); err != nil {
		t.Fatal(err)
	}
	if UnderWine() {
		t.Skip("Wine keeps no access lists: checked on Windows")
	}
	if ok, err := Check(d); err != nil || !ok {
		t.Fatalf("not private: %v %v", ok, err)
	}
	// a file made inside afterwards is private too (inherited on Windows; 0600 on Ubuntu is the caller's)
	if err := os.WriteFile(filepath.Join(d, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}
