//go:build !windows

package main

import (
	"fmt"
	"os"
)

func windowsSetup([]string) int {
	fmt.Fprintln(os.Stderr, "windows-setup is for the Windows installer.")
	return 2
}
