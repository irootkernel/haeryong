package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memnet"
)

var _ = Describe("client WithTransport DI seam", Label("unit"), func() {
	It("executes authenticated API calls over memnet.HandlerRoundTripper with zero TCP sockets", func() {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v1/capabilities", func(w http.ResponseWriter, r *http.Request) {
			Expect(r.Header.Get("Authorization")).To(Equal("Bearer " + strings.Repeat("a", 64)))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"library_id":         "lib-mem",
					"unfiled_project_id": "proj-unfiled",
					"runtime_generation": "gen-1",
				},
			})
		})
		mux.HandleFunc("/api/v1/session", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"library_id":   "lib-mem",
					"principal_id": "owner-1",
					"scope":        map[string]any{"kind": "owner"},
				},
			})
		})
		mux.HandleFunc("/api/v1/redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://other.example/steal", http.StatusFound)
		})

		cred := Credential{
			Endpoint:  "http://127.0.0.1:41234",
			Profile:   "default",
			LibraryID: "lib-mem",
			Token:     strings.Repeat("a", 64),
		}
		api, err := New(cred.Endpoint, "default", cred, WithTransport(memnet.HandlerRoundTripper(mux)))
		Expect(err).NotTo(HaveOccurred())

		id, err := api.Identity(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(id.LibraryID).To(Equal("lib-mem"))
		Expect(id.PrincipalID).To(Equal("owner-1"))
		Expect(id.UnfiledProjectID).To(Equal("proj-unfiled"))

		// Redirect rejection policy remains active with WithTransport.
		_, err = api.Call(context.Background(), http.MethodGet, "/api/v1/redirect", "", nil, nil)
		Expect(err).To(MatchError(ContainSubstring("API redirect rejected")))
	})
})
