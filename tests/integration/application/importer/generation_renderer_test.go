package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	"haeryong.local/haeryong/internal/application/render"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/portband"
)

// This exercises the actual origins ledger and renderer sockets, not ReadFile
// alone: publication can succeed with an identity the renderer must refuse.
var _ = It("GGEN21 generated publication and saved continuation retain a UUID whole set through draft history and real renderer delivery", Label("integration"), func() {
	for _, resumed := range []bool{false, true} {
		func() {
			f := newFixture(GinkgoT())
			// Use a test-local single-port pool allocated from this worker's disjoint
			// port band, never the owner's default 9281 pool.
			port := portband.MustPort(GinkgoT())
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				configuration, e := tx.Configuration()
				if e != nil {
					return e
				}
				var value map[string]any
				if e = json.Unmarshal(configuration.Value, &value); e != nil {
					return e
				}
				value["network"].(map[string]any)["renderer_pool"] = map[string]any{"base_port": port, "count": 1}
				configuration.Value, e = json.Marshal(value)
				if e != nil {
					return e
				}
				return tx.SetConfiguration(configuration, configuration.Revision)
			})).To(Succeed())
			g := generationJob(f, "publish", nil, nil)
			driver := &generationDriver{data: generationArchive()}
			p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
			if resumed {
				preparation := errors.New("controlled pre-import interruption after complete saved output")
				p.Prepare = func(context.Context, domain.ProviderAttempt) error { return preparation }
				Expect(errors.Is(p.Process(ctx, g.JobID), preparation)).To(BeTrue())
				job, e := f.store.Job(ctx, g.JobID)
				Expect(e).NotTo(HaveOccurred())
				Expect(job.State).To(Equal("paused"))
				f.reopen(GinkgoT())
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					_, e := tx.ResumeProviderJob(g.JobID, job.AttemptGeneration, "continue")
					return e
				})).To(Succeed())
				p.Driver = nil
				p.Prepare = f.core.PrepareGeneration
			}
			Expect(p.Process(ctx, g.JobID)).To(Succeed())
			Expect(driver.calls.Load()).To(Equal(int32(1)))
			version, e := f.store.Version(ctx, g.VersionID)
			Expect(e).NotTo(HaveOccurred())
			var renderer *render.Service
			renderer, e = render.New(f.store, f.auth, f.store, render.Options{AppStateDir: filepath.Join(GinkgoT().TempDir(), "renderer-origins"), NewServer: func(origin string, binding render.Binding) render.Server {
				return httprenderer.New(renderer, origin, binding)
			}})
			Expect(e).NotTo(HaveOccurred())
			defer func() { Expect(renderer.Shutdown()).To(Succeed()) }()
			opened, e := renderer.Open(ctx, f.token, key(GinkgoT()), version.ID)
			Expect(e).NotTo(HaveOccurred())
			var delivery struct {
				Origin  string `json:"render_origin"`
				Handoff struct {
					URL    string `json:"url"`
					Secret string `json:"secret"`
				} `json:"handoff"`
			}
			Expect(json.Unmarshal(opened.Body, &delivery)).To(Succeed())
			jar, e := cookiejar.New(nil)
			Expect(e).NotTo(HaveOccurred())
			client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
			defer client.CloseIdleConnections()
			handoff, e := client.PostForm(delivery.Handoff.URL+"?page="+url.QueryEscape("/read.html"), url.Values{"secret": {delivery.Handoff.Secret}})
			Expect(e).NotTo(HaveOccurred())
			Expect(handoff.StatusCode).To(Equal(200))
			Expect(handoff.Body.Close()).To(Succeed())
			for _, page := range []string{"read.html", "nested/next.html", "assets/app.js"} {
				request, e := http.NewRequest(http.MethodGet, delivery.Origin+"/"+page, nil)
				Expect(e).NotTo(HaveOccurred())
				request.Header.Set("Sec-Fetch-Site", "same-origin")
				response, e := client.Do(request)
				Expect(e).NotTo(HaveOccurred())
				body, e := io.ReadAll(response.Body)
				Expect(e).NotTo(HaveOccurred())
				Expect(response.Body.Close()).To(Succeed())
				Expect(response.StatusCode).To(Equal(200), page)
				Expect(string(body)).To(ContainSubstring(page))
			}
			// The real missed consumer above decides validity first. These assertions
			// check stable retained ownership, not a particular UUID allocation scheme.
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				attempts, e := tx.ProviderAttempts(g.JobID)
				if e != nil {
					return e
				}
				Expect(attempts).To(HaveLen(1))
				Expect(attempts[0].State).To(Equal("result_saved"))
				Expect(attempts[0].JobID).To(Equal(g.JobID))
				intent, e := tx.GenerationIntent(g.JobID)
				if e != nil {
					return e
				}
				Expect(intent.ContentSetID).To(Equal(version.ContentSetID))
				draft, e := tx.Draft(g.DraftID)
				if e != nil {
					return e
				}
				Expect(draft.ContentSetID).To(Equal(version.ContentSetID))
				history, e := tx.DraftHistory(g.DraftID, 0, 64)
				if e != nil {
					return e
				}
				Expect(history).To(HaveLen(3))
				Expect(history[0].ContentSetID).To(BeEmpty())
				Expect(history[1].ContentSetID).To(Equal(version.ContentSetID))
				Expect(history[2].ContentSetID).To(Equal(version.ContentSetID))
				// Existing ownership protection must keep the exact directory inventory.
				Expect(errors.Is(tx.DiscardContentSet(version.ContentSetID), domain.ErrPinned)).To(BeTrue())
				entries, e := tx.Entries(version.ContentSetID, "", 64)
				Expect(entries).To(HaveLen(6))
				return e
			})).To(Succeed())
		}()
	}
})
