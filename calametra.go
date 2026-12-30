// SPDX-License-Identifier: MIT
//
// Package calametra provides a thin, zero-cgo native Intel VT-x VMCALL SDK
// for Go workloads (e.g., etcd, custom Raft/storage servers, Go drivers)
// running inside Calametra System Runtime Linux VMs.
//
// Set CALAMETRA_SDK_LOCAL_STUB=1 (or build with `-tags calametra_local`)
// to run instrumented Go tests deterministically outside Calametra VMX.
package calametra

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// Version is the semantic version of the Calametra Go SDK, kept in lockstep across all SDKs.
const Version = "0.4.0"

const (
	LeafFinish          uint64 = 0xca50
	LeafSetupComplete   uint64 = 0xca52
	LeafAssertAlways    uint64 = 0xca53
	LeafAssertSometimes uint64 = 0xca54
	LeafAssertReachable uint64 = 0xca55
	LeafRandU64         uint64 = 0xca56
	LeafMetric          uint64 = 0xca57
	LeafGuide           uint64 = 0xca5a
	LeafCorrelate       uint64 = 0xca5b

	GuideDirMaxU64 uint8 = 0
	GuideDirMinU64 uint8 = 1
	GuideDirMaxI64 uint8 = 2
	GuideDirMinI64 uint8 = 3

	fnv1a32OffsetBasis uint32 = 0x811c9dc5
	fnv1a32Prime       uint32 = 0x01000193
	maxCatalogNameLen         = 128
)

var (
	// Tri-state cache for CALAMETRA_SDK_LOCAL_STUB: 0 = unset, 1 = disabled, 2 = enabled.
	localStubState atomic.Int32

	localRngState   atomic.Uint64
	localSetup      atomic.Uint64
	localAlwaysOk   atomic.Uint64
	localAlwaysBad  atomic.Uint64
	localSometimes  atomic.Uint64
	localSomeTrue   atomic.Uint64
	localReachable  atomic.Uint64
	localMetrics    atomic.Uint64
	localFinishes   atomic.Uint64
	localLastFinish atomic.Uint64
)

func init() {
	localRngState.Store(0x9e3779b97f4a7c15)
}

// LocalCounts summarizes stub invocations recorded in local-stub mode.
type LocalCounts struct {
	SetupComplete    uint64
	AlwaysPass       uint64
	AlwaysFail       uint64
	SometimesTotal   uint64
	SometimesTrue    uint64
	ReachableHits    uint64
	MetricCalls      uint64
	FinishCalls      uint64
	LastFinishStatus uint64
}

// LocalSeed resets the deterministic local-stub splitmix64 PRNG state.
func LocalSeed(seed uint64) {
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	localRngState.Store(seed)
}

// LocalReset resets local-stub counters and PRNG state for unit tests.
func LocalReset() {
	LocalSeed(0x9e3779b97f4a7c15)
	localSetup.Store(0)
	localAlwaysOk.Store(0)
	localAlwaysBad.Store(0)
	localSometimes.Store(0)
	localSomeTrue.Store(0)
	localReachable.Store(0)
	localMetrics.Store(0)
	localFinishes.Store(0)
	localLastFinish.Store(0)
}

// ResetLocalStubForTesting clears the cached CALAMETRA_SDK_LOCAL_STUB decision.
// Race-free under concurrent SDK calls.
func ResetLocalStubForTesting() {
	localStubState.Store(0)
}

// GetLocalCounts returns the current local-stub counters.
func GetLocalCounts() LocalCounts {
	return LocalCounts{
		SetupComplete:    localSetup.Load(),
		AlwaysPass:       localAlwaysOk.Load(),
		AlwaysFail:       localAlwaysBad.Load(),
		SometimesTotal:   localSometimes.Load(),
		SometimesTrue:    localSomeTrue.Load(),
		ReachableHits:    localReachable.Load(),
		MetricCalls:      localMetrics.Load(),
		FinishCalls:      localFinishes.Load(),
		LastFinishStatus: localLastFinish.Load(),
	}
}

