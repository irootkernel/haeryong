package sqlite

import (
	"context"
	"encoding/json"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite provider-neutral rev 32 migration and attempt audit", Label("integration"), func() {
	codexDecl := domain.ProviderDeclaration{
		ID:               "codex",
		TransportID:      "codex-app-server",
		Version:          "0.164.0",
		RequireBinarySHA: true,
		AuthModes:        []string{"chatgpt"},
		ApprovalPolicies: []string{"never"},
	}
	secondDecl := domain.ProviderDeclaration{
		ID:               "offline-second",
		TransportID:      "broker-transport",
		Version:          "2.1.0",
		RequireBinarySHA: false,
		AuthModes:        []string{"subscription"},
		ApprovalPolicies: []string{"never", "on-request"},
	}

	It("migrates a populated rev 31 profile with Codex transport audit to rev 32 and preserves validity across restart (T-012-01-01)", func() {
		ctx := context.Background()
		prof, dbPath := buildDatabaseAtRevision(31)

		raw := openRawDB(dbPath)
		populateEra1Rows(raw)
		populateEra2Rows(raw, prof.DataDir)
		populateEra15Provider(raw)
		codexTransport, err := json.Marshal(domain.ProviderTransport{
			Provider:   "codex",
			Version:    "0.164.0",
			BinarySHA:  strings.Repeat("b", 64),
			PreparedAt: "2026-12-20T00:00:00Z",
			AuthMode:   "chatgpt",
			Approval:   "never",
			Sandbox:    "read-only",
			CWD:        "/tmp/codex-cwd",
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = raw.ExecContext(ctx, "INSERT INTO provider_transport(attempt_id,value) VALUES('att-era15',?)", codexTransport)
		Expect(err).NotTo(HaveOccurred())
		// Add a legacy pre-transport row with no provider_transport entry.
		_, err = raw.ExecContext(ctx, "INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,restart_generation,may_have_dispatched,request_sha256,target_set_id,provider_request_id,provider_session_id,result_hash,reason) VALUES('att-legacy-empty','job-era2',2,2,'failed','rt-seed',0,0,?,NULL,'','','','')", testSHA("legacy-empty"))
		Expect(err).NotTo(HaveOccurred())
		Expect(raw.Close()).To(Succeed())

		store := New(nil)
		store.SetProviderRegistry(domain.NewProviderRegistry(codexDecl))
		state, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())

		var attCodex, attLegacy domain.ProviderAttempt
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			attCodex, e = tx.ProviderAttempt("att-era15")
			if e != nil {
				return e
			}
			attLegacy, e = tx.ProviderAttempt("att-legacy-empty")
			return e
		})).To(Succeed())
		Expect(attCodex.Provider).To(Equal("codex"))
		Expect(attCodex.Transport).NotTo(BeNil())
		Expect(attCodex.Transport.Provider).To(Equal("codex"))
		Expect(attLegacy.Provider).To(BeEmpty())
		Expect(closer()).To(Succeed())

		// Restart against the migrated database: exact startup declaration check passes.
		restarted := New(nil)
		restarted.SetProviderRegistry(domain.NewProviderRegistry(codexDecl))
		state, closer, err = restarted.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		Expect(state.Ready).To(BeTrue())
		Expect(closer()).To(Succeed())
	})

	It("validates attempt transport audits against each registered provider declaration and rejects mismatches (T-012-01-02)", func() {
		ctx := context.Background()
		prof, _ := buildDatabaseAtRevision(SchemaRevision)

		store := New(nil)
		store.SetProviderRegistry(domain.NewProviderRegistry(codexDecl, secondDecl))
		_, closer, err := store.Prepare(ctx, prof)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = closer() }()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			lib, err := tx.Library()
			Expect(err).NotTo(HaveOccurred())
			owner, err := tx.AuthState()
			Expect(err).NotTo(HaveOccurred())
			target, _ := json.Marshal(map[string]string{"project_id": lib.UnfiledProjectID})
			scope, _ := json.Marshal(domain.ProviderScope{
				ProviderID:  "offline-second",
				PrincipalID: owner.OwnerID,
				AuthEpoch:   owner.AuthEpoch,
				Target:      target,
				RequestSHA:  strings.Repeat("f", 64),
			})
			Expect(tx.CreateJob(domain.Job{ID: "job-second", Kind: "question", Scope: scope})).To(Succeed())
			claimed, err := tx.ClaimJob("job-second")
			Expect(err).NotTo(HaveOccurred())
			attempt := domain.ProviderAttempt{
				ID:         "att-second",
				JobID:      "job-second",
				Provider:   "offline-second",
				Generation: claimed.AttemptGeneration,
				State:      "prepared",
				Runtime:    lib.RuntimeGeneration,
				RequestSHA: strings.Repeat("f", 64),
			}
			Expect(tx.PrepareProviderAttempt(attempt, nil)).To(Succeed())

			// Reject transport whose provider does not match attempt's provider_id.
			Expect(tx.RecordProviderTransport("att-second", domain.ProviderTransport{
				Provider:   "codex",
				Version:    "0.164.0",
				BinarySHA:  strings.Repeat("a", 64),
				PreparedAt: "2026-12-23T00:00:00Z",
				AuthMode:   "chatgpt",
				Approval:   "never",
				Sandbox:    "read-only",
			})).To(MatchError(domain.ErrInvalidTarget))

			// Reject transport whose version/auth/approval violates offline-second declaration.
			Expect(tx.RecordProviderTransport("att-second", domain.ProviderTransport{
				Provider:   "offline-second",
				Version:    "9.9.9",
				PreparedAt: "2026-12-23T00:00:00Z",
				AuthMode:   "subscription",
				Approval:   "never",
				Sandbox:    "read-only",
			})).To(MatchError(domain.ErrInvalidTarget))

			Expect(tx.RecordProviderTransport("att-second", domain.ProviderTransport{
				Provider:   "offline-second",
				Version:    "2.1.0",
				PreparedAt: "2026-12-23T00:00:00Z",
				AuthMode:   "api-key",
				Approval:   "never",
				Sandbox:    "read-only",
			})).To(MatchError(domain.ErrInvalidTarget))

			// Accept valid offline-second transport without binary SHA (declaration sets RequireBinarySHA: false).
			Expect(tx.RecordProviderTransport("att-second", domain.ProviderTransport{
				Provider:   "offline-second",
				Version:    "2.1.0",
				PreparedAt: "2026-12-23T00:00:00Z",
				AuthMode:   "subscription",
				Approval:   "on-request",
				Sandbox:    "read-only",
			})).To(Succeed())

			loaded, err := tx.ProviderAttempt("att-second")
			Expect(err).NotTo(HaveOccurred())
			Expect(loaded.Provider).To(Equal("offline-second"))
			Expect(loaded.Transport).NotTo(BeNil())
			Expect(loaded.Transport.AuthMode).To(Equal("subscription"))

			// Reject pinned BinarySHA mismatch (F4).
			pinnedDecl := codexDecl
			pinnedDecl.BinarySHA = strings.Repeat("c", 64)
			Expect(pinnedDecl.ValidateTransport(domain.ProviderTransport{
				Provider:   "codex",
				Version:    "0.164.0",
				BinarySHA:  strings.Repeat("d", 64),
				PreparedAt: "2026-12-23T00:00:00Z",
				AuthMode:   "chatgpt",
				Approval:   "never",
			})).To(MatchError(domain.ErrInvalidTarget))
			return nil
		})).To(Succeed())
	})

	It("runs RestoreOutstanding against a pre-migration rev 31 target database without failing on missing provider_id (F2)", func() {
		ctx := context.Background()
		prof, dbPath := buildDatabaseAtRevision(31)

		raw := openRawDB(dbPath)
		populateEra1Rows(raw)
		populateEra2Rows(raw, prof.DataDir)
		populateEra15Provider(raw)
		Expect(raw.Close()).To(Succeed())

		var seen []json.RawMessage
		Expect(RestoreOutstanding(ctx, dbPath, func(entry json.RawMessage) error {
			seen = append(seen, append(json.RawMessage(nil), entry...))
			return nil
		})).To(Succeed())
		Expect(seen).NotTo(BeEmpty())
	})
})
