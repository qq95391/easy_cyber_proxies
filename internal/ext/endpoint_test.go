package ext

import (
	"encoding/base64"
	"testing"

	"easy_proxies/internal/config"
)

func TestEndpointKeyIgnoresProtocolCredentialsAndName(t *testing.T) {
	uris := []string{
		"http://1.2.3.4:8080",
		"socks5://user:pass@1.2.3.4:8080",
		"http://1.2.3.4:8080#display-name",
		"trojan://secret@1.2.3.4:8080?allowInsecure=1",
	}
	for _, uri := range uris {
		if got := endpointKey(config.NodeConfig{URI: uri}); got != "1.2.3.4:8080" {
			t.Fatalf("endpointKey(%q) = %q, want 1.2.3.4:8080", uri, got)
		}
	}
}

func TestEndpointKeyHandlesBase64Payloads(t *testing.T) {
	vmessPayload := base64.StdEncoding.EncodeToString([]byte(`{"add":"5.6.7.8","port":"443","id":"uuid-1"}`))
	cases := map[string]string{
		"vmess://" + vmessPayload + "#node": "5.6.7.8:443",
		"ss://" + base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:pw@9.9.9.9:8388")) + "#ss": "9.9.9.9:8388",
		"ss://" + base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:pw")) + "@10.0.0.1:8388":   "10.0.0.1:8388",
		"http://[::1]:8080":   "::1:8080",
		"HTTP://9.9.9.9:8080": "9.9.9.9:8080",
	}
	for uri, want := range cases {
		if got := endpointKey(config.NodeConfig{URI: uri}); got != want {
			t.Fatalf("endpointKey(%q) = %q, want %q", uri, got, want)
		}
	}
}

func TestCandidateKeyFallsBackToNodeKey(t *testing.T) {
	n := config.NodeConfig{URI: "not-a-valid-uri"}
	if key := candidateKey(n); key == "" || key != n.NodeKey() {
		t.Fatalf("candidateKey = %q, want NodeKey fallback %q", key, n.NodeKey())
	}
	if key := candidateKey(config.NodeConfig{}); key != "" {
		t.Fatalf("empty node key = %q, want empty", key)
	}
}

func TestGroupCandidatesCollapsesSameEndpoint(t *testing.T) {
	nodes := []config.NodeConfig{
		{Name: "http", URI: "http://1.2.3.4:8080"},
		{Name: "socks", URI: "socks5://1.2.3.4:8080"},
		{Name: "other", URI: "http://5.6.7.8:8080"},
	}
	groups, duplicates := groupCandidates(nodes)
	if len(groups) != 2 || duplicates != 1 {
		t.Fatalf("groups=%d duplicates=%d, want 2/1", len(groups), duplicates)
	}
	if len(groups[0].nodes) != 2 || groups[0].key != "1.2.3.4:8080" {
		t.Fatalf("group 0 = %+v", groups[0])
	}
	// The first URI is the verification representative.
	if groups[0].nodes[0].Name != "http" {
		t.Fatalf("representative = %q, want http", groups[0].nodes[0].Name)
	}
}
