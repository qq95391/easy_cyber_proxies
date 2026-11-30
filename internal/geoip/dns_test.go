package geoip

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestServerResolverFallsBackInOrder(t *testing.T) {
	var tried []string
	lookup := func(ctx context.Context, server, host string) ([]net.IPAddr, error) {
		tried = append(tried, server)
		if server == "1.1.1.1:53" {
			return nil, errors.New("i/o timeout")
		}
		return []net.IPAddr{{IP: net.ParseIP("203.0.113.9")}}, nil
	}
	resolve, total := newServerResolver([]string{"1.1.1.1:53", "8.8.8.8:53"}, time.Second, lookup)
	if total != 2*time.Second {
		t.Fatalf("total budget = %v, want 2s", total)
	}
	ips, err := resolve(context.Background(), "example.test")
	if err != nil {
		t.Fatal(err)
	}
	if len(ips) != 1 || ips[0].IP.String() != "203.0.113.9" {
		t.Fatalf("ips = %v", ips)
	}
	if want := []string{"1.1.1.1:53", "8.8.8.8:53"}; len(tried) != 2 || tried[0] != want[0] || tried[1] != want[1] {
		t.Fatalf("tried = %v, want %v", tried, want)
	}
}

func TestServerResolverAllServersFail(t *testing.T) {
	lookup := func(ctx context.Context, server, host string) ([]net.IPAddr, error) {
		return nil, errors.New("servfail")
	}
	resolve, _ := newServerResolver([]string{"1.1.1.1:53", "8.8.8.8:53"}, time.Second, lookup)
	if _, err := resolve(context.Background(), "example.test"); err == nil {
		t.Fatal("expected an error when every DNS server fails")
	}

	empty := func(ctx context.Context, server, host string) ([]net.IPAddr, error) { return nil, nil }
	resolve, _ = newServerResolver([]string{"1.1.1.1:53"}, time.Second, empty)
	if _, err := resolve(context.Background(), "example.test"); err == nil {
		t.Fatal("expected an error when DNS returns no address")
	}
}

func TestSetDNSWithoutServersRestoresSystem(t *testing.T) {
	l := &Lookup{}
	l.SetDNS(DNSConfig{Servers: []string{"223.5.5.5:53"}})
	if fn, total := l.resolver(); fn == nil || total != 3*time.Second {
		t.Fatalf("configured resolver = %v/%v", fn != nil, total)
	}
	l.SetDNS(DNSConfig{})
	if fn, total := l.resolver(); fn != nil || total != 0 {
		t.Fatalf("empty DNS must restore system resolver, got fn=%v total=%v", fn != nil, total)
	}
}
