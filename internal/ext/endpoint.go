package ext

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"

	"easy_proxies/internal/config"
)

// endpointKey returns the canonical ip:port (or host:port) identity of a
// candidate. Protocol, credentials and display names are ignored so the same
// server is not verified once per source or URI variant. An empty result means
// the URI does not expose both a host and a port; callers then fall back to
// NodeKey so no node is silently dropped.
func endpointKey(n config.NodeConfig) string {
	host, port := upstreamAddress(n.URI)
	if host == "" || port == "" {
		return ""
	}
	return normalizeEndpointHost(host) + ":" + port
}

// candidateKey is the blacklist/dedupe key for a candidate: the endpoint when it
// can be derived, otherwise the port-stable node identity.
func candidateKey(n config.NodeConfig) string {
	if key := endpointKey(n); key != "" {
		return key
	}
	return n.NodeKey()
}

// nodeGroup is one upstream endpoint plus every candidate URI that resolves to
// it. Verification dials the first URI once and applies the verdict to the rest.
type nodeGroup struct {
	key   string
	nodes []config.NodeConfig
}

// groupCandidates collapses candidates that share an ip:port. Duplicates counts
// the extra URIs so the refresh summary can explain the reduced dial count.
func groupCandidates(nodes []config.NodeConfig) (groups []*nodeGroup, duplicates int) {
	groups = make([]*nodeGroup, 0, len(nodes))
	byKey := make(map[string]*nodeGroup, len(nodes))
	for _, n := range nodes {
		key := candidateKey(n)
		if existing, ok := byKey[key]; ok {
			existing.nodes = append(existing.nodes, n)
			duplicates++
			continue
		}
		g := &nodeGroup{key: key, nodes: []config.NodeConfig{n}}
		byKey[key] = g
		groups = append(groups, g)
	}
	return groups, duplicates
}

// upstreamAddress extracts the upstream host and port from a proxy URI. It
// understands authority-style links plus the two base64 payload shapes (vmess
// JSON and legacy ss) that carry the address outside a URL authority.
func upstreamAddress(uri string) (host, port string) {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return "", ""
	}
	if idx := strings.Index(uri, "://"); idx > 0 {
		scheme := strings.ToLower(uri[:idx])
		payload := uri[idx+3:]
		if !strings.Contains(payload, "@") {
			switch scheme {
			case "vmess":
				return vmessAddress(payload)
			case "ss":
				return legacyShadowSocksAddress(payload)
			}
		}
	}
	authority := uri
	if idx := strings.Index(authority, "://"); idx >= 0 {
		authority = authority[idx+3:]
	}
	if idx := strings.IndexAny(authority, "/?#"); idx >= 0 {
		authority = authority[:idx]
	}
	if idx := strings.LastIndex(authority, "@"); idx >= 0 {
		authority = authority[idx+1:]
	}
	h, p, ok := splitHostPort(authority)
	if !ok {
		return "", ""
	}
	return h, p
}

func splitHostPort(authority string) (host, port string, ok bool) {
	authority = strings.TrimSpace(authority)
	if authority == "" {
		return "", "", false
	}
	if h, p, err := net.SplitHostPort(authority); err == nil && h != "" && p != "" {
		return strings.Trim(h, "[]"), p, true
	}
	// Missing brackets or unusual formatting: fall back to the last colon.
	idx := strings.LastIndex(authority, ":")
	if idx <= 0 || idx == len(authority)-1 {
		return "", "", false
	}
	h, p := authority[:idx], authority[idx+1:]
	if !isNumeric(p) {
		return "", "", false
	}
	return strings.Trim(h, "[]"), p, true
}

func isNumeric(value string) bool {
	if value == "" {
		return false
	}
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func vmessAddress(payload string) (host, port string) {
	if idx := strings.IndexAny(payload, "#?"); idx >= 0 {
		payload = payload[:idx]
	}
	decoded, err := decodeBase64(strings.TrimSpace(payload))
	if err != nil {
		return "", ""
	}
	var doc struct {
		Address string `json:"add"`
		Port    any    `json:"port"`
	}
	if err := json.Unmarshal(decoded, &doc); err != nil {
		return "", ""
	}
	return doc.Address, portValue(doc.Port)
}

func legacyShadowSocksAddress(payload string) (host, port string) {
	payload = strings.TrimPrefix(strings.TrimSpace(payload), "/")
	if idx := strings.Index(payload, "#"); idx >= 0 {
		payload = payload[:idx]
	}
	if decoded, err := decodeBase64(payload); err == nil {
		payload = string(decoded)
	}
	idx := strings.LastIndex(payload, "@")
	if idx < 0 {
		return "", ""
	}
	h, p, ok := splitHostPort(payload[idx+1:])
	if !ok {
		return "", ""
	}
	return h, p
}

var errInvalidBase64 = errors.New("invalid base64 payload")

func decodeBase64(value string) ([]byte, error) {
	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		if decoded, err := encoding.DecodeString(value); err == nil {
			return decoded, nil
		}
	}
	return nil, errInvalidBase64
}

func portValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

// normalizeEndpointHost lowercases hostnames and canonicalizes IP literals so
// 1.2.3.4, [::1] and 0:0:0:0:0:0:0:1 variants collapse onto one key.
func normalizeEndpointHost(host string) string {
	host = strings.TrimSpace(strings.Trim(host, "[]"))
	if host == "" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return strings.ToLower(host)
}
