package importer_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/questions"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type heldQuestionPreparation struct {
	source.CaptureBytes
	first   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (b *heldQuestionPreparation) Put(ctx context.Context, reader io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	object, err := b.CaptureBytes.Put(ctx, reader, commit)
	if err != nil {
		return object, err
	}
	if b.first.CompareAndSwap(false, true) {
		close(b.entered)
		select {
		case <-b.release:
		case <-ctx.Done():
			return object, ctx.Err()
		}
	}
	return object, nil
}

var _ = It("T5QA22 terminal source refusal fences a surviving same-key preparation after disclosure restores and only new explicit intent admits", Label("integration"), func() {
	f := newFixture(GinkgoT())
	s, _, files, version, input := askFixture(f)
	sourceID, root := questionSource(f, files, &input)
	counted := &countingQuestionFiles{FileReader: s.Sources.Files}
	s.Sources.Files = counted
	held := &heldQuestionPreparation{CaptureBytes: s.Bytes, entered: make(chan struct{}), release: make(chan struct{})}
	s.Bytes = held
	originalKey := key(GinkgoT())
	originalContext, cancel := context.WithCancel(ctx)
	type outcome struct {
		response domain.Response
		err      error
	}
	result := make(chan outcome, 1)
	done := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(held.release) }) }
	go func() {
		defer GinkgoRecover()
		defer close(done)
		response, err := s.Start(originalContext, f.token, originalKey, version, input)
		result <- outcome{response: response, err: err}
	}()
	defer func() {
		release()
		cancel()
		Eventually(done, 10*time.Second).Should(BeClosed())
	}()
	Eventually(held.entered, 10*time.Second).Should(BeClosed())

	questionMapping(f, sourceID, root, false)
	refusedResponse, refusedError := s.Start(ctx, f.token, originalKey, version, input)
	var refusal *questions.AdmissionRefusal
	Expect(errors.As(refusedError, &refusal)).To(BeTrue())
	Expect(refusal.OperationID).To(Equal(originalKey))
	Expect(counted.opens).To(BeZero())

	refusedReceipt, receiptError := f.auth.Operation(ctx, f.token, originalKey)
	questionMapping(f, sourceID, root, true)
	release()
	var original outcome
	Eventually(result, 10*time.Second).Should(Receive(&original))
	Expect(original.response.Status).To(Equal(403))
	Expect(receiptError).NotTo(HaveOccurred())
	Expect(refusedReceipt.State).To(Equal("failed"))
	Expect(refusedReceipt.Response).NotTo(BeNil())
	Expect(refusedReceipt.Response.Status).To(Equal(403))
	Expect(refusedResponse.Status).To(Equal(403))
	Expect(original.response.Body).To(Equal(refusedResponse.Body))
	var replayRefusal *questions.AdmissionRefusal
	Expect(errors.As(original.err, &replayRefusal)).To(BeTrue())
	Expect(replayRefusal.OperationID).To(Equal(originalKey))
	Expect(counted.opens).To(BeZero())

	questionJobs := func() []domain.Job {
		var selected []domain.Job
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			jobs, err := tx.Jobs()
			if err != nil {
				return err
			}
			for _, job := range jobs {
				if job.Kind == "question" {
					selected = append(selected, job)
				}
			}
			return nil
		})).To(Succeed())
		return selected
	}
	Expect(questionJobs()).To(BeEmpty())

	saved, err := s.Questions(ctx, f.token, version, "")
	Expect(err).NotTo(HaveOccurred())
	Expect(saved.Items).To(BeEmpty())

	newKey := key(GinkgoT())
	accepted, err := s.Start(ctx, f.token, newKey, version, input)
	Expect(err).NotTo(HaveOccurred())
	Expect(accepted.Status).To(Equal(202))
	Expect(counted.opens).To(Equal(1))
	saved, err = s.Questions(ctx, f.token, version, "")
	Expect(err).NotTo(HaveOccurred())
	Expect(saved.Items).To(HaveLen(1))
	Expect(saved.Items[0].OperationID).To(Equal(newKey))
	jobs := questionJobs()
	Expect(jobs).To(HaveLen(1))
	Expect(jobs[0].ID).To(Equal(saved.Items[0].JobID))

	terminal, err := f.auth.Operation(ctx, f.token, originalKey)
	Expect(err).NotTo(HaveOccurred())
	Expect(terminal.State).To(Equal("failed"))
	Expect(terminal.Response.Body).To(Equal(refusedReceipt.Response.Body))
})

