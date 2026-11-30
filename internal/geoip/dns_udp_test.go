package geoip

import (
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

// serveA starts a minimal UDP DNS server that answers every A query with ip.
// It keeps the real net.Resolver path under test without adding a DNS library.
func serveA(t *testing.T, ip net.IP) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	v4 := ip.To4()
	if v4 == nil {
		t.Fatal("serveA needs an IPv4 address")
	}
	go func() {
		buf := make([]byte, 512)
		for {
			n, peer, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			query := append([]byte(nil), buf[:n]...)
			questionEnd := dnsQuestionEnd(query)
			if questionEnd <= 12 || questionEnd > len(query) {
				continue
			}
			header := make([]byte, 12)
			copy(header, query[:12])
			header[2], header[3] = 0x81, 0x80 // response, recursion available, NOERROR
			binary.BigEndian.PutUint16(header[4:6], 1)
			binary.BigEndian.PutUint16(header[6:8], 1)
			binary.BigEndian.PutUint16(header[8:10], 0)
			binary.BigEndian.PutUint16(header[10:12], 0)
			answer := []byte{0xC0, 0x0C, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0x00, 0x3C, 0x00, 0x04}
			answer = append(answer, v4...)
			response := append(header, query[12:questionEnd]...)
			response = append(response, answer...)
			_, _ = conn.WriteTo(response, peer)
		}
	}()
	return conn.LocalAddr().String()
}

func dnsQuestionEnd(msg []byte) int {
	if len(msg) < 12 {
		return 0
	}
	i := 12
	for i < len(msg) {
		length := int(msg[i])
		i++
		if length == 0 {
			break
		}
		i += length
	}
	return i + 4
}

func TestLookupWithServerResolvesThroughUDP(t *testing.T) {
	addr := serveA(t, net.ParseIP("203.0.113.9"))
	resolve, _ := newServerResolver([]string{addr}, 2*time.Second, lookupWithServer)
	ips, err := resolve(context.Background(), "example.test")
	if err != nil {
		t.Fatal(err)
	}
	if len(ips) == 0 || ips[0].IP.String() != "203.0.113.9" {
		t.Fatalf("ips = %v", ips)
	}
}

func TestLookupFallsBackToReachableServer(t *testing.T) {
	addr := serveA(t, net.ParseIP("198.51.100.7"))
	// 127.0.0.1:1 is almost certainly closed: the first attempt fails and the
	// resolver must move on to the working server.
	resolve, _ := newServerResolver([]string{"127.0.0.1:1", addr}, 300*time.Millisecond, lookupWithServer)
	ips, err := resolve(context.Background(), "fallback.test")
	if err != nil {
		t.Fatal(err)
	}
	if len(ips) == 0 || ips[0].IP.String() != "198.51.100.7" {
		t.Fatalf("ips = %v", ips)
	}
}
