package clientstate

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

type noLockOSFS struct{ osFS }

func (noLockOSFS) Lock(context.Context, string) (func() error, error) {
	return func() error { return nil }, nil
}

var _ = Describe("clientstate real TempDir pending-command persistence", Label("integration"), func() {
	It("persists, reloads, and finishes independent pending commands without clobbering sibling entries", func() {
		dir := GinkgoT().TempDir()
		ctx := context.Background()
		fsys := noLockOSFS{}
		st, err := NewWithFS(dir, fsys)
		Expect(err).NotTo(HaveOccurred())

		ident := transfer.Identity{LibraryID: "lib-1", PrincipalID: "owner-1"}
		intentA := CommandIntent{Method: "POST", Target: "/api/v1/projects"}
		intentB := CommandIntent{Method: "POST", Target: "/api/v1/reviews"}
		const opA = "00000000-0000-4000-8000-00000000000a"
		const opB = "00000000-0000-4000-8000-00000000000b"

		gotA, err := st.UseCommandPending(ctx, ident, intentA, opA)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotA).To(Equal(opA))

		gotB, err := st.UseCommandPending(ctx, ident, intentB, opB)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotB).To(Equal(opB))

		reloaded, err := OpenReadOnlyWithFS(dir, fsys)
		Expect(err).NotTo(HaveOccurred())
		Expect(reloaded.CommandPending(ident, intentA)).To(Equal(opA))
		Expect(reloaded.CommandPending(ident, intentB)).To(Equal(opB))

		Expect(st.FinishCommandPending(ctx, ident, intentA, opA)).To(Succeed())

		after, err := OpenReadOnlyWithFS(dir, fsys)
		Expect(err).NotTo(HaveOccurred())
		_, err = after.CommandPending(ident, intentA)
		Expect(err).To(MatchError(domain.ErrNotFound))
		Expect(after.CommandPending(ident, intentB)).To(Equal(opB))
	})
})
