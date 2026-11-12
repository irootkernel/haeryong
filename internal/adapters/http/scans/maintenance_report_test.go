package scans

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/scan"
	"net/http/httptest"
	"strings"
)

var _ = It("T06REPORT HTTP registers only read methods and rejects unknown duplicate empty or misplaced controls before store access", Label("unit"), func() {
	h := &handler{core: &scan.Service{}}
	for _, resource := range []string{"maintenance-report", "members", "items"} {
		for _, method := range []string{"GET", "HEAD", "POST", "DELETE", "PATCH"} {
			r := httptest.NewRequest(method, "/api/v1/jobs/run/"+resource, nil)
			Expect(h.Handles(r)).To(Equal(method == "GET" || method == "HEAD"))
		}
	}
	for _, path := range []string{"maintenance-report?cursor=x", "members?impact=other", "members?cursor=", "members?cursor=a&cursor=b", "items?impact=reviewed", "items?url=http%3A%2F%2Fwrong", "items?cursor=%zz"} {
		for _, method := range []string{"GET", "HEAD"} {
			r := httptest.NewRequest(method, "/api/v1/jobs/run/"+path, nil)
			r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			Expect(w.Code).To(Equal(400))
			Expect(w.Header().Get("Cache-Control")).To(Equal("no-store"))
			if method == "HEAD" {
				Expect(w.Body.Len()).To(BeZero())
			}
		}
	}
})
