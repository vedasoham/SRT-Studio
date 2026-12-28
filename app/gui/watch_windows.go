//go:build desktop && windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"srtstudio/internal/core"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")

	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procPostMessageW       = user32.NewProc("PostMessageW")
	procPostQuitMessage    = user32.NewProc("PostQuitMessage")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procRegisterSuspend    = user32.NewProc("RegisterSuspendResumeNotification")
	procAllowSetForeground = user32.NewProc("AllowSetForegroundWindow")
	procWTSRegister        = wtsapi32.NewProc("WTSRegisterSessionNotification")
	procWTSUnregister      = wtsapi32.NewProc("WTSUnRegisterSessionNotification")
)

const (
	wmClose            = 0x0010
	wmDestroy          = 0x0002
	wmPowerBroadcast   = 0x0218
	wmWTSSessionChange = 0x02B1
	pbtAPMSuspend      = 0x0004
	wtsSessionLock     = 0x0007
	hwndMessage        = ^uintptr(2) // HWND_MESSAGE, (HWND)-3
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     windows.Handle
	hIcon         windows.Handle
	hCursor       windows.Handle
	hbrBackground windows.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       windows.Handle
}

type msgT struct {
	hwnd    windows.HWND
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
	private uint32
}

// ---- lock when the computer sleeps or the screen locks (requirement A7) ----

// watchLock calls lock("screen") when Windows locks this session (Win+L, the lock screen, a
// screen saver that locks) and lock("sleep") just before the computer sleeps. A hidden window gets
// both messages. A wake after a long gap also locks, in case the sleep message never came.
func watchLock(ctx context.Context, lock func(why string)) {
	go watchMessages(ctx, lock)
	go watchGap(ctx, lock)
}

func watchMessages(ctx context.Context, lock func(string)) {
	runtime.LockOSThread() // a window's messages come to the thread that made it
	defer runtime.UnlockOSThread()
	var inst windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &inst); err != nil {
		return
	}
	cls, _ := windows.UTF16PtrFromString("SRTStudioWatch")
	proc := windows.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		switch msg {
		case wmWTSSessionChange:
			if wp == wtsSessionLock {
				go lock("screen")
			}
		case wmPowerBroadcast:
			if wp == pbtAPMSuspend {
				lock("sleep") // before Windows goes on (about 2 s): the window gets at most sleepWait
			}
			return 1
		case wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
		return r
	})
	wc := wndClassEx{lpfnWndProc: proc, hInstance: inst, lpszClassName: cls}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return
	}
	hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), 0, 0, 0, 0, 0, 0,
		hwndMessage, 0, uintptr(inst), 0)
	if hwnd == 0 {
		return
	}
	procWTSRegister.Call(hwnd, 0) // NOTIFY_FOR_THIS_SESSION
	defer procWTSUnregister.Call(hwnd)
	if procRegisterSuspend.Find() == nil {
		procRegisterSuspend.Call(hwnd, 0) // DEVICE_NOTIFY_WINDOW_HANDLE
	}
	go func() {
		<-ctx.Done()
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}()
	var m msgT
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	procDestroyWindow.Call(hwnd)
}

// watchGap locks when the wall clock jumps well past the ticker: the computer slept.
func watchGap(ctx context.Context, lock func(string)) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	last := time.Now().Round(0) // wall clock only: a monotonic reading stops during sleep on Windows
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			now = now.Round(0)
			if now.Sub(last) > 60*time.Second {
				lock("sleep")
			}
			last = now
		}
	}
}

// ---- one window per data folder; a reset link goes to the window that is open ----

// pipeName is per data folder, so a test or second profile never talks to your own window.
func pipeName() string {
	h := sha256.Sum256([]byte(strings.ToLower(core.DataDir())))
	return `\\.\pipe\srt-studio-` + hex.EncodeToString(h[:6])
}

func mySID() (*windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid, nil
}

