package importer_test

import (
	"encoding/json"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/domain"
)

func authoringUnitCounts(f *pureAuthoringFixture) map[string]int {
	return map[string]int{
		"authoring_works":      len(f.store.Imports.AuthoringWorks),
		"authoring_operations": len(f.store.Imports.AuthoringOps),
		"operation_receipts":   len(f.store.Ops.Receipts),
		"documents":            len(f.store.Query.Documents),
		"document_versions":    len(f.store.Query.Versions),
		"drafts":               len(f.store.Imports.Drafts),
		"jobs":                 len(f.store.Ops.Jobs),
		"provider_attempts":    len(f.store.Provider.Attempts),
	}
}

var _ = Describe("Task01102 exact binding boundary", Label("unit"), func() {
	It("AW25 open cannot allocate a new binding using an existing work precondition alone", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		f.write("payload.html", "retain original work")
		before := f.binding(f.view.WorkID)
		parent := path.Dir(f.view.AbsolutePath)
		roots, err := f.fsys.ReadDir(parent)
		Expect(err).To(Succeed())
		digest := f.digest(f.view.AbsolutePath)
		counts := authoringUnitCounts(f)

		operation := key(t)
		_, err = f.a.Request(ctx, f.token, operation, f.checkout, importer.AuthoringRequest{
			Action: "open", ProjectID: f.project, Precondition: &f.view.Precondition,
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))
		afterRoots, err := f.fsys.ReadDir(parent)
		Expect(err).To(Succeed())
		Expect(afterRoots).To(HaveLen(len(roots)))
		Expect(authoringUnitCounts(f)).To(Equal(counts))
		Expect(f.binding(f.view.WorkID)).To(Equal(before))
		Expect(f.digest(f.view.AbsolutePath)).To(Equal(digest))
		_, err = f.auth.Operation(ctx, f.token, operation)
		Expect(err).To(MatchError(domain.ErrNotFound))

		freshKey := key(t)
		freshInput := importer.AuthoringRequest{Action: "open", ProjectID: f.project}
		fresh, err := f.a.Request(ctx, f.token, freshKey, f.checkout, freshInput)
		Expect(err).To(Succeed())
		var opened importer.AuthoringView
		Expect(json.Unmarshal(fresh.Body, &opened)).To(Succeed())
		Expect(opened.WorkID).NotTo(Equal(f.view.WorkID))
		Expect(opened.Precondition.Lease).NotTo(BeEmpty())
		Expect(f.fsys.WriteFile(path.Join(opened.AbsolutePath, "later.txt"), []byte("after acknowledgement"), 0o600)).To(Succeed())
		replay, err := f.a.Request(ctx, f.token, freshKey, f.checkout, freshInput)
		Expect(err).To(Succeed())
		Expect(replay.Body).To(Equal(fresh.Body))
		released := f.release(opened)
		recovered, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "open", ReceiptID: freshKey, Precondition: &released.Precondition,
		})
		Expect(err).To(Succeed())
		var selected importer.AuthoringView
		Expect(json.Unmarshal(recovered.Body, &selected)).To(Succeed())
		Expect(selected.WorkID).To(Equal(opened.WorkID))
		Expect(f.binding(f.view.WorkID)).To(Equal(before))
		Expect(len(f.store.Imports.AuthoringWorks)).To(Equal(counts["authoring_works"] + 1))
	})

	for _, selector := range []string{"work", "receipt"} {
		selector := selector
		It("AW20 "+selector+" selection cannot release another pending work precondition", func() {
			t := GinkgoT()
			f := newPureAuthoringFixture(t)
			v1 := f.release(f.view)
			v2 := f.release(f.openSecond())
			before1, before2 := f.binding(v1.WorkID), f.binding(v2.WorkID)
			in := importer.AuthoringRequest{Action: "release", Precondition: &v2.Precondition}
			if selector == "work" {
				in.WorkID = v1.WorkID
			} else {
				in.ReceiptID = f.view.OperationID
			}
			_, err := f.a.Request(ctx, f.token, key(t), f.checkout, in)
			Expect(err).To(MatchError(domain.ErrPrecondition))
			Expect(f.binding(v1.WorkID)).To(Equal(before1))
			Expect(f.binding(v2.WorkID)).To(Equal(before2))
		})
	}

	It("AW24 document selection cannot release a different pending binding", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		document, _ := f.imported(t, f.sealed(t, nil, "existing document"), key(t))
		response, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "open", ProjectID: f.project, DocumentID: &document,
		})
		Expect(err).To(Succeed())
		var existing importer.AuthoringView
		Expect(json.Unmarshal(response.Body, &existing)).To(Succeed())
		existing = f.release(existing)
		other := f.release(f.openSecond())
		beforeExisting, beforeOther := f.binding(existing.WorkID), f.binding(other.WorkID)
		_, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "release", DocumentID: &document, Precondition: &other.Precondition,
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))
		Expect(f.binding(existing.WorkID)).To(Equal(beforeExisting))
		Expect(f.binding(other.WorkID)).To(Equal(beforeOther))
	})

	It("AW22 direct submit refuses conflicting supplied binding selectors before saving a candidate", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		other := f.openSecond()
		before := f.binding(other.WorkID)
		digest := f.digest(other.AbsolutePath)
		documentSelector := key(t)
		for _, selectors := range []importer.AuthoringRequest{
			{WorkID: f.view.WorkID}, {ReceiptID: f.view.OperationID}, {ProjectID: key(t)}, {DocumentID: &documentSelector},
		} {
			selectors.Action, selectors.Precondition, selectors.SubmittedDigest = "submit", &other.Precondition, digest
			_, err := f.a.Request(ctx, f.token, key(t), f.checkout, selectors)
			Expect(err).To(MatchError(domain.ErrPrecondition))
			Expect(f.binding(other.WorkID)).To(Equal(before))
		}
	})

	It("AW23 ValidateSelection refuses conflicting generation selection before invoking generation", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		other := f.release(f.openSecond())
		err := f.a.ValidateSelection(ctx, f.token, importer.AuthoringRequest{
			Action: "generate", WorkID: f.view.WorkID, Precondition: &other.Precondition,
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))
	})
})
