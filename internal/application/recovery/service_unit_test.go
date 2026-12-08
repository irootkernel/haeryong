package recovery_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var recoveryCtx = context.Background()

func recKey() string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return id
}

func recHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// recoveryMemStore extends storagetest.MemoryStore locally with CopyTx methods
// (CopySet, PutCopySet, CaptureCopyVersions, CopyVersions) and cancel-to-interrupted
// transitions without modifying shared storagetest.
type recoveryMemStore struct {
	*storagetest.MemoryStore
	copyVersions map[string][]domain.CopyVersion
}

func newRecoveryMemStore() *recoveryMemStore {
	return &recoveryMemStore{
		MemoryStore:  storagetest.New(),
		copyVersions: map[string][]domain.CopyVersion{},
	}
}

func (s *recoveryMemStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(&recoveryMemTx{WriteTx: tx, s: s})
	})
}

type recoveryMemTx struct {
	app.WriteTx
	s *recoveryMemStore
}

func (t *recoveryMemTx) CopySet(id string) (domain.CopySet, error) {
	set, ok := t.s.Ops.CopySets[id]
	if !ok {
		return domain.CopySet{}, domain.ErrNotFound
	}
	return set, nil
}

func (t *recoveryMemTx) PutCopySet(set domain.CopySet) error {
	t.s.Ops.CopySets[set.ID] = set
	return nil
}

func (t *recoveryMemTx) CaptureCopyVersions(setID string, r domain.CopyRequest) error {
	effective := r.Lifecycle
	if effective == "" {
		effective = "active"
	}
	matchLife := func(life string) bool {
		if effective == "all" {
			return life == "active" || life == "archived" || life == "trash"
		}
		return life == effective
	}
	var out []domain.CopyVersion
	for _, v := range t.s.Query.Versions {
		if v.Sequence <= 0 {
			continue
		}
		d, ok := t.s.Query.Documents[v.DocumentID]
		if !ok || !matchLife(d.Lifecycle) {
			continue
		}
		switch {
		case r.VersionID != "":
			if v.ID != r.VersionID {
				continue
			}
		case r.DocumentID != "":
			if v.DocumentID != r.DocumentID {
				continue
			}
			if r.Versions == "latest" && d.LatestVersionID != v.ID {
				continue
			}
		case r.ProjectID != "":
			if d.ProjectID != r.ProjectID {
				continue
			}
			if r.Versions == "latest" && d.LatestVersionID != v.ID {
				continue
			}
		}
		out = append(out, domain.CopyVersion{
			DocumentID:  v.DocumentID,
			VersionID:   v.ID,
			PayloadSHA:  v.PayloadSHA,
			ManifestSHA: v.ManifestSHA,
		})
	}
	if len(out) == 0 {
		return domain.ErrNotFound
	}
	sort.Slice(out, func(i, j int) bool { return out[i].VersionID < out[j].VersionID })
	t.s.copyVersions[setID] = out
	return nil
}

