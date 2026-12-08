package sqlite

import (
	"context"
	"database/sql"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite auth and scoped credential contracts", Label("unit"), func() {
	It("validates AuthState security policies and decodes Session/Pairing timestamps and ETags", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// Invalid pairing expiry (<1)
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT library_id,auth_epoch,principal_id FROM libraries,auth_owner`).
			WillReturnRows(sqlmock.NewRows("lib", "epoch", "owner").AddRow("lib-1", "ae-1", "owner-1"))
		mock.ExpectQuery(`SELECT validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).
			WillReturnRows(sqlmock.NewRows("cfg").AddRow([]byte(`{"security":{"pairing_expiry_seconds":0}}`)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.AuthState()
			return err
		})).To(MatchError("invalid pairing policy"))

		// Invalid session idle expiry (<1)
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT library_id,auth_epoch,principal_id FROM libraries,auth_owner`).
			WillReturnRows(sqlmock.NewRows("lib", "epoch", "owner").AddRow("lib-1", "ae-1", "owner-1"))
		mock.ExpectQuery(`SELECT validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).
			WillReturnRows(sqlmock.NewRows("cfg").AddRow([]byte(`{"security":{"pairing_expiry_seconds":300,"session_idle_seconds":0}}`)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.AuthState()
			return err
		})).To(MatchError("invalid session expiry policy"))

		// Valid AuthState + SessionByHash + Pairing + AuthAudit event mapping
		created := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
		seen := created.Add(5 * time.Minute)
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT library_id,auth_epoch,principal_id FROM libraries,auth_owner`).
			WillReturnRows(sqlmock.NewRows("lib", "epoch", "owner").AddRow("lib-1", "ae-1", "owner-1"))
		mock.ExpectQuery(`SELECT validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).
			WillReturnRows(sqlmock.NewRows("cfg").AddRow([]byte(`{"security":{"pairing_expiry_seconds":300}}`)))
		mock.ExpectQuery(`SELECT session_id,principal_id,library_id,auth_epoch,token_hash,device_label,origin,created_at,last_seen_at,revoked,revision FROM device_sessions WHERE token_hash=\?`).
			WithArgs("tok-hash").
			WillReturnRows(sqlmock.NewRows("id", "p", "l", "ae", "th", "dl", "o", "c", "ls", "rev", "r").
				AddRow("sess-1", "owner-1", "lib-1", "ae-1", "tok-hash", "Mac", "http://127.0.0.1", created.UnixMilli(), seen.UnixMilli(), false, int64(3)))
		mock.ExpectQuery(`SELECT pairing_id,device_label,origin,created_at,expires_at,state,revision,secret_hash,code_hash,client_hash,auth_epoch,poll_after,consumed FROM pairings WHERE pairing_id=\?`).
			WithArgs("pair-1").
			WillReturnRows(sqlmock.NewRows("id", "dl", "o", "c", "e", "st", "r", "sh", "ch", "clh", "ae", "pa", "con").
				AddRow("pair-1", "Phone", "http://127.0.0.1", created.UnixMilli(), seen.UnixMilli(), "pending", int64(2), "s", "c", "cl", "ae-1", created.UnixMilli(), false))
		mock.ExpectQuery(`SELECT session_id,principal_id,library_id,auth_epoch,token_hash,device_label,origin,created_at,last_seen_at,revoked,revision FROM device_sessions WHERE session_id=\?`).
			WithArgs("sess-1").
			WillReturnRows(sqlmock.NewRows("id", "p", "l", "ae", "th", "dl", "o", "c", "ls", "rev", "r").
				AddRow("sess-1", "owner-1", "lib-1", "ae-1", "tok-hash", "Mac", "http://127.0.0.1", created.UnixMilli(), seen.UnixMilli(), true, int64(4)))
		mock.ExpectExec(`INSERT INTO events\(stream_epoch,resource_kind,resource_id,kind,revision,body,created_at\)`).
			WithArgs("session", "sess-1", "session.revoked", int64(4), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(1, 1)
		mock.ExpectCommit()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			st, err := tx.AuthState()
			Expect(err).NotTo(HaveOccurred())
			Expect(st.OwnerID).To(Equal("owner-1"))
			Expect(st.Settings.PairingExpirySeconds).To(Equal(int64(300)))

			sess, err := tx.SessionByHash("tok-hash")
			Expect(err).NotTo(HaveOccurred())
			Expect(sess.CreatedAt).To(Equal(created))
			Expect(sess.LastSeenAt).To(Equal(seen))

			pair, err := tx.Pairing("pair-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(pair.ETag).To(Equal(`"pairing-pair-1-r2"`))

			return tx.AuthAudit("owner-1", "sess-1", "session_revoked")
		})).To(Succeed())

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("enforces WorkflowPrincipal and ScopedCredential validation, immutability, and containment guards", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// decodeCredentialScope roundtrips hidden MutationProjectID
		var decoded domain.ScopedCredential
		Expect(decodeCredentialScope([]byte(`{"kind":"workflow","project_ids":["p1"],"mutation_project_id":"p1"}`), &decoded)).To(Succeed())
		Expect(decoded.Scope.Kind).To(Equal("workflow"))
		Expect(decoded.MutationProjectID).To(Equal("p1"))

		// PutWorkflowPrincipal rejects non-workflow or missing ID before SQL
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: "wp-1", BindingID: "b-1", Scope: domain.CredentialScope{Kind: "owner"}})
		})).To(MatchError(domain.ErrInvalidTarget))

		// PutScopedCredential rejects MutationProjectID outside ProjectIDs before SQL
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(domain.ScopedCredential{
				ID: "cred-1", PrincipalID: "wp-1", TokenHash: "th-1",
				Scope:             domain.CredentialScope{Kind: "workflow", ProjectIDs: []string{"p1"}},
				MutationProjectID: "p2",
			})
		})).To(MatchError(domain.ErrInvalidTarget))

		// PutScopedCredential rejects inactive WorkflowPrincipal with ErrDenied
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT token_hash FROM scoped_credentials WHERE credential_id=\?`).
			WithArgs("cred-1").WillReturnError(sql.ErrNoRows)
		mock.ExpectQuery(`SELECT principal_id,binding_id,active,scope,revision FROM workflow_principals WHERE principal_id=\?`).
			WithArgs("wp-1").WillReturnRows(sqlmock.NewRows("id", "b", "act", "sc", "rev").
			AddRow("wp-1", "bind-1", false, []byte(`{"kind":"workflow","actions":["project.read"],"project_ids":["p1"]}`), int64(1)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(domain.ScopedCredential{
				ID: "cred-1", PrincipalID: "wp-1", TokenHash: "th-1", AuthEpoch: "ae-1",
				Scope: domain.CredentialScope{Kind: "workflow", Actions: []string{"project.read"}, ProjectIDs: []string{"p1"}},
			})
		})).To(MatchError(domain.ErrDenied))

		// PutScopedCredential rejects action outside principal's allowed actions
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT token_hash FROM scoped_credentials WHERE credential_id=\?`).
			WithArgs("cred-2").WillReturnError(sql.ErrNoRows)
		mock.ExpectQuery(`SELECT principal_id,binding_id,active,scope,revision FROM workflow_principals WHERE principal_id=\?`).
			WithArgs("wp-1").WillReturnRows(sqlmock.NewRows("id", "b", "act", "sc", "rev").
			AddRow("wp-1", "bind-1", true, []byte(`{"kind":"workflow","actions":["project.read"],"project_ids":["p1"]}`), int64(1)))
		mock.ExpectQuery(`SELECT library_id,auth_epoch,principal_id FROM libraries,auth_owner`).
			WillReturnRows(sqlmock.NewRows("lib", "ae", "owner").AddRow("lib-1", "ae-1", "owner-1"))
		mock.ExpectQuery(`SELECT validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).
			WillReturnRows(sqlmock.NewRows("cfg").AddRow([]byte(`{"security":{"pairing_expiry_seconds":300}}`)))
		mock.ExpectQuery(`SELECT max\(config_revision\) FROM config_revisions`).
			WillReturnRows(sqlmock.NewRows("rev").AddRow(int64(5)))
		mock.ExpectQuery(`SELECT name,lifecycle,revision,permissions_revision FROM projects WHERE project_id=\?`).
			WithArgs("p1").WillReturnRows(sqlmock.NewRows("n", "l", "r", "pr").AddRow("Proj", "active", int64(1), int64(2)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(domain.ScopedCredential{
				ID: "cred-2", PrincipalID: "wp-1", TokenHash: "th-2", AuthEpoch: "ae-1",
				ConfigRevision: 5, Permissions: map[string]int64{"p1": 2},
				Scope: domain.CredentialScope{Kind: "workflow", Actions: []string{"project.write"}, ProjectIDs: []string{"p1"}},
			})
		})).To(MatchError(domain.ErrDenied))

		// PutScopedCredential rejects immutable field drift on existing credential with ErrConflict
		created := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT token_hash FROM scoped_credentials WHERE credential_id=\?`).
			WithArgs("cred-1").WillReturnRows(sqlmock.NewRows("th").AddRow("th-old"))
		mock.ExpectQuery(`SELECT credential_id,principal_id,token_hash,auth_epoch,scope,permissions,config_revision,created_at,expires_at,revoked,revision FROM scoped_credentials WHERE token_hash=\?`).
			WithArgs("th-old").WillReturnRows(sqlmock.NewRows("id", "p", "th", "ae", "sc", "perm", "cr", "ca", "ea", "rev", "r").
			AddRow("cred-1", "wp-1", "th-old", "ae-1", []byte(`{"kind":"workflow","project_ids":["p1"]}`), []byte(`{"p1":1}`), int64(5), created.UnixMilli(), nil, false, int64(1)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutScopedCredential(domain.ScopedCredential{
				ID: "cred-1", PrincipalID: "wp-1", TokenHash: "th-NEW", AuthEpoch: "ae-1",
				ConfigRevision: 5, Permissions: map[string]int64{"p1": 1}, CreatedAt: created,
				Scope: domain.CredentialScope{Kind: "workflow", ProjectIDs: []string{"p1"}},
			})
		})).To(MatchError(domain.ErrConflict))

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
