package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"time"
)

const headlessRetirementMigration = `
ALTER TABLE device_sessions ADD COLUMN session_kind TEXT NOT NULL DEFAULT 'legacy_paired' CHECK(session_kind IN ('legacy_paired','cli_local'));
ALTER TABLE device_sessions ADD COLUMN revocation_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE device_sessions ADD COLUMN revoked_at TEXT;
`

const (
	LegacyPairedSessionKind      = "legacy_paired"
	CLILocalSessionKind          = "cli_local"
	RetiredLegacySessionReason   = "retired_legacy_paired_session_epic_015"
	ConfigMigrationNoticeKind    = "config_migration_notice"
	ConfigMigrationNoticeEPIC015 = "epic-015-task-02"
)

func (s *Store) validateHeadlessRetirementDeclarations(ctx context.Context) error {
	for _, col := range []string{"session_kind", "revocation_reason", "revoked_at"} {
		if err := s.validateColumnExists(ctx, "device_sessions", col); err != nil {
			return err
		}
	}
	return nil
}

// migrateHeadlessRetirement runs atomically inside the rev 35 -> 36 migration
// transaction:
//  1. Revokes all active pre-migration paired device_sessions with honest
//     session_kind='legacy_paired' and revocation_reason='retired_legacy_paired_session_epic_015',
//     retaining every row in session history.
//  2. Expires unconsumed pending/approved pairings rows while retaining history.
//  3. Strips retired browser-only & EPIC-017 Tailscale keys from the latest
//     config_revisions row without altering any other setting, carrying forward
//     active owner retention_policy_confirmations & owner actor in the same
//     transaction so auto-purge continuity is preserved.
//  4. Persists a visible config_migration_notice row in resource_revisions when
//     any legacy key, session, or pairing was retired.
func migrateHeadlessRetirement(ctx context.Context, tx *sql.Tx) error {
	nowStamp := time.Now().UTC().Format(time.RFC3339Nano)

	res, err := tx.ExecContext(
		ctx,
		`UPDATE device_sessions SET revoked=1, revocation_reason=?, revoked_at=?, revision=revision+1 WHERE revoked=0`,
		RetiredLegacySessionReason, nowStamp,
	)
	if err != nil {
		return err
	}
	revokedSessions, _ := res.RowsAffected()

	pairRes, err := tx.ExecContext(
		ctx,
		`UPDATE pairings SET state='expired', consumed=1, revision=revision+1 WHERE consumed=0 AND state IN ('pending','approved')`,
	)
	if err != nil {
		return err
	}
	expiredPairings, _ := pairRes.RowsAffected()

	var latestRev int64
	var latestRaw []byte
	var latestActor string
	err = tx.QueryRowContext(
		ctx,
		`SELECT config_revision, validated_json, actor FROM config_revisions ORDER BY config_revision DESC LIMIT 1`,
	).Scan(&latestRev, &latestRaw, &latestActor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	var cfg map[string]any
	dec := json.NewDecoder(bytes.NewReader(latestRaw))
	dec.UseNumber()
	if err := dec.Decode(&cfg); err != nil {
		return err
	}

	removedKeys := []string{}
	hadRemoteEnabled := false

	if network, ok := cfg["network"].(map[string]any); ok {
		if network["remote_enabled"] == true {
			hadRemoteEnabled = true
		}
		for _, k := range []string{"remote_enabled", "external_base_url", "allowed_origins"} {
			if _, exists := network[k]; exists {
				delete(network, k)
				removedKeys = append(removedKeys, "network."+k)
			}
		}
	}
	if security, ok := cfg["security"].(map[string]any); ok {
		for _, k := range []string{"remember_device_default", "pairing_expiry_seconds"} {
			if _, exists := security[k]; exists {
				delete(security, k)
				removedKeys = append(removedKeys, "security."+k)
			}
		}
	}
	sort.Strings(removedKeys)

	if len(removedKeys) > 0 {
		stripped, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		nextRev := latestRev + 1
		nextActor := "migration_epic_015_headless"

		// Preserve active retention owner confirmation continuity across the
		// automated rev 35 -> 36 config strip in the same transaction.
		var ownerID string
		ownerErr := tx.QueryRowContext(ctx, `SELECT principal_id FROM auth_owner WHERE singleton=1`).Scan(&ownerID)
		var carryPlanID, carryOwnerID, carryConfirmedAt string
		carryConfirm := false
		if ownerErr == nil && ownerID != "" && latestActor == ownerID {
			cErr := tx.QueryRowContext(
				ctx,
				`SELECT plan_id, owner_principal_id, confirmed_at FROM retention_policy_confirmations WHERE config_revision=? AND owner_principal_id=?`,
				latestRev, ownerID,
			).Scan(&carryPlanID, &carryOwnerID, &carryConfirmedAt)
			if cErr == nil {
				carryConfirm = true
				nextActor = ownerID
			} else if !errors.Is(cErr, sql.ErrNoRows) {
				return cErr
			}
		} else if ownerErr != nil && !errors.Is(ownerErr, sql.ErrNoRows) {
			return ownerErr
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO config_revisions(config_revision, validated_json, actor, created_at) VALUES(?,?,?,?)`,
			nextRev, stripped, nextActor, nowStamp,
		); err != nil {
			return err
		}
		if carryConfirm {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO retention_policy_confirmations(config_revision, plan_id, owner_principal_id, confirmed_at) VALUES(?,?,?,?)`,
				nextRev, carryPlanID, carryOwnerID, carryConfirmedAt,
			); err != nil {
				return err
			}
		}
	}

	if len(removedKeys) > 0 || revokedSessions > 0 || expiredPairings > 0 {
		notice, err := json.Marshal(map[string]any{
			"id":                      ConfigMigrationNoticeEPIC015,
			"migrated_at":             nowStamp,
			"reason":                  "retired_trusted_ui_and_browser_config_epic_015",
			"removed_keys":            removedKeys,
			"had_remote_enabled":      hadRemoteEnabled,
			"revoked_legacy_sessions": revokedSessions,
			"expired_pairings":        expiredPairings,
			"guidance":                "Trusted web UI, Browser Connect pairing, and Haeryong-hosted Tailscale management exposure were retired in EPIC-015 (TASK-015-02). Re-authenticate CLI clients via `haeryong auth connect`; use Gul for interactive UI and remote gateway.",
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO resource_revisions(resource_kind, resource_id, revision, value) VALUES(?,?,1,?) ON CONFLICT(resource_kind, resource_id) DO UPDATE SET revision=resource_revisions.revision+1, value=excluded.value`,
			ConfigMigrationNoticeKind, ConfigMigrationNoticeEPIC015, notice,
		); err != nil {
			return err
		}

		var libID, streamEpoch string
		if err := tx.QueryRowContext(ctx, `SELECT library_id, stream_epoch FROM libraries WHERE singleton=1`).Scan(&libID, &streamEpoch); err == nil {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO events(stream_epoch, resource_kind, resource_id, kind, revision, body) VALUES(?,?,?,?,?,?)`,
				streamEpoch, "library", libID, "library.invalidated", 1, notice,
			); err != nil {
				return err
			}
		}
	}
	return nil
}