func (t *recoveryMemTx) CopyVersions(setID, after string, limit int) ([]domain.CopyVersion, error) {
	all := t.s.copyVersions[setID]
	out := make([]domain.CopyVersion, 0, limit)
	for _, v := range all {
		if after != "" && v.VersionID <= after {
			continue
		}
		out = append(out, v)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (t *recoveryMemTx) CancelJob(id string) (domain.Job, error) {
	j, err := t.WriteTx.CancelJob(id)
	if err != nil {
		return j, err
	}
	if j.State == "cancelled" && (j.Kind == "backup" || j.Kind == "export") {
		var scope struct {
			ID string `json:"copy_set_id"`
		}
		if json.Unmarshal(j.Scope, &scope) == nil && scope.ID != "" {
			if set, ok := t.s.Ops.CopySets[scope.ID]; ok && set.JobID == id && set.Stage != "complete" && set.Stage != "abandoned" {
				set.Stage = "interrupted"
				set.Capturing = false
				t.s.Ops.CopySets[scope.ID] = set
			}
		}
	}
	return j, nil
}

func (t *recoveryMemTx) ConfirmStop(id string, gen int64) error {
	if err := t.WriteTx.ConfirmStop(id, gen); err != nil {
		return err
	}
	if j, ok := t.s.Ops.Jobs[id]; ok && (j.Kind == "backup" || j.Kind == "export") {
		var scope struct {
			ID string `json:"copy_set_id"`
		}
		if json.Unmarshal(j.Scope, &scope) == nil && scope.ID != "" {
			if set, ok := t.s.Ops.CopySets[scope.ID]; ok && set.JobID == id && set.Stage != "complete" && set.Stage != "abandoned" {
				set.Stage = "interrupted"
				set.Capturing = false
				t.s.Ops.CopySets[scope.ID] = set
			}
		}
	}
	return nil
}

// fakeRecoveryBytes satisfies recovery.Bytes strictly in memory.
type fakeRecoveryBytes struct {
	mu           sync.Mutex
	store        *recoveryMemStore
	aliases      map[string]string
	abandoned    []string
	processFn    func(context.Context, string) error
	processCalls int
}

func (b *fakeRecoveryBytes) CopyDestination(p string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if mapped, ok := b.aliases[p]; ok {
		return mapped, nil
	}
	return filepath.Clean(p), nil
}

func (b *fakeRecoveryBytes) AbandonCopy(set domain.CopySet) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.abandoned = append(b.abandoned, set.ID)
	return nil
}

func (b *fakeRecoveryBytes) ProcessCopy(ctx context.Context, jobID string) error {
	b.mu.Lock()
	b.processCalls++
	fn := b.processFn
	b.mu.Unlock()
	if fn != nil {
		return fn(ctx, jobID)
	}
	return b.completeCopy(ctx, jobID)
}

func (b *fakeRecoveryBytes) completeCopy(ctx context.Context, jobID string) error {
	j, err := b.store.Job(ctx, jobID)
	if err != nil {
		return err
	}
	return b.completeCopyAt(ctx, jobID, j.AttemptGeneration)
}

func (b *fakeRecoveryBytes) completeCopyAt(ctx context.Context, jobID string, generation int64) error {
	return b.store.Write(ctx, func(tx app.WriteTx) error {
		j, err := tx.Job(jobID)
		if err != nil {
			return err
		}
		var scope struct {
			ID string `json:"copy_set_id"`
		}
		if err := json.Unmarshal(j.Scope, &scope); err != nil {
			return err
		}
		set, err := tx.CopySet(scope.ID)
		if err != nil {
			return err
		}
		if err := app.GuardCopy(tx, set, jobID, generation); err != nil {
			if errors.Is(err, domain.ErrDenied) || errors.Is(err, domain.ErrReconciliation) {
				code := "copy_authority_changed"
				if errors.Is(err, domain.ErrReconciliation) {
					code = "copy_reconciliation_required"
				}
				return app.FailCopy(tx, set, jobID, generation, code)
			}
			return err
		}
		set.Stage = "complete"
		set.Capturing = false
		if err := tx.PutCopySet(set); err != nil {
			return err
		}
		if err := tx.ReleaseOwnerPins("backup", set.ID); err != nil {
			return err
		}
		return tx.FinishJob(jobID, generation, "", nil)
	})
}

func (b *fakeRecoveryBytes) BackupStatus(context.Context) (domain.BackupStatus, error) {
	return domain.BackupStatus{Available: true}, nil
}

func (b *fakeRecoveryBytes) abandonedIDs() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.abandoned...)
}

type recoveryFixture struct {
	store             *recoveryMemStore
	auth              *auth.Service
	imports           *importer.Service
	queries           *query.Service
	bytes             *fakeRecoveryBytes
	core              *recovery.Service
	token, project    string
	document, version string
}

func newRecoveryFixture() *recoveryFixture {
	GinkgoHelper()
	s := newRecoveryMemStore()
	a := auth.New(s)
	imp := importer.New(s, a, s, staging.New())
	q := query.New(s, a, s)
	b := &fakeRecoveryBytes{store: s, aliases: map[string]string{}}
	core := recovery.New(s, a, b)

	h, err := s.Health(recoveryCtx)
	Expect(err).NotTo(HaveOccurred())
	p, err := a.CreatePairing(recoveryCtx, "http://127.0.0.1:9270", "recovery unit", "test")
	Expect(err).NotTo(HaveOccurred())
	_, err = a.BootstrapDecide(recoveryCtx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: recKey(), Action: "approve"})
	Expect(err).NotTo(HaveOccurred())
	poll, err := a.Poll(recoveryCtx, p.ID, p.PollingSecret, p.Origin)
	Expect(err).NotTo(HaveOccurred())

	f := &recoveryFixture{
		store:   s,
		auth:    a,
		imports: imp,
		queries: q,
		bytes:   b,
		core:    core,
		token:   poll.Token,
		project: h.Library.UnfiledProjectID,
	}
	f.publishVersion(nil, nil, map[string]string{"hello.html": "<html>main</html>"})
	return f
}

