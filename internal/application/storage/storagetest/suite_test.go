package storagetest_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestStorageTest(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "storagetest")
}
