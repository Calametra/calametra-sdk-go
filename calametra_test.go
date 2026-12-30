// SPDX-License-Identifier: MIT
package calametra

import (
	"strings"
	"sync"
	"testing"
)

func TestVersionIsValidSemVer(t *testing.T) {
	parts := strings.Split(Version, ".")
	if len(parts) != 3 {
		t.Fatalf("expected Version %q to have 3 dot-separated SemVer segments", Version)
	}
	for _, seg := range parts {
		if len(seg) == 0 {
			t.Fatalf("expected non-empty SemVer segment in %q", Version)
		}
		for i := range len(seg) {
			if seg[i] < '0' || seg[i] > '9' {
				t.Fatalf("expected ASCII digits in SemVer %q, got %q", Version, seg)
			}
		}
	}
}

func TestLocalStubPrimitivesAndDeterministicRNG(t *testing.T) {
	t.Setenv("CALAMETRA_SDK_LOCAL_STUB", "1")
	ResetLocalStubForTesting()
	t.Cleanup(ResetLocalStubForTesting)
	LocalReset()
	LocalSeed(1337)
	r0 := RandU64()
	r1 := RandU64()
	LocalSeed(1337)
	if got := RandU64(); got != r0 {
		t.Fatalf("expected deterministic r0=%d, got %d", r0, got)
	}
	if got := RandU64(); got != r1 {
		t.Fatalf("expected deterministic r1=%d, got %d", r1, got)
	}

	SetupComplete(3)
	if !AssertAlways(10, true, 0) {
		t.Fatalf("AssertAlways(true) should return true")
	}
	if AssertAlways(11, false, 7) {
		t.Fatalf("AssertAlways(false) should return false")
	}
	AssertSometimes(20, true, 1)
	AssertSometimes(21, false, 2)
	AssertReachable(30, 42)
	Metric(40, 100)
	Finish(42)

	c := GetLocalCounts()
	if c.SetupComplete != 1 || c.AlwaysPass != 1 || c.AlwaysFail != 1 ||
		c.SometimesTotal != 2 || c.SometimesTrue != 1 ||
		c.ReachableHits != 1 || c.MetricCalls != 1 || c.FinishCalls != 1 ||
		c.LastFinishStatus != 42 {
		t.Fatalf("unexpected local stub counts: %+v", c)
	}

	LocalReset()
	if got := GetLocalCounts().LastFinishStatus; got != 0 {
		t.Fatalf("expected LastFinishStatus reset to 0, got %d", got)
	}
}

func TestLocalStubCachesEnvUntilReset(t *testing.T) {
	t.Setenv("CALAMETRA_SDK_LOCAL_STUB", "1")
	ResetLocalStubForTesting()
	t.Cleanup(ResetLocalStubForTesting)
	LocalReset()

	// First call caches CALAMETRA_SDK_LOCAL_STUB=1 via atomic tri-state.
	SetupComplete(1)
	// Clearing the env var without ResetLocalStubForTesting must keep using the cached value.
	t.Setenv("CALAMETRA_SDK_LOCAL_STUB", "0")
	SetupComplete(2)
	if got := GetLocalCounts().SetupComplete; got != 2 {
		t.Fatalf("expected cached local-stub mode to record 2 setup calls, got %d", got)
	}
}

func TestResetLocalStubConcurrentRaceFree(t *testing.T) {
	t.Setenv("CALAMETRA_SDK_LOCAL_STUB", "1")
	ResetLocalStubForTesting()
	t.Cleanup(ResetLocalStubForTesting)
	LocalReset()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				ResetLocalStubForTesting()
				_ = RandU64()
				SetupComplete(1)
			}
		}()
	}
	wg.Wait()
	if got := GetLocalCounts().SetupComplete; got != 800 {
		t.Fatalf("expected 800 setup calls, got %d", got)
	}
}

func TestCatalogIDGoldenVectors(t *testing.T) {
	// Inlined from fixtures/sdk/catalog_v1_vectors.json so clean-room
	// scripts/sdk_conformance.py works outside the monorepo.
	vectors := []struct {
		kind string
		name string
		want uint32
	}{
		{"always", "relay_open_after_cancel", 0xbdab1c4c},
		{"always", "no_double_commit", 0xfc73aa8d},
		{"sometimes", "raft_leader_elected", 0x539044bf},
		{"sometimes", "retry_path_taken", 0x73573079},
		{"reachable", "relay_close_path", 0x547c6b22},
		{"reachable", "boot_complete", 0x972fa1ec},
		{"metric", "tx_latency_us", 0x289a316d},
		{"metric", "queue_depth", 0x9a4f000e},
		{"always", "café_invariante_日本語", 0x0d42a14d},
		// Zero-ID vector: 0 is a valid u32 ID with no artificial remap.
		{"always", "1zvsya", 0x00000000},
		// Known collision pair in same kind.
		{"always", "col_e7f2e1bf", 0xe6f39553},
		{"always", "col_3dd5ba4a", 0xe6f39553},
		// Cross-kind same-ID pair.
		{"always", "x_408290a6", 0xd5c4159b},
		{"sometimes", "y_3f3cf44e", 0xd5c4159b},
	}

	for _, tc := range vectors {
		if got := CatalogID(tc.kind, tc.name); got != tc.want {
			t.Errorf("CatalogID(%q, %q) = 0x%08x (%d), want 0x%08x (%d)", tc.kind, tc.name, got, got, tc.want, tc.want)
		}
	}

	// Domain separation: identical name under different kinds produces distinct IDs.
	idA := CatalogID("always", "same_name")
	idS := CatalogID("sometimes", "same_name")
	idR := CatalogID("reachable", "same_name")
	idM := CatalogID("metric", "same_name")
	if idA == idS || idA == idR || idA == idM || idS == idR || idS == idM || idR == idM {
		t.Fatalf("expected domain-separated IDs for same_name, got always=0x%08x sometimes=0x%08x reachable=0x%08x metric=0x%08x", idA, idS, idR, idM)
	}

	// Boundary: exactly 128 UTF-8 bytes is valid (ASCII and multi-byte).
	maxASCII := strings.Repeat("a", 128)
	_ = CatalogID("always", maxASCII)
	maxUTF8 := strings.Repeat("é", 64) // 64 * 2 bytes = 128 bytes
	_ = CatalogID("metric", maxUTF8)
}