func useLocalStub() bool {
	if forceLocalStub {
		return true
	}
	if state := localStubState.Load(); state != 0 {
		return state == 2
	}
	if os.Getenv("CALAMETRA_SDK_LOCAL_STUB") == "1" {
		localStubState.Store(2)
		return true
	}
	localStubState.Store(1)
	return false
}

func localRandU64() uint64 {
	z := localRngState.Add(0x9e3779b97f4a7c15)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func osRandU64() uint64 {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return binary.LittleEndian.Uint64(buf[:])
	}
	return localRandU64()
}

// SDKPresent reports whether the Calametra hypervisor VMCALL transport is active.
func SDKPresent() bool {
	if useLocalStub() {
		return true
	}
	return nativeSDKPresent()
}

// SetupComplete signals post-boot/post-quorum setup completion to the Calametra barrier snapshot.
func SetupComplete(flags uint64) {
	if useLocalStub() {
		localSetup.Add(1)
		return
	}
	if !nativeSDKPresent() {
		return
	}
	_ = vmcall3(LeafSetupComplete, flags, 0, 0)
}

// AssertAlways evaluates an invariant that must ALWAYS hold. Returns true when cond is true.
func AssertAlways(id uint32, cond bool, detail uint64) bool {
	var c uint64
	if cond {
		c = 1
	}
	if useLocalStub() {
		if cond {
			localAlwaysOk.Add(1)
		} else {
			localAlwaysBad.Add(1)
		}
		return cond
	}
	if !nativeSDKPresent() {
		return cond
	}
	return vmcall3(LeafAssertAlways, uint64(id), c, detail) == 0
}

// AssertAlwaysOrUnreachable evaluates an invariant that must hold whenever reached,
// without failing as UNREACHED when the branch is never entered.
func AssertAlwaysOrUnreachable(id uint32, cond bool, detail uint64) bool {
	return AssertAlways(id, cond, detail)
}

// AssertUnreachable asserts that this code path must never be reached.
func AssertUnreachable(id uint32, detail uint64) {
	_ = AssertAlways(id, false, detail)
}

// AssertSometimes records an anti-vacuity property expected to be true in at least one branch.
func AssertSometimes(id uint32, cond bool, detail uint64) {
	var c uint64
	if cond {
		c = 1
	}
	if useLocalStub() {
		localSometimes.Add(1)
		if cond {
			localSomeTrue.Add(1)
		}
		return
	}
	if !nativeSDKPresent() {
		return
	}
	_ = vmcall3(LeafAssertSometimes, uint64(id), c, detail)
}

// AssertReachable records a milestone expected to be reached in at least one branch.
func AssertReachable(id uint32, detail uint64) {
	if useLocalStub() {
		localReachable.Add(1)
		return
	}
	if !nativeSDKPresent() {
		return
	}
	_ = vmcall3(LeafAssertReachable, uint64(id), detail, 0)
}

// RandU64 draws one deterministic 64-bit value from the Universe ChoiceLog.
func RandU64() uint64 {
	if useLocalStub() {
		return localRandU64()
	}
	if !nativeSDKPresent() {
		return osRandU64()
	}
	return vmcall3(LeafRandU64, 0, 0, 0)
}

// Metric records a numeric customer metric sample into unified SDK Telemetry.
func Metric(id uint32, value uint64) {
	if useLocalStub() {
		localMetrics.Add(1)
		return
	}
	if !nativeSDKPresent() {
		return
	}
	_ = vmcall3(LeafMetric, uint64(id), value, 0)
}

// Guide records a numeric guidance sample (dir in GuideDirMaxU64..=GuideDirMinI64).
func Guide(id uint32, value uint64, dir uint8) {
	if useLocalStub() || !nativeSDKPresent() {
		return
	}
	_ = vmcall3(LeafGuide, uint64(id), value, uint64(dir))
}

// GuideMaximize reports an unsigned u64 value to maximize in guided exploration.
func GuideMaximize(id uint32, value uint64) { Guide(id, value, GuideDirMaxU64) }

// GuideMinimize reports an unsigned u64 value to minimize in guided exploration.
func GuideMinimize(id uint32, value uint64) { Guide(id, value, GuideDirMinU64) }

