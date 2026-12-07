package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/clientstate"
	"haeryong.local/haeryong/internal/adapters/contentstore"
	importer "haeryong.local/haeryong/internal/application/import"
)

var _ = It("AWCLI03 omitted authoring key survives lost output and recovers before deleted mutable input without duplicate saves", Label("integration"), func() {
	t := GinkgoT()
	selected := selection(t)
	initProfile(t, selected)
	daemon := startGenerationCLIApplication(t, selected, false)
	owner, token := bootstrapOwnerCLI(t, selected, daemon.id.Endpoint, "authoring key owner")
	root, flags := callerProfile(t, selected, owner, token, daemon.id.Endpoint)
	flags = append(flags, "--data-dir", selected.DataDir)
	var opened struct{ Data importer.AuthoringView }
	raw := cli(t, 0, append([]string{"authoring", "open", "--project", selectedProject(t, flags)}, flags...)...)
	Expect(json.Unmarshal(raw, &opened)).To(Succeed())
	Expect(opened.Data.OperationID).NotTo(BeEmpty())
	Expect(os.WriteFile(filepath.Join(opened.Data.AbsolutePath, "payload.html"), []byte("exact saved"), 0600)).To(Succeed())
	input := filepath.Join(t.TempDir(), "selection.json")
	body, e := json.Marshal(opened.Data)
	Expect(e).To(Succeed())
	Expect(os.WriteFile(input, body, 0600)).To(Succeed())
	args := append([]string{"authoring", "submit", "--input", input}, flags...)
	opt, e := parse(args)
	Expect(e).To(Succeed())
	lost := errors.New("controlled output acknowledgement lost")
	var saved json.RawMessage
	e = authoringCommand(context.Background(), opt, func(value any) error {
		var e error
		saved, e = json.Marshal(value)
		Expect(e).To(Succeed())
		return lost
	})
	Expect(e).To(MatchError(lost))
	pending := pendingOperations(t, root)
	Expect(pending).To(HaveLen(1))
	var uncertain interface{ PendingOperationID() string }
	Expect(errors.As(e, &uncertain)).To(BeTrue(), "uncertain delivery identifies its protected owning operation")
	Expect(uncertain.PendingOperationID()).To(Equal(pending[0]))
	state, e := clientstate.New(root)
	Expect(e).To(Succeed())
	journal, e := state.Load(pending[0])
	Expect(e).To(Succeed())
	Expect(journal.OperationID).To(Equal(pending[0]))
	Expect(os.Remove(input)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(opened.Data.AbsolutePath, "payload.html"), []byte("later unsaved"), 0600)).To(Succeed())
	var replayed json.RawMessage
	e = authoringCommand(context.Background(), opt, func(value any) error { var e error; replayed, e = json.Marshal(value); return e })
	Expect(e).To(Succeed())
	Expect(replayed).To(MatchJSON(saved))
	var result struct {
		Operation string `json:"operation_id"`
		Draft     struct {
			ID string `json:"draft_id"`
		}
	}
	Expect(json.Unmarshal(replayed, &result)).To(Succeed())
	Expect(result.Operation).To(Equal(pending[0]))
	Expect(result.Draft.ID).NotTo(BeEmpty())
	Expect(pendingOperations(t, root)).To(BeEmpty())
	bytes, e := os.ReadFile(filepath.Join(opened.Data.AbsolutePath, "payload.html"))
	Expect(e).To(Succeed())
	Expect(string(bytes)).To(Equal("later unsaved"))
	var submitted struct {
		Work importer.AuthoringView `json:"work"`
	}
	Expect(json.Unmarshal(replayed, &submitted)).To(Succeed())
	releasedInput := filepath.Join(t.TempDir(), "submitted.json")
	body, e = json.Marshal(submitted.Work)
	Expect(e).To(Succeed())
	Expect(os.WriteFile(releasedInput, body, 0600)).To(Succeed())
	var released struct{ Data importer.AuthoringView }
	Expect(json.Unmarshal(cli(t, 0, append([]string{"authoring", "release", "--input", releasedInput}, flags...)...), &released)).To(Succeed())
	Expect(released.Data.OperationID).NotTo(BeEmpty())
	var discovered struct{ Data importer.AuthoringView }
	Expect(json.Unmarshal(cli(t, 0, append([]string{"authoring", "show", "--receipt", released.Data.OperationID}, flags...)...), &discovered)).To(Succeed())
	Expect(discovered.Data.WorkID).To(Equal(opened.Data.WorkID))
	Expect(discovered.Data.Precondition).To(Equal(released.Data.Precondition))

	// M5: Reusing a completed --operation-id with a different --work exits 4 (conflict).
	var otherOpened struct{ Data importer.AuthoringView }
	otherRaw := cli(t, 0, append([]string{"authoring", "open", "--project", selectedProject(t, flags)}, flags...)...)
	Expect(json.Unmarshal(otherRaw, &otherOpened)).To(Succeed())
	Expect(otherOpened.Data.WorkID).NotTo(Equal(opened.Data.WorkID))
	otherInput := filepath.Join(t.TempDir(), "other-opened.json")
	otherBody, e := json.Marshal(otherOpened.Data)
	Expect(e).To(Succeed())
	Expect(os.WriteFile(otherInput, otherBody, 0600)).To(Succeed())
	cli(t, 4, append([]string{"authoring", "release", "--work", otherOpened.Data.WorkID, "--input", otherInput, "--operation-id", released.Data.OperationID}, flags...)...)
	Expect(daemon.driver.calls.Load()).To(BeZero())
})

