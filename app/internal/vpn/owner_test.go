package vpn

import (
	"strings"
	"testing"
)

func TestServiceProblem(t *testing.T) {
	const own = `C:\Program Files\OpenVPN\bin\openvpn.exe`
	for _, c := range []struct {
		bin, exe string
		there    bool
		want     string // "" is no problem
	}{
		{`"C:\Program Files\OpenVPN\bin\openvpnserv.exe"`, own, true, ""},
		{`C:\Program Files\OpenVPN\bin\openvpnserv.exe -service`, own, true, ""},
		{`"c:\program files\openvpn\BIN\openvpnserv.exe"`, own, true, ""},
		{"", "", false, ""}, // not installed: starting says so
		{`"C:\Program Files (x86)\Sophos\Connect\openvpnserv.exe"`, "", false, "belongs to Sophos Connect"},
		{`"C:\Program Files (x86)\Sophos\Connect\openvpnserv.exe"`, own, true, "belongs to Sophos Connect"},
		{`"D:\Tools\VPN\openvpnserv.exe"`, "", false, `(in D:\Tools\VPN) has no openvpn.exe`},
		{`"C:\Program Files\OpenVPN\bin\openvpnserv.exe"`, own, false, "has no openvpn.exe"},
		{`"D:\Tools\VPN\openvpnserv.exe"`, own, true, `runs from D:\Tools\VPN, but OpenVPN is in C:\Program Files\OpenVPN\bin`},
	} {
		e := serviceProblem(c.bin, c.exe, c.there)
		switch {
		case c.want == "" && e != nil:
			t.Errorf("%q: %s", c.bin, e.Msg)
		case c.want != "" && (e == nil || !strings.Contains(e.Msg, c.want)):
			t.Errorf("%q: got %v, want %q", c.bin, e, c.want)
		case e != nil && e.Hint == "":
			t.Errorf("%q: no hint", c.bin)
		}
	}
	if e := serviceProblem(`"C:\Program Files (x86)\Sophos\Connect\openvpnserv.exe"`, "", false); !strings.Contains(e.Hint, "Connect with Sophos Connect") {
		t.Error(e.Hint)
	}
}
