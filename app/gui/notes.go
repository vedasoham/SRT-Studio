//go:build desktop

package main

import (
	"errors"
	"fmt"

	"srtstudio/internal/account"
	"srtstudio/internal/notes"
	"srtstudio/internal/servers"
	"srtstudio/internal/vault"
)

// NoteView is a server's note as an editor loads it.
type NoteView struct {
	Server   string `json:"server"`
	HTML     string `json:"html"`
	Saved    int64  `json:"saved"`    // Unix ms; 0 if never written
	Ver      int64  `json:"ver"`      // pass it back to SaveNote
	Versions int    `json:"versions"` // earlier versions kept
	Kept     bool   `json:"kept"`     // this save kept a version
}

func (a *App) noteBook() (*notes.Book, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	return &notes.Book{V: s.Vault}, nil
}

func (a *App) noteView(b *notes.Book, server string, n notes.Note, ver int64, kept bool) NoteView {
	c, _ := b.CountVersions(server)
	return NoteView{Server: server, HTML: n.HTML, Saved: n.Saved, Ver: ver, Versions: c, Kept: kept}
}

// serverName names a saved server for the log ("" if it isn't saved any more: its note stays).
func (a *App) serverName(id string) string {
	s, err := a.unlocked()
	if err != nil {
		return ""
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, id)
	if err != nil {
		return ""
	}
	return it.Value.Name
}

// Note reads a server's note.
func (a *App) Note(serverID string) (*NoteView, error) {
	b, err := a.noteBook()
	if err != nil {
		return nil, err
	}
	n, ver, err := b.Get(serverID)
	if err != nil {
		return nil, err
	}
	v := a.noteView(b, serverID, n, ver, false)
	return &v, nil
}

// SaveNote saves a note's text. ver is the version the editor loaded; view names the editor
// ("page" or a tab id), so the other views know to reload.
func (a *App) SaveNote(serverID, html string, ver int64, view string) (*NoteView, error) {
	b, err := a.noteBook()
	if err != nil {
		return nil, err
	}
	n, nv, kept, err := b.Save(serverID, html, ver)
	if err != nil {
		return nil, err
	}
	v := a.noteView(b, serverID, n, nv, kept)
	if nv != ver {
		a.emit("note:saved", map[string]any{"server": serverID, "ver": nv, "view": view})
	}
	return &v, nil
}

// NoteVersions lists a note's earlier versions, newest first.
func (a *App) NoteVersions(serverID string) ([]notes.VersionInfo, error) {
	b, err := a.noteBook()
	if err != nil {
		return nil, err
	}
	return b.Versions(serverID)
}

// NoteVersion reads one earlier version's text, to look at before restoring it.
func (a *App) NoteVersion(serverID, id string) (string, error) {
	b, err := a.noteBook()
	if err != nil {
		return "", err
	}
	v, err := b.Version(serverID, id)
	if err != nil {
		return "", errors.New("That version can't be read.")
	}
	return notes.Clean(v.HTML), nil
}

// RestoreNote brings an earlier version back; the text it replaces is kept as a version first.
func (a *App) RestoreNote(serverID, id, view string) (*NoteView, error) {
	b, err := a.noteBook()
	if err != nil {
		return nil, err
	}
	n, ver, err := b.Restore(serverID, id)
	if err != nil {
		return nil, err
	}
	if s, err := a.unlocked(); err == nil {
		s.Log.Info("app", a.serverName(serverID), "Restored an earlier version of the note (the text before it is kept as a version)")
	}
	a.emit("note:saved", map[string]any{"server": serverID, "ver": ver, "view": view})
	v := a.noteView(b, serverID, n, ver, true)
	return &v, nil
}

// DeleteNote deletes a server's note and every version of it, after the PIN (requirement U4: only
// you can delete a note). Wrong PINs count as at the lock screen.
func (a *App) DeleteNote(serverID, pin string) RevealResult {
	s, err := a.unlocked()
	if err != nil {
		return RevealResult{Msg: err.Error()}
	}
	if !sixDigits(pin) {
		return RevealResult{Msg: "Use 6 digits."}
	}
	if err := a.core.Acct.CheckPIN(pin); err != nil {
		var wpin *account.WrongPINError
		switch {
		case errors.As(err, &wpin):
			return RevealResult{Msg: wpin.Error()}
		case errors.Is(err, account.ErrSignInEnded):
			a.pinsEnded(err)
			return RevealResult{Msg: err.Error(), SignOut: true}
		}
		return RevealResult{Msg: err.Error()}
	}
	b := &notes.Book{V: s.Vault}
	n, err := b.Delete(serverID)
	if err != nil {
		return RevealResult{Msg: err.Error()}
	}
	s.Log.Info("app", a.serverName(serverID), fmt.Sprintf("Deleted the note and its %s (PIN given)", plural(n, "earlier version")))
	a.emit("note:saved", map[string]any{"server": serverID, "ver": 0, "view": ""})
	return RevealResult{}
}
