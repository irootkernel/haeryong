package importer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	importer "haeryong.local/haeryong/internal/application/import"
	"io"
	"path"
	"path/filepath"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/questions"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memQuestionFiles struct {
	fs *memfs.MemFS
}

func (m *memQuestionFiles) Open(_ context.Context, root, rel string) (io.ReadCloser, error) {
	full := path.Join(filepath.ToSlash(root), filepath.ToSlash(rel))
	return m.fs.Open(full)
}

func questionMapping(f *fixture, id, root string, allowed bool) {
	questionRetentionMapping(f, id, root, allowed, "selected_snapshot")
}
func questionRetentionMapping(f *fixture, id, root string, allowed bool, retention string) {
	providers := []string{}
	if allowed {
		providers = append(providers, "codex")
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(cfg.Value, &value); e != nil {
			return e
		}
		value["projects"] = map[string]any{f.project: map[string]any{"sources": []any{map[string]any{"source_id": id, "kind": "files", "root_path": root, "repo_id": nil, "retention_mode": retention, "provider_ids": providers}}}}
		raw, e := json.Marshal(value)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision, Value: raw, Actor: "controlled owner configuration"}, cfg.Revision)
	})).To(Succeed())
}
func questionSourceFS(f *fixture, s *questions.Service, input *questions.Request) (string, string, *memfs.MemFS) {
	id := key(GinkgoT())
	root := "/mem/question-source-" + id
	mfs := memfs.New()
	Expect(mfs.MkdirAll(root, 0o700)).To(Succeed())
	Expect(mfs.WriteFile(path.Join(root, "selected.txt"), []byte("exact selected project source\nsecond line\n"), 0o600)).To(Succeed())
	questionMapping(f, id, root, true)
	s.Sources.Files = &memQuestionFiles{fs: mfs}
	input.Sources = source.CaptureRequest{SourceMode: "current", Selections: []source.CaptureSelection{{SourceID: id, Paths: []source.CapturePath{{Path: "selected.txt"}}}}}
	input.SourcesPresent = true
	return id, root, mfs
}
func questionSource(f *fixture, s *questions.Service, input *questions.Request) (string, string) {
	id, root, _ := questionSourceFS(f, s, input)
	return id, root
}

type questionCitationDriver struct {
	f       *fixture
	observe bool
	body    string
	calls   atomic.Int32
	alter   func([]byte) []byte
}

func (d *questionCitationDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.calls.Add(1)
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	citations := []domain.QuestionCitation{}
	observed := []domain.ProviderInput{}
	for _, input := range inputs {
		var read domain.CapturedRead
		var object domain.Object
		e := d.f.store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			read, e = tx.CapturedRead(input.ReadID)
			if e != nil {
				return e
			}
			object, e = tx.Object(input.Hash)
			return e
		})
		if e != nil {
			return work.ProviderOutcome{LocalClosed: true}, e
		}
		if e = d.f.store.Read(ctx, object, domain.Pin{Kind: "controlled_question_delivery", OwnerID: a.ID}, func(r io.ReadSeeker) error { _, e := io.Copy(io.Discard, r); return e }); e != nil {
			return work.ProviderOutcome{LocalClosed: true}, e
		}
		origin := "daemon_supplied"
		id := input.ReadID
		citations = append(citations, domain.QuestionCitation{Basis: "observed_input", ReadID: &id, InputOrigin: &origin, TargetSetID: a.TargetSetID, Source: read.SourceJSON, Location: read.LocationJSON, Hash: input.Hash})
		if d.observe {
			observed = append(observed, domain.ProviderInput{AttemptID: a.ID, ReadID: id, ObservedOrigin: origin})
		}
	}
	if e := ack(work.ProviderProgress{RequestID: a.ID, SessionID: a.JobID, Observed: observed}); e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	answerBody := d.body
	if answerBody == "" {
		answerBody = "This controlled answer cites the exact supplied project file."
	}
	body, e := json.Marshal(domain.AnswerEnvelope{State: "final", Body: answerBody, Citations: citations, ExplanationReferences: []domain.ExplanationReference{}, Limitations: []domain.QuestionLimitation{}})
	if e != nil {
		return work.ProviderOutcome{LocalClosed: true}, e
	}
	if d.alter != nil {
		body = d.alter(body)
	}
	return work.ProviderOutcome{State: "result_saved", CompletionObserved: true, LocalClosed: true, RequestID: a.ID, SessionID: a.JobID, Body: io.NopCloser(bytes.NewReader(body))}, nil
}
func (d *questionCitationDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	return domain.ErrReconciliation
}
func (d *questionCitationDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	Fail("saved question must not execute a provider lookup")
	return work.ProviderOutcome{}, domain.ErrReconciliation
}

