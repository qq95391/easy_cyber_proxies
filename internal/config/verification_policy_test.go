package config

import (
	"testing"
	"time"
)

func TestVerificationBatchDefaultsAndClamp(t *testing.T) {
	var defaults VerificationConfig
	size, interval := defaults.VerificationBatch()
	if size != 5 || interval != 200*time.Millisecond {
		t.Fatalf("defaults = %d/%v, want 5/200ms", size, interval)
	}

	custom := VerificationConfig{BatchSize: 20, BatchInterval: "1s"}
	if size, interval = custom.VerificationBatch(); size != 20 || interval != time.Second {
		t.Fatalf("custom = %d/%v", size, interval)
	}

	noPause := VerificationConfig{BatchInterval: "0s"}
	if _, interval = noPause.VerificationBatch(); interval != 0 {
		t.Fatalf("0s batch interval = %v, want 0", interval)
	}

	huge := VerificationConfig{BatchSize: 5000}
	if size, _ = huge.VerificationBatch(); size != 1000 {
		t.Fatalf("batch size clamp = %d, want 1000", size)
	}
}

func TestBlacklistPersistDefaultsToEnabled(t *testing.T) {
	var cfg VerificationConfig
	if !cfg.BlacklistPersistEnabled() {
		t.Fatal("omitted blacklist_persist must default to enabled")
	}
	disabled := false
	cfg.BlacklistPersist = &disabled
	if cfg.BlacklistPersistEnabled() {
		t.Fatal("explicit false must disable persistence")
	}
	if cfg.BlacklistPersist == nil || *cfg.BlacklistPersist {
		t.Fatal("pointer value must be preserved")
	}
}

func TestValidateExtensionConfigChecksBlacklistDurations(t *testing.T) {
	if err := ValidateExtensionConfig(ExtensionConfig{}); err != nil {
		t.Fatalf("empty extension config must validate: %v", err)
	}
	valid := ExtensionConfig{Verification: VerificationConfig{
		BlacklistTimeout: "5m", BlacklistUnreachable: "15m", BlacklistScore: "30m",
		BlacklistHard: "2h", BatchSize: 5, BatchInterval: "200ms", ActiveConnectionLimit: intPtr(100),
	}}
	if err := ValidateExtensionConfig(valid); err != nil {
		t.Fatalf("valid blacklist settings rejected: %v", err)
	}
	for _, bad := range []VerificationConfig{
		{BlacklistTimeout: "soon"},
		{BlacklistUnreachable: "1 day"},
		{BlacklistHard: "-5m"},
		{BatchInterval: "fast"},
	} {
		if err := ValidateExtensionConfig(ExtensionConfig{Verification: bad}); err == nil {
			t.Fatalf("invalid duration accepted: %+v", bad)
		}
	}
	if err := ValidateExtensionConfig(ExtensionConfig{Verification: VerificationConfig{BatchSize: 2000}}); err == nil {
		t.Fatal("out-of-range batch_size accepted")
	}
	if err := ValidateExtensionConfig(ExtensionConfig{Verification: VerificationConfig{ActiveConnectionLimit: intPtr(-1)}}); err == nil {
		t.Fatal("negative active_connection_limit accepted")
	}
}

func intPtr(value int) *int { return &value }

func TestActiveConnectionLimitDefaultsToEnabled(t *testing.T) {
	var cfg VerificationConfig
	if got := cfg.ActiveConnectionLimitOrDefault(); got != DefaultActiveConnectionLimit {
		t.Fatalf("default limit = %d, want %d", got, DefaultActiveConnectionLimit)
	}
	off := 0
	cfg.ActiveConnectionLimit = &off
	if got := cfg.ActiveConnectionLimitOrDefault(); got != 0 {
		t.Fatalf("explicit 0 = %d, want disabled", got)
	}
	custom := 25
	cfg.ActiveConnectionLimit = &custom
	if got := cfg.ActiveConnectionLimitOrDefault(); got != 25 {
		t.Fatalf("custom limit = %d, want 25", got)
	}
}

func TestManagedProbeDefaultsAreQuiet(t *testing.T) {
	var cfg Config
	if got := cfg.ProbeConcurrencyOrDefault(); got != 8 {
		t.Fatalf("probe concurrency default = %d, want 8", got)
	}
	if got := cfg.ProbeActiveLimitOrDefault(); got != DefaultProbeActiveLimit {
		t.Fatalf("probe active limit default = %d, want %d", got, DefaultProbeActiveLimit)
	}
	cfg.Management.ProbeConcurrency = 32
	limit := 150
	cfg.Management.ProbeActiveLimit = &limit
	if cfg.ProbeConcurrencyOrDefault() != 32 || cfg.ProbeActiveLimitOrDefault() != 150 {
		t.Fatalf("configured probe settings lost: %+v", cfg.Management)
	}
	off := 0
	cfg.Management.ProbeActiveLimit = &off
	if cfg.ProbeActiveLimitOrDefault() != 0 {
		t.Fatal("explicit 0 must disable the probe gate")
	}
}
