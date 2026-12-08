package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	"haeryong.local/haeryong/internal/adapters/http/v1"
	appauth "haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type commandFixture struct {
	w             *memWorld
	store         *storagetest.MemoryStore
	auth          *appauth.Service
	imports       *importer.Service
	configuration *config.Service
	selection     service.Selection
	profile       service.Profile
	base, token   string
	session       domain.Session
}

func newCommandFixture(t GinkgoTInterface) commandFixture {
	GinkgoHelper()
	ctx := context.Background()
	w := newMemWorld()
	s := w.Selection()
	Expect(w.fs.MkdirAll(path.Join(s.DataDir, "storage"), 0o700)).To(Succeed())

	store := storagetest.New()
	health, e := store.Health(ctx)
	Expect(e).NotTo(HaveOccurred())
	profile := service.Profile{
		Name:         s.Profile,
		ProfileID:    health.Library.ProfileID,
		LibraryID:    health.Library.ID,
		DataDir:      s.DataDir,
		ControlKey:   strings.Repeat("ab", 32),
		StorageState: "ready",
	}

	auth := appauth.New(store)
	imports := importer.New(store, auth, store, staging.New())
	configuration := config.New(store, auth, nil)
	base := w.NextOrigin()
	endpoint, _ := url.Parse(base)
	handler, e := httpauth.New(auth, httpauth.Policy{Hosts: []string{endpoint.Host}, Origins: []string{base}}, productRoutes{httpconfig.New(configuration), v1.New(query.New(store, auth, store), nil, nil), httpimports.New(imports)})
	Expect(e).NotTo(HaveOccurred())
	w.BindHandler(base, handler)

	pair, e := auth.CreatePairing(ctx, base, "command boundary owner", "fixture")
	Expect(e).NotTo(HaveOccurred())
	id, _ := service.NewID()
	_, e = auth.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: id, Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	poll, e := auth.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(e).NotTo(HaveOccurred())
	session, e := auth.Authenticate(ctx, poll.Token)
	Expect(e).NotTo(HaveOccurred())

	return commandFixture{w: w, store: store, auth: auth, imports: imports, configuration: configuration, selection: s, profile: profile, base: base, token: poll.Token, session: session}
}

