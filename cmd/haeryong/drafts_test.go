package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
)

var _ = It("GCLI05 draft CLI retains whole replacement, exact validators and physical lost-response replay without reopening removed input or reexecuting generation", Label("integration"), func() {
	t := GinkgoT()
	ctx := context.Background()
	w := newMemWorld()
	s := w.Selection()
	wInitProfile(w, s)
	var dropped atomic.Bool
	var patches atomic.Int32
	daemon := startGenerationCLIApplication(t, w, s, false, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			defer GinkgoRecover()
			if r.Method == "PATCH" && strings.HasPrefix(r.URL.Path, "/api/v1/drafts/") {
				patches.Add(1)
			}
			if r.Method == "PATCH" && strings.HasPrefix(r.URL.Path, "/api/v1/drafts/") && dropped.CompareAndSwap(false, true) {
				// Serve through the actual HTTP/application/store boundary, commit first,
				// then close the in-memory pipe connection before writing its response.
				captured := httptest.NewRecorder()
				next.ServeHTTP(captured, r)
				Expect(captured.Code).To(Equal(200), "first draft replace PATCH failed: status=%d body=%s ctxErr=%v", captured.Code, strings.TrimSpace(captured.Body.String()), r.Context().Err())
				conn, _, e := rw.(http.Hijacker).Hijack()
				Expect(e).NotTo(HaveOccurred())
				Expect(conn.Close()).To(Succeed())
				return
			}
			next.ServeHTTP(rw, r)
		})
	})
	owner, token := wBootstrapOwner(w, s, daemon.id.Endpoint, "draft CLI owner")
	root, flags := w.CallerProfile(s, owner, token, daemon.id.Endpoint)
	flags = append(flags, "--data-dir", s.DataDir)
	api, e := w.NewClient(daemon.id.Endpoint, s.Profile, client.Credential{Endpoint: daemon.id.Endpoint, Profile: s.Profile, LibraryID: owner.LibraryID, Token: token})
	Expect(e).NotTo(HaveOccurred())
	identity, e := api.Identity(ctx)
	Expect(e).NotTo(HaveOccurred())
	input := path.Join(w.MemDir(), "request.json")
	generationCLIInput(w, input, identity.UnfiledProjectID)
	generated := wCLI(w, 0, append([]string{"generate", "--request-file", input}, flags...)...)
	var accepted struct {
		Data struct {
			Result struct {
				DraftID string `json:"draft_id"`
			} `json:"result"`
		}
	}
	Expect(json.Unmarshal(generated, &accepted)).To(Succeed())
	id := accepted.Data.Result.DraftID
	Expect(id).NotTo(BeEmpty())
	wCLI(w, 0, append([]string{"drafts", "list"}, flags...)...)
	wCLI(w, 0, append([]string{"drafts", "show", id}, flags...)...)
	var before importer.DraftView
	_, e = api.JSON(ctx, "GET", "/api/v1/drafts/"+id, "", nil, &before)
	Expect(e).NotTo(HaveOccurred())
	tree := path.Join(w.MemDir(), "replacement")
	Expect(w.fs.MkdirAll(path.Join(tree, "empty"), 0o700)).To(Succeed())
	Expect(w.fs.MkdirAll(path.Join(tree, "nested"), 0o700)).To(Succeed())
	Expect(w.fs.WriteFile(path.Join(tree, "read.html"), []byte(`<a href="nested/next.html">next</a><script src="behavior.js"></script>`), 0o600)).To(Succeed())
	Expect(w.fs.WriteFile(path.Join(tree, "nested/next.html"), []byte("<h1>replacement</h1>"), 0o600)).To(Succeed())
	Expect(w.fs.WriteFile(path.Join(tree, "behavior.js"), []byte("document.body.dataset.ready='yes'"), 0o600)).To(Succeed())
	Expect(w.fs.WriteFile(path.Join(tree, "attachment.bin"), []byte{0, 255, 1, 3}, 0o600)).To(Succeed())
	Expect(w.fs.Symlink("nested/next.html", path.Join(tree, "alias.html"))).To(Succeed())
	key, _ := service.NewID()
	wCLI(w, 0, append([]string{"drafts", "replace", id, "--input", tree, "--operation-id", key}, flags...)...)
	Expect(dropped.Load()).To(BeTrue())
	var after importer.DraftView
	_, e = api.JSON(ctx, "GET", "/api/v1/drafts/"+id, "", nil, &after)
	Expect(e).NotTo(HaveOccurred())
	Expect(after.Revision).To(Equal(before.Revision + 1))
	Expect(after.PayloadSHA).NotTo(Equal(before.PayloadSHA))
	state := w.State(root)
	journal, e := state.Load(key)
	Expect(e).NotTo(HaveOccurred())
	Expect(journal.Result.UploadID).NotTo(BeEmpty())
	Expect(journal.Preconditions["If-Match"]).To(Equal(before.ETag))
	beforeReplay := patches.Load()
	Expect(beforeReplay).To(BeNumerically(">=", 1))
	Expect(w.fs.RemoveAll(tree)).To(Succeed())
	wCLI(w, 0, append([]string{"drafts", "replace", id, "--input", tree, "--operation-id", key}, flags...)...)
	var replay importer.DraftView
	_, e = api.JSON(ctx, "GET", "/api/v1/drafts/"+id, "", nil, &replay)
	Expect(e).NotTo(HaveOccurred())
	Expect(replay).To(Equal(after))
	Expect(patches.Load()).To(Equal(beforeReplay))
	wCLI(w, 0, append([]string{"drafts", "history", id}, flags...)...)
	wCLI(w, 4, append([]string{"drafts", "publish", id, "--if-match", before.ETag}, flags...)...)
	publish, _ := service.NewID()
	wCLI(w, 0, append([]string{"drafts", "publish", id, "--operation-id", publish}, flags...)...)
	wCLI(w, 0, append([]string{"drafts", "publish", id, "--operation-id", publish}, flags...)...)
	var published importer.DraftView
	_, e = api.JSON(ctx, "GET", "/api/v1/drafts/"+id, "", nil, &published)
	Expect(e).NotTo(HaveOccurred())
	Expect(published.State).To(Equal("published"))
	Expect(published.PublishedVersionID).NotTo(BeNil())
	var files struct{ Items []struct{ Path, Kind string } }
	_, e = api.JSON(ctx, "GET", "/api/v1/versions/"+*published.PublishedVersionID+"/files", "", nil, &files)
	Expect(e).NotTo(HaveOccurred())
	paths := map[string]string{}
	for _, file := range files.Items {
		paths[file.Path] = file.Kind
	}
	Expect(paths).To(HaveKeyWithValue("empty", "directory"))
	Expect(paths).To(HaveKeyWithValue("alias.html", "symlink"))
	Expect(paths).To(HaveKeyWithValue("behavior.js", "file"))
	Expect(paths).To(HaveKeyWithValue("attachment.bin", "file"))
	Expect(daemon.driver.calls.Load()).To(Equal(int32(1)))
	wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	daemon.wait(t)
})

