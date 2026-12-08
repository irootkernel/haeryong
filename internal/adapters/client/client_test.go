package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/transfer"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

type memClientFS struct {
	fs *memfs.MemFS
}

func (m memClientFS) Abs(p string) (string, error) {
	cleaned := filepath.ToSlash(p)
	if !strings.HasPrefix(cleaned, "/") {
		cleaned = "/" + cleaned
	}
	return path.Clean(cleaned), nil
}
func (m memClientFS) Lstat(name string) (fs.FileInfo, error) { return m.fs.Lstat(name) }
func (m memClientFS) Open(name string) (File, error)         { return m.fs.Open(name) }
func (m memClientFS) OpenFile(name string, flag int, perm fs.FileMode) (File, error) {
	return m.fs.OpenFile(name, flag, perm)
}
func (m memClientFS) RenameNoReplace(from, to string) error {
	if _, err := m.fs.Lstat(to); err == nil {
		return syscall.EEXIST
	}
	return m.fs.Rename(from, to)
}
func (m memClientFS) Remove(name string) error       { return m.fs.Remove(name) }
func (m memClientFS) SyncDir(string) error           { return nil }
func (m memClientFS) SameFile(a, b fs.FileInfo) bool { return m.fs.SameFile(a, b) }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type hostRouter struct {
	routes map[string]http.RoundTripper
}

func (h hostRouter) RoundTrip(r *http.Request) (*http.Response, error) {
	rt, ok := h.routes[r.URL.Host]
	if !ok {
		return nil, fmt.Errorf("unexpected host %q", r.URL.Host)
	}
	return rt.RoundTrip(r)
}

type truncatedBody struct {
	data []byte
	pos  int
}

func (b *truncatedBody) Read(p []byte) (int, error) {
	if b.pos >= len(b.data) {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, b.data[b.pos:])
	b.pos += n
	return n, nil
}
func (b *truncatedBody) Close() error { return nil }

var _ = It("TestPendingKResponsePollsOnlyLocalIdentityAndKeepsOther202Kinds", Label("unit"), func() {
	t := GinkgoT()

	const key = "12345678-1234-1234-1234-123456789abc"
	const primaryOrigin = "http://127.0.0.1:41001"
	const otherOrigin = "http://127.0.0.1:41002"
	var forwarded atomic.Int64
	otherRT := memnet.HandlerRoundTripper(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		w.WriteHeader(204)
	}))
	for _, kind := range []string{"pending", "job_creation", "natural_pending", "foreign_url", "different_id"} {
		func() {
			By(kind)
			var polls atomic.Int64
			primaryRT := memnet.HandlerRoundTripper(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == "GET" {
					Expect(r.URL.Path != "/api/v1/operations/"+key).To(BeFalse(), func() string { return fmt.Sprint("poll changed original operation target", r.URL.Path) })

					polls.Add(1)
					fmt.Fprint(w, `{"data":{"state":"completed","original_status":202,"result_metadata":{"job_id":"original-job"}}}`)
					return
				}
				w.WriteHeader(202)
				if kind == "job_creation" {
					fmt.Fprint(w, `{"data":{"job_id":"original-job"}}`)
					return
				}
				id, opPath := key, "/api/v1/operations/"+key
				if kind == "foreign_url" {
					opPath = otherOrigin + opPath
				}
				if kind == "different_id" {
					id = "87654321-1234-1234-1234-123456789abc"
				}
				json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"state": "accepted", "operation_id": id, "operation_url": opPath}})
			}))
			router := hostRouter{routes: map[string]http.RoundTripper{
				"127.0.0.1:41001": primaryRT,
				"127.0.0.1:41002": otherRT,
			}}
			api, e := New(primaryOrigin, "fixture", testCredential(t, primaryOrigin), WithTransport(router))
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			selectedKey := key
			if kind == "natural_pending" {
				selectedKey = ""
			}
			var body map[string]any
			response, e := api.JSON(context.Background(), "POST", "/api/v1/fixture", selectedKey, map[string]any{}, &body)
			switch kind {
			case "foreign_url", "different_id":
				if !errors.Is(e, transfer.ErrReconcile) || polls.Load() != 0 {
					Fail(fmt.Sprint("invalid pending binding was followed", e, polls.Load()))
				}
			case "pending":
				if e != nil || response.Status != 202 || body["job_id"] != "original-job" || polls.Load() != 1 {
					Fail(fmt.Sprint("pending reservation did not return original job creation", e, body, polls.Load()))
				}
			case "job_creation":
				if e != nil || body["job_id"] != "original-job" || polls.Load() != 0 {
					Fail(fmt.Sprint("committed job creation was polled as a reservation", e))
				}
			case "natural_pending":
				if e != nil || body["state"] != "accepted" || polls.Load() != 0 {
					Fail(fmt.Sprint("non-K natural pending was changed", e))
				}
			}
		}()
	}
	Expect(forwarded.Load() != 0).To(BeFalse(), func() string { return fmt.Sprint("server operation_url received request/credential") })
})

func testCredential(t GinkgoTInterface, endpoint string) Credential {
	GinkgoHelper()
	token, e := sec.Secret()
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	return Credential{Endpoint: endpoint, Profile: "fixture", LibraryID: "labelled-library", Token: token}
}

