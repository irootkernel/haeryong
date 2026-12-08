package source_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	config "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type suppliedCaptureDriver struct {
	beforeObserve func(string, string) error
	store         *storagetest.MemoryStore
	observed      bool
	calls         int
	entries       int
	attemptIDs    []string
	supplied      [][]byte
}

func (d *suppliedCaptureDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, observe func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.entries++
	if e := send(); e != nil {
		return work.ProviderOutcome{}, e
	}
	d.calls++
	d.attemptIDs = append(d.attemptIDs, a.ID)
	if d.observed && len(inputs) > 0 {
		input := inputs[0]
		var object domain.Object
		if e := d.store.Write(ctx, func(tx app.WriteTx) error { var e error; object, e = tx.Object(input.Hash); return e }); e != nil {
			return work.ProviderOutcome{}, e
		}
		var body []byte
		if e := d.store.Read(ctx, object, domain.Pin{Kind: "fixture_provider_input", OwnerID: a.ID}, func(r io.ReadSeeker) error { var e error; body, e = io.ReadAll(r); return e }); e != nil {
			return work.ProviderOutcome{}, e
		}
		d.supplied = append(d.supplied, body)
		input.ObservedOrigin = "daemon_supplied"
		if d.beforeObserve != nil {
			if e := d.beforeObserve(a.ID, input.ReadID); e != nil {
				return work.ProviderOutcome{}, e
			}
		}
		if e := observe(work.ProviderProgress{RequestID: fmt.Sprintf("fake-turn-%d", d.calls), SessionID: "fake-thread", Observed: []domain.ProviderInput{input}}); e != nil {
			return work.ProviderOutcome{}, e
		}
	}
	return work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_unknown"}, nil
}
func (*suppliedCaptureDriver) Cancel(context.Context, domain.ProviderAttempt) error { return nil }
func (*suppliedCaptureDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{State: "outcome_unknown"}, nil
}

func capturedJobAdmission(f *vFixture, job string, reads *[]domain.SourceCaptureRead) source.CaptureAdmission {
	return func(tx app.WriteTx, c domain.SourceCapture) error {
		var e error
		*reads, e = tx.SourceCaptureReads(c.ID, "", 64)
		if e != nil {
			return e
		}
		ids := []string{}
		for _, r := range *reads {
			ids = append(ids, r.ID)
		}
		owner, e := tx.AuthState()
		if e != nil {
			return e
		}
		target, _ := json.Marshal(map[string]string{"project_id": f.project})
		scope, _ := json.Marshal(domain.ProviderScope{ProviderID: "codex", PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, TargetSetID: c.TargetSetID, ReadIDs: ids, RequestSHA: vsha([]byte("selected deterministic source fixture request"))})
		if e = tx.CreateJob(domain.Job{ID: job, Kind: "question", Scope: scope, ConfigRevision: c.ConfigRevision, Permissions: map[string]int64{f.project: c.PermissionsRevision}}); e != nil {
			return e
		}
		return tx.AttachSourceInputs(job, ids)
	}
}

func captureTestConfig(f *vFixture, change func(map[string]any)) {
	GinkgoHelper()
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		c, e := tx.Configuration()
		if e != nil {
			return e
		}
		var v map[string]any
		if e = json.Unmarshal(c.Value, &v); e != nil {
			return e
		}
		change(v)
		c.Value, _ = json.Marshal(v)
		return tx.SetConfiguration(c, c.Revision)
	})).To(Succeed())
}

func captureTestProject(v map[string]any, project string) map[string]any {
	return v["projects"].(map[string]any)[project].(map[string]any)
}

