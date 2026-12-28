//go:build desktop && windows

package main

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// xdgDir finds one of your usual folders (key DESKTOP, DOCUMENTS or DOWNLOAD) where Windows keeps it,
// which may be moved or in OneDrive.
func xdgDir(home, key, fallback string) string {
	id := map[string]*windows.KNOWNFOLDERID{"DESKTOP": windows.FOLDERID_Desktop,
		"DOCUMENTS": windows.FOLDERID_Documents, "DOWNLOAD": windows.FOLDERID_Downloads}[key]
	if id != nil {
		if p, err := windows.KnownFolderPath(id, windows.KF_FLAG_DONT_VERIFY); err == nil && p != "" {
			return p
		}
	}
	return filepath.Join(home, fallback)
}

// drives: each disk with a letter (C:, D:, a USB stick, a mapped network drive).
func drives() [][2]string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out [][2]string
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		root := fmt.Sprintf("%c:\\", 'A'+i)
		p, _ := windows.UTF16PtrFromString(root)
		switch windows.GetDriveType(p) {
		case windows.DRIVE_NO_ROOT_DIR, windows.DRIVE_UNKNOWN, windows.DRIVE_CDROM:
			continue
		}
		var avail, total, free uint64
		if windows.GetDiskFreeSpaceEx(p, &avail, &total, &free) != nil {
			continue // a card reader with nothing in it
		}
		out = append(out, [2]string{fmt.Sprintf("Disk (%c:)", 'A'+i), root})
	}
	return out
}

var procGlobalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

type memoryStatusEx struct {
	length       uint32
	memoryLoad   uint32
	totalPhys    uint64
	availPhys    uint64
	totalPage    uint64
	availPage    uint64
	totalVirtual uint64
	availVirtual uint64
	availExtVirt uint64
}

// localMem reads this computer's memory: total, in use and the page file in use; -1 when unknown.
func localMem() (total, used, swap int64) {
	m := memoryStatusEx{}
	m.length = uint32(unsafe.Sizeof(m))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return -1, -1, -1
	}
	// the commit limit counts memory and the page file together: what is past memory is the page file
	paged := int64(m.totalPage-m.availPage) - int64(m.totalPhys-m.availPhys)
	if paged < 0 {
		paged = 0
	}
	return int64(m.totalPhys), int64(m.totalPhys - m.availPhys), paged
}

// openWithSystem opens a file in the app Windows has for its type, or Notepad when there is none.
func openWithSystem(p string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err == nil {
		return nil
	}
	np, _ := windows.UTF16PtrFromString("notepad.exe")
	arg, _ := windows.UTF16PtrFromString(windows.EscapeArg(p))
	return windows.ShellExecute(0, verb, np, arg, nil, windows.SW_SHOWNORMAL)
}

// Platform names things as this system does, for the page.
func platform() Platform {
	return Platform{OS: "windows", Trash: "the Recycle Bin", TrashApp: "File Explorer", TextSize: "Settings › Accessibility › Text size",
		Keyring: "Windows Credential Manager"}
}
