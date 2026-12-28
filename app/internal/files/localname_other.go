//go:build !windows

package files

import "path/filepath"

// LocalName is a server's file name as this computer can keep it: as it is.
func LocalName(name string) string { return name }

// CaseBlind says this computer's names don't tell upper and lower case apart.
const CaseBlind = false

func localJoin(elem ...string) string { return filepath.Join(elem...) }