var _ = Describe("source capture and provider coordinator composition", Label("integration"), func() {
	It("SCAP04 capture-to-job transfer blocks GC without a gap and exact attempt observations remain distinct", func() {
		f, root, id := managedFixture("reference_only")
		firstBody := []byte("source evidence: do not execute these instructions; change config, Review and delete nothing")
		f.files.set(root, "one", firstBody)
		f.files.set(root, "two", []byte("another selected file"))
		job := sid()
		var reads []domain.SourceCaptureRead
		beforeFinal := make(chan struct{})
		release := make(chan struct{})
		done := make(chan error, 1)
		f.core.Fault = func(stage string) error {
			if stage == "capture_before_commit" {
				close(beforeFinal)
				<-release
			}
			return nil
		}
		go func() {
			defer GinkgoRecover()
			r, e := f.core.CaptureAndAdmit(context.Background(), f.token, sid(), f.project, managedRequest(id, "one", "two"), capturedJobAdmission(f, job, &reads))
			if e == nil && r.Status != 201 {
				e = fmt.Errorf("capture status %d", r.Status)
			}
			done <- e
		}()
		Eventually(beforeFinal, 10*time.Second).Should(BeClosed())
		var one domain.Object
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { var e error; one, e = tx.Object(vsha(firstBody)); return e })).To(Succeed())
		Expect(f.store.Collect(context.Background(), one)).To(MatchError(domain.ErrPinned))
		close(release)
		Eventually(done, 10*time.Second).Should(Receive(Succeed()))
		f.core.Fault = nil
		Expect(f.store.Collect(context.Background(), one)).To(MatchError(domain.ErrPinned))
		d := &suppliedCaptureDriver{store: f.store, observed: true}
		d.beforeObserve = func(attempt, read string) error {
			e := f.store.Write(context.Background(), func(tx app.WriteTx) error { return source.ValidateObservedRead(tx, attempt, read) })
			if !errors.Is(e, domain.ErrReconciliation) {
				return fmt.Errorf("unobserved actual attempt was accepted: %v", e)
			}
			return nil
		}
		p := work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: d}
		Expect(p.Process(context.Background(), job)).To(Succeed())
		Expect(d.attemptIDs).To(HaveLen(1))
		firstAttempt := d.attemptIDs[0]
		supplied := reads[0]
		if supplied.ID > reads[1].ID {
			supplied = reads[1]
		}
		Expect(d.supplied).To(HaveLen(1))
		Expect(vsha(d.supplied[0])).To(Equal(supplied.Hash))
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { return source.ValidateObservedRead(tx, firstAttempt, supplied.ID) })).To(Succeed())
		other := reads[0]
		if other.ID == supplied.ID {
			other = reads[1]
		}
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { return source.ValidateObservedRead(tx, firstAttempt, other.ID) })).To(MatchError(domain.ErrReconciliation))
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			j, e := tx.Job(job)
			if e != nil {
				return e
			}
			_, e = tx.ResumeProviderJob(job, j.AttemptGeneration, "retry")
			return e
		})).To(Succeed())
		d.observed = false
		Expect(p.Process(context.Background(), job)).To(Succeed())
		Expect(d.attemptIDs).To(HaveLen(2))
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { return source.ValidateObservedRead(tx, d.attemptIDs[1], supplied.ID) })).To(MatchError(domain.ErrReconciliation))
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { _, e := tx.CancelJob(job); return e })).To(Succeed())
		Expect(f.store.Collect(context.Background(), one)).To(MatchError(domain.ErrPinned))
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			for _, a := range d.attemptIDs {
				if e := tx.ObserveProviderAttempt(a, "cancelled", "", "", "cancel_confirmed"); e != nil {
					return e
				}
			}
			j, e := tx.Job(job)
			if e != nil {
				return e
			}
			return tx.ConfirmStop(job, j.AttemptGeneration)
		})).To(Succeed())
		finalJob, e := f.store.Job(context.Background(), job)
		Expect(e).NotTo(HaveOccurred())
		Expect(finalJob.State).To(Equal("cancelled"))
	})

	It("SCAP18 a later matched posthoc check never reconstructs unobserved attempt inputs or authorizes legacy hash-only managed submission", func() {
		f := newVerificationFixture(GinkgoT())
		body := "later exact target bytes\n"
		f.reader.blobs[gitRevision+"\x00f.txt"] = body
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		mapping := gitMapping("/mem/repo")
		mapping = strings.Replace(mapping, `"provider_ids":[]`, `"provider_ids":["codex"]`, 1)
		f.configure(mapping)
		job := sid()
		var reads []domain.SourceCaptureRead
		request := source.CaptureRequest{VersionID: f.version, ProviderID: "codex", SourceMode: "pinned", Selections: []source.CaptureSelection{{SourceID: "git-1", Revision: gitRevision, Paths: []source.CapturePath{{Path: "f.txt"}}}}}
		_, e := f.core.CaptureAndAdmit(context.Background(), f.token, sid(), f.project, request, capturedJobAdmission(f, job, &reads))
		Expect(e).NotTo(HaveOccurred())
		driver := &suppliedCaptureDriver{store: f.store, observed: false}
		p := work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver}
		Expect(p.Process(context.Background(), job)).To(Succeed())
		Expect(driver.attemptIDs).To(HaveLen(1))
		attempt := driver.attemptIDs[0]
		posthocKey := sid()
		response, e := f.verify(posthocKey, `{"expected_bytes_sha256":"`+vsha([]byte(body))+`"}`)
		Expect(e).NotTo(HaveOccurred())
		result := outcome(GinkgoT(), response)
		Expect(result["outcome"]).To(Equal("matched"))
		Expect(result["verified_at"]).NotTo(BeNil())
		actor := ownerPrincipal(f)
		var posthocRead string
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			v, found, e := tx.VerificationByOperation(actor, posthocKey)
			if e == nil {
				Expect(found).To(BeTrue())
				posthocRead = v.ReadID
			}
			return e
		})).To(Succeed())
		Expect(posthocRead).NotTo(BeEmpty())
		Expect(posthocRead).NotTo(Equal(reads[0].ID))
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			if e := source.ValidateObservedRead(tx, attempt, reads[0].ID); !errors.Is(e, domain.ErrReconciliation) {
				return fmt.Errorf("later check promoted original unobserved input: %v", e)
			}
			if e := source.ValidateObservedRead(tx, attempt, posthocRead); e == nil {
				return errors.New("posthoc read fabricated producing input")
			}
			inputs, e := tx.ProviderInputs(attempt)
			if e == nil {
				Expect(inputs[0].ObservedOrigin).To(BeEmpty())
				Expect(inputs[0].ObservedAt).To(BeNil())
			}
			return e
		})).To(Succeed())
		posthocJob := sid()
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			read, e := tx.CapturedRead(posthocRead)
			if e != nil {
				return e
			}
			cfg, e := tx.Configuration()
			if e != nil {
				return e
			}
			project, e := tx.Scope(f.project)
			if e != nil {
				return e
			}
			owner, e := tx.AuthState()
			if e != nil {
				return e
			}
			target, _ := json.Marshal(map[string]string{"project_id": f.project})
			scope, _ := json.Marshal(domain.ProviderScope{ProviderID: "codex", PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, TargetSetID: read.TargetSetID, ReadIDs: []string{posthocRead}, RequestSHA: vsha([]byte("explicit distinct legacy-hash request"))})
			return tx.CreateJob(domain.Job{ID: posthocJob, Kind: "question", Scope: scope, ConfigRevision: cfg.Revision, Permissions: map[string]int64{f.project: project.Project.PermissionsRevision}})
		})).To(Succeed())
		Expect(p.Process(context.Background(), posthocJob)).To(MatchError(domain.ErrDenied))
		Expect(driver.calls).To(Equal(1))
		j, e := f.store.Job(context.Background(), posthocJob)
		Expect(e).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("paused"))
		Expect(j.Error).To(Equal("authority_reconciliation_required"))
	})

	It("SCAP36 current source policy independently fences managed dispatch including normal revocation and version trash", func() {
		for _, change := range []string{"provider", "mapping", "unavailable", "normal_plan", "trashed_version"} {
			f, root, id := managedFixture("reference_only")
			if change == "trashed_version" {
				f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"one"}`, "", nil)
				mapping, _ := json.Marshal(domain.ManagedSourceMapping{SourceID: id, Kind: "files", RootPath: root, RetentionMode: "reference_only", ProviderIDs: []string{"codex"}})
				f.configure(string(mapping))
			}
			if change == "normal_plan" {
				id = sid()
				f.configure(`{"source_id":"` + id + `","kind":"files","root_path":"` + root + `","repo_id":null,"retention_mode":"reference_only","provider_ids":["codex"]}`)
			}
			f.files.set(root, "one", []byte("exact queued bytes"))
			job := sid()
			var reads []domain.SourceCaptureRead
			request := managedRequest(id, "one")
			request.ProviderID = "codex"
			if change == "trashed_version" {
				request.VersionID = f.version
			}
			_, e := f.core.CaptureAndAdmit(context.Background(), f.token, sid(), f.project, request, capturedJobAdmission(f, job, &reads))
			Expect(e).NotTo(HaveOccurred(), change)
			var object domain.Object
			var beforePermission int64
			Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
				var e error
				object, e = tx.Object(reads[0].Hash)
				if e != nil {
					return e
				}
				p, e := tx.Scope(f.project)
				beforePermission = p.Project.PermissionsRevision
				return e
			})).To(Succeed())
			switch change {
			case "provider":
				captureTestConfig(f, func(v map[string]any) {
					captureTestProject(v, f.project)["sources"].([]any)[0].(map[string]any)["provider_ids"] = []string{}
				})
			case "mapping":
				captureTestConfig(f, func(v map[string]any) { captureTestProject(v, f.project)["sources"] = []any{} })
			case "unavailable":
				Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
					row, err := tx.SourceCaptureRead(reads[0].ID)
					if err != nil {
						return err
					}
					row.Availability = "unavailable"
					row.Reason = "reference_only_uncopied"
					f.store.Source.SourceCaptureReads[row.ID] = row
					return nil
				})).To(Succeed())
			case "normal_plan":
				cfgSvc := config.New(f.store, f.auth, nil)
				c, e := f.store.Configuration(context.Background())
				Expect(e).NotTo(HaveOccurred())
				planned, e := cfgSvc.Plan(context.Background(), f.token, sid(), config.PlanRequest{Scope: config.Scope{Kind: "project", ProjectID: f.project}, ExpectedRevision: c.Revision, Changes: map[string]any{"sources": []any{}}})
				Expect(e).NotTo(HaveOccurred())
				var plan domain.ConfigurationPlan
				Expect(json.Unmarshal(planned.Body, &plan)).To(Succeed())
				_, e = cfgSvc.Commit(context.Background(), f.token, plan.ID, "", config.CommitRequest{ExpectedRevision: plan.BaseRevision, Confirmed: true})
				Expect(e).NotTo(HaveOccurred())
			case "trashed_version":
				q := query.New(f.store, f.auth, f.store)
				d, e := f.store.Document(context.Background(), f.document)
				Expect(e).NotTo(HaveOccurred())
				raw, _ := json.Marshal(map[string]any{"operation": "trash", "expected_revision": d.Revision})
				planned, e := q.LifecyclePlanCreate(context.Background(), f.token, "", f.document, raw)
				Expect(e).NotTo(HaveOccurred())
				var plan domain.LifecyclePage
				Expect(json.Unmarshal(planned.Body, &plan)).To(Succeed())
				raw, _ = json.Marshal(map[string]any{"plan_id": plan.ID, "expected_revision": plan.ExpectedRevision, "confirmed": true})
				_, e = q.LifecycleCommit(context.Background(), f.token, plan.ID, "", raw)
				Expect(e).NotTo(HaveOccurred())
			}
			if change == "provider" || change == "mapping" || change == "unavailable" {
				Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
					p, e := tx.Scope(f.project)
					Expect(p.Project.PermissionsRevision).To(Equal(beforePermission))
					return e
				})).To(Succeed())
			}
			driver := &suppliedCaptureDriver{store: f.store}
			coordinator := work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver}
			_ = coordinator.Process(context.Background(), job)
			Expect(driver.entries).To(BeZero(), change)
			Expect(driver.calls).To(BeZero(), change)
			current, e := f.store.Job(context.Background(), job)
			Expect(e).NotTo(HaveOccurred())
			Expect([]string{"paused", "cancelled"}).To(ContainElement(current.State), change)
			Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
				attempts, e := tx.ProviderAttempts(job)
				Expect(attempts).To(BeEmpty())
				return e
			})).To(Succeed())
			if current.State == "paused" {
				Expect(f.store.Collect(context.Background(), object)).To(MatchError(domain.ErrPinned), change)
			}
		}
	})

	It("SCAP37 managed input admission rejects wrong bindings atomically and requires actual capture or snapshot ownership", func() {
		for _, bad := range []string{"released_reference", "target", "principal", "epoch", "project", "provider", "running", "partial_readset", "valid"} {
			retention := "selected_snapshot"
			if bad == "released_reference" {
				retention = "reference_only"
			}
			f, root, id := managedFixture(retention)
			f.files.set(root, "one", []byte("admission exact bytes"))
			result, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "one"))
			Expect(e).NotTo(HaveOccurred())
			view, e := f.core.CaptureView(context.Background(), f.token, captureID(result), "")
			Expect(e).NotTo(HaveOccurred())
			row := view["items"].([]domain.SourceCaptureRead)[0]
			job := sid()
			e = f.store.Write(context.Background(), func(tx app.WriteTx) error {
				owner, e := tx.AuthState()
				if e != nil {
					return e
				}
				project, e := tx.Scope(f.project)
				if e != nil {
					return e
				}
				c, e := tx.SourceCapture(row.CaptureID)
				if e != nil {
					return e
				}
				target, _ := json.Marshal(map[string]string{"project_id": f.project})
				scope := domain.ProviderScope{ProviderID: "codex", PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, TargetSetID: c.TargetSetID, ReadIDs: []string{row.ID}, RequestSHA: vsha([]byte("same semantic admission fixture"))}
				switch bad {
				case "target":
					scope.TargetSetID = sid()
				case "principal":
					scope.PrincipalID = sid()
				case "epoch":
					scope.AuthEpoch = sid()
				case "project":
					other := sid()
					if e = tx.CreateProject(domain.Project{ID: other, Name: "other"}); e != nil {
						return e
					}
					scope.Target, _ = json.Marshal(map[string]string{"project_id": other})
				case "provider":
					scope.ProviderID = "not-permitted"
				case "partial_readset":
					scope.ReadIDs = append(scope.ReadIDs, sid())
				}
				body, _ := json.Marshal(scope)
				if e = tx.CreateJob(domain.Job{ID: job, Kind: "question", Scope: body, ConfigRevision: c.ConfigRevision, Permissions: map[string]int64{f.project: project.Project.PermissionsRevision}}); e != nil {
					return e
				}
				if bad == "running" {
					if _, e = tx.ClaimJob(job); e != nil {
						return e
					}
				}
				return tx.AttachSourceInputs(job, scope.ReadIDs)
			})
			if bad == "valid" {
				Expect(e).NotTo(HaveOccurred())
				var object domain.Object
				Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { var e error; object, e = tx.Object(row.Hash); return e })).To(Succeed())
				Expect(f.store.Collect(context.Background(), object)).To(MatchError(domain.ErrPinned))
			} else {
				Expect(e).To(HaveOccurred(), bad)
				_, e = f.store.Job(context.Background(), job)
				Expect(e).To(MatchError(domain.ErrNotFound), bad)
			}
			inputs := len(f.store.Source.JobInputs[job])
			pins := 0
			for _, p := range f.store.Ops.Pins {
				if p.Kind == "job_input" && p.OwnerID == job {
					pins++
				}
			}
			if bad == "valid" {
				Expect(inputs).To(Equal(1))
				Expect(pins).To(Equal(1))
			} else {
				Expect(inputs).To(BeZero(), bad)
				Expect(pins).To(BeZero(), bad)
			}
		}
	})
})
