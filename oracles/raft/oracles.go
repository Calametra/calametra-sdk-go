// SPDX-License-Identifier: MIT
//
// Package raft provides reusable Calametra oracle templates for distributed
// Raft consensus targets (post-heal liveness, ReadIndex linearizability under
// leader transfer/removal, and snapshot+compaction state equivalence).
package raft

import (
	"hash/fnv"

	calametra "github.com/calametra/calametra-sdk-go"
)

// PostHealLivenessOracle checks that after a network partition heals, the
// cluster elects a leader and commits new entries within maxRecoveryRounds.
type PostHealLivenessOracle struct {
	maxRecoveryRounds uint64
	partitionActive   bool
	healObserved      bool
	recovered         bool
	commitAtHeal      uint64
	roundsSinceHeal   uint64
	evaluations       uint64
}

// NewPostHealLivenessOracle creates a post-heal liveness oracle with a bounded
// recovery budget in simulation rounds.
func NewPostHealLivenessOracle(maxRecoveryRounds uint64) *PostHealLivenessOracle {
	if maxRecoveryRounds == 0 {
		maxRecoveryRounds = 1
	}
	return &PostHealLivenessOracle{maxRecoveryRounds: maxRecoveryRounds}
}

// OnPartitionStart records that a fault partition has begun at commitBefore.
func (o *PostHealLivenessOracle) OnPartitionStart(commitBefore uint64) {
	o.partitionActive = true
	o.healObserved = false
	o.recovered = false
	o.roundsSinceHeal = 0
	calametra.AssertReachableNamed("raft.liveness.partition_started", commitBefore)
}

// OnPartitionHeal opens the post-heal liveness window from commitAtHeal.
func (o *PostHealLivenessOracle) OnPartitionHeal(commitAtHeal uint64) {
	o.partitionActive = false
	o.healObserved = true
	o.recovered = false
	o.commitAtHeal = commitAtHeal
	o.roundsSinceHeal = 0
	calametra.AssertReachableNamed("raft.liveness.partition_healed", commitAtHeal)
}

// ObserveRound evaluates cluster progress for one round after partition heal.
// Returns true once the cluster has a leader and advances commitIndex past commitAtHeal.
func (o *PostHealLivenessOracle) ObserveRound(hasLeader bool, leaderTerm uint64, commitIndex uint64) bool {
	if !o.healObserved || o.recovered {
		return o.recovered
	}
	o.roundsSinceHeal++
	o.evaluations++
	if hasLeader && leaderTerm > 0 && commitIndex > o.commitAtHeal {
		o.recovered = true
		calametra.AssertSometimesNamed("raft.liveness.post_heal_recovered", true, o.roundsSinceHeal)
		calametra.AssertAlwaysNamed(
			"raft.liveness.within_budget",
			o.roundsSinceHeal <= o.maxRecoveryRounds,
			o.roundsSinceHeal,
		)
		calametra.MetricNamed("raft.liveness.recovery_rounds", o.roundsSinceHeal)
		return true
	}
	return false
}

// VerifyFinished asserts that any started partition healed and post-heal progress
// completed within the configured recovery budget.
func (o *PostHealLivenessOracle) VerifyFinished() bool {
	if !o.healObserved && !o.partitionActive {
		return true
	}
	o.evaluations++
	ok := o.healObserved && o.recovered && o.roundsSinceHeal <= o.maxRecoveryRounds
	calametra.AssertAlwaysNamed("raft.liveness.post_heal_progress", ok, o.roundsSinceHeal)
	calametra.MetricNamed("raft.liveness.evaluations", o.evaluations)
	return ok
}

// Evaluations returns the number of liveness checks evaluated.
func (o *PostHealLivenessOracle) Evaluations() uint64 { return o.evaluations }

// ReadIndexOracle checks linearizability of Raft ReadIndex responses across
// leader transfers, self-removal, and network partitions.
type ReadIndexOracle struct {
	writeWatermark  uint64
	lastServedIndex uint64
	pendingReads    map[string]uint64
	leaderTransfers uint64
	evaluations     uint64
}

// NewReadIndexOracle creates a ReadIndex linearizability oracle.
func NewReadIndexOracle() *ReadIndexOracle {
	return &ReadIndexOracle{pendingReads: make(map[string]uint64)}
}

// RecordCommittedWrite advances the committed write watermark and asserts monotonicity.
func (o *ReadIndexOracle) RecordCommittedWrite(commitIndex uint64) bool {
	o.evaluations++
	ok := commitIndex >= o.writeWatermark
	calametra.AssertAlwaysNamed("raft.readindex.watermark_monotonic", ok, commitIndex)
	if commitIndex > o.writeWatermark {
		o.writeWatermark = commitIndex
	}
	return ok
}

// OnLeaderTransfer records a leader transfer or leadership change at term.
func (o *ReadIndexOracle) OnLeaderTransfer(fromNode uint64, toNode uint64, term uint64) {
	o.leaderTransfers++
	calametra.AssertReachableNamed("raft.readindex.leader_transfer", (fromNode<<32)|toNode)
	calametra.MetricNamed("raft.readindex.transfer_term", term)
}

// IssueRead binds a client ReadIndex request context to the current write watermark.
func (o *ReadIndexOracle) IssueRead(ctx []byte) uint64 {
	o.pendingReads[string(ctx)] = o.writeWatermark
	calametra.AssertReachableNamed("raft.readindex.issued", o.writeWatermark)
	return o.writeWatermark
}

