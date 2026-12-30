// SPDX-License-Identifier: MIT

//go:build linux && amd64 && !calametra_local

package calametra

const forceLocalStub = false

func vmcall3(leaf, arg1, arg2, arg3 uint64) uint64

func vmcallFinish(status uint64)
