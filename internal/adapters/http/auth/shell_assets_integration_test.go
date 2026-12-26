package auth

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = It("T-015-02-01 refuses former trusted shell and asset routes with typed JSON 404 and strict default-src none CSP", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)

	for _, path := range []string{"/", "/connect", "/library", "/settings", "/assets/missing.js", "/assets/../index.html", "/assets/index-fake.js"} {
		status, headers, body := f.request(t, "GET", path, "", nil, nil)
		Expect(status).To(Equal(404), path)
		Expect(headers.Get("Content-Type")).To(Equal("application/json; charset=utf-8"), path)
		Expect(headers.Get("Cache-Control")).To(Equal("no-store"), path)
		Expect(headers.Get("Content-Security-Policy")).To(Equal("default-src 'none'; frame-ancestors 'none'"), path)
		Expect(string(body)).To(ContainSubstring(`"NOT_FOUND"`), path)
		Expect(string(body)).To(ContainSubstring(`"trusted_ui_retired"`), path)
		Expect(strings.ToLower(string(body))).NotTo(ContainSubstring("<html"), path)
		Expect(string(body)).NotTo(ContainSubstring(`id="root"`), path)
	}
})