func (f *recoveryFixture) publishVersion(docID, baseVersionID *string, files map[string]string) string {
	GinkgoHelper()
	targetJSON, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": docID})
	r, err := f.imports.Create(recoveryCtx, f.token, recKey(), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: targetJSON})
	Expect(err).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	var ack importer.ChunkResult
	for path, content := range files {
		length := int64(len(content))
		ack, err = f.imports.Put(recoveryCtx, f.token, created.ID, importer.Chunk{Path: path, Kind: "file", Hash: recHash(content), Length: &length, Final: true}, strings.NewReader(content))
		Expect(err).NotTo(HaveOccurred())
	}
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, err = f.imports.Complete(recoveryCtx, f.token, created.ID, recKey(), cp)
	Expect(err).NotTo(HaveOccurred())
	var sealEnv struct {
		JobID string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &sealEnv)).To(Succeed())
	Expect(f.imports.Process(recoveryCtx, sealEnv.JobID)).To(Succeed())

	verID := recKey()
	req := importer.ImportRequest{UploadID: created.ID, DocumentPresent: true, DocumentID: docID, VersionID: verID}
	if baseVersionID != nil {
		req.BasePresent = true
		req.BaseVersionID = baseVersionID
	}
	r, err = f.imports.Import(recoveryCtx, f.token, recKey(), req)
	Expect(err).NotTo(HaveOccurred())
	var impEnv struct {
		JobID string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &impEnv)).To(Succeed())
	Expect(f.imports.Process(recoveryCtx, impEnv.JobID)).To(Succeed())
	j, err := f.store.Job(recoveryCtx, impEnv.JobID)
	Expect(err).NotTo(HaveOccurred())
	var result struct {
		DocumentID string `json:"document_id"`
		VersionID  string `json:"version_id"`
	}
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	f.document, f.version = result.DocumentID, result.VersionID
	return result.VersionID
}

func (f *recoveryFixture) pinCount(setID string) int {
	GinkgoHelper()
	count := 0
	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
		for _, p := range f.store.Ops.Pins {
			if p.Kind == "backup" && p.OwnerID == setID {
				count++
			}
		}
		return nil
	})).To(Succeed())
	return count
}

type fakeConfigPaths struct{}

func (fakeConfigPaths) Canonical(p string, _ bool) (string, error) { return filepath.Clean(p), nil }

func (f *recoveryFixture) changeProjectAccess() {
	GinkgoHelper()
	cfg, err := f.store.Configuration(recoveryCtx)
	Expect(err).NotTo(HaveOccurred())
	authority := config.New(f.store, f.auth, fakeConfigPaths{})
	r, err := authority.Plan(recoveryCtx, f.token, recKey(), config.PlanRequest{
		Scope:            config.Scope{Kind: "project", ProjectID: f.project},
		ExpectedRevision: cfg.Revision,
		Changes:          map[string]any{"output_destination": "/mem/new-output"},
	})
	Expect(err).NotTo(HaveOccurred())
	var plan struct {
		ID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(r.Body, &plan)).To(Succeed())
	_, err = authority.Commit(recoveryCtx, f.token, plan.ID, "", config.CommitRequest{ExpectedRevision: cfg.Revision, Confirmed: true})
	Expect(err).NotTo(HaveOccurred())
}

var _ = It("Copies cancelled capture stays protected until explicit abandon and equivalent replay cannot recapture", Label("unit"), func() {
	f := newRecoveryFixture()
	operation := recKey()
	request := domain.CopyRequest{Action: "backup.create", Destination: "/mem/backups"}
	f.bytes.aliases["/mem/backups-alias"] = "/mem/backups"

	response, err := f.core.Submit(recoveryCtx, f.token, operation, request)
	Expect(err).NotTo(HaveOccurred())
	var accepted domain.CopyResult
	Expect(json.Unmarshal(response.Body, &accepted)).To(Succeed())

	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
		if err := tx.AcquirePin(domain.Pin{ID: "pin-" + accepted.ID, Kind: "backup", OwnerID: accepted.ID, Hash: recHash("<html>main</html>")}); err != nil {
			return err
		}
		_, err := tx.CancelJob(accepted.JobID)
		return err
	})).To(Succeed())
	Expect(f.pinCount(accepted.ID)).To(Equal(1))

	_, err = f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "backup.abandon", ID: accepted.ID, Confirmed: true})
	Expect(err).NotTo(HaveOccurred())
	Expect(f.pinCount(accepted.ID)).To(Equal(0))
	Expect(f.bytes.abandonedIDs()).To(ContainElement(accepted.ID))

	// Exact replay and physical-alias replay return the original acceptance without recapture.
	replay, err := f.core.Submit(recoveryCtx, f.token, operation, request)
	Expect(err).NotTo(HaveOccurred())
	Expect(replay).To(Equal(response))

	aliasReq := request
	aliasReq.Destination = "/mem/backups-alias"
	aliasReplay, err := f.core.Submit(recoveryCtx, f.token, operation, aliasReq)
	Expect(err).NotTo(HaveOccurred())
	Expect(aliasReplay).To(Equal(response))

	// Changed physical destination conflicts.
	request.Destination = "/mem/different"
	_, err = f.core.Submit(recoveryCtx, f.token, operation, request)
	Expect(err).To(MatchError(domain.ErrConflict))
})

