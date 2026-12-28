package vpn

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fakeService plays the OpenVPN Interactive Service: it reads the start request, checks it, and
// then plays openvpn on the management port it names. refuse answers with an error instead.
func fakeService(t *testing.T, refuse string) (got chan [3]string, cfgSeen chan string) {
	return fakeServiceAsking(t, refuse, ">PASSWORD:Need 'Auth' username/password")
}

// fakeServiceAsking is fakeService with need as openvpn's question after the hold release.
func fakeServiceAsking(t *testing.T, refuse, need string) (got chan [3]string, cfgSeen chan string) {
	ownService(t)
	ServicePipe = fmt.Sprintf(`\\.\pipe\rc-test-%d\service`, time.Now().UnixNano())
	name, _ := windows.UTF16PtrFromString(ServicePipe)
	h, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX,
		windows.PIPE_TYPE_MESSAGE|windows.PIPE_READMODE_MESSAGE|windows.PIPE_WAIT, 1, 8192, 8192, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(h) })
	got, cfgSeen = make(chan [3]string, 1), make(chan string, 1)
	go func() {
		if err := windows.ConnectNamedPipe(h, nil); err != nil && err != windows.ERROR_PIPE_CONNECTED {
			return
		}
		buf := make([]byte, 8192)
		var n uint32
		if err := windows.ReadFile(h, buf, &n, nil); err != nil {
			return
		}
		u := make([]uint16, n/2)
		for i := range u {
			u[i] = uint16(buf[2*i]) | uint16(buf[2*i+1])<<8
		}
		parts := strings.SplitN(string(utf16.Decode(u)), "\x00", 4)
		got <- [3]string{parts[0], parts[1], parts[2]}
		reply := "0x00000000\n0x00001234\nProcess ID"
		if refuse != "" {
			reply = "0x20000000\nValidateOptions\n" + refuse
		}
		r := utf16.Encode([]rune(reply))
		windows.WriteFile(h, unsafe.Slice((*byte)(unsafe.Pointer(&r[0])), len(r)*2), &n, nil)
		if refuse != "" {
			return
		}
		// openvpn: read the config, then listen for the management client
		var cfg, port string
		f := strings.Fields(parts[1])
		for i := range f {
			if f[i] == "--config" {
				cfg = strings.Trim(f[i+1], `"`)
			}
			if f[i] == "--management" {
				port = f[i+2]
			}
		}
		b, _ := os.ReadFile(cfg)
		cfgSeen <- string(b)
		ln, err := net.Listen("tcp", "127.0.0.1:"+port)
		if err != nil {
			return
		}
		defer ln.Close()
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		rd := bufio.NewReader(c)
		c.Write([]byte("ENTER PASSWORD:"))
		pw, _ := rd.ReadString('\n')
		if pw != parts[2] {
			c.Write([]byte("ERROR: bad password\r\n"))
			return
		}
		c.Write([]byte("SUCCESS: password is correct\r\n"))
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				return
			}
			switch line = strings.TrimSpace(line); {
			case line == "hold release":
				c.Write([]byte(need + "\r\n"))
			case strings.HasPrefix(line, "password"):
				c.Write([]byte(">STATE:2,CONNECTED,SUCCESS,10.8.0.2,1.2.3.4\r\n"))
			case line == "signal SIGTERM":
				c.Write([]byte(">STATE:3,EXITING,SIGTERM,,\r\n"))
				return
			}
		}
	}()
	return got, cfgSeen
}

