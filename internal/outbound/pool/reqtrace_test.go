package pool

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"easy_proxies/internal/reqtrace"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	singlog "github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

type pipeOutbound struct {
	outbound.Adapter
	mu   sync.Mutex
	peer net.Conn
	err  error
}

func newPipeOutbound(tag string) *pipeOutbound {
	return &pipeOutbound{Adapter: outbound.NewAdapter("pipe-test", tag, []string{N.NetworkTCP}, nil)}
}

func (o *pipeOutbound) DialContext(ctx context.Context, _ string, _ M.Socksaddr) (net.Conn, error) {
	o.mu.Lock()
	err := o.err
	o.mu.Unlock()
	if err != nil {
		return nil, err
	}
	client, peer := net.Pipe()
	o.mu.Lock()
	o.peer = peer
	o.mu.Unlock()
	return client, nil
}

func (o *pipeOutbound) ListenPacket(ctx context.Context, _ M.Socksaddr) (net.PacketConn, error) {
	return nil, errors.New("unsupported")
}

func (o *pipeOutbound) Peer() net.Conn {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.peer
}

func newTraceTestPool(o adapter.Outbound) *poolOutbound {
	tag := o.Tag()
	options := normalizeOptions(Options{
		Mode: modeSequential, RetryEnabled: true, RetryAttempts: 1, FailureThreshold: 100,
		Members: []string{tag}, Metadata: map[string]MemberMeta{tag: {Name: tag, Identity: "id-" + tag}},
	})
	return &poolOutbound{
		Adapter: outbound.NewAdapter(Type, "trace-test", []string{N.NetworkTCP}, options.Members),
		ctx:     context.Background(), logger: singlog.NewNOPFactory().Logger(),
		options: options, mode: options.Mode,
		members: []*memberState{{tag: tag, outbound: o, shared: &sharedMemberState{}}},
	}
}

func TestDialTraceRecordsPhasesAndFirstByte(t *testing.T) {
	reqtrace.Default().Reset()
	o := newPipeOutbound("trace-node")
	p := newTraceTestPool(o)

	conn, err := p.DialContext(context.Background(), N.NetworkTCP, M.ParseSocksaddr("example.test:443"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	recs := reqtrace.Default().Snapshot(10)
	if len(recs) != 1 {
		t.Fatalf("expected one trace, got %+v", recs)
	}
	rec := recs[0]
	if rec.Result != "ok" || rec.Node != "trace-node" || rec.FirstByteMS != -1 {
		t.Fatalf("pending trace wrong: %+v", rec)
	}
	if len(rec.Attempts) != 1 || rec.Attempts[0].Node != "trace-node" || rec.Attempts[0].Result != "ok" {
		t.Fatalf("attempt not recorded: %+v", rec.Attempts)
	}

	go func() {
		time.Sleep(10 * time.Millisecond)
		_, _ = o.Peer().Write([]byte("x"))
	}()
	buf := make([]byte, 1)
	if _, err := conn.Read(buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	rec = reqtrace.Default().Snapshot(1)[0]
	if rec.FirstByteMS < 0 || rec.TotalMS != rec.FirstByteMS {
		t.Fatalf("first byte not recorded: %+v", rec)
	}
	_ = conn.Close()
}

func TestDialTraceRecordsFailure(t *testing.T) {
	reqtrace.Default().Reset()
	o := newPipeOutbound("broken-node")
	o.err = errors.New("handshake refused")
	p := newTraceTestPool(o)

	if _, err := p.DialContext(context.Background(), N.NetworkTCP, M.ParseSocksaddr("example.test:443")); err == nil {
		t.Fatal("dial must fail")
	}
	rec := reqtrace.Default().Snapshot(1)[0]
	if rec.Result != "failed" || !strings.Contains(rec.Error, "handshake refused") {
		t.Fatalf("failed trace wrong: %+v", rec)
	}
	if len(rec.Attempts) != 1 || rec.Attempts[0].Result != "failed" {
		t.Fatalf("failed attempt not recorded: %+v", rec.Attempts)
	}
}

func TestDialTraceRecordsSelectionFailure(t *testing.T) {
	reqtrace.Default().Reset()
	p := newTestPool()
	if _, err := p.DialContext(context.Background(), N.NetworkTCP, M.ParseSocksaddr("example.test:443")); err == nil {
		t.Fatal("dial must fail on an empty pool")
	}
	rec := reqtrace.Default().Snapshot(1)[0]
	if rec.Result != "failed" || rec.Error == "" {
		t.Fatalf("selection failure must be traced: %+v", rec)
	}
	if len(rec.Attempts) != 0 {
		t.Fatalf("no dial attempt should be recorded: %+v", rec.Attempts)
	}
}