var _ = It("T5QA02 complete and partial answers retain producing attempt and saved body while read and restart execute no provider", Label("integration"), func() {
	f := newFixture(GinkgoT())
	s, _, _, v, input := askFixture(f)
	for _, state := range []string{"final", "partial"} {
		qid, jid := askStart(s, f, v, input)
		body := strings.Repeat(state+" explanation-only body ", 2048)
		d := &generationDriver{data: answerBytes(state, body)}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: d, Prepare: s.Prepare, Apply: s.Apply}
		Expect(p.Process(ctx, jid)).To(Succeed())
		Expect(p.StopProviders()).To(Succeed())
		Expect(d.calls.Load()).To(Equal(int32(1)))
		j, err := f.store.Job(ctx, jid)
		Expect(err).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("completed"))
		answers, err := s.Answers(ctx, f.token, qid, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(answers.Items).To(HaveLen(1))
		a := answers.Items[0]
		Expect(a.State).To(Equal(state))
		Expect(a.Citations).To(BeEmpty())
		Expect(a.Limitations).To(ContainElement(domain.QuestionLimitation{
			Code:    "unable_to_verify",
			Message: "No project source bytes were selected. Explanation context does not establish project-source verification.",
		}))
		f.reopen(GinkgoT())
		var saved strings.Builder
		Expect(s.ReadText(ctx, f.token, a.ID, true, func(_ domain.Object, r io.Reader) error { _, err := io.Copy(&saved, r); return err })).To(Succeed())
		Expect(saved.String()).To(Equal(body))
		Expect(d.calls.Load()).To(Equal(int32(1)))
	}
})

