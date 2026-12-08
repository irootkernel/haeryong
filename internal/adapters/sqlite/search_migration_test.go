package sqlite

import (
	"context"
	"database/sql"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite schema declaration and table validation contracts", Label("unit"), func() {
	It("validateDDL accepts normalized matching DDL and rejects missing or altered declarations", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		stmts := regexp.MustCompile(`(?s)CREATE (TABLE|(?:UNIQUE )?INDEX) ([a-z_]+).*?;`).FindAllStringSubmatch(cockpitAuditMigration, -1)
		Expect(stmts).To(HaveLen(2))

		// Normalized match succeeds (whitespace differences and missing trailing semicolon tolerated)
		for _, m := range stmts {
			kind := strings.ToLower(m[1])
			mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type=\? AND name=\?`).
				WithArgs(kind, m[2]).
				WillReturnRows(sqlmock.NewRows("sql").AddRow("  " + strings.TrimSuffix(strings.TrimSpace(m[0]), ";") + "  "))
		}
		Expect(store.validateDDL(ctx, cockpitAuditMigration, "cockpit request audit")).To(Succeed())

		// Missing declaration fails
		mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type=\? AND name=\?`).
			WithArgs("table", stmts[0][2]).WillReturnError(sql.ErrNoRows)
		Expect(store.validateDDL(ctx, cockpitAuditMigration, "cockpit request audit")).To(MatchError("missing cockpit request audit schema declaration"))

		// Altered declaration fails
		mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type=\? AND name=\?`).
			WithArgs("table", stmts[0][2]).
			WillReturnRows(sqlmock.NewRows("sql").AddRow("CREATE TABLE cockpit_request_audit(request_id TEXT PRIMARY KEY)"))
		Expect(store.validateDDL(ctx, cockpitAuditMigration, "cockpit request audit")).To(MatchError("changed cockpit request audit schema declaration"))

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("validateColumnExists and validateTables detect missing columns, unknown tables, and partial schemas", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// validateColumnExists finds matching column and rejects missing column
		mock.ExpectQuery(`PRAGMA table_info\(jobs\)`).
			WillReturnRows(sqlmock.NewRows("cid", "name", "type", "notnull", "dflt", "pk").
				AddRow(0, "job_id", "TEXT", 1, nil, 1).
				AddRow(1, "finished_at", "TEXT", 0, nil, 0))
		Expect(store.validateColumnExists(ctx, "jobs", "finished_at")).To(Succeed())

		mock.ExpectQuery(`PRAGMA table_info\(jobs\)`).
			WillReturnRows(sqlmock.NewRows("cid", "name", "type", "notnull", "dflt", "pk").
				AddRow(0, "job_id", "TEXT", 1, nil, 1))
		Expect(store.validateColumnExists(ctx, "jobs", "finished_at")).To(MatchError("missing column jobs.finished_at"))

		// validateTables rejects unknown table and partial table set
		mock.ExpectQuery(`PRAGMA table_list`).
			WillReturnRows(sqlmock.NewRows("schema", "name", "type", "ncol", "wr", "strict").
				AddRow("main", "sqlite_sequence", "table", 2, 0, 0).
				AddRow("main", "unexpected_rogue_table", "table", 1, 0, 0))
		Expect(store.validateTables(ctx, 1)).To(MatchError("unknown database schema table or type"))

		mock.ExpectQuery(`PRAGMA table_list`).
			WillReturnRows(sqlmock.NewRows("schema", "name", "type", "ncol", "wr", "strict").
				AddRow("main", "libraries", "table", 8, 0, 0))
		Expect(store.validateTables(ctx, 1)).To(MatchError("partial database schema"))

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("validateCopyDeclarations rejects missing and altered copy schema declarations", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type=\? AND name=\?`).
			WithArgs("table", "copy_sets").WillReturnError(sql.ErrNoRows)
		Expect(store.validateCopyDeclarations(ctx)).To(MatchError("missing copy schema declaration"))

		mock.ExpectQuery(`SELECT sql FROM sqlite_master WHERE type=\? AND name=\?`).
			WithArgs("table", "copy_sets").
			WillReturnRows(sqlmock.NewRows("sql").AddRow("CREATE TABLE copy_sets(set_id TEXT PRIMARY KEY)"))
		Expect(store.validateCopyDeclarations(ctx)).To(MatchError("changed copy schema declaration"))

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
