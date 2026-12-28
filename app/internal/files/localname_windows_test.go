package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalNameOnWindows(t *testing.T) {
	for in, want := range map[string]string{
		`it's "odd" name.txt`: `it's ＂odd＂ name.txt`, "a:b|c?.log": "a：b｜c？.log", `x\y*<z>`: `x＼y＊＜z＞`,
		"CON": "_CON", "nul.txt": "_nul.txt", "com1.tar.gz": "_com1.tar.gz", "COM10": "COM10", "console": "console",
		"dots...": "dots..._", "space ": "space _", "tab\there": "tab_here", "plain.txt": "plain.txt", "..": "..",
	} {
		if got := LocalName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	d := t.TempDir()
	p := Local{}.Join(d, "runs", `it's "odd" name.txt`)
	if p != filepath.Join(d, "runs", `it's ＂odd＂ name.txt`) {
		t.Fatal(p)
	}
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestServerNamesStayInsideTheFolder(t *testing.T) {
	d := `C:\Users\you\Downloads`
	for _, c := range []struct {
		elem []string
		want string
	}{
		{[]string{d, `..\..\AppData\x.bat`}, d + `\..＼..＼AppData＼x.bat`},
		{[]string{d, "dir", `..\..\..\evil.bat`}, d + `\dir\..＼..＼..＼evil.bat`},
		{[]string{d, "runs/a:b/c.txt"}, d + `\runs\a：b\c.txt`},
		{[]string{d, "runs/../x"}, d + `\runs\.._\x`},
		{[]string{d, ".."}, d + `\.._`},
	} {
		if got := (Local{}).Join(c.elem...); got != c.want {
			t.Errorf("%q: %q, want %q", c.elem, got, c.want)
		}
	}
}
