//go:build desktop

package main

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"srtstudio/internal/account"
	"srtstudio/internal/backup"
	"srtstudio/internal/core"
	"srtstudio/internal/files"
	"srtstudio/internal/notes"
	"srtstudio/internal/prefs"
	"srtstudio/internal/private"
	"srtstudio/internal/secure"
	"srtstudio/internal/servers"
	"srtstudio/internal/vault"
)

// Export and back-up (requirement U6): usage as CSV, notes as Markdown files, and an encrypted
// back-up for moving to a new computer. Anything that takes vault data out of the app asks for the PIN.

// PickPath shows the system's file chooser. kind is csv, backup (both to save), open-backup or
// folder. It returns "" when you cancel.
func (a *App) PickPath(kind, name string) (string, error) {
	if _, err := a.unlocked(); err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	switch kind {
	case "csv":
		return runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Export usage", DefaultFilename: name,
			DefaultDirectory: home, Filters: []runtime.FileFilter{{DisplayName: "CSV (*.csv)", Pattern: "*.csv"}}})
	case "backup":
		return runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Save the back-up", DefaultFilename: name,
			DefaultDirectory: home, Filters: []runtime.FileFilter{{DisplayName: "SRT Studio back-up (*.rcbackup)", Pattern: "*.rcbackup"}}})
	case "open-backup":
		return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Restore from a back-up", DefaultDirectory: home,
			Filters: []runtime.FileFilter{{DisplayName: "SRT Studio back-up (*.rcbackup)", Pattern: "*.rcbackup"}}})
	case "folder":
		return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Export notes to", DefaultDirectory: home,
			CanCreateDirectories: true})
	}
	return "", errors.New("unknown chooser")
}

// pinOK checks the PIN like the lock screen does: wrong ones count, and the 5th ends the sign-in.
func (a *App) pinOK(pin string) (string, bool, bool) {
	if !sixDigits(pin) {
		return "Use 6 digits.", false, false
	}
	if err := a.core.Acct.CheckPIN(pin); err != nil {
		var wpin *account.WrongPINError
		switch {
		case errors.As(err, &wpin):
			return wpin.Error(), false, false
		case errors.Is(err, account.ErrSignInEnded):
			a.pinsEnded(err)
			return err.Error(), true, false
		}
		return err.Error(), false, false
	}
	return "", false, true
}

// ExportResult is the answer to an export, a back-up or a restore.
type ExportResult struct {
	Field   string         `json:"field,omitempty"`
	Msg     string         `json:"msg,omitempty"`
	SignOut bool           `json:"signOut,omitempty"`
	Path    string         `json:"path,omitempty"`
	Count   int            `json:"count"`
	Counts  map[string]int `json:"counts,omitempty"`
	Notes   []string       `json:"notes,omitempty"` // what to do next
}

// writeWhole writes a file whole: into a new file next to it, renamed into place once complete, so
// a file chosen to be replaced is never left half written.
func writeWhole(p string, data []byte, mode os.FileMode) error {
	tmp := p + ".rc-" + newID()[:8]
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// withExt adds ext to a chosen file name that lacks it. The save dialog asked about replacing the
// name without it, so a file that is there under the new name is kept: this one gets "name (2).ext".
func withExt(p, ext string) (string, error) {
	if strings.HasSuffix(strings.ToLower(p), ext) {
		return p, nil
	}
	p += ext
	if _, err := os.Lstat(p); err != nil {
		return p, nil
	}
	name, err := files.FreeName(files.Local{}, filepath.Dir(p), filepath.Base(p))
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), name), nil
}