func assertPanics(t *testing.T, label string, fn func()) {
	t.Helper()
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected panic for %s, but did not panic", label)
		}
	}()
	fn()
}

func TestCatalogIDValidationPanics(t *testing.T) {
	badKinds := []string{"", "metrics", "ALWAYS", "unknown"}
	for _, k := range badKinds {
		assertPanics(t, "kind="+k, func() { _ = CatalogID(k, "valid_name") })
	}

	badNames := []struct {
		label string
		name  string
	}{
		{"empty", ""},
		{"129_ascii_bytes", strings.Repeat("a", 129)},
		{"130_utf8_bytes", strings.Repeat("é", 65)},
		{"spaces_only", "   "},
		{"unicode_nbsp_only", "\u00a0\u2003"},
		{"nul_byte", "foo\x00bar"},
		{"newline_c0", "foo\nbar"},
		{"tab_c0", "foo\tbar"},
		{"us_c0", "foo\x1fbar"},
		{"del_7f", "foo\x7fbar"},
		{"c1_80", "foo\u0080bar"},
		{"c1_9f", "foo\u009fbar"},
		{"invalid_utf8", string([]byte{'a', 0xff, 'b'})},
	}
	for _, tc := range badNames {
		assertPanics(t, "name="+tc.label, func() { _ = CatalogID("always", tc.name) })
	}
}

func TestNamedWrappersLocalStub(t *testing.T) {
	t.Setenv("CALAMETRA_SDK_LOCAL_STUB", "1")
	ResetLocalStubForTesting()
	t.Cleanup(ResetLocalStubForTesting)
	LocalReset()

	if !AssertAlwaysNamed("one_row_per_scan", true, 10) {
		t.Fatalf("AssertAlwaysNamed(true) should return true")
	}
	if AssertAlwaysNamed("one_row_per_scan", false, 11) {
		t.Fatalf("AssertAlwaysNamed(false) should return false")
	}
	AssertSometimesNamed("raft_leader_elected", true, 1)
	AssertSometimesNamed("retry_path_taken", false, 2)
	AssertReachableNamed("inventory_commit", 42)
	MetricNamed("tx_latency_us", 250)

	c := GetLocalCounts()
	if c.AlwaysPass != 1 || c.AlwaysFail != 1 ||
		c.SometimesTotal != 2 || c.SometimesTrue != 1 ||
		c.ReachableHits != 1 || c.MetricCalls != 1 {
		t.Fatalf("unexpected local stub counts for named wrappers: %+v", c)
	}
}

func TestNamedWrappersPanicBeforeTransportInBothModes(t *testing.T) {
	modes := []struct {
		name string
		env  string
	}{
		{"local_stub", "1"},
		{"guest_mode", "0"},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			t.Setenv("CALAMETRA_SDK_LOCAL_STUB", m.env)
			ResetLocalStubForTesting()
			t.Cleanup(ResetLocalStubForTesting)

			assertPanics(t, "AssertAlwaysNamed empty", func() { _ = AssertAlwaysNamed("", true, 0) })
			assertPanics(t, "AssertSometimesNamed control", func() { AssertSometimesNamed("bad\nname", true, 0) })
			assertPanics(t, "AssertReachableNamed whitespace", func() { AssertReachableNamed("   ", 0) })
			assertPanics(t, "MetricNamed overlong", func() { MetricNamed(strings.Repeat("x", 129), 1) })
		})
	}
}

func TestNativeAutoNoOpOutsideVMX(t *testing.T) {
	if forceLocalStub {
		t.Skip("built with -tags calametra_local")
	}
	t.Setenv("CALAMETRA_SDK_LOCAL_STUB", "0")
	ResetLocalStubForTesting()
	t.Cleanup(ResetLocalStubForTesting)

	if SDKPresent() {
		t.Fatalf("expected SDKPresent() == false on native host outside Calametra VMX")
	}
	SetupComplete(0)
	r1 := RandU64()
	r2 := RandU64()
	if r1 == 0 || r2 == 0 || r1 == r2 {
		t.Fatalf("expected distinct non-zero OS RNG draws outside VMX, got r1=%d r2=%d", r1, r2)
	}
	if !AssertAlways(1, true, 0) {
		t.Fatalf("AssertAlways(true) should return true")
	}
	if AssertAlways(1, false, 0) {
		t.Fatalf("AssertAlways(false) should return false")
	}
	AssertSometimes(2, true, 0)
	AssertReachable(3, 0)
	Metric(4, 42)
	Finish(1) // Must NOT exit or SIGILL outside VMX.
}
