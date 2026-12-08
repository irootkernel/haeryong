package source_test

import (
	"context"
	"io"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsource "haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type hookObsReader struct {
	inner     appsource.Reader
	onResolve func()
}

func (r *hookObsReader) ResolveRevision(ctx context.Context, root, rev string) error {
	return r.inner.ResolveRevision(ctx, root, rev)
}
func (r *hookObsReader) ResolveHead(ctx context.Context, root string) (string, error) {
	if r.onResolve != nil {
		fn := r.onResolve
		r.onResolve = nil
		fn()
	}
	return r.inner.ResolveHead(ctx, root)
}
func (r *hookObsReader) ChangedPaths(ctx context.Context, root, base, tip string, cited []string) ([]string, error) {
	return r.inner.ChangedPaths(ctx, root, base, tip, cited)
}
func (r *hookObsReader) ReadBlob(ctx context.Context, root, rev, path string) (io.ReadCloser, error) {
	return r.inner.ReadBlob(ctx, root, rev, path)
}

var _ = Describe("observation restart sweeps", Label("unit"), func() {
	It("settles an interrupted observation after reservation with no run row", func() {
		t := GinkgoT()
		f := newObservationFixture(t, "current")
		cs := &crashableSourceStore{MemoryStore: f.store}
		f.core.Store = cs
		f.core.Reader = &hookObsReader{
			inner: f.core.Reader,
			onResolve: func() {
				cs.closed.Store(true)
			},
		}
		f.repoA.commit(t, map[string]string{"a.txt": "alpha changed\n"})
		key := "32000000-0000-4000-8000-000000000001"
		_, e := f.observe(key, "")
		Expect(e).To(HaveOccurred())
		cs.closed.Store(false)
		f.core.Store = f.store
		f.store.SimulateRestart()
		Expect(f.core.Recover(context.Background())).To(Succeed())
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
		Expect(runExists).To(BeFalse())
	})

	It("completes a committed observation from its rows after restart", func() {
		t := GinkgoT()
		f := newObservationFixture(t, "current")
		f.repoA.commit(t, map[string]string{"a.txt": "alpha changed\n"})
		key := "32000000-0000-4000-8000-000000000003"
		response, e := f.observe(key, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		owner := ownerPrincipal(&f.vFixture)
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			return tx.TestReopenIntent(key, owner)
		})).To(Succeed())
		f.store.SimulateRestart()
		Expect(f.core.Recover(context.Background())).To(Succeed())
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
		Expect(intent.State).To(Equal("completed"))
		Expect(receipt.Response.Body).To(Equal(response.Body))
	})
})
