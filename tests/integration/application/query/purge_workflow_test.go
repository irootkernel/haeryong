package query_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type flakyCollector struct {
	target work.Collector
	fail   bool
}

func (c *flakyCollector) Collect(ctx context.Context, o domain.Object) error {
	if c.fail {
		c.fail = false
		return errors.New("injected collection IO")
	}
	return c.target.Collect(ctx, o)
}

func purgeTurns(f *intFixture, p *work.Purger, id string, n int) domain.Job {
	GinkgoHelper()
	var j domain.Job
	for turn := 0; turn < n; turn++ {
		Expect(p.Process(ctx, id)).To(Succeed())
		var err error
		j, err = f.store.Job(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" {
			break
		}
	}
	return j
}

var _ = It("Purge PR1-F1 live IO recovery pin release and terminal immutability X10 X14", Label("integration"), func() {
	f := newIntFixture()
	var manifest domain.Object
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		v, e := tx.Version(f.version)
		if e != nil {
			return e
		}
		manifest, e = tx.Object(v.ManifestSHA)
		return e
	})).To(Succeed())

	_, r := purgeAccept(f)
	pinKinds := []string{"backup", "read", "active_read", "draft", "job", "staging", "active_source", "evidence_view", "upload_read"}
	for _, kind := range pinKinds {
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.AcquirePin(domain.Pin{ID: "held-" + kind, Kind: kind, OwnerID: "independent", Hash: manifest.Hash})
		})).To(Succeed())
	}

	clk := retention.NewFakeClock(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC))
	collector := &flakyCollector{target: f.store, fail: true}
	p := &work.Purger{Store: f.store, Bytes: collector, Now: clk.WallNow}
	for turn := 0; turn < 20; turn++ {
		clk.Advance(61 * time.Second)
		Expect(p.Process(ctx, r.JobID)).To(Succeed())
	}
	j, err := f.store.Job(ctx, r.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("paused"))

	// Manifest bytes stay readable while pins remain held.
	Expect(f.store.Read(ctx, manifest, domain.Pin{Kind: "read", OwnerID: "verify"}, func(r io.ReadSeeker) error {
		raw, e := io.ReadAll(r)
		Expect(raw).NotTo(BeEmpty())
		return e
	})).To(Succeed())

	f.abandonUploads()
	for _, kind := range pinKinds {
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.ReleasePin("held-" + kind) })).To(Succeed())
	}

	for turn := 0; turn < 40; turn++ {
		clk.Advance(61 * time.Second)
		Expect(p.Process(ctx, r.JobID)).To(Succeed())
		j, err = f.store.Job(ctx, r.JobID)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" {
			break
		}
	}
	Expect(j.State).To(Equal("completed"))
	before := j
	Expect(p.Process(ctx, r.JobID)).To(MatchError(domain.ErrTransition))
	j, err = f.store.Job(ctx, r.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j).To(Equal(before))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { _, e := tx.Object(manifest.Hash); return e })).To(MatchError(domain.ErrNotFound))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { _, e := tx.Object(hash("<html>main</html>")); return e })).To(MatchError(domain.ErrNotFound))
})

