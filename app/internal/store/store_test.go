package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"srtstudio/internal/private"
	"srtstudio/internal/secure"
)

type memSealer struct {
	mu  sync.Mutex
	key []byte
	st  *SealState
}

func (m *memSealer) SealKey() []byte { return m.key }
func (m *memSealer) LoadSeal() (SealState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st == nil {
		return SealState{}, errors.New("not found")
	}
	return *m.st, nil
}
func (m *memSealer) SaveSeal(s SealState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st = &s
	return nil
}

func open(t *testing.T, path string, s Sealer) *DB {
	t.Helper()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d.SetSealer(s)
	t.Cleanup(func() { d.Close() })
	return d
}

func put(w *Writer, id, kind string, ver int64, body string) error {
	n, ct := secure.Seal(make([]byte, 32), []byte(body), []byte(id))
	return w.PutEntry(Entry{ID: id, Kind: kind, Ver: ver, Nonce: n, CT: ct})
}

func seed(t *testing.T, d *DB) {
	t.Helper()
	err := d.Write(func(w *Writer) error {
		w.PutAccount([]byte(`{"email":"you@example.com","pin":"hash-1"}`))
		if err := put(w, "e1", "server", 1, "lab-1"); err != nil {
			return err
		}
		return put(w, "e2", "server", 1, "aws-prod")
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSealCatchesEdits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rc.db")
	s := &memSealer{key: secure.Random(32)}
	d := open(t, path, s)
	if ok, _ := d.HasAccount(); ok {
		t.Fatal("new file has an account")
	}
	seed(t, d)
	if err := d.Verify(); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", fi.Mode().Perm())
	}

	edits := map[string]string{
		"own PIN hash":   `UPDATE account SET data = '{"email":"you@example.com","pin":"attacker"}'`,
		"entry bytes":    `UPDATE entries SET ct = X'00112233' WHERE id = 'e1'`,
		"entry version":  `UPDATE entries SET ver = 7 WHERE id = 'e1'`,
		"entry removed":  `DELETE FROM entries WHERE id = 'e2'`,
		"entry added":    `INSERT INTO entries VALUES ('e3','server',1,X'00',X'00',X'00',0)`,
		"seal removed":   `DELETE FROM seal`,
		"counter bumped": `UPDATE seal SET counter = counter + 1`,
	}
	for name, q := range edits {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "rc.db")
			s2 := &memSealer{key: s.key}
			d2 := open(t, p, s2)
			seed(t, d2)
			if _, err := d2.SQL().Exec(q); err != nil {
				t.Fatal(err)
			}
			if err := d2.Verify(); !errors.Is(err, ErrTampered) && !errors.Is(err, ErrRolledBack) {
				t.Fatalf("edit not caught: %v", err)
			}
			if name == "entry bytes" {
				// the seal covers the digest, the digest covers the bytes: caught when the entry is read,
				// and a later write keeps the old digest, so it stays caught
				if _, err := d2.Entry("e1"); !errors.Is(err, ErrTampered) {
					t.Fatalf("changed entry read: %v", err)
				}
				if err := d2.Write(func(w *Writer) error { return nil }); err != nil {
					t.Fatal(err)
				}
				if err := d2.Verify(); !errors.Is(err, ErrTampered) {
					t.Fatalf("resealed away: %v", err)
				}
				return
			}
			if _, err := d2.Account(); err == nil {
				t.Fatal("account readable after an edit")
			}
			// and no write may reseal it
			if err := d2.Write(func(w *Writer) error { return nil }); err == nil {
				t.Fatal("a tampered file was resealed")
			}
		})
	}
}