var _ = It("T5QA10 normal imported Git verification corroborates only the exact accepted unobserved source identity", Label("integration"), func() {
	f := newFixture(GinkgoT())
	s, git, _, _, input := askFixture(f)
	root := "/mem/qa10-git"
	sourceBytes := []byte("exact immutable project source\n")
	revision := strings.Repeat("12345678", 5)
	git.commit(root, revision, map[string][]byte{"selected.txt": sourceBytes})
	repo, mapping := key(GinkgoT()), key(GinkgoT())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		value["projects"] = map[string]any{
			f.project: map[string]any{
				"sources": []domain.ManagedSourceMapping{{
					SourceID: mapping, Kind: "git", RepoID: repo, RootPath: root,
					RetentionMode: "selected_snapshot", ProviderIDs: []string{"codex"},
				}},
			},
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision, Value: raw, Actor: "controlled owner configuration"}, cfg.Revision)
	})).To(Succeed())
	identity := map[string]any{"id": "authored-source", "kind": "git", "repo_id": repo, "object_format": "sha1", "exact_revision": revision, "retention_mode": "reference_only"}
	metadata, err := json.Marshal(map[string]any{
		"version":  map[string]any{"source_intent": "historical"},
		"content":  map[string]any{"default_page": "hello.html"},
		"sources":  []any{identity},
		"evidence": []any{map[string]any{"id": "checked-source", "source_id": "authored-source", "capture_status": "reference_only", "path": "selected.txt"}},
	})
	Expect(err).NotTo(HaveOccurred())
	version := key(GinkgoT())
	imported, err := f.core.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{
		UploadID: f.sealed(GinkgoT(), nil, "<html>exact explanation</html>"), DocumentPresent: true, VersionID: version, Metadata: bytes.NewReader(metadata),
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), imported)["job_id"])).To(Succeed())
	checked, err := s.Sources.Verify(ctx, f.token, version, "checked-source", key(GinkgoT()), []byte(`{}`))
	Expect(err).NotTo(HaveOccurred())
	Expect(checked.Status).To(Equal(201))
	var check struct {
		ID       string          `json:"verification_id"`
		Target   string          `json:"target_set_id"`
		Outcome  string          `json:"outcome"`
		Source   json.RawMessage `json:"source"`
		Location json.RawMessage `json:"location"`
		Hash     string          `json:"bytes_sha256"`
	}
	Expect(json.Unmarshal(checked.Body, &check)).To(Succeed())
	Expect(check.Outcome).To(Equal("captured"))
	hash := sha256.Sum256(sourceBytes)
	Expect(check.Hash).To(Equal(hex.EncodeToString(hash[:])))

	for _, scenario := range []string{"valid", "repo", "revision", "path", "hash", "unselected", "other-version"} {
		input.Question = "Controlled posthoc case " + scenario
		input.Sources = source.CaptureRequest{
			SourceMode: "pinned",
			Selections: []source.CaptureSelection{{SourceID: mapping, Revision: revision, Paths: []source.CapturePath{{Path: "selected.txt"}}}},
		}
		input.SourcesPresent = true
		selectedVersion := version
		if scenario == "other-version" {
			_, selectedVersion = f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "other explanation"), key(GinkgoT()))
		}
		if scenario == "unselected" {
			input.Sources.Selections = nil
		}
		qid, jid := askStart(s, f, selectedVersion, input)
		verification := check.ID
		citation := domain.QuestionCitation{
			Basis: "posthoc_verified", VerificationID: &verification, TargetSetID: check.Target,
			Source: append([]byte(nil), check.Source...), Location: append([]byte(nil), check.Location...), Hash: check.Hash,
		}
		if scenario == "repo" || scenario == "revision" {
			var changed map[string]any
			Expect(json.Unmarshal(citation.Source, &changed)).To(Succeed())
			if scenario == "repo" {
				changed["repo_id"] = key(GinkgoT())
			} else {
				changed["exact_revision"] = strings.Repeat("a", 40)
			}
			citation.Source, err = json.Marshal(changed)
			Expect(err).NotTo(HaveOccurred())
		}
		if scenario == "path" {
			citation.Location = json.RawMessage(`{"path":"other.txt"}`)
		}
		if scenario == "hash" {
			citation.Hash = strings.Repeat("b", 64)
		}
		raw, err := json.Marshal(domain.AnswerEnvelope{
			State: "final", Body: "Controlled independently checked answer",
			Citations: []domain.QuestionCitation{citation}, ExplanationReferences: []domain.ExplanationReference{}, Limitations: []domain.QuestionLimitation{},
		})
		Expect(err).NotTo(HaveOccurred())
		driver := &generationDriver{data: raw}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: s.Prepare, Apply: s.Apply}
		result := p.Process(ctx, jid)
		if scenario == "valid" {
			Expect(result).NotTo(HaveOccurred())
			Expect(p.StopProviders()).To(Succeed())
		} else {
			Expect(errors.Is(result, questions.ErrAnswerInvalid)).To(BeTrue(), scenario)
			Expect(p.StopProviders()).To(HaveOccurred())
		}
		answers, err := s.Answers(ctx, f.token, qid, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(answers.Items).To(HaveLen(1))
		answer := answers.Items[0]
		if scenario == "valid" {
			Expect(answer.State).To(Equal("final"))
			Expect(answer.Citations).To(HaveLen(1))
			c := answer.Citations[0]
			Expect(c.Basis).To(Equal("posthoc_verified"))
			Expect(c.ObservedAt).To(BeNil())
			Expect(c.InputOrigin).To(BeNil())
			Expect(c.VerifiedAt).NotTo(BeNil())
			Expect(c.Availability).To(Equal("available"))
			Expect(c.Source).To(Equal(check.Source))
			Expect(c.Location).To(Equal(check.Location))
			Expect(c.ReadID).To(BeNil())
			var full bytes.Buffer
			Expect(s.ReadCitation(ctx, f.token, answer.ID, 0, func(row domain.SourceCaptureRead, reader io.Reader) error {
				Expect(row.Hash).To(Equal(check.Hash))
				_, err := io.Copy(&full, reader)
				return err
			})).To(Succeed())
			Expect(full.Bytes()).To(Equal(sourceBytes))
		} else {
			Expect(answer.State).To(Equal("error"))
			Expect(answer.Citations).To(BeEmpty())
		}
		Expect(driver.calls.Load()).To(Equal(int32(1)))
	}
})

