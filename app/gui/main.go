//go:build desktop

// Command srt-studio is the SRT Studio window. It has the same gates as srt (the PIN
// at every start, the password every 3 or 4 days), the saved servers, and terminals in tabs drawn by
// xterm.js. Built with the tags desktop,production,webkit2_41 (see tools/build-gui.sh).
package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	goruntime "runtime"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"srtstudio/internal/account"
	"srtstudio/internal/core"
	"srtstudio/internal/private"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// WebKitGTK's DMA-BUF renderer can leave the window blank with NVIDIA's driver (a known WebKitGTK
	// issue). When that driver is loaded, use the older path, unless it was chosen already.
	if goruntime.GOOS == "linux" && os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		if _, err := os.Stat("/proc/driver/nvidia"); err == nil {
			os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
		}
	}
	// the data folder is private before anything (WebView2's own files among them) is written in it
	_ = private.Dir(core.DataDir())
	a := newApp()
	// A reset link from the email starts the app as `srt-studio srtstudio://reset/…`. When a
	// window is already open for this data folder, the link goes to it and this start ends.
	link := ""
	for _, arg := range os.Args[1:] {
		if _, ok := account.ParseLink(arg); ok {
			link = arg
			break
		}
	}
	if singleWindow(link, a.secondStart) {
		return
	}
	if link != "" {
		a.openLink(link) // shown once the page has started
	}
	err := wails.Run(&options.App{
		Title:            "SRT Studio - Secure Remote Tunneling",
		Width:            1240,
		Height:           780,
		MinWidth:         860,
		MinHeight:        540,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 236, G: 232, B: 244, A: 255},
		OnStartup:        a.startup,
		OnShutdown:       a.shutdown,
		OnBeforeClose:    a.beforeClose,
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true},
		Bind:             []interface{}{a},
		Linux: &linux.Options{
			// the window's class; the same name is set earlier for WebKit's folders (prgname_linux.go)
			ProgramName:      "srt-studio-window",
			WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand,
		},
		Windows: &windows.Options{
			// WebView2 keeps its cache and storage in the app's private data folder, one per profile
			WebviewUserDataPath: filepath.Join(core.DataDir(), "webview"),
			DisablePinchZoom:    true,
			Theme:               windows.SystemDefault,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
