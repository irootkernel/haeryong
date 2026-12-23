package work_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type stubRegistrantDriver struct {
	id         string
	executed   []string
	reconciled []string
	cancelled  []string
	version    string
}

func (d *stubRegistrantDriver) Execute(_ context.Context, a domain.ProviderAttempt, _ []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.executed = append(d.executed, a.Provider+":"+a.ID)
	if err := send(); err != nil {
		return work.ProviderOutcome{}, err
	}
	if err := ack(work.ProviderProgress{RequestID: d.id + "-req", SessionID: d.id + "-sess"}); err != nil {
		return work.ProviderOutcome{}, err
	}
	return work.ProviderOutcome{
		State:              "result_saved",
		CompletionObserved: true,
		RequestID:          d.id + "-req",
		SessionID:          d.id + "-sess",
		LocalClosed:        true,
		LocalCleanupReason: "drained",
		Body:               io.NopCloser(strings.NewReader("output-from-" + d.id)),
	}, nil
}

func (d *stubRegistrantDriver) Cancel(_ context.Context, a domain.ProviderAttempt) error {
	d.cancelled = append(d.cancelled, a.ID)
	return nil
}

func (d *stubRegistrantDriver) Reconcile(_ context.Context, a domain.ProviderAttempt, _ bool) (work.ProviderOutcome, error) {
	d.reconciled = append(d.reconciled, a.ID)
	return work.ProviderOutcome{
		State:              "outcome_unknown",
		Reason:             "transport_unknown",
		LocalClosed:        true,
		LocalCleanupReason: "drained",
	}, nil
}

