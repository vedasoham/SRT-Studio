//go:build desktop

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"srtstudio/internal/logs"
	"srtstudio/internal/store"
)

// The VPN & logs page's log (requirements L1-L3): every VPN, SSH and file session, newest first, with
// the raw tool output and, for errors, what to do and where.

// LogView is one log line as the page shows it.
type LogView struct {
	ID         int64          `json:"id"`
	TS         int64          `json:"ts"`
	Level      string         `json:"level"` // ok, info, warn, error
	Source     string         `json:"source"`
	Server     string         `json:"server"`
	Msg        string         `json:"msg"`
	Raw        string         `json:"raw,omitempty"`
	Fix        string         `json:"fix,omitempty"`
	Act        map[string]any `json:"act,omitempty"`
	Unreadable bool           `json:"unreadable,omitempty"`
}

// LogFilter is what the page asks for. Zero values mean "any".
type LogFilter struct {
	Since  int64  `json:"since"`  // Unix ms
	Before int64  `json:"before"` // the next page: ids below this one
	Level  string `json:"level"`  // "", error or warn
	Source string `json:"source"` // "", vpn, ssh, files, account or app
	Server string `json:"server"` // a server's name
	Query  string `json:"query"`  // words in the message or the raw lines
	Limit  int    `json:"limit"`
}

// LogPage is one page of lines and the counts the filter chips show.
type LogPage struct {
	Rows   []LogView `json:"rows"`
	More   bool      `json:"more"`   // older lines match too
	All    int       `json:"all"`    // lines matching everything but the level
	Errors int       `json:"errors"` // of those, errors
	Warns  int       `json:"warns"`  // and warnings
	Kept   int       `json:"kept"`   // days lines are kept
}

func logView(r store.LogRow) LogView {
	v := LogView{ID: r.ID, TS: r.TS, Level: r.Level, Source: r.Source, Server: r.Server, Msg: r.Message, Raw: r.Raw,
		Fix: r.Fix, Unreadable: r.Unreadable}
	if r.Act != "" {
		_ = json.Unmarshal([]byte(r.Act), &v.Act)
	}
	if v.Unreadable {
		v.Msg = "This line can't be read: it was changed outside the app."
	}
	return v
}

// logScan is how many lines one request reads at most (newest first); a page is far fewer.
const logScan = 20000

// Logs reads a page of log lines.
func (a *App) Logs(f LogFilter) (*LogPage, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	rows, err := s.DB.Logs(store.LogQuery{Since: f.Since, Before: f.Before, Server: f.Server, Source: f.Source, Limit: logScan})
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	page := &LogPage{Rows: []LogView{}, Kept: logs.KeepDays}
	for _, r := range rows {
		if q != "" && !strings.Contains(strings.ToLower(r.Message+"\n"+r.Raw+"\n"+r.Server), q) {
			continue
		}
		page.All++
		switch r.Level {
		case "error":
			page.Errors++
		case "warn":
			page.Warns++
		}
		if f.Level != "" && r.Level != f.Level {
			continue
		}
		if len(page.Rows) < f.Limit {
			page.Rows = append(page.Rows, logView(r))
		} else {
			page.More = true
		}
	}
	return page, nil
}

// logAdded sends a new line to the page while it is open.
func (a *App) logAdded(r store.LogRow) { a.emit("log:new", logView(r)) }

// ExportLogs saves the lines the filter matches as a text file you choose. They are masked already.
func (a *App) ExportLogs(f LogFilter) (string, error) {
	s, err := a.unlocked()
	if err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: "Export the logs",
		DefaultDirectory: xdgDir(home, "DOCUMENTS", "Documents"),
		DefaultFilename:  "srt-studio-logs-" + time.Now().Format("2006-01-02") + ".txt"})
	if err != nil || path == "" {
		return "", err
	}
	f.Limit = 500
	var b strings.Builder
	fmt.Fprintf(&b, "SRT Studio logs, exported %s. Passwords and one-time codes are masked.\n\n", time.Now().Format("2006-01-02 15:04"))
	n := 0
	for {
		p, err := a.Logs(f)
		if err != nil {
			return "", err
		}
		for _, r := range p.Rows {
			n++
			fmt.Fprintf(&b, "%s  %-5s  %-7s  %-16s  %s\n", time.UnixMilli(r.TS).Format("2006-01-02 15:04:05"),
				r.Level, r.Source, r.Server, r.Msg)
			for _, l := range strings.Split(strings.TrimRight(r.Raw, "\n"), "\n") {
				if l != "" {
					b.WriteString("        | " + l + "\n")
				}
			}
			if r.Fix != "" {
				b.WriteString("        What to do: " + r.Fix + "\n")
			}
		}
		if !p.More || len(p.Rows) == 0 {
			break
		}
		f.Before = p.Rows[len(p.Rows)-1].ID
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return "", err
	}
	s.Log.Info("app", "", fmt.Sprintf("Exported %d log lines to %s", n, filepath.Base(path)))
	return path, nil
}
