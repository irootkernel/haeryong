package sqlite

import (
	"context"
	"errors"
)

// Keep the exact column declaration shared by migration and startup validation.
const providerIDColumn = `provider_id TEXT NOT NULL DEFAULT ''`
const providerNeutralMigration = "ALTER TABLE provider_attempts ADD COLUMN " + providerIDColumn + ";\n" +
	"UPDATE provider_attempts SET provider_id = COALESCE((SELECT json_extract(value, '$.provider') FROM provider_transport WHERE provider_transport.attempt_id = provider_attempts.attempt_id), '') WHERE provider_id = '';\n"

func (s *Store) validateProviderNeutralDeclarations(ctx context.Context) error {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema
		WHERE name='provider_attempts' AND type='table' AND instr(sql, ?) > 0`, providerIDColumn).Scan(&count)
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("invalid provider neutral schema declaration")
	}
	return nil
}
