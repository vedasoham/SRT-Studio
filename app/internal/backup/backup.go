// Package backup writes and reads the encrypted back-up file (requirement U6): what a new computer
// needs from this one, locked with a back-up password of its own.
//
// The file is three lines and then the sealed body:
//
//	RCBACKUP 1
//	{"made":…,"kdf":{"t":3,"m":65536,"p":4},"salt":"…"}
//	<the nonce, base64>
//	<AES-256-GCM over the gzipped JSON payload; the first two lines are its associated data>
//
// The key is Argon2id over the password and the salt. A wrong password and a changed byte look the
// same: the body doesn't open.
package backup

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"srtstudio/internal/secure"
)

const magic = "RCBACKUP 1"

// MaxSize is the biggest back-up file read back.
const MaxSize = 512 << 20

// Entry is one vault entry, opened.
type Entry struct {
	Kind  string          `json:"kind"`
	ID    string          `json:"id"`
	Value json.RawMessage `json:"value"`
}

// Session is one usage record.
type Session struct {
	Server  string `json:"server"`
	Started int64  `json:"started"`
	Ended   int64  `json:"ended"`
	Used    int64  `json:"used"`
	Reason  string `json:"reason"`
}

// Payload is what a back-up holds.
type Payload struct {
	Made       int64     `json:"made"` // Unix ms
	Entries    []Entry   `json:"entries"`
	Usage      []Session `json:"usage"`
	KnownHosts []string  `json:"knownHosts"` // the app's own known_hosts lines
}

type header struct {
	Made int64         `json:"made"`
	KDF  secure.Params `json:"kdf"`
	Salt []byte        `json:"salt"`
}

// ErrNotBackup: the file isn't a SRT Studio back-up.
var ErrNotBackup = errors.New("this file isn't a SRT Studio back-up")

// ErrWrongPassword: the password is wrong, or the file was changed.
var ErrWrongPassword = errors.New("the back-up doesn't open with that password (or the file was changed)")

// Write seals p with password into w. params are the Argon2id settings (secure.Strong in the app).
func Write(w io.Writer, password string, p *Payload, params secure.Params) error {
	if p.Made == 0 {
		p.Made = time.Now().UnixMilli()
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	var zb bytes.Buffer
	zw := gzip.NewWriter(&zb)
	if _, err := zw.Write(body); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	secure.Wipe(body)
	h := header{Made: p.Made, KDF: params, Salt: secure.Random(16)}
	hj, err := json.Marshal(h)
	if err != nil {
		return err
	}
	ad := []byte(magic + "\n" + string(hj) + "\n")
	key := params.Hash([]byte(password), h.Salt)
	defer secure.Wipe(key)
	nonce, ct := secure.Seal(key, zb.Bytes(), ad)
	secure.Wipe(zb.Bytes())
	if _, err := w.Write(ad); err != nil {
		return err
	}
	if _, err := io.WriteString(w, base64.StdEncoding.EncodeToString(nonce)+"\n"); err != nil {
		return err
	}
	_, err = w.Write(ct)
	return err
}

// Made reads when a back-up was made, without the password.
func Made(r io.Reader) (time.Time, error) {
	_, h, _, err := parse(bufio.NewReader(r), false)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(h.Made), nil
}

func parse(br *bufio.Reader, body bool) (ad []byte, h header, rest []byte, err error) {
	line := func() (string, error) {
		s, err := br.ReadString('\n')
		if err != nil || len(s) > 4096 {
			return "", ErrNotBackup
		}
		return s, nil
	}
	m, err := line()
	if err != nil || m != magic+"\n" {
		return nil, h, nil, ErrNotBackup
	}
	hl, err := line()
	if err != nil {
		return nil, h, nil, err
	}
	if json.Unmarshal([]byte(hl), &h) != nil || len(h.Salt) < 16 || h.KDF.Time == 0 || h.KDF.Memory == 0 || h.KDF.Threads == 0 {
		return nil, h, nil, ErrNotBackup
	}
	if h.KDF.Time > 10 || h.KDF.Memory > 1<<20 { // refuse settings that would take the computer down
		return nil, h, nil, fmt.Errorf("%w: its key settings are out of range", ErrNotBackup)
	}
	if !body {
		return nil, h, nil, nil
	}
	nl, err := line()
	if err != nil {
		return nil, h, nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace([]byte(nl))))
	if err != nil {
		return nil, h, nil, ErrNotBackup
	}
	ct, err := io.ReadAll(io.LimitReader(br, MaxSize+1))
	if err != nil {
		return nil, h, nil, err
	}
	if len(ct) > MaxSize {
		return nil, h, nil, fmt.Errorf("%w: it is bigger than %d MB", ErrNotBackup, MaxSize>>20)
	}
	return []byte(m + hl), h, append(nonce, ct...), nil
}

// Read opens a back-up with its password.
func Read(r io.Reader, password string) (*Payload, error) {
	ad, h, rest, err := parse(bufio.NewReader(r), true)
	if err != nil {
		return nil, err
	}
	key := h.KDF.Hash([]byte(password), h.Salt)
	defer secure.Wipe(key)
	if len(rest) < secure.NonceSize {
		return nil, ErrNotBackup
	}
	pt, err := secure.Open(key, rest[:secure.NonceSize], rest[secure.NonceSize:], ad)
	if err != nil {
		return nil, ErrWrongPassword
	}
	defer secure.Wipe(pt)
	zr, err := gzip.NewReader(bytes.NewReader(pt))
	if err != nil {
		return nil, ErrNotBackup
	}
	body, err := io.ReadAll(io.LimitReader(zr, 4*MaxSize))
	if err != nil {
		return nil, ErrNotBackup
	}
	defer secure.Wipe(body)
	var p Payload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, ErrNotBackup
	}
	return &p, nil
}
