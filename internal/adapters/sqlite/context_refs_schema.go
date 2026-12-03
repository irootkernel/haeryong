package sqlite

import (
	"context"
	"errors"
)

// Keep the exact column declaration shared by migration and startup validation.
const contextRefsColumn = `context_refs TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(context_refs) AND json_type(context_refs)='array')`
const contextRefsMigration = "ALTER TABLE import_intents ADD COLUMN " + contextRefsColumn + ";\n" +
	"ALTER TABLE document_versions ADD COLUMN " + contextRefsColumn + ";\n" +
	"ALTER TABLE jobs ADD COLUMN " + contextRefsColumn + ";\n"

func (s *Store) validateContextRefsDeclarations(ctx context.Context) error {
	for _, table := range []string{"import_intents", "document_versions", "jobs"} {
		var count int
		err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema
			WHERE name=? AND type='table' AND instr(sql, ?) > 0`, table, contextRefsColumn).Scan(&count)
		if err != nil {
			return err
		}
		if count != 1 {
			return errors.New("invalid context refs schema declaration")
		}
	}
	return nil
}
