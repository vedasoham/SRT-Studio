//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"

	"srtstudio/internal/winsetup"
)

// The Windows console draws colours and the remote shell's screen only with virtual terminal
// processing on, and shows UTF-8 only with its code page set to it.
func init() {
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		h := windows.Handle(f.Fd())
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.ENABLE_PROCESSED_OUTPUT)
		}
	}
	windows.SetConsoleOutputCP(65001)
	windows.SetConsoleCP(65001)
}

// windowsSetup is run by the installer, as administrator: `install DIR` lets the person signed in
// start VPNs through OpenVPN's service and puts DIR on PATH; `uninstall DIR` takes DIR off PATH
// (the group membership stays: OpenVPN and other programs may use it).
func windowsSetup(args []string) int {
	if len(args) != 2 || (args[0] != "install" && args[0] != "uninstall") {
		fmt.Fprintln(os.Stderr, "usage: srt windows-setup install|uninstall DIR")
		return 2
	}
	dir := args[1]
	if args[0] == "uninstall" {
		if err := winsetup.SetPath(dir, false); err != nil {
			fmt.Fprintln(os.Stderr, "PATH:", err)
			return 1
		}
		return 0
	}
	code := 0
	if u, err := winsetup.SessionUser(); err != nil {
		fmt.Fprintln(os.Stderr, "who is signed in:", err)
		code = 1
	} else if err := winsetup.AddToGroup(winsetup.OpenVPNGroup, u); errors.Is(err, winsetup.ErrNoGroup) {
		fmt.Printf("OpenVPN isn't installed here (no %q group): nothing to join.\n", winsetup.OpenVPNGroup)
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "adding %s to %q: %v\n", u, winsetup.OpenVPNGroup, err)
		code = 1
	} else {
		fmt.Printf("%s may start VPNs through OpenVPN's service.\n", u)
	}
	if err := winsetup.SetPath(dir, true); err != nil {
		fmt.Fprintln(os.Stderr, "PATH:", err)
		code = 1
	}
	return code
}