// ExportUsage writes every session of a server (or of all servers, for "") as CSV.
func (a *App) ExportUsage(serverID, path string) ExportResult {
	s, err := a.unlocked()
	if err != nil {
		return ExportResult{Msg: err.Error()}
	}
	if path == "" || !filepath.IsAbs(path) {
		return ExportResult{Msg: "Choose where to save it."}
	}
	if path, err = withExt(path, ".csv"); err != nil {
		return ExportResult{Msg: "It can't be saved there: " + err.Error()}
	}
	rows, err := s.DB.Usage(serverID, 0, time.Now().Add(time.Hour).UnixMilli())
	if err != nil {
		return ExportResult{Msg: err.Error()}
	}
	names := map[string]string{}
	if all, err := s.Book.Servers(); err == nil {
		for _, it := range all {
			names[it.ID] = it.Value.Name
		}
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"Server", "Started", "Ended", "Length (min)", "In use (min)", "How it ended"})
	t := func(ms int64) string {
		if ms == 0 {
			return ""
		}
		return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
	}
	for _, r := range rows {
		name := names[r.Server]
		if name == "" {
			name = "(removed server)"
		}
		length := ""
		if r.Ended > 0 {
			length = fmt.Sprintf("%.1f", float64(r.Ended-r.Started)/60000)
		}
		how := r.Reason
		if r.Ended == 0 {
			how = "still open, or the app stopped"
		}
		_ = w.Write([]string{csvSafe(name), t(r.Started), t(r.Ended), length, fmt.Sprintf("%.1f", float64(r.Used)/60), how})
	}
	w.Flush()
	if err := writeWhole(path, b.Bytes(), 0o600); err != nil {
		return ExportResult{Msg: "It can't be saved there: " + err.Error()}
	}
	who := "all servers"
	if serverID != "" {
		who = a.serverName(serverID)
	}
	s.Log.Info("app", "", fmt.Sprintf("Exported %s of %s as CSV", plural(len(rows), "session"), who))
	return ExportResult{Path: path, Count: len(rows)}
}

// csvSafe keeps a spreadsheet from reading a name as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ExportNotes writes every note as a Markdown file, in a new folder inside dir. The PIN first:
// the files are readable by anyone with this computer account.
func (a *App) ExportNotes(dir, pin string) ExportResult {
	s, err := a.unlocked()
	if err != nil {
		return ExportResult{Msg: err.Error()}
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return ExportResult{Msg: "Choose a folder."}
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ExportResult{Msg: "That folder isn't there."}
	}
	if msg, out, ok := a.pinOK(pin); !ok {
		return ExportResult{Field: "pin", Msg: msg, SignOut: out}
	}
	all, err := vault.List[notes.Note](s.Vault, notes.KindNote)
	if err != nil {
		return ExportResult{Msg: err.Error()}
	}
	base := "SRT Studio notes " + time.Now().Format("2006-01-02")
	folder := filepath.Join(dir, base)
	for i := 2; ; i++ {
		if _, err := os.Stat(folder); errors.Is(err, os.ErrNotExist) {
			break
		}
		folder = filepath.Join(dir, fmt.Sprintf("%s (%d)", base, i))
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		return ExportResult{Msg: "The folder can't be made there: " + err.Error()}
	}
	if err := private.Dir(folder); err != nil {
		return ExportResult{Msg: "The folder can't be made private: " + err.Error()}
	}
	used := map[string]bool{}
	n := 0
	for _, it := range all {
		server := strings.TrimPrefix(it.ID, "n-")
		name := a.serverName(server)
		if name == "" {
			name = "removed server " + server[:min(6, len(server))]
		}
		if strings.TrimSpace(notes.Text(it.Value.HTML)) == "" {
			continue
		}
		file := safeFile(name)
		for i := 2; used[strings.ToLower(file)]; i++ {
			file = fmt.Sprintf("%s (%d)", safeFile(name), i)
		}
		used[strings.ToLower(file)] = true
		body := "# " + name + "\n\n_Saved " + time.UnixMilli(it.Value.Saved).Format("2 Jan 2006 15:04") + "_\n\n" + notes.Markdown(it.Value.HTML)
		if err := os.WriteFile(filepath.Join(folder, file+".md"), []byte(body), 0o600); err != nil {
			return ExportResult{Msg: "A note can't be written: " + err.Error(), Path: folder, Count: n}
		}
		n++
	}
	s.Log.Info("app", "", fmt.Sprintf("Exported %s as Markdown files to %s (PIN given)", plural(n, "note"), folder))
	return ExportResult{Path: folder, Count: n}
}

// safeFile makes a name usable as a file name on Linux and Windows.
func safeFile(n string) string {
	n = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, strings.TrimSpace(n))
	n = strings.Trim(n, ". ")
	if n == "" {
		n = "note"
	}
	// a device name on Windows (CON, NUL.txt, COM1 …) gets a "_" in front, wherever it is made
	base, _, _ := strings.Cut(n, ".")
	switch u := strings.ToUpper(strings.TrimRight(base, " ")); {
	case u == "CON" || u == "PRN" || u == "AUX" || u == "NUL",
		len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) && u[3] >= '1' && u[3] <= '9':
		n = "_" + n
	}
	return n
}

