//go:build windows

package files

import (
	"path/filepath"
	"strings"
)

// LocalName is a server's file name as Windows can keep it. Linux allows characters Windows
// refuses in names (< > : " | ? * \): each becomes its full-width look-alike (＂ for ", ： for :),
// which Windows allows, so the name stays readable. A device name (CON, NUL, COM1 …) gets a "_"
// in front, a name ending in a dot or a space a "_" after it (Windows would drop them), and a
// control character becomes "_".
func LocalName(name string) string {
	if name == "" || name == "." || name == ".." {
		return name
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 32:
			b.WriteRune('_')
		case strings.ContainsRune(`<>:"|?*\`, r):
			b.WriteRune(r - 0x21 + 0xFF01) // ASCII ! … ~ to FULLWIDTH ！ … ～
		default:
			b.WriteRune(r)
		}
	}
	s := b.String()
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") {
		s += "_"
	}
	base, _, _ := strings.Cut(s, ".")
	switch u := strings.ToUpper(strings.TrimRight(base, " ")); {
	case u == "CON" || u == "PRN" || u == "AUX" || u == "NUL" || u == "CONIN$" || u == "CONOUT$",
		len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) && strings.ContainsAny(u[3:], "123456789¹²³"):
		s = "_" + s
	}
	return s
}

// CaseBlind says this computer's names don't tell upper and lower case apart.
const CaseBlind = true

// localJoin joins a folder and names: every name after the first element (each part of a
// "/"-separated one) is made one Windows can keep (LocalName), so a download, its check and a resume
// all use the same path. A server's name can't step out of the folder: a \ in it is kept as ＼, and
// "." or ".." becomes "._" or ".._".
func localJoin(elem ...string) string {
	if len(elem) > 1 {
		e := []string{elem[0]}
		for _, x := range elem[1:] {
			for _, part := range strings.Split(x, "/") {
				if part == "." || part == ".." {
					part += "_"
				}
				e = append(e, LocalName(part))
			}
		}
		elem = e
	}
	return filepath.Join(elem...)
}
