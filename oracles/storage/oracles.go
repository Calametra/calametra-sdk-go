// SPDX-License-Identifier: MIT
//
// Package storage provides reusable Calametra oracle templates for storage and
// filesystem targets: POSIX shadow model, block/directory traverse contract,
// and crash-recovery durability verification.
package storage

import (
	"hash/fnv"

	calametra "github.com/calametra/calametra-sdk-go"
)

func digestBytes(data []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(data)
	return h.Sum64()
}

type shadowEntry struct {
	exists        bool
	size          uint64
	digest        uint64
	syncedExists  bool
	syncedSize    uint64
	syncedDigest  uint64
	dirtySinceSync bool
}

// ShadowFS tracks expected POSIX file states alongside committed (fsynced)
// snapshots to verify both online operations and post-crash durability.
type ShadowFS struct {
	files       map[string]*shadowEntry
	evaluations uint64
}

// NewShadowFS creates an empty POSIX shadow filesystem model.
func NewShadowFS() *ShadowFS {
	return &ShadowFS{files: make(map[string]*shadowEntry)}
}

// Write records a full-file write (or overwrite) for path.
func (s *ShadowFS) Write(path string, content []byte) {
	e, ok := s.files[path]
	if !ok {
		e = &shadowEntry{}
		s.files[path] = e
	}
	e.exists = true
	e.size = uint64(len(content))
	e.digest = digestBytes(content)
	e.dirtySinceSync = true
}

// Unlink records removal of path in the live shadow state.
func (s *ShadowFS) Unlink(path string) {
	if e, ok := s.files[path]; ok {
		e.exists = false
		e.size = 0
		e.digest = 0
		e.dirtySinceSync = true
	}
}

// Rename atomically moves live shadow state from oldPath to newPath.
func (s *ShadowFS) Rename(oldPath string, newPath string) {
	if oldPath == newPath {
		return
	}
	oldE, ok := s.files[oldPath]
	if !ok || !oldE.exists {
		return
	}
	dst, dstOk := s.files[newPath]
	if !dstOk {
		dst = &shadowEntry{}
		s.files[newPath] = dst
	}
	dst.exists = true
	dst.size = oldE.size
	dst.digest = oldE.digest
	dst.dirtySinceSync = true
	oldE.exists = false
	oldE.size = 0
	oldE.digest = 0
	oldE.dirtySinceSync = true
}

// Fsync commits the current live shadow state of path (or all paths if path == "")
// as durable across power loss.
func (s *ShadowFS) Fsync(path string) {
	if path == "" {
		for _, e := range s.files {
			e.syncedExists = e.exists
			e.syncedSize = e.size
			e.syncedDigest = e.digest
			e.dirtySinceSync = false
		}
		calametra.AssertReachableNamed("fs.crash.fsync_all", uint64(len(s.files)))
		return
	}
	if e, ok := s.files[path]; ok {
		e.syncedExists = e.exists
		e.syncedSize = e.size
		e.syncedDigest = e.digest
		e.dirtySinceSync = false
		calametra.AssertReachableNamed("fs.crash.fsync_file", e.syncedSize)
	}
}

// VerifyRead asserts that reading path from the real filesystem matches the live shadow model.
func (s *ShadowFS) VerifyRead(path string, actualExists bool, actualContent []byte) bool {
	s.evaluations++
	e, known := s.files[path]
	expectedExists := known && e.exists
	existsOK := actualExists == expectedExists
	calametra.AssertAlwaysNamed("fs.shadow.exists_match", existsOK, s.evaluations)
	if !existsOK || !expectedExists {
		calametra.MetricNamed("fs.shadow.evaluations", s.evaluations)
		return existsOK
	}
	sizeOK := uint64(len(actualContent)) == e.size
	calametra.AssertAlwaysNamed("fs.shadow.size_match", sizeOK, uint64(len(actualContent)))
	digestOK := digestBytes(actualContent) == e.digest
	calametra.AssertAlwaysNamed("fs.shadow.content_match", digestOK, e.digest)
	calametra.MetricNamed("fs.shadow.evaluations", s.evaluations)
	return sizeOK && digestOK
}

// VerifyPostCrash checks one file after simulated power loss and remount:
//   - If the file was fsynced and not dirtied since, it MUST match synced state.
//   - If dirty since last fsync, it MUST match either the last fsynced state OR the
//     last written state (no torn/corrupt third state).
func (s *ShadowFS) VerifyPostCrash(path string, actualExists bool, actualContent []byte) bool {
	s.evaluations++
	e, known := s.files[path]
	if !known {
		ok := !actualExists
		calametra.AssertAlwaysNamed("fs.crash.no_phantom_file", ok, s.evaluations)
		return ok
	}
	actualSize := uint64(len(actualContent))
	actualDigest := digestBytes(actualContent)

	matchesSynced := actualExists == e.syncedExists && (!actualExists || (actualSize == e.syncedSize && actualDigest == e.syncedDigest))
	matchesLatest := actualExists == e.exists && (!actualExists || (actualSize == e.size && actualDigest == e.digest))

	if !e.dirtySinceSync {
		calametra.AssertAlwaysNamed("fs.crash.fsynced_durable", matchesSynced, actualSize)
		calametra.MetricNamed("fs.crash.evaluations", s.evaluations)
		return matchesSynced
	}
	ok := matchesSynced || matchesLatest
	calametra.AssertAlwaysNamed("fs.crash.no_torn_content", ok, actualDigest)
	calametra.MetricNamed("fs.crash.evaluations", s.evaluations)
	return ok
}

// Evaluations returns the number of shadow and crash-recovery checks evaluated.
func (s *ShadowFS) Evaluations() uint64 { return s.evaluations }

// TraverseOracle checks filesystem block or inode traversal contracts:
// every visited ID is in bounds, visited at most once, and total visited matches expected live count.
type TraverseOracle struct {
	totalBlocks uint64
	visited     map[uint64]struct{}
	evaluations uint64
}

// NewTraverseOracle creates a traverse contract oracle for a volume of totalBlocks.
func NewTraverseOracle(totalBlocks uint64) *TraverseOracle {
	return &TraverseOracle{
		totalBlocks: totalBlocks,
		visited:     make(map[uint64]struct{}),
	}
}

// Visit records one traversed block/inode ID and validates bounds + uniqueness.
func (t *TraverseOracle) Visit(blockID uint64) bool {
	t.evaluations++
	inBounds := blockID < t.totalBlocks
	calametra.AssertAlwaysNamed("fs.traverse.block_in_bounds", inBounds, blockID)
	if !inBounds {
		return false
	}
	_, dup := t.visited[blockID]
	calametra.AssertAlwaysNamed("fs.traverse.no_duplicate_visit", !dup, blockID)
	t.visited[blockID] = struct{}{}
	return !dup
}

// Evaluations returns the number of traverse checks evaluated.
func (t *TraverseOracle) Evaluations() uint64 { return t.evaluations }

// Finish verifies that the number of distinct visited blocks matches expectedLiveBlocks.
func (t *TraverseOracle) Finish(expectedLiveBlocks uint64) bool {
	t.evaluations++
	count := uint64(len(t.visited))
	ok := count == expectedLiveBlocks
	calametra.AssertAlwaysNamed("fs.traverse.live_count_match", ok, count)
	calametra.MetricNamed("fs.traverse.visited_blocks", count)
	return ok
}