// Prepare the existing foundation fault hook before the endpoint starts. Only
// its atomic enable flag changes while requests run; no live store is replaced.
func startAuthoringReadCLI(t GinkgoTInterface, selected service.Selection, enabled *atomic.Bool) *generationCLIApplication {
	store := foundation.New(nil)
	auth := appauth.New(store)
	imports := importer.New(store, auth, store, staging.New())
	var fault *contentstore.Store
	endpoint := &localcontrol.HTTP{Auth: auth, Authoring: &importer.Authoring{Core: imports}, Product: func(origin string) (http.Handler, error) {
		var e error
		fault, e = contentstore.New(filepath.Join(selected.DataDir, "storage"), contentstore.WithFault(func(boundary contentstore.Boundary) error {
			if enabled.Load() && boundary == contentstore.Write {
				return contentstore.ErrIntegrity
			}
			return nil
		}))
		if e != nil {
			return nil, e
		}
		store.Objects = fault
		cfg, e := store.Configuration(context.Background())
		if e != nil {
			return nil, e
		}
		return productHandler(auth, origin, cfg.Value, productRoutes{httpimports.New(imports), httpv1.New(query.New(store, auth, store), nil, func() (string, string) { return origin, "" })})
	}}
	runner := service.Runner{Selection: selected, Port: availablePort(t), Storage: store, Endpoint: endpoint, Work: imports.Run}
	ctx, cancel := context.WithCancel(context.Background())
	app := &generationCLIApplication{done: make(chan error, 1), cancel: cancel, driver: &generationCLIOutcome{store: store}}
	ready := make(chan service.Identity, 1)
	go func() { app.done <- runner.Run(ctx, func(id service.Identity) { ready <- id }); close(app.done) }()
	Eventually(ready, 8*time.Second).Should(Receive(&app.id))
	DeferCleanup(func() {
		cancel()
		var e error
		Eventually(app.done, 8*time.Second).Should(Receive(&e))
		Expect(e).To(Succeed())
		Expect(fault.Close()).To(Succeed())
	})
	return app
}

var _ = It("AWCLI04 saved Reopen integrity is unavailable with its protected owning ID and exact retry", Label("integration"), func() {
	t := GinkgoT()
	selected := selection(t)
	initProfile(t, selected)
	var enabled atomic.Bool
	daemon := startAuthoringReadCLI(t, selected, &enabled)
	owner, token := bootstrapOwnerCLI(t, selected, daemon.id.Endpoint, "saved recovery CLI owner")
	root, flags := callerProfile(t, selected, owner, token, daemon.id.Endpoint)
	flags = append(flags, "--data-dir", selected.DataDir)
	var opened struct{ Data importer.AuthoringView }
	Expect(json.Unmarshal(cli(t, 0, append([]string{"authoring", "open", "--project", selectedProject(t, flags)}, flags...)...), &opened)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(opened.Data.AbsolutePath, "payload.html"), []byte("exact saved bytes"), 0600)).To(Succeed())
	input := filepath.Join(t.TempDir(), "selection.json")
	body, e := json.Marshal(opened.Data)
	Expect(e).To(Succeed())
	Expect(os.WriteFile(input, body, 0600)).To(Succeed())
	var submitted struct {
		Data struct{ Work importer.AuthoringView }
	}
	Expect(json.Unmarshal(cli(t, 0, append([]string{"authoring", "submit", "--input", input}, flags...)...), &submitted)).To(Succeed())
	body, e = json.Marshal(submitted.Data.Work)
	Expect(e).To(Succeed())
	Expect(os.WriteFile(input, body, 0600)).To(Succeed())
	var released struct{ Data importer.AuthoringView }
	Expect(json.Unmarshal(cli(t, 0, append([]string{"authoring", "release", "--input", input}, flags...)...), &released)).To(Succeed())
	body, e = json.Marshal(released.Data)
	Expect(e).To(Succeed())
	Expect(os.WriteFile(input, body, 0600)).To(Succeed())
	enabled.Store(true)
	args := append([]string{"authoring", "reopen", "--work", opened.Data.WorkID, "--input", input}, flags...)
	var failed struct {
		Data struct {
			OperationID string `json:"operation_id"`
		}
		Error struct {
			Code    string
			Message string
		}
	}
	Expect(json.Unmarshal(cli(t, 5, args...), &failed)).To(Succeed())
	Expect(failed.Error.Code).To(Equal("UNAVAILABLE"))
	Expect(failed.Error.Message).To(ContainSubstring("CONTENT_INTEGRITY_ERROR"))
	Expect(failed.Data.OperationID).NotTo(BeEmpty())
	Expect(pendingOperations(t, root)).To(Equal([]string{failed.Data.OperationID}))
	enabled.Store(false)
	Expect(os.Remove(input)).To(Succeed())
	var recovered struct{ Data importer.AuthoringView }
	Expect(json.Unmarshal(cli(t, 0, args...), &recovered)).To(Succeed())
	Expect(recovered.Data.OperationID).To(Equal(failed.Data.OperationID))
	Expect(recovered.Data.WorkID).To(Equal(opened.Data.WorkID))
	bytes, e := os.ReadFile(filepath.Join(recovered.Data.AbsolutePath, "payload.html"))
	Expect(e).To(Succeed())
	Expect(string(bytes)).To(Equal("exact saved bytes"))
	Expect(pendingOperations(t, root)).To(BeEmpty())
	Expect(daemon.driver.calls.Load()).To(BeZero())
})

func selectedProject(t GinkgoTInterface, flags []string) string {
	var projects struct {
		Data struct {
			Items []struct {
				ID string `json:"project_id"`
			}
		}
	}
	Expect(json.Unmarshal(cli(t, 0, append([]string{"projects", "list"}, flags...)...), &projects)).To(Succeed())
	Expect(projects.Data.Items).NotTo(BeEmpty())
	return projects.Data.Items[0].ID
}
