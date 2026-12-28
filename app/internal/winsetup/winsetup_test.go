//go:build windows

package winsetup

import (
	"os"
	"testing"
)

func TestPathOnAndOff(t *testing.T) {
	if os.Getenv("RC_TEST_CHANGES_PATH") != "1" {
		t.Skip("changes this computer's PATH for a moment: set RC_TEST_CHANGES_PATH=1 (Wine, a test machine)")
	}
	dir := `C:\Program Files\SRT Studio Test`
	if err := SetPath(dir, true); err != nil {
		t.Skip("PATH can't be changed here (needs administrator):", err)
	}
	if ok, err := PathHas(dir); err != nil || !ok {
		t.Fatal("not on PATH", err)
	}
	if err := SetPath(dir+`\`, true); err != nil { // the same folder: not twice
		t.Fatal(err)
	}
	if err := SetPath(dir, false); err != nil {
		t.Fatal(err)
	}
	if ok, _ := PathHas(dir); ok {
		t.Fatal("still on PATH")
	}
}

func TestSessionUser(t *testing.T) {
	u, err := SessionUser()
	if err != nil || u == "" {
		t.Skip("no session user here:", err)
	}
	t.Log(u)
}
