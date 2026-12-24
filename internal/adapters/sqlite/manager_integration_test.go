package sqlite

import (
	"context"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite manager rev 33 migration and durable audit", Label("integration"), func() {
	It("migrates a populated rev 32 profile to rev 33 and persists credentials and tool calls across restart (T-012-02-06)", func() {
		ctx := context.Background()
		prof, _ := buildDatabaseAtRevision(32)

		store := New(nil)
		state, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())

		health, err := store.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(health.Library.SchemaRevision).To(Equal(SchemaRevision))
		Expect(health.Library.SchemaRevision).To(Equal(34))

		credID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		callID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		now := time.Now().UTC().Format(time.RFC3339Nano)
		expires := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
		tokenHash := domain.HashManagerToken("token-never-stored-raw-0123456789")
		argsHash := domain.HashManagerArgs([]byte(`{"query":"hello"}`))

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateManagerCredential(domain.ManagerCredential{
				ID:         credID,
				AttemptID:  "attempt-rev33-1",
				ProviderID: "codex",
				TokenHash:  tokenHash,
				CreatedAt:  now,
				ExpiresAt:  expires,
			})).To(Succeed())
			return tx.AppendManagerToolCall(domain.ManagerToolCall{
				ID:           callID,
				AttemptID:    "attempt-rev33-1",
				CredentialID: credID,
				ToolName:     "search",
				ArgsSHA256:   argsHash,
				Outcome:      "ok",
				CalledAt:     now,
			})
		})).To(Succeed())
		Expect(closer()).To(Succeed())

		// Reopen to prove durability across restart.
		store2 := New(nil)
		_, closer2, err := store2.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = closer2() }()

		Expect(store2.Write(ctx, func(tx app.WriteTx) error {
			got, err := tx.ManagerCredentialByAttempt("attempt-rev33-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(got.ID).To(Equal(credID))
			Expect(got.TokenHash).To(Equal(tokenHash))

			calls, err := tx.ListManagerToolCalls("attempt-rev33-1", 0, 10)
			Expect(err).NotTo(HaveOccurred())
			Expect(calls).To(HaveLen(1))
			Expect(calls[0].ID).To(Equal(callID))
			Expect(calls[0].ToolName).To(Equal("search"))
			Expect(calls[0].ArgsSHA256).To(Equal(argsHash))
			Expect(calls[0].Outcome).To(Equal("ok"))
			return nil
		})).To(Succeed())
	})

	It("revokes manager_credentials during SanitizeCopyDatabase while retaining audit history", func() {
		ctx := context.Background()
		prof, _ := buildDatabaseAtRevision(SchemaRevision)

		store := New(nil)
		_, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())

		credID, _ := service.NewID()
		callID, _ := service.NewID()
		now := time.Now().UTC().Format(time.RFC3339Nano)
		expires := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
		origHash := domain.HashManagerToken("orig-secret-token-for-sanitize-test")

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateManagerCredential(domain.ManagerCredential{
				ID:         credID,
				AttemptID:  "attempt-sanitize-1",
				ProviderID: "codex",
				TokenHash:  origHash,
				CreatedAt:  now,
				ExpiresAt:  expires,
			})).To(Succeed())
			return tx.AppendManagerToolCall(domain.ManagerToolCall{
				ID:           callID,
				AttemptID:    "attempt-sanitize-1",
				CredentialID: credID,
				ToolName:     "list_documents",
				ArgsSHA256:   domain.HashManagerArgs([]byte(`{}`)),
				Outcome:      "ok",
				CalledAt:     now,
			})
		})).To(Succeed())

		snapPath := filepath.Join(prof.DataDir, "storage", "sanitized.sqlite")
		Expect(store.SnapshotDatabase(ctx, snapPath)).To(Succeed())
		Expect(closer()).To(Succeed())

		Expect(SanitizeCopyDatabase(ctx, snapPath)).To(Succeed())

		db, err := openCopy(snapPath)
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()

		var revoked int
		var tokenHash string
		Expect(db.QueryRowContext(ctx, `SELECT revoked, token_hash FROM manager_credentials WHERE credential_id=?`, credID).Scan(&revoked, &tokenHash)).To(Succeed())
		Expect(revoked).To(Equal(1))
		Expect(tokenHash).NotTo(Equal(origHash))
		Expect(tokenHash).To(Equal("revoked:" + credID))

		var calls int
		Expect(db.QueryRowContext(ctx, `SELECT count(*) FROM manager_tool_calls WHERE call_id=?`, callID).Scan(&calls)).To(Succeed())
		Expect(calls).To(Equal(1))
	})
})
