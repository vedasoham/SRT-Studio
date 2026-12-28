// Package notes keeps one work note per server (requirements U3, U4), in the vault: encrypted, and
// sealed like the rest, so a note can't be changed outside the app without it being noticed.
//
// Nothing here deletes a note or a version by itself. Each change keeps the text before it as a
// version, at most one a minute while you type; a change made in another view since you loaded the
// note, a save that takes out much of the text, and every restore, keep one at once. Versions are never pruned. Only Delete removes them,
// and only when you choose to delete the note.
package notes

import (
	"encoding/hex"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"srtstudio/internal/secure"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

const (
	KindNote    = "note"
	KindVersion = "notever"
	// MaxSize is the largest note kept (as HTML).
	MaxSize = 2 << 20
	// Every is how often, at most, typing keeps a version.
	Every = time.Minute
)

// ErrTooBig says a note is over MaxSize.
var ErrTooBig = errors.New("This note is too long to save (over 2 MB). Split it, or take out pasted text.")

// Note is a server's note.
type Note struct {
	Server  string `json:"s"`
	HTML    string `json:"h"`
	Saved   int64  `json:"t"`           // Unix ms
	LastVer int64  `json:"v,omitempty"` // when typing last kept a version
}

// Version is the text a note had before a change.
type Version struct {
	Server string `json:"s"`
	HTML   string `json:"h"`
	At     int64  `json:"t"` // when this text was replaced (Unix ms)
	Why    string `json:"w"` // edit, other (changed in another view), restore
}

// VersionInfo is a version in the list, without its text.
type VersionInfo struct {
	ID      string `json:"id"`
	At      int64  `json:"at"`
	Why     string `json:"why"`
	Preview string `json:"preview"`
	Size    int    `json:"size"`
}

// Book reads and writes notes.
type Book struct {
	V   *vault.Vault
	Now func() time.Time
}

// mu orders the saves of every view (the Servers page and each dock), whichever Book they use.
var mu sync.Mutex

func (b *Book) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func noteID(server string) string    { return "n-" + server }
func verPrefix(server string) string { return "nv-" + server + "-" }

// Get reads a server's note and its vault version (0 when there is none yet).
func (b *Book) Get(server string) (Note, int64, error) {
	it, err := vault.Get[Note](b.V, KindNote, noteID(server))
	if errors.Is(err, store.ErrNotFound) {
		return Note{Server: server}, 0, nil
	}
	if err != nil {
		return Note{}, 0, err
	}
	return it.Value, it.Ver, nil
}

// Save stores new text for a server's note. base is the version the editor loaded: if the note
// changed since (another view), the text it has now is kept as a version first. It returns the
// note, its new vault version, and whether a version was kept.
func (b *Book) Save(server, text string, base int64) (Note, int64, bool, error) {
	text = Clean(text)
	if len(text) > MaxSize {
		return Note{}, 0, false, ErrTooBig
	}
	mu.Lock()
	defer mu.Unlock()
	cur, ver, err := b.Get(server)
	if err != nil {
		return Note{}, 0, false, err
	}
	if text == cur.HTML {
		return cur, ver, false, nil
	}
	now := b.now().UnixMilli()
	kept := false
	if cur.HTML != "" {
		why := ""
		switch {
		case base != ver:
			why = "other"
		case now-cur.LastVer >= Every.Milliseconds(), bigCut(cur.HTML, text):
			why = "edit"
		}
		if why != "" {
			if err := b.keep(server, cur.HTML, now, why); err != nil {
				return Note{}, 0, false, err
			}
			cur.LastVer, kept = now, true
		}
	}
	cur.Server, cur.HTML, cur.Saved = server, text, now
	if _, err := b.V.Put(KindNote, noteID(server), cur); err != nil {
		return Note{}, 0, kept, err
	}
	return cur, ver + 1, kept, nil
}

// bigCut says a save takes out much of the note's text (select all and type, a big block cut):
// the text before it is kept as a version even within the minute.
func bigCut(old, text string) bool {
	p, q := len(Text(old)), len(Text(text))
	cut := p - q
	return (q == 0 && p > 0) || (cut >= 20 && q < p/2) || cut > 200
}

// VersionID makes the id of a new version of a server's note, kept at at.
func VersionID(server string, at time.Time) string {
	return verPrefix(server) + strconv.FormatInt(at.UnixMilli(), 10) + "-" + hex.EncodeToString(secure.Random(3))
}

// Lock holds every note save back while a restore writes notes (Unlock after).
func Lock()   { mu.Lock() }
func Unlock() { mu.Unlock() }

func (b *Book) keep(server, text string, at int64, why string) error {
	id := VersionID(server, time.UnixMilli(at))
	_, err := b.V.Put(KindVersion, id, Version{Server: server, HTML: text, At: at, Why: why})
	return err
}

// Versions lists a server's versions, newest first.
func (b *Book) Versions(server string) ([]VersionInfo, error) {
	its, err := vault.ListPrefix[Version](b.V, KindVersion, verPrefix(server))
	if err != nil {
		return nil, err
	}
	out := make([]VersionInfo, 0, len(its))
	for _, it := range its {
		p := Text(it.Value.HTML)
		if r := []rune(p); len(r) > 90 {
			p = string(r[:90]) + "…"
		}
		out = append(out, VersionInfo{ID: it.ID, At: it.Value.At, Why: it.Value.Why, Preview: p, Size: len(it.Value.HTML)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out, nil
}

// CountVersions counts a server's versions.
func (b *Book) CountVersions(server string) (int, error) {
	return b.V.DB().CountPrefix(KindVersion, verPrefix(server))
}

// Version reads one version's text.
func (b *Book) Version(server, id string) (Version, error) {
	if !strings.HasPrefix(id, verPrefix(server)) {
		return Version{}, store.ErrNotFound
	}
	it, err := vault.Get[Version](b.V, KindVersion, id)
	if err != nil {
		return Version{}, err
	}
	return it.Value, nil
}

// Restore brings a version back. The text the note has now is kept as a version first.
func (b *Book) Restore(server, id string) (Note, int64, error) {
	v, err := b.Version(server, id)
	if err != nil {
		return Note{}, 0, err
	}
	mu.Lock()
	defer mu.Unlock()
	cur, ver, err := b.Get(server)
	if err != nil {
		return Note{}, 0, err
	}
	now := b.now().UnixMilli()
	if cur.HTML != v.HTML {
		if err := b.keep(server, cur.HTML, now, "restore"); err != nil {
			return Note{}, 0, err
		}
	}
	cur.Server, cur.HTML, cur.Saved, cur.LastVer = server, Clean(v.HTML), now, now
	if _, err := b.V.Put(KindNote, noteID(server), cur); err != nil {
		return Note{}, 0, err
	}
	return cur, ver + 1, nil
}

// Delete removes a server's note and all its versions. Only called when you choose to.
func (b *Book) Delete(server string) (int, error) {
	mu.Lock()
	defer mu.Unlock()
	es, err := b.V.DB().EntriesPrefix(KindVersion, verPrefix(server))
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, len(es)+1)
	for _, e := range es {
		ids = append(ids, e.ID)
	}
	if _, err := b.V.DB().Entry(noteID(server)); err == nil {
		ids = append(ids, noteID(server))
	}
	if err := b.V.DeleteAll(ids); err != nil {
		return 0, err
	}
	return len(es), nil
}
