package auth

import (
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = It("T-016-03 serves committed shell routes with literal self CSP, no Vite or Wails markers, and exact JS and CSS asset types", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)

	status, headers, body := f.request(t, "GET", "/", "", nil, nil)
	Expect(status).To(Equal(200))
	Expect(headers.Get("Content-Type")).To(Equal("text/html; charset=utf-8"))
	Expect(headers.Get("Cache-Control")).To(Equal("no-store"))
	csp := headers.Get("Content-Security-Policy")
	directives := map[string]bool{}
	for _, part := range strings.Split(csp, ";") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			directives[trimmed] = true
		}
	}
	Expect(directives["script-src 'self'"]).To(BeTrue(), "unexpected script-src directive in CSP %q", csp)
	Expect(directives["style-src 'self'"]).To(BeTrue(), "unexpected style-src directive in CSP %q", csp)

	htmlText := string(body)
	Expect(htmlText).To(ContainSubstring(`id="root"`))
	Expect(htmlText).To(ContainSubstring(`name="haeryong-session-defaults" content="remember-device=true"`))
	for _, marker := range []string{"@vite", "localhost:5173", "wails", "window.runtime"} {
		Expect(htmlText).NotTo(ContainSubstring(marker), "unexpected dev/native marker %q in shell HTML", marker)
	}

	scriptMatch := regexp.MustCompile(`src="(/assets/[^"]+\.js)"`).FindStringSubmatch(htmlText)
	Expect(scriptMatch).To(HaveLen(2), "shell HTML missing compiled JS asset tag")
	styleMatch := regexp.MustCompile(`href="(/assets/[^"]+\.css)"`).FindStringSubmatch(htmlText)
	Expect(styleMatch).To(HaveLen(2), "shell HTML missing compiled CSS asset tag")

	for _, asset := range []struct {
		path     string
		mimePart string
	}{
		{path: scriptMatch[1], mimePart: "javascript"},
		{path: styleMatch[1], mimePart: "css"},
	} {
		assetStatus, assetHeaders, assetBody := f.request(t, "GET", asset.path, "", nil, nil)
		Expect(assetStatus).To(Equal(200), asset.path)
		Expect(strings.ToLower(assetHeaders.Get("Content-Type"))).To(ContainSubstring(asset.mimePart), asset.path)
		Expect(assetHeaders.Get("Cache-Control")).To(Equal("no-store"), asset.path)
		Expect(string(assetBody)).NotTo(ContainSubstring("wails"), asset.path)
		Expect(string(assetBody)).NotTo(ContainSubstring("NATIVE_TRANSPORT_NOT_IMPLEMENTED"), asset.path)
	}

	missingStatus, _, _ := f.request(t, "GET", "/assets/missing.js", "", nil, nil)
	Expect(missingStatus).To(Equal(404))
	traversalStatus, _, _ := f.request(t, "GET", "/assets/../index.html", "", nil, nil)
	Expect(traversalStatus).To(Equal(404))
})
