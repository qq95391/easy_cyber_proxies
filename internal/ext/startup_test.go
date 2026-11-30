package ext

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"easy_proxies/internal/config"
)

func TestInitialNodesUsesCacheWithoutNetwork(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "extension_nodes.txt")
	content := "http://1.2.3.4:8080#cached-a\nsocks5://5.6.7.8:1080\n"
	if err := os.WriteFile(cache, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// No registry/verifier: any network attempt would panic, so a passing test
	// proves startup is purely a cache read.
	o := &Orchestrator{ext: config.ExtensionConfig{Enabled: true, CacheFile: cache}}
	nodes, err := o.InitialNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 {
		t.Fatalf("cached nodes = %d, want 2", len(nodes))
	}
	o.mu.RLock()
	admitted := len(o.admitted)
	o.mu.RUnlock()
	if admitted != 2 {
		t.Fatalf("admitted = %d, want the cached set", admitted)
	}

	// A missing cache is a normal cold start, not an error.
	empty := &Orchestrator{ext: config.ExtensionConfig{Enabled: true, CacheFile: filepath.Join(dir, "missing.txt")}}
	if nodes, err := empty.InitialNodes(context.Background()); err != nil || len(nodes) != 0 {
		t.Fatalf("cold start = %v/%d, want nil/0", err, len(nodes))
	}
}
