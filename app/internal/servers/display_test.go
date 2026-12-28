package servers

import (
	"errors"
	"testing"
)

func TestDisplayCheck(t *testing.T) {
	base := func(d *Display) Server {
		return Server{Name: "lab", Host: "10.0.0.5", User: "ana", Display: d,
			Forwards: []Forward{{ID: "f", Local: 8888, Host: "localhost", Port: 8888}}}
	}
	s := base(&Display{Kind: DisplayRDP, Local: 13389})
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if s.Display.Host != "localhost" || s.Display.Target() != "localhost:3389" {
		t.Errorf("defaults: %+v", s.Display)
	}
	v := Display{Kind: DisplayVNC, Host: "PC-1.Lab", Local: 15900}
	if err := v.Check(); err != nil || v.Target() != "pc-1.lab:5900" || v.KindLabel() != "VNC" {
		t.Errorf("vnc: %+v %v", v, err)
	}
	bad := map[string]*Display{
		"kind":   {Kind: "spice", Local: 13389},
		"dport":  {Kind: DisplayRDP, Port: 70000, Local: 13389},
		"dlocal": {Kind: DisplayRDP, Local: 80},
		"dhost":  {Kind: DisplayRDP, Host: "bad host", Local: 13389},
	}
	for field, d := range bad {
		s := base(d)
		var fe *FieldError
		if err := s.Check(); !errors.As(err, &fe) || fe.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	for _, u := range []string{"a\nb", `a"b`, "-oProxy", "/p:x", "a:b"} {
		d := Display{Kind: DisplayRDP, User: u, Local: 13389}
		if err := d.Check(); err == nil {
			t.Errorf("user %q accepted", u)
		}
	}
	d := Display{Kind: DisplayRDP, User: `LAB\ana`, Local: 13389}
	if err := d.Check(); err != nil {
		t.Errorf("domain user refused: %v", err)
	}
	s = base(&Display{Kind: DisplayRDP, Local: 8888})
	var fe *FieldError
	if err := s.Check(); !errors.As(err, &fe) || fe.Field != "dlocal" {
		t.Errorf("clash with a forward: %v", err)
	}
}
