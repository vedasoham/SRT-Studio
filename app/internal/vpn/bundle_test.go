package vpn

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundleTakesInTheFilesItNames(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "ca.crt"), []byte("-----BEGIN CERTIFICATE-----\nCA\n-----END CERTIFICATE-----\n"), 0o600)
	os.WriteFile(filepath.Join(d, "ta.key"), []byte("TA\r\n"), 0o600)
	os.Mkdir(filepath.Join(d, "keys"), 0o700)
	os.WriteFile(filepath.Join(d, "keys", "me.p12"), []byte{0, 1, 2, 250}, 0o600)
	os.WriteFile(filepath.Join(d, "pass.txt"), []byte("user\npw\n"), 0o600)
	f := filepath.Join(d, "work.ovpn")
	os.WriteFile(f, []byte(strings.Join([]string{
		"client", "remote vpn.example.com 1194 udp", "# a comment", "ca ca.crt", `tls-auth "ta.key" 1`,
		"pkcs12 keys/me.p12", "auth-user-pass pass.txt", "up /etc/openvpn/up.sh", "script-security 2",
		"management 127.0.0.1 7505", "--log openvpn.log", "<tls-crypt>", "up inside a block stays", "</tls-crypt>",
		"route remote_host 255.255.255.255 net_gateway", ""}, "\r\n")), 0o600)
	cfg, dropped, err := Bundle(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"client\n", "<ca>\n-----BEGIN CERTIFICATE-----\nCA\n-----END CERTIFICATE-----\n</ca>\n",
		"key-direction 1\n<tls-auth>\nTA\n</tls-auth>\n", "<pkcs12>\n" + base64.StdEncoding.EncodeToString([]byte{0, 1, 2, 250}) + "\n</pkcs12>\n",
		"auth-user-pass\n", "up inside a block stays\n", "route remote_host"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("missing %q in\n%s", want, cfg)
		}
	}
	for _, gone := range []string{"up.sh", "script-security", "7505", "openvpn.log", "pass.txt", "ca.crt", "\r"} {
		if strings.Contains(cfg, gone) {
			t.Errorf("%q still in\n%s", gone, cfg)
		}
	}
	if strings.Join(dropped, ",") != "up,script-security,management,log" {
		t.Error("dropped:", dropped)
	}
}

func TestBundleNamesAMissingFile(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "a.ovpn")
	os.WriteFile(f, []byte("client\ncert me.crt\n"), 0o600)
	_, _, err := Bundle(f)
	if err == nil || !strings.Contains(err.Error(), "me.crt") {
		t.Fatal(err)
	}
	os.WriteFile(f, []byte("client\n<ca>\nCA\n"), 0o600)
	if _, _, err := Bundle(f); err == nil || !strings.Contains(err.Error(), "cut short") {
		t.Fatal(err)
	}
}
