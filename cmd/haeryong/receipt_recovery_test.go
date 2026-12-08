package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	"haeryong.local/haeryong/internal/adapters/http/v1"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("TestActualCLIRecoveryDistinguishesPendingReconcilingAndCommitted", Label("integration"), func() {
	for _, stateName := range []string{"accepted", "reconciling", "post_reconciling", "failed", "failed_auto", "post_accepted"} {
		func() {
			By(stateName)
			ctx := context.Background()
			w := newMemWorld()
			sel := w.Selection()
			store := storagetest.New()
			health, e := store.Health(ctx)
			Expect(e).NotTo(HaveOccurred())

			auth := appauth.New(store)
			imports := importer.New(store, auth, store, staging.New())
			base := w.NextOrigin()
			u, _ := url.Parse(base)
			h, e := httpauth.New(auth, httpauth.Policy{Hosts: []string{u.Host}, Origins: []string{base}}, productRoutes{v1.New(query.New(store, auth, store), nil, nil), httpimports.New(imports)})
			Expect(e).NotTo(HaveOccurred())

			lookedUp := make(chan struct{}, 8)
			w.BindHandler(base, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				h.ServeHTTP(rw, r)
				if strings.HasPrefix(r.URL.Path, "/api/v1/operations/") {
					select {
					case lookedUp <- struct{}{}:
					default:
					}
				}
			}))

			pair, e := auth.CreatePairing(ctx, base, "typed receipt fixture", "fixture")
			Expect(e).NotTo(HaveOccurred())
			approval, _ := service.NewID()
			_, e = auth.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: approval, Action: "approve"})
			Expect(e).NotTo(HaveOccurred())
			poll, e := auth.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
			Expect(e).NotTo(HaveOccurred())
			session, e := auth.Authenticate(ctx, poll.Token)
			Expect(e).NotTo(HaveOccurred())

			root, flags := w.CallerProfile(sel, session, poll.Token, base)
			caller := w.State(root)

			api, e := w.NewClient(base, sel.Profile, client.Credential{Endpoint: base, Profile: sel.Profile, LibraryID: health.Library.ID, Token: poll.Token})
			Expect(e).NotTo(HaveOccurred())
			identity, e := api.Identity(ctx)
			Expect(e).NotTo(HaveOccurred())

			operation, _ := service.NewID()
			request := domain.Request{Key: domain.OperationKey{PrincipalID: session.PrincipalID, OperationID: operation}, Method: "POST", Target: "/api/v1/packages/validate", Body: []byte(`{}`)}
			args := append([]string{"package", "validate", path.Join(w.MemDir(), "missing-original"), "--operation-id", operation}, flags...)
			var automaticInput transfer.Input
			if stateName == "failed_auto" {
				automaticInput = transfer.Input{Path: args[2], Validate: true}
				saved, e := caller.UsePending(ctx, identity, automaticInput, operation)
				Expect(e).NotTo(HaveOccurred())
				Expect(saved).To(Equal(operation))
				args = append([]string{"package", "validate", automaticInput.Path}, flags...)
			}
			uploadID := ""
			if strings.HasPrefix(stateName, "post_") {
				create, _ := service.NewID()
				body, _ := json.Marshal(map[string]any{"project_id": identity.UnfiledProjectID, "document_id": nil})
				r, e := imports.Create(ctx, poll.Token, create, importer.CreateRequest{Purpose: "result", InputMode: "file", SelectionName: "fixture", Target: body})
				Expect(e).NotTo(HaveOccurred())
				var upload struct {
					ID string `json:"upload_id"`
				}
				Expect(json.Unmarshal(r.Body, &upload)).To(Succeed())
				uploadID = upload.ID
				request.Target = "/api/v1/uploads/" + upload.ID + "/abandon"
				args = append([]string{"uploads", "abandon", upload.ID, "--operation-id", operation}, flags...)
			} else {
				Expect(caller.Save(transfer.Journal{OperationID: operation, Purpose: "validate", Identity: identity, Selection: transfer.Selection{ProjectID: identity.UnfiledProjectID}, Phase: "final_dispatch", FinalBody: request.Body})).To(Succeed())
			}

			Expect(store.Write(ctx, func(tx app.WriteTx) error {
				_, _, e := tx.ReserveOperation(request, nil)
				if e != nil {
					return e
				}
				if strings.HasPrefix(stateName, "failed") {
					return tx.CompleteOperation(request.Key, domain.Response{Status: 422, Body: []byte(`{"error":{"code":"PACKAGE_INVALID","message":"PACKAGE_INVALID","retryable":false,"details":{}}}`)})
				}
				if stateName != "accepted" && stateName != "post_accepted" {
					return tx.ReconcileOperation(request.Key)
				}
				return nil
			})).To(Succeed())

			commandCtx, cancel := context.WithTimeout(w.Context(), 8*time.Second)
			defer cancel()
			var stdout, stderr bytes.Buffer
			done := make(chan int, 1)
			go func() {
				defer GinkgoRecover()
				done <- run(commandCtx, args, &stdout, &stderr)
			}()

			if stateName == "accepted" || stateName == "post_accepted" {
				// Observe two polls of the accepted receipt so we prove pending
				// state is NOT treated as definitive success.
				for i := 0; i < 2; i++ {
					select {
					case code := <-done:
						Fail(fmt.Sprintf("pending receipt exited early with %d: %s %s", code, &stdout, &stderr))
					case <-lookedUp:
					case <-commandCtx.Done():
						Fail("original receipt was not queried")
					}
				}
				Expect(store.Write(ctx, func(tx app.WriteTx) error {
					if stateName == "post_accepted" {
						if e := tx.AbandonUpload(uploadID); e != nil {
							return e
						}
					}
					return tx.CompleteOperation(request.Key, domain.Response{Status: 200, Body: []byte(`{"valid":true}`)})
				})).To(Succeed())

				select {
				case code := <-done:
					Expect(code).To(Equal(0), "original accepted receipt did not finish: stdout=%s stderr=%s", &stdout, &stderr)
				case <-commandCtx.Done():
					Fail("same receipt was not polled")
				}
				journal, e := caller.Load(operation)
				Expect(e).NotTo(HaveOccurred())
				Expect(journal.Response).NotTo(BeNil())
				Expect(journal.Response.Status).To(Equal(200))
			} else {
				code := <-done
				want := 6
				if strings.HasPrefix(stateName, "failed") {
					want = 2
				}
				Expect(code).To(Equal(want), "reconciliation exit=%d want=%d stdout=%s stderr=%s", code, want, &stdout, &stderr)

				if strings.HasPrefix(stateName, "failed") {
					journal, e := caller.Load(operation)
					Expect(e).NotTo(HaveOccurred())
					Expect(journal.Response).NotTo(BeNil())
					Expect(journal.Response.Status).To(Equal(422))
					Expect(journal.Phase).To(Equal("failed"))

					if stateName == "failed_auto" {
						next, _ := service.NewID()
						saved, e := caller.UsePending(ctx, identity, automaticInput, next)
						Expect(e).NotTo(HaveOccurred())
						Expect(saved).To(Equal(next), "acknowledged failure blocks a new intended command")
					}
				}
				if stateName == "reconciling" {
					journal, e := caller.Load(operation)
					Expect(e).NotTo(HaveOccurred())
					Expect(journal.Response).To(BeNil())
					Expect(journal.Phase).To(Equal("final_dispatch"))
				}
			}
			receipt, e := store.Receipt(ctx, request.Key)
			Expect(e).NotTo(HaveOccurred())
			if stateName != "accepted" && stateName != "post_accepted" && !strings.HasPrefix(stateName, "failed") {
				Expect(receipt.State).To(Equal("reconciling"), "unknown operation was redispatched")
			}
		}()
	}
})
