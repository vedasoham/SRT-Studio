// Package prefs keeps the app's settings in the vault, sealed and encrypted like the saved logins,
// so nobody can switch off the idle lock by editing a file. They are read once the PIN opens the
// vault; until then the window uses the defaults (and the theme it last showed).
package prefs

import (
	"errors"
	"strings"

	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

// Kind is the vault entry kind; there is one entry.
const (
	Kind = "prefs"
	id   = "prefs"
)

// Prefs are the settings the window shows in Settings.
type Prefs struct {
	// PIN & lock
	LockMinutes int  `json:"lockMinutes"` // 5, 10, 15 or 30
	LockOnSleep bool `json:"lockOnSleep"` // also when the computer sleeps or the screen locks

	// Appearance
	Theme string `json:"theme"` // light, dark or system

	// Terminal
	FontSize        int    `json:"fontSize"`   // 10-24
	Scrollback      int    `json:"scrollback"` // lines, 1,000-100,000
	Cursor          string `json:"cursor"`     // block, bar or underline
	CursorBlink     bool   `json:"cursorBlink"`
	CopyOnSelect    bool   `json:"copyOnSelect"`
	RightClickPaste bool   `json:"rightClickPaste"`

	// The dock panel of Sessions
	DockSide  string `json:"dockSide"`  // bottom, right, left or top
	DockShown bool   `json:"dockShown"` // false hides it
	DockSize  int    `json:"dockSize"`  // pixels: its height at the bottom or top, its width at a side
	DockTab   string `json:"dockTab"`   // telemetry, info, ports, history or notes

	// Connections
	StopVPN  bool `json:"stopVPN"`  // stop a VPN the app started when the last session using it closes
	KeepOpen int  `json:"keepOpen"` // minutes a connection nothing uses stays open: 10, 60, 1440; -1 until quit
	// KeepAlive is how often an open connection checks the link: 15, 30 or 60 s; -1 is off. A server
	// can set its own (Add server › More).
	KeepAlive   int  `json:"keepAlive"`
	NoReconnect bool `json:"noReconnect"` // don't reconnect by itself after a drop (off: it does)
	GiveUp      int  `json:"giveUp"`      // seconds a server has to answer and finish the handshake: 10, 20 or 40

	// Files & transfers. Every switch is off by default, so settings saved before these existed (with
	// the keys missing) mean the safe choice: checked, packed, resumed, running in the background.
	XferAtATime     int    `json:"xferAtATime"`     // 1, 2 or 3
	XferPauseAway   bool   `json:"xferPauseAway"`   // pause transfers while you aren't on Files
	XferNoResume    bool   `json:"xferNoResume"`    // after a drop, stop (Retry sends the rest) instead of waiting to resume
	XferNoVerify    bool   `json:"xferNoVerify"`    // skip the SHA-256 check
	XferNoPack      bool   `json:"xferNoPack"`      // never send folders as one tar stream
	XferLimit       int    `json:"xferLimit"`       // MB/s for each transfer; 0: no limit
	XferHistoryDays int    `json:"xferHistoryDays"` // 30, 90, 365; -1 keeps it until you clear it
	XferExists      string `json:"xferExists"`      // ask, replace, keep or skip
	DownloadDir     string `json:"downloadDir"`     // "" is ~/Downloads
	NoFollow        bool   `json:"noFollow"`        // Files doesn't follow the terminal's folder (off: it does)
	Editor          string `json:"editor"`          // the command that opens a server file for editing; "" is the system's app

	// Notes & data
	LastBackup int64 `json:"lastBackup"` // Unix ms of the last back-up made here; 0 never
}

// Defaults are the settings before any change.
func Defaults() Prefs {
	return Prefs{LockMinutes: 15, LockOnSleep: true, Theme: "system", FontSize: 14, Scrollback: 5000,
		Cursor: "block", CursorBlink: true, DockSide: "bottom", DockShown: true, DockSize: 250,
		DockTab: "telemetry", KeepOpen: 10, KeepAlive: 30, GiveUp: 10, XferAtATime: 1, XferHistoryDays: 90, XferExists: "ask"}
}

func oneOf(v string, ok ...string) bool {
	for _, o := range ok {
		if v == o {
			return true
		}
	}
	return false
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }

// Clean puts every value in range; a value it doesn't know falls back to the default.
func (p *Prefs) Clean() {
	d := Defaults()
	switch {
	case p.LockMinutes <= 5:
		p.LockMinutes = 5
	case p.LockMinutes <= 10:
		p.LockMinutes = 10
	case p.LockMinutes <= 15:
		p.LockMinutes = 15
	default:
		p.LockMinutes = 30 // never longer: requirement A7
	}
	if !oneOf(p.Theme, "light", "dark", "system") {
		p.Theme = d.Theme
	}
	if p.FontSize == 0 {
		p.FontSize = d.FontSize
	}
	p.FontSize = clamp(p.FontSize, 10, 24)
	if p.Scrollback == 0 {
		p.Scrollback = d.Scrollback
	}
	p.Scrollback = clamp(p.Scrollback, 1000, 100000)
	if !oneOf(p.Cursor, "block", "bar", "underline") {
		p.Cursor = d.Cursor
	}
	if !oneOf(p.DockSide, "bottom", "right", "left", "top") {
		p.DockSide = d.DockSide
	}
	if p.DockSize == 0 {
		p.DockSize = d.DockSize
	}
	p.DockSize = clamp(p.DockSize, 140, 900)
	if !oneOf(p.DockTab, "telemetry", "info", "ports", "history", "notes") {
		p.DockTab = d.DockTab
	}
	switch p.KeepOpen {
	case 10, 60, 1440, -1:
	default:
		p.KeepOpen = d.KeepOpen
	}
	switch p.KeepAlive {
	case 15, 30, 60, -1:
	default:
		p.KeepAlive = d.KeepAlive
	}
	switch p.GiveUp {
	case 10, 20, 40:
	default:
		p.GiveUp = d.GiveUp
	}
	if p.XferAtATime == 0 {
		p.XferAtATime = d.XferAtATime
	}
	p.XferAtATime = clamp(p.XferAtATime, 1, 3)
	p.XferLimit = clamp(p.XferLimit, 0, 1000)
	switch p.XferHistoryDays {
	case 30, 90, 365, -1:
	default:
		p.XferHistoryDays = d.XferHistoryDays
	}
	if !oneOf(p.XferExists, "ask", "replace", "keep", "skip") {
		p.XferExists = d.XferExists
	}
	if len(p.DownloadDir) > 4096 {
		p.DownloadDir = ""
	}
	if len(p.Editor) > 512 || strings.ContainsAny(p.Editor, "\n\r\x00") {
		p.Editor = ""
	}
}

// Load reads the settings, or the defaults when none were saved yet.
func Load(v *vault.Vault) (Prefs, error) {
	p := Defaults()
	it, err := vault.Get[Prefs](v, Kind, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return p, nil
	case err != nil:
		return p, err
	}
	p = it.Value
	p.Clean()
	return p, nil
}

// Save cleans and stores the settings, and returns them as stored.
func Save(v *vault.Vault, p Prefs) (Prefs, error) {
	p.Clean()
	_, err := v.Put(Kind, id, p)
	return p, err
}
