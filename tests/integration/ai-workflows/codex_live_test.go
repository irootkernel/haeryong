//go:build haeryong_provider_live

package aiworkflows_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/contentstore"
	"haeryong.local/haeryong/internal/adapters/foundation"
	adapter "haeryong.local/haeryong/internal/adapters/source"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

func liveVSHA(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func liveSID() string {
	GinkgoHelper()
	id, e := service.NewID()
	Expect(e).NotTo(HaveOccurred())
	return id
}

type liveSourceFixture struct {
	store   *foundation.Store
	auth    *appauth.Service
	core    *source.Service
	token   string
	project string
	dataDir string
}

func newLiveSourceFixture(t GinkgoTInterface) *liveSourceFixture {
	GinkgoHelper()
	selection := service.Selection{Profile: "test", DataDir: filepath.Join(t.TempDir(), "library")}
	_, e := service.Initialize(selection)
	Expect(e).NotTo(HaveOccurred())
	w, e := service.OpenWriter(selection)
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(func() { w.Close() })
	store := foundation.New(nil)
	store.SetProviderRegistry(domain.NewProviderRegistry(codex.Declaration()))
	state, closeStore, e := store.Prepare(context.Background(), w.Profile)
	Expect(e != nil && !state.Ready).To(BeFalse(), func() string { return fmt.Sprint(e) })
	DeferCleanup(func() { _ = closeStore() })
	Expect(w.MarkStorageReady(nil)).NotTo(HaveOccurred())
	auth := appauth.New(store)
	clock := &atomic.Int64{}
	clock.Store(time.Now().UnixMilli())
	auth.Now = func() time.Time { return time.UnixMilli(clock.Load()) }
	pairing, e := auth.CreatePairing(context.Background(), "http://127.0.0.1:9270", "owner", "client")
	Expect(e).NotTo(HaveOccurred())
	op, _ := service.NewID()
	_, e = auth.BootstrapDecide(context.Background(), domain.PairingDecision{ID: pairing.ID, Action: "approve", Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: op})
	Expect(e).NotTo(HaveOccurred())
	redeemed, e := auth.Poll(context.Background(), pairing.ID, pairing.PollingSecret, pairing.Origin)
	Expect(e != nil || redeemed.Token == "").To(BeFalse(), func() string { return fmt.Sprint(e) })
	core := source.New(store, auth, store, nil)
	return &liveSourceFixture{store: store, auth: auth, core: core, token: redeemed.Token, dataDir: selection.DataDir}
}

func (f *liveSourceFixture) configure(mappings string) {
	defaultCfg := []byte(`{"schema_version":"1.0","network":{"listener":{"bind":"127.0.0.1","port":9270},"remote_enabled":false,"external_base_url":null,"allowed_origins":["http://127.0.0.1:9270"]},"security":{"remember_device_default":true,"session_idle_seconds":null,"session_absolute_seconds":null,"pairing_expiry_seconds":300},"maintenance":{"schedule":{"mode":"manual","interval_seconds":null,"cron":null,"timezone":"Asia/Seoul"},"scope":"selected_projects","project_ids":[],"depth":"change_focused","missed_runs":"coalesce_one","max_concurrent_ai_jobs":1,"max_provider_attempts_per_run":20,"max_run_seconds":1800,"auto_apply":{"backlink_index_repair":"auto","related_explanation":"propose","topic_assignment":"propose","freshness_assessment":"propose"},"content_generation":"propose"},"retention":{"trash":"indefinite","backups":"indefinite","completed_job_detail":"indefinite","diagnostic_data":"indefinite","auto_purge_enabled":false},"source":{"default_retention":"reference_only"},"projects":{}}`)
	var value map[string]any
	Expect(json.Unmarshal(defaultCfg, &value)).NotTo(HaveOccurred())
	value["projects"] = map[string]any{f.project: map[string]any{"sources": []any{json.RawMessage(mappings)}}}
	raw, _ := json.Marshal(value)
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		current, e := tx.Configuration()
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: current.Revision, Value: raw, Actor: "fixture"}, current.Revision)
	})).To(Succeed())
}

