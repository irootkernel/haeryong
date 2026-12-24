package sqlite

import (
	"context"
	"encoding/json"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite manager notes rev 34 migration, backup/restore, and search isolation (T-012-03-04)", Label("integration"), func() {
	It("migrates rev 33 to rev 34, persists notes, clears body on delete, preserves notes across backup/restore, and never indexes notes into search", func() {
		ctx := context.Background()
		prof, _ := buildDatabaseAtRevision(33)

		store := New(nil)
		state, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())

		health, err := store.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(health.Library.SchemaRevision).To(Equal(SchemaRevision))
		Expect(health.Library.SchemaRevision).To(Equal(34))

		now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
		future := now.Add(24 * time.Hour).Format(time.RFC3339Nano)
		past := now.Add(-time.Hour).Format(time.RFC3339Nano)

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateManagerNote(domain.ManagerNote{
				ID: "note-keep", ScopeKind: domain.NoteScopeProject, ScopeTargets: []string{"p1"},
				Kind: "handoff", Body: "UNIQUE_NOTE_SEARCH_MARKER_9981", OriginAttemptID: "attempt-n1",
				CreatedAt: now.Format(time.RFC3339Nano), ExpiresAt: &future,
			})).To(Succeed())
			Expect(tx.CreateManagerNote(domain.ManagerNote{
				ID: "note-del", ScopeKind: domain.NoteScopeTopic, ScopeTargets: []string{"Auth"},
				Kind: "handoff", Body: "SECRET_TO_CLEAR_ON_DELETE", OriginAttemptID: "attempt-n1",
				CreatedAt: now.Add(-time.Minute).Format(time.RFC3339Nano), ExpiresAt: &past,
			})).To(Succeed())
			return nil
		})).To(Succeed())

		// Soft delete clears body in SQLite row.
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.DeleteManagerNote("note-del", now.Format(time.RFC3339Nano))
		})).To(Succeed())

		var deletedBody string
		var deletedAt string
		Expect(store.db.QueryRowContext(ctx, `SELECT body, deleted_at FROM manager_notes WHERE note_id='note-del'`).Scan(&deletedBody, &deletedAt)).To(Succeed())
		Expect(deletedBody).To(BeEmpty())
		Expect(deletedAt).NotTo(BeEmpty())

		// Notes never appear in search tables.
		var searchHits int
		Expect(store.db.QueryRowContext(ctx, `SELECT count(*) FROM search_chunks WHERE body LIKE '%UNIQUE_NOTE_SEARCH_MARKER_9981%'`).Scan(&searchHits)).To(Succeed())
		Expect(searchHits).To(Equal(0))

		// Snapshot -> sanitize -> protected restore preserves manager_notes verbatim.
		snapPath := filepath.Join(prof.DataDir, "storage", "notes-backup.sqlite")
		Expect(store.SnapshotDatabase(ctx, snapPath)).To(Succeed())
		Expect(closer()).To(Succeed())

		Expect(SanitizeCopyDatabase(ctx, snapPath)).To(Succeed())
		_, err = ProtectRestoredDatabase(ctx, snapPath, prof, "restore-notes-1", json.RawMessage(`{}`), func(map[string]any) error { return nil })
		Expect(err).NotTo(HaveOccurred())

		db, err := openCopy(snapPath)
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()
		var keptBody string
		Expect(db.QueryRowContext(ctx, `SELECT body FROM manager_notes WHERE note_id='note-keep' AND deleted_at IS NULL`).Scan(&keptBody)).To(Succeed())
		Expect(keptBody).To(Equal("UNIQUE_NOTE_SEARCH_MARKER_9981"))
	})

	It("upgrades an in-flight rev 33 staged copy snapshot cleanly to rev 34", func() {
		ctx := context.Background()
		prof, dbPath := buildDatabaseAtRevision(33)
		Expect(UpgradeStagedCopyDatabase(ctx, dbPath, prof.LibraryID, prof.ProfileID)).To(Succeed())
		lib, err := CopyLibrary(ctx, dbPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(lib.SchemaRevision).To(Equal(34))
	})

	It("persists and reloads Invocation.Session (instruction_digest, note_ids, note_ids_digest) via jobs.scope linked to provider_attempts (T-012-03-01, T-012-03-03)", func() {
		ctx := context.Background()
		prof, _ := buildDatabaseAtRevision(SchemaRevision)

		store := New(nil)
		_, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())

		_, instrDigest, err := domain.ComposeSessionInstructions(domain.SessionKindManager, "Focus on precision.")
		Expect(err).NotTo(HaveOccurred())
		sortedIDs, notesDigest := domain.ComputeNoteIDsDigest([]string{"note-b", "note-a"})
		binding := &domain.ManagerSessionBinding{
			SessionKind:       domain.SessionKindManager,
			PersonaID:         "precise",
			InstructionDigest: instrDigest,
			NoteIDs:           sortedIDs,
			NoteIDsDigest:     notesDigest,
		}
		inv := domain.ProviderInvocation{Prompt: "run manager", Session: binding}

		var jobID, attID, reqSHA string
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			authState, err := tx.AuthState()
			if err != nil {
				return err
			}
			target := json.RawMessage(`{"project_id":"` + lib.UnfiledProjectID + `"}`)
			reqSHA, err = domain.ProviderSemanticRequestSHA("codex", authState.OwnerID, target, inv, nil)
			if err != nil {
				return err
			}
			jobID = "job-session-persist-1"
			attID = "att-session-persist-1"
			scopeRaw, err := json.Marshal(domain.ProviderScope{
				PrincipalID:     authState.OwnerID,
				AuthEpoch:       lib.AuthEpoch,
				CredentialScope: domain.CredentialScope{Kind: "owner"},
				ProviderID:      "codex",
				Target:          target,
				RequestSHA:      reqSHA,
				Invocation:      &inv,
			})
			if err != nil {
				return err
			}
			if err := tx.CreateJob(domain.Job{
				ID:             jobID,
				Kind:           "question",
				State:          "queued",
				Scope:          scopeRaw,
				ConfigRevision: 1,
			}); err != nil {
				return err
			}
			claimed, err := tx.ClaimJob(jobID)
			if err != nil {
				return err
			}
			return tx.PrepareProviderAttempt(domain.ProviderAttempt{
				ID:         attID,
				JobID:      jobID,
				Provider:   "codex",
				Generation: claimed.AttemptGeneration,
				State:      "prepared",
				Runtime:    lib.RuntimeGeneration,
				RequestSHA: reqSHA,
			}, nil)
		})).To(Succeed())
		Expect(closer()).To(Succeed())

		// Reopen and verify round-trip persistence across restart.
		store2 := New(nil)
		_, closer2, err := store2.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = closer2() }()

		reloadedJob, err := store2.Job(ctx, jobID)
		Expect(err).NotTo(HaveOccurred())
		var scope domain.ProviderScope
		Expect(json.Unmarshal(reloadedJob.Scope, &scope)).To(Succeed())
		Expect(scope.Invocation).NotTo(BeNil())
		Expect(scope.Invocation.Session).NotTo(BeNil())
		Expect(scope.Invocation.Session.SessionKind).To(Equal(domain.SessionKindManager))
		Expect(scope.Invocation.Session.PersonaID).To(Equal("precise"))
		Expect(scope.Invocation.Session.InstructionDigest).To(Equal(instrDigest))
		Expect(scope.Invocation.Session.NoteIDs).To(Equal([]string{"note-a", "note-b"}))
		Expect(scope.Invocation.Session.NoteIDsDigest).To(Equal(notesDigest))

		var reloadedAtt domain.ProviderAttempt
		Expect(store2.Write(ctx, func(tx app.WriteTx) error {
			var e error
			reloadedAtt, e = tx.ProviderAttempt(attID)
			return e
		})).To(Succeed())
		Expect(reloadedAtt.JobID).To(Equal(jobID))
		Expect(reloadedAtt.RequestSHA).To(Equal(reqSHA))
	})
})
