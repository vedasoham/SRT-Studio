//go:build windows

package vpn

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"srtstudio/internal/private"
)

// On Windows, OpenVPN 2.7 (installed with SRT Studio) runs through its Interactive Service,
// so starting a VPN needs no admin rights: the service starts openvpn.exe for you and makes the
// routes it asks for. The app writes the profile from the vault to a private file, has the service
// start openvpn with it, deletes the file once openvpn has read it, and gives the login over the
// management interface (127.0.0.1, behind a password given on openvpn's stdin), never on a command
// line or in a file. openvpn stops when the app lets go of it.

// ServicePipe is the Interactive Service's pipe.
var ServicePipe = `\\.\pipe\openvpn\service`

// ServiceName is the Interactive Service's name.
const ServiceName = "OpenVPNServiceInteractive"

// ServiceWait is how long the service may take to answer a start request.
var ServiceWait = 15 * time.Second

// serviceInfo reads the service's program line and where OpenVPN's installer put openvpn.exe:
// for serviceProblem. It needs no admin rights. A test replaces it.
var serviceInfo = func() (binPath, exePath string, exeThere bool) {
	if sm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT); err == nil {
		name, _ := windows.UTF16PtrFromString(ServiceName)
		if h, err := windows.OpenService(sm, name, windows.SERVICE_QUERY_CONFIG); err == nil {
			var need uint32
			windows.QueryServiceConfig(h, nil, 0, &need)
			if need > 0 {
				buf := make([]byte, need)
				c := (*windows.QUERY_SERVICE_CONFIG)(unsafe.Pointer(&buf[0]))
				if windows.QueryServiceConfig(h, c, need, &need) == nil {
					binPath = windows.UTF16PtrToString(c.BinaryPathName)
				}
			}
			windows.CloseServiceHandle(h)
		}
		windows.CloseServiceHandle(sm)
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\OpenVPN`, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		exePath, _, _ = k.GetStringValue("exe_path")
		k.Close()
	}
	if exePath != "" {
		_, err := os.Stat(exePath)
		exeThere = err == nil
	}
	return
}

// Service is the OpenVPN driver on Windows.
type Service struct{}

type instance struct {
	m    *mgmt // nil until openvpn answers
	pipe windows.Handle
	user string

	starting bool               // Up is still starting it (then only that Up touches m)
	started  chan struct{}      // closed when that start has ended
	cancel   context.CancelFunc // ends that start
}

var (
	runMu   sync.Mutex
	running = map[string]*instance{} // by profile name; m, pipe and starting change under runMu
)

// close stops openvpn and lets go of the service's pipe.
func (in *instance) close() {
	if in.m != nil {
		in.m.stop()
	}
	if in.pipe != 0 {
		windows.CloseHandle(in.pipe)
	}
}

// claim puts a start of p in running, so a second start of p can't run a second openvpn: it waits
// for a start that is running, and stops a run with another login or one that ended. It returns
// nil when p is up with this login already.
func claim(ctx context.Context, p Profile, user string) (*instance, context.Context, error) {
	for {
		runMu.Lock()
		in := running[p.Name]
		if in != nil && in.starting {
			wait := in.started
			runMu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		if in != nil && in.m.State() == "CONNECTED" && in.user == user {
			runMu.Unlock()
			return nil, nil, nil
		}
		uctx, cancel := context.WithCancel(ctx)
		me := &instance{user: user, starting: true, started: make(chan struct{}), cancel: cancel}
		running[p.Name] = me
		runMu.Unlock()
		if in != nil {
			in.close() // another login, or a run that ended: start again
		}
		return me, uctx, nil
	}
}

func openVPNDriver() Driver { return Service{} }

func (Service) Status(ctx context.Context, p Profile) (State, error) {
	runMu.Lock()
	in := running[p.Name]
	starting := in != nil && in.starting
	runMu.Unlock()
	if in == nil {
		return State{}, nil
	}
	if starting {
		return State{Activating: true, User: in.user}, nil
	}
	switch in.m.State() {
	case "CONNECTED":
		return State{Up: true, User: in.user}, nil
	case "EXITING", "":
		return State{}, nil
	}
	return State{Activating: true, User: in.user}, nil
}

func (Service) Up(ctx context.Context, p Profile, l Login, ask Asker) error {
	if p.Config == "" {
		return &Error{Msg: fmt.Sprintf("%s was imported before this computer could use it (its profile is in NetworkManager on Ubuntu).", p.Name),
			Hint: "Import its .ovpn file again on this computer: VPN & logs › Import."}
	}
	if RunDir == "" {
		return errors.New("vpn: RunDir is not set")
	}
	me, uctx, err := claim(ctx, p, l.User)
	if err != nil || me == nil {
		return err
	}
	ok := false
	defer func() {
		me.cancel()
		runMu.Lock()
		me.starting = false
		if !ok && running[p.Name] == me {
			delete(running, p.Name)
		}
		runMu.Unlock()
		close(me.started)
	}()
	err = me.start(uctx, p, l, ask)
	if err == nil {
		ok = true
	} else if uctx.Err() != nil && ctx.Err() == nil { // Down ended it
		e := &Error{Msg: "The VPN start was stopped.", Err: err}
		var ve *Error
		if errors.As(err, &ve) {
			e.Raw = ve.Raw
		}
		err = e
	}
	return err
}

// start runs openvpn for p and waits until it is connected. On failure everything it started is
// stopped again.
func (me *instance) start(ctx context.Context, p Profile, l Login, ask Asker) error {
	if e := serviceProblem(serviceInfo()); e != nil {
		return e
	}
	if err := private.Dir(RunDir); err != nil {
		return err
	}
	cfg := filepath.Join(RunDir, randHex(8)+".ovpn")
	defer os.Remove(cfg) // openvpn has read it once the management interface answers
	extra := "\n# added by SRT Studio for this start\nmanagement-query-passwords\nmanagement-hold\n" +
		"management-signal\nremap-usr1 SIGTERM\nauth-retry interact\nauth-nocache\nverb 3\n"
	if err := os.WriteFile(cfg, []byte(p.Config+extra), 0o600); err != nil {
		return err
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	pw := randHex(16)
	opts := fmt.Sprintf(`--config "%s" --management 127.0.0.1 %d stdin`, cfg, port)
	pipe, err := startOpenVPN(ctx, RunDir, opts, pw+"\n")
	if err != nil {
		return err
	}
	runMu.Lock()
	me.pipe = pipe
	runMu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	m, err := dialMgmt(cctx, "127.0.0.1:"+strconv.Itoa(port), pw)
	cancel()
	if err != nil {
		me.close()
		return &Error{Msg: "OpenVPN started but didn't answer.", Hint: "Check the profile, or start it once in OpenVPN GUI to see its log.", Err: err}
	}
	os.Remove(cfg)
	runMu.Lock()
	me.m = m
	runMu.Unlock()
	if err := m.up(ctx, l, ask); err != nil {
		raw := m.Logs()
		me.close()
		var ve *Error
		switch {
		case errors.As(err, &ve):
			ve.Raw = raw
			return ve
		case errors.Is(err, errWrongLogin):
			return &Error{Msg: "The VPN refused this login.", Hint: "Check this server's VPN user and password (Edit server › Route).", Raw: raw, Err: err}
		case errors.Is(err, errSlow):
			return &Error{Msg: fmt.Sprintf("The VPN didn't connect within %d seconds.", int(UpLimit/time.Second)),
				Hint: "Is the VPN server reachable from this network? OpenVPN's last lines are in VPN & logs.", Raw: raw, Err: err}
		case ctx.Err() != nil:
			return &Error{Msg: "The VPN didn't connect in time.", Hint: "Is the VPN server reachable from this network?", Raw: raw, Err: err}
		}
		return &Error{Msg: "The VPN didn't connect: " + err.Error(), Hint: "Its log lines say why.", Raw: raw, Err: err}
	}
	return nil
}

func (Service) Down(ctx context.Context, p Profile) error {
	for {
		runMu.Lock()
		in := running[p.Name]
		if in != nil && in.starting { // end the start: it stops what it started
			cancel, wait := in.cancel, in.started
			runMu.Unlock()
			cancel()
			select {
			case <-wait:
				continue // it may have connected just before
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		delete(running, p.Name)
		runMu.Unlock()
		if in != nil {
			in.close()
		}
		return nil
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// startOpenVPN asks the Interactive Service to start openvpn: the working folder, the options and
// what goes on openvpn's stdin, as UTF-16 strings each ended by a NUL, in one message. The service
// answers "0x00000000\n0x<pid>\nProcess ID", or an error code, the step and a message. The pipe
// stays open while openvpn runs. A service that doesn't answer within ServiceWait (or until ctx
// ends) is given up on: the pipe is opened for overlapped I/O, so a wait can be cut short.
func startOpenVPN(ctx context.Context, workdir, options, stdin string) (windows.Handle, error) {
	name, _ := windows.UTF16PtrFromString(ServicePipe)
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return 0, &Error{Msg: "The OpenVPN service isn't running on this computer.",
				Hint: "Install SRT Studio again (it adds OpenVPN), or start “OpenVPN Interactive Service” in Services.", Err: err}
		}
		return 0, &Error{Msg: "The OpenVPN service can't be reached: " + err.Error(), Err: err}
	}
	mode := uint32(windows.PIPE_READMODE_MESSAGE)
	windows.SetNamedPipeHandleState(h, &mode, nil, nil)
	deadline := time.Now().Add(ServiceWait)
	silent := func(err error) (windows.Handle, error) {
		windows.CloseHandle(h)
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if errors.Is(err, errServiceSilent) {
			return 0, &Error{Msg: fmt.Sprintf("The OpenVPN service didn't answer within %d seconds.", int(ServiceWait/time.Second)),
				Hint: "Another VPN program may own this computer's OpenVPN service. Run the SRT Studio installer again, or restart “OpenVPN Interactive Service” in Services.", Err: err}
		}
		return 0, &Error{Msg: "The OpenVPN service didn't answer: " + err.Error(), Err: err}
	}
	msg := utf16.Encode([]rune(workdir + "\x00" + options + "\x00" + stdin + "\x00"))
	b := unsafe.Slice((*byte)(unsafe.Pointer(&msg[0])), len(msg)*2)
	if _, err := pipeIO(ctx, h, true, b, deadline); err != nil {
		if errors.Is(err, errServiceSilent) || ctx.Err() != nil {
			return silent(err)
		}
		windows.CloseHandle(h)
		return 0, &Error{Msg: "The OpenVPN service didn't take the request: " + err.Error(), Err: err}
	}
	reply, err := readPipeMessage(ctx, h, deadline)
	if err != nil {
		return silent(err)
	}
	code, rest, _ := strings.Cut(reply, "\n")
	if c, err := strconv.ParseUint(strings.TrimPrefix(code, "0x"), 16, 32); err != nil || c != 0 {
		windows.CloseHandle(h)
		step, text, _ := strings.Cut(rest, "\n")
		e := &Error{Msg: "The OpenVPN service refused to start the VPN: " + strings.TrimSpace(text+" ("+step+")"),
			Raw: reply, Err: fmt.Errorf("service error %s", code)}
		if strings.Contains(strings.ToLower(reply), "authoriz") || strings.Contains(strings.ToLower(reply), "administrators") {
			who := "you"
			if u, err := user.Current(); err == nil {
				who = u.Username
			}
			e.Msg = "Your Windows account isn't allowed to start this VPN."
			e.Hint = fmt.Sprintf(`Add your account to the "OpenVPN Administrators" group once: run the SRT Studio installer again, or, in a terminal opened as administrator: net localgroup "OpenVPN Administrators" "%s" /add.`, who)
		}
		return 0, e
	}
	return h, nil
}

// errServiceSilent is the service not answering in time.
var errServiceSilent = errors.New("no answer from the OpenVPN service")

// pipeIO writes or reads once on an overlapped pipe, waiting until deadline or ctx ends; a wait
// cut short cancels the I/O. ERROR_MORE_DATA (a message longer than buf) comes back as the error.
func pipeIO(ctx context.Context, h windows.Handle, write bool, buf []byte, deadline time.Time) (uint32, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)
	ov := new(windows.Overlapped) // on the heap: the system writes to it while the I/O runs
	ov.HEvent = ev
	var n uint32
	if write {
		err = windows.WriteFile(h, buf, nil, ov)
	} else {
		err = windows.ReadFile(h, buf, nil, ov)
	}
	if err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
		if errors.Is(err, windows.ERROR_MORE_DATA) {
			windows.GetOverlappedResult(h, ov, &n, false)
		}
		return n, err
	}
	for {
		r, _ := windows.WaitForSingleObject(ev, 100)
		if r == windows.WAIT_OBJECT_0 {
			break
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			windows.CancelIoEx(h, ov)
			windows.GetOverlappedResult(h, ov, &n, true) // wait for the cancel: then ov is free
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, errServiceSilent
		}
	}
	err = windows.GetOverlappedResult(h, ov, &n, false)
	return n, err
}

func readPipeMessage(ctx context.Context, h windows.Handle, deadline time.Time) (string, error) {
	buf := make([]byte, 4096)
	var all []byte
	for {
		n, err := pipeIO(ctx, h, false, buf, deadline)
		all = append(all, buf[:n]...)
		if errors.Is(err, windows.ERROR_MORE_DATA) {
			continue
		}
		if err != nil && len(all) == 0 {
			return "", err
		}
		break
	}
	u := make([]uint16, len(all)/2)
	for i := range u {
		u[i] = uint16(all[2*i]) | uint16(all[2*i+1])<<8
	}
	return strings.TrimRight(string(utf16.Decode(u)), "\x00"), nil
}
