package manager_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestHTTPManager(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "HTTP Manager Unit Suite")
}
