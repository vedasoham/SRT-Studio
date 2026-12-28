package store

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"srtstudio/internal/secure"
)

// Log lines are encrypted with a key that comes from the device secret in the OS keyring, so the data
// file shows no server names, addresses, user names or email. Time, level and source stay readable for
// the filters and the 30-day clean-up. Logs are masked before they get here, and are not sealed: they
// age out by design. Usage rows hold only a server's random id, times and a reason, so they stay plain.

// ErrNoRecordKey means log lines can't be written or read yet: the device secret isn't loaded.
var ErrNoRecordKey = errors.New("store: log key not set")

// SetRecordKey sets the key for log lines (a copy is kept). nil forgets it.
func (d *DB) SetRecordKey(k []byte) {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	secure.Wipe(d.recKey)
	d.recKey = nil
	if k != nil {
		d.recKey = append([]byte(nil), k...)
	}
}

func (d *DB) withRecordKey(fn func(k []byte) error) error {
	d.recMu.RLock()
	defer d.recMu.RUnlock()
	if d.recKey == nil {
		return ErrNoRecordKey
	}
	return fn(d.recKey)
}

// LogRow is one log line.
type LogRow struct {
	ID         int64
	TS         int64 // Unix ms
	Level      string
	Source     string
	Server     string
	Message    string
	Raw        string
	Fix        string // for an error: what to do, in plain words
	Act        string // where the fix is done, as JSON the window reads ({"page":…,"server":…,"field":…})
	Unreadable bool   // changed outside the app, or written under another device secret
}

type logBox struct {
	Server  string `json:"s,omitempty"`
	Message string `json:"m"`
	Raw     string `json:"r,omitempty"`
	Fix     string `json:"f,omitempty"`
	Act     string `json:"a,omitempty"`
}

// serverTag lets the logs be filtered by server without storing its name.
func serverTag(k []byte, server string) string {
	if server == "" {
		return ""
	}
	return hex.EncodeToString(secure.MAC(k, []byte("rc-log-server-v1"), []byte(strings.ToLower(server)))[:16])
}

func logAAD(ts int64, level, source, tag string) []byte {
	return []byte("rc-log-v1\x00" + strconv.FormatInt(ts, 10) + "\x00" + level + "\x00" + source + "\x00" + tag)
}