// GuideMaximizeI64 reports a signed i64 value to maximize in guided exploration.
func GuideMaximizeI64(id uint32, value int64) { Guide(id, uint64(value), GuideDirMaxI64) }

// GuideMinimizeI64 reports a signed i64 value to minimize in guided exploration.
func GuideMinimizeI64(id uint32, value int64) { Guide(id, uint64(value), GuideDirMinI64) }

// Correlate emits a cross-domain causal correlation event linking MCU, bus, WASM, and Linux domains.
func Correlate(spanID uint64, stage uint32, detail uint64) {
	if useLocalStub() || !nativeSDKPresent() {
		return
	}
	_ = vmcall3(LeafCorrelate, spanID, uint64(stage), detail)
}

// Finish signals clean completion (status == 0) or fail-closed exit (status != 0).
func Finish(status uint64) {
	if useLocalStub() {
		localLastFinish.Store(status)
		localFinishes.Add(1)
		return
	}
	if !nativeSDKPresent() {
		return
	}
	vmcallFinish(status)
}

func validateCatalogKind(kind string) {
	switch kind {
	case "always", "always_or_unreachable", "unreachable", "sometimes", "reachable", "metric":
		return
	default:
		panic(fmt.Sprintf("calametra: invalid catalog kind %q (expected always|always_or_unreachable|unreachable|sometimes|reachable|metric)", kind))
	}
}

func validateCatalogName(name string) {
	if len(name) == 0 || len(name) > maxCatalogNameLen {
		panic(fmt.Sprintf("calametra: catalog name UTF-8 length must be 1..=%d, got %d", maxCatalogNameLen, len(name)))
	}
	if !utf8.ValidString(name) {
		panic("calametra: catalog name must be valid UTF-8")
	}
	if strings.TrimSpace(name) == "" {
		panic("calametra: catalog name must not be whitespace-only")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			panic(fmt.Sprintf("calametra: catalog name contains forbidden control character U+%04X", r))
		}
	}
}

// CatalogID computes the canonical domain-separated FNV-1a-32 ID for (kind, name).
// Panics on invalid kind or name in both guest and local-stub modes.
func CatalogID(kind string, name string) uint32 {
	validateCatalogKind(kind)
	validateCatalogName(name)

	h := fnv1a32OffsetBasis
	for i := 0; i < len(kind); i++ {
		h ^= uint32(kind[i])
		h *= fnv1a32Prime
	}
	h ^= uint32(':')
	h *= fnv1a32Prime
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= fnv1a32Prime
	}
	return h
}

// AssertAlwaysNamed evaluates a string-named invariant that must ALWAYS hold.
// Panics on invalid name in both guest and local-stub modes.
func AssertAlwaysNamed(name string, cond bool, detail uint64) bool {
	return AssertAlways(CatalogID("always", name), cond, detail)
}

// AssertAlwaysOrUnreachableNamed evaluates a string-named invariant that must hold whenever reached.
// Panics on invalid name in both guest and local-stub modes.
func AssertAlwaysOrUnreachableNamed(name string, cond bool, detail uint64) bool {
	return AssertAlwaysOrUnreachable(CatalogID("always_or_unreachable", name), cond, detail)
}

// AssertUnreachableNamed asserts that a string-named code path must never be reached.
// Panics on invalid name in both guest and local-stub modes.
func AssertUnreachableNamed(name string, detail uint64) {
	AssertUnreachable(CatalogID("unreachable", name), detail)
}

// AssertSometimesNamed records a string-named anti-vacuity property expected to hold in at least one branch.
// Panics on invalid name in both guest and local-stub modes.
func AssertSometimesNamed(name string, cond bool, detail uint64) {
	AssertSometimes(CatalogID("sometimes", name), cond, detail)
}

// AssertReachableNamed records a string-named milestone expected to be reached in at least one branch.
// Panics on invalid name in both guest and local-stub modes.
func AssertReachableNamed(name string, detail uint64) {
	AssertReachable(CatalogID("reachable", name), detail)
}

// MetricNamed records a string-named numeric customer metric sample into unified SDK Telemetry.
// Panics on invalid name in both guest and local-stub modes.
func MetricNamed(name string, value uint64) {
	Metric(CatalogID("metric", name), value)
}
