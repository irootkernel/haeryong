package sqlite

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("sqlite schema declaration and table validation on real SQLite", Label("integration"), func() {
	It("validateDDL accepts matching declarations and rejects missing or altered declarations", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		Expect(f.store.validateDDL(ctx, cockpitAuditMigration, "cockpit request audit")).To(Succeed())

		f.exec("DROP INDEX cockpit_request_audit_age")
		f.exec("DROP TABLE cockpit_request_audit")
		Expect(f.store.validateDDL(ctx, cockpitAuditMigration, "cockpit request audit")).To(MatchError("missing cockpit request audit schema declaration"))

		f.exec("CREATE TABLE cockpit_request_audit(request_id TEXT PRIMARY KEY)")
		Expect(f.store.validateDDL(ctx, cockpitAuditMigration, "cockpit request audit")).To(MatchError("changed cockpit request audit schema declaration"))
	})

	It("validateColumnExists and validateTables detect real missing columns, unknown tables, and partial schemas", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		Expect(f.store.validateColumnExists(ctx, "jobs", "finished_at")).To(Succeed())
		Expect(f.store.validateColumnExists(ctx, "jobs", "nonexistent_col")).To(MatchError("missing column jobs.nonexistent_col"))

		Expect(f.store.validateTables(ctx, SchemaRevision)).To(Succeed())

		f.exec("CREATE TABLE unexpected_rogue_table(id TEXT PRIMARY KEY)")
		Expect(f.store.validateTables(ctx, SchemaRevision)).To(MatchError("unknown database schema table or type"))
		f.exec("DROP TABLE unexpected_rogue_table")

		f.exec("DROP TABLE cockpit_request_audit")
		Expect(f.store.validateTables(ctx, SchemaRevision)).To(MatchError("partial database schema"))
	})

	It("validateCopyDeclarations detects real missing and altered copy_sets DDL", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()

		Expect(f.store.validateCopyDeclarations(ctx)).To(Succeed())

		f.exec("DROP TABLE copy_sets")
		Expect(f.store.validateCopyDeclarations(ctx)).To(MatchError("missing copy schema declaration"))

		f.exec("CREATE TABLE copy_sets(set_id TEXT PRIMARY KEY)")
		Expect(f.store.validateCopyDeclarations(ctx)).To(MatchError("changed copy schema declaration"))
	})
})