var _ = It("Copies detached capture and publication reject changed authority cancellation and generations", Label("unit"), func() {
	for _, kind := range []string{"export", "backup"} {
		for _, change := range []string{"cancel", "generation", "owner", "runtime", "hold", "permission"} {
			if kind == "backup" && change == "permission" {
				continue
			}
			f := newRecoveryFixture()
			req := domain.CopyRequest{Action: "export.create", VersionID: f.version, Format: "directory", Destination: "/mem/output"}
			if kind == "backup" {
				req = domain.CopyRequest{Action: "backup.create", Destination: "/mem/output"}
			}
			response, err := f.core.Submit(recoveryCtx, f.token, recKey(), req)
			Expect(err).NotTo(HaveOccurred())
			var accepted domain.CopyResult
			Expect(json.Unmarshal(response.Body, &accepted)).To(Succeed())

			Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
				pinHash := recHash("copy-pin")
				if err := tx.PutDurableObject(domain.Object{Hash: pinHash, Size: 8, State: "ready"}); err != nil {
					return err
				}
				return tx.AcquirePin(domain.Pin{ID: "copy-pin-" + accepted.ID, Kind: "backup", OwnerID: accepted.ID, Hash: pinHash})
			})).To(Succeed())

			entered, release := make(chan struct{}), make(chan struct{})
			procErrCh := make(chan error, 1)
			f.bytes.processFn = func(turnCtx context.Context, jobID string) error {
				claimed, err := f.store.Job(recoveryCtx, jobID)
				if err != nil {
					procErrCh <- err
					return err
				}
				close(entered)
				<-release
				err = f.bytes.completeCopyAt(recoveryCtx, jobID, claimed.AttemptGeneration)
				procErrCh <- err
				return err
			}
			Expect(f.core.Process(recoveryCtx, accepted.JobID)).To(Succeed())
			<-entered

			Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
				switch change {
				case "cancel":
					_, err := tx.CancelJob(accepted.JobID)
					return err
				case "generation":
					j := f.store.Ops.Jobs[accepted.JobID]
					j.AttemptGeneration++
					f.store.Ops.Jobs[accepted.JobID] = j
				case "owner":
					f.store.Auth.OwnerID = recKey()
				case "runtime":
					f.store.Auth.Library.RuntimeGeneration = recKey()
				case "hold":
					f.store.Config.RecoveryHold = &domain.RecoveryHold{ID: "held", State: "pending_review"}
				case "permission":
					p := f.store.Query.Projects[f.project]
					p.PermissionsRevision++
					f.store.Query.Projects[f.project] = p
				}
				return nil
			})).To(Succeed())

			Expect(f.core.PollCopy(recoveryCtx)).To(Succeed())
			close(release)
			procErr := <-procErrCh
			stopErr := f.core.StopCopies()
			switch change {
			case "owner", "runtime":
				Expect(stopErr).To(MatchError(domain.ErrReconciliation), kind+"/"+change)
			default:
				Expect(stopErr).NotTo(HaveOccurred(), kind+"/"+change)
			}
			Expect(f.core.PollCopy(recoveryCtx)).To(Succeed(), kind+"/"+change)

			j, err := f.store.Job(recoveryCtx, accepted.JobID)
			Expect(err).NotTo(HaveOccurred())
			var set domain.CopySet
			Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error { var e error; set, e = tx.CopySet(accepted.ID); return e })).To(Succeed())
			Expect(set.Stage).NotTo(Equal("complete"), kind+"/"+change)

			switch change {
			case "cancel":
				Expect(procErr).To(MatchError(domain.ErrStaleWorker), kind+"/"+change)
				Expect(j.State).To(Equal("cancelled"), kind+"/"+change)
			case "generation":
				Expect(procErr).To(MatchError(domain.ErrStaleWorker), kind+"/"+change)
				Expect(j.State).NotTo(Equal("completed"), kind+"/"+change)
			case "owner", "runtime":
				// CopyOwner refuses even failure recording after owner/runtime replacement.
				Expect(procErr).To(MatchError(domain.ErrReconciliation), kind+"/"+change)
				Expect(j.State).NotTo(Equal("completed"), kind+"/"+change)
			case "permission":
				Expect(procErr).NotTo(HaveOccurred(), kind+"/"+change)
				Expect(j.State).To(Equal("failed"), kind+"/"+change)
				Expect(j.Error).To(Equal("copy_authority_changed"), kind+"/"+change)
				Expect(set.Stage).To(Equal("failed"), kind+"/"+change)
			case "hold":
				Expect(procErr).NotTo(HaveOccurred(), kind+"/"+change)
				Expect(j.State).To(Equal("failed"), kind+"/"+change)
				Expect(j.Error).To(Equal("copy_reconciliation_required"), kind+"/"+change)
				Expect(set.Stage).To(Equal("failed"), kind+"/"+change)
			}

			// Truthful rejection/failure must not release held copy pins prematurely.
			f.store.BaseStore.Lock()
			_, pinKept := f.store.Ops.Pins["copy-pin-"+accepted.ID]
			f.store.BaseStore.Unlock()
			Expect(pinKept).To(BeTrue(), "pin must remain held after rejected "+kind+"/"+change)
		}
	}
})

