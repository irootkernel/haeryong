package importer_test

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

func lifecycleRaceCycle(f *fixture, document, jobID string) domain.Job {
	GinkgoHelper()
	before, err := f.store.Job(ctx, jobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(before.State).To(Equal("running"))
	var old, restored domain.LifecycleDocument
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; old, e = tx.LifecycleDocument(document); return e })).To(Succeed())
	lifecycleRaceChange(f, document, "trash")
	fenced, err := f.store.Job(ctx, jobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(fenced.CancelRequested).To(BeTrue())
	Expect(fenced.State).To(Equal("cancelling"))
	Expect(fenced.AttemptGeneration).To(Equal(before.AttemptGeneration + 1))
	lifecycleRaceChange(f, document, "restore")
	after, err := f.store.Job(ctx, jobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(after.CancelRequested).To(BeTrue())
	Expect(after.AttemptGeneration).To(Equal(fenced.AttemptGeneration))
	Expect(after.State).To(Equal("cancelling"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; restored, e = tx.LifecycleDocument(document); return e })).To(Succeed())
	Expect(restored.Lifecycle).To(Equal(old.Lifecycle))
	Expect(restored.Revision).To(Equal(old.Revision + 2))
	Expect(restored.TrashGeneration).To(Equal(old.TrashGeneration + 1))
	return fenced
}

func lifecycleRacePurge(f *fixture, document, jobID string) domain.Job {
	GinkgoHelper()
	before, err := f.store.Job(ctx, jobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(before.State).To(Equal("running"))
	var old, restored domain.LifecycleDocument
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; old, e = tx.LifecycleDocument(document); return e })).To(Succeed())
	lifecycleRaceChange(f, document, "trash")
	fenced, err := f.store.Job(ctx, jobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(fenced.CancelRequested).To(BeTrue())
	Expect(fenced.State).To(Equal("cancelling"))
	Expect(fenced.AttemptGeneration).To(Equal(before.AttemptGeneration + 1))
	lifecycleRaceChange(f, document, "purge")
	after, err := f.store.Job(ctx, jobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(after.CancelRequested).To(BeTrue())
	Expect(after.AttemptGeneration).To(Equal(fenced.AttemptGeneration))
	Expect(after.State).To(Equal("cancelling"))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; restored, e = tx.LifecycleDocument(document); return e })).To(Succeed())
	Expect(restored.Lifecycle).To(Equal("purged"))
	Expect(restored.Revision).To(Equal(old.Revision + 2))
	Expect(restored.TrashGeneration).To(Equal(old.TrashGeneration + 2))
	return fenced
}

var _ = It("Lifecycle accepted import cannot publish after trash restore wins its final publication race", Label("integration"), func() {
	f := newFixture(GinkgoT())
	document, original := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "<h1>original lifecycle target</h1>"), "")
	upload := f.sealed(GinkgoT(), &document, "<h1>late replacement must never publish</h1>")
	replacement := key(GinkgoT())
	r, err := f.core.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{
		UploadID: upload, DocumentPresent: true, DocumentID: &document, BaseVersionID: &original, VersionID: replacement,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(r.Status).To(Equal(202))
	id := decoded(GinkgoT(), r)["job_id"]
	bytes := &lifecycleRaceBytes{Bytes: f.store, holdPut: true, entered: make(chan struct{}), release: make(chan struct{})}
	f.core.Bytes = bytes
	done := make(chan error, 1)
	exited := make(chan struct{})
	go func() { defer GinkgoRecover(); defer close(exited); done <- f.core.Process(ctx, id) }()
	var release sync.Once
	DeferCleanup(func() {
		release.Do(func() { close(bytes.release) })
		Eventually(exited, 10*time.Second).Should(BeClosed())
	})
	lifecycleAwaitBarrier(bytes.entered)
	fenced := lifecycleRaceCycle(f, document, id)
	release.Do(func() { close(bytes.release) })
	var result error
	Eventually(done, 10*time.Second).Should(Receive(&result))
	Expect(errors.Is(result, domain.ErrStaleWorker)).To(BeTrue())
	job, err := f.store.Job(ctx, id)
	Expect(err).NotTo(HaveOccurred())
	Expect(job.State).To(Equal("cancelled"))
	Expect(job.AttemptGeneration).To(Equal(fenced.AttemptGeneration))
	_, err = f.store.Version(ctx, replacement)
	Expect(err).To(MatchError(domain.ErrNotFound))
	d, err := f.store.Document(ctx, document)
	Expect(err).NotTo(HaveOccurred())
	Expect(d.LatestVersionID).To(Equal(original))
	Expect(f.versionCount(document)).To(Equal(1))
	Expect(f.core.Process(ctx, id)).To(Succeed())
	_, err = f.store.Version(ctx, replacement)
	Expect(err).To(MatchError(domain.ErrNotFound))
})

