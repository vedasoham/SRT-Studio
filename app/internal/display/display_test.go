package display

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestRemminaFile(t *testing.T) {
	f := Remmina(Want{Kind: RDP, Title: "lab\n-1", User: "ana\r\nprotocol=SSH", Port: 13389})
	for _, want := range []string{"[remmina]\n", "name=lab-1 (SRT Studio)\n", "protocol=RDP\n", "server=127.0.0.1:13389\n",
		"username=anaprotocol=SSH\n", "password=\n", "disablepasswordstoring=1\n"} {
		if !strings.Contains(f, want) {
			t.Errorf("missing %q in\n%s", want, f)
		}
	}
	if strings.Count(f, "protocol=") != 2 || strings.Count(f, "\nprotocol=") != 1 { // the user's text stays inside its line
		t.Errorf("a line was injected:\n%s", f)
	}
	v := Remmina(Want{Kind: VNC, Title: "x", Port: 15900})
	if !strings.Contains(v, "protocol=VNC\n") || strings.Contains(v, "username=") {
		t.Errorf("VNC file:\n%s", v)
	}
}

func TestRDPFile(t *testing.T) {
	b := RDPFile(Want{Kind: RDP, User: `LAB\ana`, Port: 13390})
	if b[0] != 0xff || b[1] != 0xfe || len(b)%2 != 0 {
		t.Fatal("not UTF-16LE with a BOM")
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 2; i < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	s := string(utf16.Decode(u))
	for _, want := range []string{"full address:s:127.0.0.1:13390\r\n", "prompt for credentials:i:1\r\n", `username:s:LAB\ana` + "\r\n", "redirectdrives:i:0\r\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %q", want, s)
		}
	}
	if strings.Contains(s, "password") {
		t.Error("a password field in the file")
	}
}

func TestPlanRefuses(t *testing.T) {
	if _, err := Plan(Want{Kind: "spice", Port: 1}, t.TempDir()); err == nil {
		t.Error("unknown kind accepted")
	}
	if _, err := Plan(Want{Kind: RDP, Port: 0}, t.TempDir()); err == nil {
		t.Error("port 0 accepted")
	}
}

func TestPlanWritesFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "display")
	c, err := Plan(Want{Kind: RDP, Title: "lab-1", User: "ana", Port: 13389, ID: "abc"}, dir)
	if err == ErrNoViewer {
		t.Skip("no RDP viewer on this machine")
	}
	if err != nil {
		t.Fatal(err)
	}
	if c.File == "" {
		t.Fatalf("no connection file: %+v", c)
	}
	if filepath.Dir(c.File) != dir {
		t.Errorf("file %s not in %s", c.File, dir)
	}
	found := false
	for _, a := range c.Args {
		found = found || a == c.File
	}
	if !found {
		t.Errorf("args %q don't name %s", c.Args, c.File)
	}
	if _, err := os.Stat(c.File); err != nil {
		t.Error(err)
	}
}