func TestServiceStartsOpenVPN(t *testing.T) {
	RunDir = filepath.Join(t.TempDir(), "vpn")
	got, cfgSeen := fakeService(t, "")
	p := Profile{Name: "work", Kind: OpenVPN, Config: "client\nremote vpn.example.com 1194\n<ca>\nCA\n</ca>\n"}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d := Service{}
	if err := d.Up(ctx, p, Login{User: "ann", Password: "pw"}, nil); err != nil {
		t.Fatal(err)
	}
	req := <-got
	if req[0] != RunDir || !strings.HasPrefix(req[1], `--config "`+RunDir) || !strings.Contains(req[1], "--management 127.0.0.1 ") ||
		!strings.HasSuffix(req[1], " stdin") || len(req[2]) != 33 {
		t.Fatalf("request %q", req)
	}
	if strings.Contains(req[1], "pw") || strings.Contains(req[1], "ann") {
		t.Fatal("the login is on the command line")
	}
	cfg := <-cfgSeen
	if !strings.HasPrefix(cfg, p.Config) || !strings.Contains(cfg, "management-signal\nremap-usr1 SIGTERM\n") {
		t.Fatalf("config %q", cfg)
	}
	if es, _ := os.ReadDir(RunDir); len(es) != 0 {
		t.Fatal("the profile file is still there:", es[0].Name())
	}
	if st, _ := d.Status(ctx, p); !st.Up || st.User != "ann" {
		t.Fatal(st)
	}
	if err := d.Down(ctx, p); err != nil {
		t.Fatal(err)
	}
	if st, _ := d.Status(ctx, p); st.Up {
		t.Fatal("still up")
	}
}

