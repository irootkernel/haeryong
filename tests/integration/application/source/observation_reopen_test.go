package source_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("observation restart sweeps", Label("integration"), func() {
	t := GinkgoT()

	// Restart stability: triggers, coverage sets, captured_at and target
	// identity survive a close/reopen; a later observation never rewrites
	// the earlier capture.
	It("keeps captures and triggers stable across restart", func() {
		f := newObservationReopenFixture(t, "current")
		f.repoA.commit(t, map[string]string{"a.txt": "alpha changed\n"})
		first, e := f.observe("31000000-0000-4000-8000-00000000000b", "")
		Expect(e).NotTo(HaveOccurred())
		run1 := outcome(t, first)
		target1, captured1, set1 := mapString(run1["target_set_id"]), mapString(run1["captured_at"]), mapString(run1["coverage_set_id"])
		units := f.coverage(t, set1, "")
		triggers := f.triggers(t, target1)
		// W3b L13: close and reopen the profile like a daemon restart.
		f.restartObservation(t)
		applicable := f.applicable(t, query.AssessmentQuery{})
		Expect(applicable["target_set_id"]).To(Equal(target1))
		Expect(applicable["captured_at"]).To(Equal(captured1))
		Expect(applicable["reassessment_required"]).To(BeTrue())
		Expect(applicable["coverage"].(map[string]any)["coverage_set_id"]).To(Equal(set1))
		Expect(f.coverage(t, set1, "")).To(Equal(units), "the captured units survive the restart")
		Expect(f.triggers(t, target1)).To(Equal(triggers), "the trigger rows survive the restart")
		// A later unchanged observation supersedes selection without
		// rewriting the earlier capture.
		f.repoA.reset(t, f.baseA)
		second, e := f.observe("31000000-0000-4000-8000-00000000000c", "")
		Expect(e).NotTo(HaveOccurred())
		Expect(mapString(outcome(t, second)["target_set_id"])).NotTo(Equal(target1))
		explicit := f.applicable(t, query.AssessmentQuery{TargetSetID: target1})
		Expect(explicit["captured_at"]).To(Equal(captured1), "the earlier capture is immutable")
		Expect(explicit["reassessment_required"]).To(BeTrue())
	})

	// A crash between reservation and the target persist leaves no run row;
	// the sweep settles the receipt deterministically.
	It("settles a crash after reservation with no run row", func() {
		f := newObservationReopenFixture(t, "current")
		f.repoA.commit(t, map[string]string{"a.txt": "alpha changed\n"})
		key := "32000000-0000-4000-8000-000000000001"
		parked, release := make(chan struct{}), make(chan struct{})
		original := f.core.Reader
		f.core.Reader = &parkingReader{inner: original, at: "resolve", park: func() { close(parked); <-release }}
		crashObservationDuring(f, key, parked, release)
		f.restartObservation(t)
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("failed"))
		Expect(string(receipt.Response.Body)).To(ContainSubstring("interrupted_before_commit"))
		owner := ownerPrincipal(&f.vFixture)
		var runExists bool
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			_, exists, e := tx.ObservationRunForOperation(owner, key)
			runExists = exists
			return e
		})).To(Succeed())
		Expect(runExists).To(BeFalse(), "no run row was persisted yet")
	})

	// A crash between the target persist and the commit leaves a dangling
	// run row and capture; the sweep fails the receipt and the dangling
	// capture is never a selection candidate (r4.1 rule 4).
	It("excludes a dangling stage-2 capture from selection after a crash", func() {
		f := newObservationReopenFixture(t, "current")
		f.repoA.commit(t, map[string]string{"a.txt": "alpha changed\n"})
		key := "32000000-0000-4000-8000-000000000002"
		parked, release := make(chan struct{}), make(chan struct{})
		original := f.core.Reader
		f.core.Reader = &parkingReader{inner: original, at: "diff", park: func() { close(parked); <-release }}
		crashObservationDuring(f, key, parked, release)
		f.restartObservation(t)
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("failed"))
		Expect(string(receipt.Response.Body)).To(ContainSubstring("interrupted_before_commit"))
		owner := ownerPrincipal(&f.vFixture)
		var run domain.ObservationRun
		var runExists bool
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			var e error
			run, runExists, e = tx.ObservationRunForOperation(owner, key)
			return e
		})).To(Succeed())
		Expect(runExists).To(BeTrue(), "the stage-2 run row stays (never deleted)")
		Expect(run.Committed).To(BeFalse(), "no per-source rows ever committed")
		var targets int
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			_, e := tx.TargetSetByID(run.TargetSetID)
			if e == nil {
				targets = 1
			}
			return nil
		})).To(Succeed())
		Expect(targets).To(Equal(1), "the dangling reservation capture stays (r4.1 rule 4)")
		applicable := f.applicable(t, query.AssessmentQuery{})
		Expect(applicable["target_set_id"]).To(BeNil(), "the dangling capture never composes a summary")
		Expect(applicable["status"]).To(Equal("not_assessed"))
	})

	// A crash between the commit and the intent resolution recomposes the
	// recorded 201 from the durable rows.
	It("completes a committed observation from its rows after restart", func() {
		f := newObservationReopenFixture(t, "current")
		f.repoA.commit(t, map[string]string{"a.txt": "alpha changed\n"})
		key := "32000000-0000-4000-8000-000000000003"
		response, e := f.observe(key, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		owner := ownerPrincipal(&f.vFixture)
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			return tx.TestReopenIntent(key, owner)
		})).To(Succeed())
		f.restartObservation(t)
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("completed"))
		Expect(receipt.Response.Status).To(Equal(201))
		var intent domain.CheckIntent
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			var e error
			intent, e = tx.CheckIntentByOperation(owner, key)
			return e
		})).To(Succeed())
		Expect(intent.State).To(Equal("completed"), "the sweep resolves the reopened intent from the terminal receipt")
		Expect(receipt.Response.Body).To(Equal(response.Body), "the terminal receipt keeps the original 201")
	})
})