var _ = It("T5QA16 default question selection captures canonical imported Git evidence in pinned and current modes without explicit sources", Label("integration"), func() {
	f := newFixture(GinkgoT())
	s, git, _, _, base := askFixture(f)
	root := "/mem/qa16-git"
	pinnedBytes := []byte("exact authored project source A\n")
	currentBytes := []byte("exact current project source B\n")
	pinnedRevision := strings.Repeat("aa11bb22", 5)
	currentRevision := strings.Repeat("cc33dd44", 5)
	git.commit(root, pinnedRevision, map[string][]byte{
		"selected.txt":  pinnedBytes,
		"unrelated.txt": []byte("not selected by authored evidence"),
	})
	repo, mapping := key(GinkgoT()), key(GinkgoT())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		value["projects"] = map[string]any{
			f.project: map[string]any{
				"sources": []domain.ManagedSourceMapping{{
					SourceID: mapping, Kind: "git", RepoID: repo, RootPath: root,
					RetentionMode: "selected_snapshot", ProviderIDs: []string{"codex"},
				}},
			},
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision, Value: raw, Actor: "controlled owner configuration"}, cfg.Revision)
	})).To(Succeed())
	metadata, err := json.Marshal(map[string]any{
		"schema_version": "1.0",
		"version":        map[string]any{"source_intent": "historical"},
		"content":        map[string]any{"default_page": "hello.html"},
		"sources":        []any{map[string]any{"id": "authored-source", "kind": "git", "repo_id": repo, "object_format": "sha1", "exact_revision": pinnedRevision, "retention_mode": "reference_only"}},
		"evidence":       []any{map[string]any{"id": "selected-source", "source_id": "authored-source", "capture_status": "reference_only", "path": "selected.txt"}},
	})
	Expect(err).NotTo(HaveOccurred())
	version := key(GinkgoT())
	imported, err := f.core.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{
		UploadID: f.sealed(GinkgoT(), nil, "<html>exact explanation</html>"), DocumentPresent: true, VersionID: version, Metadata: bytes.NewReader(metadata),
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), imported)["job_id"])).To(Succeed())

	git.commit(root, currentRevision, map[string][]byte{
		"selected.txt":  currentBytes,
		"unrelated.txt": []byte("not selected by authored evidence"),
	})

	for _, mode := range []string{"pinned", "current"} {
		input := questions.Request{Question: "Read the default " + mode + " project source.", PagePath: base.PagePath, SourceMode: mode, ProviderID: "codex"}
		qid, jid := askStart(s, f, version, input)
		q, err := s.Question(ctx, f.token, qid)
		Expect(err).NotTo(HaveOccurred())
		Expect(q.TargetSetID).NotTo(BeNil())
		Expect(q.Limitations).To(BeEmpty())
		var selection source.CaptureRequest
		Expect(json.Unmarshal(q.RequestedSelection, &selection)).To(Succeed())
		Expect(selection.SourceMode).To(Equal(mode))
		Expect(selection.Selections).To(HaveLen(1))
		Expect(selection.Selections[0].SourceID).To(Equal(mapping))
		Expect(selection.Selections[0].Paths).To(Equal([]source.CapturePath{{Path: "selected.txt"}}))
		expectedBytes, expectedRevision := pinnedBytes, pinnedRevision
		if mode == "current" {
			expectedBytes, expectedRevision = currentBytes, currentRevision
		}
		hash := sha256.Sum256(expectedBytes)
		driver := &questionCitationDriver{f: f, observe: true}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: s.Prepare, Apply: s.Apply}
		Expect(p.Process(ctx, jid)).To(Succeed())
		Expect(p.StopProviders()).To(Succeed())
		Expect(driver.calls.Load()).To(Equal(int32(1)))
		var captured domain.CapturedRead
		var actual domain.ProviderInput
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			attempts, err := tx.ProviderAttempts(jid)
			if err != nil {
				return err
			}
			Expect(attempts).To(HaveLen(1))
			Expect(attempts[0].TargetSetID).To(Equal(*q.TargetSetID))
			inputs, err := tx.ProviderInputs(attempts[0].ID)
			if err != nil {
				return err
			}
			Expect(inputs).To(HaveLen(1))
			actual = inputs[0]
			captured, err = tx.CapturedRead(actual.ReadID)
			return err
		})).To(Succeed())
		Expect(actual.Hash).To(Equal(hex.EncodeToString(hash[:])))
		Expect(actual.ObservedAt).NotTo(BeNil())
		Expect(actual.ObservedOrigin).To(Equal("daemon_supplied"))
		Expect(string(captured.SourceJSON)).To(ContainSubstring(expectedRevision))
	}
})

