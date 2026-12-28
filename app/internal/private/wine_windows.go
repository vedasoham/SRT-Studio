//go:build windows

package private

import "golang.org/x/sys/windows"

// UnderWine reports whether this runs under Wine (used by tests: Wine keeps no access lists).
func UnderWine() bool {
	h, err := windows.LoadLibrary("ntdll.dll")
	if err != nil {
		return false
	}
	_, err = windows.GetProcAddress(h, "wine_get_version")
	return err == nil
}
