//go:build !windows

package vpn

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"

	"srtstudio/internal/private"
)

func openVPNDriver() Driver { return &NM{} }

func importOpenVPN(file string) (Imported, error) {
	uuid, name, err := importNM(file)
	return Imported{UUID: uuid, Name: name}, err
}

// Prepare makes a profile ready on this computer: one that came with a back-up from another
// computer (its Config, and no NetworkManager connection here: none yet, or the other computer's)
// is added to NetworkManager from a private copy, removed again at once. So is one whose connection
// was deleted in NetworkManager. changed says p.NMUUID is new and should be saved.
func Prepare(p *Profile) (changed bool, err error) {
	if p.Kind != OpenVPN || p.Config == "" {
		return false, nil
	}
	if p.NMUUID != "" {
		if known, err := nmHas(p.NMUUID); known || err != nil {
			return false, nil // known here, or NetworkManager can't say: Up tells why
		}
	}
	if RunDir == "" {
		return false, errors.New("vpn: RunDir is not set")
	}
	if err := private.Dir(RunDir); err != nil {
		return false, err
	}
	dir, err := os.MkdirTemp(RunDir, "import-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	f := filepath.Join(dir, safeFileName(p.Name)+".ovpn") // NetworkManager names the profile after the file
	if err := os.WriteFile(f, []byte(p.Config), 0o600); err != nil {
		return false, err
	}
	uuid, _, err := nmImport(f)
	if err != nil {
		return false, err
	}
	p.NMUUID = uuid
	return true, nil
}

// nmImport and nmHas are NetworkManager's import and lookup; a test replaces them.
var (
	nmImport = importNM
	nmHas    = func(uuid string) (bool, error) {
		c, err := connect()
		if err != nil {
			return false, err
		}
		defer c.Close()
		_, err = findConn(c, uuid)
		var de dbus.Error
		if errors.As(err, &de) && (strings.HasSuffix(de.Name, ".InvalidConnection") || strings.HasSuffix(de.Name, ".UnknownConnection")) {
			return false, nil
		}
		return err == nil, err
	}
)

func safeFileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || r == 0 {
			return '-'
		}
		return r
	}, s)
	if s == "" || s == "." || s == ".." {
		s = "vpn"
	}
	return s
}
