//go:build desktop && !windows

package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// xdgDir reads ~/.config/user-dirs.dirs (the folder names follow the desktop's language). key is
// DESKTOP, DOCUMENTS or DOWNLOAD.
func xdgDir(home, key, fallback string) string {
	b, err := os.ReadFile(filepath.Join(home, ".config", "user-dirs.dirs"))
	if err == nil {
		sc := bufio.NewScanner(bytes.NewReader(b))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if v, ok := strings.CutPrefix(line, "XDG_"+key+"_DIR="); ok {
				v = strings.Trim(v, `"`)
				v = strings.Replace(v, "$HOME", home, 1)
				if filepath.IsAbs(v) {
					return v
				}
			}
		}
	}
	return filepath.Join(home, fallback)
}

// drives: the disks to list beside Home. On Ubuntu they are under / already.
func drives() [][2]string { return nil }

// localMem reads this computer's memory: total, in use and swap in use; -1 when unknown.
func localMem() (total, used, swap int64) {
	mi, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return -1, -1, -1
	}
	return meminfo(string(mi))
}

// openWithSystem opens a file in the desktop's app for it.
func openWithSystem(p string) error {
	cmd := exec.Command("xdg-open", p)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Platform names things as this system does, for the page.
func platform() Platform {
	return Platform{OS: "linux", Trash: "the Trash", TrashApp: "Files", TextSize: "GNOME Settings › Accessibility › Large Text",
		Keyring: "GNOME Keyring"}
}
