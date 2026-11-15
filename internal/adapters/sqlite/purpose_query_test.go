package sqlite

import (
	"errors"
	"fmt"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func purposeSeed(s *Store, project, document, base, purpose string) (string, string) {
	v, d, b := seedSearchTree(s, project, document, base, map[string]string{"one.html": "<h1>needle</h1>", "two.html": "<h1>needle</h1>"}, func(tx app.WriteTx, id string) error {
		return tx.(*writeTx).exec("UPDATE document_versions SET document_purpose=?,project_name_snapshot='Producing name' WHERE version_id=?", nullableString(purpose), id)
	})
	finishSearch(s, v, b)
	return v, d
}

var _ = Describe("purpose discovery", Label("persistence"), func() {
	It("T011D01 all six selectors precede ordinary Review Revisit pagination and ignore an unpublished candidate", func() {
		s, a, owner, p := searchFixture()
		purposes := []string{"plan", "result_report", "decision_request", "investigation", "explanation", ""}
		docs := map[string][]string{}
		actor, e := a.Authenticate(ctx, owner)
		Expect(e).NotTo(HaveOccurred())
		for _, purpose := range purposes {
			for i := 0; i < 2; i++ {
				v, d := purposeSeed(s, p, "", "", purpose)
				docs[purpose] = append(docs[purpose], d)
				Expect(s.Write(ctx, func(tx app.WriteTx) error {
					if e := tx.SaveReview(domain.Review{OwnerID: actor.PrincipalID, VersionID: v, State: "reviewing", Revision: 1}, domain.ReviewEvent{ID: searchID(), VersionID: v, Action: "start", OldState: "unreviewed", NewState: "reviewing", ActorSession: actor.ID, OperationID: searchID(), CreatedAt: "2026-11-15T00:00:00Z"}); e != nil {
						return e
					}
					return tx.SaveRevisit(domain.Revisit{OwnerID: actor.PrincipalID, DocumentID: d, Flag: true, Revision: 1}, actor.ID, searchID())
				})).To(Succeed())
			}
		}
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			d, e := tx.Document(docs["plan"][0])
			if e != nil {
				return e
			}
			v, e := tx.Version(d.LatestVersionID)
			if e != nil {
				return e
			}
			v.ID = searchID()
			v.Sequence = 0
			v.DocumentPurpose = "investigation"
			return tx.PutVersion(v)
		})).To(Succeed())
		core := query.New(s, a, nil)
		for _, purpose := range purposes {
			selector := purpose
			if selector == "" {
				selector = "unclassified"
			}
			for _, personal := range []query.Options{{}, {Review: "reviewing"}, {Revisit: "true"}, {Review: "reviewing", Revisit: "true"}} {
				o := personal
				o.Project = p
				o.Lifecycle = "active"
				o.Purpose = selector
				o.Limit = 1
				seen := []string{}
				for {
					page, e := core.Documents(ctx, owner, o)
					Expect(e).NotTo(HaveOccurred())
					Expect(page.Items).To(HaveLen(1))
					row := page.Items[0]
					Expect(row.DocumentPurpose).To(Equal(purpose))
					Expect(row.ProjectNameSnapshot).To(Equal("Producing name"))
					Expect(row.PurposeVersionID).NotTo(BeEmpty())
					seen = append(seen, row.ID)
					if page.NextCursor == nil {
						break
					}
					_, e = core.Documents(ctx, owner, query.Options{Project: p, Lifecycle: "active", Purpose: "invalid", Limit: 1, Cursor: *page.NextCursor})
					Expect(e).To(HaveOccurred())
					changed := o
					changed.Purpose = "explanation"
					if selector == "explanation" {
						changed.Purpose = "plan"
					}
					changed.Cursor = *page.NextCursor
					_, e = core.Documents(ctx, owner, changed)
					var invalid *query.Error
					Expect(errors.As(e, &invalid)).To(BeTrue())
					Expect(invalid.Reason).To(Equal("cursor_mismatch"))
					o.Cursor = *page.NextCursor
				}
				Expect(seen).To(ConsistOf(docs[purpose]))
			}
		}
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).exec("UPDATE projects SET name='Renamed' WHERE project_id=?", p)
		})).To(Succeed())
		page, e := core.Documents(ctx, owner, query.Options{Purpose: "plan"})
		Expect(e).NotTo(HaveOccurred())
		Expect(page.Items[0].ProjectNameSnapshot).To(Equal("Producing name"))
	})

	It("T011D02 latest readable published purpose respects project-only and older-version grants", func() {
		s, a, owner, p := searchFixture()
		old, d := purposeSeed(s, p, "", "", "plan")
		latest, _ := purposeSeed(s, p, d, old, "result_report")
		core := query.New(s, a, nil)
		rows, e := core.Documents(ctx, owner, query.Options{Purpose: "result_report"})
		Expect(e).NotTo(HaveOccurred())
		Expect(rows.Items).To(HaveLen(1))
		Expect(rows.Items[0].PurposeVersionID).To(Equal(latest))
		for _, actions := range [][]string{{"project.read"}, {"project.read", "version.read"}} {
			token := searchToken(s, domain.CredentialScope{Kind: "workflow", Actions: actions, ProjectIDs: []string{p}, VersionIDs: []string{old}})
			rows, e := core.Documents(ctx, token, query.Options{})
			Expect(e).NotTo(HaveOccurred())
			Expect(rows.Items).To(HaveLen(1))
			exact, e := core.Document(ctx, token, d)
			Expect(e).NotTo(HaveOccurred())
			if len(actions) == 1 {
				Expect(rows.Items[0].PurposeVersionID).To(BeEmpty())
				Expect(exact.DocumentPurpose).To(BeEmpty())
				Expect(exact.ProjectNameSnapshot).To(BeEmpty())
				for _, purpose := range []string{"plan", "result_report", "unclassified"} {
					filtered, e := core.Documents(ctx, token, query.Options{Purpose: purpose})
					Expect(e).NotTo(HaveOccurred())
					Expect(filtered.Items).To(BeEmpty())
				}
			} else {
				Expect(rows.Items[0].PurposeVersionID).To(Equal(old))
				Expect(exact.DocumentPurpose).To(Equal("plan"))
				filtered, e := core.Documents(ctx, token, query.Options{Purpose: "plan"})
				Expect(e).NotTo(HaveOccurred())
				Expect(filtered.Items).To(HaveLen(1))
				filtered, e = core.Documents(ctx, token, query.Options{Purpose: "result_report"})
				Expect(e).NotTo(HaveOccurred())
				Expect(filtered.Items).To(BeEmpty())
			}
		}
	})

	It("T011D03 historical search corpus coverage counts caches and cursors use each immutable purpose", func() {
		s, a, owner, p := searchFixture()
		versions := map[string][]string{}
		var planDoc, planVersion string
		for _, purpose := range []string{"plan", "result_report", "decision_request", "investigation", "explanation", ""} {
			v, d := purposeSeed(s, p, "", "", purpose)
			versions[purpose] = append(versions[purpose], v)
			if purpose == "plan" {
				planDoc, planVersion = d, v
			}
		}
		revised, _ := purposeSeed(s, p, planDoc, planVersion, "result_report")
		versions["result_report"] = append(versions["result_report"], revised)
		core := query.New(s, a, nil)
		for _, purpose := range []string{"plan", "result_report", "decision_request", "investigation", "explanation", "", "result_report", "plan"} {
			selector := purpose
			if purpose == "" {
				selector = "unclassified"
			}
			o := query.SearchOptions{Options: query.Options{Purpose: selector, Project: p, Kind: "page", Limit: 1}, Text: "needle", Versions: "all"}
			seen := map[string]int{}
			for {
				page, e := core.Search(ctx, owner, o)
				Expect(e).NotTo(HaveOccurred())
				Expect(page.Index.VersionsTotal).To(Equal(stringInt(len(versions[purpose]))))
				Expect(page.TotalMatches).To(Equal(stringInt(len(versions[purpose]) * 2)))
				Expect(page.Items).To(HaveLen(1))
				hit := page.Items[0]
				Expect(hit.DocumentPurpose).To(Equal(purpose))
				Expect(hit.ProjectNameSnapshot).To(Equal("Producing name"))
				seen[hit.VersionID]++
				if page.NextCursor == nil {
					break
				}
				changed := o
				changed.Purpose = "explanation"
				if purpose == "explanation" {
					changed.Purpose = "plan"
				}
				changed.Cursor = *page.NextCursor
				_, e = core.Search(ctx, owner, changed)
				var invalid *query.Error
				Expect(errors.As(e, &invalid)).To(BeTrue())
				Expect(invalid.Reason).To(Equal("cursor_mismatch"))
				o.Cursor = *page.NextCursor
			}
			Expect(seen).To(HaveLen(len(versions[purpose])))
			for _, id := range versions[purpose] {
				Expect(seen[id]).To(Equal(2))
			}
		}
		latest, e := core.Search(ctx, owner, query.SearchOptions{Options: query.Options{Purpose: "plan", Kind: "page"}, Text: "needle"})
		Expect(e).NotTo(HaveOccurred())
		Expect(latest.Index.VersionsTotal).To(Equal("0"))
		Expect(latest.Items).To(BeEmpty())
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).exec("UPDATE documents SET lifecycle='trash',revision=revision+1 WHERE document_id=?", planDoc)
		})).To(Succeed())
		hidden, e := core.Search(ctx, owner, query.SearchOptions{Options: query.Options{Purpose: "plan", Kind: "page"}, Text: "needle", Versions: "all"})
		Expect(e).NotTo(HaveOccurred())
		Expect(hidden.Items).To(BeEmpty())
		Expect(hidden.Index.VersionsTotal).To(Equal("0"))
	})
})

func stringInt(n int) string { return fmt.Sprint(n) }
