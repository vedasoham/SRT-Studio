package vault

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"srtstudio/internal/secure"
	"srtstudio/internal/store"
)

type sealer struct {
	mu  sync.Mutex
	key []byte
	st  store.SealState
}

func (s *sealer) SealKey() []byte { return s.key }
func (s *sealer) LoadSeal() (store.SealState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st, nil
}
func (s *sealer) SaveSeal(st store.SealState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st = st
	return nil
}

type login struct{ User, Password string }

func setup(t *testing.T) (*Vault, *store.DB) {
	db, err := store.Open(filepath.Join(t.TempDir(), "rc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetSealer(&sealer{key: secure.Random(32)})
	return New(db, secure.Random(32)), db
}

func TestPutGetList(t *testing.T) {
	v, _ := setup(t)
	a, err := v.Put("login", "", login{"alice", "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Put("login", "", login{"bob", "two"}); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Put("login", a, login{"alice", "three"}); err != nil {
		t.Fatal(err)
	}
	got, err := Get[login](v, "login", a)
	if err != nil || got.Value.Password != "three" || got.Ver != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	all, err := List[login](v, "login")
	if err != nil || len(all) != 2 {
		t.Fatalf("%d %v", len(all), err)
	}
	if _, err := Get[login](v, "note", a); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("wrong kind: %v", err)
	}
	if _, err := v.Put("note", a, "x"); err == nil {
		t.Fatal("kind changed in place")
	}
	if err := v.Delete(a); err != nil {
		t.Fatal(err)
	}
	if _, err := Get[login](v, "login", a); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	v.Close()
	if _, err := List[login](v, "login"); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed vault: %v", err)
	}
	if _, err := v.Put("login", "", login{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed vault put: %v", err)
	}
}

// Moving one entry's box onto another (same kind, same version, digest and seal redone by someone
// holding the device secret) still fails: the box is bound to its own id.
func TestBoxesCantBeSwapped(t *testing.T) {
	v, db := setup(t)
	a, _ := v.Put("login", "", login{"alice", "one"})
	b, _ := v.Put("login", "", login{"bob", "two"})
	ea, _ := db.Entry(a)
	err := db.Write(func(w *store.Writer) error {
		return w.PutEntry(store.Entry{ID: b, Kind: "login", Ver: 2, Nonce: ea.Nonce, CT: ea.CT})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Get[login](v, "login", b); !errors.Is(err, ErrDamaged) {
		t.Fatalf("swapped box opened: %v", err)
	}
	// and another vault key opens nothing
	w := New(db, secure.Random(32))
	if _, err := Get[login](w, "login", a); !errors.Is(err, ErrDamaged) {
		t.Fatalf("other key: %v", err)
	}
}
