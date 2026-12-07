package v1

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	"haeryong.local/haeryong/internal/application/query"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"
)

var _ = It("Annotations B-1 current-context stream stops on owner revocation", Label("integration"), func() {
	f := newFixture(GinkgoT())
	u := f.create()
	f.put(u, "hello.html", "file", []byte("<h1>Note context</h1>"))
	v := f.publish(u, nil)
	body, _ := json.Marshal(map[string]any{"page_path": "hello.html", "region_id": nil, "page_query": "", "page_fragment": "", "body": "note", "body_ref": nil, "selected_text": nil, "context": strings.Repeat("context 🌊", 40000), "context_ref": nil})
	response, e := f.query.AnnotationMutate(context.Background(), f.token, id(GinkgoT()), "POST", v.ID, "", body)
	Expect(e).NotTo(HaveOccurred())
	var note query.AnnotationView
	Expect(json.Unmarshal(response.Body, &note)).To(Succeed())
	actor, e := f.auth.Authenticate(context.Background(), f.token)
	Expect(e).NotTo(HaveOccurred())
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	handler, e := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{server.Listener.Addr().String()}, Origins: []string{origin}}, routes{New(f.query, nil, nil), httpimports.New(f.imports)})
	Expect(e).NotTo(HaveOccurred())
	revoked := make(chan error, 1)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(&packageRevokingWriter{ResponseWriter: w, afterFirstWrite: func() { _, e := f.auth.Revoke(context.Background(), f.token, actor.ID); revoked <- e }}, r)
	})
	server.Start()
	DeferCleanup(server.Close)
	request, e := http.NewRequest("GET", origin+"/api/v1/annotations/"+note.AnnotationID+"/context?revision=1", nil)
	Expect(e).NotTo(HaveOccurred())
	request.Header.Set("Authorization", "Bearer "+f.token)
	request.Header.Set("Origin", origin)
	result, e := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	Expect(e).NotTo(HaveOccurred())
	read, err := io.ReadAll(result.Body)
	result.Body.Close()
	Expect(<-revoked).To(Succeed())
	Expect(result.StatusCode).To(Equal(200))
	Expect(len(read)).To(BeNumerically(">", 0))
	Expect(len(read)).To(BeNumerically("<", len(strings.Repeat("context 🌊", 40000))))
	Expect(err).To(HaveOccurred())
})