var _ = It("T4R3CLI04 each frozen draft action acknowledges definitive412 only after both outputs and preserves exact K body ETag", Label("integration"), func() {
	for _, verb := range []string{"reject", "replace", "publish"} {
		w, peer, state, j, args := r3CompositeCaller(GinkgoT(), verb, "answer", 412, "PRECONDITION_FAILED")
		Expect(run(w.Context(), args, c2RejectedOutput{}, io.Discard)).To(Equal(4))
		Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
		Expect(run(w.Context(), args, io.Discard, c2RejectedOutput{})).To(Equal(4))
		Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
		Expect(r3ErrorOperation(GinkgoT(), wCLI(w, 4, args...), 412)).To(Equal(j.OperationID))
		Expect(w.PendingOperations(state.RootDir())).To(BeEmpty())
		retained, e := state.Load(j.OperationID)
		Expect(e).NotTo(HaveOccurred())
		Expect(retained.FinalBody).To(Equal(j.FinalBody))
		Expect(retained.Preconditions).To(Equal(j.Preconditions))
		requests, _ := r3WireSnapshot(peer)
		Expect(requests).To(HaveLen(3))
		Expect(requests[1]).To(Equal(requests[0]))
		Expect(requests[2]).To(Equal(requests[0]))
	}
})

var _ = It("T4R3CLI05 draft early failed receipt acknowledges without new write while uncertain runtime and explicit operations retain identity", Label("integration"), func() {
	w, peer, state, j, args := r3CompositeCaller(GinkgoT(), "publish", "recorded", 503, "SERVICE_RECOVERING")
	Expect(r3ErrorOperation(GinkgoT(), wCLI(w, 5, args...), 503)).To(Equal(j.OperationID))
	Expect(w.PendingOperations(state.RootDir())).To(BeEmpty())
	retained, e := state.Load(j.OperationID)
	Expect(e).NotTo(HaveOccurred())
	Expect(retained.Response.Status).To(Equal(503))
	requests, _ := r3WireSnapshot(peer)
	Expect(requests).To(BeEmpty())
	for _, row := range []struct {
		mode   string
		status int
		code   string
		exit   int
	}{{"answer", 401, "SESSION_EXPIRED", 3}, {"answer", 403, "FORBIDDEN", 3}, {"answer", 503, "SERVICE_RECOVERING", 5}, {"lost", 0, "", 5}, {"decode", 0, "", 5}, {"runtime", 0, "", 6}} {
		w, peer, state, j, args = r3CompositeCaller(GinkgoT(), "reject", row.mode, row.status, row.code)
		if row.mode == "runtime" {
			peer.mu.Lock()
			peer.runtime = "changed-runtime"
			peer.mu.Unlock()
		}
		Expect(r3ErrorOperation(GinkgoT(), wCLI(w, row.exit, args...), -1)).To(Equal(j.OperationID))
		Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
		retained, e = state.Load(j.OperationID)
		Expect(e).NotTo(HaveOccurred())
		Expect(retained.Preconditions).To(Equal(j.Preconditions))
		Expect(retained.FinalBody).To(Equal(j.FinalBody))
		requests, _ = r3WireSnapshot(peer)
		if row.mode == "runtime" {
			Expect(requests).To(BeEmpty())
		}
	}
	w, _, state, j, args = r3CompositeCaller(GinkgoT(), "publish", "answer", 412, "PRECONDITION_FAILED")
	args = append(args, "--operation-id", j.OperationID)
	wCLI(w, 4, args...)
	Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
})

