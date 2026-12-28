// Command winres writes the Windows resources of SRT Studio's two programs (the icon, the
// version, and a manifest: runs as the user, sharp on every screen, long paths) as .syso files,
// which go build links into the .exe for windows/amd64. tools/build-windows.sh runs it.
//
//	go run . -icon icon.png -version 0.7.0 -out ../../gui -name "SRT Studio" -file srt-studio.exe
package main

import (
	"flag"
	"fmt"
	"image"
	_ "image/png"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func main() {
	iconPath := flag.String("icon", "", "a square PNG, 256 px or more")
	ver := flag.String("version", "0.0.0", "MAJOR.MINOR.PATCH")
	out := flag.String("out", ".", "the package folder to write rsrc_windows_amd64.syso in")
	name := flag.String("name", "SRT Studio", "the product name")
	desc := flag.String("desc", "SRT Studio", "the file description (shown in Task Manager)")
	file := flag.String("file", "srt-studio.exe", "the original file name")
	ico := flag.String("ico", "", "also write the icon as this .ico file (for the installer)")
	flag.Parse()

	rs := winres.ResourceSet{}
	f, err := os.Open(*iconPath)
	if err != nil {
		log.Fatal(err)
	}
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		log.Fatal(err)
	}
	icon, err := winres.NewIconFromResizedImage(img, []int{16, 20, 24, 32, 40, 48, 64, 256})
	if err != nil {
		log.Fatal(err)
	}
	if err := rs.SetIcon(winres.ID(1), icon); err != nil {
		log.Fatal(err)
	}
	if *ico != "" {
		w, err := os.Create(*ico)
		if err != nil {
			log.Fatal(err)
		}
		if err := icon.SaveICO(w); err != nil {
			log.Fatal(err)
		}
		w.Close()
	}

	var v [4]uint16
	for i, p := range strings.SplitN(*ver, ".", 3) {
		n, _ := strconv.Atoi(p)
		v[i] = uint16(n)
	}
	rs.SetManifest(winres.AppManifest{
		Identity:            winres.AssemblyIdentity{Name: "SRTStudio." + strings.TrimSuffix(*file, ".exe"), Version: v},
		Description:         *desc,
		Compatibility:       winres.Win10AndAbove,
		ExecutionLevel:      winres.AsInvoker,
		DPIAwareness:        winres.DPIPerMonitorV2,
		LongPathAware:       true,
		UseCommonControlsV6: true,
	})

	vi := version.Info{}
	vi.SetFileVersion(*ver)
	vi.SetProductVersion(*ver)
	for k, val := range map[string]string{
		version.ProductName: *name, version.FileDescription: *desc, version.OriginalFilename: *file,
		version.CompanyName: "SRT Studio project", version.LegalCopyright: "SRT Studio project",
		version.ProductVersion: *ver, version.FileVersion: *ver,
	} {
		if err := vi.Set(0x0409, k, val); err != nil {
			log.Fatal(err)
		}
	}
	rs.SetVersionInfo(vi)

	dst := filepath.Join(*out, "rsrc_windows_amd64.syso")
	w, err := os.Create(dst)
	if err != nil {
		log.Fatal(err)
	}
	if err := rs.WriteObject(w, winres.ArchAMD64); err != nil {
		log.Fatal(err)
	}
	if err := w.Close(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("wrote", dst)
}