var _ = It("T-016-07 uploaded annotation body streams exact bytes via body_ref.content_url, returns 404 in Trash, and recovers exact bytes on Restore", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	u := f.create()
	f.put(u, "hello.html", "file", []byte("<h1>Uploaded body note</h1>"))
	v := f.publish(u, nil)

	opID := id(t)
	bodyBytes := []byte("Uploaded Markdown note body with UTF-8 한글 & exact bytes\nline 2\n")
	sum := sha256.Sum256(bodyBytes)
	wantSHA := hex.EncodeToString(sum[:])

	// 1. Create and seal a purpose="body" upload bound to annotation_create.
	status, created := f.json("POST", "/api/v1/uploads", map[string]any{
		"purpose":        "body",
		"input_mode":     "object",
		"selection_name": "note.md",
		"target": map[string]any{
			"operation_id": opID,
			"action":       "annotation_create",
			"version_id":   v.ID,
			"page_path":    "hello.html",
		},
	})
	want(t, status, 201, created)
	uploadID := decoded[struct {
		ID string `json:"upload_id"`
	}](t, created).ID
	stPut, _, putBody := f.request("PUT", "/api/v1/uploads/"+uploadID+"/entries?path=_input&kind=file", bytes.NewReader(bodyBytes), map[string]string{
		"Content-Type":                 "application/octet-stream",
		"Haeryong-Upload-Offset":       "0",
		"Haeryong-Upload-Length":       strconv.Itoa(len(bodyBytes)),
		"Haeryong-Upload-Final":        "true",
		"Haeryong-Upload-Chunk-SHA256": wantSHA,
	})
	want(t, stPut, 200, putBody)
	detail := decoded[struct {
		Checkpoint map[string]any `json:"checkpoint"`
	}](t, putBody)
	cp := detail.Checkpoint
	cp["generation"] = int(cp["generation"].(float64)) + 1
	cp["complete_input"] = true
	stComp, compBody := f.json("POST", "/api/v1/uploads/"+uploadID+"/complete", map[string]any{"checkpoint": cp})
	want(t, stComp, 202, compBody)
	f.wait(decoded[struct {
		ID string `json:"job_id"`
	}](t, compBody).ID)

	// 2. Create annotation referencing body_ref via public HTTP route and verify body_ref.content_url.
	notePayload, err := json.Marshal(map[string]any{
		"page_path": "hello.html", "region_id": nil, "page_query": "", "page_fragment": "",
		"body": nil, "body_ref": map[string]string{"upload_id": uploadID},
		"selected_text": nil, "context": nil, "context_ref": nil,
	})
	Expect(err).NotTo(HaveOccurred())
	stNote, _, noteRaw := f.request("POST", "/api/v1/versions/"+v.ID+"/annotations", bytes.NewReader(notePayload), map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": opID,
	})
	want(t, stNote, 201, noteRaw)
	createdNote := decoded[struct {
		AnnotationID string `json:"annotation_id"`
		BodyRef      struct {
			ContentURL string `json:"content_url"`
			SHA256     string `json:"bytes_sha256"`
		} `json:"body_ref"`
	}](t, noteRaw)
	Expect(createdNote.BodyRef.ContentURL).To(Equal("/api/v1/annotations/" + createdNote.AnnotationID + "/body?revision=1"))
	Expect(createdNote.BodyRef.SHA256).To(Equal(wantSHA))

	stBody, _, streamed := f.request("GET", createdNote.BodyRef.ContentURL, nil, nil)
	want(t, stBody, 200, streamed)
	Expect(streamed).To(Equal(bodyBytes))

	// 3. Move document to Trash -> body_ref.content_url returns 404.
	doc, err := f.store.Document(context.Background(), v.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	trPlanResp, err := f.query.LifecyclePlanCreate(context.Background(), f.token, "", doc.ID, []byte(fmt.Sprintf(`{"operation":"trash","expected_revision":%d}`, doc.Revision)))
	Expect(err).NotTo(HaveOccurred())
	var trPlan struct {
		ID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(trPlanResp.Body, &trPlan)).To(Succeed())
	_, err = f.query.LifecycleCommit(context.Background(), f.token, trPlan.ID, "", []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, trPlan.ID, doc.Revision)))
	Expect(err).NotTo(HaveOccurred())

	stTrash, _, _ := f.request("GET", createdNote.BodyRef.ContentURL, nil, nil)
	Expect(stTrash).To(Equal(http.StatusNotFound))

	// 4. Restore document -> body_ref.content_url streams the exact original bytes again.
	docAfterTrash, err := f.store.Document(context.Background(), v.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	resPlanResp, err := f.query.LifecyclePlanCreate(context.Background(), f.token, "", doc.ID, []byte(fmt.Sprintf(`{"operation":"restore","expected_revision":%d}`, docAfterTrash.Revision)))
	Expect(err).NotTo(HaveOccurred())
	var resPlan struct {
		ID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(resPlanResp.Body, &resPlan)).To(Succeed())
	_, err = f.query.LifecycleCommit(context.Background(), f.token, resPlan.ID, "", []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, resPlan.ID, docAfterTrash.Revision)))
	Expect(err).NotTo(HaveOccurred())

	stRestored, _, restoredBytes := f.request("GET", createdNote.BodyRef.ContentURL, nil, nil)
	want(t, stRestored, 200, restoredBytes)
	Expect(restoredBytes).To(Equal(bodyBytes))
})
