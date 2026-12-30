// SPDX-License-Identifier: MIT

//go:build linux && amd64 && !calametra_local

package calametra

import (
	"os"
	"sync/atomic"
)

const forceLocalStub = false

const (
	cpuidCalametraLeaf   uint32 = 0x40000000
	cpuidCalametraSigEBX uint32 = 0x616c6143 // "Cala"
	cpuidCalametraSigECX uint32 = 0x7274656d // "metr"
	cpuidCalametraSigEDX uint32 = 0x00564861 // "aHV\0"
)

// Tri-state cache: 0 = unprobed, 1 = absent (host/prod), 2 = present (Calametra VMX).
var calametraPresentState atomic.Int32

func cpuidRegs(leaf uint32) (eax, ebx, ecx, edx uint32)

func isCalametraSignature(ecx1, ebx, ecx, edx uint32) bool {
	return (ecx1&(1<<31)) != 0 &&
		ebx == cpuidCalametraSigEBX &&
		ecx == cpuidCalametraSigECX &&
		edx == cpuidCalametraSigEDX
}

func nativeSDKPresent() bool {
	if st := calametraPresentState.Load(); st != 0 {
		return st == 2
	}
	if os.Getenv("CALAMETRA_SDK_FORCE_VMCALL") == "1" {
		calametraPresentState.Store(2)
		return true
	}
	_, _, ecx1, _ := cpuidRegs(1)
	present := false
	if (ecx1 & (1 << 31)) != 0 {
		_, ebx, ecx, edx := cpuidRegs(cpuidCalametraLeaf)
		present = isCalametraSignature(ecx1, ebx, ecx, edx)
	}
	if present {
		calametraPresentState.Store(2)
	} else {
		calametraPresentState.Store(1)
	}
	return present
}

func vmcall3(leaf, arg1, arg2, arg3 uint64) uint64

func vmcallFinish(status uint64)
