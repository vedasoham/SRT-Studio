// Package vault keeps saved logins, server profiles and notes encrypted with AES-256-GCM under the
// vault key. Each entry is bound to its id, kind and version, so entries can't be swapped, moved or
// put back from an older copy without the seal noticing (see package store).
package vault

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"srtstudio/internal/secure"
	"srtstudio/internal/store"
)

// ErrClosed means the vault was locked (its keys are wiped).
var ErrClosed = errors.New("vault: locked")

// ErrDamaged means an entry did not open with the vault key.
var ErrDamaged = errors.New("vault: an entry did not open; the data file was changed outside SRT Studio")

// Vault is the open vault. Close wipes its keys.
type Vault struct {
	mu  sync.Mutex
	db  *store.DB
	key []byte // the vault key: only the account package uses it, to make new wraps
	ek  []byte // the key entries are encrypted with
}

// New opens the vault with its key. The key is copied.
func New(db *store.DB, key []byte) *Vault {
	k := append([]byte(nil), key...)
	return &Vault{db: db, key: k, ek: secure.Derive(k, nil, "rc/vault/entries/v1")}
}

// Key returns the vault key, for making new wraps (a new PIN, a new code, a reset). Nothing else.
func (v *Vault) Key() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.key == nil {
		return nil, ErrClosed
	}
	return append([]byte(nil), v.key...), nil
}

// Close wipes the keys. Every later call fails with ErrClosed.
func (v *Vault) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	secure.Wipe(v.key, v.ek)
	v.key, v.ek = nil, nil
}

// Open says the vault isn't closed (locked) yet.
func (v *Vault) Open() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.ek != nil
}

// DB is the data file the vault lives in.
func (v *Vault) DB() *store.DB { return v.db }

func aad(id, kind string, ver int64) []byte {
	return []byte("rc-entry-v1\x00" + id + "\x00" + kind + "\x00" + strconv.FormatInt(ver, 10))
}

func (v *Vault) entryKey() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ek == nil {
		return nil, ErrClosed
	}
	return append([]byte(nil), v.ek...), nil
}

func (v *Vault) open(e store.Entry, out any) error {
	ek, err := v.entryKey()
	if err != nil {
		return err
	}
	defer secure.Wipe(ek)
	pt, err := secure.Open(ek, e.Nonce, e.CT, aad(e.ID, e.Kind, e.Ver))
	if err != nil {
		return ErrDamaged
	}
	defer secure.Wipe(pt)
	if err := json.Unmarshal(pt, out); err != nil {
		return fmt.Errorf("vault: entry %s: %w", e.ID, err)
	}
	return nil
}

// Item is one decrypted entry.
type Item[T any] struct {
	ID      string
	Ver     int64
	Updated int64
	Value   T
}

// Get decrypts one entry of the given kind.
func Get[T any](v *Vault, kind, id string) (Item[T], error) {
	var it Item[T]
	e, err := v.db.Entry(id)
	if err != nil {
		return it, err
	}
	if e.Kind != kind {
		return it, store.ErrNotFound
	}
	if err := v.open(e, &it.Value); err != nil {
		return it, err
	}
	it.ID, it.Ver, it.Updated = e.ID, e.Ver, e.Updated
	return it, nil
}

// List decrypts every entry of a kind, oldest first.
func List[T any](v *Vault, kind string) ([]Item[T], error) {
	es, err := v.db.Entries(kind)
	if err != nil {
		return nil, err
	}
	out := make([]Item[T], 0, len(es))
	for _, e := range es {
		it := Item[T]{ID: e.ID, Ver: e.Ver, Updated: e.Updated}
		if err := v.open(e, &it.Value); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// ListPrefix decrypts the entries of a kind whose id starts with prefix, oldest first.
func ListPrefix[T any](v *Vault, kind, prefix string) ([]Item[T], error) {
	es, err := v.db.EntriesPrefix(kind, prefix)
	if err != nil {
		return nil, err
	}
	out := make([]Item[T], 0, len(es))
	for _, e := range es {
		it := Item[T]{ID: e.ID, Ver: e.Ver, Updated: e.Updated}
		if err := v.open(e, &it.Value); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// NewID makes a random entry id.
func NewID() string { return hex.EncodeToString(secure.Random(12)) }

// Put encrypts value as entry id of kind (a new entry when id is empty) and returns the id.
// The version goes up by one, so an older copy of the entry no longer fits the seal.
func (v *Vault) Put(kind, id string, value any) (string, error) {
	pt, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	defer secure.Wipe(pt)
	if id == "" {
		id = NewID()
	}
	err = v.db.Write(func(w *store.Writer) error {
		ver := int64(1)
		old, err := w.Entry(id)
		switch {
		case err == nil:
			if old.Kind != kind {
				return fmt.Errorf("vault: entry %s is a %s, not a %s", id, old.Kind, kind)
			}
			ver = old.Ver + 1
		case !errors.Is(err, store.ErrNotFound):
			return err
		}
		ek, err := v.entryKey()
		if err != nil {
			return err
		}
		defer secure.Wipe(ek)
		nonce, ct := secure.Seal(ek, pt, aad(id, kind, ver))
		return w.PutEntry(store.Entry{ID: id, Kind: kind, Ver: ver, Nonce: nonce, CT: ct})
	})
	return id, err
}

// Delete removes an entry. Only called when the person chooses to delete something.
func (v *Vault) Delete(id string) error {
	if _, err := v.entryKey(); err != nil {
		return err
	}
	return v.db.Write(func(w *store.Writer) error { return w.DeleteEntry(id) })
}

// DeleteAll removes several entries in one write. Only called when the person chooses to delete something.
func (v *Vault) DeleteAll(ids []string) error {
	if _, err := v.entryKey(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return v.db.Write(func(w *store.Writer) error {
		for _, id := range ids {
			if err := w.DeleteEntry(id); err != nil {
				return err
			}
		}
		return nil
	})
}

// Put1 is one entry for PutMany.
type Put1 struct {
	Kind, ID string
	Value    any
}

// PutMany writes several entries in one write (a restore): each like Put, with a new id when empty.
func (v *Vault) PutMany(ps []Put1) error {
	if len(ps) == 0 {
		return nil
	}
	ek, err := v.entryKey()
	if err != nil {
		return err
	}
	defer secure.Wipe(ek)
	return v.db.Write(func(w *store.Writer) error {
		for _, p := range ps {
			pt, err := json.Marshal(p.Value)
			if err != nil {
				return err
			}
			id := p.ID
			if id == "" {
				id = NewID()
			}
			ver := int64(1)
			old, err := w.Entry(id)
			switch {
			case err == nil:
				if old.Kind != p.Kind {
					return fmt.Errorf("vault: entry %s is a %s, not a %s", id, old.Kind, p.Kind)
				}
				ver = old.Ver + 1
			case !errors.Is(err, store.ErrNotFound):
				return err
			}
			nonce, ct := secure.Seal(ek, pt, aad(id, p.Kind, ver))
			secure.Wipe(pt)
			if err := w.PutEntry(store.Entry{ID: id, Kind: p.Kind, Ver: ver, Nonce: nonce, CT: ct}); err != nil {
				return err
			}
		}
		return nil
	})
}
