package servers

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestKeys(t *testing.T) {
	k, err := NewEd25519("work", "you@laptop")
	if err != nil {
		t.Fatal(err)
	}
	if k.Type != "ssh-ed25519" || !strings.HasPrefix(k.FP, "SHA256:") || !strings.HasSuffix(k.Pub, " you@laptop") {
		t.Fatalf("%+v", k)
	}
	again, err := ParseKey("copy", []byte(k.PEM), "")
	if err != nil || again.FP != k.FP {
		t.Fatalf("read back: %v %s", err, again.FP)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	blk, _ := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("open sesame"))
	locked := pem.EncodeToMemory(blk)
	if _, err := ParseKey("x", locked, ""); !errors.Is(err, ErrNeedPassphrase) {
		t.Fatalf("no passphrase: %v", err)
	}
	if _, err := ParseKey("x", locked, "wrong"); err == nil || !strings.Contains(err.Error(), "doesn't open") {
		t.Fatalf("wrong passphrase: %v", err)
	}
	open, err := ParseKey("x", locked, "open sesame")
	if err != nil || strings.Contains(open.PEM, "ENCRYPTED") {
		t.Fatalf("right passphrase: %v", err)
	}
	if _, err := ParseKey("x", []byte(k.Pub), ""); err == nil || !strings.Contains(err.Error(), ".pub") {
		t.Fatalf("a .pub file: %v", err)
	}
}