func mustObserve(t GinkgoTInterface, f *observationFixture, key, body string) map[string]any {
	t.Helper()
	response, e := f.observe(key, body)
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	ExpectWithOffset(1, response.Status).To(Equal(201), string(response.Body))
	return outcome(t, response)
}

func sourceRow(run map[string]any, id string) map[string]any {
	for _, item := range run["sources"].([]any) {
		row := item.(map[string]any)
		if row["source_id"] == id {
			return row
		}
	}
	return nil
}

func (f *observationFixture) sourcesByID(t GinkgoTInterface) map[string]map[string]any {
	t.Helper()
	list, e := f.queries.ProjectSources(context.Background(), f.token, f.project, query.Options{})
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	out := map[string]map[string]any{}
	for _, item := range list.Items {
		out[item["source_id"].(string)] = item
	}
	return out
}

func errorCode(t GinkgoTInterface, response domain.Response) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	ExpectWithOffset(1, json.Unmarshal(response.Body, &body)).To(Succeed())
	return body.Error.Code
}

func errorReason(t GinkgoTInterface, response domain.Response) string {
	t.Helper()
	var body struct {
		Error struct {
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	ExpectWithOffset(1, json.Unmarshal(response.Body, &body)).To(Succeed())
	reason, _ := body.Error.Details["reason"].(string)
	return reason
}

type observationState struct {
	receipt   string
	intent    string
	rows      int
	runExists bool
}

func readObservationState(t GinkgoTInterface, f *observationFixture, key string) observationState {
	t.Helper()
	owner := ownerPrincipal(&f.vFixture)
	out := observationState{}
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx app.WriteTx) error {
		receipt, e := tx.Receipt(domain.OperationKey{PrincipalID: owner, OperationID: key})
		if e == nil {
			out.receipt = receipt.State
		} else if !errors.Is(e, domain.ErrNotFound) {
			return e
		}
		intent, e := tx.CheckIntentByOperation(owner, key)
		if e == nil {
			out.intent = intent.State
		} else if !errors.Is(e, domain.ErrNotFound) {
			return e
		}
		rows, e := tx.ObservationsByOperation(owner, key)
		if e != nil {
			return e
		}
		out.rows = len(rows)
		_, exists, e := tx.ObservationRunForOperation(owner, key)
		out.runExists = exists
		return e
	})).To(Succeed())
	return out
}

