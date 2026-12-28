package vpn

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestWithLogin(t *testing.T) {
	s := settingsMap{
		"connection": {"id": dbus.MakeVariant("corp"), "uuid": dbus.MakeVariant("u-1")},
		"vpn": {"service-type": dbus.MakeVariant(openvpnService),
			"data": dbus.MakeVariant(map[string]string{"remote": "vpn.example.com", "username": "old", "password-flags": "0"})},
		"ipv4": {"addresses": dbus.MakeVariant([][]uint32{}), "address-data": dbus.MakeVariant([]map[string]dbus.Variant{}),
			"method": dbus.MakeVariant("auto")},
	}
	out := withLogin(s, "alice")
	svc, d := vpnData(out)
	if svc != openvpnService || d["username"] != "alice" || d["password-flags"] != "2" || d["remote"] != "vpn.example.com" {
		t.Fatalf("%s %v", svc, d)
	}
	if _, ok := out["ipv4"]["addresses"]; ok {
		t.Fatal("deprecated addresses kept")
	}
	if _, d := vpnData(s); d["username"] != "old" {
		t.Fatal("the original settings were changed")
	}
	if _, ok := s["ipv4"]["addresses"]; !ok {
		t.Fatal("the original ipv4 settings were changed")
	}
}

func TestAgentAnswersOnlyItsProfile(t *testing.T) {
	a := &agent{uuid: "u-1", password: "vpn pw"}
	conn := settingsMap{"connection": {"uuid": dbus.MakeVariant("u-1")}}
	got, derr := a.GetSecrets(conn, "/x", "vpn", nil, 0)
	if derr != nil || got["vpn"]["secrets"].Value().(map[string]string)["password"] != "vpn pw" {
		t.Fatalf("%v %v", got, derr)
	}
	if _, derr := a.GetSecrets(settingsMap{"connection": {"uuid": dbus.MakeVariant("other")}}, "/x", "vpn", nil, 0); derr == nil {
		t.Fatal("answered for another profile")
	}
	a.wipe()
	if a.password != "" {
		t.Fatal("password kept")
	}
}

func systemBus(t *testing.T) {
	c, err := dbus.ConnectSystemBus()
	if err != nil {
		t.Skip("no system bus:", err)
	}
	defer c.Close()
	v, err := c.Object(nmDest, nmPath).GetProperty(nmIface + ".Version")
	if err != nil {
		t.Skip("NetworkManager not running:", err)
	}
	t.Logf("NetworkManager %v", v.Value())
}

// Read-only checks against the real NetworkManager: nothing is started or changed.
func TestNetworkManagerReadOnly(t *testing.T) {
	systemBus(t)
	var ve *Error
	if _, _, _, err := FindNM("rc-test-no-such-profile"); !errors.As(err, &ve) {
		t.Fatalf("missing profile: %v", err)
	}
	_, err := (&NM{}).Status(context.Background(), Profile{NMUUID: "00000000-0000-4000-8000-000000000000"})
	if !errors.As(err, &ve) || !strings.Contains(err.Error(), "isn't in NetworkManager") {
		t.Fatalf("status of a missing profile: %v", err)
	}
}

// The secret agent can be offered to NetworkManager without sudo (and is taken back at once).
func TestAgentRegisters(t *testing.T) {
	systemBus(t)
	c, err := dbus.ConnectSystemBus()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Export(&agent{uuid: "none"}, nmAgentPath, nmAgentIface); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("org.srtstudio.test.p%d", os.Getpid())
	if err := c.Object(nmDest, nmAgentMgrPath).Call(nmAgentMgr+".RegisterWithCapabilities", 0, id, uint32(1)).Err; err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := c.Object(nmDest, nmAgentMgrPath).Call(nmAgentMgr+".Unregister", 0).Err; err != nil {
		t.Fatalf("unregister: %v", err)
	}
}
