package importer_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

func (f *pureImportFixture) stageContext(t GinkgoTInterface, version, content string, page, render *string) string {
	GinkgoHelper()
	target, _ := json.Marshal(map[string]any{"version_id": version, "page_path": page, "render_instance_id": render})
	r, e := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "context", InputMode: "object", Target: target})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	length := int64(len(content))
	ack, e := f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: "_input", Kind: "file", Hash: sha256HexUnit(content), Length: &length, Final: true}, strings.NewReader(content))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(t, r)["job_id"])).To(Succeed())
	return created.ID
}

func (f *pureImportFixture) seedScopedUnit(t GinkgoTInterface, scope domain.CredentialScope) (string, string) {
	GinkgoHelper()
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	principal, binding, credential := key(t), key(t), key(t)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: binding, Active: true, Scope: scope}); e != nil {
			return e
		}
		l, e := tx.Library()
		if e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{
			ID:             credential,
			PrincipalID:    principal,
			TokenHash:      sec.Verifier("workflow", token),
			AuthEpoch:      l.AuthEpoch,
			Scope:          scope,
			Permissions:    map[string]int64{f.project: p.Project.PermissionsRevision},
			ConfigRevision: p.ConfigRevision,
			CreatedAt:      time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC),
		})
	})).To(Succeed())
	return token, binding
}

