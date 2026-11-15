package sqlite

import (
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = It("Task01102 AWM01 populated schema26 upgrade preserves immutable versions and rolls back all new authoring tables together", Label("persistence"), func() {
	_, writer := profile(GinkgoT())
	manifest, hash := referenceSchema8(writer)
	db := readDB(GinkgoT(), writer.Profile)
	for n := 8; n < 26; n++ {
		_, e := db.Exec(migrations[n])
		Expect(e).To(Succeed())
		_, e = db.Exec("INSERT INTO schema_migrations VALUES(?,?,?)", n+1, digest([]byte(migrations[n])), nowStamp())
		Expect(e).To(Succeed())
	}
	_, e := db.Exec("UPDATE libraries SET schema_revision=26;PRAGMA user_version=26")
	Expect(e).To(Succeed())
	Expect(db.Close()).To(Succeed())
	failure := errors.New("authoring migration interrupted")
	_, _, e = New(func(b Boundary) error {
		if b == BeforeMigrationCommit {
			return failure
		}
		return nil
	}).Prepare(ctx, writer.Profile)
	Expect(e).To(MatchError(failure))
	db = readDB(GinkgoT(), writer.Profile)
	var revision, tables int
	Expect(db.QueryRow("PRAGMA user_version").Scan(&revision)).To(Succeed())
	Expect(revision).To(Equal(26))
	Expect(db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('authoring_works','authoring_operations','authoring_staging','local_draft_intents')").Scan(&tables)).To(Succeed())
	Expect(tables).To(BeZero())
	Expect(db.Close()).To(Succeed())
	current := openStore(GinkgoT(), writer, nil)
	v, e := current.Version(ctx, refSource)
	Expect(e).To(Succeed())
	Expect(v.ManifestSHA).To(Equal(hash))
	Expect(v.Metadata).To(Equal(manifest))
	Expect(current.validateTables(ctx, SchemaRevision)).To(Succeed())
	Expect(current.Close()).To(Succeed())
})