func TestDigestCheckedOnRead(t *testing.T) {
	d := open(t, filepath.Join(t.TempDir(), "rc.db"), &memSealer{key: secure.Random(32)})
	seed(t, d)
	// swap the bytes but keep the digest: the seal still matches, the read must not
	if _, err := d.SQL().Exec(`UPDATE entries SET ct = X'0011' WHERE id = 'e1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Entry("e1"); !errors.Is(err, ErrTampered) {
		t.Fatalf("read of changed entry: %v", err)
	}
	if _, err := d.Entries("server"); !errors.Is(err, ErrTampered) {
		t.Fatalf("list with a changed entry: %v", err)
	}
	if err := d.Verify(); !errors.Is(err, ErrTampered) {
		t.Fatalf("verify: %v", err)
	}
}

func copyFile(t *testing.T, from, to string) {
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOlderCopyIsCaught(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rc.db")
	s := &memSealer{key: secure.Random(32)}
	d := open(t, path, s)
	seed(t, d)
	if _, err := d.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	copyFile(t, path, filepath.Join(dir, "old.db"))
	// a later change (a new PIN, say)
	if err := d.Write(func(w *Writer) error { w.PutAccount([]byte(`{"pin":"hash-2"}`)); return nil }); err != nil {
		t.Fatal(err)
	}
	old := open(t, filepath.Join(dir, "old.db"), s)
	if err := old.Verify(); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("older copy: %v", err)
	}
	// with the password checked, the owner may accept it
	if err := old.AcceptCurrent(); err != nil {
		t.Fatal(err)
	}
	if err := old.Verify(); err != nil {
		t.Fatal(err)
	}
}

func TestCrashBeforeKeyringUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rc.db")
	s := &memSealer{key: secure.Random(32)}
	d := open(t, path, s)
	seed(t, d)
	before := *s.st
	if err := d.Write(func(w *Writer) error { return put(w, "e3", "note", 1, "todo") }); err != nil {
		t.Fatal(err)
	}
	after := *s.st
	// as if the app stopped after the commit but before the keyring heard of it
	s.st = &SealState{Counter: before.Counter, MAC: before.MAC, PendingCounter: after.Counter, PendingMAC: after.MAC}
	if err := d.Verify(); err != nil {
		t.Fatalf("pending state not accepted: %v", err)
	}
	if s.st.Counter != after.Counter || s.st.PendingMAC != nil {
		t.Fatalf("pending state not promoted: %+v", s.st)
	}
}

func TestTwoWritersKeepCountersInStep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rc.db")
	s := &memSealer{key: secure.Random(32)}
	a, b := open(t, path, s), open(t, path, s)
	seed(t, a)
	var wg sync.WaitGroup
	for i, d := range []*DB{a, b, a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 10 {
				err := d.Write(func(w *Writer) error {
					return put(w, string(rune('a'+i))+string(rune('0'+j)), "note", 1, "x")
				})
				if err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if err := a.Verify(); err != nil {
		t.Fatal(err)
	}
	if s.st.Counter != 41 {
		t.Fatalf("counter %d, want 41", s.st.Counter)
	}
}

// Reads while another handle (as another process) and this one write must never look like
// tampering: the reads take the write lock.
func TestReadsDuringWritesAreConsistent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rc.db")
	s := &memSealer{key: secure.Random(32)}
	a, b := open(t, path, s), open(t, path, s)
	seed(t, a)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for _, d := range []*DB{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; ; j++ {
				select {
				case <-stop:
					return
				default:
				}
				err := d.Write(func(w *Writer) error {
					w.PutAccount([]byte{byte(j)})
					return put(w, "hot", "note", int64(j), "x")
				})
				if err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	for i := range 300 {
		d := []*DB{a, b}[i%2]
		if _, err := d.Account(); err != nil {
			t.Errorf("read %d: %v", i, err)
			break
		}
		if i%10 == 0 {
			if err := d.Verify(); err != nil {
				t.Errorf("verify %d: %v", i, err)
				break
			}
		}
	}
	close(stop)
	wg.Wait()
}

type failLast struct {
	memSealer
	calls int
}

func (f *failLast) SaveSeal(s SealState) error {
	f.calls++
	if f.calls%2 == 0 && s.PendingMAC == nil {
		return errors.New("keyring went away")
	}
	return f.memSealer.SaveSeal(s)
}

// A write whose last keyring update fails is still saved, so it isn't reported as failed; the
// next check repairs the keyring from the pending pair.
func TestLastKeyringUpdateFailing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rc.db")
	s := &failLast{memSealer: memSealer{key: secure.Random(32)}}
	d := open(t, path, s)
	if err := d.Write(func(w *Writer) error { return put(w, "e1", "note", 1, "todo") }); err != nil {
		t.Fatalf("saved write reported as failed: %v", err)
	}
	if s.st.PendingMAC == nil {
		t.Fatal("pending pair missing")
	}
	if _, err := d.Entry("e1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Verify(); err != nil {
		t.Fatalf("not repaired: %v", err)
	}
	if s.st.PendingMAC != nil || s.st.Counter != 1 {
		t.Fatalf("keyring not repaired: %+v", s.st)
	}
}

func TestLogsAndUsage(t *testing.T) {
	d := open(t, filepath.Join(t.TempDir(), "rc.db"), &memSealer{key: secure.Random(32)})
	if _, err := d.AddLog(LogRow{TS: 1, Level: "info", Source: "app", Message: "m"}); !errors.Is(err, ErrNoRecordKey) {
		t.Fatalf("no key: %v", err)
	}
	if _, err := d.Logs(LogQuery{}); !errors.Is(err, ErrNoRecordKey) {
		t.Fatalf("no key on read: %v", err)
	}
	d.SetRecordKey(secure.Random(32))
	for i, lvl := range []string{"info", "error", "info"} {
		if _, err := d.AddLog(LogRow{TS: int64(1000 * (i + 1)), Level: lvl, Source: "ssh", Server: "lab-1",
			Message: "Logged in to 10.20.30.40 as alice", Raw: "raw line"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.AddLog(LogRow{TS: 3500, Level: "warn", Source: "account", Message: "Wrong PIN"}); err != nil {
		t.Fatal(err)
	}
	// nothing readable in the table: no server name, address or user
	var dump []byte
	rows, err := d.SQL().Query(`SELECT ts, level, source, tag, nonce, box FROM logs`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var ts int64
		var level, source, tag string
		var nonce, box []byte
		if err := rows.Scan(&ts, &level, &source, &tag, &nonce, &box); err != nil {
			t.Fatal(err)
		}
		dump = append(append(append(append(dump, level...), source...), tag...), box...)
	}
	rows.Close()
	for _, w := range []string{"lab-1", "10.20.30.40", "alice", "Wrong PIN", "raw line"} {
		if bytes.Contains(dump, []byte(w)) {
			t.Fatalf("%q is readable in the logs table", w)
		}
	}
	if n, _ := d.PruneLogs(1500); n != 1 {
		t.Fatalf("pruned %d", n)
	}
	if l, _ := d.Logs(LogQuery{ErrorsOnly: true}); len(l) != 1 || l[0].Level != "error" || l[0].Server != "lab-1" ||
		l[0].Message != "Logged in to 10.20.30.40 as alice" || l[0].Raw != "raw line" || l[0].Unreadable {
		t.Fatalf("errors only: %+v", l)
	}
	if l, _ := d.Logs(LogQuery{Server: "LAB-1"}); len(l) != 2 {
		t.Fatalf("by server (any case): %d lines", len(l))
	}
	if l, _ := d.Logs(LogQuery{Server: "lab-2"}); len(l) != 0 {
		t.Fatalf("other server: %d lines", len(l))
	}
	if l, _ := d.Logs(LogQuery{Limit: 2}); len(l) != 2 || l[0].Message != "Wrong PIN" {
		t.Fatalf("newest first: %+v", l)
	}
	// an error turned into info by hand can't be read any more
	if _, err := d.SQL().Exec(`UPDATE logs SET level = 'info' WHERE level = 'error'`); err != nil {
		t.Fatal(err)
	}
	if l, _ := d.Logs(LogQuery{Since: 2000, Server: "lab-1"}); len(l) != 2 || !l[1].Unreadable || l[1].Message != "" || l[0].Unreadable {
		t.Fatalf("edited level: %+v", l)
	}
	// lines written under another device secret can't be read
	d.SetRecordKey(secure.Random(32))
	if l, _ := d.Logs(LogQuery{}); len(l) != 3 || !l[0].Unreadable || !l[2].Unreadable {
		t.Fatalf("other key: %+v", l)
	}
	id, err := d.StartUsage("srv1", 5000)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.EndUsage(id, 9000, 3, "closed"); err != nil {
		t.Fatal(err)
	}
	u, _ := d.Usage("srv1", 0, 10000)
	if len(u) != 1 || u[0].Reason != "closed" || u[0].Used != 3 {
		t.Fatalf("usage %+v", u)
	}
}

// The data folder is made private even when something else (the web view) made it first.
func TestFolderIsPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "srt-studio")
	if err := os.Mkdir(dir, 0o775); err != nil {
		t.Fatal(err)
	}
	d := open(t, filepath.Join(dir, "rc.db"), &memSealer{key: secure.Random(32)})
	_ = d
	if private.UnderWine() {
		t.Skip("Wine keeps no access lists: checked on Windows")
	}
	if ok, err := private.Check(dir); err != nil || !ok {
		t.Fatalf("folder isn't private: %v", err)
	}
}

func TestTransferHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rc.db")
	d := open(t, path, &memSealer{key: secure.Random(32)})
	if _, err := d.AddTransfer(TransferRow{Started: 1, Ended: 2, Box: []byte("x")}); err != ErrNoRecordKey {
		t.Fatal("a transfer was recorded without the key:", err)
	}
	d.SetRecordKey(secure.Random(32))
	for i, name := range []string{"secret-model.pt", "payroll.xlsx"} {
		if _, err := d.AddTransfer(TransferRow{Started: int64(100 + i), Ended: int64(200 + i), Up: i == 0, Server: "srv1",
			Bytes: 42, Files: 1, Result: "done", Box: []byte(`{"name":"` + name + `"}`)}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := d.Transfers(0, 0)
	if err != nil || len(rows) != 2 || string(rows[0].Box) != `{"name":"payroll.xlsx"}` || rows[1].Up != true {
		t.Fatalf("%+v %v", rows, err)
	}
	// the names aren't in the file
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte("payroll")) || bytes.Contains(raw, []byte("secret-model")) {
		t.Fatal("a file name is readable in the data file")
	}
	// a changed plain column breaks the row, not the list
	d.SQL().Exec(`UPDATE transfers SET bytes = 1 WHERE id = ?`, rows[0].ID)
	rows, _ = d.Transfers(0, 0)
	if !rows[0].Unreadable || rows[1].Unreadable {
		t.Fatal("an edited row wasn't caught")
	}
	if n, _ := d.PruneTransfers(201); n != 1 {
		t.Fatal("prune:", n)
	}
	if err := d.ClearTransfers(); err != nil {
		t.Fatal(err)
	}
	if rows, _ := d.Transfers(0, 0); len(rows) != 0 {
		t.Fatal("not cleared")
	}
}