var _ = It("Copies service accepts selector lifecycle options and paginates frozen membership batches", Label("unit"), func() {
	for _, total := range []int{1, 63, 64, 65} {
		f := newRecoveryFixture()
		expected := map[string]bool{f.version: true}
		latest := f.version
		Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
			base := f.store.Query.Versions[f.version]
			for n := 2; n <= total; n++ {
				latest = recKey()
				expected[latest] = true
				v := base
				v.ID = latest
				v.Sequence = int64(n)
				f.store.Query.Versions[latest] = v
			}
			d := f.store.Query.Documents[f.document]
			d.LatestVersionID = latest
			f.store.Query.Documents[f.document] = d
			return nil
		})).To(Succeed())

		for _, state := range []string{"active", "archived", "trash"} {
			Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
				d := f.store.Query.Documents[f.document]
				d.Lifecycle = state
				f.store.Query.Documents[f.document] = d
				return nil
			})).To(Succeed())
			for _, filter := range []string{"", "active", "archived", "trash", "all"} {
				for _, selector := range []string{"version", "document", "project"} {
					for _, mode := range []string{"latest", "all"} {
						if selector == "version" && mode == "all" {
							continue
						}
						r := domain.CopyRequest{Action: "export.plan", Format: "zip", Destination: "/mem/output", Lifecycle: filter}
						switch selector {
						case "version":
							r.VersionID = f.version
						case "document":
							r.DocumentID = f.document
							r.Versions = mode
						case "project":
							r.ProjectID = f.project
							r.Versions = mode
						}
						response, err := f.core.Submit(recoveryCtx, f.token, recKey(), r)
						effective := filter
						if effective == "" {
							effective = "active"
						}
						if effective != "all" && effective != state {
							Expect(err).To(HaveOccurred())
							continue
						}
						Expect(err).NotTo(HaveOccurred())
						var plan domain.CopyResult
						Expect(json.Unmarshal(response.Body, &plan)).To(Succeed())

						found := map[string]bool{}
						cursor := ""
						for {
							response, err = f.core.Submit(recoveryCtx, f.token, "", domain.CopyRequest{Action: "export.plan.show", ID: plan.PlanID, Cursor: cursor})
							Expect(err).NotTo(HaveOccurred())
							var page domain.CopyPlanPage
							Expect(json.Unmarshal(response.Body, &page)).To(Succeed())
							for _, v := range page.Items {
								Expect(found[v.VersionID]).To(BeFalse())
								found[v.VersionID] = true
							}
							if page.NextCursor == nil {
								break
							}
							cursor = *page.NextCursor
						}
						want := expected
						if selector == "version" {
							want = map[string]bool{f.version: true}
						} else if mode == "latest" {
							want = map[string]bool{latest: true}
						}
						Expect(found).To(Equal(want))
					}
				}
			}
		}
	}
})

func (f *recoveryFixture) waitCopyDone(jobID string) domain.Job {
	GinkgoHelper()
	var j domain.Job
	Eventually(func() string {
		Expect(f.core.PollCopy(recoveryCtx)).To(Succeed())
		var err error
		j, err = f.store.Job(recoveryCtx, jobID)
		Expect(err).NotTo(HaveOccurred())
		return j.State
	}).Should(Or(Equal("completed"), Equal("failed"), Equal("cancelled")))
	Expect(f.core.PollCopy(recoveryCtx)).To(Succeed())
	return j
}

