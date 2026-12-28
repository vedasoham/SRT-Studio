//go:build desktop

package main

import "srtstudio/internal/core"

// Platform is how the page names this system's things.
type Platform struct {
	OS       string `json:"os"`       // linux or windows
	Trash    string `json:"trash"`    // where deleted files go: "the Trash", "the Recycle Bin"
	TrashApp string `json:"trashApp"` // where they are put back from
	TextSize string `json:"textSize"` // where text size is set
	Keyring  string `json:"keyring"`  // the system keyring's name
	DataDir  string `json:"dataDir"`  // the data folder
}

// Platform is asked once when the page starts (also at the lock screens: it holds nothing secret).
func (a *App) Platform() Platform {
	p := platform()
	p.DataDir = core.DataDir()
	return p
}
