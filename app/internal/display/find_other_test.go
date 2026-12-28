//go:build !windows

package display

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

func fakeFind(t *testing.T, progs map[string]bool, plugins map[string]bool) {
	lp, rp := lookPath, remminaPlugin
	t.Cleanup(func() { lookPath, remminaPlugin = lp, rp })
	lookPath = func(name string) (string, error) {
		if progs[name] {
			return "/usr/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
	remminaPlugin = func(_, kind string) bool { return plugins[kind] }
}

func TestFindLinux(t *testing.T) {
	fakeFind(t, map[string]bool{"remmina": true, "vncviewer": true}, map[string]bool{"rdp": true})
	c, err := find(Want{Kind: RDP, Port: 13389, ID: "s1"})
	if err != nil || c.Viewer != "Remmina" || c.File != "s1.remmina" || c.Dedicated {
		t.Fatalf("RDP: %+v %v", c, err)
	}
	// Remmina without its VNC plugin: TigerVNC
	c, err = find(Want{Kind: VNC, Port: 15900})
	if err != nil || c.Viewer != "TigerVNC viewer" || c.Args[0] != "127.0.0.1::15900" || !c.Dedicated {
		t.Fatalf("VNC: %+v %v", c, err)
	}
	fakeFind(t, map[string]bool{"remmina": true}, map[string]bool{})
	if _, err := find(Want{Kind: RDP, Port: 1}); !errors.Is(err, ErrNoViewer) {
		t.Fatalf("Remmina without its RDP plugin was used: %v", err)
	}
}

func TestRemminaPluginNearProgram(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir+"/lib/remmina/plugins", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/lib/remmina/plugins/remmina-plugin-rdp.so", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !remminaPlugin(dir+"/bin/remmina", "rdp") {
		t.Error("the plugin next to the program wasn't found")
	}
	if remminaPlugin(dir+"/bin/remmina", "no-such-kind") {
		t.Error("a missing plugin was found")
	}
}
