package sshx

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// ChangedKey is the error under a host key step that failed because the server shows a different
// key than known_hosts has for it. It carries both, so they can be compared and the new one trusted.
type ChangedKey struct {
	Host    string // as known_hosts names it: host or [host]:port
	OldType string
	OldFP   string
	NewType string
	NewFP   string
	NewKey  string // authorized_keys format
	Err     error
}

func (e *ChangedKey) Error() string { return "host key changed: " + e.Err.Error() }
func (e *ChangedKey) Unwrap() error { return e.Err }

// KnownKey is a key known_hosts has for a host.
type KnownKey struct {
	Type string `json:"type"`
	FP   string `json:"fp"`
	Line int    `json:"line"`
}

// KnownKeys lists the keys known_hosts has for host:port. None is not an error.
func KnownKeys(path, host string, port int) ([]KnownKey, error) {
	if path == "" {
		path = DefaultKnownHosts()
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	cb, err := knownhosts.New(path)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(host, strconv.Itoa(portOr22(port)))
	var ke *knownhosts.KeyError
	if err := cb(addr, &net.TCPAddr{IP: net.IPv4zero}, probeKey); !errors.As(err, &ke) {
		return nil, nil
	}
	var out []KnownKey
	for _, w := range ke.Want {
		out = append(out, KnownKey{Type: w.Key.Type(), FP: ssh.FingerprintSHA256(w.Key), Line: w.Line})
	}
	return out, nil
}

// ReplaceHostKey trusts a server's new host key: every line of known_hosts for host:port whose key
// has oldFP is removed, and the new key is added (hashed). Other lines stay exactly as they were.
// It refuses when the file has no line with oldFP for that host any more (changed meanwhile).
func ReplaceHostKey(path, host string, port int, oldFP, newKey string) error {
	if path == "" {
		path = DefaultKnownHosts()
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(newKey))
	if err != nil {
		return fmt.Errorf("the new key can't be read: %w", err)
	}
	known, err := KnownKeys(path, host, port)
	if err != nil {
		return err
	}
	drop := map[int]bool{}
	for _, k := range known {
		if k.FP == oldFP {
			drop[k.Line] = true
		}
	}
	if len(drop) == 0 {
		return errors.New("known_hosts no longer has the old key for this server")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		if !drop[n] {
			out.Write(sc.Bytes())
			out.WriteByte('\n')
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	addr := knownhosts.Normalize(net.JoinHostPort(host, strconv.Itoa(portOr22(port))))
	out.WriteString(knownhosts.HashHostname(addr) + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + "\n")
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".known_hosts-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(out.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(fi.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