var _ = It("TestCredentialOriginProfileBindingAndRedirectNeverForward", Label("unit"), func() {
	t := GinkgoT()

	const sourceOrigin = "http://127.0.0.1:41011"
	const otherOrigin = "http://127.0.0.1:41012"
	var forwarded atomic.Int64
	otherRT := memnet.HandlerRoundTripper(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			forwarded.Add(1)
		}
		w.WriteHeader(204)
	}))
	sourceRT := memnet.HandlerRoundTripper(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, otherOrigin+"/api/v1/private", 302)
	}))
	router := hostRouter{routes: map[string]http.RoundTripper{
		"127.0.0.1:41011": sourceRT,
		"127.0.0.1:41012": otherRT,
	}}
	credential := testCredential(t, sourceOrigin)
	api, e := New(sourceOrigin, "fixture", credential, WithTransport(router))
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{
		_, e = api.Call(context.Background(), "GET", "/api/v1/private", "", nil, nil)
		Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("redirect followed") })
	}
	Expect(forwarded.Load() != 0).To(BeFalse(), func() string { return fmt.Sprint("bearer reached redirect target") })
	{
		_, e = New(otherOrigin, "fixture", credential, WithTransport(router))
		Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("endpoint change widened credential") })
	}
	{
		_, e = New(sourceOrigin, "other-profile", credential, WithTransport(router))
		Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("profile binding ignored") })
	}

	fsys := memfs.New()
	mfs := memClientFS{fs: fsys}
	credPath := "/mem/selected.json"
	b, _ := json.Marshal(credential)
	Expect(fsys.WriteBytes(credPath, b, 0600)).To(Succeed())

	_, e = LoadCredentialFS(mfs, credPath)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	link := credPath + ".link"
	Expect(fsys.Symlink(credPath, link)).To(Succeed())
	_, e = LoadCredentialFS(mfs, link)
	Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("symlink credential accepted") })

	Expect(fsys.Chmod(credPath, 0644)).To(Succeed())
	_, e = LoadCredentialFS(mfs, credPath)
	Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("public credential accepted") })
})

var _ = It("TestVerifiedDownloadResumesExactRangeAfterInterruptedBody", Label("unit"), func() {
	t := GinkgoT()

	content := []byte(strings.Repeat("exact-stream-", 10000))
	hash := sha256.Sum256(content)
	representation := "sha-256=:" + base64.StdEncoding.EncodeToString(hash[:]) + ":"
	var calls atomic.Int64
	var ranged atomic.Bool
	const origin = "http://127.0.0.1:41021"

	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		call := calls.Add(1)
		if call == 1 {
			h := make(http.Header)
			h.Set("Content-Type", "application/octet-stream")
			h.Set("Content-Length", fmt.Sprint(len(content)))
			h.Set("ETag", `"immutable"`)
			h.Set("Repr-Digest", representation)
			h.Set("Haeryong-Resolved-Path", "first.html")
			return &http.Response{
				StatusCode:    http.StatusOK,
				Status:        "200 OK",
				Header:        h,
				ContentLength: int64(len(content)),
				Body:          &truncatedBody{data: content[:4000]},
				Request:       r,
			}, nil
		}
		Expect(r.Header.Get("Range") != "bytes=4000-" || r.Header.Get("If-Range") != `"immutable"`).To(BeFalse(), func() string { return fmt.Sprintf("lost stable range validator") })

		ranged.Store(true)
		h := make(http.Header)
		h.Set("Content-Type", "application/octet-stream")
		h.Set("ETag", `"immutable"`)
		h.Set("Repr-Digest", representation)
		h.Set("Haeryong-Resolved-Path", "first.html")
		h.Set("Content-Range", fmt.Sprintf("bytes 4000-%d/%d", len(content)-1, len(content)))
		h.Set("Content-Length", fmt.Sprint(len(content)-4000))
		return &http.Response{
			StatusCode:    http.StatusPartialContent,
			Status:        "206 Partial Content",
			Header:        h,
			ContentLength: int64(len(content) - 4000),
			Body:          io.NopCloser(bytes.NewReader(content[4000:])),
			Request:       r,
		}, nil
	})

	fsys := memfs.New()
	Expect(fsys.MkdirAll("/mem/dl", 0700)).To(Succeed())
	api, e := New(origin, "fixture", testCredential(t, origin), WithTransport(rt), WithFS(memClientFS{fs: fsys}))
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	target := "/mem/dl/first.html"
	{
		_, _, e = api.Download(context.Background(), "version-fixture", "first.html", target, false)
		Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("interruption reported complete") })
	}
	{
		_, e = fsys.Stat(target)
		Expect(!errors.Is(e, os.ErrNotExist)).To(BeFalse(), func() string { return fmt.Sprint("partial output published") })
	}

	result, _, e := api.Download(context.Background(), "version-fixture", "first.html", target, false)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	actual, e := fsys.ReadFile(target)
	Expect(e != nil || !strings.EqualFold(result.SHA256, fmt.Sprintf("%x", hash)) || string(actual) != string(content) || !result.Resumed || !ranged.Load()).To(BeFalse(), func() string { return fmt.Sprint("resumed output differed", e) })
	{
		_, _, e = api.Download(context.Background(), "version-fixture", "first.html", target, false)
		Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("existing destination overwritten") })
	}
})
