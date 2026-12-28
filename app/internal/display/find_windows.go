package display

import (
	"os"
	"path/filepath"
	"strconv"
)

func find(w Want) (Command, error) {
	if w.Kind == RDP {
		p := filepath.Join(os.Getenv("SystemRoot"), "System32", "mstsc.exe")
		if !fileExists(p) {
			if q, err := lookPath("mstsc.exe"); err == nil {
				p = q
			} else {
				return Command{}, ErrNoViewer
			}
		}
		return Command{Viewer: "Remote Desktop Connection", Path: p, Args: []string{"{file}"}, File: w.ID + ".rdp", Dedicated: true}, nil
	}
	port := strconv.Itoa(w.Port)
	tiger := []string{"127.0.0.1::" + port}
	if p, err := lookPath("vncviewer.exe"); err == nil {
		return Command{Viewer: "TigerVNC viewer", Path: p, Args: tiger, Dedicated: true}, nil
	}
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if root == "" {
			continue
		}
		if p := filepath.Join(root, "TigerVNC", "vncviewer.exe"); fileExists(p) {
			return Command{Viewer: "TigerVNC viewer", Path: p, Args: tiger, Dedicated: true}, nil
		}
		if p := filepath.Join(root, "TightVNC", "tvnviewer.exe"); fileExists(p) {
			return Command{Viewer: "TightVNC viewer", Path: p, Args: []string{"-host=127.0.0.1", "-port=" + port}, Dedicated: true}, nil
		}
	}
	return Command{}, ErrNoViewer
}
