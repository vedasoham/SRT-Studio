//go:build desktop && linux

package main

/*
#cgo pkg-config: glib-2.0
#cgo webkit2_41 pkg-config: webkit2gtk-4.1
#cgo !webkit2_41 pkg-config: webkit2gtk-4.0
#include <glib.h>
#include <webkit2/webkit2.h>
static void rc_set_prgname(void) { g_set_prgname("srt-studio-window"); }
static gboolean rc_cache_model(gpointer data) {
	webkit_web_context_set_cache_model(webkit_web_context_get_default(), WEBKIT_CACHE_MODEL_DOCUMENT_VIEWER);
	return G_SOURCE_REMOVE;
}
static void rc_schedule_cache_model(void) { g_idle_add(rc_cache_model, NULL); }
*/
import "C"

// WebKit names its own folders (in ~/.local/share and ~/.cache) after the program, and Wails sets the
// program name only once the web view exists. Setting it before anything starts keeps WebKit's files
// apart from the data folder (~/.local/share/srt-studio).
//
// The window is one local page that never navigates, so WebKit's caches are turned off (the
// "document viewer" cache model): less memory, and nothing of the page is cached on disk. It is set
// on GTK's main loop once that runs, where WebKit expects it.
func init() {
	C.rc_set_prgname()
	C.rc_schedule_cache_model()
}
