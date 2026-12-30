// SPDX-License-Identifier: MIT

//go:build calametra_local

package calametra

const forceLocalStub = true

func nativeSDKPresent() bool {
	return false
}

func vmcall3(leaf, arg1, arg2, arg3 uint64) uint64 {
	_, _, _, _ = leaf, arg1, arg2, arg3
	return 0
}

func vmcallFinish(status uint64) {
	_ = status
}