var _ = It("T-016-07 export plans freeze membership across v2 publication", Label("unit"), func() {
	f := newRecoveryFixture()
	docID, v1 := f.document, f.version

	submitPlan := func(mode, dest string) domain.CopyResult {
		GinkgoHelper()
		resp, err := f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{
			Action:      "export.plan",
			DocumentID:  docID,
			Versions:    mode,
			Format:      "directory",
			Destination: dest,
			Records:     []string{"review", "notes", "references"},
		})
		Expect(err).NotTo(HaveOccurred())
		var plan domain.CopyResult
		Expect(json.Unmarshal(resp.Body, &plan)).To(Succeed())
		Expect(plan.PlanID).NotTo(BeEmpty())
		return plan
	}
	planAll := submitPlan("all", "/mem/export-all")
	planLatest := submitPlan("latest", "/mem/export-latest")

	// Publish v2 on the SAME document between export.plan and export.create.
	v2 := f.publishVersion(&docID, &v1, map[string]string{"hello.html": "<html>v2 after freeze</html>"})
	docAfter, err := f.store.Document(recoveryCtx, docID)
	Expect(err).NotTo(HaveOccurred())
	Expect(docAfter.LatestVersionID).To(Equal(v2))
	Expect(v2).NotTo(Equal(v1))

	for _, tc := range []struct {
		name string
		plan domain.CopyResult
	}{{"all", planAll}, {"latest", planLatest}} {
		showResp, err := f.core.Submit(recoveryCtx, f.token, "", domain.CopyRequest{Action: "export.plan.show", ID: tc.plan.PlanID})
		Expect(err).NotTo(HaveOccurred())
		var page domain.CopyPlanPage
		Expect(json.Unmarshal(showResp.Body, &page)).To(Succeed())
		Expect(page.Items).To(HaveLen(1), tc.name)
		Expect(page.Items[0].VersionID).To(Equal(v1), tc.name)

		execResp, err := f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "export.create", ID: tc.plan.PlanID})
		Expect(err).NotTo(HaveOccurred())
		var accepted domain.CopyResult
		Expect(json.Unmarshal(execResp.Body, &accepted)).To(Succeed())
		Expect(accepted.ID).To(Equal(tc.plan.PlanID))
		Expect(f.core.Process(recoveryCtx, accepted.JobID)).To(Succeed())
		j := f.waitCopyDone(accepted.JobID)
		Expect(j.State).To(Equal("completed"))
		// Frozen membership still contains only v1.
		showAfter, err := f.core.Submit(recoveryCtx, f.token, "", domain.CopyRequest{Action: "export.plan.show", ID: tc.plan.PlanID})
		Expect(err).NotTo(HaveOccurred())
		var pageAfter domain.CopyPlanPage
		Expect(json.Unmarshal(showAfter.Body, &pageAfter)).To(Succeed())
		Expect(pageAfter.Items).To(HaveLen(1))
		Expect(pageAfter.Items[0].VersionID).To(Equal(v1))
	}
})

var _ = It("Copies scoped export finalization failures retry the same frozen plan and explicit abandon releases only its output", Label("unit"), func() {
	f := newRecoveryFixture()
	for _, mode := range []string{"retry", "abandon"} {
		resp, err := f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{
			Action:      "export.plan",
			VersionID:   f.version,
			Format:      "directory",
			Destination: "/mem/export-" + mode,
		})
		Expect(err).NotTo(HaveOccurred())
		var plan domain.CopyResult
		Expect(json.Unmarshal(resp.Body, &plan)).To(Succeed())

		resp, err = f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "export.create", ID: plan.PlanID})
		Expect(err).NotTo(HaveOccurred())
		var first domain.CopyResult
		Expect(json.Unmarshal(resp.Body, &first)).To(Succeed())

		injected := errors.New("injected export publish failure")
		f.bytes.processFn = func(_ context.Context, jobID string) error {
			if err := f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
				return tx.AcquirePin(domain.Pin{ID: "pin-" + plan.ID, Kind: "backup", OwnerID: plan.ID, Hash: recHash("<html>main</html>")})
			}); err != nil {
				return err
			}
			return injected
		}
		Expect(f.core.Process(recoveryCtx, first.JobID)).To(Succeed())
		j := f.waitCopyDone(first.JobID)
		f.bytes.processFn = nil
		Expect(j.State).To(Equal("failed"))
		Expect(f.pinCount(plan.ID)).To(Equal(1))

		if mode == "abandon" {
			_, err = f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "backup.abandon", ID: plan.ID, Confirmed: true})
			Expect(err).NotTo(HaveOccurred())
			Expect(f.pinCount(plan.ID)).To(Equal(0))
			Expect(f.bytes.abandonedIDs()).To(ContainElement(plan.ID))
			continue
		}

		resp, err = f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "export.create", ID: plan.PlanID})
		Expect(err).NotTo(HaveOccurred())
		var retry domain.CopyResult
		Expect(json.Unmarshal(resp.Body, &retry)).To(Succeed())
		Expect(retry.ID).To(Equal(first.ID))
		Expect(retry.JobID).NotTo(Equal(first.JobID))

		Expect(f.core.Process(recoveryCtx, retry.JobID)).To(Succeed())
		j = f.waitCopyDone(retry.JobID)
		Expect(j.State).To(Equal("completed"))
		Expect(f.pinCount(plan.ID)).To(Equal(0))
	}
})

