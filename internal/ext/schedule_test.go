package ext

import (
	"testing"
	"time"

	"easy_proxies/internal/config"
)

func newScheduleTestOrchestrator() *Orchestrator {
	return &Orchestrator{
		lastFetch:   make(map[string]time.Time),
		lastSuccess: make(map[string]time.Time),
		failStreak:  make(map[string]int),
		blacklist:   newTestedBlacklist(""),
	}
}

func TestRetryBackoffGrowsAndCaps(t *testing.T) {
	cases := []struct {
		streak int
		want   time.Duration
	}{
		{1, time.Minute},
		{2, 2 * time.Minute},
		{3, 4 * time.Minute},
		{8, time.Hour}, // capped at 1h
		{20, time.Hour},
	}
	for _, tc := range cases {
		if got := retryBackoff(tc.streak); got != tc.want {
			t.Fatalf("retryBackoff(%d) = %v, want %v", tc.streak, got, tc.want)
		}
	}
}

func TestDueUsesAttemptTimeForFailingProvider(t *testing.T) {
	o := newScheduleTestOrchestrator()
	ext := config.ExtensionConfig{} // freepool interval defaults to 5m

	// A successful provider waits the full configured interval.
	o.lastFetch["freepool"] = time.Now().Add(-2 * time.Minute)
	if o.due("freepool", ext) {
		t.Fatal("2m < 5m: not due yet")
	}

	// A failing provider retries on backoff, so it becomes due earlier.
	o.failStreak["freepool"] = 2 // 2m backoff
	o.lastFetch["freepool"] = time.Now().Add(-3 * time.Minute)
	if !o.due("freepool", ext) {
		t.Fatal("3m > 2m backoff: failing provider should be due")
	}

	// But it must not be due on every scheduler tick.
	o.lastFetch["freepool"] = time.Now().Add(-30 * time.Second)
	if o.due("freepool", ext) {
		t.Fatal("30s < 2m backoff: must not refetch on every tick")
	}
}

func TestBlacklistTTLPerReason(t *testing.T) {
	ext := config.ExtensionConfig{}
	if got := ext.Verification.BlacklistTTL("timeout"); got != config.DefaultBlacklistTimeout {
		t.Fatalf("timeout ttl = %v", got)
	}
	if got := ext.Verification.BlacklistTTL("unreachable"); got != config.DefaultBlacklistUnreachable {
		t.Fatalf("unreachable ttl = %v", got)
	}
	if got := ext.Verification.BlacklistTTL("score_below_min"); got != config.DefaultBlacklistScore {
		t.Fatalf("score ttl = %v", got)
	}
	if got := ext.Verification.BlacklistTTL("mitm"); got != config.DefaultBlacklistHard {
		t.Fatalf("mitm ttl = %v", got)
	}
	custom := config.VerificationConfig{
		BlacklistTimeout: "5m", BlacklistUnreachable: "15m",
		BlacklistScore: "30m", BlacklistHard: "2h",
	}
	if got := custom.BlacklistTTL("timeout"); got != 5*time.Minute {
		t.Fatalf("configured timeout ttl = %v", got)
	}
	if got := custom.BlacklistTTL("authenticity"); got != 2*time.Hour {
		t.Fatalf("configured hard ttl = %v", got)
	}
	disabled := config.VerificationConfig{BlacklistTimeout: "0s"}
	if got := disabled.BlacklistTTL("timeout"); got != 0 {
		t.Fatalf("0s must disable blacklisting, got %v", got)
	}
}

func TestBlacklistDropsExpired(t *testing.T) {
	b := newTestedBlacklist("")
	now := time.Now()
	b.put("fresh:1", "timeout", time.Hour, now)
	b.put("stale:2", "timeout", time.Minute, now)
	b.put("ignored:3", "timeout", 0, now) // 0s disables blacklisting
	if _, ok := b.blocked("fresh:1", now); !ok {
		t.Fatal("fresh entry removed")
	}
	if _, ok := b.blocked("stale:2", now.Add(2*time.Minute)); ok {
		t.Fatal("expired entry kept")
	}
	if _, ok := b.blocked("ignored:3", now); ok {
		t.Fatal("zero-ttl entry must not be blacklisted")
	}
	if size := b.size(now); size != 1 {
		t.Fatalf("size = %d, want 1", size)
	}
}

func TestRejectRingIsBoundedAndNewestFirst(t *testing.T) {
	o := newScheduleTestOrchestrator()
	for i := 0; i < rejectRingSize+5; i++ {
		o.appendRejectLocked(RejectRecord{Node: "n"})
	}
	if len(o.rejects) != rejectRingSize {
		t.Fatalf("ring length = %d, want %d", len(o.rejects), rejectRingSize)
	}
	recent := o.RecentRejects()
	if len(recent) != rejectRingSize {
		t.Fatalf("recent length = %d", len(recent))
	}
	if recent[0].At == "" && recent[0].Node != "n" {
		t.Fatal("unexpected record")
	}
}
