package prefs

import (
	"path/filepath"
	"testing"

	"srtstudio/internal/keyring"
	"srtstudio/internal/secure"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

type sealer struct {
	kr  *keyring.Memory
	key []byte
	st  store.SealState
}

func (s *sealer) SealKey() []byte                    { return s.key }
func (s *sealer) LoadSeal() (store.SealState, error) { return s.st, nil }
func (s *sealer) SaveSeal(st store.SealState) error  { s.st = st; return nil }

func openVault(t *testing.T) *vault.Vault {
	db, err := store.Open(filepath.Join(t.TempDir(), "rc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetSealer(&sealer{key: secure.Random(32)})
	return vault.New(db, secure.Random(32))
}

func TestDefaultsSaveLoad(t *testing.T) {
	v := openVault(t)
	p, err := Load(v)
	if err != nil || p != Defaults() {
		t.Fatalf("defaults: %+v %v", p, err)
	}
	p.LockMinutes, p.Theme, p.DockSide, p.DockSize, p.StopVPN, p.LockOnSleep = 30, "dark", "right", 400, true, false
	if _, err := Save(v, p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(v)
	if err != nil || got != p {
		t.Fatalf("round trip: %+v %v", got, err)
	}
}

func TestClean(t *testing.T) {
	cases := []struct{ in, want int }{{0, 5}, {1, 5}, {7, 10}, {12, 15}, {16, 30}, {600, 30}}
	for _, c := range cases {
		p := Defaults()
		p.LockMinutes = c.in
		p.Clean()
		if p.LockMinutes != c.want {
			t.Errorf("lock %d: got %d, want %d", c.in, p.LockMinutes, c.want)
		}
	}
	p := Prefs{Theme: "neon", FontSize: 99, Scrollback: 5, Cursor: "x", DockSide: "middle", DockSize: 5000, DockTab: "?"}
	p.Clean()
	d := Defaults()
	if p.Theme != d.Theme || p.FontSize != 24 || p.Scrollback != 1000 || p.Cursor != d.Cursor ||
		p.DockSide != d.DockSide || p.DockSize != 900 || p.DockTab != d.DockTab || p.LockMinutes != 5 {
		t.Fatalf("clean: %+v", p)
	}
}

// Settings saved by milestone 2 have no transfer keys: they must mean the safe defaults.
func TestOldSettingsGetSafeTransferDefaults(t *testing.T) {
	v := openVault(t)
	type m2 struct {
		LockMinutes int    `json:"lockMinutes"`
		Theme       string `json:"theme"`
	}
	if _, err := v.Put(Kind, id, m2{LockMinutes: 10, Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	p, err := Load(v)
	if err != nil {
		t.Fatal(err)
	}
	if p.XferNoVerify || p.XferNoPack || p.XferPauseAway || p.XferAtATime != 1 || p.XferHistoryDays != 90 ||
		p.XferExists != "ask" || p.KeepOpen != 10 || p.LockMinutes != 10 || p.Theme != "dark" {
		t.Fatalf("%+v", p)
	}
	p.KeepOpen, p.XferHistoryDays, p.XferAtATime, p.XferLimit, p.XferExists = 7, 12, 9, 5000, "overwrite-all"
	p.Clean()
	if p.KeepOpen != 10 || p.XferHistoryDays != 90 || p.XferAtATime != 3 || p.XferLimit != 1000 || p.XferExists != "ask" {
		t.Fatalf("clean: %+v", p)
	}
}
