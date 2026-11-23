package retention

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestRetentionSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Retention Unit Suite")
}
