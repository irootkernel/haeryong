package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/unix"
)

var _ = It("T-014-05-06 Darwin canonical paths match realpath across APFS casing, firmlink and symlink parents", Label("unit"), func() {
	root := GinkgoT().TempDir()
	upper := filepath.Join(root, "StoredSpelling")
	Expect(os.Mkdir(upper, 0700)).To(Succeed())
	var stat unix.Statfs_t
	Expect(unix.Statfs(upper, &stat)).To(Succeed())
	Expect(unix.ByteSliceToString(stat.Fstypename[:])).To(Equal("apfs"))
	wrongCase := filepath.Join(root, "sTOREDsPELLING")
	correct, err := os.Stat(upper)
	Expect(err).NotTo(HaveOccurred())
	alias, err := os.Stat(wrongCase)
	Expect(err).NotTo(HaveOccurred(), "the selected APFS volume must be case-insensitive")
	Expect(os.SameFile(correct, alias)).To(BeTrue())

	symlink := filepath.Join(GinkgoT().TempDir(), "parent-link")
	Expect(os.Symlink(root, symlink)).To(Succeed())
	// /Users is a real Darwin firmlink into the writable Data volume.
	users, err := os.Stat("/Users")
	Expect(err).NotTo(HaveOccurred())
	dataUsers, err := os.Stat("/System/Volumes/Data/Users")
	Expect(err).NotTo(HaveOccurred())
	Expect(os.SameFile(users, dataUsers)).To(BeTrue())
	paths := []string{wrongCase, filepath.Join(symlink, "StoredSpelling"), "/Users", "/System/Volumes/Data/Users"}
	var external unix.Statfs_t
	const externalMount = "/Volumes/RootKernel"
	if unix.Statfs(externalMount, &external) == nil && unix.ByteSliceToString(external.Mntonname[:]) == externalMount {
		path := externalMount
		if strings.HasPrefix(upper, externalMount+"/") {
			path = upper
		}
		paths = append(paths, "/System/Volumes/Data"+path)
	}
	for _, path := range paths {
		want, err := exec.Command("/bin/realpath", path).Output()
		Expect(err).NotTo(HaveOccurred())
		got, err := gitRealpath(path)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(strings.TrimSuffix(string(want), "\n")), "canonical path differs for %s", path)
	}
})