var _ = It("TestActualCLIConfigurationPostcommitExpiryRetainsPendingUntilOriginalOutcome", Label("integration"), func() {
	t := GinkgoT()
	f := newCommandFixture(t)
	ctx := context.Background()
	future := time.Now().UTC().Add(2 * time.Hour)
	f.auth.Now = func() time.Time { return future }
	f.configuration.Now = func() time.Time { return future }
	root, flags := f.w.CallerProfile(f.selection, f.session, f.token, f.base)
	input := path.Join(f.w.MemDir(), "expiry.json")
	Expect(f.w.fs.WriteFile(input, []byte(`{"security":{"session_absolute_seconds":3600}}`), 0o600)).To(Succeed())

	planned := wCLI(f.w, 0, append([]string{"config", "plan", input}, flags...)...)
	var plan struct {
		Data struct {
			Result domain.ConfigurationPlan `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(planned, &plan)).To(Succeed())

	args := append([]string{"config", "apply", plan.Data.Result.ID, "--expected-config-revision", strconv.FormatInt(plan.Data.Result.BaseRevision, 10), "--confirmed"}, flags...)
	wCLI(f.w, 3, args...)
	journal := f.w.ReadJournal(root, plan.Data.Result.ID)
	Expect(journal.Response != nil || journal.Phase == "failed").To(BeFalse(), "response guard denial was recorded as original mutation failure")

	current, e := f.store.Configuration(ctx)
	Expect(e).NotTo(HaveOccurred())
	Expect(current.Revision).To(Equal(plan.Data.Result.BaseRevision + 1))

	pair, e := f.auth.CreatePairing(ctx, f.base, "new valid owner", "fresh")
	Expect(e).NotTo(HaveOccurred())
	i, _ := service.NewID()
	_, e = f.auth.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: i, Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	poll, e := f.auth.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.w.Env().SaveCredential(path.Join(root, "credential.json"), client.Credential{Endpoint: f.base, Profile: f.selection.Profile, LibraryID: f.session.LibraryID, Token: poll.Token})).To(Succeed())

	wCLI(f.w, 0, args...)
	journal = f.w.ReadJournal(root, plan.Data.Result.ID)
	Expect(journal.Response).NotTo(BeNil())
	Expect(journal.Response.Status).To(Equal(200))

	after, e := f.store.Configuration(ctx)
	Expect(e).NotTo(HaveOccurred())
	Expect(after.Revision).To(Equal(current.Revision))
})

var _ = It("TestActualCLIQueuedSealCancelRetainsInputUntilExplicitAbandon", Label("integration"), func() {
	t := GinkgoT()
	f := newCommandFixture(t)
	ctx := context.Background()
	_, flags := f.w.CallerProfile(f.selection, f.session, f.token, f.base)
	api, e := f.w.NewClient(f.base, f.selection.Profile, client.Credential{Endpoint: f.base, Profile: f.selection.Profile, LibraryID: f.session.LibraryID, Token: f.token})
	Expect(e).NotTo(HaveOccurred())

	identity, e := api.Identity(ctx)
	Expect(e).NotTo(HaveOccurred())

	target, _ := json.Marshal(map[string]any{"project_id": identity.UnfiledProjectID, "document_id": nil})
	u, _ := service.NewID()
	created, e := api.Create(ctx, u, importer.CreateRequest{Purpose: "result", InputMode: "file", SelectionName: "retained.html", Target: target})
	Expect(e).NotTo(HaveOccurred())

	content := []byte("retained input after explicit job cancel")
	hash := sha256.Sum256(content)
	size := int64(len(content))
	ack, e := api.Put(ctx, created.ID, importer.Chunk{Path: "_input", Kind: "file", Hash: hex.EncodeToString(hash[:]), Length: &size, Final: true}, bytes.NewReader(content))
	Expect(e).NotTo(HaveOccurred())

	checkStatus := func(wantBytes string, wantCount int64) {
		GinkgoHelper()
		command := "status"
		if wantCount == 0 {
			command = "doctor"
		}
		out := wCLI(f.w, 0, append([]string{command}, flags...)...)
		var view struct {
			Data struct {
				Storage domain.StagingSummary `json:"storage"`
				Source  struct {
					Available bool   `json:"available"`
					Reason    string `json:"reason"`
				} `json:"source"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(out, &view)).To(Succeed())
		Expect(view.Data.Storage.Bytes).To(Equal(wantBytes))
		Expect(view.Data.Storage.PendingUploads).To(Equal(wantCount))
		Expect(view.Data.Storage.PendingUploadsURL).To(Equal("/api/v1/uploads"))
		Expect(view.Data.Source.Available).To(BeFalse())
		Expect(view.Data.Source.Reason).To(Equal("not_observed"))
	}
	checkStatus(strconv.Itoa(len(content)), 1)
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	s, _ := service.NewID()
	response, e := api.Complete(ctx, created.ID, s, cp)
	Expect(e).NotTo(HaveOccurred())

	var job struct {
		ID string `json:"job_id"`
	}
	Expect(json.Unmarshal(response.Body, &job)).To(Succeed())

	wCLI(f.w, 0, append([]string{"jobs", "cancel", job.ID}, flags...)...)
	j, e := f.store.Job(ctx, job.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("cancelled"))

	detail, e := api.Upload(ctx, created.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(detail.State).To(Equal("open"))
	Expect(detail.StagingBytes).To(Equal(strconv.Itoa(len(content))))

	wCLI(f.w, 0, append([]string{"uploads", "abandon", created.ID}, flags...)...)
	detail, e = api.Upload(ctx, created.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(detail.State).To(Equal("abandoned"))
	Expect(f.store.Collect(ctx, domain.Object{Hash: hex.EncodeToString(hash[:]), Size: size})).To(Succeed())

	checkStatus("0", 0)
})

var _ = It("TestActualHTTPConfigurationAndStatusScopedDenialUsesCanonicalCode", Label("integration"), func() {
	t := GinkgoT()
	f := newCommandFixture(t)
	ctx := context.Background()
	principal, binding, credential := newIDForCommand(t), newIDForCommand(t), newIDForCommand(t)
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		library, e := tx.Library()
		if e != nil {
			return e
		}
		scope := domain.CredentialScope{Kind: "workflow", Actions: []string{"project.read"}, ProjectIDs: []string{library.UnfiledProjectID}}
		if e = tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: binding, Active: true, Scope: scope}); e != nil {
			return e
		}
		project, e := tx.Scope(library.UnfiledProjectID)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: credential, PrincipalID: principal, TokenHash: sec.Verifier("workflow", token), AuthEpoch: library.AuthEpoch, Scope: scope, Permissions: map[string]int64{library.UnfiledProjectID: project.Project.PermissionsRevision}, ConfigRevision: project.ConfigRevision, CreatedAt: time.Now().UTC().Truncate(time.Millisecond)})
	})).To(Succeed())

	api, e := f.w.NewClient(f.base, f.selection.Profile, client.Credential{Endpoint: f.base, Profile: f.selection.Profile, LibraryID: f.session.LibraryID, Token: token})
	Expect(e).NotTo(HaveOccurred())

	for _, p := range []string{"/api/v1/configuration", "/api/v1/status"} {
		_, e = api.JSON(ctx, "GET", p, "", nil, nil)
		var denied *client.Error
		Expect(errors.As(e, &denied)).To(BeTrue(), fmt.Sprintf("scoped %s canonical denial: %v", p, e))
		Expect(denied.Status).To(Equal(403))
		Expect(denied.Code).To(Equal("FORBIDDEN"))
	}
})

func newIDForCommand(t GinkgoTInterface) string {
	GinkgoHelper()
	id, e := service.NewID()
	Expect(e).NotTo(HaveOccurred())
	return id
}
