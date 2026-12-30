// SPDX-License-Identifier: MIT

//go:build (!linux || !amd64) && !calametra_local

package calametra

import "runtime"

const forceLocalStub = false

func unsupportedPlatform() {
	panic("calametra: native VMCALL transport requires linux/amd64 (running on " +
		runtime.GOOS + "/" + runtime.GOARCH +
		"); target linux/amd64 or opt in explicitly with -tags calametra_local or CALAMETRA_SDK_LOCAL_STUB=1")
}

func vmcall3(leaf, arg1, arg2, arg3 uint64) uint64 {
	_, _, _, _ = leaf, arg1, arg2, arg3
	unsupportedPlatform()
	return 0
}

func vmcallFinish(status uint64) {
	_ = status
	unsupportedPlatform()
}
