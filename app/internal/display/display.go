// Package display opens a server's remote desktop (RDP or VNC) in this computer's own viewer:
// Remmina or TigerVNC on Ubuntu, Remote Desktop Connection (mstsc) or TigerVNC/TightVNC on Windows.
// The viewer only ever reaches 127.0.0.1: the app's SSH tunnel carries the desktop to the server.
// No password goes to the viewer: it asks for it, and Remmina is told not to keep it.
package display

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// Kinds, as servers.Display has them.
const (
	RDP = "rdp"
	VNC = "vnc"
)

// Want is what to open.
type Want struct {
	Kind  string // rdp or vnc
	Title string // the server's name, for the viewer's window
	User  string // the desktop's login, when known (RDP)
	Port  int    // the tunnel's port on 127.0.0.1
	ID    string // the server's id: names the connection file
}

// Command is a viewer, ready to start.
type Command struct {
	Viewer    string   // Remmina, Remote Desktop Connection, TigerVNC viewer, TightVNC viewer
	Path      string   // the program
	Args      []string // its arguments
	File      string   // the connection file it reads, when it has one
	Dedicated bool     // the process is this display's alone: stopping it closes only this display
}

// ErrNoViewer: nothing here can show this kind of desktop.
var ErrNoViewer = errors.New("no viewer")

// lookPath finds a program (tests replace it).
var lookPath = exec.LookPath

// Plan picks the viewer and writes its connection file into dir, a private folder.
func Plan(w Want, dir string) (Command, error) {
	if w.Kind != RDP && w.Kind != VNC {
		return Command{}, fmt.Errorf("unknown desktop kind %q", w.Kind)
	}
	if w.Port < 1 || w.Port > 65535 {
		return Command{}, fmt.Errorf("bad port %d", w.Port)
	}
	c, err := find(w)
	if err != nil {
		return Command{}, err
	}
	if c.File == "" {
		return c, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Command{}, err
	}
	var data []byte
	switch filepath.Ext(c.File) {
	case ".remmina":
		data = []byte(Remmina(w))
	case ".rdp":
		data = RDPFile(w)
	}
	c.File = filepath.Join(dir, c.File)
	if err := os.WriteFile(c.File, data, 0o600); err != nil {
		return Command{}, err
	}
	for i := range c.Args {
		if c.Args[i] == "{file}" {
			c.Args[i] = c.File
		}
	}
	return c, nil
}

// NoViewerHelp says what to install.
func NoViewerHelp(kind, goos string) string {
	switch {
	case goos == "windows" && kind == VNC:
		return "No VNC viewer here. Install TigerVNC (tigervnc.org) or TightVNC, then try again."
	case goos == "windows":
		return "Remote Desktop Connection (mstsc.exe) isn't on this PC."
	case kind == VNC:
		return "No VNC viewer here. Install one: sudo apt install remmina remmina-plugin-vnc"
	}
	return "No RDP viewer here. Install Remmina: sudo apt install remmina remmina-plugin-rdp"
}

// clean keeps one plain line: no control characters.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// Remmina is a .remmina connection file. The password is left out and Remmina may not keep it.
func Remmina(w Want) string {
	proto := "RDP"
	if w.Kind == VNC {
		proto = "VNC"
	}
	var b strings.Builder
	b.WriteString("[remmina]\n")
	fmt.Fprintf(&b, "name=%s (SRT Studio)\n", clean(w.Title))
	b.WriteString("group=SRT Studio\n")
	fmt.Fprintf(&b, "protocol=%s\n", proto)
	fmt.Fprintf(&b, "server=127.0.0.1:%d\n", w.Port)
	if w.User != "" {
		fmt.Fprintf(&b, "username=%s\n", clean(w.User))
	}
	b.WriteString("password=\n")
	b.WriteString("disablepasswordstoring=1\n")
	if w.Kind == RDP {
		b.WriteString("resolution_mode=2\n") // follow the window's size
		b.WriteString("scale=2\n")
	}
	return b.String()
}

// RDPFile is a .rdp file for Remote Desktop Connection, in UTF-16 as it writes them itself. It asks
// for the password at each start.
func RDPFile(w Want) []byte {
	lines := []string{
		fmt.Sprintf("full address:s:127.0.0.1:%d", w.Port),
		"prompt for credentials:i:1",
		"authentication level:i:2",
		"screen mode id:i:1",
		"dynamic resolution:i:1",
		"redirectclipboard:i:1",
		"redirectdrives:i:0",
		"redirectprinters:i:0",
		"redirectsmartcards:i:0",
	}
	if w.User != "" {
		lines = append(lines, "username:s:"+clean(w.User))
	}
	text := strings.Join(lines, "\r\n") + "\r\n"
	u := utf16.Encode([]rune(text))
	out := []byte{0xff, 0xfe}
	for _, c := range u {
		out = append(out, byte(c), byte(c>>8))
	}
	return out
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
