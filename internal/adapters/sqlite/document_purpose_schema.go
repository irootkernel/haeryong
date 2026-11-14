package sqlite

import (
	"context"
	"errors"
	"strings"
)

// Version properties are admission snapshots. Legacy rows remain NULL rather
// than deriving classifications or project names from current mutable records.
const documentPurposeMigration = `
ALTER TABLE document_versions ADD COLUMN document_purpose TEXT CHECK(document_purpose IN ('plan','result_report','decision_request','investigation','explanation'));
ALTER TABLE document_versions ADD COLUMN project_name_snapshot TEXT;
`

func (s *Store) validateDocumentPurposeDeclarations(ctx context.Context) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('document_versions') WHERE name IN ('document_purpose','project_name_snapshot') AND type='TEXT' AND "notnull"=0 AND dflt_value IS NULL`).Scan(&count); err != nil {
		return err
	}
	var ddl string
	if count != 2 {
		return errors.New("missing document purpose schema declaration")
	}
	if err := s.db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE name='document_versions' AND type='table'`).Scan(&ddl); err != nil {
		return err
	}
	if !strings.Contains(ddl, "CHECK(document_purpose IN ('plan','result_report','decision_request','investigation','explanation'))") {
		return errors.New("changed document purpose schema declaration")
	}
	return nil
}
