package notes

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"srtstudio/internal/secure"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

type sealer struct {
	key []byte
	st  store.SealState
}

func (s *sealer) SealKey() []byte                    { return s.key }
func (s *sealer) LoadSeal() (store.SealState, error) { return s.st, nil }
func (s *sealer) SaveSeal(st store.SealState) error  { s.st = st; return nil }

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }

func book(t *testing.T) (*Book, *clock) {
	db, err := store.Open(filepath.Join(t.TempDir(), "rc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetSealer(&sealer{key: secure.Random(32)})
	c := &clock{t: time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)}
	return &Book{V: vault.New(db, secure.Random(32)), Now: c.now}, c
}

func TestCleanKeepsTheEditorsMarkupOnly(t *testing.T) {
	cases := map[string]string{
		`<p><b>Bold</b> <i>it</i> <u>u</u><br></p>`:                        `<p><b>Bold</b> <i>it</i> <u>u</u><br></p>`,
		`<span style="font-size: 17px; color: rgb(179, 54, 95);">x</span>`: `<span style="font-size: 17px; color: rgb(179, 54, 95)">x</span>`,
		`<span style="background-color: #FFF1A8">hi</span>`:                `<span style="background-color: #FFF1A8">hi</span>`,
		`<span class="mono">~/models</span>`:                               `<span class="mono">~/models</span>`,
		`<script>alert(1)</script>after`:                                   `after`,
		`<img src=x onerror="alert(1)">text`:                               `text`,
		`<p onclick="go()">a <a href="javascript:x()">link</a></p>`:        `<p>a link</p>`,
		`<span style="background:url(javascript:x)">u</span>`:              `<span>u</span>`,
		`<span style="color: red; position: fixed">c</span>`:               `<span style="color: red">c</span>`,
		`<style>body{display:none}</style><div>d</div>`:                    `<div>d</div>`,
		`<svg><script>x</script></svg>ok`:                                  `ok`,
		`1 < 2 & "q"`:                                                      `1 &lt; 2 &amp; &#34;q&#34;`,
		`<span class="evil">e</span>`:                                      `<span>e</span>`,
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q)\n got %q\nwant %q", in, got, want)
		}
	}
	if Clean(Clean(`<p><b>x</b></p>`)) != `<p><b>x</b></p>` {
		t.Error("cleaning twice changes it")
	}
}

func TestSaveKeepsAVersionAtMostOnceAMinute(t *testing.T) {
	b, c := book(t)
	n, ver, err := b.Get("s1")
	if err != nil || n.HTML != "" || ver != 0 {
		t.Fatalf("empty note: %+v %d %v", n, ver, err)
	}
	_, ver, kept, err := b.Save("s1", "<p>one</p>", ver)
	if err != nil || kept {
		t.Fatalf("first save: kept=%v %v", kept, err) // nothing before it to keep
	}
	for i, txt := range []string{"<p>two</p>", "<p>three</p>"} {
		c.add(10 * time.Second)
		_, ver, kept, err = b.Save("s1", txt, ver)
		if err != nil {
			t.Fatal(err)
		}
		if kept != (i == 0) {
			t.Fatalf("save %d: kept=%v", i, kept) // "one" is kept; "two" isn't, a minute hasn't passed
		}
	}
	c.add(time.Minute)
	if _, ver, kept, err = b.Save("s1", "<p>four</p>", ver); err != nil || !kept {
		t.Fatalf("after a minute: kept=%v %v", kept, err)
	}
	vs, err := b.Versions("s1")
	if err != nil || len(vs) != 2 || vs[0].Preview != "three" || vs[1].Preview != "one" || vs[0].Why != "edit" {
		t.Fatalf("versions: %+v %v", vs, err)
	}
	if n, _ := b.CountVersions("s1"); n != 2 {
		t.Fatalf("count %d", n)
	}
	// the same text again changes nothing
	if _, v2, kept, _ := b.Save("s1", "<p>four</p>", ver); kept || v2 != ver {
		t.Fatal("an unchanged save wrote")
	}
}

func TestAChangeFromAnotherViewIsKept(t *testing.T) {
	b, c := book(t)
	_, ver, _, _ := b.Save("s1", "<p>base</p>", 0)
	_, _, _, _ = b.Save("s1", "<p>base</p>", ver)
	c.add(time.Second)
	// the dock saved meanwhile
	_, _, _, _ = b.Save("s1", "<p>from the dock</p>", ver)
	c.add(time.Second)
	// the Servers page still has ver: its text wins, but the dock's is kept
	n, _, kept, err := b.Save("s1", "<p>from the page</p>", ver)
	if err != nil || !kept || n.HTML != "<p>from the page</p>" {
		t.Fatalf("kept=%v %v %+v", kept, err, n)
	}
	vs, _ := b.Versions("s1")
	if len(vs) == 0 || vs[0].Preview != "from the dock" || vs[0].Why != "other" {
		t.Fatalf("%+v", vs)
	}
}

