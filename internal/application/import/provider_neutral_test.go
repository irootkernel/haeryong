package importer_test

import (
	"context"
	"encoding/json"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/ai/codex"
	generation "haeryong.local/haeryong/internal/application/generation"
	"haeryong.local/haeryong/internal/application/questions"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

type maintGuardTx struct {
	app.WriteTx
	item    domain.JobItem
	version domain.ScanCapturedVersion
	intent  domain.MaintenanceIntent
}

func (t maintGuardTx) MaintenanceIntent(jobID string) (domain.MaintenanceIntent, error) {
	if jobID == t.intent.JobID {
		return t.intent, nil
	}
	return domain.MaintenanceIntent{}, domain.ErrNotFound
}

func (t maintGuardTx) ScanProviderAttemptCount(string, string) (int, error) { return 0, nil }

func (t maintGuardTx) MaintenanceIntentsByScan(string) ([]domain.MaintenanceIntent, error) {
	return []domain.MaintenanceIntent{t.intent}, nil
}

func (t maintGuardTx) ScanGenerationLinks(string) ([]domain.GenerationLink, error) {
	return nil, nil
}

func (t maintGuardTx) JobItem(jobID, itemID string) (domain.JobItem, error) {
	if jobID == t.item.JobID && itemID == t.item.ItemID {
		return t.item, nil
	}
	return domain.JobItem{}, domain.ErrNotFound
}

func (t maintGuardTx) ScanCapturedVersions(jobID string, after, _ int) ([]domain.ScanCapturedVersion, error) {
	if jobID == t.version.JobID && after < t.version.VersionOrdinal {
		return []domain.ScanCapturedVersion{t.version}, nil
	}
	return nil, nil
}

var _ = Describe("Offline second provider registrant across generation, questions, and maintenance guards (T-012-01-02, T-012-01-03)", Label("unit"), func() {
	secondDecl := domain.ProviderDeclaration{
		ID:               "offline-second",
		TransportID:      "broker-transport",
		Version:          "2.1.0",
		RequireBinarySHA: false,
		AuthModes:        []string{"subscription"},
		ApprovalPolicies: []string{"never"},
	}

	It("admits generation and question requests for offline-second, rejects unregistered providers, and replays Codex by original identity", func() {
		f := newFixture(GinkgoT())
		ctx := context.Background()
		reg := work.NewProviderRegistry(
			work.ProviderEntry{Declaration: codex.Declaration(), Identity: codex.SemanticRequestSHA},
			work.ProviderEntry{Declaration: secondDecl},
		)
		decls := reg.Declarations()
		f.store.SetProviderRegistry(decls)

		// Configure project default provider to offline-second on top of the default config.
		var cfg map[string]any
		Expect(json.Unmarshal(f.store.Config.Current.Value, &cfg)).To(Succeed())
		cfg["projects"] = map[string]any{
			f.project: map[string]any{
				"provider_id":         "offline-second",
				"source_mode_default": "pinned",
				"sources":             []any{},
			},
		}
		rawCfg, _ := json.Marshal(cfg)
		f.store.Config.Current = domain.Configuration{Revision: 2, Value: rawCfg, Actor: "owner"}

		owned, err := skills.Owned()
		Expect(err).NotTo(HaveOccurred())
		skillPath := "/mem/skills/" + owned.SHA256 + "/use-haeryong/SKILL.md"
		genIdentity := func(id string) (generation.Identity, bool) {
			fn, ok := reg.Identity(id)
			return generation.Identity(fn), ok
		}
		askIdentity := func(id string) (questions.Identity, bool) {
			fn, ok := reg.Identity(id)
			return questions.Identity(fn), ok
		}

		gen := generation.New(f.store, f.auth, nil, domain.GenerationInvocation{SkillPath: skillPath, SkillSHA: owned.SHA256, SkillVersion: owned.Version}, nil)
		gen.Providers = decls
		gen.IdentityByProvider = genIdentity

		// Generation for offline-second succeeds and records its own provider_id and RequestSHA.
		keySecond := key(GinkgoT())
		reqSecond := generation.Request{
			ProjectID:       f.project,
			DocumentPresent: true,
			Intent:          "draft",
			Prompt:          "Explain provider neutrality",
			ProviderID:      "offline-second",
			Sources:         source.CaptureRequest{Selections: []source.CaptureSelection{}},
		}
		resSecond, err := gen.Start(ctx, f.token, keySecond, reqSecond)
		Expect(err).NotTo(HaveOccurred())
		Expect(resSecond.Status).To(Equal(202))
		var acceptedSecond struct {
			JobID string `json:"job_id"`
		}
		Expect(json.Unmarshal(resSecond.Body, &acceptedSecond)).To(Succeed())
		jobSecond, err := f.store.Job(ctx, acceptedSecond.JobID)
		Expect(err).NotTo(HaveOccurred())
		var scopeSecond domain.ProviderScope
		Expect(json.Unmarshal(jobSecond.Scope, &scopeSecond)).To(Succeed())
		Expect(scopeSecond.ProviderID).To(Equal("offline-second"))

		// Same semantic request for Codex produces a distinct RequestSHA and replays cleanly.
		keyCodex := key(GinkgoT())
		reqCodex := reqSecond
		reqCodex.ProviderID = "codex"
		resCodex, err := gen.Start(ctx, f.token, keyCodex, reqCodex)
		Expect(err).NotTo(HaveOccurred())
		Expect(resCodex.Status).To(Equal(202))
		var acceptedCodex struct {
			JobID string `json:"job_id"`
		}
		Expect(json.Unmarshal(resCodex.Body, &acceptedCodex)).To(Succeed())
		jobCodex, err := f.store.Job(ctx, acceptedCodex.JobID)
		Expect(err).NotTo(HaveOccurred())
		var scopeCodex domain.ProviderScope
		Expect(json.Unmarshal(jobCodex.Scope, &scopeCodex)).To(Succeed())
		Expect(scopeCodex.ProviderID).To(Equal("codex"))
		Expect(scopeCodex.RequestSHA).NotTo(Equal(scopeSecond.RequestSHA))

		// Same-key replay returns the original Codex receipt verbatim.
		replayCodex, err := gen.Start(ctx, f.token, keyCodex, reqCodex)
		Expect(err).NotTo(HaveOccurred())
		Expect(replayCodex.Status).To(Equal(resCodex.Status))
		Expect(string(replayCodex.Body)).To(Equal(string(resCodex.Body)))

		// Unregistered provider is refused.
		reqGhost := reqSecond
		reqGhost.ProviderID = "ghost"
		_, err = gen.Start(ctx, f.token, key(GinkgoT()), reqGhost)
		Expect(err).To(MatchError(domain.ErrDenied))

		// Question admission works for offline-second and rejects unregistered providers.
		_, versionID := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "<html><body>Neutral</body></html>"), key(GinkgoT()))
		sources := source.New(f.store, f.auth, f.store, nil)
		ask := questions.New(f.store, f.auth, sources, nil)
		ask.Providers = decls
		ask.IdentityByProvider = askIdentity

		page := "hello.html"
		askRes, err := ask.Start(ctx, f.token, key(GinkgoT()), versionID, questions.Request{
			Question:       "What is this page?",
			PagePath:       &page,
			ProviderID:     "offline-second",
			Sources:        source.CaptureRequest{Selections: []source.CaptureSelection{}},
			SourcesPresent: true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(askRes.Status).To(Equal(202))
		var askAccepted struct {
			JobID string `json:"job_id"`
		}
		Expect(json.Unmarshal(askRes.Body, &askAccepted)).To(Succeed())
		askJob, err := f.store.Job(ctx, askAccepted.JobID)
		Expect(err).NotTo(HaveOccurred())
		var askScope domain.ProviderScope
		Expect(json.Unmarshal(askJob.Scope, &askScope)).To(Succeed())
		Expect(askScope.ProviderID).To(Equal("offline-second"))

		_, err = ask.Start(ctx, f.token, key(GinkgoT()), versionID, questions.Request{
			Question:       "Should fail",
			PagePath:       &page,
			ProviderID:     "ghost",
			Sources:        source.CaptureRequest{Selections: []source.CaptureSelection{}},
			SourcesPresent: true,
		})
		Expect(err).To(HaveOccurred())

		// Storage maintenance guard accepts registered offline-second and denies unregistered ghost.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			authState, err := tx.AuthState()
			Expect(err).NotTo(HaveOccurred())
			ver, err := tx.PublishedVersion(versionID)
			Expect(err).NotTo(HaveOccurred())
			doc, err := tx.Document(ver.DocumentID)
			Expect(err).NotTo(HaveOccurred())

			parentID := key(GinkgoT())
			childID := key(GinkgoT())
			target, _ := json.Marshal(map[string]string{"project_id": f.project})
			pagePtr := "hello.html"
			exp := domain.MaintenanceExplanation{
				Role:       "focal",
				ProjectID:  f.project,
				DocumentID: doc.ID,
				VersionID:  ver.ID,
				PagePath:   &pagePtr,
			}
			// Find a ready object hash from the published version's content set for explanation size check.
			entries, err := tx.Entries(ver.ContentSetID, "", 10)
			Expect(err).NotTo(HaveOccurred())
			for _, ent := range entries {
				if ent.Kind == "file" {
					exp.ObjectHash = ent.Hash
					exp.Size = ent.Size
					break
				}
			}
			Expect(exp.ObjectHash).NotTo(BeEmpty())

			// Ensure project default provider matches the focal project.
			pScope, err := tx.Scope(f.project)
			Expect(err).NotTo(HaveOccurred())
			perms := map[string]int64{f.project: pScope.Project.PermissionsRevision}
			Expect(tx.CreateJob(domain.Job{
				ID:             parentID,
				Kind:           "scan",
				State:          "queued",
				Scope:          []byte(`{}`),
				ConfigRevision: 2,
				Permissions:    perms,
			})).To(Succeed())
			capturedVer := domain.ScanCapturedVersion{
				JobID:          parentID,
				VersionOrdinal: 1,
				ProjectID:      f.project,
				DocumentID:     doc.ID,
				VersionID:      ver.ID,
			}
			Expect(tx.CreateScanRun(domain.ScanRun{
				JobID:                parentID,
				PrincipalID:          authState.OwnerID,
				AuthKind:             "owner",
				ConfigRevision:       2,
				PermissionsRevisions: perms,
				EffectivePolicy: domain.ScanPolicySnapshot{
					AutoApply: domain.ScanAutoApplyPolicy{
						RelatedExplanation: "propose",
						TopicAssignment:    "propose",
					},
					ContentGeneration: "propose",
				},
			}, []domain.ScanCapturedVersion{capturedVer})).To(Succeed())
			jobItem := domain.JobItem{
				JobID:             parentID,
				ItemID:            "item-1",
				Ordinal:           1,
				ProjectID:         f.project,
				DocumentID:        doc.ID,
				VersionID:         ver.ID,
				UnitKind:          "page",
				PagePath:          "hello.html",
				Stage:             "inspect",
				State:             "running",
				AttemptGeneration: 1,
			}
			intent := domain.MaintenanceIntent{
				JobID:          childID,
				ScanJobID:      parentID,
				ItemID:         "item-1",
				UnitKind:       "page",
				ProjectID:      f.project,
				DocumentID:     doc.ID,
				VersionID:      ver.ID,
				PagePath:       "hello.html",
				AdmissionReady: true,
			}
			secondScope := domain.ProviderScope{
				ProviderID:  "offline-second",
				PrincipalID: authState.OwnerID,
				AuthEpoch:   authState.AuthEpoch,
				Target:      target,
				RequestSHA:  strings.Repeat("1", 64),
				Invocation: &domain.ProviderInvocation{
					Prompt: "check maintenance guard",
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:    parentID,
						ItemID:       "item-1",
						UnitKind:     "page",
						ProjectID:    f.project,
						DocumentID:   doc.ID,
						VersionID:    ver.ID,
						PagePath:     &pagePtr,
						Explanations: []domain.MaintenanceExplanation{exp},
					},
				},
			}
			scopeBytes, _ := json.Marshal(secondScope)
			Expect(tx.CreateJob(domain.Job{
				ID:             childID,
				Kind:           "maintenance",
				ParentID:       parentID,
				State:          "queued",
				Scope:          scopeBytes,
				ConfigRevision: 2,
				Permissions:    perms,
			})).To(Succeed())
			f.store.Scans.MaintenanceIntents[childID] = intent

			j, err := tx.Job(childID)
			Expect(err).NotTo(HaveOccurred())
			wrappedTx := maintGuardTx{WriteTx: tx, item: jobItem, version: capturedVer, intent: intent}
			ghostScope := secondScope
			ghostScope.ProviderID = "ghost"
			Expect(app.AuthorizeMaintenance(wrappedTx, j, ghostScope, "", "")).To(MatchError(domain.ErrDenied))

			// Positive assertion: registered offline-second passes AuthorizeMaintenance end to end.
			Expect(app.AuthorizeMaintenance(wrappedTx, j, secondScope, "", "")).To(Succeed())
			return nil
		})).To(Succeed())
	})
})
