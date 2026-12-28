//go:build desktop && linux

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Reset links (srtstudio://reset/…) open the app through a desktop entry that names it as the
// handler of the srtstudio scheme. RegisterLinks writes it to ~/.local/share/applications, with
// an icon, when you choose to in Settings.

const desktopID = "srt-studio.desktop"

func dataHome() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share")
}

// linksOpenApp says whether reset links open this app.
func linksOpenApp() bool {
	out, err := exec.Command("xdg-mime", "query", "default", "x-scheme-handler/srtstudio").Output()
	return err == nil && strings.TrimSpace(string(out)) == desktopID
}

// execArg writes a path as the first word of a desktop entry's Exec line. A plain path goes in as it
// is, which every launcher reads: xdg-open without a desktop (and some others) split the line at
// spaces and keep any quotes. A path with a space or another reserved character is quoted and
// escaped, as the Desktop Entry spec says.
func execArg(p string) string {
	if !strings.ContainsAny(p, " \t\n\"'\\><~|&;$*?#()`%") {
		return p
	}
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`)
	return `"` + r.Replace(p) + `"`
}

const desktopEntry = `[Desktop Entry]
Type=Application
Name=SRT Studio - Secure Remote Tunneling
GenericName=SSH terminal and file transfer
Comment=Secure Remote Tunneling — your servers and VPNs, behind a PIN
Exec=%s %%u
Icon=srt-studio
Terminal=false
Categories=Network;RemoteAccess;
Keywords=ssh;sftp;terminal;vpn;
MimeType=x-scheme-handler/srtstudio;
StartupWMClass=srt-studio-window
`

//go:embed icon.png
var iconPNG []byte

func registerLinks() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("this program's path can't be found: %w", err)
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	apps := filepath.Join(dataHome(), "applications")
	icons := filepath.Join(dataHome(), "icons", "hicolor", "256x256", "apps")
	for _, d := range []string{apps, icons} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := writeFile(filepath.Join(icons, "srt-studio.png"), iconPNG); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(apps, desktopID), []byte(fmt.Sprintf(desktopEntry, execArg(exe)))); err != nil {
		return err
	}
	_ = exec.Command("update-desktop-database", apps).Run() // optional
	if out, err := exec.Command("xdg-mime", "default", desktopID, "x-scheme-handler/srtstudio").CombinedOutput(); err != nil {
		var ee *exec.Error
		if errors.As(err, &ee) {
			return errors.New("xdg-mime isn't installed (package xdg-utils), so links can't be set to open the app")
		}
		return fmt.Errorf("xdg-mime: %s", strings.TrimSpace(string(out)))
	}
	if !linksOpenApp() {
		return errors.New("the desktop still doesn't send srtstudio links to this app")
	}
	return nil
}

func writeFile(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// the app's mark: a soft ring in the route colours around a prompt
const iconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128">
<rect x="6" y="6" width="116" height="116" rx="28" fill="#F4F2FA"/>
<g fill="none" stroke-width="14" stroke-linecap="round">
<path d="M64 24a40 40 0 0 1 34.6 20" stroke="#5CC08F"/>
<path d="M104 64a40 40 0 0 1-20 34.6" stroke="#6CB2EA"/>
<path d="M64 104a40 40 0 0 1-34.6-20" stroke="#EC84A8"/>
<path d="M24 64a40 40 0 0 1 20-34.6" stroke="#F2A066"/>
</g>
<path d="M52 54l12 10-12 10M68 76h12" fill="none" stroke="#5341C0" stroke-width="7" stroke-linecap="round" stroke-linejoin="round"/>
</svg>
`
