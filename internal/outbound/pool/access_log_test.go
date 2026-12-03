package pool

import (
	"context"
	"strings"
	"testing"

	"easy_proxies/internal/logs"

	"github.com/sagernet/sing-box/adapter"
	M "github.com/sagernet/sing/common/metadata"
)

func TestLogAccessRecordsTargetDomainNodeAndClient(t *testing.T) {
	previous := logs.Default().MinLevel()
	logs.Default().SetMinLevel(logs.LevelDebug)
	t.Cleanup(func() { logs.Default().SetMinLevel(previous) })

	ctx := adapter.WithContext(context.Background(), &adapter.InboundContext{
		Source:      M.ParseSocksaddr("198.51.100.10:12345"),
		InboundType: "mixed",
	})
	if md := adapter.ContextFrom(ctx); md != nil {
		md.User = "alice.session-1"
	}

	logAccess(ctx, "tcp", M.ParseSocksaddr("example.com:443"), "node-1", "ok", 1, "", 12.5)

	entries := logs.Default().Query(logs.LevelDebug, "access", "example.com", 10)
	if len(entries) != 1 {
		t.Fatalf("expected one access entry, got %+v", entries)
	}
	e := entries[0]
	if e.Level != logs.LevelInfo || e.Category != "access" || e.Source != "node-1" {
		t.Fatalf("entry shape wrong: %+v", e)
	}
	want := map[string]any{
		"target": "example.com:443", "node": "node-1", "user": "alice.session-1",
		"client": "198.51.100.10:12345", "result": "ok", "network": "tcp",
	}
	for key, value := range want {
		if e.Fields[key] != value {
			t.Fatalf("field %s = %v, want %v", key, e.Fields[key], value)
		}
	}
}

func TestLogAccessFailureWithoutSelectedNodeKeepsReason(t *testing.T) {
	previous := logs.Default().MinLevel()
	logs.Default().SetMinLevel(logs.LevelDebug)
	t.Cleanup(func() { logs.Default().SetMinLevel(previous) })

	logAccess(context.Background(), "tcp", M.ParseSocksaddr("203.0.113.200:443"),
		"", "failed", 0, `user pool "fcss" has no available member`, 3)

	entries := logs.Default().Query(logs.LevelDebug, "access", "203.0.113.200", 10)
	if len(entries) != 1 {
		t.Fatalf("expected one access entry, got %+v", entries)
	}
	e := entries[0]
	if e.Source != "" {
		t.Fatalf("no node was selected, source must stay empty: %q", e.Source)
	}
	if !strings.Contains(e.Message, "via - failed") {
		t.Fatalf("message must mark the missing node: %q", e.Message)
	}
	if !strings.Contains(e.Message, `reason=user pool "fcss" has no available member`) {
		t.Fatalf("message must carry the selection error: %q", e.Message)
	}
	if !strings.Contains(e.Message, "elapsed=3ms") {
		t.Fatalf("message must carry elapsed time: %q", e.Message)
	}
	if got, _ := e.Fields["error"].(string); !strings.Contains(got, "no available member") {
		t.Fatalf("structured error missing: %q", got)
	}
}

func TestLogAccessTruncatesLongReasons(t *testing.T) {
	previous := logs.Default().MinLevel()
	logs.Default().SetMinLevel(logs.LevelDebug)
	t.Cleanup(func() { logs.Default().SetMinLevel(previous) })

	logAccess(context.Background(), "tcp", M.ParseSocksaddr("192.0.2.55:80"),
		"node-2", "failed", 1, strings.Repeat("很长的错误", 100), 1)
	entries := logs.Default().Query(logs.LevelDebug, "access", "192.0.2.55", 10)
	if len(entries) != 1 {
		t.Fatalf("expected one access entry, got %+v", entries)
	}
	if !strings.HasSuffix(entries[0].Message, "…") {
		t.Fatalf("long reason must be truncated: %q", entries[0].Message)
	}
	if len([]rune(entries[0].Message)) > 320 {
		t.Fatalf("message too long: %d runes", len([]rune(entries[0].Message)))
	}
}

func TestDialContextLogsSelectionFailureWithReason(t *testing.T) {
	previous := logs.Default().MinLevel()
	logs.Default().SetMinLevel(logs.LevelDebug)
	t.Cleanup(func() { logs.Default().SetMinLevel(previous) })

	// An empty pool fails during member selection, before any node is chosen.
	p := newTestPool()
	if _, err := p.DialContext(context.Background(), "tcp", M.ParseSocksaddr("198.18.7.7:443")); err == nil {
		t.Fatal("dial against an empty pool must fail")
	}
	entries := logs.Default().Query(logs.LevelDebug, "access", "198.18.7.7", 10)
	if len(entries) != 1 {
		t.Fatalf("expected one access entry, got %+v", entries)
	}
	e := entries[0]
	if e.Source != "" {
		t.Fatalf("source must stay empty when no member was selected: %q", e.Source)
	}
	if !strings.Contains(e.Message, "via - failed") || !strings.Contains(e.Message, "reason=") {
		t.Fatalf("selection failure must carry a reason: %q", e.Message)
	}
}

func TestLogAccessMarksFailuresAsWarnAndSanitizesErrors(t *testing.T) {
	previous := logs.Default().MinLevel()
	logs.Default().SetMinLevel(logs.LevelDebug)
	t.Cleanup(func() { logs.Default().SetMinLevel(previous) })

	logAccess(context.Background(), "tcp", M.ParseSocksaddr("203.0.113.9:80"),
		"node-2", "failed", 2, `dial failed: Get "https://api.example/get?token=SECRET": timeout`, 30)

	entries := logs.Default().Query(logs.LevelDebug, "access", "203.0.113.9", 10)
	if len(entries) != 1 || entries[0].Level != logs.LevelWarn {
		t.Fatalf("failed access must be WARN: %+v", entries)
	}
	errText, _ := entries[0].Fields["error"].(string)
	if strings.Contains(errText, "SECRET") || strings.Contains(errText, "token=") {
		t.Fatalf("error leaked credentials: %s", errText)
	}
}
