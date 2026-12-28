package sshx

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func newKey(t *testing.T) ssh.PublicKey {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKnownKeysAndReplace(t *testing.T) {
	p := filepath.Join(t.TempDir(), "known_hosts")
	old, other, fresh := newKey(t), newKey(t), newKey(t)
	line := func(host string, k ssh.PublicKey) string {
		return knownhosts.HashHostname(knownhosts.Normalize(host)) + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
	}
	os.WriteFile(p, []byte("# mine\n"+line("10.0.0.5:2222", old)+"\n"+line("10.0.0.6:22", other)+"\n"), 0o600)
	if ks, err := KnownKeys(p, "10.0.0.5", 2222); err != nil || len(ks) != 1 || ks[0].FP != ssh.FingerprintSHA256(old) || ks[0].Line != 2 {
		t.Fatalf("%v %+v", err, ks)
	}
	if ks, _ := KnownKeys(p, "10.0.0.7", 22); len(ks) != 0 {
		t.Fatal("an unknown host has keys")
	}
	newLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(fresh)))
	if err := ReplaceHostKey(p, "10.0.0.5", 2222, "SHA256:nope", newLine); err == nil {
		t.Fatal("a key that isn't there was replaced")
	}
	if err := ReplaceHostKey(p, "10.0.0.5", 2222, ssh.FingerprintSHA256(old), newLine); err != nil {
		t.Fatal(err)
	}
	ks, _ := KnownKeys(p, "10.0.0.5", 2222)
	if len(ks) != 1 || ks[0].FP != ssh.FingerprintSHA256(fresh) {
		t.Fatalf("after: %+v", ks)
	}
	if ks, _ := KnownKeys(p, "10.0.0.6", 22); len(ks) != 1 || ks[0].FP != ssh.FingerprintSHA256(other) {
		t.Fatal("another host's key was touched")
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "# mine\n") {
		t.Fatal("the comment went")
	}
	if fi, _ := os.Stat(p); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode())
	}
}