var _ = It("Purge accepted import cannot publish after trash purge wins its final publication race", Label("integration"), func() {
	f := newFixture(GinkgoT())
	document, original := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "<h1>original lifecycle target</h1>"), "")
	upload := f.sealed(GinkgoT(), &document, "<h1>late replacement must never publish</h1>")
	replacement := key(GinkgoT())
	r, err := f.core.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{
		UploadID: upload, DocumentPresent: true, DocumentID: &document, BaseVersionID: &original, VersionID: replacement,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(r.Status).To(Equal(202))
	id := decoded(GinkgoT(), r)["job_id"]
	bytes := &lifecycleRaceBytes{Bytes: f.store, holdPut: true, entered: make(chan struct{}), release: make(chan struct{})}
	f.core.Bytes = bytes
	done := make(chan error, 1)
	exited := make(chan struct{})
	go func() { defer GinkgoRecover(); defer close(exited); done <- f.core.Process(ctx, id) }()
	var release sync.Once
	DeferCleanup(func() {
		release.Do(func() { close(bytes.release) })
		Eventually(exited, 10*time.Second).Should(BeClosed())
	})
	lifecycleAwaitBarrier(bytes.entered)
	fenced := lifecycleRacePurge(f, document, id)
	release.Do(func() { close(bytes.release) })
	var result error
	Eventually(done, 10*time.Second).Should(Receive(&result))
	Expect(errors.Is(result, domain.ErrStaleWorker)).To(BeTrue())
	job, err := f.store.Job(ctx, id)
	Expect(err).NotTo(HaveOccurred())
	Expect(job.State).To(Equal("cancelled"))
	Expect(job.AttemptGeneration).To(Equal(fenced.AttemptGeneration))
	_, err = f.store.Version(ctx, replacement)
	Expect(err).To(MatchError(domain.ErrNotFound))
	d, err := f.store.Document(ctx, document)
	Expect(err).NotTo(HaveOccurred())
	Expect(d.LatestVersionID).To(BeEmpty())
	Expect(f.versionCount(document)).To(Equal(1))
	Expect(f.core.Process(ctx, id)).To(Succeed())
	_, err = f.store.Version(ctx, replacement)
	Expect(err).To(MatchError(domain.ErrNotFound))
})

var _ = It("Purge PR1-F2 accepted import cannot reuse an ID purged before final publication", Label("integration"), func() {
	f := newFixture(GinkgoT())
	originalDoc, originalVersion := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "<h1>original</h1>"), "")
	heldUpload := f.sealed(GinkgoT(), &originalDoc, "<h1>held candidate</h1>")
	otherUpload := f.sealed(GinkgoT(), nil, "<h1>other candidate</h1>")
	sharedID := key(GinkgoT())
	accepted, err := f.core.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{
		UploadID: heldUpload, DocumentPresent: true, DocumentID: &originalDoc, BaseVersionID: &originalVersion, VersionID: sharedID,
	})
	Expect(err).NotTo(HaveOccurred())
	heldJob := decoded(GinkgoT(), accepted)["job_id"]
	barrier := &lifecycleRaceBytes{Bytes: f.store, holdPut: true, entered: make(chan struct{}), release: make(chan struct{})}
	f.core.Bytes = barrier
	done := make(chan error, 1)
	exited := make(chan struct{})
	go func() { defer GinkgoRecover(); defer close(exited); done <- f.core.Process(ctx, heldJob) }()
	var release sync.Once
	DeferCleanup(func() {
		release.Do(func() { close(barrier.release) })
		Eventually(exited, 10*time.Second).Should(BeClosed())
	})
	lifecycleAwaitBarrier(barrier.entered)
	normal := importer.New(f.store, f.auth, f.store, staging.New())
	accepted, err = normal.Import(ctx, f.token, key(GinkgoT()), importer.ImportRequest{
		UploadID: otherUpload, DocumentPresent: true, VersionID: sharedID,
	})
	Expect(err).NotTo(HaveOccurred())
	otherJob := decoded(GinkgoT(), accepted)["job_id"]
	Expect(normal.Process(ctx, otherJob)).To(Succeed())
	j, err := f.store.Job(ctx, otherJob)
	Expect(err).NotTo(HaveOccurred())
	var published struct {
		Document string `json:"document_id"`
	}
	Expect(json.Unmarshal(j.Result, &published)).To(Succeed())
	lifecycleRaceChange(f, published.Document, "trash")
	lifecycleRaceChange(f, published.Document, "purge")
	var purgeJob string
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		jobs, e := tx.Jobs()
		for _, j := range jobs {
			if j.Kind == "lifecycle" {
				purgeJob = j.ID
			}
		}
		return e
	})).To(Succeed())
	Expect(purgeJob).NotTo(BeEmpty())
	purger := &work.Purger{Store: f.store, Bytes: f.store}
	for turn := 0; turn < 100; turn++ {
		j, err := f.store.Job(ctx, purgeJob)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" || j.State == "paused" {
			break
		}
		Expect(purger.Process(ctx, purgeJob)).To(Succeed())
	}
	_, err = f.store.Version(ctx, sharedID)
	Expect(err).To(MatchError(domain.ErrNotFound))
	release.Do(func() { close(barrier.release) })
	var result error
	Eventually(done, 10*time.Second).Should(Receive(&result))
	Expect(result).To(MatchError(importer.ErrImmutableConflict))
	_, err = f.store.Version(ctx, sharedID)
	Expect(err).To(MatchError(domain.ErrNotFound))
	d, err := f.store.Document(ctx, originalDoc)
	Expect(err).NotTo(HaveOccurred())
	Expect(d.LatestVersionID).To(Equal(originalVersion))
})
