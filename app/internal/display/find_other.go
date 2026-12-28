//go:build !windows

package display

import (
	"path/filepath"
	"strconv"
)

// remminaPlugin reports whether Remmina's plugin for kind is installed (Ubuntu packages them
// apart): next to the program (a Remmina in /usr/local or elsewhere), or in the system's folders.
var remminaPlugin = func(remmina, kind string) bool {
	near := filepath.Join(filepath.Dir(remmina), "..", "lib", "remmina", "plugins")
	for _, dir := range []string{near, "/usr/lib/x86_64-linux-gnu/remmina/plugins", "/usr/lib/aarch64-linux-gnu/remmina/plugins",
		"/usr/lib/remmina/plugins", "/usr/lib64/remmina/plugins"} {
		if fileExists(dir + "/remmina-plugin-" + kind + ".so") {
			return true
		}
	}
	return false
}

func find(w Want) (Command, error) {
	if p, err := lookPath("remmina"); err == nil && remminaPlugin(p, w.Kind) {
		return Command{Viewer: "Remmina", Path: p, Args: []string{"-c", "{file}"}, File: w.ID + ".remmina"}, nil
	}
	if w.Kind == VNC {
		if p, err := lookPath("vncviewer"); err == nil { // TigerVNC: host::port
			return Command{Viewer: "TigerVNC viewer", Path: p, Args: []string{"127.0.0.1::" + strconv.Itoa(w.Port)}, Dedicated: true}, nil
		}
	}
	return Command{}, ErrNoViewer
}
