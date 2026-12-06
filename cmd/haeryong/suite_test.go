package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestSuite(t *testing.T) { RegisterFailHandler(Fail); RunSpecs(t, "haeryong") }

var testBinaryDir string

var _ = SynchronizedBeforeSuite(func() []byte {
	root, err := os.MkdirTemp("", "haeryong-cmd-suite-*")
	Expect(err).NotTo(HaveOccurred())
	testBinaryDir = root
	binary := filepath.Join(root, "haeryong")
	command := exec.Command("go", "build", "-race", "-o", binary, ".")
	output, err := command.CombinedOutput()
	Expect(err).NotTo(HaveOccurred(), string(output))
	return []byte(binary)
}, func(data []byte) {
	testBinary = string(data)
})

var _ = SynchronizedAfterSuite(func() {}, func() {
	if testBinaryDir != "" {
		Expect(os.RemoveAll(testBinaryDir)).To(Succeed())
	}
})
