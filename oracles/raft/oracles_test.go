// SPDX-License-Identifier: MIT
package raft

import (
	"testing"

	calametra "github.com/calametra/calametra-sdk-go"
)

func setupLocal(t *testing.T) {
	t.Helper()
	t.Setenv("CALAMETRA_SDK_LOCAL_STUB", "1")
	calametra.ResetLocalStubForTesting()
	calametra.LocalReset()
}

func TestPostHealLivenessOraclePassAndStallFail(t *testing.T) {
	setupLocal(t)
	o := NewPostHealLivenessOracle(5)
	o.OnPartitionStart(10)
	o.OnPartitionHeal(10)
	if o.ObserveRound(false, 2, 10) {
		t.Fatal("expected not recovered without leader")
	}
	if !o.ObserveRound(true, 2, 12) {
		t.Fatal("expected recovery once leader commits past 10")
	}
	if !o.VerifyFinished() {
		t.Fatal("expected liveness pass")
	}
	c := calametra.GetLocalCounts()
	if c.AlwaysFail != 0 || c.AlwaysPass == 0 || c.SometimesTrue == 0 {
		t.Fatalf("unexpected pass counts: %+v", c)
	}

	// Negative case: cluster stalls after heal -> must fail always assertion
	setupLocal(t)
	stalled := NewPostHealLivenessOracle(2)
	stalled.OnPartitionStart(20)
	stalled.OnPartitionHeal(20)
	stalled.ObserveRound(false, 2, 20)
	stalled.ObserveRound(false, 2, 20)
	if stalled.VerifyFinished() {
		t.Fatal("expected stalled cluster to fail liveness oracle")
	}
	if calametra.GetLocalCounts().AlwaysFail == 0 {
		t.Fatal("expected non-zero AlwaysFail on post-heal stall")
	}
}

func TestReadIndexOracleLinearizableAndStaleDetection(t *testing.T) {
	setupLocal(t)
	ro := NewReadIndexOracle()
	ro.RecordCommittedWrite(5)
	ro.OnLeaderTransfer(1, 2, 3)
	ro.IssueRead([]byte("r1"))
	if !ro.CheckReadState([]byte("r1"), 5) {
		t.Fatal("expected read at index 5 to be linearizable")
	}
	if calametra.GetLocalCounts().AlwaysFail != 0 {
		t.Fatal("unexpected AlwaysFail on linearizable read")
	}

	// Negative case: stale read after write at index 9
	ro.RecordCommittedWrite(9)
	ro.IssueRead([]byte("r2"))
	if ro.CheckReadState([]byte("r2"), 7) {
		t.Fatal("expected stale read (7 < 9) to fail")
	}
	// Negative case: pending/dropped ReadIndex must fail VerifyNoPendingReads
	setupLocal(t)
	ro2 := NewReadIndexOracle()
	ro2.RecordCommittedWrite(5)
	ro2.IssueRead([]byte("dropped"))
	if ro2.VerifyNoPendingReads() {
		t.Fatal("expected pending ReadIndex to fail VerifyNoPendingReads")
	}
	if calametra.GetLocalCounts().AlwaysFail == 0 {
		t.Fatal("expected AlwaysFail on pending ReadIndex")
	}
}

func TestSnapshotCompactionOracleEquivalenceAndDivergence(t *testing.T) {
	setupLocal(t)
	so := NewSnapshotCompactionOracle()
	d1 := so.RecordApplied(1, []byte("k1=v1"))
	d2 := so.RecordApplied(2, []byte("k2=v2"))
	d3 := so.RecordApplied(3, []byte("k3=v3"))

	if !so.OnSnapshotAndCompact(2, d2) {
		t.Fatal("expected snapshot at index 2 to match reference")
	}
	if !so.VerifyFollowerState(3, 3, d3) {
		t.Fatal("expected follower at index 3 to match reference")
	}
	if calametra.GetLocalCounts().AlwaysFail != 0 {
		t.Fatalf("unexpected AlwaysFail: %+v", calametra.GetLocalCounts())
	}

	// Negative case: corrupted follower state after snapshot install
	if so.VerifyFollowerState(2, 3, d1) {
		t.Fatal("expected divergent follower digest to fail")
	}
	if calametra.GetLocalCounts().AlwaysFail == 0 {
		t.Fatal("expected AlwaysFail on divergent follower digest")
	}
}