func liveCodexAdmission(f *liveSourceFixture, job string, inv domain.ProviderInvocation, reads *[]domain.SourceCaptureRead) source.CaptureAdmission {
	return func(tx app.WriteTx, c domain.SourceCapture) error {
		var e error
		*reads, e = tx.SourceCaptureReads(c.ID, "", 64)
		if e != nil {
			return e
		}
		ids := []string{}
		captured := []domain.CapturedRead{}
		for _, read := range *reads {
			ids = append(ids, read.ID)
			r, e := tx.CapturedRead(read.ID)
			if e != nil {
				return e
			}
			captured = append(captured, r)
		}
		owner, e := tx.AuthState()
		if e != nil {
			return e
		}
		target, _ := json.Marshal(map[string]string{"project_id": f.project})
		hash, e := codex.SemanticRequestSHA(owner.OwnerID, target, inv, captured)
		if e != nil {
			return e
		}
		scope, _ := json.Marshal(domain.ProviderScope{ProviderID: "codex", PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, TargetSetID: c.TargetSetID, ReadIDs: ids, RequestSHA: hash, Invocation: &inv})
		if e = tx.CreateJob(domain.Job{ID: job, Kind: "question", Scope: scope, ConfigRevision: c.ConfigRevision, Permissions: map[string]int64{f.project: c.PermissionsRevision}}); e != nil {
			return e
		}
		return tx.AttachSourceInputs(job, ids)
	}
}

