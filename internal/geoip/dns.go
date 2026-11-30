package geoip

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

// DNSConfig configures the resolver used for region lookups. Servers are
// tried in order; an empty list keeps the system resolver.
type DNSConfig struct {
	Servers []string // host:port entries
	Timeout time.Duration
}

// serverLookup resolves host through one DNS server. It is a variable so tests
// can exercise retry/fallback ordering without a live DNS server.
type serverLookup func(ctx context.Context, server, host string) ([]net.IPAddr, error)

func lookupWithServer(ctx context.Context, server, host string) ([]net.IPAddr, error) {
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server)
		},
	}
	return resolver.LookupIPAddr(ctx, host)
}

// SetDNS switches region lookups to the configured servers, trying them in
// order and falling back to the next one on failure. An empty server list
// restores the system resolver. It only affects region lookups, not node
// connections or subscription fetches.
func (l *Lookup) SetDNS(cfg DNSConfig) {
	if l == nil {
		return
	}
	servers := make([]string, 0, len(cfg.Servers))
	for _, server := range cfg.Servers {
		if server = strings.TrimSpace(server); server != "" {
			servers = append(servers, server)
		}
	}
	if len(servers) == 0 {
		l.setResolveHost(nil, 0)
		return
	}
	resolve, total := newServerResolver(servers, cfg.Timeout, lookupWithServer)
	l.setResolveHost(resolve, total)
}

// newServerResolver builds the retry wrapper and the overall lookup budget.
func newServerResolver(servers []string, timeout time.Duration, lookup serverLookup) (func(context.Context, string) ([]net.IPAddr, error), time.Duration) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	total := time.Duration(len(servers)) * timeout
	if total > 15*time.Second {
		total = 15 * time.Second
	}
	resolve := func(ctx context.Context, host string) ([]net.IPAddr, error) {
		var lastErr error
		for _, server := range servers {
			attemptCtx, cancel := context.WithTimeout(ctx, timeout)
			ips, err := lookup(attemptCtx, server, host)
			cancel()
			if err == nil && len(ips) > 0 {
				return ips, nil
			}
			if err == nil {
				err = fmt.Errorf("dns %s: no address for %s", server, host)
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("no dns server configured")
		}
		return nil, lastErr
	}
	return resolve, total
}

func (l *Lookup) setResolveHost(resolve func(context.Context, string) ([]net.IPAddr, error), total time.Duration) {
	l.dnsMu.Lock()
	l.resolveHost = resolve
	l.resolveTotal = total
	l.dnsMu.Unlock()
}

// resolver returns the configured lookup function and the budget for one host.
// A nil function means the system resolver should be used.
func (l *Lookup) resolver() (func(context.Context, string) ([]net.IPAddr, error), time.Duration) {
	l.dnsMu.RLock()
	defer l.dnsMu.RUnlock()
	return l.resolveHost, l.resolveTotal
}
