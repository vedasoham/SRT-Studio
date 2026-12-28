package vpn

import (
	"bufio"
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeOpenVPN plays openvpn's side of the management interface: script gets each command and
// answers with lines.
func fakeOpenVPN(t *testing.T, script func(cmd string) []string) (addr string, got chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 100)
	serve := func(c net.Conn) {
		defer c.Close()
		r := bufio.NewReader(c)
		c.Write([]byte("ENTER PASSWORD:"))
		pw, _ := r.ReadString('\n')
		if strings.TrimSpace(pw) != "s3cret" {
			c.Write([]byte("ERROR: bad password\r\n"))
			return
		}
		c.Write([]byte("SUCCESS: password is correct\r\n>INFO:OpenVPN Management Interface Version 5\r\n"))
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			got <- line
			for _, out := range script(line) {
				if out == "CLOSE" {
					return
				}
				c.Write([]byte(out + "\r\n"))
			}
		}
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return ln.Addr().String(), got
}

func TestMgmtGivesTheLoginAndFollowsTheState(t *testing.T) {
	addr, got := fakeOpenVPN(t, func(cmd string) []string {
		switch {
		case cmd == "hold release":
			return []string{"SUCCESS: hold release succeeded", ">STATE:1,WAIT,,,", ">PASSWORD:Need 'Auth' username/password"}
		case strings.HasPrefix(cmd, "password"):
			return []string{"SUCCESS: 'Auth' password entered", ">LOG:1,I,Initialization Sequence Completed", ">STATE:2,CONNECTED,SUCCESS,10.8.0.2,1.2.3.4"}
		case cmd == "signal SIGTERM":
			return []string{">STATE:3,EXITING,SIGTERM,,", "CLOSE"}
		}
		return []string{"SUCCESS: ok"}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := dialMgmt(ctx, addr, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.up(ctx, Login{User: `ann "a"`, Password: `p\w`}, nil); err != nil {
		t.Fatal(err)
	}
	if m.State() != "CONNECTED" || !strings.Contains(m.Logs(), "Initialization Sequence Completed") {
		t.Fatal(m.State(), m.Logs())
	}
	var cmds []string
	for len(got) > 0 {
		cmds = append(cmds, <-got)
	}
	want := `log on|state on|hold release|username "Auth" "ann \"a\""|password "Auth" "p\\w"`
	if strings.Join(cmds, "|") != want {
		t.Fatalf("commands:\n%s\nwant\n%s", strings.Join(cmds, "|"), want)
	}
	m.stop()
	select {
	case <-m.done:
	default:
		t.Fatal("still running")
	}
}

func TestMgmtAsksForCodes(t *testing.T) {
	asked := []string{}
	ask := func(p string, secret bool) (string, error) { asked = append(asked, p); return "123456", nil }
	// a static challenge, then a dynamic one (CRV1)
	n := 0
	addr, got := fakeOpenVPN(t, func(cmd string) []string {
		switch {
		case cmd == "hold release":
			return []string{">PASSWORD:Need 'Auth' username/password SC:1,Enter your PIN"}
		case strings.HasPrefix(cmd, "password"):
			n++
			if n == 1 {
				return []string{">PASSWORD:Verification Failed: 'Auth' ['CRV1:R,E:sid42:" + base64.StdEncoding.EncodeToString([]byte("ann")) + ":Enter the code from the app']",
					">PASSWORD:Need 'Auth' username/password"}
			}
			return []string{">STATE:2,CONNECTED,SUCCESS,10.8.0.2,1.2.3.4"}
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := dialMgmt(ctx, addr, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.up(ctx, Login{User: "ann", Password: "pw"}, ask); err != nil {
		t.Fatal(err)
	}
	var pws []string
	for len(got) > 0 {
		if c := <-got; strings.HasPrefix(c, "password") {
			pws = append(pws, c)
		}
	}
	sc := "SCRV1:" + base64.StdEncoding.EncodeToString([]byte("pw")) + ":" + base64.StdEncoding.EncodeToString([]byte("123456"))
	if len(pws) != 2 || pws[0] != `password "Auth" "`+sc+`"` || pws[1] != `password "Auth" "CRV1::sid42::123456"` {
		t.Fatal(pws)
	}
	if strings.Join(asked, "|") != "Enter your PIN|Enter the code from the app" {
		t.Fatal(asked)
	}
}

func TestMgmtWrongLogin(t *testing.T) {
	addr, _ := fakeOpenVPN(t, func(cmd string) []string {
		switch {
		case cmd == "hold release":
			return []string{">PASSWORD:Need 'Auth' username/password"}
		case strings.HasPrefix(cmd, "password"):
			return []string{">PASSWORD:Verification Failed: 'Auth'"}
		case cmd == "signal SIGTERM":
			return []string{">LOG:1,I,SIGTERM received, process exiting", "CLOSE"}
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := dialMgmt(ctx, addr, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.up(ctx, Login{User: "ann", Password: "no"}, nil); err != errWrongLogin {
		t.Fatal(err)
	}
	// stop doesn't wait out its limit: it reads until openvpn closes the connection
	start := time.Now()
	m.stop()
	if took := time.Since(start); took > 2*time.Second {
		t.Fatal("stop took", took)
	}
	if !strings.Contains(m.Logs(), "process exiting") {
		t.Fatalf("logs %q", m.Logs())
	}
	if _, err := dialMgmt(ctx, addr, "wrong"); err == nil {
		t.Fatal("a second client got in")
	}
}

func TestMgmtGivesUpWhenItNeverConnects(t *testing.T) {
	old := UpLimit
	UpLimit = 400 * time.Millisecond
	t.Cleanup(func() { UpLimit = old })
	addr, _ := fakeOpenVPN(t, func(cmd string) []string {
		switch {
		case cmd == "hold release":
			return []string{">PASSWORD:Need 'Auth' username/password SC:1,Enter code"}
		case strings.HasPrefix(cmd, "password"):
			return []string{">STATE:1,WAIT,,,", ">LOG:1,I,TCP: connect to [AF_INET]192.0.2.1:8443 failed"} // and nothing more
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m, err := dialMgmt(ctx, addr, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	// the person takes longer than the limit to answer: that time doesn't count
	ask := func(string, bool) (string, error) { time.Sleep(700 * time.Millisecond); return "123456", nil }
	start := time.Now()
	err = m.up(ctx, Login{User: "ann", Password: "pw"}, ask)
	if err != errSlow {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 1100*time.Millisecond || took > 5*time.Second {
		t.Fatal("gave up after", took)
	}
	if !strings.Contains(m.Logs(), "connect to [AF_INET]192.0.2.1:8443 failed") {
		t.Fatalf("logs %q", m.Logs())
	}
	m.conn.Close()

	// a cancel still ends it at once, with the cancel's error
	m, err = dialMgmt(ctx, addr, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	UpLimit = time.Minute
	cctx, ccancel := context.WithCancel(ctx)
	time.AfterFunc(200*time.Millisecond, ccancel)
	if err := m.up(cctx, Login{User: "ann", Password: "pw"}, func(string, bool) (string, error) { return "1", nil }); err != context.Canceled {
		t.Fatal(err)
	}
	m.conn.Close()
}

func TestMgmtQuestionEndsWithTheContext(t *testing.T) {
	crv := ">PASSWORD:Verification Failed: 'Auth' ['CRV1:R,E:sid42:" + base64.StdEncoding.EncodeToString([]byte("ann")) + ":Enter the code']"
	for name, c := range map[string][2]string{
		"static code":  {">PASSWORD:Need 'Auth' username/password SC:1,Enter code", ""},
		"dynamic code": {">PASSWORD:Need 'Auth' username/password", crv},
		"passphrase":   {">PASSWORD:Need 'Private Key' password", ""},
	} {
		t.Run(name, func(t *testing.T) {
			addr, _ := fakeOpenVPN(t, func(cmd string) []string {
				switch {
				case cmd == "hold release":
					return []string{c[0]}
				case strings.HasPrefix(cmd, "password") && c[1] != "":
					return []string{c[1]}
				}
				return nil
			})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			m, err := dialMgmt(ctx, addr, "s3cret")
			if err != nil {
				t.Fatal(err)
			}
			defer m.conn.Close()
			// nobody answers until the test ends
			done := make(chan struct{})
			defer close(done)
			asked := make(chan struct{}, 1)
			ask := func(string, bool) (string, error) { asked <- struct{}{}; <-done; return "1", nil }
			cctx, ccancel := context.WithCancel(ctx)
			errs := make(chan error, 1)
			go func() { errs <- m.up(cctx, Login{User: "ann", Password: "pw"}, ask) }()
			<-asked
			ccancel()
			select {
			case err := <-errs:
				if err != context.Canceled {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("the question didn't end with the context")
			}
		})
	}
}
