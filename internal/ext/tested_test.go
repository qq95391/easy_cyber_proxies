package ext

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBlacklistPersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ext_tested.json")
	now := time.Now()
	b := newTestedBlacklist(path)
	b.put("1.2.3.4:8080", "timeout", time.Hour, now)
	b.put("5.6.7.8:8080", "mitm", time.Hour, now)
	b.put("9.9.9.9:1", "timeout", time.Minute, now.Add(-2*time.Hour)) // already expired
	if err := b.save(); err != nil {
		t.Fatal(err)
	}

	reloaded := newTestedBlacklist(path)
	entry, ok := reloaded.blocked("1.2.3.4:8080", now)
	if !ok || entry.Reason != "timeout" {
		t.Fatalf("timeout entry = %+v ok=%v", entry, ok)
	}
	if _, ok := reloaded.blocked("5.6.7.8:8080", now); !ok {
		t.Fatal("hard-reject entry lost")
	}
	if _, ok := reloaded.blocked("9.9.9.9:1", now); ok {
		t.Fatal("expired entry must not persist")
	}
	if size := reloaded.size(now); size != 2 {
		t.Fatalf("reloaded size = %d, want 2", size)
	}
}

func TestBlacklistWithoutPathStaysInMemory(t *testing.T) {
	b := newTestedBlacklist("")
	now := time.Now()
	b.put("1.2.3.4:8080", "unreachable", time.Minute, now)
	if err := b.save(); err != nil {
		t.Fatalf("in-memory save must be a no-op, got %v", err)
	}
	if _, ok := b.blocked("1.2.3.4:8080", now); !ok {
		t.Fatal("in-memory entry lost")
	}
}

func TestBlacklistClearForgetsEntry(t *testing.T) {
	b := newTestedBlacklist("")
	now := time.Now()
	b.put("1.2.3.4:8080", "timeout", time.Hour, now)
	b.clear("1.2.3.4:8080")
	if _, ok := b.blocked("1.2.3.4:8080", now); ok {
		t.Fatal("cleared entry still blocked")
	}
}
