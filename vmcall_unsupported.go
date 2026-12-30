// SPDX-License-Identifier: MIT

//go:build (!linux || !amd64) && !calametra_local

package calametra

const forceLocalStub = false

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
