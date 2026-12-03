package pool

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"easy_proxies/internal/metrics"

	"github.com/sagernet/sing/common/metadata"
	"github.com/sony/gobreaker/v2"
)

// breakerSet owns one three-state circuit breaker per node tag. It is an
// additional gate in front of the existing shared-state blacklist/cooldown
// logic, so a node that is failing repeatedly stops being selected before a
// real request has to discover it.
type breakerSet struct {
	mu        sync.Mutex
	breakers  map[string]*gobreaker.TwoStepCircuitBreaker[struct{}]
	enabled   bool
	threshold uint32
	timeout   time.Duration
}

func newBreakerSet(enabled bool, threshold int, timeout time.Duration) *breakerSet {
	if threshold < 1 {
		threshold = 5
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &breakerSet{
		breakers:  make(map[string]*gobreaker.TwoStepCircuitBreaker[struct{}]),
		enabled:   enabled,
		threshold: uint32(threshold),
		timeout:   timeout,
	}
}

func (b *breakerSet) forNode(tag string) *gobreaker.TwoStepCircuitBreaker[struct{}] {
	// Tests and lightweight fixtures may construct a pool without newPool.
	if b == nil || !b.enabled {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if cb := b.breakers[tag]; cb != nil {
		return cb
	}
	threshold := b.threshold
	cb := gobreaker.NewTwoStepCircuitBreaker[struct{}](gobreaker.Settings{
		Name:        tag,
		MaxRequests: 1,
		Timeout:     b.timeout,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures >= threshold
		},
		OnStateChange: func(name string, from, to gobreaker.State) {
			metrics.Default().RecordCircuitTransition(name, stateLabel(from), stateLabel(to))
			logCircuitTransition(name, stateLabel(from), stateLabel(to))
			switch to {
			case gobreaker.StateOpen:
				metrics.Default().IncNodeEvicted(name)
			case gobreaker.StateClosed:
				if from == gobreaker.StateHalfOpen {
					metrics.Default().IncNodeRecovered(name)
				}
			}
		},
		IsSuccessful: func(err error) bool {
			return err == nil || isBreakerRejection(err)
		},
	})
	b.breakers[tag] = cb
	return cb
}

// Allow returns a completion callback plus a rejection error. Rejections are
// not node failures: they mean the breaker deliberately skipped the dial.
func (b *breakerSet) Allow(tag string) (func(error), error) {
	cb := b.forNode(tag)
	if cb == nil {
		return func(error) {}, nil
	}
	return cb.Allow()
}

// Finish records a half-open probe result for observability.
func (b *breakerSet) Finish(tag string, err error) {
	cb := b.forNode(tag)
	if cb == nil || cb.State() != gobreaker.StateHalfOpen {
		return
	}
	result := "success"
	if err != nil && !isBreakerRejection(err) {
		result = "failure"
	}
	metrics.Default().RecordHalfOpenProbe(tag, result)
}

// IsOpen lets selection skip nodes whose breaker is open.
func (b *breakerSet) IsOpen(tag string) bool {
	cb := b.forNode(tag)
	return cb != nil && cb.State() == gobreaker.StateOpen
}

const (
	queueWaitTick     = 50 * time.Millisecond
	maxQueueWaitTicks = 6
)

// waitForRecoverableNode waits one tick inside the switch budget. It returns
// false as soon as the budget is exhausted.
func waitForRecoverableNode(ctx context.Context) bool {
	timer := time.NewTimer(queueWaitTick)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// dialMember applies the per-dial deadline and the breaker gate. A breaker
// rejection is returned as an error so the caller can skip the node without
// recording it as an upstream failure.
func (p *poolOutbound) dialMember(ctx context.Context, member *memberState, network string, destination metadata.Socksaddr) (net.Conn, error) {
	done, allowErr := p.breakers.Allow(member.tag)
	if allowErr != nil {
		return nil, allowErr
	}
	dialCtx := ctx
	dialTimeout := p.options.DialTimeout
	if dialTimeout <= 0 && p.options.SwitchBudget > 0 {
		// A single dial must not consume the whole failover budget: cap it so a
		// stalled upstream leaves time for at least one reroute.
		dialTimeout = p.options.SwitchBudget / 2
		if dialTimeout > 2*time.Second {
			dialTimeout = 2 * time.Second
		}
		if dialTimeout < 100*time.Millisecond {
			dialTimeout = 100 * time.Millisecond
		}
	}
	if dialTimeout > 0 {
		var cancel context.CancelFunc
		dialCtx, cancel = context.WithTimeout(ctx, dialTimeout)
		defer cancel()
	}
	conn, err := member.outbound.DialContext(dialCtx, network, destination)
	p.breakers.Finish(member.tag, err)
	done(err)
	return conn, err
}

func isBreakerRejection(err error) bool {
	return errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests)
}

// dialDirect is the per-pool "direct" fallback: dial the destination from the
// host itself, bypassing every upstream node. It deliberately honours the same
// per-dial deadline as node dials so a stalled fallback cannot outlive the
// switch budget.
func (p *poolOutbound) dialDirect(ctx context.Context, network string, destination metadata.Socksaddr) (net.Conn, error) {
	dialCtx := ctx
	if p.options.DialTimeout > 0 {
		var cancel context.CancelFunc
		dialCtx, cancel = context.WithTimeout(ctx, p.options.DialTimeout)
		defer cancel()
	}
	var dialer net.Dialer
	return dialer.DialContext(dialCtx, network, destination.String())
}

// listenPacketDirect is the UDP counterpart of dialDirect.
func (p *poolOutbound) listenPacketDirect(ctx context.Context, destination metadata.Socksaddr) (net.PacketConn, error) {
	network, address := "udp4", "0.0.0.0:0"
	if destination.IsIPv6() {
		network, address = "udp6", "[::]:0"
	}
	var listenConfig net.ListenConfig
	return listenConfig.ListenPacket(ctx, network, address)
}

func stateLabel(state gobreaker.State) string {
	switch state {
	case gobreaker.StateClosed:
		return "closed"
	case gobreaker.StateHalfOpen:
		return "half_open"
	case gobreaker.StateOpen:
		return "open"
	default:
		return "unknown"
	}
}