var _ = It("CR1 G7 terminal failed job still owns its phase until the dispatcher collects it", Label("unit"), func() {
	f := newRecoveryFixture()
	resp, err := f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "backup.create", Destination: "/mem/output"})
	Expect(err).NotTo(HaveOccurred())
	var accepted domain.CopyResult
	Expect(json.Unmarshal(resp.Body, &accepted)).To(Succeed())

	failedInDB, release := make(chan struct{}), make(chan struct{})
	f.bytes.processFn = func(_ context.Context, jobID string) error {
		if err := f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
			set, e := tx.CopySet(accepted.ID)
			if e != nil {
				return e
			}
			j, e := tx.Job(jobID)
			if e != nil {
				return e
			}
			return app.FailCopy(tx, set, jobID, j.AttemptGeneration, "copy_io_failure")
		}); err != nil {
			return err
		}
		close(failedInDB)
		<-release
		return errors.New("snapshot failed")
	}

	Expect(f.core.Process(recoveryCtx, accepted.JobID)).To(Succeed())
	DeferCleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		Expect(f.core.StopCopies()).To(Succeed())
	})
	<-failedInDB

	// Job is already failed in store, yet active slot still fences resume.
	j, err := f.store.Job(recoveryCtx, accepted.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("failed"))
	_, err = f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "backup.resume", ID: accepted.ID})
	Expect(err).To(MatchError(domain.ErrTransition))

	// Release worker and drain via PollCopy; resume is now admitted.
	close(release)
	operation := recKey()
	Eventually(func() error {
		if e := f.core.PollCopy(recoveryCtx); e != nil {
			return e
		}
		_, e := f.core.Submit(recoveryCtx, f.token, operation, domain.CopyRequest{Action: "backup.resume", ID: accepted.ID})
		return e
	}).Should(Succeed())
})

var _ = DescribeTable("CR2 G7 stale cancelled selection cannot mutate retry or abandoned set", func(kind, mode string) {
	f := newRecoveryFixture()
	request := domain.CopyRequest{Action: "backup.create", Destination: "/mem/copy"}
	if kind == "export" {
		request.Action = "export.create"
		request.VersionID = f.version
		request.Format = "directory"
	}
	operation := recKey()
	r, err := f.core.Submit(recoveryCtx, f.token, operation, request)
	Expect(err).NotTo(HaveOccurred())
	var first domain.CopyResult
	Expect(json.Unmarshal(r.Body, &first)).To(Succeed())

	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
		jobs, e := tx.WorkJobs(64)
		Expect(jobs).To(ContainElement(HaveField("ID", first.JobID)))
		return e
	})).To(Succeed())
	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error { _, e := tx.CancelJob(first.JobID); return e })).To(Succeed())

	action := "backup.resume"
	if kind == "export" {
		action = "export.create"
	}
	if mode == "abandon" {
		action = "backup.abandon"
	}
	_, err = f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: action, ID: first.ID, Confirmed: mode == "abandon"})
	Expect(err).NotTo(HaveOccurred())

	var before domain.CopySet
	var j domain.Job
	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
		var e error
		before, e = tx.CopySet(first.ID)
		if e == nil {
			j, e = tx.Job(before.JobID)
		}
		return e
	})).To(Succeed())

	// Processing the stale cancelled first job must be refused and leave the new set/job untouched.
	Expect(f.core.Process(recoveryCtx, first.JobID)).To(MatchError(domain.ErrStaleWorker))
	Expect(f.core.StopCopies()).To(Succeed())
	var after domain.CopySet
	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error { var e error; after, e = tx.CopySet(first.ID); return e })).To(Succeed())
	Expect(after).To(Equal(before))
	current, err := f.store.Job(recoveryCtx, before.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(current).To(Equal(j))

	// Original operation key still replays the original acceptance.
	replay, err := f.core.Submit(recoveryCtx, f.token, operation, request)
	Expect(err).NotTo(HaveOccurred())
	var replayed domain.CopyResult
	Expect(json.Unmarshal(replay.Body, &replayed)).To(Succeed())
	Expect(replayed).To(Equal(first))

	if mode == "retry" {
		Expect(f.core.Process(recoveryCtx, before.JobID)).To(Succeed())
		Expect(f.waitCopyDone(before.JobID).State).To(Equal("completed"))
		Expect(f.core.Process(recoveryCtx, first.JobID)).To(MatchError(domain.ErrStaleWorker))
		Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error { var e error; after, e = tx.CopySet(first.ID); return e })).To(Succeed())
		Expect(after.Stage).To(Equal("complete"))
	}
},
	Entry("backup retry", "backup", "retry"),
	Entry("export retry", "export", "retry"),
	Entry("backup abandon", "backup", "abandon"),
	Entry("export abandon", "export", "abandon"),
	Label("unit"),
)