var _ = It("T5QA08 project citation requires actual producing-attempt observation and exposes the exact captured target", Label("unit"), func() {
	for _, observed := range []bool{false, true} {
		f := newFixture(GinkgoT())
		s, v, input := askFixture(f)
		_, rootForCitation, mfsForCitation := questionSourceFS(f, s, &input)
		qid, jid := askStart(s, f, v, input)
		q, e := s.Question(ctx, f.token, qid)
		Expect(e).NotTo(HaveOccurred())
		Expect(q.TargetSetID).NotTo(BeNil())
		Expect(string(q.Targets)).NotTo(Equal("[]"))
		Expect(string(q.RequestedSelection)).To(ContainSubstring("selected.txt"))
		d := &questionCitationDriver{f: f, observe: observed}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: d, Prepare: s.Prepare, Apply: s.Apply}
		e = p.Process(ctx, jid)
		if observed {
			Expect(e).NotTo(HaveOccurred())
			Expect(p.StopProviders()).To(Succeed())
		} else {
			Expect(errors.Is(e, questions.ErrAnswerInvalid)).To(BeTrue())
			Expect(p.StopProviders()).To(HaveOccurred())
		}
		answers, e := s.Answers(ctx, f.token, qid, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(answers.Items).To(HaveLen(1))
		a := answers.Items[0]
		if observed {
			Expect(a.State).To(Equal("final"))
			Expect(a.Citations).To(HaveLen(1))
			c := a.Citations[0]
			Expect(c.Basis).To(Equal("observed_input"))
			Expect(c.ObservedAt).NotTo(BeNil())
			Expect(c.Availability).To(Equal("available"))
			Expect(c.BytesOrigin).NotTo(BeNil())
			Expect(*c.BytesOrigin).To(Equal("retained_snapshot"))
			Expect(c.TargetSetID).To(Equal(*q.TargetSetID))
			// Inspect accepted B bytes, even after the approved workspace advances.
			Expect(mfsForCitation.WriteFile(path.Join(rootForCitation, "selected.txt"), []byte("later workspace C"), 0o600)).To(Succeed())
			var full bytes.Buffer
			Expect(s.ReadCitation(ctx, f.token, a.ID, 0, func(row domain.SourceCaptureRead, reader io.Reader) error {
				Expect(row.Hash).To(Equal(c.Hash))
				_, e := io.Copy(&full, reader)
				return e
			})).To(Succeed())
			Expect(full.String()).To(Equal("exact selected project source\nsecond line\n"))
			_, e = s.Answer(ctx, f.token, a.ID)
			Expect(e).NotTo(HaveOccurred())

		} else {
			Expect(a.State).To(Equal("error"))
			Expect(a.Citations).To(BeEmpty())
		}
		Expect(d.calls.Load()).To(Equal(int32(1)))
	}
})

var _ = It("T5QA09 current source denial pauses a prepared question and explicit saved continuation after permission recovery executes zero", Label("unit"), func() {
	f := newFixture(GinkgoT())
	s, v, input := askFixture(f)
	id, root := questionSource(f, s, &input)
	qid, jid := askStart(s, f, v, input)
	d := &questionCitationDriver{f: f, observe: true}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: d, Prepare: func(c context.Context, a domain.ProviderAttempt) error {
		if e := s.Prepare(c, a); e != nil {
			return e
		}
		questionMapping(f, id, root, false)
		return nil
	}, Apply: s.Apply}
	Expect(p.Process(ctx, jid)).To(Succeed())
	Expect(p.StopProviders()).To(Succeed())
	j, e := f.store.Job(ctx, jid)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("paused"))
	var prepared domain.QuestionAnswer
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		q, e := tx.Question(qid)
		if e != nil {
			return e
		}
		Expect(q.PreparedAnswer).NotTo(BeNil())
		prepared = *q.PreparedAnswer
		_, e = tx.ResumeProviderJob(jid, j.AttemptGeneration, "retry")
		return e
	})).To(MatchError(domain.ErrTransition))
	questionMapping(f, id, root, true)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.ResumeProviderJob(jid, j.AttemptGeneration, "continue")
		return e
	})).To(Succeed())
	p = &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Prepare: s.Prepare, Apply: s.Apply}
	Expect(p.Process(ctx, jid)).To(Succeed())
	Expect(p.StopProviders()).To(Succeed())
	Expect(d.calls.Load()).To(Equal(int32(1)))
	answers, e := s.Answers(ctx, f.token, qid, "")
	Expect(e).NotTo(HaveOccurred())
	Expect(answers.Items).To(HaveLen(1))
	Expect(answers.Items[0].ID).To(Equal(prepared.ID))
	questionMapping(f, id, root, false)
	saved, e := s.Question(ctx, f.token, qid)
	Expect(e).NotTo(HaveOccurred())
	Expect(saved.Answers.Items[0].Citations[0].Availability).To(Equal("available"), "provider disclosure does not revoke owner retained-byte reading")
	Expect(saved.Answers.Items[0].Citations[0].BytesOrigin).NotTo(BeNil())
	Expect(saved.Answers.Items[0].Citations[0].ObservedAt).To(Equal(answers.Items[0].Citations[0].ObservedAt))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(cfg.Value, &value); e != nil {
			return e
		}
		value["projects"] = map[string]any{}
		raw, e := json.Marshal(value)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision, Value: raw, Actor: "controlled owner source removal"}, cfg.Revision)
	})).To(Succeed())
	saved, e = s.Question(ctx, f.token, qid)
	Expect(e).NotTo(HaveOccurred())
	Expect(saved.Answers.Items[0].Citations[0].Availability).To(Equal("denied"))
	Expect(saved.Answers.Items[0].Citations[0].BytesOrigin).To(BeNil())
	Expect(saved.Answers.Items[0].ID).To(Equal(prepared.ID))
	Expect(d.calls.Load()).To(Equal(int32(1)))
})

