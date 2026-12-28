// Package usage records each session: when you logged in, how long it was used, when it ended and
// why (closed, dropped, locked, quit). A minute counts as used when anything was typed or shown.
package usage

import (
	"sync"
	"time"

	"srtstudio/internal/store"
)

// Reasons a session ends.
const (
	Closed  = "closed"  // you closed it
	Dropped = "dropped" // the link dropped
	Locked  = "locked"  // the app locked
	Quit    = "quit"    // the app quit
	Failed  = "failed"  // it never got going
)

// Session is one open usage record.
type Session struct {
	db      *store.DB
	id      int64
	now     func() time.Time
	mu      sync.Mutex
	minutes map[int64]struct{}
	flushed int
	ended   bool
}

// Start opens a record for a server (by id). now may be nil.
func Start(db *store.DB, serverID string, now func() time.Time) (*Session, error) {
	if now == nil {
		now = time.Now
	}
	id, err := db.StartUsage(serverID, now().UnixMilli())
	if err != nil {
		return nil, err
	}
	return &Session{db: db, id: id, now: now, minutes: map[int64]struct{}{}}, nil
}

// ID is the record's id in the data file.
func (s *Session) ID() int64 {
	if s == nil {
		return 0
	}
	return s.id
}

// Activity marks the current minute as used. Cheap enough to call on every read and write.
func (s *Session) Activity() {
	if s == nil {
		return
	}
	m := s.now().Unix() / 60
	s.mu.Lock()
	s.minutes[m] = struct{}{}
	n := len(s.minutes)
	flush := n-s.flushed >= 1 && n%5 == 0 // every 5 used minutes, so a crash still leaves a record
	if flush {
		s.flushed = n
	}
	s.mu.Unlock()
	if flush {
		_ = s.db.UpdateUsage(s.id, int64(n)*60)
	}
}

// Used is the time with activity so far.
func (s *Session) Used() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Duration(len(s.minutes)) * time.Minute
}

// End closes the record with a reason. Later calls do nothing.
func (s *Session) End(reason string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return nil
	}
	s.ended = true
	used := int64(len(s.minutes)) * 60
	s.mu.Unlock()
	return s.db.EndUsage(s.id, s.now().UnixMilli(), used, reason)
}