var _ = DescribeTable("CR2 G7 revoked authority stops both admission and worker-first paths with cancellation precedence", func(mode string) {
	f := newRecoveryFixture()
	r, err := f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "export.create", VersionID: f.version, Format: "directory", Destination: "/mem/export"})
	Expect(err).NotTo(HaveOccurred())
	var a domain.CopyResult
	Expect(json.Unmarshal(r.Body, &a)).To(Succeed())

	if mode == "admission" {
		f.changeProjectAccess()
		Expect(f.core.Process(recoveryCtx, a.JobID)).To(Succeed())
		j, err := f.store.Job(recoveryCtx, a.JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("failed"))
		Expect(j.Error).To(Equal("copy_authority_changed"))
		Expect(f.core.StopCopies()).To(Succeed())
		return
	}

	entered, release := make(chan struct{}), make(chan struct{})
	var unblock sync.Once
	f.bytes.processFn = func(turnCtx context.Context, jobID string) error {
		if err := f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
			return tx.AcquirePin(domain.Pin{ID: "pin-" + a.ID, Kind: "backup", OwnerID: a.ID, Hash: recHash("<html>main</html>")})
		}); err != nil {
			return err
		}
		close(entered)
		<-release
		return f.bytes.completeCopy(turnCtx, jobID)
	}
	DeferCleanup(func() { unblock.Do(func() { close(release) }); _ = f.core.StopCopies() })

	Expect(f.core.Process(recoveryCtx, a.JobID)).To(Succeed())
	<-entered

	f.changeProjectAccess()
	expected := "failed"
	if mode == "cancel" {
		Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error { _, e := tx.CancelJob(a.JobID); return e })).To(Succeed())
		expected = "cancelled"
	}
	unblock.Do(func() { close(release) })

	Eventually(func() string {
		Expect(f.core.PollCopy(recoveryCtx)).To(Succeed())
		j, _ := f.store.Job(recoveryCtx, a.JobID)
		return j.State
	}).Should(Equal(expected))

	Expect(f.pinCount(a.ID)).To(Equal(1))
	var set domain.CopySet
	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error { var e error; set, e = tx.CopySet(a.ID); return e })).To(Succeed())
	if mode == "cancel" {
		Expect(set.Stage).To(Equal("interrupted"))
	} else {
		Expect(set.Stage).To(Equal("failed"))
	}
},
	Entry("preclaim admission", "admission"),
	Entry("worker sees denial before polling", "worker"),
	Entry("cancel intent wins over failure", "cancel"),
	Label("unit"),
)

var _ = It("Copies restored_paused abandon requires reviewed recovery hold and clears runtime quarantine", Label("unit"), func() {
	f := newRecoveryFixture()
	resp, err := f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "backup.create", Destination: "/mem/backups"})
	Expect(err).NotTo(HaveOccurred())
	var accepted domain.CopyResult
	Expect(json.Unmarshal(resp.Body, &accepted)).To(Succeed())

	// Simulate restored_paused set from an earlier runtime generation under pending_review hold.
	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
		set := f.store.Ops.CopySets[accepted.ID]
		set.Stage = "restored_paused"
		set.Runtime = "prior-runtime-gen"
		set.Directory = "/mem/backups/" + set.ID
		f.store.Ops.CopySets[accepted.ID] = set
		f.store.Config.RecoveryHold = &domain.RecoveryHold{ID: "restore-hold-1", State: "pending_review"}
		return nil
	})).To(Succeed())

	_, err = f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "backup.abandon", ID: accepted.ID, Confirmed: true})
	Expect(err).To(MatchError(domain.ErrReconciliation))

	// After hold review, abandon succeeds and cancels the quarantined job.
	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error {
		f.store.Config.RecoveryHold.State = "reviewed"
		return nil
	})).To(Succeed())

	_, err = f.core.Submit(recoveryCtx, f.token, recKey(), domain.CopyRequest{Action: "backup.abandon", ID: accepted.ID, Confirmed: true})
	Expect(err).NotTo(HaveOccurred())

	var set domain.CopySet
	Expect(f.store.Write(recoveryCtx, func(tx app.WriteTx) error { var e error; set, e = tx.CopySet(accepted.ID); return e })).To(Succeed())
	Expect(set.Stage).To(Equal("abandoned"))
	j, err := f.store.Job(recoveryCtx, accepted.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("cancelled"))
})
