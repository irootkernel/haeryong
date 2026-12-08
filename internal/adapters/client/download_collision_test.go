package client

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

var _ = It("TestCompletePartialRecoversRenameCollisionAfterCurrentHead", Label("unit"), func() {
	t := GinkgoT()

	for _, deny := range []bool{false, true} {
		func() {
			By(fmt.Sprint("current_auth_denied=", deny))
			body := strings.Repeat("verified-original-", 4096)
			hash := sha256.Sum256([]byte(body))
			header := "sha-256=:" + base64.StdEncoding.EncodeToString(hash[:]) + ":"
			fsys := memfs.New()
			Expect(fsys.MkdirAll("/mem/collide", 0700)).To(Succeed())
			destination := "/mem/collide/result.html"
			var first atomic.Bool
			var head atomic.Bool
			const origin = "http://127.0.0.1:41031"
			rt := memnet.HandlerRoundTripper(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if first.CompareAndSwap(false, true) {
					e := fsys.WriteFile(destination, []byte("unrelated destination"), 0600)
					Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
				} else if deny {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(401)
					fmt.Fprint(w, `{"error":{"code":"SESSION_REVOKED"}}`)
					return
				}
				if r.Method == "HEAD" {
					head.Store(true)
				}
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("ETag", `"fixed-immutable"`)
				w.Header().Set("Repr-Digest", header)
				w.Header().Set("Haeryong-Resolved-Path", "first.html")
				http.ServeContent(w, r, "first.html", time.Time{}, strings.NewReader(body))
			}))
			api, e := New(origin, "fixture", testCredential(t, origin), WithTransport(rt), WithFS(memClientFS{fs: fsys}))
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			_, _, e = api.Download(context.Background(), "version-fixture", "first.html", destination, false)
			Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("real no-replace collision did not fail") })

			original, e := fsys.ReadFile(destination)
			Expect(e != nil || string(original) != "unrelated destination").To(BeFalse(), func() string { return fmt.Sprint("collision overwrote unrelated file", e) })

			entries, e := fsys.ReadDir(path.Dir(destination))
			Expect(e).NotTo(HaveOccurred())
			var partials []string
			for _, ent := range entries {
				if strings.HasSuffix(ent.Name(), ".partial") {
					partials = append(partials, path.Join(path.Dir(destination), ent.Name()))
				}
			}
			Expect(len(partials) != 1).To(BeFalse(), func() string { return fmt.Sprint("complete verified partial was not retained") })

			info, e := fsys.Stat(partials[0])
			Expect(e != nil || info.Size() != int64(len(body))).To(BeFalse(), func() string { return fmt.Sprint("counterexample is not a full partial", e) })

			Expect(fsys.Remove(destination)).To(Succeed())

			result, _, e := api.Download(context.Background(), "version-fixture", "first.html", destination, false)
			if deny {
				Expect(e == nil).To(BeFalse(), func() string { return fmt.Sprint("revoked current authority published local partial") })
				_, e = fsys.Stat(destination)
				Expect(!errors.Is(e, os.ErrNotExist)).To(BeFalse(), func() string { return fmt.Sprint("unauthorized partial published") })
				return
			}
			Expect(e != nil).To(BeFalse(), func() string {
				return fmt.Sprint("complete partial could not recover after actual rename collision", e)
			})

			actual, e := fsys.ReadFile(destination)
			Expect(e != nil || string(actual) != body || !result.Resumed || !head.Load()).To(BeFalse(), func() string { return fmt.Sprint("recovered output/current HEAD proof missing", e) })
		}()
	}
})