func encodeBindingUnit(value string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func nonCanonicalVariantUnit(encoded string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	if len(encoded)%4 == 0 || encoded == "" {
		return ""
	}
	last := encoded[len(encoded)-1]
	idx := strings.IndexByte(alphabet, last)
	if idx < 0 || idx^1 >= len(alphabet) {
		return ""
	}
	sibling := alphabet[idx^1]
	if byte(sibling) == last {
		return ""
	}
	return encoded[:len(encoded)-1] + string(sibling)
}

var _ = Describe("saved context staging, HTTP proof mode, and lifecycle", Label("unit"), func() {
	It("TestContextsDirectUploadReplayScopeAndLifecycle", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		v := key(t)
		u := f.sealed(t, nil, "<html>ctx</html>")
		document, version := f.imported(t, u, v)

		body := `{"선택":"시나리오","step":3}`
		operation := key(t)
		response, e := f.core.CreateContext(ctx, f.token, operation, importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "application/json"}, strings.NewReader(body))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		var created map[string]any
		Expect(json.Unmarshal(response.Body, &created)).To(Succeed())
		ref := created["context_ref"].(string)
		Expect(created["media_type"]).To(Equal("application/json"))
		Expect(created["bytes_sha256"]).To(Equal(sha256HexUnit(body)))

		replay, e := f.core.CreateContext(ctx, f.token, operation, importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "application/json"}, strings.NewReader(body))
		Expect(e).NotTo(HaveOccurred())
		Expect(replay.Body).To(Equal(response.Body))

		_, e = f.core.CreateContext(ctx, f.token, operation, importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "application/json"}, strings.NewReader(`{"other":true}`))
		Expect(errors.Is(e, domain.ErrConflict)).To(BeTrue())

		upload := f.stageContext(t, version, body, nil, nil)
		cross, e := f.core.CreateContext(ctx, f.token, operation, importer.ContextQuery{VersionID: version, Input: "upload", UploadID: upload}, nil)
		Expect(e).NotTo(HaveOccurred())
		Expect(cross.Body).To(Equal(response.Body))

		textKey := key(t)
		textResponse, e := f.core.CreateContext(ctx, f.token, textKey, importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "text/plain"}, strings.NewReader(body))
		Expect(e).NotTo(HaveOccurred())
		var textCreated map[string]any
		Expect(json.Unmarshal(textResponse.Body, &textCreated)).To(Succeed())
		Expect(textCreated["media_type"]).To(Equal("text/plain"))
		textUpload := f.stageContext(t, version, body, nil, nil)
		textCross, e := f.core.CreateContext(ctx, f.token, textKey, importer.ContextQuery{VersionID: version, Input: "upload", UploadID: textUpload}, nil)
		Expect(e).NotTo(HaveOccurred())
		Expect(textCross.Body).To(Equal(textResponse.Body))

		var streamed bytes.Buffer
		Expect(f.core.ReadContext(ctx, f.token, ref, func(_ domain.ContextRecord, handle io.ReadSeeker) error {
			_, err := io.Copy(&streamed, handle)
			return err
		})).To(Succeed())
		Expect(streamed.String()).To(Equal(body))
		Expect(f.countPins("context", ref)).To(Equal(1))

		before := len(f.store.Query.Contexts)
		_, e = f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "application/json"}, strings.NewReader(`{"a":1,}`))
		Expect(e).To(HaveOccurred())
		Expect(len(f.store.Query.Contexts)).To(Equal(before))

		ok, e := f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "upload", UploadID: f.stageContext(t, version, `{"x":1}`, nil, nil)}, nil)
		Expect(e).NotTo(HaveOccurred())
		Expect(ok.Status).To(Equal(201))
		r1 := key(t)
		bound := f.stageContext(t, version, `{"x":2}`, nil, &r1)
		_, e = f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "upload", UploadID: bound}, nil)
		Expect(errors.Is(e, sec.ErrInvalid)).To(BeTrue())
		otherR := key(t)
		_, e = f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "upload", UploadID: bound, RenderInstanceID: &otherR}, nil)
		Expect(errors.Is(e, sec.ErrInvalid)).To(BeTrue())
		exact, e := f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "upload", UploadID: bound, RenderInstanceID: &r1}, nil)
		Expect(e).NotTo(HaveOccurred())
		Expect(exact.Status).To(Equal(201))

		scopedToken, bindingID := f.seedScopedUnit(t, domain.CredentialScope{Kind: "workflow", Actions: []string{"context.write"}, VersionIDs: []string{version}, ProjectIDs: []string{f.project}})
		scopedResponse, e := f.core.CreateContext(ctx, scopedToken, key(t), importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "text/plain"}, strings.NewReader("scoped text"))
		Expect(e).NotTo(HaveOccurred())
		Expect(scopedResponse.Status).To(Equal(201))
		var scopedCreated map[string]any
		Expect(json.Unmarshal(scopedResponse.Body, &scopedCreated)).To(Succeed())
		scopedRef := scopedCreated["context_ref"].(string)
		Expect(errors.Is(f.core.ReadContext(ctx, scopedToken, ref, func(domain.ContextRecord, io.ReadSeeker) error { return nil }), domain.ErrNotFound)).To(BeTrue())
		Expect(f.core.ReadContext(ctx, scopedToken, scopedRef, func(domain.ContextRecord, io.ReadSeeker) error { return nil })).To(Succeed())
		noAction, _ := f.seedScopedUnit(t, domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read"}, VersionIDs: []string{version}, ProjectIDs: []string{f.project}})
		_, e = f.core.CreateContext(ctx, noAction, key(t), importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "text/plain"}, strings.NewReader("no action"))
		Expect(errors.Is(e, domain.ErrDenied)).To(BeTrue())
		_, e = f.core.CreateContext(ctx, scopedToken, key(t), importer.ContextQuery{VersionID: key(t), Input: "direct", MediaType: "text/plain"}, strings.NewReader("outside"))
		Expect(e).To(HaveOccurred())

		etag := `"sha256-` + sha256HexUnit(body) + `"`
		Expect(f.core.VerifyContextFresh(ctx, f.token, ref, importer.ContextQuery{VersionID: version}, etag)).To(Succeed())
		wrongDigest := `"sha256-` + sha256HexUnit("other bytes") + `"`
		Expect(errors.Is(f.core.VerifyContextFresh(ctx, f.token, ref, importer.ContextQuery{VersionID: version}, wrongDigest), domain.ErrPrecondition)).To(BeTrue())
		Expect(errors.Is(f.core.VerifyContextFresh(ctx, f.token, ref, importer.ContextQuery{VersionID: key(t)}, etag), domain.ErrPrecondition)).To(BeTrue())
		var boundRecord map[string]any
		Expect(json.Unmarshal(exact.Body, &boundRecord)).To(Succeed())
		exactRef := boundRecord["context_ref"].(string)
		boundDigest := `"sha256-` + sha256HexUnit(`{"x":2}`) + `"`
		Expect(f.core.VerifyContextFresh(ctx, f.token, exactRef, importer.ContextQuery{VersionID: version, RenderInstanceID: &r1}, boundDigest)).To(Succeed())
		Expect(errors.Is(f.core.VerifyContextFresh(ctx, f.token, exactRef, importer.ContextQuery{VersionID: version}, boundDigest), domain.ErrPrecondition)).To(BeTrue())
		scopedDigest := `"sha256-` + sha256HexUnit("scoped text") + `"`
		Expect(f.core.VerifyContextFresh(ctx, scopedToken, scopedRef, importer.ContextQuery{VersionID: version}, scopedDigest)).To(Succeed())
		Expect(errors.Is(f.core.VerifyContextFresh(ctx, f.token, scopedRef, importer.ContextQuery{VersionID: version}, scopedDigest), domain.ErrPrecondition)).To(BeTrue())

		// Revoking the workflow grant fences context reads.
		_, e = f.auth.RevokeWorkflowGrant(ctx, f.token, key(t), bindingID)
		Expect(e).NotTo(HaveOccurred())
		Expect(f.core.ReadContext(ctx, scopedToken, scopedRef, func(domain.ContextRecord, io.ReadSeeker) error { return nil })).To(HaveOccurred())

		// Trashing the document hides creation, reads, fresh proof, and same-key replay.
		d, err := f.store.Document(ctx, document)
		Expect(err).NotTo(HaveOccurred())
		q := query.New(f.store, f.auth, nil)
		planResp, err := q.LifecyclePlanCreate(ctx, f.token, "", document, []byte(fmt.Sprintf(`{"operation":"trash","expected_revision":%d}`, d.Revision)))
		Expect(err).NotTo(HaveOccurred())
		var plan domain.LifecyclePage
		Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())
		_, err = q.LifecycleCommit(ctx, f.token, plan.ID, "", []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, plan.ID, plan.ExpectedRevision)))
		Expect(err).NotTo(HaveOccurred())
		_, e = f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "text/plain"}, strings.NewReader("after trash"))
		Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
		_, e = f.core.CreateContext(ctx, f.token, operation, importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "application/json"}, strings.NewReader(body))
		Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
		Expect(errors.Is(f.core.ReadContext(ctx, f.token, ref, func(domain.ContextRecord, io.ReadSeeker) error { return nil }), domain.ErrNotFound)).To(BeTrue())
		Expect(errors.Is(f.core.VerifyContextFresh(ctx, f.token, ref, importer.ContextQuery{VersionID: version}, etag), domain.ErrNotFound)).To(BeTrue())
	})

	It("TestContextsHTTPAdapterQueryDiscipline", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		v := key(t)
		u := f.sealed(t, nil, "<html>http</html>")
		_, version := f.imported(t, u, v)
		handler, e := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}}, httpimports.New(f.core))
		Expect(e).NotTo(HaveOccurred())
		request := func(target, contentType, body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("POST", "http://127.0.0.1:9270"+target, strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+f.token)
			r.Header.Set("Origin", "http://127.0.0.1:9270")
			r.Header.Set("Idempotency-Key", key(t))
			r.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w
		}
		Expect(request("/api/v1/contexts?version_id="+version+"&page_path=a.html&page_path=b.html", "text/plain", "x").Code).To(Equal(400))
		Expect(request("/api/v1/contexts?version_id="+version+"&upload_id="+key(t), "application/json", `{}`).Code).To(Equal(400))
		Expect(request("/api/v1/contexts?version_id="+version+"&page_path=", "text/plain", "x").Code).To(Equal(400))
		Expect(request("/api/v1/contexts?version_id="+version, "text/plain", "plain text").Code).To(Equal(201))
	})

	It("TestContextsHTTPFreshBindingProofMode", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		u := f.sealed(t, nil, "<html>proof mode</html>")
		_, version := f.imported(t, u, key(t))
		body := `{"fresh":"증명"}`
		response, e := f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "application/json"}, strings.NewReader(body))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		var created map[string]any
		Expect(json.Unmarshal(response.Body, &created)).To(Succeed())
		ref := created["context_ref"].(string)
		etag := `"sha256-` + created["bytes_sha256"].(string) + `"`
		handler, e := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}}, httpimports.New(f.core))
		Expect(e).NotTo(HaveOccurred())
		binding := encodeBindingUnit(`{"version_id":"` + version + `","page_path":null,"render_instance_id":null}`)
		otherVersion := encodeBindingUnit(`{"version_id":"` + key(t) + `","page_path":null,"render_instance_id":null}`)
		get := func(headers map[string][]string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", "http://127.0.0.1:9270/api/v1/contexts/"+ref, nil)
			r.Header.Set("Authorization", "Bearer "+f.token)
			r.Header.Set("Origin", "http://127.0.0.1:9270")
			for k, values := range headers {
				for _, v := range values {
					r.Header.Add(k, v)
				}
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w
		}
		one := func(k, v string) map[string][]string { return map[string][]string{k: {v}} }
		pair := func(b string) map[string][]string {
			return map[string][]string{"Haeryong-Context-Binding": {b}, "If-None-Match": {etag}}
		}

		w := get(pair(binding))
		Expect(w.Code).To(Equal(304))
		Expect(w.Header().Get("ETag")).To(Equal(etag))
		Expect(w.Header().Get("Haeryong-Context-Verified")).To(Equal("fresh"))
		Expect(w.Body.Len()).To(Equal(0))
		Expect(w.Header().Get("Content-Length")).To(Equal(""))

		for name, headers := range map[string]map[string][]string{
			"plain":              {},
			"if-none-match":      one("If-None-Match", etag),
			"range":              one("Range", "bytes=0-2"),
			"if-match":           one("If-Match", etag),
			"if-none-match-weak": one("If-None-Match", "W/"+etag),
		} {
			plain := get(headers)
			Expect(plain.Code).To(Equal(200), name)
			Expect(plain.Body.String()).To(Equal(body), name)
			Expect(plain.Header().Get("Haeryong-Context-Verified")).To(Equal(""), name)
			Expect(plain.Header().Get("ETag")).To(Equal(etag), name)
		}

		wrongDigest := `"sha256-` + strings.Repeat("a", 64) + `"`
		Expect(get(map[string][]string{"Haeryong-Context-Binding": {binding}, "If-None-Match": {wrongDigest}}).Code).To(Equal(412))
		Expect(get(map[string][]string{"Haeryong-Context-Binding": {otherVersion}, "If-None-Match": {etag}}).Code).To(Equal(412))
		Expect(get(map[string][]string{"Haeryong-Context-Binding": {binding}, "If-None-Match": {etag}, "Range": {"bytes=0-2"}}).Code).To(Equal(400))

		encoded := encodeBindingUnit(`{"version_id":"` + version + `","page_path":null,"render_instance_id":null}`)
		crlf := encoded[:len(encoded)/2] + "\r\n" + encoded[len(encoded)/2:]
		noncanonicalJSON := `{"version_id":"` + version + `","page_path":"pg.html","render_instance_id":null}`
		noncanonicalEncoding := encodeBindingUnit(noncanonicalJSON)
		variant := nonCanonicalVariantUnit(noncanonicalEncoding)
		Expect(variant).NotTo(BeEmpty())
		Expect(get(map[string][]string{"Haeryong-Context-Binding": {noncanonicalEncoding}, "If-None-Match": {etag}}).Code).To(Equal(412))
		for name, headers := range map[string]map[string][]string{
			"binding-without-match": one("Haeryong-Context-Binding", binding),
			"duplicate-binding":     {"Haeryong-Context-Binding": {binding, binding}, "If-None-Match": {etag}},
			"duplicate-match":       {"Haeryong-Context-Binding": {binding}, "If-None-Match": {etag, etag}},
			"wildcard-match":        {"Haeryong-Context-Binding": {binding}, "If-None-Match": {"*"}},
			"weak-match":            {"Haeryong-Context-Binding": {binding}, "If-None-Match": {"W/" + etag}},
			"match-list":            {"Haeryong-Context-Binding": {binding}, "If-None-Match": {etag + `, "sha256-` + strings.Repeat("c", 64) + `"`}},
			"empty-binding":         one("Haeryong-Context-Binding", ""),
			"invalid-base64":        one("Haeryong-Context-Binding", "!!!!"),
			"padded-base64":         one("Haeryong-Context-Binding", encoded+"="),
			"crlf-inside-binding":   one("Haeryong-Context-Binding", crlf),
			"noncanonical-bits":     one("Haeryong-Context-Binding", variant),
			"non-utf8":              one("Haeryong-Context-Binding", base64.RawURLEncoding.EncodeToString([]byte{0xff, '{', '}'})),
			"missing-key":           one("Haeryong-Context-Binding", encodeBindingUnit(`{"version_id":"`+version+`","render_instance_id":null}`)),
			"unknown-key":           one("Haeryong-Context-Binding", encodeBindingUnit(`{"version_id":"`+version+`","page_path":null,"render_instance_id":null,"x":1}`)),
			"duplicate-json-key":    one("Haeryong-Context-Binding", encodeBindingUnit(`{"version_id":"`+version+`","version_id":"`+version+`","page_path":null,"render_instance_id":null}`)),
			"number-page":           one("Haeryong-Context-Binding", encodeBindingUnit(`{"version_id":"`+version+`","page_path":7,"render_instance_id":null}`)),
			"bad-render-uuid":       one("Haeryong-Context-Binding", encodeBindingUnit(`{"version_id":"`+version+`","page_path":null,"render_instance_id":"nope"}`)),
			"trailing-json":         one("Haeryong-Context-Binding", encodeBindingUnit(`{"version_id":"`+version+`","page_path":null,"render_instance_id":null} {}`)),
		} {
			Expect(get(headers).Code).To(Equal(400), name)
		}

		r := httptest.NewRequest("GET", "http://127.0.0.1:9270/api/v1/contexts/"+key(t), nil)
		r.Header.Set("Authorization", "Bearer "+f.token)
		r.Header.Set("Origin", "http://127.0.0.1:9270")
		r.Header.Set("Haeryong-Context-Binding", binding)
		r.Header.Set("If-None-Match", etag)
		unknown := httptest.NewRecorder()
		handler.ServeHTTP(unknown, r)
		Expect(unknown.Code).To(Equal(404))
	})

	It("TestContextsDeclaredJSONFailurePublishesNothingAndTextPreserved", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		v := key(t)
		u := f.sealed(t, nil, "<html>ctx3</html>")
		_, version := f.imported(t, u, v)
		openTarget, _ := json.Marshal(map[string]any{"version_id": version, "page_path": nil, "render_instance_id": nil})
		openResponse, e := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "context", InputMode: "object", Target: openTarget})
		Expect(e).NotTo(HaveOccurred())
		var openUpload struct {
			ID string `json:"upload_id"`
		}
		Expect(json.Unmarshal(openResponse.Body, &openUpload)).To(Succeed())
		chunkLength := int64(len(`{"kept":true}`))
		_, e = f.core.Put(ctx, f.token, openUpload.ID, importer.Chunk{Path: "_input", Kind: "file", Hash: sha256HexUnit(`{"kept":true}`), Length: &chunkLength, Final: true}, strings.NewReader(`{"kept":true}`))
		Expect(e).NotTo(HaveOccurred())
		beforeUploadPins := f.countPins("upload", openUpload.ID)
		Expect(beforeUploadPins).To(BeNumerically(">=", 1))
		beforeRecords := len(f.store.Query.Contexts)
		beforeContextPins := f.countPins("context", "")
		for _, invalid := range []string{"-", "- ", "[-]", "[- ]", `{"a":-}`, `{"a":- }`} {
			_, e := f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "application/json"}, strings.NewReader(invalid))
			Expect(e).To(HaveOccurred(), invalid)
		}
		Expect(len(f.store.Query.Contexts)).To(Equal(beforeRecords))
		Expect(f.countPins("context", "")).To(Equal(beforeContextPins))
		Expect(f.countPins("upload", openUpload.ID)).To(Equal(beforeUploadPins))

		response, e := f.core.CreateContext(ctx, f.token, key(t), importer.ContextQuery{VersionID: version, Input: "direct", MediaType: "text/plain"}, strings.NewReader(`{"a":-}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		var created map[string]any
		Expect(json.Unmarshal(response.Body, &created)).To(Succeed())
		Expect(created["media_type"]).To(Equal("text/plain"))
		var streamed bytes.Buffer
		Expect(f.core.ReadContext(ctx, f.token, created["context_ref"].(string), func(_ domain.ContextRecord, handle io.ReadSeeker) error {
			_, err := io.Copy(&streamed, handle)
			return err
		})).To(Succeed())
		Expect(streamed.String()).To(Equal(`{"a":-}`))
	})
})