// AddLog writes one log line, encrypted, and returns its id.
func (d *DB) AddLog(l LogRow) (int64, error) {
	var id int64
	err := d.withRecordKey(func(k []byte) error {
		plain, err := json.Marshal(logBox{Server: l.Server, Message: l.Message, Raw: l.Raw, Fix: l.Fix, Act: l.Act})
		if err != nil {
			return err
		}
		tag := serverTag(k, l.Server)
		nonce, box := secure.Seal(k, plain, logAAD(l.TS, l.Level, l.Source, tag))
		res, err := d.sql.Exec(`INSERT INTO logs(ts, level, source, tag, nonce, box) VALUES (?, ?, ?, ?, ?, ?)`,
			l.TS, l.Level, l.Source, tag, nonce, box)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// LogQuery filters logs. Zero values mean "any".
type LogQuery struct {
	Since      int64
	Until      int64 // before this time (Unix ms); 0: up to now
	Before     int64 // ids below this one (the next page); 0: from the newest
	Server     string
	Source     string
	ErrorsOnly bool
	Limit      int
}

// Logs returns the newest matching lines first. A line that can't be opened comes back with
// Unreadable set and its time, level and source only.
func (d *DB) Logs(q LogQuery) ([]LogRow, error) {
	var out []LogRow
	err := d.withRecordKey(func(k []byte) error {
		var where []string
		var args []any
		if q.Since > 0 {
			where, args = append(where, "ts >= ?"), append(args, q.Since)
		}
		if q.Until > 0 {
			where, args = append(where, "ts < ?"), append(args, q.Until)
		}
		if q.Before > 0 {
			where, args = append(where, "id < ?"), append(args, q.Before)
		}
		if q.Server != "" {
			where, args = append(where, "tag = ?"), append(args, serverTag(k, q.Server))
		}
		if q.Source != "" {
			where, args = append(where, "source = ?"), append(args, q.Source)
		}
		if q.ErrorsOnly {
			where = append(where, "level = 'error'")
		}
		s := `SELECT id, ts, level, source, tag, nonce, box FROM logs`
		if len(where) > 0 {
			s += " WHERE " + strings.Join(where, " AND ")
		}
		s += " ORDER BY ts DESC, id DESC"
		if q.Limit > 0 {
			s += " LIMIT ?"
			args = append(args, q.Limit)
		}
		rows, err := d.sql.Query(s, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l LogRow
			var tag string
			var nonce, box []byte
			if err := rows.Scan(&l.ID, &l.TS, &l.Level, &l.Source, &tag, &nonce, &box); err != nil {
				return err
			}
			var b logBox
			plain, err := secure.Open(k, nonce, box, logAAD(l.TS, l.Level, l.Source, tag))
			if err != nil || json.Unmarshal(plain, &b) != nil {
				l.Unreadable = true
			} else {
				l.Server, l.Message, l.Raw, l.Fix, l.Act = b.Server, b.Message, b.Raw, b.Fix, b.Act
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// PruneLogs deletes log lines older than before (Unix ms). Logs are the only data that ages out by
// itself, with transfer history (your choice). Nothing else is ever deleted here.
func (d *DB) PruneLogs(before int64) (int64, error) {
	r, err := d.sql.Exec(`DELETE FROM logs WHERE ts < ?`, before)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// UsageRow is one session: when it started, when it ended, how many minutes were used, and why it ended.
type UsageRow struct {
	ID      int64
	Server  string // server id
	Started int64  // Unix ms
	Ended   int64  // Unix ms; 0 while open
	Used    int64  // seconds with activity
	Reason  string // closed, dropped, locked, quit, failed
}

// StartUsage opens a usage record.
func (d *DB) StartUsage(server string, at int64) (int64, error) {
	r, err := d.sql.Exec(`INSERT INTO usage(server, started) VALUES (?, ?)`, server, at)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// UpdateUsage records progress of an open session (so a crash still leaves a record).
func (d *DB) UpdateUsage(id, used int64) error {
	_, err := d.sql.Exec(`UPDATE usage SET used = ? WHERE id = ?`, used, id)
	return err
}

// EndUsage closes a usage record.
func (d *DB) EndUsage(id, at, used int64, reason string) error {
	_, err := d.sql.Exec(`UPDATE usage SET ended = ?, used = ?, reason = ? WHERE id = ?`, at, used, reason, id)
	return err
}

// Usage lists a server's sessions that started in [from, to), oldest first. An empty server means all.
func (d *DB) Usage(server string, from, to int64) ([]UsageRow, error) {
	s := `SELECT id, server, started, ended, used, reason FROM usage WHERE started >= ? AND started < ?`
	args := []any{from, to}
	if server != "" {
		s += ` AND server = ?`
		args = append(args, server)
	}
	rows, err := d.sql.Query(s+` ORDER BY started`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageRow
	for rows.Next() {
		var u UsageRow
		if err := rows.Scan(&u.ID, &u.Server, &u.Started, &u.Ended, &u.Used, &u.Reason); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// TransferRow is one finished transfer in Files › Queue & history. Names, folders and messages are in
// Box, encrypted like log lines; the times, sizes, direction, result and the server's random id stay
// plain, for the filters and the clean-up. Never file contents.
type TransferRow struct {
	ID         int64
	Started    int64 // Unix ms
	Ended      int64
	Up         bool
	Server     string // server id
	Bytes      int64
	Files      int
	Result     string // done, failed or cancelled
	Box        []byte // what the window needs to show and retry it (JSON), once opened
	Unreadable bool
}

func transferAAD(r TransferRow) []byte {
	up := "0"
	if r.Up {
		up = "1"
	}
	return []byte("rc-transfer-v1\x00" + strconv.FormatInt(r.Started, 10) + "\x00" + strconv.FormatInt(r.Ended, 10) +
		"\x00" + up + "\x00" + r.Server + "\x00" + strconv.FormatInt(r.Bytes, 10) + "\x00" + strconv.Itoa(r.Files) +
		"\x00" + r.Result)
}

// AddTransfer records a finished transfer.
func (d *DB) AddTransfer(r TransferRow) (int64, error) {
	var id int64
	err := d.withRecordKey(func(k []byte) error {
		nonce, box := secure.Seal(k, r.Box, transferAAD(r))
		res, err := d.sql.Exec(`INSERT INTO transfers(started, ended, up, server, bytes, files, result, nonce, box)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.Started, r.Ended, r.Up, r.Server, r.Bytes, r.Files, r.Result, nonce, box)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// Transfers lists finished transfers, newest first; id > 0 picks one.
func (d *DB) Transfers(id int64, limit int) ([]TransferRow, error) {
	var out []TransferRow
	err := d.withRecordKey(func(k []byte) error {
		q := `SELECT id, started, ended, up, server, bytes, files, result, nonce, box FROM transfers`
		var args []any
		if id > 0 {
			q += ` WHERE id = ?`
			args = append(args, id)
		}
		q += ` ORDER BY ended DESC, id DESC`
		if limit > 0 {
			q += ` LIMIT ?`
			args = append(args, limit)
		}
		rows, err := d.sql.Query(q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r TransferRow
			var nonce, box []byte
			if err := rows.Scan(&r.ID, &r.Started, &r.Ended, &r.Up, &r.Server, &r.Bytes, &r.Files, &r.Result, &nonce, &box); err != nil {
				return err
			}
			plain, err := secure.Open(k, nonce, box, transferAAD(r))
			if err != nil {
				r.Unreadable = true
			} else {
				r.Box = plain
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// PruneTransfers deletes history older than before (Unix ms): your choice in Settings › Files &
// transfers. ClearTransfers deletes all of it, when you ask.
func (d *DB) PruneTransfers(before int64) (int64, error) {
	r, err := d.sql.Exec(`DELETE FROM transfers WHERE ended < ?`, before)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// ClearTransfers deletes the whole transfer history (Clear history, after a yes).
func (d *DB) ClearTransfers() error {
	_, err := d.sql.Exec(`DELETE FROM transfers`)
	return err
}
