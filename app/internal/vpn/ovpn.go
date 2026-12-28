package vpn

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
)

// "route remote_host 255.255.255.255 net_gateway" (written by Sophos and similar servers) keeps the
// VPN server's own address off the tunnel. OpenVPN accepts it but NetworkManager's importer refuses
// the whole file; NetworkManager already routes the server outside the tunnel, so the line can go.
var unsupportedRe = regexp.MustCompile(`^\s*route\s+remote_host(\s|$)`)

// cleanOVPN returns the file without lines NetworkManager can't import, and how many it dropped.
// Lines inside inline blocks (<ca>, <key>, ...) are never touched.
func cleanOVPN(data []byte) ([]byte, int) {
	lines := bytes.SplitAfter(data, []byte("\n"))
	out := make([]byte, 0, len(data))
	dropped, inBlock := 0, false
	for _, l := range lines {
		t := bytes.TrimSpace(l)
		switch {
		case inBlock:
			if bytes.HasPrefix(t, []byte("</")) {
				inBlock = false
			}
		case bytes.HasPrefix(t, []byte("<")) && !bytes.HasPrefix(t, []byte("</")):
			inBlock = true
		case unsupportedRe.Match(t):
			dropped++
			continue
		}
		out = append(out, l...)
	}
	return out, dropped
}

// importable gives a file nmcli can import: the original, or a private cleaned copy with the same
// name (NetworkManager names the profile after it). done removes the copy; the file holds keys.
func importable(file string) (path string, done func(), err error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", nil, err
	}
	clean, n := cleanOVPN(data)
	if n == 0 {
		return file, func() {}, nil
	}
	dir, err := os.MkdirTemp("", "rc-ovpn-")
	if err != nil {
		return "", nil, err
	}
	done = func() { os.RemoveAll(dir) }
	path = filepath.Join(dir, filepath.Base(file))
	if err := os.WriteFile(path, clean, 0o600); err != nil {
		done()
		return "", nil, err
	}
	return path, done, nil
}
