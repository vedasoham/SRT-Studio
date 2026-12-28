//go:build windows

// Package winsetup does the steps of the Windows installer that need care: it lets the person
// signed in to Windows start VPNs through OpenVPN's Interactive Service (membership of its
// "OpenVPN Administrators" group), and puts srt on the PATH. The installer runs them as
// administrator: `srt windows-setup install DIR` and, on uninstall, `… uninstall DIR`.
package winsetup

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// OpenVPNGroup is the group the OpenVPN installer makes; its members may start any profile.
const OpenVPNGroup = "OpenVPN Administrators"

var (
	wtsapi32                  = windows.NewLazySystemDLL("wtsapi32.dll")
	netapi32                  = windows.NewLazySystemDLL("netapi32.dll")
	user32                    = windows.NewLazySystemDLL("user32.dll")
	procWTSQuerySessionInfo   = wtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSFreeMemory         = wtsapi32.NewProc("WTSFreeMemory")
	procNetLocalGroupAddMembs = netapi32.NewProc("NetLocalGroupAddMembers")
	procNetLocalGroupDelMembs = netapi32.NewProc("NetLocalGroupDelMembers")
	procSendMessageTimeoutW   = user32.NewProc("SendMessageTimeoutW")
)

func sessionString(class uint32) (string, error) {
	var buf *uint16
	var n uint32
	r, _, err := procWTSQuerySessionInfo.Call(0, 0xFFFFFFFF, uintptr(class), uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return "", err
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	return windows.UTF16PtrToString(buf), nil
}

// SessionUser is DOMAIN\user of the person signed in to this Windows session. An installer that
// runs as another account (a standard user typed an admin's password) still finds the person.
func SessionUser() (string, error) {
	u, err := sessionString(5) // WTSUserName
	if err != nil || u == "" {
		return "", errors.New("no one is signed in to this session")
	}
	d, _ := sessionString(7) // WTSDomainName
	if d != "" {
		return d + `\` + u, nil
	}
	return u, nil
}

type localGroupMembersInfo3 struct{ domainAndName *uint16 }

func groupCall(proc *windows.LazyProc, group, user string) error {
	g, err := windows.UTF16PtrFromString(group)
	if err != nil {
		return err
	}
	u, err := windows.UTF16PtrFromString(user)
	if err != nil {
		return err
	}
	info := localGroupMembersInfo3{u}
	r, _, _ := proc.Call(0, uintptr(unsafe.Pointer(g)), 3, uintptr(unsafe.Pointer(&info)), 1)
	switch r {
	case 0, 1378, 1377: // done; already a member (ERROR_MEMBER_IN_ALIAS); not one (ERROR_MEMBER_NOT_IN_ALIAS)
		return nil
	case 1376: // ERROR_NO_SUCH_ALIAS: the group isn't there, as NERR_GroupNotFound
		return ErrNoGroup
	}
	return windows.Errno(r)
}

// ErrNoGroup is the group not being there (NERR_GroupNotFound).
var ErrNoGroup = windows.Errno(2220)

// AddToGroup adds a user to a local group; already being in it is fine.
func AddToGroup(group, user string) error { return groupCall(procNetLocalGroupAddMembs, group, user) }

// RemoveFromGroup takes a user out of a local group; not being in it is fine.
func RemoveFromGroup(group, user string) error {
	return groupCall(procNetLocalGroupDelMembs, group, user)
}

const envKey = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`

// PathHas says whether dir is on the computer's PATH.
func PathHas(dir string) (bool, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, envKey, registry.QUERY_VALUE)
	if err != nil {
		return false, err
	}
	defer k.Close()
	v, _, err := k.GetStringValue("Path")
	if err != nil {
		return false, err
	}
	for _, p := range strings.Split(v, ";") {
		if samePath(p, dir) {
			return true, nil
		}
	}
	return false, nil
}

func samePath(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(strings.TrimSpace(a), `\`), strings.TrimRight(strings.TrimSpace(b), `\`))
}

// SetPath puts dir on the computer's PATH (on true) or takes it off. The rest of PATH and its type
// (with %variables%) stay as they are; programs started afterwards see the change.
func SetPath(dir string, on bool) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, envKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	v, typ, err := k.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	var keep []string
	have := false
	for _, p := range strings.Split(v, ";") {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if samePath(p, dir) {
			have = true
			if !on {
				continue
			}
		}
		keep = append(keep, p)
	}
	if on && !have {
		keep = append(keep, dir)
	}
	nv := strings.Join(keep, ";")
	if nv == v {
		return nil
	}
	if typ == registry.SZ {
		err = k.SetStringValue("Path", nv)
	} else {
		err = k.SetExpandStringValue("Path", nv)
	}
	if err != nil {
		return err
	}
	env, _ := windows.UTF16PtrFromString("Environment")
	var res uintptr
	procSendMessageTimeoutW.Call(0xFFFF, 0x001A, 0, uintptr(unsafe.Pointer(env)), 0x0002, 3000, uintptr(unsafe.Pointer(&res))) // HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG
	return nil
}
