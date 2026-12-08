//go:build darwin

package main

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Live APFS case-insensitivity, Darwin /Users firmlink, and /bin/realpath parity
// checks require a real macOS filesystem and belong to E2E. This unit spec guards
// the pure Darwin Data-mount prefix classification used to select F_GETPATH_NOFIRMLINK.
var _ = It("T-014-05-06 Darwin Data-mount path classification matches exact and nested paths case-insensitively", Label("unit"), func() {
	Expect(isDarwinDataMountPath("/System/Volumes/Data")).To(BeTrue())
	Expect(isDarwinDataMountPath("/System/Volumes/Data/Users/example")).To(BeTrue())
	Expect(isDarwinDataMountPath("/system/volumes/data/Volumes/RootKernel")).To(BeTrue())
	Expect(isDarwinDataMountPath("/System/Volumes/DataExtra")).To(BeFalse())
	Expect(isDarwinDataMountPath("/Users/example")).To(BeFalse())
	Expect(isDarwinDataMountPath("/Volumes/RootKernel")).To(BeFalse())
})
