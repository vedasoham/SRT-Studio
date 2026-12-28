package secure

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestSealOpen(t *testing.T) {
	key := Random(KeySize)
	nonce, ct := Seal(key, []byte("server password"), []byte("entry 1"))
	pt, err := Open(key, nonce, ct, []byte("entry 1"))
	if err != nil || string(pt) != "server password" {
		t.Fatalf("open: %q %v", pt, err)
	}
	// another place, another key, or one changed byte: nothing opens
	if _, err := Open(key, nonce, ct, []byte("entry 2")); !errors.Is(err, ErrOpen) {
		t.Fatal("box opened under another aad")
	}
	if _, err := Open(Random(KeySize), nonce, ct, []byte("entry 1")); !errors.Is(err, ErrOpen) {
		t.Fatal("box opened with another key")
	}
	ct[3] ^= 1
	if _, err := Open(key, nonce, ct, []byte("entry 1")); !errors.Is(err, ErrOpen) {
		t.Fatal("changed box opened")
	}
}

func TestPepperNeedsDeviceSecret(t *testing.T) {
	a := Test.Hash(Pepper([]byte("device one"), "pin", []byte("246810")), []byte("salt"))
	b := Test.Hash(Pepper([]byte("device two"), "pin", []byte("246810")), []byte("salt"))
	c := Test.Hash(Pepper([]byte("device one"), "password", []byte("246810")), []byte("salt"))
	if bytes.Equal(a, b) || bytes.Equal(a, c) {
		t.Fatal("pepper must depend on the device secret and the label")
	}
	if !bytes.Equal(a, Test.Hash(Pepper([]byte("device one"), "pin", []byte("246810")), []byte("salt"))) {
		t.Fatal("hash must be repeatable")
	}
}

func TestMACParts(t *testing.T) {
	k := Random(KeySize)
	if Equal(MAC(k, []byte("ab"), []byte("c")), MAC(k, []byte("a"), []byte("bc"))) {
		t.Fatal("parts must not run together")
	}
}

func TestCode(t *testing.T) {
	for range 50 {
		c := NewCode()
		if len(c) != CodeLen {
			t.Fatalf("len %d", len(c))
		}
		for _, r := range c {
			if !strings.ContainsRune(CodeAlphabet, r) {
				t.Fatalf("bad char %q in %s", r, c)
			}
		}
		n, err := NormalizeCode(strings.ToLower(FormatCode(c)))
		if err != nil || n != c {
			t.Fatalf("round trip %s -> %s %v", c, n, err)
		}
	}
	// forgiving: O is 0, I and L are 1, spaces and dashes don't matter
	n, err := NormalizeCode(" 7kq4-m9tx 2hdp-wn6r-c8jf-3vyb ")
	if err != nil || n != "7KQ4M9TX2HDPWN6RC8JF3VYB" {
		t.Fatal(n, err)
	}
	if n, _ := NormalizeCode("OIL4M9TX2HDPWN6RC8JF3VYB"); n != "0114M9TX2HDPWN6RC8JF3VYB" {
		t.Fatal(n)
	}
	if _, err := NormalizeCode(""); err != ErrCodeEmpty {
		t.Fatal(err)
	}
	if _, err := NormalizeCode("7KQ4-M9TX-2HDP-WN6R-C8JF-3VYU"); err != ErrCodeU {
		t.Fatal(err)
	}
	var le CodeLengthError
	if _, err := NormalizeCode("7KQ4-M9TX"); !errors.As(err, &le) || le.Got != 8 {
		t.Fatal(err)
	}
	var ce CodeCharError
	if _, err := NormalizeCode("7KQ4-M9TX-2HDP-WN6R-C8JF-3VY#"); !errors.As(err, &ce) || ce.Char != '#' {
		t.Fatal(err)
	}
	if got := FormatCode("7KQ4M9TX2HDPWN6RC8JF3VYB"); got != "7KQ4-M9TX-2HDP-WN6R-C8JF-3VYB" {
		t.Fatal(got)
	}
}