var _ = It("T5QA11 imported immutable historical intent overrides remembered current only when no explicit source mode was selected", Label("unit"), func() {
	f := newFixture(GinkgoT())
	s, _, base := askFixture(f)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(cfg.Value, &value); e != nil {
			return e
		}
		value["projects"] = map[string]any{f.project: map[string]any{"source_mode_default": "current", "provider_id": "codex"}}
		raw, e := json.Marshal(value)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision, Value: raw, Actor: "controlled owner defaults"}, cfg.Revision)
	})).To(Succeed())
	for _, test := range []struct {
		intent, top, nested, expected string
		present                       bool
	}{{"historical", "", "", "pinned", false}, {"historical", "", "", "pinned", true}, {"historical", "current", "", "current", false}, {"historical", "", "current", "current", true}, {"moving_target", "", "", "current", false}, {"", "", "", "current", false}} {
		version := key(GinkgoT())
		metadata := map[string]any{"content": map[string]any{"default_page": "hello.html"}}
		if test.intent != "" {
			metadata["version"] = map[string]any{"source_intent": test.intent}
		}
		raw, e := json.Marshal(metadata)
		Expect(e).NotTo(HaveOccurred())
		r, e := f.core.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{UploadID: f.sealed(GinkgoT(), nil, "<html>normal default question</html>"), DocumentPresent: true, VersionID: version, Metadata: bytes.NewReader(raw)})
		Expect(e).NotTo(HaveOccurred())
		Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
		input := base
		input.SourceMode = test.top
		input.Sources = source.CaptureRequest{SourceMode: test.nested}
		input.SourcesPresent = test.present
		input.ProviderID = ""
		qid, _ := askStart(s, f, version, input)
		view, e := s.Question(ctx, f.token, qid)
		Expect(e).NotTo(HaveOccurred())
		Expect(view.SourceMode).To(Equal(test.expected))
		Expect(view.TargetSetID).To(BeNil())
		Expect(view.Limitations).To(ContainElement(HaveField("Code", "unable_to_verify")))
	}
})

var _ = It("T5QA15 producing-attempt observations cannot make a citation with an omitted required nullable union member valid", Label("unit"), func() {
	f := newFixture(GinkgoT())
	s, version, input := askFixture(f)
	questionSource(f, s, &input)
	qid, jid := askStart(s, f, version, input)
	driver := &questionCitationDriver{f: f, observe: true, alter: func(body []byte) []byte {
		var raw map[string]any
		Expect(json.Unmarshal(body, &raw)).To(Succeed())
		citation := raw["citations"].([]any)[0].(map[string]any)
		Expect(citation).To(HaveKey("verification_id"))
		delete(citation, "verification_id")
		changed, e := json.Marshal(raw)
		Expect(e).NotTo(HaveOccurred())
		return changed
	}}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: s.Prepare, Apply: s.Apply}
	e := p.Process(ctx, jid)
	Expect(errors.Is(e, questions.ErrAnswerInvalid)).To(BeTrue())
	Expect(p.StopProviders()).To(HaveOccurred())
	answers, e := s.Answers(ctx, f.token, qid, "")
	Expect(e).NotTo(HaveOccurred())
	Expect(answers.Items).To(HaveLen(1))
	Expect(answers.Items[0].State).To(Equal("error"))
	Expect(answers.Items[0].Citations).To(BeEmpty())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})
