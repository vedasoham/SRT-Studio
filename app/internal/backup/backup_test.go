package backup

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"srtstudio/internal/secure"
)

func sample() *Payload {
	return &Payload{
		Entries:    []Entry{{Kind: "server", ID: "abc", Value: json.RawMessage(`{"name":"lab-1","password":"s3cret"}`)}},
		Usage:      []Session{{Server: "abc", Started: 1, Ended: 2, Used: 1, Reason: "closed"}},
		KnownHosts: []string{"[127.0.0.1]:2222 ssh-ed25519 AAAA"},
	}
}

func TestRoundTrip(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, "a long back-up password", sample(), secure.Test); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b.Bytes(), []byte("s3cret")) || bytes.Contains(b.Bytes(), []byte("lab-1")) {
		t.Fatal("the back-up shows its contents")
	}
	if _, err := Made(bytes.NewReader(b.Bytes())); err != nil {
		t.Fatal(err)
	}
	p, err := Read(bytes.NewReader(b.Bytes()), "a long back-up password")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 1 || p.Entries[0].ID != "abc" || len(p.Usage) != 1 || len(p.KnownHosts) != 1 || p.Made == 0 {
		t.Fatalf("got %+v", p)
	}
}

func TestWrongPasswordAndChanges(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, "a long back-up password", sample(), secure.Test); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(bytes.NewReader(b.Bytes()), "another password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	raw := b.Bytes()
	last := append([]byte{}, raw...)
	last[len(last)-1] ^= 1
	if _, err := Read(bytes.NewReader(last), "a long back-up password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("changed body: %v", err)
	}
	// the header is bound too: a changed date doesn't open
	hd := bytes.Replace(raw, []byte(`"made":`), []byte(`"made":1`), 1)
	if _, err := Read(bytes.NewReader(hd), "a long back-up password"); err == nil {
		t.Fatal("a changed header opened")
	}
	if _, err := Read(bytes.NewReader([]byte("hello\n")), "x"); !errors.Is(err, ErrNotBackup) {
		t.Fatalf("not a back-up: %v", err)
	}
	// key settings that would take the computer down are refused before any work
	big := bytes.Replace(raw, []byte(`"t":1`), []byte(`"t":99`), 1)
	if _, err := Read(bytes.NewReader(big), "a long back-up password"); !errors.Is(err, ErrNotBackup) {
		t.Fatalf("huge settings: %v", err)
	}
}