var _ = Describe("ProviderRegistry routing, status list, and final-provider disclosure", Label("unit"), func() {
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
		ApprovalPolicies: []string{"never"},
	}

	It("reports each registered provider in deterministic order with its own readiness and version (T-012-01-04)", func() {
		reg := work.NewProviderRegistry(
			work.ProviderEntry{
				Declaration: codexDecl,
				Status: func(context.Context) domain.ProviderStatus {
					return domain.ProviderStatus{
						Provider:       "codex",
						TransportID:    "codex-app-server",
						Version:        "0.164.0",
						State:          "ready",
						Authentication: "chatgpt",
					}
				},
			},
			work.ProviderEntry{
				Declaration: secondDecl,
				Status: func(context.Context) domain.ProviderStatus {
					return domain.ProviderStatus{
						Provider:       "offline-second",
						TransportID:    "broker-transport",
						Version:        "2.1.0",
						State:          "auth_required",
						Reason:         "login_required",
						Authentication: "unknown",
					}
				},
			},
		)

		list := reg.StatusList(context.Background())
		Expect(list.Items).To(HaveLen(2))
		Expect(list.Items[0].Provider).To(Equal("codex"))
		Expect(list.Items[0].TransportID).To(Equal("codex-app-server"))
		Expect(list.Items[0].Version).To(Equal("0.164.0"))
		Expect(list.Items[0].State).To(Equal("ready"))
		Expect(list.Items[1].Provider).To(Equal("offline-second"))
		Expect(list.Items[1].TransportID).To(Equal("broker-transport"))
		Expect(list.Items[1].Version).To(Equal("2.1.0"))
		Expect(list.Items[1].State).To(Equal("auth_required"))
		Expect(list.Items[1].Reason).To(Equal("login_required"))
	})

	It("selects the driver strictly from the attempt provider_id and refuses unregistered providers (T-012-01-02)", func() {
		store := storagetest.New()
		codexDriver := &stubRegistrantDriver{id: "codex"}
		secondDriver := &stubRegistrantDriver{id: "offline-second"}
		reg := work.NewProviderRegistry(
			work.ProviderEntry{Declaration: codexDecl, Driver: codexDriver},
			work.ProviderEntry{Declaration: secondDecl, Driver: secondDriver},
		)
		store.SetProviderRegistry(reg.Declarations())

		var owner domain.AuthState
		var projectID string
		Expect(store.Write(context.Background(), func(tx storage.WriteTx) error {
			var err error
			owner, err = tx.AuthState()
			if err != nil {
				return err
			}
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			projectID = lib.UnfiledProjectID
			return nil
		})).To(Succeed())

		createJob := func(jobID, providerID string) {
			target, _ := json.Marshal(map[string]string{"project_id": projectID})
			scope, _ := json.Marshal(domain.ProviderScope{
				ProviderID:  providerID,
				PrincipalID: owner.OwnerID,
				AuthEpoch:   owner.AuthEpoch,
				Target:      target,
				RequestSHA:  strings.Repeat("e", 64),
			})
			Expect(store.Write(context.Background(), func(tx storage.WriteTx) error {
				return tx.CreateJob(domain.Job{ID: jobID, Kind: "question", Scope: scope})
			})).To(Succeed())
		}

		coord := &work.ProviderCoordinator{Store: store, Bytes: store, Registry: reg}
		createJob("job-second", "offline-second")
		Expect(coord.Process(context.Background(), "job-second")).To(Succeed())
		Expect(secondDriver.executed).To(HaveLen(1))
		Expect(secondDriver.executed[0]).To(HavePrefix("offline-second:"))
		Expect(codexDriver.executed).To(BeEmpty())

		createJob("job-unknown", "unregistered-provider")
		Expect(coord.Process(context.Background(), "job-unknown")).To(Succeed())
		j, err := store.Job(context.Background(), "job-unknown")
		Expect(err).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("paused"))
		Expect(j.Error).To(Equal("provider_unavailable"))
		Expect(codexDriver.executed).To(BeEmpty())
		Expect(secondDriver.executed).To(HaveLen(1))
	})

	It("enforces per-source disclosure by final model provider across distinct transports (T-012-01-05)", func() {
		store := storagetest.New()
		reg := domain.NewProviderRegistry(codexDecl, secondDecl)
		store.SetProviderRegistry(reg)

		cfg := map[string]any{
			"projects": map[string]any{
				store.Auth.Library.UnfiledProjectID: map[string]any{
					"sources": []map[string]any{
						{
							"source_id":      "src-second-only",
							"kind":           "git",
							"root_path":      "/mem/repo",
							"repo_id":        "repo-1",
							"retention_mode": "reference_only",
							"provider_ids":   []string{"offline-second"},
						},
					},
				},
			},
		}
		rawCfg, _ := json.Marshal(cfg)
		store.Config.Current = domain.Configuration{Revision: 2, Value: rawCfg, Actor: "owner"}

		Expect(store.Write(context.Background(), func(tx storage.WriteTx) error {
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			_, err = storage.ManagedSourcePolicy(tx, lib.UnfiledProjectID, "src-second-only", "offline-second")
			Expect(err).NotTo(HaveOccurred())
			// Reached through a distinct transport ID ("broker-transport") resolves to "offline-second".
			_, err = storage.ManagedSourcePolicy(tx, lib.UnfiledProjectID, "src-second-only", "broker-transport")
			Expect(err).NotTo(HaveOccurred())
			// Another provider and its transport are denied.
			_, err = storage.ManagedSourcePolicy(tx, lib.UnfiledProjectID, "src-second-only", "codex")
			Expect(errors.Is(err, domain.ErrDenied)).To(BeTrue())
			_, err = storage.ManagedSourcePolicy(tx, lib.UnfiledProjectID, "src-second-only", "codex-app-server")
			Expect(errors.Is(err, domain.ErrDenied)).To(BeTrue())
			// Unregistered transport ID fails closed instead of matching literal allow-list strings.
			_, err = storage.ManagedSourcePolicy(tx, lib.UnfiledProjectID, "src-second-only", "unknown-transport")
			Expect(errors.Is(err, domain.ErrDenied)).To(BeTrue())
			return nil
		})).To(Succeed())
	})
})
