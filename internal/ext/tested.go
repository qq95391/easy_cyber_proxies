package ext

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	testedBlacklistVersion    = 1
	testedBlacklistMaxEntries = 20000
)

// testedEntry keeps one rejected endpoint out of the verification queue until
// the deadline. Failures counts consecutive rejections for diagnostics.
type testedEntry struct {
	Reason   string    `json:"reason"`
	Until    time.Time `json:"until"`
	Failures int       `json:"failures,omitempty"`
}

type testedFile struct {
	Version int                    `json:"version"`
	Entries map[string]testedEntry `json:"entries"`
}

// testedBlacklist remembers tested candidate endpoints (ip:port) so the same
// server is not re-dialed by another source or a later refresh round before its
// TTL expires. It is persisted to a sidecar when a path is configured, so a
// restart does not trigger a full re-test of every known-bad endpoint.
type testedBlacklist struct {
	mu      sync.Mutex
	path    string
	entries map[string]testedEntry
}

func newTestedBlacklist(path string) *testedBlacklist {
	b := &testedBlacklist{entries: make(map[string]testedEntry)}
	b.setPath(path)
	return b
}

// setPath points the blacklist at a sidecar and loads existing entries. Passing
// an empty path keeps the current entries in memory but stops persistence.
func (b *testedBlacklist) setPath(path string) {
	b.mu.Lock()
	changed := b.path != path
	b.path = path
	b.mu.Unlock()
	if changed && path != "" {
		_ = b.load()
	}
}

// blocked reports whether key is still blacklisted, dropping an expired entry.
func (b *testedBlacklist) blocked(key string, now time.Time) (testedEntry, bool) {
	if key == "" {
		return testedEntry{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	entry, ok := b.entries[key]
	if !ok {
		return testedEntry{}, false
	}
	if !now.Before(entry.Until) {
		delete(b.entries, key)
		return testedEntry{}, false
	}
	return entry, true
}

// put blacklists key for ttl. A non-positive ttl is a no-op, which is how an
// explicit "0s" configuration disables blacklisting for that reason.
func (b *testedBlacklist) put(key, reason string, ttl time.Duration, now time.Time) {
	if key == "" || ttl <= 0 {
		return
	}
	b.mu.Lock()
	entry := b.entries[key]
	entry.Reason = reason
	entry.Until = now.Add(ttl)
	entry.Failures++
	b.entries[key] = entry
	b.mu.Unlock()
}

// clear forgets key, e.g. after the endpoint passed verification again.
func (b *testedBlacklist) clear(key string) {
	if key == "" {
		return
	}
	b.mu.Lock()
	delete(b.entries, key)
	b.mu.Unlock()
}

// prune drops expired entries and caps the map so a flood of unique candidates
// cannot grow it without bound.
func (b *testedBlacklist) prune(now time.Time) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pruneLocked(now)
}

func (b *testedBlacklist) pruneLocked(now time.Time) int {
	removed := 0
	for key, entry := range b.entries {
		if !now.Before(entry.Until) {
			delete(b.entries, key)
			removed++
		}
	}
	if len(b.entries) > testedBlacklistMaxEntries {
		keys := make([]string, 0, len(b.entries))
		for key := range b.entries {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			return b.entries[keys[i]].Until.Before(b.entries[keys[j]].Until)
		})
		for _, key := range keys[:len(b.entries)-testedBlacklistMaxEntries] {
			delete(b.entries, key)
			removed++
		}
	}
	return removed
}

func (b *testedBlacklist) size(now time.Time) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pruneLocked(now)
	return len(b.entries)
}

// load merges the sidecar into the in-memory set. A missing file is normal.
func (b *testedBlacklist) load() error {
	b.mu.Lock()
	path := b.path
	b.mu.Unlock()
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var file testedFile
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	now := time.Now()
	b.mu.Lock()
	for key, entry := range file.Entries {
		if key == "" || !now.Before(entry.Until) {
			continue
		}
		b.entries[key] = entry
	}
	b.pruneLocked(now)
	b.mu.Unlock()
	return nil
}

// save writes the current set atomically. Persistence is best effort: callers
// log the error and keep routing.
func (b *testedBlacklist) save() error {
	b.mu.Lock()
	if b.path == "" {
		b.mu.Unlock()
		return nil
	}
	b.pruneLocked(time.Now())
	path := b.path
	payload := testedFile{Version: testedBlacklistVersion, Entries: make(map[string]testedEntry, len(b.entries))}
	for key, entry := range b.entries {
		payload.Entries[key] = entry
	}
	b.mu.Unlock()

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ext_tested-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
