package pool

import (
	"context"
	"strings"
	"testing"
	"time"

	"easy_proxies/internal/logs"

	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

func memberSharedState(p *poolOutbound, tag string) *sharedMemberState {
	for _, member := range p.members {
		if member.tag == tag {
			return member.shared
		}
	}
	return nil
}

func blockingHook(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestDialReroutesAfterPerAttemptTimeout(t *testing.T) {
	slow := newSessionTestOutbound("slow-node")
	slow.setDialHook(blockingHook)
	fast := newSessionTestOutbound("fast-node")

	p := newSessionTestPool(nil, slow, fast)
	p.options.SwitchBudget = 600 * time.Millisecond
	p.options.DialTimeout = 0 // derive half of the budget

	start := time.Now()
	conn, err := p.DialContext(context.Background(), N.NetworkTCP, M.ParseSocksaddr("192.0.2.10:443"))
	if err != nil {
		t.Fatalf("dial should reroute to the healthy node: %v", err)
	}
	defer conn.Close()
	if got := conn.LocalAddr().String(); got != "fast-node" {
		t.Fatalf("dial landed on %q, want fast-node", got)
	}
	if slow.dialCalls != 1 || fast.dialCalls != 1 {
		t.Fatalf("dial calls slow=%d fast=%d, want 1/1", slow.dialCalls, fast.dialCalls)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("reroute took %v, first attempt must not consume the whole budget", elapsed)
	}
}

func TestDialBudgetExpiryRecordsNodesAndStops(t *testing.T) {
	previous := logs.Default().MinLevel()
	logs.Default().SetMinLevel(logs.LevelDebug)
	t.Cleanup(func() { logs.Default().SetMinLevel(previous) })

	a := newSessionTestOutbound("node-a")
	a.setDialHook(blockingHook)
	b := newSessionTestOutbound("node-b")
	b.setDialHook(blockingHook)

	p := newSessionTestPool(nil, a, b)
	p.options.SwitchBudget = 400 * time.Millisecond
	p.options.DialTimeout = 0

	if _, err := p.DialContext(context.Background(), N.NetworkTCP, M.ParseSocksaddr("192.0.2.11:443")); err == nil {
		t.Fatal("dial must fail when every node stalls past the budget")
	}
	if a.dialCalls != 1 || b.dialCalls != 1 {
		t.Fatalf("dial calls a=%d b=%d, want both members tried", a.dialCalls, b.dialCalls)
	}
	// A budget deadline is a stalled upstream, not a caller cancellation, so the
	// nodes must be parked instead of being retried on every new request.
	now := time.Now()
	if !memberSharedState(p, "node-a").isBlacklisted(now) || !memberSharedState(p, "node-b").isBlacklisted(now) {
		t.Fatal("nodes that stalled past the budget must be cooled down")
	}
	entries := logs.Default().Query(logs.LevelDebug, "access", "192.0.2.11", 10)
	if len(entries) != 1 {
		t.Fatalf("expected one access entry, got %+v", entries)
	}
	message := entries[0].Message
	if !strings.Contains(message, "attempt=2") || !strings.Contains(message, "via node-b failed") {
		t.Fatalf("access log must show the second attempt: %q", message)
	}
	if !strings.Contains(message, "reason=") {
		t.Fatalf("access log must carry the failure reason: %q", message)
	}
}

func TestDialCallerCancelDoesNotPenalizeNode(t *testing.T) {
	node := newSessionTestOutbound("node-c")
	node.setDialHook(blockingHook)

	p := newSessionTestPool(nil, node)
	p.options.SwitchBudget = 2 * time.Second
	p.options.DialTimeout = 0

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(80*time.Millisecond, cancel)
	defer cancel()
	if _, err := p.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr("192.0.2.12:443")); err == nil {
		t.Fatal("caller cancellation must abort the dial")
	}
	if memberSharedState(p, "node-c").isBlacklisted(time.Now()) {
		t.Fatal("caller cancellation must not blacklist the node")
	}
}
