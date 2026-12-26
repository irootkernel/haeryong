package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/auth/authtest"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = Describe("sqlite headless retirement rev 35 to rev 36 migration (T-015-02-03, T-015-02-04)", Label("integration"), func() {
	It("revokes active legacy paired sessions, strips retired config keys, preserves retention owner confirmation and data, and allows fresh CLI issuance", func() {
		ctx := context.Background()
		prof, dbPath := buildDatabaseAtRevision(35)
		dataDir := prof.DataDir

		// Seed a realistic rev-35 database directly via openRawDB before opening at rev 36.
		rawDB := openRawDB(dbPath)

		var libID, authEpoch, unfiledProjID, ownerID string
		Expect(rawDB.QueryRowContext(ctx, "SELECT library_id,auth_epoch,unfiled_project_id FROM libraries WHERE singleton=1").Scan(&libID, &authEpoch, &unfiledProjID)).To(Succeed())
		Expect(rawDB.QueryRowContext(ctx, "SELECT principal_id FROM auth_owner WHERE singleton=1").Scan(&ownerID)).To(Succeed())

		// 1. Seed a rev-35 config based on defaults with all 5 retired keys, custom shell_origins, custom port,
		//    and auto_purge_enabled: true with an active owner retention_policy_confirmations row.
		legacyCfg := map[string]any{}
		Expect(json.Unmarshal(app.DefaultConfiguration(), &legacyCfg)).To(Succeed())
		legacyNet := legacyCfg["network"].(map[string]any)
		legacyNet["listener"] = map[string]any{"bind": "127.0.0.1", "port": 9370}
		legacyNet["remote_enabled"] = true
		legacyNet["external_base_url"] = "https://node.private.ts.net:9370"
		legacyNet["allowed_origins"] = []any{"http://127.0.0.1:9370", "https://node.private.ts.net:9370"}
		legacySec := legacyCfg["security"].(map[string]any)
		legacySec["remember_device_default"] = true
		legacySec["pairing_expiry_seconds"] = 300
		legacySec["session_idle_seconds"] = 3600
		legacyCfg["shell_origins"] = []any{
			map[string]any{
				"origin":                "http://127.0.0.1:17425",
				"scope":                 "local",
				"reader_route_template": "/reader/{version_id}",
			},
		}
		legacyCfg["retention"].(map[string]any)["auto_purge_enabled"] = true
		legacyCfgBytes, err := json.Marshal(legacyCfg)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(2,?,?,'2026-12-20T00:00:00Z')",
			string(legacyCfgBytes), ownerID,
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO configuration_plans(plan_id,principal_id,base_revision,expires_at,value) VALUES('plan-ret-35',?,1,'2026-12-21T00:00:00Z',?)",
			ownerID, []byte(`{}`),
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO retention_policy_confirmations(config_revision,plan_id,owner_principal_id,confirmed_at) VALUES(2,'plan-ret-35',?,'2026-12-20T00:00:01Z')",
			ownerID,
		)
		Expect(err).NotTo(HaveOccurred())

		// 2. Seed an active paired session, an already-revoked session, and a pending pairing.
		activeRawToken, err := sec.Secret()
		Expect(err).NotTo(HaveOccurred())
		activeHash := sec.Verifier("session", activeRawToken)
		nowMS := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC).UnixMilli()
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO device_sessions(session_id,principal_id,library_id,auth_epoch,token_hash,device_label,origin,created_at,last_seen_at,revoked,revision) VALUES(?,?,?,?,?,?,?,?,?,0,1)",
			"sess-active-35", ownerID, libID, authEpoch, activeHash, "Safari Mac", "http://127.0.0.1:9370", nowMS, nowMS,
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO device_sessions(session_id,principal_id,library_id,auth_epoch,token_hash,device_label,origin,created_at,last_seen_at,revoked,revision) VALUES(?,?,?,?,?,?,?,?,?,1,2)",
			"sess-revoked-35", ownerID, libID, authEpoch, "already-revoked-hash", "Old iPad", "http://127.0.0.1:9370", nowMS, nowMS,
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO pairings(pairing_id,device_label,origin,created_at,expires_at,state,revision,secret_hash,code_hash,client_hash,auth_epoch,poll_after,consumed) VALUES('pair-pending-35','Phone','http://127.0.0.1:9370',?,?,'pending',1,'sh','ch','cl',?,?,0)",
			nowMS, nowMS+300_000, authEpoch, nowMS,
		)
		Expect(err).NotTo(HaveOccurred())

		// 3. Seed a published document & version to verify zero data loss.
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO documents(document_id,project_id,title,lifecycle,latest_version_id,revision) VALUES('doc-35',?,'Retained Doc','active',NULL,1)",
			unfiledProjID,
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO content_sets(content_set_id,payload_sha256,sealed) VALUES('cs-35',?,1)",
			app.EmptyInventorySHA256,
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO document_versions(version_id,document_id,sequence,content_set_id,title_snapshot,viewer_profile,source_basis) VALUES('ver-35','doc-35',1,'cs-35','Retained Ver','html_js_v1','unverified')",
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx, "UPDATE documents SET latest_version_id='ver-35' WHERE document_id='doc-35'")
		Expect(err).NotTo(HaveOccurred())
		Expect(rawDB.Close()).To(Succeed())

		// 4. Open through Store.Prepare -> runs rev 35 -> 36 migration with pre-migration snapshot.
		store := New(nil)
		state, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())
		defer func() { _ = closer() }()

		health, err := store.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(health.Library.SchemaRevision).To(Equal(36))

		// Verify pre-migration snapshot was created.
		snaps, err := filepath.Glob(filepath.Join(dataDir, "storage", "pre-migration-*.sqlite"))
		Expect(err).NotTo(HaveOccurred())
		Expect(snaps).NotTo(BeEmpty())

		// 5. Verify active pre-migration session was revoked with explicit reason & preserved in history.
		authSvc := appauth.New(store)
		_, err = authSvc.Authenticate(ctx, activeRawToken)
		Expect(errors.Is(err, sec.ErrRevoked)).To(BeTrue())

		var sessions []domain.Session
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			sessions, e = tx.Sessions()
			return e
		})).To(Succeed())
		byID := map[string]domain.Session{}
		for _, s := range sessions {
			byID[s.ID] = s
		}
		Expect(byID).To(HaveKey("sess-active-35"))
		Expect(byID["sess-active-35"].Revoked).To(BeTrue())
		Expect(byID["sess-active-35"].SessionKind).To(Equal("legacy_paired"))
		Expect(byID["sess-active-35"].RevocationReason).To(Equal("retired_legacy_paired_session_epic_015"))
		Expect(byID["sess-active-35"].RevokedAt).NotTo(BeNil())

		Expect(byID).To(HaveKey("sess-revoked-35"))
		Expect(byID["sess-revoked-35"].Revoked).To(BeTrue())
		Expect(byID["sess-revoked-35"].SessionKind).To(Equal("legacy_paired"))

		// Pending pairing expired.
		var pairingState string
		Expect(store.db.QueryRowContext(ctx, "SELECT state FROM pairings WHERE pairing_id='pair-pending-35'").Scan(&pairingState)).To(Succeed())
		Expect(pairingState).To(Equal("expired"))

		// 6. Verify retired keys were stripped into rev 3 while keeping all other settings verbatim.
		cfg, err := store.Configuration(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Revision).To(Equal(int64(3)))
		Expect(cfg.Actor).To(Equal(ownerID))
		decoded, err := appconfig.Decode(strings.NewReader(string(cfg.Value)), "json")
		Expect(err).NotTo(HaveOccurred())
		Expect(appconfig.Validate(decoded)).To(Succeed())
		netMap := decoded["network"].(map[string]any)
		Expect(netMap).NotTo(HaveKey("remote_enabled"))
		Expect(netMap).NotTo(HaveKey("external_base_url"))
		Expect(netMap).NotTo(HaveKey("allowed_origins"))
		Expect(netMap["listener"].(map[string]any)["port"]).To(Equal(json.Number("9370")))
		secMap := decoded["security"].(map[string]any)
		Expect(secMap).NotTo(HaveKey("remember_device_default"))
		Expect(secMap).NotTo(HaveKey("pairing_expiry_seconds"))
		Expect(secMap["session_idle_seconds"]).To(Equal(json.Number("3600")))
		Expect(decoded["shell_origins"]).To(HaveLen(1))

		// 7. CRITICAL (te-02): active owner retention_policy_confirmations MUST carry forward!
		var retPolicy domain.ConfirmedRetentionEvaluation
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			retPolicy, e = tx.ConfirmedRetentionPolicy()
			return e
		})).To(Succeed())
		Expect(retPolicy.Authorized).To(BeTrue(), "rev 35 -> 36 migration must not silently disable active auto-purge owner confirmation")
		Expect(retPolicy.ConfigRevision).To(Equal(int64(3)))
		Expect(retPolicy.OwnerPrincipalID).To(Equal(ownerID))

		// 8. Visible config_migration_notice persisted in resource_revisions.
		cfgSvc := appconfig.New(store, authSvc, nil)
		notices, err := cfgSvc.MigrationNotices(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(notices).To(HaveLen(1))
		rawNotice, err := json.Marshal(notices[0])
		Expect(err).NotTo(HaveOccurred())
		Expect(string(rawNotice)).To(ContainSubstring("network.remote_enabled"))
		Expect(string(rawNotice)).To(ContainSubstring("security.pairing_expiry_seconds"))
		Expect(string(rawNotice)).To(ContainSubstring(`"had_remote_enabled":true`))

		// 9. Preserved documents and versions remain intact.
		doc, err := store.Document(ctx, "doc-35")
		Expect(err).NotTo(HaveOccurred())
		Expect(doc.Title).To(Equal("Retained Doc"))
		Expect(doc.LatestVersionID).To(Equal("ver-35"))

		// 10. Fresh local-control CLI owner issuance succeeds after all legacy sessions were revoked.
		issued, err := authtest.IssueOwner(ctx, authSvc, "http://127.0.0.1:9370", "haeryong-cli")
		Expect(err).NotTo(HaveOccurred())
		Expect(issued.Session.SessionKind).To(BeEmpty(), "wire Session omits internal session_kind for Option A schema compatibility")
		authed, err := authSvc.Authenticate(ctx, issued.Token)
		Expect(err).NotTo(HaveOccurred())
		Expect(authed.ID).To(Equal(issued.Session.ID))
		Expect(authed.SessionKind).To(Equal("cli_local"))
	})

	It("upgrades an in-flight rev-35 staged copy snapshot cleanly to rev 36 for backup/export resumption", func() {
		ctx := context.Background()
		prof, dbPath := buildDatabaseAtRevision(35)

		rawDB := openRawDB(dbPath)
		var libID, authEpoch, unfiledProjID, ownerID string
		Expect(rawDB.QueryRowContext(ctx, "SELECT library_id,auth_epoch,unfiled_project_id FROM libraries WHERE singleton=1").Scan(&libID, &authEpoch, &unfiledProjID)).To(Succeed())
		Expect(rawDB.QueryRowContext(ctx, "SELECT principal_id FROM auth_owner WHERE singleton=1").Scan(&ownerID)).To(Succeed())

		legacyCfg := map[string]any{}
		Expect(json.Unmarshal(app.DefaultConfiguration(), &legacyCfg)).To(Succeed())
		legacyCfg["network"].(map[string]any)["remote_enabled"] = true
		legacyCfg["network"].(map[string]any)["external_base_url"] = "https://legacy.private.ts.net:9270"
		legacyCfg["network"].(map[string]any)["allowed_origins"] = []any{"http://127.0.0.1:9270"}
		legacyCfg["security"].(map[string]any)["remember_device_default"] = true
		legacyCfg["security"].(map[string]any)["pairing_expiry_seconds"] = 300
		legacyBytes, err := json.Marshal(legacyCfg)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO config_revisions(config_revision,validated_json,actor,created_at) VALUES(2,?,?,'2026-12-20T00:00:00Z')",
			string(legacyBytes), ownerID,
		)
		Expect(err).NotTo(HaveOccurred())
		_, err = rawDB.ExecContext(ctx,
			"INSERT INTO documents(document_id,project_id,title,lifecycle,latest_version_id,revision) VALUES('doc-copy-35',?,'Staged Copy Doc','active',NULL,1)",
			unfiledProjID,
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(rawDB.Close()).To(Succeed())

		Expect(UpgradeStagedCopyDatabase(ctx, dbPath, prof.LibraryID, prof.ProfileID)).To(Succeed())
		Expect(CheckCopyDatabase(ctx, dbPath)).To(Succeed())

		lib, err := CopyLibrary(ctx, dbPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(lib.SchemaRevision).To(Equal(SchemaRevision))
		Expect(lib.ID).To(Equal(libID))

		Expect(SanitizeCopyDatabase(ctx, dbPath)).To(Succeed())
		Expect(CheckCopyDatabase(ctx, dbPath)).To(Succeed())

		upgradedDB := openRawDB(dbPath)
		defer upgradedDB.Close()
		var latestRaw []byte
		Expect(upgradedDB.QueryRowContext(ctx, "SELECT validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1").Scan(&latestRaw)).To(Succeed())
		Expect(string(latestRaw)).NotTo(ContainSubstring("remote_enabled"))
		Expect(string(latestRaw)).NotTo(ContainSubstring("pairing_expiry_seconds"))
		var docTitle string
		Expect(upgradedDB.QueryRowContext(ctx, "SELECT title FROM documents WHERE document_id='doc-copy-35'").Scan(&docTitle)).To(Succeed())
		Expect(docTitle).To(Equal("Staged Copy Doc"))
	})
})