// singleWindow makes this start the only window for its data folder. If another window of yours
// has it, the link (if any) is handed over and handedOver is true: this start should end. open
// receives links from later starts. Only you can open the pipe, and a start checks that the pipe it
// finds is yours before it hands a link over: another user can't catch reset links.
func singleWindow(link string, open func(link string)) (handedOver bool) {
	sid, err := mySID()
	if err != nil {
		return false
	}
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("O:%sD:P(A;;GA;;;%s)", sid, sid))
	if err != nil {
		return false
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name, _ := windows.UTF16PtrFromString(pipeName())
	h, err := windows.CreateNamedPipe(name,
		windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		1, 4096, 4096, 0, sa)
	if err == nil {
		go servePipe(h, open)
		return false
	}
	// someone has the name: hand over only to a window of this user
	return handOver(name, sid, link) == nil
}

func servePipe(h windows.Handle, open func(string)) {
	buf := make([]byte, 4096)
	for {
		// ERROR_PIPE_CONNECTED and ERROR_NO_DATA: a start opened the pipe before this call (and, for
		// NO_DATA, closed it again); what it wrote is read all the same
		if err := windows.ConnectNamedPipe(h, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) &&
			!errors.Is(err, windows.ERROR_NO_DATA) {
			windows.DisconnectNamedPipe(h) // otherwise the pipe stays in its broken state and every later start fails
			time.Sleep(time.Second)
			continue
		}
		var all []byte
		for len(all) < 4096 {
			var n uint32
			err := windows.ReadFile(h, buf, &n, nil)
			all = append(all, buf[:n]...)
			if err != nil || n == 0 {
				break
			}
		}
		windows.DisconnectNamedPipe(h)
		link := strings.TrimSpace(string(all))
		if strings.HasPrefix(link, "open:") {
			go open(strings.TrimPrefix(link, "open:"))
		}
	}
}

func handOver(name *uint16, sid *windows.SID, link string) error {
	var h windows.Handle
	var err error
	for i := 0; i < 20; i++ { // the window may be between two callers
		h, err = windows.CreateFile(name, windows.GENERIC_WRITE|windows.READ_CONTROL, 0, nil, windows.OPEN_EXISTING, 0, 0)
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), "pipe")
	defer f.Close()
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.Equals(sid) {
		return errors.New("the pipe isn't yours")
	}
	var pid uint32
	if windows.GetNamedPipeServerProcessId(h, &pid) == nil {
		procAllowSetForeground.Call(uintptr(pid)) // so the open window may come to the front
	}
	_, err = io.WriteString(f, "open:"+link+"\n")
	return err
}

// ---- reset links open the app ----

// Reset links (srtstudio://reset/…) open the app through a URL scheme registered for this
// Windows user only (HKEY_CURRENT_USER), when you choose to in Settings.

const schemeKey = `Software\Classes\srtstudio`

func linkCommand() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return syscall.EscapeArg(exe) + ` "%1"`, nil
}

// linksOpenApp says whether reset links open this app.
func linksOpenApp() bool {
	want, err := linkCommand()
	if err != nil {
		return false
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, schemeKey+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	got, _, err := k.GetStringValue("")
	return err == nil && strings.EqualFold(got, want)
}

func registerLinks() error {
	cmd, err := linkCommand()
	if err != nil {
		return err
	}
	exe, _ := os.Executable()
	set := func(path, name, value string) error {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		return k.SetStringValue(name, value)
	}
	for _, v := range [][3]string{
		{schemeKey, "", "URL:SRT Studio reset link"},
		{schemeKey, "URL Protocol", ""},
		{schemeKey + `\DefaultIcon`, "", syscall.EscapeArg(exe) + ",0"},
		{schemeKey + `\shell\open\command`, "", cmd},
	} {
		if err := set(v[0], v[1], v[2]); err != nil {
			return fmt.Errorf("the link handler can't be saved: %w", err)
		}
	}
	return nil
}
