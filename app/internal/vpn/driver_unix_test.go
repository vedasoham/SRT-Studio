//go:build !windows

package vpn

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareImportsWhenNetworkManagerDoesntKnowIt(t *testing.T) {
	RunDir = filepath.Join(t.TempDir(), "vpn")
	oldImport, oldHas := nmImport, nmHas
	t.Cleanup(func() { nmImport, nmHas = oldImport, oldHas })
	imported := 0
	nmImport = func(file string) (string, string, error) {
		b, err := os.ReadFile(file)
		if err != nil || string(b) != "client\n" || filepath.Base(file) != "work.ovpn" {
			t.Fatalf("imported %q %q %v", file, b, err)
		}
		imported++
		return "new-uuid", "work", nil
	}
	known := map[string]bool{"here-uuid": true}
	var hasErr error
	nmHas = func(uuid string) (bool, error) { return known[uuid], hasErr }

	for _, c := range []struct {
		name    string
		p       Profile
		changed bool
		uuid    string
	}{
		{"new here", Profile{Name: "work", Kind: OpenVPN, Config: "client\n"}, true, "new-uuid"},
		{"from another computer", Profile{Name: "work", Kind: OpenVPN, NMUUID: "other-uuid", Config: "client\n"}, true, "new-uuid"},
		{"known here", Profile{Name: "work", Kind: OpenVPN, NMUUID: "here-uuid", Config: "client\n"}, false, "here-uuid"},
		{"no file kept", Profile{Name: "work", Kind: OpenVPN, NMUUID: "other-uuid"}, false, "other-uuid"},
	} {
		imported = 0
		p := c.p
		changed, err := Prepare(&p)
		if err != nil || changed != c.changed || p.NMUUID != c.uuid || imported != map[bool]int{true: 1}[c.changed] {
			t.Fatalf("%s: changed %v, uuid %q, imported %d, err %v", c.name, changed, p.NMUUID, imported, err)
		}
	}

	// NetworkManager can't say: nothing is imported, Up reports it
	hasErr = errors.New("no system bus")
	p := Profile{Name: "work", Kind: OpenVPN, NMUUID: "other-uuid", Config: "client\n"}
	if changed, err := Prepare(&p); changed || err != nil || imported != 0 {
		t.Fatal(changed, err, imported)
	}
	if es, _ := os.ReadDir(RunDir); len(es) != 0 {
		t.Fatal("a copy was left:", es[0].Name())
	}
}
