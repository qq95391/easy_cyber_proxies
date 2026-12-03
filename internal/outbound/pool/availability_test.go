package pool

import (
	"context"
	"errors"
	"testing"

	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

type fakeMemberHealth struct {
	done      bool
	available bool
}

func (f fakeMemberHealth) InitialCheckDone() bool { return f.done }
func (f fakeMemberHealth) Available() bool        { return f.available }

func dialTag(t *testing.T, p *poolOutbound) string {
	return dialTagWith(t, p, context.Background())
}

func dialTagWith(t *testing.T, p *poolOutbound, ctx context.Context) string {
	t.Helper()
	conn, err := p.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr("192.0.2.20:443"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	tag := conn.LocalAddr().String()
	_ = conn.Close()
	return tag
}

func TestProbeUnavailableMembersAreDeprioritized(t *testing.T) {
	healthy := newSessionTestOutbound("healthy")
	degraded := newSessionTestOutbound("degraded")
	p := newSessionTestPool(nil, healthy, degraded)
	p.members[0].health = fakeMemberHealth{done: true, available: true}
	p.members[1].health = fakeMemberHealth{done: true, available: false}

	for i := 0; i < 6; i++ {
		if got := dialTag(t, p); got != "healthy" {
			t.Fatalf("dial %d landed on %q, want healthy", i, got)
		}
	}
	if degraded.dialCalls != 0 {
		t.Fatalf("degraded member must not be dialed while a healthy one exists: %d", degraded.dialCalls)
	}
}

func TestPendingInitialCheckIsDeprioritized(t *testing.T) {
	checked := newSessionTestOutbound("checked")
	pending := newSessionTestOutbound("pending")
	p := newSessionTestPool(nil, checked, pending)
	p.members[0].health = fakeMemberHealth{done: true, available: true}
	p.members[1].health = fakeMemberHealth{done: false, available: true}

	if got := dialTag(t, p); got != "checked" {
		t.Fatalf("dial landed on %q, want checked", got)
	}
	if pending.dialCalls != 0 {
		t.Fatalf("pending member must be deprioritized: %d", pending.dialCalls)
	}
}

func TestMembersWithoutHealthReporterStayUsable(t *testing.T) {
	plain := newSessionTestOutbound("plain")
	degraded := newSessionTestOutbound("degraded")
	p := newSessionTestPool(nil, plain, degraded)
	p.members[1].health = fakeMemberHealth{done: true, available: false}

	if got := dialTag(t, p); got != "plain" {
		t.Fatalf("dial landed on %q, want plain", got)
	}
}

func TestSessionPinMovesOffDegradedMember(t *testing.T) {
	a := newSessionTestOutbound("node-a")
	b := newSessionTestOutbound("node-b")
	p := newSessionTestPool(nil, a, b)
	p.members[0].health = fakeMemberHealth{done: true, available: true}
	p.members[1].health = fakeMemberHealth{done: true, available: true}

	ctx := sessionTestContext(p, "degraded-session")
	pinned := dialTagWith(t, p, ctx)
	for _, member := range p.members {
		if member.tag == pinned {
			member.health = fakeMemberHealth{done: true, available: false}
		}
	}

	next := dialTagWith(t, p, ctx)
	if next == pinned {
		t.Fatalf("session stayed on the degraded pin %q", pinned)
	}
}

func TestDegradedMemberIsUsedAfterHealthyOneFails(t *testing.T) {
	healthy := newSessionTestOutbound("healthy")
	healthy.setDialHook(func(ctx context.Context) error { return errors.New("boom") })
	degraded := newSessionTestOutbound("degraded")
	p := newSessionTestPool(nil, healthy, degraded)
	p.members[0].health = fakeMemberHealth{done: true, available: true}
	p.members[1].health = fakeMemberHealth{done: true, available: false}

	if got := dialTag(t, p); got != "degraded" {
		t.Fatalf("dial landed on %q, want the degraded member after the healthy one failed", got)
	}
	if healthy.dialCalls != 1 || degraded.dialCalls != 1 {
		t.Fatalf("dial calls healthy=%d degraded=%d, want 1/1", healthy.dialCalls, degraded.dialCalls)
	}
}

func TestWholePoolDegradedFallsBackToAllMembers(t *testing.T) {
	a := newSessionTestOutbound("node-a")
	b := newSessionTestOutbound("node-b")
	p := newSessionTestPool(nil, a, b)
	p.members[0].health = fakeMemberHealth{done: true, available: false}
	p.members[1].health = fakeMemberHealth{done: true, available: false}

	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		seen[dialTag(t, p)] = true
	}
	if !seen["node-a"] || !seen["node-b"] {
		t.Fatalf("all-degraded pool must still use every member, saw %v", seen)
	}
}
