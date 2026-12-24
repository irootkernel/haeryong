package manager_test

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("manager personas, role-contract mutation refusal, and scoped notes", Label("unit"), func() {
	It("resolves explicit vs project default persona and produces distinct instruction digests (T-012-03-01)", func() {
		ctx := context.Background()
		store := storagetest.New()
		authSvc := appauth.New(store)
		cfgSvc := appconfig.New(store, authSvc, nil)
		now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
		cfgSvc.Now = func() time.Time { return now }
		token, _ := store.AddOwnerSession("owner", now)
		projectID := store.Auth.Library.UnfiledProjectID

		planResp, err := cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 1,
			Changes: map[string]any{
				"personas": map[string]any{
					"items": map[string]any{
						"default_p": map[string]any{"name": "Default", "instructions": "Prefer high-level links."},
						"strict_p":  map[string]any{"name": "Strict", "instructions": "Demand exact citations."},
					},
				},
				"projects": map[string]any{
					projectID: map[string]any{
						"persona_ids":        []any{"default_p", "strict_p"},
						"default_persona_id": "default_p",
					},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		var plan domain.ConfigurationPlan
		Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())
		_, err = cfgSvc.Commit(ctx, token, plan.ID, "", appconfig.CommitRequest{ExpectedRevision: 1, Confirmed: true})
		Expect(err).NotTo(HaveOccurred())

		mgr := appmanager.New(store, store, nil, nil, nil)
		pDef, txtDef, digDef, err := mgr.ResolveProjectPersona(ctx, projectID, "", domain.SessionKindManager)
		Expect(err).NotTo(HaveOccurred())
		Expect(pDef.PersonaID).To(Equal("default_p"))
		Expect(pDef.Source).To(Equal("project_default"))

		pExp, txtExp, digExp, err := mgr.ResolveProjectPersona(ctx, projectID, "strict_p", domain.SessionKindManager)
		Expect(err).NotTo(HaveOccurred())
		Expect(pExp.PersonaID).To(Equal("strict_p"))
		Expect(pExp.Source).To(Equal("explicit"))
		Expect(digDef).NotTo(Equal(digExp))
		Expect(txtDef).To(ContainSubstring("Prefer high-level links."))
		Expect(txtExp).To(ContainSubstring("Demand exact citations."))
	})

	It("exposes no persona or role-contract mutation tool in ManagerTools (T-012-03-02)", func() {
		for _, tool := range appmanager.ManagerTools() {
			Expect(strings.ToLower(tool.Name)).NotTo(ContainSubstring("persona"))
			Expect(strings.ToLower(tool.Name)).NotTo(ContainSubstring("role_contract"))
		}
	})

	It("lists notes without bodies, reads single note body, deletes and emits body-free event, and excludes expired/deleted from delivery (T-012-03-03, T-012-03-04)", func() {
		ctx := context.Background()
		store := storagetest.New()
		mgr := appmanager.New(store, store, nil, nil, nil)
		now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
		mgr.Now = func() time.Time { return now }

		expPast := now.Add(-time.Minute).Format(time.RFC3339Nano)
		expFuture := now.Add(time.Hour).Format(time.RFC3339Nano)

		n1, err := mgr.CreateNote(ctx, domain.ManagerNote{
			ID: "note-1", ScopeKind: domain.NoteScopeProject, ScopeTargets: []string{"p1"},
			Kind: "handoff", Body: "SECRET_BODY_ONE", OriginAttemptID: "attempt-1", ExpiresAt: &expFuture,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = mgr.CreateNote(ctx, domain.ManagerNote{
			ID: "note-2", ScopeKind: domain.NoteScopeLibrary, ScopeTargets: []string{},
			Kind: "handoff", Body: "SECRET_BODY_EXPIRED", OriginAttemptID: "attempt-1", ExpiresAt: &expPast,
		})
		Expect(err).NotTo(HaveOccurred())

		// Owner list excludes body bytes
		list, err := mgr.ListNotes(ctx, domain.ManagerNoteFilter{IncludeExpired: true}, "", 20)
		Expect(err).NotTo(HaveOccurred())
		Expect(list.Items).To(HaveLen(2))
		listJSON, _ := json.Marshal(list)
		Expect(string(listJSON)).NotTo(ContainSubstring("SECRET_BODY_ONE"))
		Expect(string(listJSON)).NotTo(ContainSubstring("SECRET_BODY_EXPIRED"))

		// Pagination cursor binds to active filters
		page1, err := mgr.ListNotes(ctx, domain.ManagerNoteFilter{IncludeExpired: true}, "", 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(page1.NextCursor).NotTo(BeNil())
		page2, err := mgr.ListNotes(ctx, domain.ManagerNoteFilter{IncludeExpired: true}, *page1.NextCursor, 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(page2.Items).To(HaveLen(1))
		_, err = mgr.ListNotes(ctx, domain.ManagerNoteFilter{IncludeExpired: false}, *page1.NextCursor, 1)
		Expect(err).To(MatchError(domain.ErrInvalidTarget))
		_, err = mgr.ListNotes(ctx, domain.ManagerNoteFilter{ScopeKind: domain.NoteScopeProject, IncludeExpired: true}, *page1.NextCursor, 1)
		Expect(err).To(MatchError(domain.ErrInvalidTarget))

		// Owner read returns body
		got, err := mgr.GetNote(ctx, n1.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Body).To(Equal("SECRET_BODY_ONE"))

		// Delivery includes only active matching note
		deliv, err := mgr.SelectNotesForSession(ctx, domain.ManagerNoteScope{ProjectIDs: []string{"p1"}}, domain.ManagerNoteSelectLimits{})
		Expect(err).NotTo(HaveOccurred())
		Expect(deliv.NoteIDs).To(Equal([]string{"note-1"}))

		// Owner delete removes from list, read, and delivery; event carries nil body
		Expect(mgr.DeleteNote(ctx, n1.ID)).To(Succeed())
		_, err = mgr.GetNote(ctx, n1.ID)
		Expect(err).To(MatchError(domain.ErrNotFound))
		delivAfter, err := mgr.SelectNotesForSession(ctx, domain.ManagerNoteScope{ProjectIDs: []string{"p1"}}, domain.ManagerNoteSelectLimits{})
		Expect(err).NotTo(HaveOccurred())
		Expect(delivAfter.NoteIDs).To(BeEmpty())

		events, err := store.Events(ctx, store.Auth.Library.StreamEpoch, 0, 50)
		Expect(err).NotTo(HaveOccurred())
		found := false
		for _, ev := range events {
			if ev.Kind == "manager_note.deleted" {
				found = true
				Expect(ev.Body).To(BeEmpty())
			}
		}
		Expect(found).To(BeTrue())
	})
})