// The kinds a back-up holds: servers with their logins, VPN profiles, SSH keys, notes and every version.
var backupKinds = []string{servers.KindServer, servers.KindVPN, servers.KindKey, notes.KindNote, notes.KindVersion}

// MakeBackup writes an encrypted back-up to path. Its password is its own (at least 12 characters,
// and not a common one): keep it apart from the file.
func (a *App) MakeBackup(path, password, again, pin string) ExportResult {
	s, err := a.unlocked()
	if err != nil {
		return ExportResult{Msg: err.Error()}
	}
	if path == "" || !filepath.IsAbs(path) {
		return ExportResult{Msg: "Choose where to save it."}
	}
	if path, err = withExt(path, ".rcbackup"); err != nil {
		return ExportResult{Msg: "It can't be saved there: " + err.Error()}
	}
	in, err := s.Acct.Info()
	if err != nil {
		return ExportResult{Msg: err.Error()}
	}
	if err := account.CheckPassword(password, in.User, in.Email); err != nil {
		return ExportResult{Field: "password", Msg: err.Error()}
	}
	if password != again {
		return ExportResult{Field: "again", Msg: "The two passwords aren't the same."}
	}
	if msg, out, ok := a.pinOK(pin); !ok {
		return ExportResult{Field: "pin", Msg: msg, SignOut: out}
	}
	p := &backup.Payload{}
	counts := map[string]int{}
	for _, k := range backupKinds {
		items, err := vault.List[json.RawMessage](s.Vault, k)
		if err != nil {
			return ExportResult{Msg: err.Error()}
		}
		for _, it := range items {
			p.Entries = append(p.Entries, backup.Entry{Kind: k, ID: it.ID, Value: it.Value})
		}
		counts[k] = len(items)
	}
	rows, err := s.DB.Usage("", 0, time.Now().Add(time.Hour).UnixMilli())
	if err != nil {
		return ExportResult{Msg: err.Error()}
	}
	for _, r := range rows {
		p.Usage = append(p.Usage, backup.Session{Server: r.Server, Started: r.Started, Ended: r.Ended, Used: r.Used, Reason: r.Reason})
	}
	counts["sessions"] = len(rows)
	p.KnownHosts = knownHostLines(core.KnownHosts())
	var b bytes.Buffer
	if err := backup.Write(&b, password, p, secure.Strong); err != nil {
		return ExportResult{Msg: err.Error()}
	}
	for i := range p.Entries {
		secure.Wipe(p.Entries[i].Value)
	}
	if err := writeWhole(path, b.Bytes(), 0o600); err != nil {
		return ExportResult{Msg: "It can't be saved there: " + err.Error()}
	}
	a.mu.Lock()
	pr := a.prefs
	a.mu.Unlock()
	pr.LastBackup = time.Now().UnixMilli()
	if saved, err := prefs.Save(s.Vault, pr); err == nil {
		a.mu.Lock()
		a.prefs = saved
		a.mu.Unlock()
	}
	s.Log.Info("app", "", fmt.Sprintf("Made a back-up: %s, %s, %s and %s (PIN given)",
		plural(counts[servers.KindServer], "server"), plural(counts[notes.KindNote], "note"),
		plural(counts[notes.KindVersion], "earlier version"), plural(counts[servers.KindKey], "SSH key")))
	return ExportResult{Path: path, Counts: counts}
}