var _ = It("T4R3CLI06 normal concurrent draft mutation refuses the frozen CLI validator then a new automatic command captures current state", Label("integration"), func() {
	t := GinkgoT()
	ctx := context.Background()
	w := newMemWorld()
	s := w.Selection()
	wInitProfile(w, s)
	var interleaved atomic.Bool
	daemon := startGenerationCLIApplication(t, w, s, false, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if r.Method == "PATCH" && strings.HasPrefix(r.URL.Path, "/api/v1/drafts/") && interleaved.CompareAndSwap(false, true) {
				// A second ordinary authenticated command wins before the original request.
				other := r.Clone(r.Context())
				other.Header = r.Header.Clone()
				key, _ := service.NewID()
				other.Header.Set("Idempotency-Key", key)
				body := `{"action":"reject"}`
				other.Body = io.NopCloser(strings.NewReader(body))
				other.ContentLength = int64(len(body))
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, other)
				Expect(rec.Code).To(Equal(200))
			}
			next.ServeHTTP(rw, r)
		})
	})
	owner, token := wBootstrapOwner(w, s, daemon.id.Endpoint, "concurrent draft owner")
	root, flags := w.CallerProfile(s, owner, token, daemon.id.Endpoint)
	flags = append(flags, "--data-dir", s.DataDir)
	api, e := w.NewClient(daemon.id.Endpoint, s.Profile, client.Credential{Endpoint: daemon.id.Endpoint, Profile: s.Profile, LibraryID: owner.LibraryID, Token: token})
	Expect(e).NotTo(HaveOccurred())
	identity, e := api.Identity(ctx)
	Expect(e).NotTo(HaveOccurred())
	input := path.Join(w.MemDir(), "request.json")
	generationCLIInput(w, input, identity.UnfiledProjectID)
	generated := wCLI(w, 0, append([]string{"generate", "--request-file", input}, flags...)...)
	var result struct {
		Data struct {
			Result struct {
				Draft string `json:"draft_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(generated, &result)).To(Succeed())
	id := result.Data.Result.Draft
	Expect(id).NotTo(BeEmpty())
	args := append([]string{"drafts", "reject", id}, flags...)
	first := r3ErrorOperation(t, wCLI(w, 4, args...), 412)
	Expect(interleaved.Load()).To(BeTrue())
	Expect(w.PendingOperations(root)).NotTo(ContainElement(first))
	state := w.State(root)
	original, e := state.Load(first)
	Expect(e).NotTo(HaveOccurred())
	var current importer.DraftView
	_, e = api.JSON(ctx, "GET", "/api/v1/drafts/"+id, "", nil, &current)
	Expect(e).NotTo(HaveOccurred())
	Expect(current.State).To(Equal("rejected"))
	Expect(current.ETag).NotTo(Equal(original.Preconditions["If-Match"]))
	second := r3ErrorOperation(t, wCLI(w, 4, args...), 409)
	Expect(second).NotTo(Equal(first))
	fresh, e := state.Load(second)
	Expect(e).NotTo(HaveOccurred())
	Expect(fresh.Preconditions["If-Match"]).To(Equal(current.ETag))
	Expect(original.FinalBody).To(Equal(fresh.FinalBody))
	Expect(daemon.driver.calls.Load()).To(Equal(int32(1)))
	wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	daemon.wait(t)
})

var _ = It("T4R3CLI01 frozen generation definitive refusals acknowledge only after both outputs and retain original journal", Label("integration"), func() {
	for _, status := range []int{400, 422} {
		w, peer, state, j, args := r3CompositeCaller(GinkgoT(), "generation", "answer", status, "INVALID_REQUEST")
		Expect(run(w.Context(), args, c2RejectedOutput{}, io.Discard)).To(Equal(2))
		Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
		Expect(run(w.Context(), args, io.Discard, c2RejectedOutput{})).To(Equal(2))
		Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
		out := wCLI(w, 2, args...)
		Expect(r3ErrorOperation(GinkgoT(), out, status)).To(Equal(j.OperationID))
		Expect(w.PendingOperations(state.RootDir())).To(BeEmpty())
		retained, e := state.Load(j.OperationID)
		Expect(e).NotTo(HaveOccurred())
		Expect(retained.FinalBody).To(Equal(j.FinalBody))
		Expect(retained.Identity).To(Equal(j.Identity))
		requests, _ := r3WireSnapshot(peer)
		Expect(requests).To(HaveLen(3))
		Expect(requests[1]).To(Equal(requests[0]))
		Expect(requests[2]).To(Equal(requests[0]))
		// A corrected new invocation rereads the same path only after that ACK.
		out = wCLI(w, 2, args...)
		Expect(r3ErrorOperation(GinkgoT(), out, status)).NotTo(Equal(j.OperationID))
		Expect(w.PendingOperations(state.RootDir())).To(BeEmpty())
	}
})

var _ = It("T4R3CLI02 frozen generation terminal receipt acknowledges while auth uncertain runtime and explicit identities remain pending", Label("integration"), func() {
	w, peer, state, j, args := r3CompositeCaller(GinkgoT(), "generation", "recorded", 503, "SERVICE_RECOVERING")
	out := wCLI(w, 5, args...)
	Expect(r3ErrorOperation(GinkgoT(), out, 503)).To(Equal(j.OperationID))
	Expect(w.PendingOperations(state.RootDir())).To(BeEmpty())
	retained, e := state.Load(j.OperationID)
	Expect(e).NotTo(HaveOccurred())
	Expect(retained.Phase).To(Equal("failed"))
	Expect(retained.Response.Status).To(Equal(503))
	requests, _ := r3WireSnapshot(peer)
	Expect(requests).To(BeEmpty())
	for _, row := range []struct {
		mode   string
		status int
		code   string
		exit   int
	}{{"answer", 401, "SESSION_EXPIRED", 3}, {"answer", 403, "FORBIDDEN", 3}, {"answer", 503, "SERVICE_RECOVERING", 5}, {"answer", 409, "OPERATION_RECONCILIATION_REQUIRED", 6}, {"lost", 0, "", 5}, {"decode", 0, "", 5}, {"runtime", 0, "", 6}} {
		w, peer, state, j, args = r3CompositeCaller(GinkgoT(), "generation", row.mode, row.status, row.code)
		if row.mode == "runtime" {
			peer.mu.Lock()
			peer.runtime = "changed-runtime"
			peer.mu.Unlock()
		}
		Expect(r3ErrorOperation(GinkgoT(), wCLI(w, row.exit, args...), -1)).To(Equal(j.OperationID))
		Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
		retained, e = state.Load(j.OperationID)
		Expect(e).NotTo(HaveOccurred())
		Expect(retained.FinalBody).To(Equal(j.FinalBody))
		requests, _ = r3WireSnapshot(peer)
		if row.mode == "runtime" {
			Expect(requests).To(BeEmpty())
		}
	}
	// Explicit replay must not ACK the automatic index, even for its same saved K.
	w, _, state, j, args = r3CompositeCaller(GinkgoT(), "generation", "answer", 422, "INVALID_REQUEST")
	args = append(args, "--operation-id", j.OperationID)
	wCLI(w, 2, args...)
	Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
})

var _ = It("T4R3CLI07 generation and draft failed-receipt persistence refusal cannot acknowledge an automatic index", Label("integration"), func() {
	for _, kind := range []string{"generation", "publish"} {
		w, peer, state, j, args := r3CompositeCaller(GinkgoT(), kind, "recorded", 503, "SERVICE_RECOVERING")
		original, e := state.Load(j.OperationID)
		Expect(e).NotTo(HaveOccurred())
		peer.mu.Lock()
		peer.beforeReceipt = func() { state.SetSaveError(errors.New("injected read-only journals")) }
		peer.mu.Unlock()
		// The current caller has already loaded its journal when the GET returns.
		code := run(w.Context(), args, io.Discard, io.Discard)
		state.SetSaveError(nil)
		Expect(code).To(Equal(5))
		Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
		retained, e := state.Load(j.OperationID)
		Expect(e).NotTo(HaveOccurred())
		Expect(retained).To(Equal(original))
		Expect(r3ErrorOperation(GinkgoT(), wCLI(w, 5, args...), 503)).To(Equal(j.OperationID))
		Expect(w.PendingOperations(state.RootDir())).To(BeEmpty())
		requests, _ := r3WireSnapshot(peer)
		Expect(requests).To(BeEmpty())
	}
})

var _ = It("T4R3CLI08 composite saved-result and fresh-validator reconciliation use exit6 without acknowledgement or new writes", Label("integration"), func() {
	w, peer, state, j, args := r3CompositeCaller(GinkgoT(), "generation", "accepted", 0, "")
	Expect(r3ErrorOperation(GinkgoT(), wCLI(w, 6, args...), -1)).To(Equal(j.OperationID))
	Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
	requests, _ := r3WireSnapshot(peer)
	Expect(requests).To(BeEmpty())
	w, peer, state, j, args = r3CompositeCaller(GinkgoT(), "publish", "invalid-validator", 0, "")
	// A fresh capture reads the normal current resource before preparing its journal.
	state.DeleteJournal(j.OperationID)
	Expect(r3ErrorOperation(GinkgoT(), wCLI(w, 6, args...), -1)).To(Equal(j.OperationID))
	Expect(w.PendingOperations(state.RootDir())).To(Equal([]string{j.OperationID}))
	requests, _ = r3WireSnapshot(peer)
	Expect(requests).To(BeEmpty())
})
