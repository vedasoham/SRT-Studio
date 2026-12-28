package vpn

import (
	"fmt"
	"path"
	"strings"
)

// On Windows the app starts OpenVPN through the service named OpenVPNServiceInteractive. Other
// VPN programs that are built on OpenVPN (Sophos Connect is one) install their own service under
// that same name, for their own use: it takes the request but never answers. So, before asking,
// the app checks that the service is OpenVPN's own: OpenVPN's installer records where openvpn.exe
// is (HKLM\SOFTWARE\OpenVPN, exe_path), and its service runs from that same folder.

// serviceProblem says why the service can't start a VPN, or nil when it is OpenVPN's own.
// binPath is the service's program line, exePath the recorded openvpn.exe ("" when none is
// recorded) and exeThere whether that file exists. With no binPath (the service isn't installed,
// or its settings can't be read) it says nothing: starting tells.
func serviceProblem(binPath, exePath string, exeThere bool) *Error {
	bin := serviceProgram(binPath)
	if bin == "" {
		return nil
	}
	if exePath != "" && exeThere && strings.EqualFold(winDir(bin), winDir(exePath)) {
		return nil
	}
	if owner := serviceOwner(bin); owner != "" {
		return &Error{
			Msg: fmt.Sprintf("This computer's OpenVPN service belongs to %s, which SRT Studio can't start VPNs through.", owner),
			Hint: fmt.Sprintf("Connect with %s, then open this server without a route (Edit server › Route). "+
				"Or uninstall %s and run the SRT Studio installer again.", owner, owner),
		}
	}
	if exePath == "" || !exeThere {
		return &Error{
			Msg:  fmt.Sprintf("This computer's OpenVPN service (in %s) has no openvpn.exe beside it.", winDir(bin)),
			Hint: "Install OpenVPN 2.6 or later from openvpn.net, or run the SRT Studio installer again.",
		}
	}
	return &Error{
		Msg:  fmt.Sprintf("This computer's OpenVPN service runs from %s, but OpenVPN is in %s.", winDir(bin), winDir(exePath)),
		Hint: "Another VPN program took OpenVPN's service. Reinstall OpenVPN 2.6 or later from openvpn.net, or run the SRT Studio installer again.",
	}
}

// serviceProgram is the program of a service's command line: quoted, or up to ".exe".
func serviceProgram(line string) string {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, `"`) {
		if p, _, ok := strings.Cut(line[1:], `"`); ok {
			return p
		}
		return strings.Trim(line, `"`)
	}
	if i := strings.Index(strings.ToLower(line), ".exe"); i >= 0 {
		return line[:i+4]
	}
	return line
}

// serviceOwner names a known VPN program by the folder its service runs from.
func serviceOwner(bin string) string {
	l := strings.ToLower(bin)
	for _, k := range []struct{ part, name string }{
		{`\sophos\`, "Sophos Connect"},
		{`\watchguard\`, "WatchGuard Mobile VPN"},
		{`\openvpn connect\`, "OpenVPN Connect"},
	} {
		if strings.Contains(l, k.part) {
			return k.name
		}
	}
	return ""
}

// winDir is the folder of a Windows path (path.Dir with backslashes).
func winDir(p string) string {
	return strings.ReplaceAll(path.Dir(strings.ReplaceAll(p, `\`, "/")), "/", `\`)
}
