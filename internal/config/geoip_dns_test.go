package config

import (
	"reflect"
	"testing"
)

func TestGeoIPDNSServersNormalization(t *testing.T) {
	cfg := GeoIPConfig{
		DNSServer:   "223.5.5.5",
		DNSPort:     5353,
		DNSFallback: []string{"8.8.8.8:53", "2001:4860:4860::8888", " "},
	}
	want := []string{"223.5.5.5:5353", "8.8.8.8:53", "[2001:4860:4860::8888]:5353"}
	if got := cfg.DNSServers(); !reflect.DeepEqual(got, want) {
		t.Fatalf("DNSServers = %v, want %v", got, want)
	}

	temp := GeoIPConfig{DNSServer: "1.1.1.1"}
	if got := temp.DNSServers(); !reflect.DeepEqual(got, []string{"1.1.1.1:53"}) {
		t.Fatalf("default port = %v", got)
	}
	if got := (GeoIPConfig{}).DNSServers(); len(got) != 0 {
		t.Fatalf("unset DNS should stay system default, got %v", got)
	}
	if got := (GeoIPConfig{}).DNSPortOrDefault(); got != DefaultGeoIPDNSPort {
		t.Fatalf("DNSPortOrDefault = %d", got)
	}
}

func TestGeoIPValidateDNS(t *testing.T) {
	valid := []GeoIPConfig{
		{},
		{DNSServer: "223.5.5.5"},
		{DNSServer: "8.8.8.8:5353", DNSFallback: []string{"1.1.1.1"}},
		{DNSServer: "2001:4860:4860::8888"},
		{DNSServer: "[2001:4860:4860::8888]:5353"},
	}
	for _, cfg := range valid {
		if err := cfg.ValidateDNS(); err != nil {
			t.Fatalf("valid DNS rejected: %+v: %v", cfg, err)
		}
	}
	invalid := []GeoIPConfig{
		{DNSServer: "dns.google"},
		{DNSServer: "1.1.1.1:abc"},
		{DNSFallback: []string{"not-an-ip"}},
		{DNSServer: "300.1.1.1"},
	}
	for _, cfg := range invalid {
		if err := cfg.ValidateDNS(); err == nil {
			t.Fatalf("invalid DNS accepted: %+v", cfg)
		}
	}
}