func TestRestoreKeepsTheCurrentTextFirst(t *testing.T) {
	b, c := book(t)
	_, ver, _, _ := b.Save("s1", "<p>old</p>", 0)
	c.add(2 * time.Minute)
	_, _, _, _ = b.Save("s1", "<p>new</p>", ver)
	vs, _ := b.Versions("s1")
	if len(vs) != 1 {
		t.Fatalf("%+v", vs)
	}
	c.add(time.Second)
	n, _, err := b.Restore("s1", vs[0].ID)
	if err != nil || n.HTML != "<p>old</p>" {
		t.Fatalf("%v %+v", err, n)
	}
	vs, _ = b.Versions("s1")
	if len(vs) != 2 || vs[0].Preview != "new" || vs[0].Why != "restore" {
		t.Fatalf("after restore: %+v", vs)
	}
	// another server's version can't be read through this one
	if _, err := b.Version("s2", vs[0].ID); err == nil {
		t.Fatal("read another server's version")
	}
}

func TestNotesStayApartAndDeleteOnlyRemovesOne(t *testing.T) {
	b, c := book(t)
	_, v1, _, _ := b.Save("s1", "<p>a</p>", 0)
	_, v2, _, _ := b.Save("s2", "<p>b</p>", 0)
	c.add(2 * time.Minute)
	_, _, _, _ = b.Save("s1", "<p>a2</p>", v1)
	_, _, _, _ = b.Save("s2", "<p>b2</p>", v2)
	n, err := b.Delete("s1")
	if err != nil || n != 1 {
		t.Fatalf("delete: %d %v", n, err)
	}
	if got, ver, _ := b.Get("s1"); got.HTML != "" || ver != 0 {
		t.Fatal("s1's note is still there")
	}
	if vs, _ := b.Versions("s1"); len(vs) != 0 {
		t.Fatal("s1's versions are still there")
	}
	if got, _, _ := b.Get("s2"); got.HTML != "<p>b2</p>" {
		t.Fatal("s2's note changed")
	}
	if vs, _ := b.Versions("s2"); len(vs) != 1 {
		t.Fatal("s2's versions changed")
	}
}

func TestSaveCleansAndRefusesHuge(t *testing.T) {
	b, _ := book(t)
	n, _, _, err := b.Save("s1", `<p>ok<script>x()</script></p>`, 0)
	if err != nil || n.HTML != "<p>ok</p>" {
		t.Fatalf("%v %q", err, n.HTML)
	}
	if _, _, _, err := b.Save("s1", strings.Repeat("x", MaxSize+1), 1); err != ErrTooBig {
		t.Fatalf("huge: %v", err)
	}
}

func TestABigCutKeepsAVersionWithinTheMinute(t *testing.T) {
	b, c := book(t)
	_, ver, _, _ := b.Save("s1", "<p>start</p>", 0)
	c.add(10 * time.Second)
	block := "<p>start</p><p>" + strings.Repeat("pasted line ", 40) + "</p>"
	_, ver, kept, _ := b.Save("s1", block, ver)
	if !kept {
		t.Fatal("the first change after the first save keeps a version") // LastVer was 0
	}
	c.add(10 * time.Second)
	_, ver, kept, _ = b.Save("s1", block+"<p>more</p>", ver)
	if kept {
		t.Fatal("typing within the minute kept a version")
	}
	c.add(10 * time.Second)
	// select all and a key, within the minute: the pasted block must not be lost
	if _, ver, kept, _ = b.Save("s1", "<p>x</p>", ver); !kept {
		t.Fatal("a big cut didn't keep a version")
	}
	vs, _ := b.Versions("s1")
	if len(vs) == 0 || !strings.Contains(vs[0].Preview, "pasted line") || vs[0].Why != "edit" {
		t.Fatalf("%+v", vs)
	}
	c.add(time.Second)
	// emptied: kept too
	if _, ver, kept, _ = b.Save("s1", "", ver); !kept {
		t.Fatal("emptying the note didn't keep a version")
	}
	// small cuts don't
	c.add(2 * time.Minute)
	_, ver, _, _ = b.Save("s1", "<p>hello there</p>", ver)
	c.add(time.Second)
	_, ver, _, _ = b.Save("s1", "<p>hello there, you</p>", ver) // a minute since the last: kept
	c.add(time.Second)
	if _, _, kept, _ = b.Save("s1", "<p>hello</p>", ver); kept {
		t.Fatal("a small cut kept a version")
	}
}
