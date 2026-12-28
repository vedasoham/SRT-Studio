package display

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFindWindows(t *testing.T) {
	lp := lookPath
	t.Cleanup(func() { lookPath = lp })
	lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	root := t.TempDir()
	t.Setenv("ProgramFiles", root)
	t.Setenv("ProgramFiles(x86)", "")
	t.Setenv("SystemRoot", root)
	if _, err := find(Want{Kind: VNC, Port: 15900}); err != ErrNoViewer {
		t.Fatalf("no VNC viewer: %v", err)
	}
	if _, err := find(Want{Kind: RDP, Port: 13389}); err != ErrNoViewer {
		t.Fatalf("no mstsc: %v", err)
	}
	for _, p := range []string{"TightVNC/tvnviewer.exe", "System32/mstsc.exe"} {
		_ = os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o755)
		if err := os.WriteFile(filepath.Join(root, p), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := find(Want{Kind: VNC, Port: 15900})
	if err != nil || c.Viewer != "TightVNC viewer" || c.Args[1] != "-port=15900" || !c.Dedicated {
		t.Fatalf("TightVNC: %+v %v", c, err)
	}
	c, err = find(Want{Kind: RDP, Port: 13389, ID: "s1"})
	if err != nil || c.Viewer != "Remote Desktop Connection" || c.File != "s1.rdp" || c.Args[0] != "{file}" {
		t.Fatalf("mstsc: %+v %v", c, err)
	}
	_ = os.MkdirAll(filepath.Join(root, "TigerVNC"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "TigerVNC", "vncviewer.exe"), nil, 0o644)
	if c, _ := find(Want{Kind: VNC, Port: 15900}); c.Viewer != "TigerVNC viewer" || c.Args[0] != "127.0.0.1::15900" {
		t.Fatalf("TigerVNC first: %+v", c)
	}
}
