package main

import (
	"context"
	"encoding/json"
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/storage"
)

var _ = It("TestActualCLISourcesObserveRunsReplaysAndRecovers", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	_, _, flags := e.callerRoot(t, e.f.base)

	observe := append([]string{"sources", "observe", "--version", e.version}, flags...)
	out := wCLI(e.f.w, 0, observe...)
	var first struct {
		Data struct {
			OperationID string `json:"operation_id"`
			Result      struct {
				RunID       string `json:"run_id"`
				TargetSetID any    `json:"target_set_id"`
				CoverageSet any    `json:"coverage_set_id"`
				Sources     []struct {
					SourceID       string `json:"source_id"`
					Classification string `json:"classification"`
				} `json:"sources"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &first)).NotTo(HaveOccurred(), string(out))
	Expect(first.Data.Result.RunID).NotTo(BeEmpty())
	Expect(first.Data.Result.TargetSetID).NotTo(BeNil())
	Expect(first.Data.Result.Sources).To(HaveLen(1))
	Expect(first.Data.Result.Sources[0].Classification).To(Equal("unchanged"))

	// A direct change on the cited path classifies the next run direct.
	e.f.git.Commit(e.repo, map[string]string{"pkg/main.go": "package main\n\nfunc main() { changed() }\n"})
	out = wCLI(e.f.w, 0, observe...)
	var second struct {
		Data struct {
			Result struct {
				RunID   string `json:"run_id"`
				Sources []struct {
					Classification string   `json:"classification"`
					ChangedPaths   []string `json:"changed_paths"`
				} `json:"sources"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &second)).NotTo(HaveOccurred(), string(out))
	Expect(second.Data.Result.Sources[0].Classification).To(Equal("direct"))
	Expect(second.Data.Result.Sources[0].ChangedPaths).To(ContainElement("pkg/main.go"))

	// An explicit --operation-id replays the completed run identically.
	replay := append([]string{"sources", "observe", "--version", e.version, "--operation-id", first.Data.OperationID}, flags...)
	out = wCLI(e.f.w, 0, replay...)
	var replayed struct {
		Data struct {
			OperationID string `json:"operation_id"`
			Result      struct {
				RunID string `json:"run_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &replayed)).NotTo(HaveOccurred(), string(out))
	Expect(replayed.Data.OperationID).To(Equal(first.Data.OperationID))
	Expect(replayed.Data.Result.RunID).To(Equal(first.Data.Result.RunID), "the identical rerun replays the recorded run")

	// A lost response is not definitive: the pending key survives and a
	// rerun completes the same operation (E1).
	dropped := &faultProxy{inner: e.f.handler, host: hostOf(t, e.f.base), method: http.MethodPost, path: "/source-observations", drop: true}
	frontURL := e.f.w.RegisterTransport(dropped)
	root, _, proxyFlags := e.callerRoot(t, frontURL)
	wCLI(e.f.w, 5, append([]string{"sources", "observe", "--version", e.version}, proxyFlags...)...)
	pending := e.f.w.PendingOperations(root)
	Expect(pending).To(HaveLen(1), "the uncertain outcome keeps the automatic key")
	out = wCLI(e.f.w, 0, append([]string{"sources", "observe", "--version", e.version}, flags...)...)
	var recovered struct {
		Data struct {
			OperationID string `json:"operation_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &recovered)).NotTo(HaveOccurred(), string(out))
	Expect(recovered.Data.OperationID).To(Equal(pending[0]), "the rerun resumes the same operation")
	Expect(e.f.w.PendingOperations(root)).To(BeEmpty(), "released after the result was emitted")

	// assessments list reads the composed summary and one coverage set.
	out = wCLI(e.f.w, 0, append([]string{"assessments", "list", "--version", e.version}, flags...)...)
	var assessments struct {
		Data struct {
			Items []any `json:"items"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &assessments)).NotTo(HaveOccurred(), string(out))
	Expect(assessments.Data.Items).To(BeEmpty())
	setID, ok := first.Data.Result.CoverageSet.(string)
	Expect(ok).To(BeTrue())
	out = wCLI(e.f.w, 0, append([]string{"assessments", "list", "--version", e.version, "--coverage-set", setID}, flags...)...)
	var coverage struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &coverage)).NotTo(HaveOccurred(), string(out))
	Expect(coverage.Data.Items).To(HaveLen(1), "a pageless version carries one whole-version unit")
	Expect(coverage.Data.Items[0]["kind"]).To(Equal("version"))

	runs := 0
	Expect(e.f.store.Write(context.Background(), func(tx storage.WriteTx) error {
		list, err := tx.ObservationRunsByVersion(e.version)
		runs = len(list)
		return err
	})).To(Succeed())
	Expect(runs).To(Equal(3), "two automatic runs plus the recovered in-flight one")
})