var _ = It("T5QA12 saved question bodies obey Trash and Restore visibility without replaying provider work", Label("integration"), func() {
	f := newFixture(GinkgoT())
	s, _, _, version, input := askFixture(f)
	input.DisplayState = json.RawMessage(`{"selected_text":"original full saved context","scroll":27}`)
	qid, jid := askStart(s, f, version, input)
	driver := &generationDriver{data: answerBytes("final", "retained answer after original turn")}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: s.Prepare, Apply: s.Apply}
	Expect(p.Process(ctx, jid)).To(Succeed())
	Expect(p.StopProviders()).To(Succeed())
	view, err := s.Question(ctx, f.token, qid)
	Expect(err).NotTo(HaveOccurred())
	answer := view.Answers.Items[0]
	document := view.DocumentID

	lifecycleRaceChange(f, document, "trash")
	_, err = s.Question(ctx, f.token, qid)
	Expect(errors.Is(err, domain.ErrNotFound)).To(BeTrue())
	_, err = s.Answers(ctx, f.token, qid, "")
	Expect(errors.Is(err, domain.ErrNotFound)).To(BeTrue())
	Expect(s.ReadText(ctx, f.token, answer.ID, true, func(domain.Object, io.Reader) error {
		Fail("hidden answer bytes reached reader")
		return nil
	})).To(MatchError(domain.ErrNotFound))
	_, err = s.Start(ctx, f.token, key(GinkgoT()), version, input)
	Expect(errors.Is(err, domain.ErrNotFound)).To(BeTrue())

	lifecycleRaceChange(f, document, "restore")
	restored, err := s.Question(ctx, f.token, qid)
	Expect(err).NotTo(HaveOccurred())
	Expect(restored.Answers.Items[0].ID).To(Equal(answer.ID))
	var full strings.Builder
	Expect(s.ReadText(ctx, f.token, answer.ID, true, func(_ domain.Object, r io.Reader) error { _, err := io.Copy(&full, r); return err })).To(Succeed())
	Expect(full.String()).To(Equal("retained answer after original turn"))
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})

