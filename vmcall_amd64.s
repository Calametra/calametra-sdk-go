// SPDX-License-Identifier: MIT

//go:build linux && amd64 && !calametra_local

#include "textflag.h"

// func cpuidRegs(leaf uint32) (eax, ebx, ecx, edx uint32)
TEXT ·cpuidRegs(SB), NOSPLIT, $0-24
	MOVL leaf+0(FP), AX
	XORL CX, CX
	CPUID
	MOVL AX, eax+8(FP)
	MOVL BX, ebx+12(FP)
	MOVL CX, ecx+16(FP)
	MOVL DX, edx+20(FP)
	RET

// func vmcall3(leaf, arg1, arg2, arg3 uint64) uint64
// ABI0 (default for Go assembly): arguments and return value live on the stack;
// NOSPLIT skips the stack-growth check for this zero-frame leaf hypercall.
TEXT ·vmcall3(SB), NOSPLIT, $0-40
	MOVQ leaf+0(FP), BX
	MOVQ arg1+8(FP), CX
	MOVQ arg2+16(FP), DX
	MOVQ arg3+24(FP), SI
	// VMCALL (0F 01 C1)
	BYTE $0x0f; BYTE $0x01; BYTE $0xc1
	MOVQ AX, ret+32(FP)
	RET

// func vmcallFinish(status uint64)
// ABI0 (default for Go assembly): status lives on the stack; NOSPLIT skips stack split.
TEXT ·vmcallFinish(SB), NOSPLIT, $0-8
	MOVQ $0xca50, BX
	MOVQ status+0(FP), AX
	// VMCALL (0F 01 C1)
	BYTE $0x0f; BYTE $0x01; BYTE $0xc1
	RET