var _ = It("C03LIVE production factory and coordinator complete one exact managed-source subscription request", Label("manual_provider_live"), func() {
	evidence := os.Getenv("HAERYONG_PROVIDER_LIVE_EVIDENCE")
	binary := os.Getenv("HAERYONG_PROVIDER_LIVE_BINARY")
	Expect(filepath.IsAbs(evidence) && filepath.IsAbs(binary)).To(BeTrue(), "explicit native binary and private physical evidence directory required")
	physical, e := filepath.EvalSymlinks(evidence)
	Expect(e).NotTo(HaveOccurred())
	Expect(physical).To(Equal(evidence))
	info, e := os.Stat(evidence)
	Expect(e).NotTo(HaveOccurred())
	Expect(info.Mode().Perm() & 0077).To(BeZero())
	f := newLiveSourceFixture(liveFixtureT{GinkgoTInterface: GinkgoT(), root: evidence})
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	health, e := f.store.Health(ctx)
	Expect(e).NotTo(HaveOccurred())
	f.project = health.Library.UnfiledProjectID
	repo, e := filepath.Abs("../../..")
	Expect(e).NotTo(HaveOccurred())
	mapping, _ := json.Marshal(domain.ManagedSourceMapping{SourceID: "haeryong-source", Kind: "files", RootPath: repo, RetentionMode: "selected_snapshot", ProviderIDs: []string{"codex"}})
	f.configure(string(mapping))
	f.core.Files = adapter.Files{ExcludedPaths: []string{f.dataDir}}
	path := "internal/application/storage/provider.go"
	selected, e := os.ReadFile(filepath.Join(repo, path))
	Expect(e).NotTo(HaveOccurred())
	invocation := domain.ProviderInvocation{CWD: repo, Prompt: "Use only the supplied source text, without tools or other files. In the supplied Go ProviderTx interface identify the method that records actual provider input observation. Reply with exactly its method name, no punctuation or explanation."}
	job := liveSID()
	var reads []domain.SourceCaptureRead
	admission := liveCodexAdmission(f, job, invocation, &reads)
	request := source.CaptureRequest{SourceMode: "current", ProviderID: "codex", Selections: []source.CaptureSelection{{SourceID: "haeryong-source", Paths: []source.CapturePath{{Path: path}}}}}
	response, e := f.core.CaptureAndAdmit(ctx, f.token, liveSID(), f.project, request, admission)
	Expect(e).NotTo(HaveOccurred())
	Expect(response.Status).To(Equal(201))
	Expect(reads).To(HaveLen(1))
	Expect(reads[0].Hash).To(Equal(liveVSHA(selected)))
	driver := codex.New(f.store, f.store, evidence)
	driver.Binary = binary
	coordinator := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver}
	Expect(coordinator.Process(ctx, job)).To(Succeed())
	var attempt domain.ProviderAttempt
	var inputs []domain.ProviderInput
	var object domain.Object
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		rows, e := tx.ProviderAttempts(job)
		if e != nil {
			return e
		}
		Expect(rows).To(HaveLen(1))
		attempt = rows[0]
		inputs, e = tx.ProviderInputs(attempt.ID)
		if e != nil {
			return e
		}
		object, e = tx.Object(attempt.ResultHash)
		return e
	})).To(Succeed())
	Expect(attempt.State).To(Equal("result_saved"))
	Expect(attempt.RequestID).NotTo(BeEmpty())
	Expect(attempt.SessionID).NotTo(BeEmpty())
	Expect(attempt.Transport).NotTo(BeNil())
	Expect(attempt.Transport.AcceptedAt).NotTo(BeEmpty())
	Expect(attempt.Transport.LocalClosed).To(BeTrue())
	Expect(inputs).To(HaveLen(1))
	Expect(inputs[0].Hash).To(Equal(liveVSHA(selected)))
	Expect(inputs[0].ObservedOrigin).To(Equal("daemon_supplied"))
	Expect(inputs[0].ObservedAt).NotTo(BeNil())
	var answer []byte
	Expect(f.store.Read(ctx, object, domain.Pin{Kind: "provider_continuation", OwnerID: attempt.ID}, func(r io.ReadSeeker) error { var e error; answer, e = io.ReadAll(r); return e })).To(Succeed())
	Expect(strings.TrimSpace(string(answer))).To(Equal("ObserveProviderInput"))
	// No source/output body, credentials, raw config, native diagnostics or
	// reasoning is retained in this report. The actual SQLite writer was used.
	proof, _ := json.MarshalIndent(map[string]any{"schema": "haeryong.production-provider-proof/v1", "factory": "internal/adapters/ai/codex.New", "coordinator": "work.ProviderCoordinator.Process", "admission": "trusted Source.CaptureAndAdmit (public Task04/05 admission not implemented)", "daemon_live_workflow": false, "attempt": attempt, "inputs": inputs, "source_path": path, "source_sha256": liveVSHA(selected), "output_sha256": object.Hash, "expected_source_answer": true, "exactly_one_attempt": true}, "", "  ")
	Expect(os.WriteFile(filepath.Join(evidence, "production-proof.json"), append(proof, '\n'), 0600)).To(Succeed())
})

// Keep the actual attempt ledger if a native outcome is uncertain. A failed
// fixture must remain reconcilable instead of disappearing with test TempDir.
type liveFixtureT struct {
	GinkgoTInterface
	root string
}

func (t liveFixtureT) TempDir() string {
	path, e := os.MkdirTemp(t.root, "profile-")
	Expect(e).NotTo(HaveOccurred())
	return path
}

var _ = It("C03PROBE reads only redacted native subscription status without inference", Label("manual_provider_live"), func() {
	evidence := os.Getenv("HAERYONG_PROVIDER_LIVE_EVIDENCE")
	binary := os.Getenv("HAERYONG_PROVIDER_LIVE_BINARY")
	Expect(filepath.IsAbs(evidence) && filepath.IsAbs(binary)).To(BeTrue())
	repo, e := filepath.Abs("../../..")
	Expect(e).NotTo(HaveOccurred())
	d := codex.New(nil, nil, evidence)
	d.Binary = binary
	status := d.Status(context.Background(), repo)
	raw, e := json.MarshalIndent(status, "", "  ")
	Expect(e).NotTo(HaveOccurred())
	Expect(os.WriteFile(filepath.Join(evidence, "native-status.json"), append(raw, '\n'), 0600)).To(Succeed())
})

