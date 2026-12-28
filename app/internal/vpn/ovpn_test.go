package vpn

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCleanOVPN(t *testing.T) {
	in := "client\nroute remote_host 255.255.255.255 net_gateway\n  route   remote_host\nroute 10.0.0.0 255.0.0.0\n<key>\nroute remote_host x\n</key>\nremote vpn.example.com 443\n"
	want := "client\nroute 10.0.0.0 255.0.0.0\n<key>\nroute remote_host x\n</key>\nremote vpn.example.com 443\n"
	got, n := cleanOVPN([]byte(in))
	if string(got) != want || n != 2 {
		t.Fatalf("dropped %d, got:\n%s", n, got)
	}
	if out, n := cleanOVPN([]byte("client\nremote a 1194")); n != 0 || string(out) != "client\nremote a 1194" {
		t.Fatalf("changed a clean file: %q", out)
	}
}

func TestImportable(t *testing.T) {
	dir := t.TempDir()
	clean := filepath.Join(dir, "a.ovpn")
	os.WriteFile(clean, []byte("client\n"), 0o600)
	p, done, err := importable(clean)
	if err != nil || p != clean {
		t.Fatalf("clean file: %v %s", err, p)
	}
	done()
	odd := filepath.Join(dir, "office vpn.ovpn")
	os.WriteFile(odd, []byte("client\nroute remote_host 255.255.255.255 net_gateway\n"), 0o600)
	p, done, err = importable(odd)
	if err != nil || p == odd || filepath.Base(p) != "office vpn.ovpn" {
		t.Fatalf("copy: %v %s", err, p)
	}
	if fi, _ := os.Stat(p); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("copy mode %v", fi.Mode())
	}
	if b, _ := os.ReadFile(p); string(b) != "client\n" {
		t.Fatalf("copy: %q", b)
	}
	done()
	if _, err := os.Stat(filepath.Dir(p)); !os.IsNotExist(err) {
		t.Fatal("copy left behind")
	}
}