func TestServiceRefusal(t *testing.T) {
	RunDir = filepath.Join(t.TempDir(), "vpn")
	fakeService(t, "User is not authorized to start this config (not in OpenVPN Administrators)")
	err := Service{}.Up(context.Background(), Profile{Name: "w", Kind: OpenVPN, Config: "client\n"}, Login{}, nil)
	ve, ok := err.(*Error)
	if !ok || !strings.Contains(ve.Hint, `net localgroup "OpenVPN Administrators"`) {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(RunDir); len(es) != 0 {
		t.Fatal("the profile file is still there")
	}
	ServicePipe = `\\.\pipe\rc-test-none\service`
	if err := (Service{}).Up(context.Background(), Profile{Name: "w", Kind: OpenVPN, Config: "client\n"}, Login{}, nil); err == nil ||
		!strings.Contains(err.Error(), "isn't running") {
		t.Fatal(err)
	}
	if err := (Service{}).Up(context.Background(), Profile{Name: "old", Kind: OpenVPN}, Login{}, nil); err == nil ||
		!strings.Contains(err.Error(), "imported before") {
		t.Fatal(err)
	}
}

// ownService makes the service look like OpenVPN's own for this test.
func ownService(t *testing.T) {
	old := serviceInfo
	serviceInfo = func() (string, string, bool) {
		return `"C:\Program Files\OpenVPN\bin\openvpnserv.exe"`, `C:\Program Files\OpenVPN\bin\openvpn.exe`, true
	}
	t.Cleanup(func() { serviceInfo = old })
}

// silentService takes the start request and never answers, as another program's service does.
func silentService(t *testing.T) (asked chan struct{}) {
	ServicePipe = fmt.Sprintf(`\\.\pipe\rc-test-%d\service`, time.Now().UnixNano())
	name, _ := windows.UTF16PtrFromString(ServicePipe)
	h, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX,
		windows.PIPE_TYPE_MESSAGE|windows.PIPE_READMODE_MESSAGE|windows.PIPE_WAIT, 1, 8192, 8192, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	asked = make(chan struct{}, 1)
	done := make(chan struct{})
	t.Cleanup(func() { close(done); windows.CloseHandle(h) })
	go func() {
		if err := windows.ConnectNamedPipe(h, nil); err != nil && err != windows.ERROR_PIPE_CONNECTED {
			return
		}
		buf := make([]byte, 8192)
		var n uint32
		if windows.ReadFile(h, buf, &n, nil) == nil {
			asked <- struct{}{}
		}
		<-done
	}()
	return asked
}

func TestServiceOwnedByAnotherProgram(t *testing.T) {
	RunDir = filepath.Join(t.TempDir(), "vpn")
	old := serviceInfo
	t.Cleanup(func() { serviceInfo = old })
	serviceInfo = func() (string, string, bool) {
		return `"C:\Program Files (x86)\Sophos\Connect\openvpnserv.exe"`, "", false
	}
	asked := silentService(t)
	err := Service{}.Up(context.Background(), Profile{Name: "w", Kind: OpenVPN, Config: "client\n"}, Login{}, nil)
	ve, ok := err.(*Error)
	if !ok || !strings.Contains(ve.Msg, "belongs to Sophos Connect") || !strings.Contains(ve.Hint, "without a route") {
		t.Fatal(err)
	}
	select {
	case <-asked:
		t.Fatal("it still asked the other program's service")
	case <-time.After(200 * time.Millisecond):
	}
	if es, _ := os.ReadDir(RunDir); len(es) != 0 {
		t.Fatal("a profile file was left:", es[0].Name())
	}
}

func TestServiceThatNeverAnswers(t *testing.T) {
	RunDir = filepath.Join(t.TempDir(), "vpn")
	ownService(t)
	oldWait := ServiceWait
	ServiceWait = 2 * time.Second
	t.Cleanup(func() { ServiceWait = oldWait })
	p := Profile{Name: "w", Kind: OpenVPN, Config: "client\n"}

	silentService(t)
	start := time.Now()
	err := Service{}.Up(context.Background(), p, Login{}, nil)
	ve, ok := err.(*Error)
	if !ok || !strings.Contains(ve.Msg, "didn't answer within 2 seconds") {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 2*time.Second || took > 10*time.Second {
		t.Fatal("gave up after", took)
	}
	if es, _ := os.ReadDir(RunDir); len(es) != 0 {
		t.Fatal("the profile file is still there:", es[0].Name())
	}

	// Cancel ends the wait at once
	ServiceWait = time.Minute
	silentService(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	start = time.Now()
	if err := (Service{}).Up(ctx, p, Login{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatal("the cancel took", took)
	}
}

func TestServiceStartsOneOpenVPNAtATime(t *testing.T) {
	RunDir = filepath.Join(t.TempDir(), "vpn")
	fakeService(t, "") // it takes one start request only
	p := Profile{Name: "one", Kind: OpenVPN, Config: "client\n"}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- (Service{}).Up(ctx, p, Login{User: "ann", Password: "pw"}, nil) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if st, _ := (Service{}).Status(ctx, p); !st.Up {
		t.Fatal(st)
	}
	(Service{}).Down(ctx, p)
}

func TestServiceDownEndsAStart(t *testing.T) {
	RunDir = filepath.Join(t.TempDir(), "vpn")
	ownService(t)
	oldWait := ServiceWait
	ServiceWait = time.Minute
	t.Cleanup(func() { ServiceWait = oldWait })
	asked := silentService(t)
	p := Profile{Name: "slow", Kind: OpenVPN, Config: "client\n"}
	ctx := context.Background()
	errs := make(chan error, 1)
	go func() { errs <- (Service{}).Up(ctx, p, Login{User: "ann"}, nil) }()
	<-asked
	if st, _ := (Service{}).Status(ctx, p); !st.Activating || st.User != "ann" {
		t.Fatal(st)
	}
	start := time.Now()
	if err := (Service{}).Down(ctx, p); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatal("Down took", took)
	}
	if err := <-errs; err == nil || !strings.Contains(err.Error(), "was stopped") {
		t.Fatal(err)
	}
	if st, _ := (Service{}).Status(ctx, p); st.Up || st.Activating {
		t.Fatal(st)
	}
}

func TestServiceDownEndsAQuestion(t *testing.T) {
	RunDir = filepath.Join(t.TempDir(), "vpn")
	fakeServiceAsking(t, "", ">PASSWORD:Need 'Auth' username/password SC:1,Enter code")
	p := Profile{Name: "code", Kind: OpenVPN, Config: "client\n"}
	ctx := context.Background()
	// nobody answers until the test ends
	done := make(chan struct{})
	defer close(done)
	asked := make(chan struct{}, 1)
	ask := func(string, bool) (string, error) { asked <- struct{}{}; <-done; return "1", nil }
	errs := make(chan error, 1)
	go func() { errs <- (Service{}).Up(ctx, p, Login{User: "ann", Password: "pw"}, ask) }()
	select {
	case <-asked:
	case <-time.After(20 * time.Second):
		t.Fatal("no question")
	}
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	start := time.Now()
	if err := (Service{}).Down(dctx, p); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatal("Down took", took)
	}
	if err := <-errs; err == nil || !strings.Contains(err.Error(), "was stopped") {
		t.Fatal(err)
	}
	if st, _ := (Service{}).Status(ctx, p); st.Up || st.Activating {
		t.Fatal(st)
	}
}
