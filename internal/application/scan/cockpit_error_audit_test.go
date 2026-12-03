package scan

import (
	"encoding/json"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/domain"
)

// assertCockpitError compares the native envelope with the published row.
func assertCockpitError(status int, body []byte, code string, branch ...struct {
	status    int
	retryable bool
}) {
	GinkgoHelper()
	var native struct {
		Error struct {
			Code      string
			Retryable *bool
		}
	}
	Expect(json.Unmarshal(body, &native)).To(Succeed())
	Expect(native.Error.Code).To(Equal(code))
	Expect(native.Error.Retryable).NotTo(BeNil())

	raw, err := os.ReadFile("../../../tests/contracts/operation-manifest.json")
	Expect(err).NotTo(HaveOccurred())
	var manifest struct {
		Errors []struct {
			Code      string
			Status    int `json:"http_status"`
			Retryable *bool
			Action    string `json:"action_class"`
		}
	}
	Expect(json.Unmarshal(raw, &manifest)).To(Succeed())
	for _, row := range manifest.Errors {
		if row.Code != code {
			continue
		}
		Expect(row.Retryable).NotTo(BeNil())
		if len(branch) == 0 {
			Expect(status).To(Equal(row.Status))
			Expect(*native.Error.Retryable).To(Equal(*row.Retryable))
			return
		}
		Expect(*row.Retryable).To(BeFalse())
		Expect(row.Action).NotTo(Equal("retry"))
		Expect(status).To(Equal(branch[0].status))
		Expect(*native.Error.Retryable).To(Equal(branch[0].retryable))
		return
	}
	Fail("missing cockpit error " + code)
}

type cockpitErrorBranch = struct {
	status    int
	retryable bool
}

var _ = DescribeTable("Cockpit committed finding decision errors",
	func(status int, code string, branch ...cockpitErrorBranch) {
		response := decisionFailure(status, code, "controlled_decision")
		assertCockpitError(response.Status, response.Body, code, branch...)
	},
	Label("unit"),
	Entry("stale or rejected transition", 409, "INVALID_TRANSITION"),
	Entry("related operation conflict", 409, "OPERATION_CONFLICT"),
	Entry("version changed", 409, "VERSION_CONFLICT"),
	Entry("missing individual precondition", 428, "PRECONDITION_REQUIRED", cockpitErrorBranch{428, false}),
)

var _ = It("keeps the finding prepare refusal code and status", Label("unit"), func() {
	var err error = actionError(428, "PRECONDITION_REQUIRED", "missing_validator")
	failure, ok := err.(*domain.FindingActionError)
	Expect(ok).To(BeTrue())
	response := decisionFailure(failure.Status, failure.Code, failure.Reason)
	assertCockpitError(response.Status, response.Body, "PRECONDITION_REQUIRED", cockpitErrorBranch{428, false})
})
