// Package store keeps SRT Studio's data in one SQLite file.
//
// The account record and the vault entries are sealed: a MAC over all of them, made with a key
// from this computer's device secret, plus a counter that is also kept in the OS keyring. A change
// made outside the app breaks the MAC; an older copy put back no longer matches the counter.
// Either way the app refuses to open the data and says why. Logs and usage records are not sealed.
package store

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"srtstudio/internal/private"
	"srtstudio/internal/secure"
)

var (
	// ErrTampered: the data file was changed outside the app (the MAC doesn't match).
	ErrTampered = errors.New("the data file was changed outside SRT Studio")
	// ErrRolledBack: the file is intact but isn't the newest one this computer wrote.
	ErrRolledBack = errors.New("the data file is an older or different copy than the one SRT Studio last saved")
	// ErrNoSealer: the device secret isn't loaded yet.
	ErrNoSealer = errors.New("store: sealed data can't be read or written before the device secret is loaded")
	// ErrNotFound: no such entry.
	ErrNotFound = errors.New("store: no such entry")
)

// Entry is one encrypted vault item. Only its id, kind and version are readable without the vault key.
type Entry struct {
	ID      string
	Kind    string
	Ver     int64
	Nonce   []byte
	CT      []byte
	Digest  []byte
	Updated int64 // Unix ms
}

// SealState is what the OS keyring remembers about the last sealed write. The pending pair is set
// just before a write commits, so a crash between the file and the keyring isn't taken for tampering.
type SealState struct {
	Counter        uint64 `json:"c"`
	MAC            []byte `json:"m"`
	PendingCounter uint64 `json:"pc,omitempty"`
	PendingMAC     []byte `json:"pm,omitempty"`
}

// Sealer gives the store its MAC key and keeps the seal state outside the file.
type Sealer interface {
	SealKey() []byte
	LoadSeal() (SealState, error) // keyring.ErrNotFound-like errors are reported as ErrTampered
	SaveSeal(SealState) error
}

// DB is the data file.
type DB struct {
	sql    *sql.DB
	path   string
	sealer Sealer

	recMu  sync.RWMutex
	recKey []byte // encrypts log lines; from the device secret (SetRecordKey)
}

