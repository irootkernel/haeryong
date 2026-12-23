package sqlite

import (
	"context"
	"encoding/json"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite auth and scoped credential behavior", Label("integration"), func() {
	It("validates AuthState security policies and decodes Session/Pairing timestamps and ETags", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		// Invalid pairing expiry (<1)
		f.exec("INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(2,?,'test','2026-12-08T00:00:00Z')", `{"security":{"pairing_expiry_seconds":0}}`)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.AuthState()
			return err
		})).To(MatchError("invalid pairing policy"))

		// Invalid session idle expiry (<1)
		f.exec("INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(3,?,'test','2026-12-08T00:00:00Z')", `{"security":{"pairing_expiry_seconds":300,"session_idle_seconds":0}}`)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.AuthState()
			return err
		})).To(MatchError("invalid session expiry policy"))

		// Valid config + persisted session + pairing + audit event
		f.exec("INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(4,?,'test','2026-12-08T00:00:00Z')", `{"security":{"pairing_expiry_seconds":300}}`)
		created := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
		seen := created.Add(5 * time.Minute)
		f.exec(
			"INSERT INTO device_sessions(session_id,principal_id,library_id,auth_epoch,token_hash,device_label,origin,created_at,last_seen_at,revoked,revision) VALUES(?,?,?,?,?,?,?,?,?,0,3)",
			"sess-1", f.ownerID, f.lib.ID, f.lib.AuthEpoch, "tok-hash", "Mac", "http://127.0.0.1", created.UnixMilli(), seen.UnixMilli(),
		)
		f.exec(
			"INSERT INTO pairings(pairing_id,device_label,origin,created_at,expires_at,state,revision,secret_hash,code_hash,client_hash,auth_epoch,poll_after,consumed) VALUES('pair-1','Phone','http://127.0.0.1',?,?,'pending',2,'s','c','cl',?,?,0)",
			created.UnixMilli(), seen.UnixMilli(), f.lib.AuthEpoch, created.UnixMilli(),
		)

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			st, err := tx.AuthState()
			Expect(err).NotTo(HaveOccurred())
			Expect(st.OwnerID).To(Equal(f.ownerID))
			Expect(st.Settings.PairingExpirySeconds).To(Equal(int64(300)))

			sess, err := tx.SessionByHash("tok-hash")
			Expect(err).NotTo(HaveOccurred())
			Expect(sess.CreatedAt).To(Equal(created))
			Expect(sess.LastSeenAt).To(Equal(seen))

			pair, err := tx.Pairing("pair-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(pair.ETag).To(Equal(`"pairing-pair-1-r2"`))

			return tx.AuthAudit(f.ownerID, "sess-1", "session_revoked")
		})).To(Succeed())

		var auditCount int
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM events WHERE resource_kind='session' AND resource_id='sess-1' AND kind='session.revoked'").Scan(&auditCount)).To(Succeed())
		Expect(auditCount).To(Equal(1))
	})

	It("enforces WorkflowPrincipal and ScopedCredential validation, immutability, and containment guards", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		p1 := f.lib.UnfiledProjectID

		// Non-workflow principal rejected.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: "wp-bad", BindingID: "b-bad", Scope: domain.CredentialScope{Kind: "owner"}})
		})).To(MatchError(domain.ErrInvalidTarget))

		// Inactive principal refuses credential issuance.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
				ID: "wp-inactive", BindingID: "bind-inactive", Active: false, Revision: 1,
				Scope: domain.CredentialScope{Kind: "workflow", Actions: []string{"project.read"}, ProjectIDs: []string{p1}},
			})
		})).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(domain.ScopedCredential{
				ID: "cred-1", PrincipalID: "wp-inactive", TokenHash: "th-1", AuthEpoch: f.lib.AuthEpoch,
				ConfigRevision: 1, Permissions: map[string]int64{p1: 1},
				Scope: domain.CredentialScope{Kind: "workflow", Actions: []string{"project.read"}, ProjectIDs: []string{p1}},
			})
		})).To(MatchError(domain.ErrDenied))

		// MutationProjectID outside ProjectIDs rejected.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(domain.ScopedCredential{
				ID: "cred-bad-mut", PrincipalID: "wp-inactive", TokenHash: "th-mut",
				Scope:             domain.CredentialScope{Kind: "workflow", ProjectIDs: []string{p1}},
				MutationProjectID: "other-project",
			})
		})).To(MatchError(domain.ErrInvalidTarget))

		// Active principal refuses actions outside its allowed scope.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
				ID: "wp-active", BindingID: "bind-active", Active: true, Revision: 1,
				Scope: domain.CredentialScope{Kind: "workflow", Actions: []string{"project.read"}, ProjectIDs: []string{p1}},
			})
		})).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(domain.ScopedCredential{
				ID: "cred-2", PrincipalID: "wp-active", TokenHash: "th-2", AuthEpoch: f.lib.AuthEpoch,
				ConfigRevision: 1, Permissions: map[string]int64{p1: 1},
				Scope: domain.CredentialScope{Kind: "workflow", Actions: []string{"project.write"}, ProjectIDs: []string{p1}},
			})
		})).To(MatchError(domain.ErrDenied))

		// Valid issuance succeeds; immutable drift on existing credential fails with ErrConflict.
		created := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		valid := domain.ScopedCredential{
			ID: "cred-ok", PrincipalID: "wp-active", TokenHash: "th-old", AuthEpoch: f.lib.AuthEpoch,
			ConfigRevision: 1, Permissions: map[string]int64{p1: 1}, CreatedAt: created, Revision: 1,
			Scope: domain.CredentialScope{Kind: "workflow", Actions: []string{"project.read"}, ProjectIDs: []string{p1}},
		}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(valid)
		})).To(Succeed())

		drifted := valid
		drifted.TokenHash = "th-NEW"
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(drifted)
		})).To(MatchError(domain.ErrConflict))

		// Verify stored JSON preserves principal scope cleanly.
		var raw []byte
		Expect(f.db.QueryRowContext(ctx, "SELECT scope FROM scoped_credentials WHERE credential_id='cred-ok'").Scan(&raw)).To(Succeed())
		var decoded map[string]any
		Expect(json.Unmarshal(raw, &decoded)).To(Succeed())
		Expect(decoded["kind"]).To(Equal("workflow"))
	})
})