var _ = Describe("observation gitreader boundaries", Label("integration"), func() {
	t := GinkgoT()

	// IC1: absent current commits are source facts, just like absent checkouts.
	DescribeTable("records missing HEAD commits with per-source coverage and receipts", func(unborn bool) {
		f := newObservationFixture(t, "current")
		if unborn {
			f.repoB.git(t, "symbolic-ref", "HEAD", "refs/heads/unborn")
		} else {
			head := f.repoB.commit(t, map[string]string{"b.txt": "advanced\n"})
			Expect(os.Remove(filepath.Join(f.repoB.root, ".git", "objects", head[:2], head[2:]))).To(Succeed())
		}
		key := "31000000-0000-4000-8000-000000000081"
		response, e := f.observe(key, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		run := outcome(t, response)
		missing := sourceRow(run, "git-2")
		Expect(missing["availability"]).To(Equal("unavailable"))
		Expect(missing["classification"]).To(Equal("unavailable"))
		Expect(missing["reason"]).To(Equal("missing_source"))
		Expect(sourceRow(run, "git-1")["availability"]).To(Equal("available"))
		state := readObservationState(t, f, key)
		Expect(state.rows).To(Equal(2))
		Expect(state.runExists).To(BeTrue())
		Expect(state.receipt).To(Equal("completed"))
		Expect(state.intent).To(Equal("completed"))
		replay, e := f.observe(key, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(replay.Status).To(Equal(response.Status))
		Expect(replay.Body).To(Equal(response.Body))
		applicable := f.applicable(t, query.AssessmentQuery{})
		Expect(applicable["status"]).To(Equal("unable_to_verify"))
		setID := mapString(applicable["coverage"].(map[string]any)["coverage_set_id"])
		Expect(setID).NotTo(BeEmpty())
		reasons := map[string]string{}
		for _, unit := range f.coverage(t, setID, "") {
			reasons[mapString(unit["page_path"])] = mapString(unit["reason"])
		}
		Expect(reasons).To(Equal(map[string]string{"pages/first.html": "", "pages/second.html": "missing_source"}))
		source := f.sourcesByID(t)["git-2"]
		Expect(source["last_availability"]).To(Equal("unavailable"))
		Expect(source["last_observation_reason"]).To(Equal("missing_source"))
		Expect(source["last_observed_revision"]).To(BeNil())
		Expect(source["last_observed_at"]).NotTo(BeNil())
	},
		Entry("unborn HEAD", true),
		Entry("missing HEAD object with the declared base still present", false),
	)

	It("settles an actual HEAD execution failure without recording source facts", func() {
		f := newObservationFixture(t, "current")
		f.core.Reader = &gitreader.Reader{Binary: filepath.Join(f.repoA.root, "absent-git")}
		key := "31000000-0000-4000-8000-000000000082"
		response, e := f.observe(key, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(503))
		Expect(errorCode(t, response)).To(Equal("FILE_ACCESS_ERROR"))
		Expect(errorReason(t, response)).To(Equal("git_unavailable"))
		state := readObservationState(t, f, key)
		Expect(state.rows).To(Equal(0))
		Expect(state.receipt).To(Equal("failed"))
		Expect(state.intent).To(Equal("failed"))
		for _, source := range f.sourcesByID(t) {
			Expect(source["last_availability"]).To(BeNil())
		}
	})

	It("settles signalled git as infrastructure failure without recording a run or source state", func() {
		f := newObservationFixture(t, "current")
		binary := filepath.Join(t.TempDir(), "signalled-git")
		Expect(os.WriteFile(binary, []byte("#!/bin/sh\nkill -KILL \"$$\"\n"), 0o700)).To(Succeed())
		f.core.Reader = &gitreader.Reader{Binary: binary}
		key := "31000000-0000-4000-8000-000000000083"
		response, e := f.observe(key, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(503))
		Expect(errorCode(t, response)).To(Equal("FILE_ACCESS_ERROR"))
		Expect(errorReason(t, response)).To(Equal("git_unavailable"))
		state := readObservationState(t, f, key)
		Expect(state.rows).To(Equal(0))
		Expect(state.runExists).To(BeFalse())
		Expect(state.receipt).To(Equal("failed"))
		Expect(state.intent).To(Equal("failed"))
		for _, source := range f.sourcesByID(t) {
			Expect(source["last_availability"]).To(BeNil())
			Expect(source["last_observation_reason"]).To(BeNil())
			Expect(source["last_observed_revision"]).To(BeNil())
			Expect(source["last_observed_at"]).To(BeNil())
		}
	})

	// W3d (S12, plan r4 §7.6): a mode-only change is no cited byte difference,
	// and an unreadable checkout settles typed instead of becoming a recorded
	// missing_source.
	It("never records an unreadable checkout or a mode-only change as a source fact", func() {
		if os.Geteuid() == 0 {
			Skip("permission bits do not bind the superuser")
		}
		f := newObservationFixture(t, "current")
		Expect(os.Chmod(filepath.Join(f.repoA.root, "a.txt"), 0o755)).To(Succeed())
		f.repoA.git(t, "add", "-A")
		f.repoA.git(t, "commit", "-m", "mode only")
		run := mustObserve(t, f, "3a000000-0000-4000-8000-000000000001", "")
		Expect(sourceRow(run, "git-1")["classification"]).To(Equal("indirect"), "a mode-only change is no cited byte difference")
		Expect(sourceRow(run, "git-1")["changed_paths"]).To(BeEmpty())
		Expect(f.triggers(t, mapString(run["target_set_id"]))).To(BeEmpty())
		gitDir := filepath.Join(f.repoA.root, ".git")
		Expect(os.Chmod(gitDir, 0)).To(Succeed())
		DeferCleanup(func() { _ = os.Chmod(gitDir, 0o755) })
		key := "3a000000-0000-4000-8000-000000000002"
		response, e := f.observe(key, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(503))
		Expect(errorCode(t, response)).To(Equal("FILE_ACCESS_ERROR"))
		Expect(errorReason(t, response)).To(Equal("source_read_failed"), "an I/O error is kind-neutral, never git_unavailable")
		state := readObservationState(t, f, key)
		Expect(state.rows).To(Equal(0))
		Expect(state.intent).To(Equal("failed"))
		Expect(state.receipt).To(Equal("failed"))
		Expect(os.Chmod(gitDir, 0o755)).To(Succeed())
		Expect(f.sourcesByID(t)["git-1"]["last_availability"]).To(Equal("available"), "the unreadable checkout recorded nothing")
	})

	// W3e (S12, G14): the verification reads through the same reader; an
	// unreadable checkout settles 503 source_read_failed with no recorded
	// outcome, never an unavailable verification row.
	It("settles a verification against an unreadable checkout without a recorded outcome", func() {
		if os.Geteuid() == 0 {
			Skip("permission bits do not bind the superuser")
		}
		f := newObservationFixture(t, "pinned")
		gitDir := filepath.Join(f.repoA.root, ".git")
		Expect(os.Chmod(gitDir, 0)).To(Succeed())
		DeferCleanup(func() { _ = os.Chmod(gitDir, 0o755) })
		key := "3a000000-0000-4000-8000-000000000021"
		first, e := f.core.Verify(context.Background(), f.token, f.version, "evA", key, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(first.Status).To(Equal(503), string(first.Body))
		Expect(errorCode(t, first)).To(Equal("FILE_ACCESS_ERROR"))
		Expect(errorReason(t, first)).To(Equal("source_read_failed"))
		replay, e := f.core.Verify(context.Background(), f.token, f.version, "evA", key, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(replay.Body).To(Equal(first.Body), "the settled failure replays")
		var rows int
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			history, e := tx.Verifications(f.version, "evA", "", "", 10)
			rows = len(history)
			return e
		})).To(Succeed())
		Expect(rows).To(Equal(0), "no verification row for an unreadable checkout")
		state := readObservationState(t, f, key)
		Expect(state.receipt).To(Equal("failed"))
		Expect(state.intent).To(Equal("failed"))
	})
})
