package sqlite

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("T-014-02-08 upgrades a populated revision 29 profile losslessly after a fault and retains the pre-migration snapshot", Label("persistence"), func() {
	_, writer := profile(GinkgoT())
	s := openStore(GinkgoT(), writer, nil)
	token, owner := bootstrapOwnerToken(s)
	key, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	request := domain.Request{Key: domain.OperationKey{PrincipalID: owner, OperationID: key}, Method: "POST", Target: "/api/v1/projects", Body: []byte(`{"name":"kept"}`)}
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if _, _, err := tx.ReserveOperation(request, nil); err != nil {
			return err
		}
		return tx.CompleteOperation(request.Key, domain.Response{Status: 201, Body: []byte(`{"name":"kept"}`)})
	})).To(Succeed())
	before, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	// Reverse revisions 30 and 31's additive DDL, keeping the original migration
	// checksums and actual persisted owner/session, receipt and event records.
	_, err = s.db.Exec(dropContextRefsSchema + `DROP TABLE cockpit_request_audit; DELETE FROM schema_migrations WHERE revision>=30; UPDATE libraries SET schema_revision=29; PRAGMA user_version=29`)
	Expect(err).NotTo(HaveOccurred())
	Expect(s.validateTables(ctx, 29)).To(Succeed())
	Expect(s.Close()).To(Succeed())

	failed := errors.New("injected revision 30 migration commit fault")
	broken := New(func(boundary Boundary) error {
		if boundary == BeforeMigrationCommit {
			return failed
		}
		return nil
	})
	_, _, err = broken.Prepare(ctx, writer.Profile)
	Expect(err).To(MatchError(failed))
	db := readDB(GinkgoT(), writer.Profile)
	var revision int
	Expect(db.QueryRow("PRAGMA user_version").Scan(&revision)).To(Succeed())
	Expect(revision).To(Equal(29))
	Expect((&Store{db: db}).validateTables(ctx, 29)).To(Succeed())
	Expect(db.Close()).To(Succeed())
	snapshots, err := filepath.Glob(filepath.Join(writer.Profile.DataDir, "storage", "pre-migration-*.sqlite"))
	Expect(err).NotTo(HaveOccurred())
	Expect(snapshots).To(HaveLen(1))
	Expect(snapshots[0] + ".json").To(BeAnExistingFile())
	Expect(CheckCopyDatabase(ctx, snapshots[0])).To(HaveOccurred(), "current protected copies refuse a prior revision")

	s = openStore(GinkgoT(), writer, nil)
	after, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(after.Library).To(Equal(before.Library))
	actor, err := auth.New(s).AuthenticatePassive(ctx, token)
	Expect(err).NotTo(HaveOccurred())
	Expect(actor.PrincipalID).To(Equal(owner))
	receipt, err := s.Receipt(ctx, request.Key)
	Expect(err).NotTo(HaveOccurred())
	Expect(string(receipt.Response.Body)).To(Equal(`{"name":"kept"}`))
	Expect(s.validateTables(ctx, SchemaRevision)).To(Succeed())
})

var _ = It("T-014-02-06 retains protected audit rows across restart without events and ages them through diagnostic data", Label("persistence"), func() {
	_, writer := profile(GinkgoT())
	s := openStore(GinkgoT(), writer, nil)
	now := time.Now().UTC().Truncate(time.Millisecond)
	private := "gul:syntheticprivate0001"
	put := func(tx app.WriteTx, id string, at time.Time) error {
		return tx.PutCockpitRequestAudit(domain.CockpitRequestAudit{
			RequestID: id, RecordedAtMS: at.UnixMilli(), PrincipalID: "owner", Method: "GET",
			OperationName: "get-status", ContextSource: "aquarium", PrincipalRef: &private,
		})
	}
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		Expect(put(tx, "old-1", now.Add(-48*time.Hour))).To(Succeed())
		Expect(put(tx, "old-2", now.Add(-48*time.Hour))).To(Succeed())
		Expect(put(tx, "current", now)).To(Succeed())
		return put(tx, "future", now.Add(time.Hour))
	})).To(Succeed())
	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), writer, nil)
	var got string
	Expect(s.db.QueryRow("SELECT principal_ref FROM cockpit_request_audit WHERE request_id='current'").Scan(&got)).To(Succeed())
	Expect(got).To(Equal(private))
	var total int
	Expect(s.db.QueryRow("SELECT count(*) FROM events WHERE instr(body,?)>0", private).Scan(&total)).To(Succeed())
	Expect(total).To(BeZero())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		policy := domain.RetentionPolicy{DiagnosticData: "1d"}
		candidates, err := tx.CountRetentionEligibility(now, policy)
		Expect(err).NotTo(HaveOccurred())
		Expect(candidates.DiagnosticEligible).To(Equal(2))
		Expect(candidates.DiagnosticReasons["future_timestamp"]).To(Equal(1))
		due, err := tx.ProbeRetentionDueWork(now, policy, domain.RetentionDueProbeCursor{}, 64)
		Expect(err).NotTo(HaveOccurred())
		Expect(due.DueKey).To(Equal("cockpit_request_audit"))
		trimmed, err := tx.TrimCockpitRequestAudit(now.Add(-24*time.Hour), 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(trimmed).To(Equal(int64(1)))
		return nil
	})).To(Succeed())
	Expect(s.db.QueryRow("SELECT request_id FROM cockpit_request_audit ORDER BY recorded_at_ms, request_id LIMIT 1").Scan(&got)).To(Succeed())
	Expect(got).To(Equal("old-2"))

	_, err := s.db.Exec("DROP INDEX cockpit_request_audit_age")
	Expect(err).NotTo(HaveOccurred())
	Expect(s.Close()).To(Succeed())
	_, _, err = New(nil).Prepare(ctx, writer.Profile)
	Expect(err).To(MatchError(ContainSubstring("missing cockpit request audit schema declaration")))
	_, err = os.Stat(filepath.Join(writer.Profile.DataDir, "storage", "library.sqlite"))
	Expect(err).NotTo(HaveOccurred())
})
