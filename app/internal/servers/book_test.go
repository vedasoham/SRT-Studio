package servers

import (
	"path/filepath"
	"testing"

	"srtstudio/internal/secure"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

type testSealer struct {
	key []byte
	st  store.SealState
}

func (s *testSealer) SealKey() []byte                    { return s.key }
func (s *testSealer) LoadSeal() (store.SealState, error) { return s.st, nil }
func (s *testSealer) SaveSeal(st store.SealState) error  { s.st = st; return nil }

func testBook(t *testing.T) *Book {
	db, err := store.Open(filepath.Join(t.TempDir(), "rc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetSealer(&testSealer{key: secure.Random(32)})
	db.SetRecordKey(secure.Random(32))
	return &Book{V: vault.New(db, secure.Random(32))}
}