const schema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS account (id INTEGER PRIMARY KEY CHECK (id = 1), data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS entries (
  id TEXT PRIMARY KEY, kind TEXT NOT NULL, ver INTEGER NOT NULL,
  nonce BLOB NOT NULL, ct BLOB NOT NULL, digest BLOB NOT NULL, updated INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS entries_kind ON entries(kind);
CREATE TABLE IF NOT EXISTS seal (id INTEGER PRIMARY KEY CHECK (id = 1), counter INTEGER NOT NULL, mac BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, ts INTEGER NOT NULL, level TEXT NOT NULL, source TEXT NOT NULL,
  tag TEXT NOT NULL DEFAULT '', nonce BLOB NOT NULL, box BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS logs_tag ON logs(tag, ts);
CREATE INDEX IF NOT EXISTS logs_ts ON logs(ts);
CREATE TABLE IF NOT EXISTS usage (
  id INTEGER PRIMARY KEY AUTOINCREMENT, server TEXT NOT NULL, started INTEGER NOT NULL,
  ended INTEGER NOT NULL DEFAULT 0, used INTEGER NOT NULL DEFAULT 0, reason TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS usage_server ON usage(server, started);
CREATE TABLE IF NOT EXISTS transfers (
  id INTEGER PRIMARY KEY AUTOINCREMENT, started INTEGER NOT NULL, ended INTEGER NOT NULL, up INTEGER NOT NULL,
  server TEXT NOT NULL, bytes INTEGER NOT NULL, files INTEGER NOT NULL, result TEXT NOT NULL,
  nonce BLOB NOT NULL, box BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS transfers_ended ON transfers(ended);
INSERT OR IGNORE INTO meta(key, value) VALUES ('schema', '1');
`

// Open opens or creates the data file. The folder is made private (0700, or on Windows an access
// list with only you and SYSTEM) and the file 0600.
func Open(path string) (*DB, error) {
	// private even if something else made the folder first (0700; on Windows only you and SYSTEM)
	if err := private.Dir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_txlock", "immediate")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one connection: SQLite serialises anyway, and this avoids SQLITE_BUSY in-process
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	return &DB{sql: db, path: path}, nil
}

func (d *DB) Close() error {
	d.SetRecordKey(nil)
	return d.sql.Close()
}
func (d *DB) Path() string       { return d.path }
func (d *DB) SQL() *sql.DB       { return d.sql }
func (d *DB) SetSealer(s Sealer) { d.sealer = s }

// HasAccount says whether sign-up has happened. It reads no sealed data.
func (d *DB) HasAccount() (bool, error) {
	var n int
	err := d.sql.QueryRow(`SELECT (SELECT COUNT(*) FROM account) + (SELECT COUNT(*) FROM seal) + (SELECT COUNT(*) FROM entries)`).Scan(&n)
	return n > 0, err
}

type querier interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// sealed state as stored: the account blob, the seal row and every entry's id, kind, version, digest
type sealedRows struct {
	account []byte
	counter uint64
	mac     []byte
	hasSeal bool
	ents    []Entry // without nonce and ct
}

func readSealed(q querier) (*sealedRows, error) {
	s := &sealedRows{}
	err := q.QueryRow(`SELECT data FROM account WHERE id = 1`).Scan(&s.account)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var c int64
	err = q.QueryRow(`SELECT counter, mac FROM seal WHERE id = 1`).Scan(&c, &s.mac)
	switch {
	case err == nil:
		s.hasSeal, s.counter = true, uint64(c)
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	rows, err := q.Query(`SELECT id, kind, ver, digest FROM entries ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Kind, &e.Ver, &e.Digest); err != nil {
			return nil, err
		}
		s.ents = append(s.ents, e)
	}
	return s, rows.Err()
}

func u64(v uint64) []byte {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	return b[:]
}

// sealMAC covers the counter, the account record and each entry's id, kind, version and digest.
// The digest covers the entry's nonce and ciphertext, and is checked whenever an entry is read.
func sealMAC(key []byte, counter uint64, account []byte, ents []Entry) []byte {
	parts := make([][]byte, 0, 3+4*len(ents))
	parts = append(parts, []byte("rc-seal-v1"), u64(counter), account)
	for _, e := range ents {
		parts = append(parts, []byte(e.ID), []byte(e.Kind), u64(uint64(e.Ver)), e.Digest)
	}
	return secure.MAC(key, parts...)
}

// EntryDigest binds an entry's place and contents.
func EntryDigest(id, kind string, ver int64, nonce, ct []byte) []byte {
	return secure.Sum256([]byte(id), []byte(kind), u64(uint64(ver)), nonce, ct)
}

// check verifies the MAC and the keyring counter of a sealed state. A matching pending state is
// promoted (the last write committed but the app stopped before it could update the keyring).
func (d *DB) check(s *sealedRows) error {
	if !s.hasSeal {
		if s.account == nil && len(s.ents) == 0 {
			return nil // empty file: nothing to check yet
		}
		return ErrTampered
	}
	if !secure.Equal(sealMAC(d.sealer.SealKey(), s.counter, s.account, s.ents), s.mac) {
		return ErrTampered
	}
	ks, err := d.sealer.LoadSeal()
	if err != nil {
		return fmt.Errorf("%w (the keyring has no seal record: %v)", ErrTampered, err)
	}
	switch {
	case ks.Counter == s.counter && secure.Equal(ks.MAC, s.mac):
		return nil
	case ks.PendingCounter == s.counter && ks.PendingMAC != nil && secure.Equal(ks.PendingMAC, s.mac):
		return d.sealer.SaveSeal(SealState{Counter: s.counter, MAC: s.mac})
	}
	return ErrRolledBack
}

// locked runs fn under the lock that Write takes. Sealed reads need it: a write (from this process
// or another) landing between the reads, or between the file and the keyring, would look like tampering.
func (d *DB) locked(fn func() error) error {
	unlock, err := lockFile(d.path + ".lock")
	if err != nil {
		return fmt.Errorf("store: lock: %w", err)
	}
	defer unlock()
	return fn()
}

// Verify checks the whole file: the seal, the keyring counter and every entry's digest.
func (d *DB) Verify() error {
	if d.sealer == nil {
		return ErrNoSealer
	}
	return d.locked(d.verify)
}

func (d *DB) verify() error {
	s, err := readSealed(d.sql)
	if err != nil {
		return err
	}
	if err := d.check(s); err != nil {
		return err
	}
	rows, err := d.sql.Query(`SELECT id, kind, ver, nonce, ct, digest FROM entries`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Kind, &e.Ver, &e.Nonce, &e.CT, &e.Digest); err != nil {
			return err
		}
		if !secure.Equal(EntryDigest(e.ID, e.Kind, e.Ver, e.Nonce, e.CT), e.Digest) {
			return ErrTampered
		}
	}
	return rows.Err()
}

// AcceptCurrent makes the keyring agree with the file as it is now. Only for a file whose MAC is
// right but whose counter doesn't match (ErrRolledBack), and only after the password was checked.
func (d *DB) AcceptCurrent() error {
	if d.sealer == nil {
		return ErrNoSealer
	}
	return d.locked(func() error {
		s, err := readSealed(d.sql)
		if err != nil {
			return err
		}
		if !s.hasSeal || !secure.Equal(sealMAC(d.sealer.SealKey(), s.counter, s.account, s.ents), s.mac) {
			return ErrTampered
		}
		return d.sealer.SaveSeal(SealState{Counter: s.counter, MAC: s.mac})
	})
}

// AccountMACOnly returns the account record after checking the MAC but not the keyring counter.
// Only for accepting a file the keyring doesn't know (see AcceptCurrent): the password decides.
func (d *DB) AccountMACOnly() ([]byte, error) {
	if d.sealer == nil {
		return nil, ErrNoSealer
	}
	var s *sealedRows
	err := d.locked(func() (err error) { s, err = readSealed(d.sql); return err })
	if err != nil {
		return nil, err
	}
	if !s.hasSeal || !secure.Equal(sealMAC(d.sealer.SealKey(), s.counter, s.account, s.ents), s.mac) {
		return nil, ErrTampered
	}
	return s.account, nil
}

// Account returns the sealed account record, or nil before sign-up. The seal is checked first.
func (d *DB) Account() ([]byte, error) {
	if d.sealer == nil {
		return nil, ErrNoSealer
	}
	var s *sealedRows
	err := d.locked(func() error {
		var err error
		if s, err = readSealed(d.sql); err != nil {
			return err
		}
		return d.check(s)
	})
	if err != nil {
		return nil, err
	}
	return s.account, nil
}

func scanEntry(row interface{ Scan(...any) error }) (Entry, error) {
	var e Entry
	err := row.Scan(&e.ID, &e.Kind, &e.Ver, &e.Nonce, &e.CT, &e.Digest, &e.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	if !secure.Equal(EntryDigest(e.ID, e.Kind, e.Ver, e.Nonce, e.CT), e.Digest) {
		return e, ErrTampered
	}
	return e, nil
}

const entryCols = `id, kind, ver, nonce, ct, digest, updated`

// Entry reads one entry. Its digest is checked; the seal was checked when the data was opened.
func (d *DB) Entry(id string) (Entry, error) {
	return scanEntry(d.sql.QueryRow(`SELECT `+entryCols+` FROM entries WHERE id = ?`, id))
}

// EntriesPrefix reads the entries of one kind whose id starts with prefix, oldest first.
func (d *DB) EntriesPrefix(kind, prefix string) ([]Entry, error) {
	rows, err := d.sql.Query(`SELECT `+entryCols+` FROM entries WHERE kind = ? AND substr(id, 1, ?) = ? ORDER BY updated, id`,
		kind, len(prefix), prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CountPrefix counts the entries of one kind whose id starts with prefix.
func (d *DB) CountPrefix(kind, prefix string) (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT count(*) FROM entries WHERE kind = ? AND substr(id, 1, ?) = ?`, kind, len(prefix), prefix).Scan(&n)
	return n, err
}

// Entries reads every entry of one kind, oldest first.
func (d *DB) Entries(kind string) ([]Entry, error) {
	rows, err := d.sql.Query(`SELECT `+entryCols+` FROM entries WHERE kind = ? ORDER BY updated, id`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Writer changes sealed data inside one transaction.
type Writer struct {
	tx      *sql.Tx
	account []byte
	setAcct bool
	now     int64
}

// Account reads the account record inside the transaction.
func (w *Writer) Account() ([]byte, error) {
	if w.setAcct {
		return w.account, nil
	}
	var b []byte
	err := w.tx.QueryRow(`SELECT data FROM account WHERE id = 1`).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// PutAccount replaces the account record.
func (w *Writer) PutAccount(blob []byte) {
	w.account, w.setAcct = append([]byte(nil), blob...), true
}

// Entry reads an entry inside the transaction.
func (w *Writer) Entry(id string) (Entry, error) {
	return scanEntry(w.tx.QueryRow(`SELECT `+entryCols+` FROM entries WHERE id = ?`, id))
}

// PutEntry adds or replaces an entry. The caller sets ID, Kind, Ver, Nonce and CT; the digest and
// time are set here.
func (w *Writer) PutEntry(e Entry) error {
	e.Digest = EntryDigest(e.ID, e.Kind, e.Ver, e.Nonce, e.CT)
	_, err := w.tx.Exec(`INSERT INTO entries(`+entryCols+`) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET kind = excluded.kind, ver = excluded.ver, nonce = excluded.nonce,
		ct = excluded.ct, digest = excluded.digest, updated = excluded.updated`,
		e.ID, e.Kind, e.Ver, e.Nonce, e.CT, e.Digest, w.now)
	return err
}

// DeleteEntry removes an entry. Only ever called for something the person chose to delete.
func (w *Writer) DeleteEntry(id string) error {
	_, err := w.tx.Exec(`DELETE FROM entries WHERE id = ?`, id)
	return err
}

// Write changes sealed data: it checks the seal as it stands, runs fn, and seals the result with
// the next counter. Writers in other processes wait on a lock file, so counters never cross.
func (d *DB) Write(fn func(w *Writer) error) (err error) {
	if d.sealer == nil {
		return ErrNoSealer
	}
	unlock, err := lockFile(d.path + ".lock")
	if err != nil {
		return fmt.Errorf("store: lock: %w", err)
	}
	defer unlock()

	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()
	cur, err := readSealed(tx)
	if err != nil {
		return err
	}
	if err := d.check(cur); err != nil {
		return err // never reseal a file that was changed behind our back
	}
	w := &Writer{tx: tx, now: time.Now().UnixMilli()}
	if err := fn(w); err != nil {
		return err
	}
	if w.setAcct {
		if _, err := tx.Exec(`INSERT INTO account(id, data) VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET data = excluded.data`, w.account); err != nil {
			return err
		}
	}
	next, err := readSealed(tx)
	if err != nil {
		return err
	}
	counter := cur.counter + 1
	mac := sealMAC(d.sealer.SealKey(), counter, next.account, next.ents)
	if _, err := tx.Exec(`INSERT INTO seal(id, counter, mac) VALUES (1, ?, ?) ON CONFLICT(id) DO UPDATE SET counter = excluded.counter, mac = excluded.mac`, int64(counter), mac); err != nil {
		return err
	}
	if err := d.sealer.SaveSeal(SealState{Counter: cur.counter, MAC: cur.mac, PendingCounter: counter, PendingMAC: mac}); err != nil {
		return fmt.Errorf("store: keyring: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := d.sealer.SaveSeal(SealState{Counter: counter, MAC: mac}); err != nil {
		// The change is saved and the pending pair matches it, so the next check repairs the
		// keyring. Reporting a failure here would make you redo a change that was made.
		_, _ = d.AddLog(LogRow{TS: time.Now().UnixMilli(), Level: "warn", Source: "app",
			Message: "A change was saved, but the keyring wasn't updated after it; the next start repairs it.",
			Raw:     err.Error()})
	}
	return nil
}
