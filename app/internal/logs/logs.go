// Package logs writes connection and account logs. Passwords and one-time codes are masked before
// anything is written. Logs are kept 30 days; they are the only records that age out by themselves.
package logs

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"srtstudio/internal/store"
)

// KeepDays is how long log lines are kept.
const KeepDays = 30

// Mask is what a hidden secret looks like.
const Mask = "••••"

// Logger writes masked log lines.
type Logger struct {
	db      *store.DB
	now     func() time.Time
	mu      sync.Mutex
	secrets map[string]int // values to hide, with a use count

	// OnAdd is told each line once written (masked), so a page showing the logs can add it.
	OnAdd func(store.LogRow)
}

// Fix says what to do about an error, and where: Page is server (its form), vpn, keys, settings or
// files; Server is a server id; Field a field of the server's form; Section a part of the page.
type Fix struct {
	Text    string `json:"-"`
	Page    string `json:"page,omitempty"`
	Server  string `json:"server,omitempty"`
	Field   string `json:"field,omitempty"`
	Section string `json:"section,omitempty"`
}

// New makes a logger. now may be nil.
func New(db *store.DB, now func() time.Time) *Logger {
	if now == nil {
		now = time.Now
	}
	return &Logger{db: db, now: now, secrets: map[string]int{}}
}

// Hide adds values that must never be written (a password in use, a code just typed).
// Very short values (under 3 characters) are not hidden: masking them would garble the log.
func (l *Logger) Hide(values ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, v := range values {
		if len(v) >= 3 {
			l.secrets[v]++
		}
	}
}

// Unhide stops hiding values added with Hide.
func (l *Logger) Unhide(values ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, v := range values {
		if l.secrets[v]--; l.secrets[v] <= 0 {
			delete(l.secrets, v)
		}
	}
}

var patterns = []*regexp.Regexp{
	// key=value and key: value forms
	regexp.MustCompile(`(?i)\b(pass(?:word|wd|phrase)?|pwd|secret|token|otp|pin|code|cookie|authorization)(\s*[:=]\s*)("[^"]*"|'[^']*'|\S+)`),
	// command-line style: --password X, -p X is too common to touch
	regexp.MustCompile(`(?i)(--(?:pass(?:word)?|secret|token|otp|cookie))(\s+|=)(\S+)`),
	// a bearer token
	regexp.MustCompile(`(?i)\b(bearer)(\s+)([A-Za-z0-9._~+/=-]{8,})`),
}

// MaskText hides the given secrets and anything that looks like a password or code.
func MaskText(s string, secrets []string) string {
	// longest first, so a secret that contains another is hidden whole
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, v := range secrets {
		if v != "" {
			s = strings.ReplaceAll(s, v, Mask)
		}
	}
	for _, re := range patterns {
		s = re.ReplaceAllString(s, "${1}${2}"+Mask)
	}
	return s
}

func (l *Logger) mask(s string) string {
	l.mu.Lock()
	sec := make([]string, 0, len(l.secrets))
	for v := range l.secrets {
		sec = append(sec, v)
	}
	l.mu.Unlock()
	return MaskText(s, sec)
}

// Log writes one line. level is ok, info, warn or error; source is vpn, ssh, files, account or app.
func (l *Logger) Log(level, source, server, msg, raw string) {
	l.LogFix(level, source, server, msg, raw, Fix{})
}

// LogFix writes one line with what to do about it.
func (l *Logger) LogFix(level, source, server, msg, raw string, fix Fix) {
	if l == nil || l.db == nil {
		return
	}
	row := store.LogRow{TS: l.now().UnixMilli(), Level: level, Source: source, Server: server,
		Message: l.mask(msg), Raw: l.mask(raw), Fix: l.mask(fix.Text)}
	if fix.Page != "" {
		if b, err := json.Marshal(fix); err == nil {
			row.Act = string(b)
		}
	}
	id, err := l.db.AddLog(row)
	if err == nil && l.OnAdd != nil {
		row.ID = id
		l.OnAdd(row)
	}
}

func (l *Logger) OK(source, server, msg string) { l.Log("ok", source, server, msg, "") }

func (l *Logger) Info(source, server, msg string)  { l.Log("info", source, server, msg, "") }
func (l *Logger) Warn(source, server, msg string)  { l.Log("warn", source, server, msg, "") }
func (l *Logger) Error(source, server, msg string) { l.Log("error", source, server, msg, "") }

// Prune deletes lines older than KeepDays. Nothing else is touched.
func (l *Logger) Prune() (int64, error) {
	return l.db.PruneLogs(l.now().Add(-KeepDays * 24 * time.Hour).UnixMilli())
}
