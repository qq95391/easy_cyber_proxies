package geoip

import "testing"

func TestISOCodeToRegionBuckets(t *testing.T) {
	cases := map[string]string{
		"CN":   RegionCN,
		"cn":   RegionCN,
		" JP ": RegionJP,
		"DE":   RegionOverseas,
		"GB":   RegionOverseas,
		"RU":   RegionOverseas,
		"":     RegionOther,
		"  ":   RegionOther,
	}
	for iso, want := range cases {
		if got := isoCodeToRegion(iso); got != want {
			t.Fatalf("isoCodeToRegion(%q) = %q, want %q", iso, got, want)
		}
	}
}

func TestAllRegionsIncludesCNOverseasAndUnknown(t *testing.T) {
	seen := make(map[string]bool)
	for _, code := range AllRegions() {
		if seen[code] {
			t.Fatalf("duplicate region %q", code)
		}
		seen[code] = true
		if RegionName(code) == "" || RegionName(code) == "Unknown" && code != RegionOther {
			t.Fatalf("region %q has no display name", code)
		}
		if RegionEmoji(code) == "" {
			t.Fatalf("region %q has no emoji", code)
		}
	}
	for _, code := range []string{RegionCN, RegionOverseas, RegionOther} {
		if !seen[code] {
			t.Fatalf("AllRegions missing %q", code)
		}
	}
	if RegionName(RegionOther) != "Unknown" {
		t.Fatalf("unknown region label = %q", RegionName(RegionOther))
	}
	if RegionName(RegionCN) != "China" || RegionName(RegionOverseas) != "Overseas" {
		t.Fatalf("new region labels = %q/%q", RegionName(RegionCN), RegionName(RegionOverseas))
	}
}
