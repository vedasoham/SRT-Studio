//go:build desktop

package main

import (
	"time"
)

// UsageSession is one session for the usage chart (requirement U2).
type UsageSession struct {
	Started int64  `json:"started"` // Unix ms
	Ended   int64  `json:"ended"`   // Unix ms; for an open session, now
	Used    int64  `json:"used"`    // seconds with activity
	Reason  string `json:"reason"`  // closed, dropped, locked, quit, failed; "" while open
	Open    bool   `json:"open"`    // still connected
	Guess   bool   `json:"guess"`   // the app stopped without saying: the end is the last activity known
}

// UsageView is what the chart needs for a server and a span of time.
type UsageView struct {
	Sessions []UsageSession `json:"sessions"`
	Added    int64          `json:"added"`  // when the server was saved (Unix ms)
	Before   int64          `json:"before"` // the last session that started before from (0: none)
	Now      int64          `json:"now"`
}

// longest is how far back a session that runs into the span may have started.
const longest = 14 * 24 * time.Hour

// Usage lists a server's sessions that overlap [from, to), oldest first.
func (a *App) Usage(serverID string, from, to int64) (*UsageView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	if to <= from || to-from > 400*24*time.Hour.Milliseconds() {
		to, from = now+60000, now-7*24*time.Hour.Milliseconds()
	}
	rows, err := s.DB.Usage(serverID, from-longest.Milliseconds(), to)
	if err != nil {
		return nil, err
	}
	open := a.openUsage()
	v := &UsageView{Sessions: []UsageSession{}, Now: now}
	for _, r := range rows {
		u := UsageSession{Started: r.Started, Ended: r.Ended, Used: r.Used, Reason: r.Reason}
		if r.Ended == 0 {
			if open[r.ID] {
				u.Open, u.Ended = true, now
			} else {
				u.Guess, u.Ended = true, r.Started+max(r.Used, 60)*1000
			}
		}
		if u.Ended <= from || u.Started >= to {
			continue
		}
		v.Sessions = append(v.Sessions, u)
	}
	first := int64(0)
	if prev, err := s.DB.Usage(serverID, 0, from); err == nil && len(prev) > 0 {
		v.Before, first = prev[len(prev)-1].Started, prev[0].Started
	} else if len(rows) > 0 {
		first = rows[0].Started
	}
	for _, sv := range a.serverCreated(serverID) {
		v.Added = sv
	}
	// usage recorded before the server was saved (an older data file, a clock change) still counts
	if first > 0 && (v.Added == 0 || first < v.Added) {
		v.Added = first
	}
	return v, nil
}

// openUsage is the usage records of the tabs open now.
func (a *App) openUsage() map[int64]bool {
	out := map[int64]bool{}
	a.terms.mu.Lock()
	defer a.terms.mu.Unlock()
	for _, tb := range a.terms.tabs {
		tb.mu.Lock()
		if tb.use != nil {
			out[tb.use.ID()] = true
		}
		tb.mu.Unlock()
	}
	return out
}

// serverCreated is when a server was saved (none if it isn't saved any more).
func (a *App) serverCreated(id string) []int64 {
	s, err := a.unlocked()
	if err != nil {
		return nil
	}
	items, err := s.Book.Servers()
	if err != nil {
		return nil
	}
	for _, it := range items {
		if it.ID == id {
			return []int64{it.Value.Created}
		}
	}
	return nil
}