var _ = It("Purge C1 F6 nonterminal checkpoint fences stale continuation and replays accepted commit", Label("integration"), func() {
	f := newIntFixture()
	plan, r := purgeAccept(f)
	clk := retention.NewFakeClock(time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC))
	p := &work.Purger{Store: f.store, Bytes: f.store, Now: clk.WallNow}

	// Still-active upload pins keep purge paused after metadata removal.
	j := purgeTurns(f, p, r.JobID, 20)
	Expect(j.State).To(Equal("paused"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		intent, e := tx.PurgeIntent(r.JobID)
		if e != nil {
			return e
		}
		Expect(intent.MetadataRemoved).To(BeTrue())
		return nil
	})).To(Succeed())

	// Advancing generation via ContinuePurge fences a stale PurgeStep generation.
	current, err := f.store.Job(ctx, r.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.ContinuePurge(r.JobID, current.Revision, current.AttemptGeneration)
		return e
	})).To(Succeed())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.PurgeStep(r.JobID, j.AttemptGeneration, 64)
		return e
	})).To(MatchError(domain.ErrStaleWorker))

	f.abandonUploads()
	for n := 0; n < 40; n++ {
		clk.Advance(61 * time.Second)
		j = purgeTurns(f, p, r.JobID, 1)
		if j.State == "completed" {
			break
		}
	}
	Expect(j.State).To(Equal("completed"))

	replay, err := f.queries.LifecycleCommit(ctx, f.token, plan.ID, "", lifecycleBody(plan))
	Expect(err).NotTo(HaveOccurred())
	Expect(replay.Status).To(Equal(202))
	var replayed domain.LifecycleResult
	Expect(json.Unmarshal(replay.Body, &replayed)).To(Succeed())
	Expect(replayed).To(Equal(r))
})

var _ = It("PA15 Trash fences provider results and purge worker waits for unresolved external work", Label("integration"), func() {
	f := newIntFixture()
	jobID, attemptID := key(), key()
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		owner, e := tx.AuthState()
		if e != nil {
			return e
		}
		lib, e := tx.Library()
		if e != nil {
			return e
		}
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		target, _ := json.Marshal(map[string]string{"project_id": f.project, "version_id": f.version, "document_id": f.document})
		scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, RequestSHA: strings.Repeat("a", 64)})
		if e = tx.CreateJob(domain.Job{ID: jobID, Kind: "question", Scope: scope, ConfigRevision: cfg.Revision, Permissions: map[string]int64{f.project: 1}}); e != nil {
			return e
		}
		j, e := tx.ClaimJob(jobID)
		if e != nil {
			return e
		}
		a := domain.ProviderAttempt{ID: attemptID, JobID: jobID, Generation: j.AttemptGeneration, State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("a", 64)}
		if e = tx.PrepareProviderAttempt(a, nil); e != nil {
			return e
		}
		return tx.DispatchProviderAttempt(a.ID)
	})).To(Succeed())

	lifecycleCommit(f, lifecyclePlan(f, "trash"))
	j, err := f.store.Job(ctx, jobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j.CancelRequested).To(BeTrue())
	Expect(j.State).To(Equal("paused"))

	r := lifecycleCommit(f, lifecyclePlan(f, "purge"))
	clk := retention.NewFakeClock(time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC))
	purger := &work.Purger{Store: f.store, Bytes: f.store, Now: clk.WallNow}
	Expect(purger.Process(ctx, r.JobID)).To(Succeed())
	purge, err := f.store.Job(ctx, r.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(purge.State).NotTo(Equal("completed"))

	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		result := domain.Object{Hash: strings.Repeat("f", 64), Size: 6, State: "ready"}
		if e := tx.PutDurableObject(result); e != nil {
			return e
		}
		return tx.SaveProviderResult(attemptID, result)
	})).To(Succeed())

	applied := false
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		return tx.ApplyProviderResult(attemptID, func(app.WriteTx) error { applied = true; return nil })
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(applied).To(BeFalse())

	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		j, e := tx.Job(jobID)
		if e != nil {
			return e
		}
		return tx.ConfirmStop(j.ID, j.AttemptGeneration)
	})).To(Succeed())

	clk.Advance(61 * time.Second)
	purgeTurns(f, purger, r.JobID, 20)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		intent, e := tx.PurgeIntent(r.JobID)
		if e != nil {
			return e
		}
		Expect(intent.MetadataRemoved).To(BeTrue())
		return nil
	})).To(Succeed())
})

type memSourceFiles struct {
	fs *memfs.MemFS
}

func (m memSourceFiles) Open(_ context.Context, root, rel string) (io.ReadCloser, error) {
	return m.fs.Open(path.Join(root, rel))
}

