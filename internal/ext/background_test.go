package ext

import (
	"testing"
	"time"

	"easy_proxies/internal/config"
	"easy_proxies/internal/source"
	"easy_proxies/internal/verify"
)

func TestHasFreshCollection(t *testing.T) {
	cached := []source.Outcome{
		{Provider: "mapping:a", Skipped: true},
		{Provider: "freepool", Error: "429"},
	}
	if hasFreshCollection(cached) {
		t.Fatal("cached/skipped outcomes must not count as a fresh fetch")
	}
	fresh := append(append([]source.Outcome(nil), cached...), source.Outcome{Provider: "mapping:b", FetchedAt: time.Now().Format(time.RFC3339)})
	if !hasFreshCollection(fresh) {
		t.Fatal("a successful fetch must count as fresh")
	}
}

func TestVerdictPassRules(t *testing.T) {
	auth := config.AuthenticityConfig{}
	mitm := config.MITMConfig{}
	if !verdictPass(verify.Result{Skipped: "no verification target"}, 40, auth, mitm) {
		t.Fatal("skipped verdicts must be admitted")
	}
	if verdictPass(verify.Result{Reachable: true, Score: 10}, 40, auth, mitm) {
		t.Fatal("score below the admission line must be rejected")
	}
	if !verdictPass(verify.Result{Reachable: true, Score: 80}, 40, auth, mitm) {
		t.Fatal("healthy verdict must pass")
	}
	notGenuine := verify.Result{Reachable: true, Score: 80, Checks: map[string]bool{"genuine": true}}
	if verdictPass(notGenuine, 40, auth, mitm) {
		t.Fatal("default action must reject a non-forwarding candidate")
	}
	markOnly := auth
	markOnly.Action = "mark"
	if !verdictPass(notGenuine, 40, markOnly, mitm) {
		t.Fatal("action=mark must keep the candidate")
	}
	mitmHit := verify.Result{Reachable: true, Score: 80, MITMSuspected: true}
	if verdictPass(mitmHit, 40, auth, mitm) {
		t.Fatal("MITM suspicion must reject by default")
	}
}

func TestReuseVerdictRespectsWindow(t *testing.T) {
	o := &Orchestrator{results: map[string]verify.Result{}}
	node := config.NodeConfig{URI: "http://1.2.3.4:8080"}
	key := node.NodeKey()
	now := time.Now()
	auth := config.AuthenticityConfig{}
	mitm := config.MITMConfig{}

	if _, _, ok := o.reuseVerdict(node, time.Minute, now, 40, auth, mitm); ok {
		t.Fatal("missing verdict must not be reused")
	}
	o.results[key] = verify.Result{Reachable: true, Score: 80, CheckedAt: now.Add(-time.Minute).Format(time.RFC3339)}
	if pass, _, ok := o.reuseVerdict(node, 10*time.Minute, now, 40, auth, mitm); !ok || !pass {
		t.Fatal("fresh passing verdict must be reused")
	}
	if _, _, ok := o.reuseVerdict(node, 30*time.Second, now, 40, auth, mitm); ok {
		t.Fatal("stale verdict must be re-verified")
	}
	o.results[key] = verify.Result{Reachable: false, Error: "i/o timeout", CheckedAt: now.Format(time.RFC3339)}
	if pass, reason, ok := o.reuseVerdict(node, 10*time.Minute, now, 40, auth, mitm); !ok || pass || reason != "timeout" {
		t.Fatalf("reused rejection = %v/%q/%v", pass, reason, ok)
	}
	// The endpoint key, not the display name, decides reuse.
	o.results[key] = verify.Result{Reachable: true, Score: 80, CheckedAt: now.Format(time.RFC3339)}
	if pass, _, ok := o.reuseVerdict(config.NodeConfig{URI: "http://1.2.3.4:8080#other"}, 10*time.Minute, now, 40, auth, mitm); !ok || !pass {
		t.Fatal("display-name changes must still hit the same verdict")
	}
}

func TestPlanVerificationAppliesBlacklistAndReuse(t *testing.T) {
	o := &Orchestrator{results: map[string]verify.Result{}}
	ext := config.ExtensionConfig{}
	ver := verify.New(ext.Verification)
	now := time.Now()
	nodes := []config.NodeConfig{
		{URI: "http://1.2.3.4:8080"},
		{URI: "socks5://1.2.3.4:8080"}, // same endpoint, different protocol
		{URI: "http://5.6.7.8:8080"},
	}

	groups, admitted, reasons := o.planVerification(nodes, ext, ver, true, now)
	if len(groups) != 2 || len(admitted) != 0 {
		t.Fatalf("plan = %d groups / %d admitted, want 2/0", len(groups), len(admitted))
	}
	if reasons["duplicate_endpoint"] != 1 {
		t.Fatalf("duplicate count = %d, want 1", reasons["duplicate_endpoint"])
	}

	// A blacklisted endpoint is skipped without a dial, including duplicates.
	o.blacklistStore().put("1.2.3.4:8080", "timeout", time.Hour, now)
	groups, _, reasons = o.planVerification(nodes, ext, ver, true, now)
	if len(groups) != 1 || groups[0].key != "5.6.7.8:8080" {
		t.Fatalf("blacklisted endpoint still planned: %+v", groups)
	}
	if reasons["cached_timeout"] != 2 {
		t.Fatalf("cached count = %d, want 2", reasons["cached_timeout"])
	}

	// A fresh passing verdict is reused instead of re-dialed.
	target := []config.NodeConfig{nodes[2]}
	o.results[nodes[2].NodeKey()] = verify.Result{Reachable: true, Score: 80, CheckedAt: now.Format(time.RFC3339)}
	groups, admitted, _ = o.planVerification(target, ext, ver, true, now)
	if len(groups) != 0 || len(admitted) != 1 {
		t.Fatalf("fresh verdict = %d groups / %d admitted, want 0/1", len(groups), len(admitted))
	}

	// Recheck mode ignores the window and re-verifies.
	groups, admitted, _ = o.planVerification(target, ext, ver, false, now)
	if len(groups) != 1 || len(admitted) != 0 {
		t.Fatalf("recheck plan = %d groups / %d admitted, want 1/0", len(groups), len(admitted))
	}
}

func TestProviderFetchConcurrencyStaysQuiet(t *testing.T) {
	if got := providerFetchConcurrency(config.ExtensionConfig{}); got != 2 {
		t.Fatalf("default fetch concurrency = %d, want 2", got)
	}
	ext := config.ExtensionConfig{}
	ext.Mapping.Concurrency = 6
	ext.FreePool.Concurrency = 3
	if got := providerFetchConcurrency(ext); got != 3 {
		t.Fatalf("fetch concurrency = %d, want the smaller bound 3", got)
	}
	ext.FreePool.Concurrency = 64
	if got := providerFetchConcurrency(ext); got != 6 {
		t.Fatalf("fetch concurrency = %d, want 6", got)
	}
	ext.Mapping.Concurrency = 64
	if got := providerFetchConcurrency(ext); got != 8 {
		t.Fatalf("fetch concurrency = %d, want ceiling 8", got)
	}
}
