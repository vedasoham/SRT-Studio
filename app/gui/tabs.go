//go:build desktop

package main

import (
	"fmt"
	"os"
	"strings"

	"srtstudio/internal/core"
	"srtstudio/internal/telemetry"
)

// The terminal tabs, as the window's script calls them. Progress, questions and the terminal's
// output come back as events (conn:step, conn:ask, term:ready, term:out, term:end, tel:sample).

func (a *App) session() *core.Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sess
}

// Open starts opening a server in a new tab. The window picks the tab's id (16 hex digits), so no
// event can come before it knows the tab.
func (a *App) Open(id, name string, cols, rows int) error {
	s := a.session()
	if s == nil {
		return errLocked
	}
	return a.terms.open(s, id, name, cols, rows)
}

// Answer answers a question from conn:ask.
func (a *App) Answer(askID string, ok bool, value string) { a.terms.answer(askID, ok, value) }

// Write types into a tab. The window sends one call at a time per tab, so keys stay in order.
func (a *App) Write(id, data string) error {
	if a.session() == nil {
		return errLocked // nothing can be typed behind the lock
	}
	return a.terms.write(id, data)
}

// Resize tells the server the terminal's new size.
func (a *App) Resize(id string, cols, rows int) { a.terms.resize(id, cols, rows) }

// CloseTab closes a tab's session (or stops it opening).
func (a *App) CloseTab(id string) { a.terms.closeTab(id) }

// Telemetry starts or stops a tab's live readings (the dock's Telemetry tab shows them).
func (a *App) Telemetry(id string, on bool) {
	if on && a.session() == nil {
		return
	}
	a.terms.telemetry(id, on)
}

// TabInfo reads the open server's system facts once (the dock's Info tab).
func (a *App) TabInfo(id string) (*telemetry.Info, error) {
	if a.session() == nil {
		return nil, errLocked
	}
	return a.terms.info(id)
}

// ReportError writes a script error from the window to the log (masked like every line).
func (a *App) ReportError(msg string) {
	msg = strings.TrimSpace(msg)
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	fmt.Fprintln(os.Stderr, "window:", msg)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.core != nil {
		a.core.Log.Error("app", "", "Window: "+msg)
	}
}

// RetryTab makes a tab that reconnects after a drop try at once.
func (a *App) RetryTab(id string) { a.terms.retry(id) }
