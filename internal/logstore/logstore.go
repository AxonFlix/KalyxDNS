// Package logstore keeps a bounded, sequence-numbered in-memory ring buffer of
// live DNS query records for the control panel.
package logstore

import (
	"sync"
	"time"
)

// Cache outcome labels shown in the live log.
const (
	OutcomeHit    = "HIT"
	OutcomeMiss   = "MISS"
	OutcomeStale  = "STALE"
	OutcomeBlock  = "BLOCK"
	OutcomeFilter = "FILTER"
	OutcomeError  = "ERROR"
)

// Entry is one live DNS query record.
type Entry struct {
	Seq        uint64    `json:"seq"`
	Time       time.Time `json:"time"`
	Domain     string    `json:"domain"`
	QType      string    `json:"qtype"`
	Server     string    `json:"server"`
	DurationMs float64   `json:"duration_ms"`
	Cache      string    `json:"cache"`
	RCode      string    `json:"rcode"`
	Rule       string    `json:"rule,omitempty"`
	Detail     string    `json:"detail,omitempty"`
}

// Store is a concurrency-safe fixed-capacity ring buffer.
type Store struct {
	mu    sync.Mutex
	buf   []Entry
	start int
	count int
	seq   uint64
	max   int
	now   func() time.Time
}

// New creates a store holding at most maxEntries records. A non-positive value
// selects 2000, the default used by the application.
func New(maxEntries int) *Store {
	if maxEntries <= 0 {
		maxEntries = 2000
	}
	return &Store{
		buf: make([]Entry, maxEntries),
		max: maxEntries,
		now: time.Now,
	}
}

// Add appends an entry, assigning the next sequence number and a timestamp if
// the caller left it zero. It returns the stored entry.
func (s *Store) Add(e Entry) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	e.Seq = s.seq
	if e.Time.IsZero() {
		e.Time = s.now()
	}
	if s.count < s.max {
		idx := (s.start + s.count) % s.max
		s.buf[idx] = e
		s.count++
	} else {
		// Buffer is full: overwrite the oldest entry and advance start.
		s.buf[s.start] = e
		s.start = (s.start + 1) % s.max
	}
	return e
}

// List returns all currently buffered entries, oldest first.
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Entry, 0, s.count)
	for i := 0; i < s.count; i++ {
		out = append(out, s.buf[(s.start+i)%s.max])
	}
	return out
}

// Since returns buffered entries with Seq greater than after, oldest first.
func (s *Store) Since(after uint64) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Entry, 0, s.count)
	for i := 0; i < s.count; i++ {
		e := s.buf[(s.start+i)%s.max]
		if e.Seq > after {
			out = append(out, e)
		}
	}
	return out
}

// Clear removes all current entries while keeping the sequence counter
// monotonic. It returns the last assigned sequence number.
func (s *Store) Clear() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.start = 0
	s.count = 0
	return s.seq
}

// LastSeq returns the most recently assigned sequence number.
func (s *Store) LastSeq() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seq
}

// Len returns the number of buffered entries.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.count
}

// Capacity returns the buffer capacity.
func (s *Store) Capacity() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.max
}
