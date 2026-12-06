package http_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestHTTPIntegration(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "tests/integration/http")
}