// CheckReadState validates a completed ReadState against the linearizability watermark
// recorded when the read was issued (or the current watermark if unregistered).
func (o *ReadIndexOracle) CheckReadState(ctx []byte, readIndex uint64) bool {
	key := string(ctx)
	requiredMin, exists := o.pendingReads[key]
	if !exists {
		requiredMin = o.writeWatermark
	} else {
		delete(o.pendingReads, key)
	}
	o.evaluations++
	linearizable := readIndex >= requiredMin
	calametra.AssertAlwaysNamed("raft.readindex.linearizable", linearizable, readIndex)
	monotonic := readIndex >= o.lastServedIndex
	calametra.AssertAlwaysNamed("raft.readindex.monotonic_served", monotonic, readIndex)
	if readIndex > o.lastServedIndex {
		o.lastServedIndex = readIndex
	}
	calametra.MetricNamed("raft.readindex.evaluations", o.evaluations)
	return linearizable && monotonic
}

// PendingCount returns the number of issued ReadIndex requests still awaiting a ReadState.
func (o *ReadIndexOracle) PendingCount() uint64 { return uint64(len(o.pendingReads)) }

// VerifyNoPendingReads asserts that every issued ReadIndex request received a ReadState
// response (catching dropped or stalled ReadIndex requests).
func (o *ReadIndexOracle) VerifyNoPendingReads() bool {
	pending := uint64(len(o.pendingReads))
	o.evaluations++
	ok := pending == 0
	calametra.AssertAlwaysNamed("raft.readindex.no_pending_reads", ok, pending)
	calametra.MetricNamed("raft.readindex.evaluations", o.evaluations)
	return ok
}

// Evaluations returns the number of ReadIndex checks evaluated.
func (o *ReadIndexOracle) Evaluations() uint64 { return o.evaluations }

// SnapshotCompactionOracle checks that state machines restored from snapshots
// and compacted logs converge to the exact same state digest as a live uncompacted
// reference log.
type SnapshotCompactionOracle struct {
	refDigest       uint64
	refIndex        uint64
	digestsByIndex  map[uint64]uint64
	compactedIndex  uint64
	verifiedNodes   uint64
	evaluations     uint64
}

// NewSnapshotCompactionOracle creates a snapshot+compaction equivalence oracle.
func NewSnapshotCompactionOracle() *SnapshotCompactionOracle {
	return &SnapshotCompactionOracle{
		refDigest:      14695981039346656037,
		digestsByIndex: map[uint64]uint64{0: 14695981039346656037},
	}
}

// FoldStateDigest deterministically folds (index, payload) into a 64-bit state digest.
func FoldStateDigest(prev uint64, index uint64, payload []byte) uint64 {
	h := fnv.New64a()
	var buf [16]byte
	for i := 0; i < 8; i++ {
		buf[i] = byte(prev >> (i * 8))
		buf[8+i] = byte(index >> (i * 8))
	}
	_, _ = h.Write(buf[:])
	_, _ = h.Write(payload)
	return h.Sum64()
}

// RecordApplied advances the reference state machine digest at applied index.
func (o *SnapshotCompactionOracle) RecordApplied(index uint64, payload []byte) uint64 {
	if existing, ok := o.digestsByIndex[index]; ok {
		return existing
	}
	if len(payload) > 0 {
		o.refDigest = FoldStateDigest(o.refDigest, index, payload)
	}
	o.refIndex = index
	o.digestsByIndex[index] = o.refDigest
	return o.refDigest
}

// ReferenceDigestAt returns the reference state digest at index, if recorded.
func (o *SnapshotCompactionOracle) ReferenceDigestAt(index uint64) (uint64, bool) {
	d, ok := o.digestsByIndex[index]
	return d, ok
}

// OnSnapshotAndCompact validates a created snapshot at snapIndex against the reference
// digest before/after log compaction.
func (o *SnapshotCompactionOracle) OnSnapshotAndCompact(snapIndex uint64, snapDigest uint64) bool {
	o.evaluations++
	expected, known := o.digestsByIndex[snapIndex]
	ok := known && expected == snapDigest
	calametra.AssertAlwaysNamed("raft.compaction.snapshot_matches_reference", ok, snapIndex)
	calametra.AssertReachableNamed("raft.compaction.compacted", snapIndex)
	if snapIndex > o.compactedIndex {
		o.compactedIndex = snapIndex
	}
	return ok
}

// VerifyFollowerState validates that nodeID's state digest at appliedIndex matches
// the uncompacted reference state digest (e.g. after snapshot install + tail replay).
func (o *SnapshotCompactionOracle) VerifyFollowerState(nodeID uint64, appliedIndex uint64, followerDigest uint64) bool {
	o.evaluations++
	expected, known := o.digestsByIndex[appliedIndex]
	ok := known && expected == followerDigest
	calametra.AssertAlwaysNamed("raft.compaction.follower_equivalence", ok, (nodeID<<32)|(appliedIndex&0xffffffff))
	if ok {
		o.verifiedNodes++
		calametra.AssertSometimesNamed("raft.compaction.post_snapshot_converged", appliedIndex >= o.compactedIndex && o.compactedIndex > 0, appliedIndex)
	}
	calametra.MetricNamed("raft.compaction.evaluations", o.evaluations)
	return ok
}

// Evaluations returns the number of snapshot+compaction checks evaluated.
func (o *SnapshotCompactionOracle) Evaluations() uint64 { return o.evaluations }
