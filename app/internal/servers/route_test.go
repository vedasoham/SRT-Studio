package servers

import (
	"errors"
	"testing"
)

func TestRouteKindAndDialHost(t *testing.T) {
	s := Server{Name: "a", Host: "db.office.example", User: "u", IP: " 10.0.0.5 ", VPN: "v1", VPNUser: "ann", AskRoute: true, VPNIP: "172.16.0.5"}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if s.RouteKind() != RouteAsk || s.IP != "10.0.0.5" {
		t.Fatal(s.RouteKind(), s.IP)
	}
	if s.DialHost(false) != "10.0.0.5" || s.DialHost(true) != "172.16.0.5" {
		t.Fatal(s.DialHost(false), s.DialHost(true))
	}
	s.VPNIP = ""
	if s.DialHost(true) != "10.0.0.5" {
		t.Fatal("without a VPN IP, the IP is used both ways")
	}
	s.AskRoute = false
	if s.RouteKind() != RouteVPN {
		t.Fatal(s.RouteKind())
	}
	// no VPN: the ask and the VPN IP go
	s = Server{Name: "b", Host: "db.office.example", User: "u", AskRoute: true, VPNIP: "172.16.0.5"}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if s.RouteKind() != RouteDirect || s.AskRoute || s.VPNIP != "" || s.DialHost(false) != "db.office.example" {
		t.Fatalf("%+v", s)
	}
}

func TestRouteIPChecks(t *testing.T) {
	for _, c := range []struct {
		s     Server
		field string
	}{
		{Server{Host: "db.example", User: "u", IP: "10.0.0"}, "ip"},
		{Server{Host: "db.example", User: "u", IP: "db2.example"}, "ip"},
		{Server{Host: "10.0.0.5", User: "u", IP: "10.0.0.6"}, "ip"},
		{Server{Host: "db.example", User: "u", VPN: "v", VPNIP: "nope"}, "vpnIp"},
	} {
		err := c.s.Check()
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != c.field {
			t.Errorf("%+v: %v", c.s, err)
		}
	}
	s := Server{Host: "db.example", User: "u", IP: "[fd00::5]"}
	if err := s.Check(); err != nil || s.IP != "fd00::5" {
		t.Fatal(err, s.IP)
	}
	s = Server{Host: "10.0.0.5", User: "u", VPN: "v", VPNIP: "172.16.0.5"} // an IP host may still have another IP through the VPN
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestFreeVPNName(t *testing.T) {
	b := testBook(t)
	if n := b.FreeVPNName(" corp "); n != "corp" {
		t.Fatalf("free: %q", n)
	}
	for _, n := range []string{"corp", "Corp (2)"} {
		if _, err := b.SaveVPN("", VPNProfile{Name: n, Kind: VPNOpenVPN, NMUUID: "u-" + n}); err != nil {
			t.Fatal(err)
		}
	}
	if n := b.FreeVPNName("CORP"); n != "CORP (3)" {
		t.Fatalf("taken: %q", n)
	}
}