var _ = It("C03RETAIN verifies the historical real input through the canonical contentstore without inference", Label("manual_provider_live"), func() {
	evidence := os.Getenv("HAERYONG_PROVIDER_LIVE_EVIDENCE")
	Expect(filepath.IsAbs(evidence)).To(BeTrue())
	originalBytes, e := os.ReadFile(filepath.Join(evidence, "production-proof.json"))
	Expect(e).NotTo(HaveOccurred())
	var original struct {
		Attempt   domain.ProviderAttempt `json:"attempt"`
		SourceSHA string                 `json:"source_sha256"`
	}
	Expect(json.Unmarshal(originalBytes, &original)).To(Succeed())
	candidates, e := filepath.Glob(filepath.Join(evidence, "profile-*", "library", "storage", "library.sqlite"))
	Expect(e).NotTo(HaveOccurred())
	var storage, readID string
	var size int64
	matches := 0
	for _, candidate := range candidates {
		db, e := sql.Open("sqlite", "file:"+candidate+"?mode=ro")
		Expect(e).NotTo(HaveOccurred())
		var found int
		Expect(db.QueryRow(`SELECT count(*) FROM provider_attempts WHERE attempt_id=?`, original.Attempt.ID).Scan(&found)).To(Succeed())
		if found == 1 {
			matches++
			storage = filepath.Dir(candidate)
			Expect(db.QueryRow(`SELECT r.read_id,r.byte_size FROM source_capture_reads r JOIN provider_inputs i ON i.read_id=r.read_id WHERE i.attempt_id=? AND i.content_hash=? AND r.content_hash=i.content_hash AND r.retention_mode='selected_snapshot' AND r.availability='available'`, original.Attempt.ID, original.SourceSHA).Scan(&readID, &size)).To(Succeed())
		}
		Expect(db.Close()).To(Succeed())
	}
	Expect(matches).To(Equal(1))
	objects, e := contentstore.New(storage)
	Expect(e).NotTo(HaveOccurred())
	defer objects.Close()
	hash := sha256.New()
	var count int64
	Expect(objects.VerifiedRead(context.Background(), contentstore.Object{Hash: original.SourceSHA, Size: size}, func(r io.ReadSeeker) error { var e error; count, e = io.Copy(hash, r); return e })).To(Succeed())
	actualSHA := fmt.Sprintf("%x", hash.Sum(nil))
	Expect(actualSHA).To(Equal(original.SourceSHA))
	Expect(count).To(Equal(size))
	current, e := os.ReadFile("../../../internal/application/storage/provider.go")
	Expect(e).NotTo(HaveOccurred())
	currentSHA := fmt.Sprintf("%x", sha256.Sum256(current))
	proof, _ := json.MarshalIndent(map[string]any{"schema": "haeryong.retained-provider-input/v1", "canonical_verifier": "contentstore.VerifiedRead", "read_only_sqlite": true, "native_inference": false, "original_proof_sha256": fmt.Sprintf("%x", sha256.Sum256(originalBytes)), "attempt_id": original.Attempt.ID, "read_id": readID, "object_path": filepath.Join(storage, "objects", original.SourceSHA), "source_sha256": actualSHA, "byte_size": count, "retention_mode": "selected_snapshot", "current_workspace_source_sha256": currentSHA, "matches_current_workspace": actualSHA == currentSHA, "original_proof_unchanged": true}, "", "  ")
	Expect(os.WriteFile(filepath.Join(evidence, "retained-input-proof.json"), append(proof, '\n'), 0600)).To(Succeed())
})
