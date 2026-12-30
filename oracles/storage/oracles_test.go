// SPDX-License-Identifier: MIT
package storage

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

func TestShadowFSOnlineAndCrashRecovery(t *testing.T) {
	setupLocal(t)
	fs := NewShadowFS()
	fs.Write("/data/a.bin", []byte("v1-committed"))
	fs.Rename("/data/a.bin", "/data/a.bin") // self-rename must be a no-op
	fs.Fsync("/data/a.bin")
	if !fs.VerifyRead("/data/a.bin", true, []byte("v1-committed")) {
		t.Fatal("expected exact shadow match")
	}

	// Dirty overwrite without fsync: post-crash may see v1 or v2, never torn v3
	fs.Write("/data/a.bin", []byte("v2-unflushed"))
	if !fs.VerifyPostCrash("/data/a.bin", true, []byte("v1-committed")) {
		t.Fatal("expected pre-crash fsynced v1 to be valid")
	}
	if !fs.VerifyPostCrash("/data/a.bin", true, []byte("v2-unflushed")) {
		t.Fatal("expected flushed v2 to be valid")
	}
	if calametra.GetLocalCounts().AlwaysFail != 0 {
		t.Fatalf("unexpected AlwaysFail: %+v", calametra.GetLocalCounts())
	}

	// Torn/corrupt third state must fail
	if fs.VerifyPostCrash("/data/a.bin", true, []byte("vX-corrupted")) {
		t.Fatal("expected torn content to fail crash-recovery oracle")
	}
	if calametra.GetLocalCounts().AlwaysFail == 0 {
		t.Fatal("expected AlwaysFail on torn post-crash content")
	}

	// Committed fsynced file lost on crash must fail
	setupLocal(t)
	fs2 := NewShadowFS()
	fs2.Write("/wal.log", []byte("durable"))
	fs2.Fsync("")
	if fs2.VerifyPostCrash("/wal.log", false, nil) {
		t.Fatal("expected lost fsynced file to fail")
	}
	if calametra.GetLocalCounts().AlwaysFail == 0 {
		t.Fatal("expected AlwaysFail on lost fsynced file")
	}
}

func TestTraverseOraclePassAndDuplicateOrOOBFail(t *testing.T) {
	setupLocal(t)
	tr := NewTraverseOracle(64)
	if !tr.Visit(0) || !tr.Visit(5) || !tr.Visit(63) {
		t.Fatal("expected valid blocks to pass")
	}
	if !tr.Finish(3) {
		t.Fatal("expected live count 3 to pass")
	}
	if calametra.GetLocalCounts().AlwaysFail != 0 {
		t.Fatalf("unexpected AlwaysFail: %+v", calametra.GetLocalCounts())
	}

	// Duplicate + OOB must fail
	if tr.Visit(5) {
		t.Fatal("expected duplicate block visit to fail")
	}
	if tr.Visit(64) {
		t.Fatal("expected out-of-bounds block visit to fail")
	}
	if calametra.GetLocalCounts().AlwaysFail < 2 {
		t.Fatalf("expected >=2 AlwaysFail, got %+v", calametra.GetLocalCounts())
	}
}