var _ = It("T5QA14 question outbox replay and final event redelivery obey current owner and Trash visibility", Label("integration"), func() {
	f := newFixture(GinkgoT())
	s, _, _, version, input := askFixture(f)
	epoch, after, err := f.auth.EventHead(ctx, f.token)
	Expect(err).NotTo(HaveOccurred())
	qid, jid := askStart(s, f, version, input)
	driver := &generationDriver{data: answerBytes("final", "saved event answer")}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: s.Prepare, Apply: s.Apply}
	Expect(p.Process(ctx, jid)).To(Succeed())
	Expect(p.StopProviders()).To(Succeed())
	raw, err := f.store.Events(ctx, epoch, after, 1000)
	Expect(err).NotTo(HaveOccurred())
	var saved domain.Event
	for _, row := range raw {
		if row.ResourceKind == "question" && row.Kind == "answer.saved" {
			saved = row
		}
	}
	Expect(saved.ResourceID).To(Equal(qid))
	Expect(saved.Body).NotTo(BeEmpty())

	assertBatch := func(token string, masked bool) {
		GinkgoHelper()
		rows, err := f.auth.Events(ctx, token, epoch, saved.Sequence-1)
		Expect(err).NotTo(HaveOccurred())
		found := false
		for _, row := range rows {
			if row.Sequence == saved.Sequence {
				found = true
				if masked {
					Expect(row.ResourceKind).To(Equal("library"))
					Expect(row.Kind).To(Equal("library.invalidated"))
					Expect(row.ResourceID).To(BeEmpty())
					Expect(row.Body).To(BeEmpty())
				} else {
					Expect(row).To(Equal(saved))
				}
			}
		}
		Expect(found).To(BeTrue())
	}
	assertSingle := func(token string, masked bool) {
		GinkgoHelper()
		row, err := f.auth.FilterEvent(ctx, token, saved)
		Expect(err).NotTo(HaveOccurred())
		if masked {
			Expect(row.Kind).To(Equal("library.invalidated"))
			Expect(row.ResourceID).To(BeEmpty())
			Expect(row.Body).To(BeEmpty())
			Expect(row.Sequence).To(Equal(saved.Sequence))
			Expect(row.StreamEpoch).To(Equal(epoch))
		} else {
			Expect(row).To(Equal(saved))
		}
	}
	assertBatch(f.token, false)
	assertSingle(f.token, false)
	scoped := f.seedScoped(GinkgoT(), domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read", "project.read"}, ProjectIDs: []string{f.project}, VersionIDs: []string{version}})
	assertBatch(scoped, true)
	assertSingle(scoped, true)
	view, err := s.Question(ctx, f.token, qid)
	Expect(err).NotTo(HaveOccurred())
	lifecycleRaceChange(f, view.DocumentID, "trash")
	assertBatch(f.token, true)
	assertSingle(f.token, true)
	lifecycleRaceChange(f, view.DocumentID, "restore")
	assertBatch(f.token, false)
	assertSingle(f.token, false)

	var missing domain.Event
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.AppendEvent("question", key(GinkgoT()), "answer.saved", 1, []byte(`{"answer_id":"missing"}`)); err != nil {
			return err
		}
		rows, err := tx.Events(epoch, saved.Sequence, 1000)
		for _, row := range rows {
			if row.ResourceKind == "question" {
				missing = row
			}
		}
		return err
	})).To(Succeed())
	Expect(missing.Sequence).To(BeNumerically(">", saved.Sequence))
	row, err := f.auth.FilterEvent(ctx, f.token, missing)
	Expect(err).NotTo(HaveOccurred())
	Expect(row.Kind).To(Equal("library.invalidated"))
	Expect(row.Body).To(BeEmpty())
	rows, err := f.auth.Events(ctx, f.token, epoch, missing.Sequence-1)
	Expect(err).NotTo(HaveOccurred())
	Expect(rows[0].Sequence).To(Equal(missing.Sequence))
	Expect(rows[0].Kind).To(Equal("library.invalidated"))
	Expect(rows[0].Body).To(BeEmpty())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})
