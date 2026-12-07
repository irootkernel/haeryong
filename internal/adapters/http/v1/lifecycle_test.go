package v1

import (
	"context"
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
	"strings"
)

var _ = It("Lifecycle real trash interrupts an active saved context stream without deleting adoption", Label("integration"), func() {
	f := newFixture(GinkgoT())
	u := f.create()
	f.put(u, "hello.html", "file", []byte("<p>stream lifecycle</p>"))
	v := f.publish(u, nil)
	body, _ := json.Marshal(map[string]any{"page_path": "hello.html", "region_id": nil, "page_query": "", "page_fragment": "", "body": "note", "body_ref": nil, "selected_text": nil, "context": strings.Repeat("private 🌊", 40000), "context_ref": nil})
	response, e := f.query.AnnotationMutate(context.Background(), f.token, id(GinkgoT()), "POST", v.ID, "", body)
	Expect(e).NotTo(HaveOccurred())
	var note query.AnnotationView
	Expect(json.Unmarshal(response.Body, &note)).To(Succeed())
	d, e := f.store.Document(context.Background(), v.DocumentID)
	Expect(e).NotTo(HaveOccurred())
	response, e = f.query.LifecyclePlanCreate(context.Background(), f.token, "", d.ID, []byte(fmt.Sprintf(`{"operation":"trash","expected_revision":%d}`, d.Revision)))
	Expect(e).NotTo(HaveOccurred())
	var p struct {
		ID       string `json:"plan_id"`
		Revision int64  `json:"expected_revision"`
	}
	Expect(json.Unmarshal(response.Body, &p)).To(Succeed())
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	handler, e := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{server.Listener.Addr().String()}, Origins: []string{origin}}, routes{New(f.query, nil, nil), httpimports.New(f.imports)})
	Expect(e).NotTo(HaveOccurred())
	trashed := make(chan error, 1)
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(&packageRevokingWriter{ResponseWriter: w, afterFirstWrite: func() {
			_, e := f.query.LifecycleCommit(context.Background(), f.token, p.ID, "", []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, p.ID, p.Revision)))
			trashed <- e
		}}, r)
	})
	server.Start()
	DeferCleanup(server.Close)
	request, e := http.NewRequest("GET", origin+"/api/v1/annotations/"+note.AnnotationID+"/context?revision=1", nil)
	Expect(e).NotTo(HaveOccurred())
	request.Header.Set("Authorization", "Bearer "+f.token)
	request.Header.Set("Origin", origin)
	result, e := http.DefaultClient.Do(request)
	Expect(e).NotTo(HaveOccurred())
	read, e := io.ReadAll(result.Body)
	result.Body.Close()
	Expect(<-trashed).To(Succeed())
	Expect(result.StatusCode).To(Equal(200))
	Expect(len(read)).To(BeNumerically(">", 0))
	Expect(len(read)).To(BeNumerically("<", len(strings.Repeat("private 🌊", 40000))))
	Expect(e).To(HaveOccurred())
})

var _ = It("T-016-07 lifecycle HTTP translates ErrStaleLifecyclePlan to 409 STALE_PLAN", Label("integration"), func() {
	status, code := lifecycleFailure(query.ErrStaleLifecyclePlan)
	Expect(status).To(Equal(http.StatusConflict))
	Expect(code).To(Equal("STALE_PLAN"))

	f := newFixture(GinkgoT())
	u := f.create()
	f.put(u, "hello.html", "file", []byte("<p>stale plan http</p>"))
	v := f.publish(u, nil)
	d, e := f.store.Document(context.Background(), v.DocumentID)
	Expect(e).NotTo(HaveOccurred())

	planResp, e := f.query.LifecyclePlanCreate(context.Background(), f.token, "", d.ID, []byte(fmt.Sprintf(`{"operation":"trash","expected_revision":%d}`, d.Revision)))
	Expect(e).NotTo(HaveOccurred())
	var plan struct {
		ID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())

	// Add a Review on v after plan creation: d.Revision is unchanged, while impact changes -> ErrStaleLifecyclePlan -> HTTP 409 STALE_PLAN.
	_, e = f.query.ReviewPut(context.Background(), f.token, id(GinkgoT()), v.ID, "", true, []byte(`{"action":"complete","state":"reviewed"}`))
	Expect(e).NotTo(HaveOccurred())

	handler := New(f.query, nil, nil)
	commitBody := fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, plan.ID, d.Revision)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/lifecycle-plans/"+plan.ID+"/commit", strings.NewReader(commitBody))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	Expect(rec.Code).To(Equal(http.StatusConflict), rec.Body.String())
	var errEnv struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	Expect(json.Unmarshal(rec.Body.Bytes(), &errEnv)).To(Succeed())
	Expect(errEnv.Error.Code).To(Equal("STALE_PLAN"))
})