func knownHostLines(p string) []string {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// BackupInfo says when the last back-up was made here (0: never).
func (a *App) BackupInfo() (int64, error) {
	if _, err := a.unlocked(); err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs.LastBackup, nil
}

// PeekBackup says when a back-up file was made, before its password is typed.
func (a *App) PeekBackup(path string) (int64, error) {
	if _, err := a.unlocked(); err != nil {
		return 0, err
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, errors.New("The file can't be read: " + err.Error())
	}
	defer f.Close()
	t, err := backup.Made(f)
	if err != nil {
		return 0, errors.New("This file isn't a SRT Studio back-up.")
	}
	return t.UnixMilli(), nil
}

// RestoreBackup adds what a back-up holds to this computer's vault. Nothing here is replaced or
// deleted: a server, VPN profile or key already here stays as it is; a note already here stays, and
// the back-up's text is kept as one of its versions.
func (a *App) RestoreBackup(path, password, pin string) ExportResult {
	s, err := a.unlocked()
	if err != nil {
		return ExportResult{Msg: err.Error()}
	}
	st, err := os.Stat(path)
	if err != nil {
		return ExportResult{Msg: "The file can't be read: " + err.Error()}
	}
	if st.Size() > backup.MaxSize {
		return ExportResult{Msg: "This file is too big to be a back-up."}
	}
	if msg, out, ok := a.pinOK(pin); !ok {
		return ExportResult{Field: "pin", Msg: msg, SignOut: out}
	}
	f, err := os.Open(path)
	if err != nil {
		return ExportResult{Msg: "The file can't be read: " + err.Error()}
	}
	p, err := backup.Read(f, password)
	f.Close()
	switch {
	case errors.Is(err, backup.ErrWrongPassword):
		return ExportResult{Field: "password", Msg: "That isn't the back-up's password (or the file was changed)."}
	case err != nil:
		return ExportResult{Msg: err.Error()}
	}
	defer func() {
		for i := range p.Entries {
			secure.Wipe(p.Entries[i].Value)
		}
	}()
	notes.Lock()
	defer notes.Unlock()
	serversMu.Lock()
	defer serversMu.Unlock()
	res, err := a.restore(s, p)
	if err != nil {
		return ExportResult{Msg: "The back-up couldn't be restored: " + err.Error()}
	}
	s.Log.Info("app", "", fmt.Sprintf("Restored a back-up of %s: %s, %s and %s added (PIN given)",
		time.UnixMilli(p.Made).Format("2 Jan 2006"), plural(res.Counts["servers"], "server"), plural(res.Counts["notes"], "note"),
		plural(res.Counts["versions"], "earlier version")))
	a.emit("servers:changed")
	return res
}

func (a *App) restore(s *core.Session, p *backup.Payload) (ExportResult, error) {
	have := map[string]map[string]bool{}
	for _, k := range backupKinds {
		items, err := vault.List[json.RawMessage](s.Vault, k)
		if err != nil {
			return ExportResult{}, err
		}
		have[k] = map[string]bool{}
		for _, it := range items {
			have[k][it.ID] = true
		}
	}
	names := map[string]bool{}
	if all, err := s.Book.Servers(); err == nil {
		for _, it := range all {
			names[strings.ToLower(it.Value.Name)] = true
		}
	}
	c := map[string]int{}
	var puts []vault.Put1
	byKind := map[string][]backup.Entry{}
	for _, e := range p.Entries {
		byKind[e.Kind] = append(byKind[e.Kind], e)
	}
	for _, e := range byKind[servers.KindVPN] {
		var v servers.VPNProfile
		if json.Unmarshal(e.Value, &v) != nil || v.Name == "" {
			continue
		}
		if have[servers.KindVPN][e.ID] {
			c["kept"]++
			continue
		}
		puts = append(puts, vault.Put1{Kind: servers.KindVPN, ID: e.ID, Value: v})
		have[servers.KindVPN][e.ID] = true
		c["vpns"]++
	}
	for _, e := range byKind[servers.KindKey] {
		var v servers.SSHKey
		if json.Unmarshal(e.Value, &v) != nil || v.PEM == "" {
			continue
		}
		if have[servers.KindKey][e.ID] {
			c["kept"]++
			continue
		}
		puts = append(puts, vault.Put1{Kind: servers.KindKey, ID: e.ID, Value: v})
		have[servers.KindKey][e.ID] = true
		c["keys"]++
	}
	willHave := map[string]bool{}
	for id := range have[servers.KindServer] {
		willHave[id] = true
	}
	for _, e := range byKind[servers.KindServer] {
		willHave[e.ID] = true
	}
	for _, e := range byKind[servers.KindServer] {
		var v servers.Server
		if json.Unmarshal(e.Value, &v) != nil || v.Check() != nil {
			continue
		}
		if have[servers.KindServer][e.ID] {
			c["kept"]++
			continue
		}
		base := v.Name
		for i := 2; names[strings.ToLower(v.Name)]; i++ {
			v.Name = fmt.Sprintf("%s (%d)", base, i)
		}
		names[strings.ToLower(v.Name)] = true
		if v.VPN != "" && !have[servers.KindVPN][v.VPN] {
			v.VPN, v.VPNUser, v.VPNPass = "", "", ""
		}
		if v.KeyID != "" && !have[servers.KindKey][v.KeyID] {
			v.KeyID = ""
		}
		if v.Jump != "" && !willHave[v.Jump] {
			v.Jump = ""
		}
		puts = append(puts, vault.Put1{Kind: servers.KindServer, ID: e.ID, Value: v})
		have[servers.KindServer][e.ID] = true
		c["servers"]++
	}
	now := time.Now()
	for _, e := range byKind[notes.KindNote] {
		var v notes.Note
		if json.Unmarshal(e.Value, &v) != nil || !strings.HasPrefix(e.ID, "n-") {
			continue
		}
		server := strings.TrimPrefix(e.ID, "n-")
		v.HTML = notes.Clean(v.HTML)
		if !have[notes.KindNote][e.ID] {
			v.LastVer = 0
			puts = append(puts, vault.Put1{Kind: notes.KindNote, ID: e.ID, Value: v})
			c["notes"]++
			continue
		}
		cur, err := vault.Get[notes.Note](s.Vault, notes.KindNote, e.ID)
		if err == nil && cur.Value.HTML == v.HTML {
			continue
		}
		// the note here stays; the back-up's text becomes one of its versions
		puts = append(puts, vault.Put1{Kind: notes.KindVersion, ID: notes.VersionID(server, now), Value: notes.Version{
			Server: server, HTML: v.HTML, At: v.Saved, Why: "backup"}})
		c["versions"]++
		c["kept"]++
	}
	for _, e := range byKind[notes.KindVersion] {
		var v notes.Version
		if json.Unmarshal(e.Value, &v) != nil || have[notes.KindVersion][e.ID] || !strings.HasPrefix(e.ID, "nv-"+v.Server+"-") {
			continue
		}
		v.HTML = notes.Clean(v.HTML)
		puts = append(puts, vault.Put1{Kind: notes.KindVersion, ID: e.ID, Value: v})
		c["versions"]++
	}
	if err := s.Vault.PutMany(puts); err != nil {
		return ExportResult{}, err
	}
	// usage records that aren't here yet
	added := 0
	tx, err := s.DB.SQL().Begin()
	if err == nil {
		for _, u := range p.Usage {
			if u.Server == "" || u.Started <= 0 {
				continue
			}
			var n int
			if tx.QueryRow(`SELECT count(*) FROM usage WHERE server = ? AND started = ?`, u.Server, u.Started).Scan(&n) == nil && n == 0 {
				if _, err := tx.Exec(`INSERT INTO usage(server, started, ended, used, reason) VALUES (?, ?, ?, ?, ?)`,
					u.Server, u.Started, u.Ended, u.Used, u.Reason); err == nil {
					added++
				}
			}
		}
		_ = tx.Commit()
	}
	c["sessions"] = added
	// host keys: only for hosts this computer doesn't know yet; a known host keeps its key
	kh := core.KnownHosts()
	cur := knownHostLines(kh)
	known := map[string]bool{}
	for _, l := range cur {
		if fs := strings.Fields(l); len(fs) >= 2 {
			known[fs[0]+" "+fs[1]] = true
		}
	}
	var add []string
	for _, l := range p.KnownHosts {
		fs := strings.Fields(l)
		if len(fs) < 3 || strings.HasPrefix(fs[0], "@") || known[fs[0]+" "+fs[1]] {
			continue
		}
		known[fs[0]+" "+fs[1]] = true
		add = append(add, l)
	}
	if len(add) > 0 {
		_ = os.MkdirAll(filepath.Dir(kh), 0o700)
		if f, err := os.OpenFile(kh, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600); err == nil {
			for _, l := range add {
				fmt.Fprintln(f, l)
			}
			f.Close()
		}
	}
	c["hostKeys"] = len(add)
	res := ExportResult{Counts: c}
	if c["vpns"] > 0 {
		res.Notes = append(res.Notes, "VPN profiles came along and are set up here the first time a server uses one. A profile imported with an earlier version of the app may have no copy of its file: import that one again in VPN & logs.")
	}
	sort.Strings(res.Notes)
	return res, nil
}