type noopSourceReader struct{}

func (noopSourceReader) ResolveRevision(context.Context, string, string) error {
	return errors.New("git disabled in memory test")
}
func (noopSourceReader) ResolveHead(context.Context, string) (string, error) {
	return "", errors.New("git disabled in memory test")
}
func (noopSourceReader) ChangedPaths(context.Context, string, string, string, []string) ([]string, error) {
	return nil, errors.New("git disabled in memory test")
}
func (noopSourceReader) ReadBlob(context.Context, string, string, string) (io.ReadCloser, error) {
	return nil, errors.New("git disabled in memory test")
}

var _ = It("SCAP21 version purge waits for an in-flight capture to refuse stale publication and release its own temporary bytes", Label("integration"), func() {
	const purgeSourceID = "d6000000-0000-4000-8000-000000000011"
	f := newIntFixture()
	fsys := memfs.New()
	Expect(fsys.MkdirAll("/mem/src", 0700)).To(Succeed())
	body := []byte("in-flight unpublished capture")
	Expect(fsys.WriteFile("/mem/src/active", body, 0600)).To(Succeed())

	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var v map[string]any
		if e = json.Unmarshal(cfg.Value, &v); e != nil {
			return e
		}
		v["projects"] = map[string]any{f.project: map[string]any{"sources": []map[string]any{{
			"source_id":      purgeSourceID,
			"kind":           "files",
			"root_path":      "/mem/src",
			"repo_id":        nil,
			"retention_mode": "selected_snapshot",
			"provider_ids":   []string{"codex"},
		}}}}
		cfg.Value, _ = json.Marshal(v)
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	core := source.New(f.store, f.auth, f.store, noopSourceReader{})
	core.Files = memSourceFiles{fs: fsys}

	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan domain.Response, 1)
	var once sync.Once
	joined := false
	unblock := func() { once.Do(func() { close(release) }) }
	DeferCleanup(func() {
		unblock()
		if !joined {
			Eventually(done, 5*time.Second).Should(Receive())
			joined = true
		}
	})
	core.Fault = func(stage string) error {
		if stage == "capture_before_commit" {
			close(entered)
			<-release
		}
		return nil
	}

	go func() {
		defer GinkgoRecover()
		r, e := core.Capture(ctx, f.token, key(), f.project, source.CaptureRequest{
			VersionID:  f.version,
			SourceMode: "current",
			Selections: []source.CaptureSelection{{SourceID: purgeSourceID, Paths: []source.CapturePath{{Path: "active"}}}},
		})
		Expect(e).NotTo(HaveOccurred())
		done <- r
	}()

	Eventually(entered, 5*time.Second).Should(BeClosed())
	Expect(f.store.Collect(ctx, domain.Object{Hash: hash(string(body)), Size: int64(len(body))})).To(MatchError(domain.ErrPinned))

	_, accepted := purgeAccept(f)
	f.abandonUploads()
	clk := retention.NewFakeClock(time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC))
	purger := &work.Purger{Store: f.store, Bytes: f.store, Now: clk.WallNow}
	for n := 0; n < 5; n++ {
		clk.Advance(time.Minute)
		Expect(purger.Process(ctx, accepted.JobID)).To(Succeed())
	}
	j, err := f.store.Job(ctx, accepted.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("running"))

	unblock()
	var response domain.Response
	Eventually(done, 5*time.Second).Should(Receive(&response))
	joined = true
	Expect(response.Status).To(Equal(404))
	Expect(f.store.Collect(ctx, domain.Object{Hash: hash(string(body)), Size: int64(len(body))})).To(Succeed())

	for n := 0; n < 40; n++ {
		clk.Advance(61 * time.Second)
		Expect(purger.Process(ctx, accepted.JobID)).To(Succeed())
		j, err = f.store.Job(ctx, accepted.JobID)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" {
			break
		}
	}
	Expect(j.State).To(Equal("completed"))
})
