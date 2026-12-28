//go:build windows

package files

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func diskFree(dir string) (int64, int64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return -1, -1, err
	}
	var avail, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &total, &free); err != nil {
		return -1, -1, err
	}
	return int64(avail), int64(total), nil
}

// ErrNoTrash means an item can't go to the Recycle Bin (a drive without one, such as most network
// drives).
var ErrNoTrash = errors.New("no Recycle Bin on that drive")

var (
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	procSHFileOperationW = shell32.NewProc("SHFileOperationW")
	procSHQueryRecycleBn = shell32.NewProc("SHQueryRecycleBinW")
)

// shFileOpStruct is SHFILEOPSTRUCTW (64-bit layout).
type shFileOpStruct struct {
	hwnd          uintptr
	wFunc         uint32
	pFrom         *uint16
	pTo           *uint16
	fFlags        uint16
	fAnyAborted   int32
	hNameMappings uintptr
	progressTitle *uint16
}

type shQueryRBInfo struct {
	cbSize   uint32
	size     int64
	numItems int64
}

const (
	foDelete          = 3
	fofSilent         = 0x0004
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	fofNoErrorUI      = 0x0400
	fofWantNukeWarn   = 0x4000
)

// Trash moves an item on this computer to the Recycle Bin, so it can be put back. It never deletes:
// a drive without a Recycle Bin gives ErrNoTrash, and should Windows still find it can't recycle the
// item (too big for the bin), it asks before deleting it (FOF_WANTNUKEWARNING).
func Trash(p string) error {
	abs, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(abs) + `\`)
	if err != nil {
		return err
	}
	info := shQueryRBInfo{cbSize: uint32(unsafe.Sizeof(shQueryRBInfo{}))}
	if hr, _, _ := procSHQueryRecycleBn.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&info))); hr != 0 {
		return ErrNoTrash
	}
	from, err := windows.UTF16FromString(abs)
	if err != nil {
		return err
	}
	from = append(from, 0) // a list that ends with two NULs
	op := shFileOpStruct{wFunc: foDelete, pFrom: &from[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI | fofWantNukeWarn}
	if r, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op))); r != 0 {
		return &os.PathError{Op: "move to the Recycle Bin", Path: abs, Err: windows.Errno(r)}
	}
	if op.fAnyAborted != 0 {
		return &os.PathError{Op: "move to the Recycle Bin", Path: abs, Err: errors.New("stopped")}
	}
	if _, err := os.Lstat(abs); err == nil {
		return &os.PathError{Op: "move to the Recycle Bin", Path: abs, Err: errors.New("still there")}
	}
	return nil
}
