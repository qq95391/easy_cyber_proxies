package monitor

import (
	"testing"
	"time"
)

// TestProbeAllNodes_NoProbeTargetMarksAvailable is the regression guard for the
// probe de-duplication refactor. The per-pool startup probe used to mark all
// nodes available when no probe target was configured. After removing it and
// routing all probing through the monitor, probeAllNodes must take over that
// role: with no probe target (entry.probe == nil), it marks every node
// initialCheckDone+available — otherwise nodes stay unchecked forever and the
// export / "healthy online" count both read zero.
func TestProbeAllNodes_NoProbeTargetMarksAvailable(t *testing.T) {
	// Empty ProbeTarget => probeReady=false, and Register without SetProbe leaves
	// entry.probe == nil, mirroring the "no probe target" runtime state.
	mgr, err := NewManager(Config{ProbeTarget: ""})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if mgr.probeReady {
		t.Fatal("probeReady should be false with an empty probe target")
	}

	mgr.Register(NodeInfo{Tag: "n1", URI: "vless://a@a.com:443"})
	mgr.Register(NodeInfo{Tag: "n2", URI: "vless://b@b.com:443"})

	// StartPeriodicHealthCheck's !probeReady branch runs probeAllNodes once.
	mgr.StartPeriodicHealthCheck(5*time.Minute, 8*time.Second)

	snaps := mgr.SnapshotFiltered(true) // strict: InitialCheckDone && Available
	if len(snaps) != 2 {
		t.Fatalf("expected both nodes marked available without a probe target, got %d", len(snaps))
	}
	for _, s := range snaps {
		if !s.InitialCheckDone || !s.Available {
			t.Errorf("node %q: InitialCheckDone=%v Available=%v, want both true",
				s.Tag, s.InitialCheckDone, s.Available)
		}
	}
}

// TestClampProbeConcurrency_Bounds verifies the [2, 1024] range: the default is
// deliberately quiet (8) because the sweep shares the uplink with live traffic,
// while large inventories can still be configured for a fast initial sweep.
func TestClampProbeConcurrency_Bounds(t *testing.T) {
	cases := []struct {
		in, want int
	}{
		{0, 8},     // unset -> quiet default
		{-5, 8},    // invalid -> default
		{1, 2},     // below floor -> 2
		{3, 3},     // small explicit value honored
		{8, 8},     // default
		{512, 512}, // mid-range honored (the point of the high ceiling)
		{1024, 1024},
		{5000, 1024}, // above ceiling -> 1024
	}
	for _, c := range cases {
		if got := clampProbeConcurrency(c.in); got != c.want {
			t.Errorf("clampProbeConcurrency(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}
