// Package reqtrace keeps a bounded, in-memory timeline of recent proxy
// requests: where the time went between accepting a request and the first
// upstream byte. It is deliberately separate from the access log ring so
// verbose request history cannot evict refresh/verification diagnostics.
package reqtrace

import (
	"sort"
	"sync"
	"time"
)

// Attempt is one node dial inside a request. SelectMS is the candidate
// selection cost and DialMS the upstream connect/handshake cost.
type Attempt struct {
	Node     string  `json:"node"`
	SelectMS float64 `json:"select_ms"`
	DialMS   float64 `json:"dial_ms"`
	Result   string  `json:"result"`
	Error    string  `json:"error,omitempty"`
}

// Record is one proxy request. FirstByteMS stays -1 until the first upstream
// payload byte is read (proxy protocol handshakes return before that).
type Record struct {
	ID          uint64    `json:"id"`
	At          string    `json:"at"`
	User        string    `json:"user"`
	Target      string    `json:"target"`
	Network     string    `json:"network"`
	Node        string    `json:"node"`
	Result      string    `json:"result"` // ok / failed / closed
	Error       string    `json:"error,omitempty"`
	Direct      bool      `json:"direct,omitempty"`
	Attempts    []Attempt `json:"attempts"`
	SelectMS    float64   `json:"select_ms"`
	DialMS      float64   `json:"dial_ms"`
	WaitMS      float64   `json:"wait_ms"`
	FirstByteMS float64   `json:"first_byte_ms"`
	TotalMS     float64   `json:"total_ms"`
	closed      bool
}

// Store is a capped ring of the most recent requests.
type Store struct {
	mu    sync.Mutex
	seq   uint64
	ring  []Record
	limit int
	next  int
}

// DefaultCapacity is the number of requests kept for the console panel.
const DefaultCapacity = 200

var defaultStore = New(DefaultCapacity)

// Default returns the process-wide trace store.
func Default() *Store { return defaultStore }

// New creates a store holding at most limit records.
func New(limit int) *Store {
	if limit <= 0 {
		limit = DefaultCapacity
	}
	return &Store{limit: limit, ring: make([]Record, limit)}
}

// Add appends a completed dial record and returns its id.
func (s *Store) Add(rec Record) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	rec.ID = s.seq
	if rec.At == "" {
		rec.At = time.Now().Format(time.RFC3339Nano)
	}
	if rec.FirstByteMS == 0 {
		rec.FirstByteMS = -1
	}
	rec.Attempts = append([]Attempt{}, rec.Attempts...)
	s.ring[s.next] = rec
	s.next = (s.next + 1) % s.limit
	return rec.ID
}

// MarkFirstByte records when the first upstream byte arrived.
func (s *Store) MarkFirstByte(id uint64, ms float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.findLocked(id)
	if rec == nil || rec.FirstByteMS >= 0 || rec.closed {
		return
	}
	rec.FirstByteMS = ms
	rec.TotalMS = ms
}

// Close marks a successful dial that never delivered a byte before closing.
func (s *Store) Close(id uint64, ms float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.findLocked(id)
	if rec == nil || rec.FirstByteMS >= 0 || rec.closed {
		return
	}
	rec.closed = true
	rec.Result = "closed"
	rec.TotalMS = ms
}

func (s *Store) findLocked(id uint64) *Record {
	for i := range s.ring {
		if s.ring[i].ID == id {
			return &s.ring[i]
		}
	}
	return nil
}

// Snapshot returns up to limit records, newest first.
func (s *Store) Snapshot(limit int) []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, 0, s.limit)
	for i := 0; i < s.limit; i++ {
		if s.ring[i].ID == 0 {
			continue
		}
		rec := s.ring[i]
		rec.Attempts = append([]Attempt(nil), rec.Attempts...)
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Reset clears the store; intended for tests.
func (s *Store) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq = 0
	s.next = 0
	s.ring = make([]Record, s.limit)
}
