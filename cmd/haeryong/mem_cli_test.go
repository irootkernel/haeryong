package main

import (
	"bytes"
	"io"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
)

func wCLI(w *memWorld, expected int, args ...string) []byte {
	GinkgoHelper()
	out, _ := wCLIWithStderr(w, expected, args...)
	return out
}

func wCLIWithStderr(w *memWorld, expected int, args ...string) ([]byte, []byte) {
	GinkgoHelper()
	var stdout, stderr bytes.Buffer
	code := run(w.Context(), args, &stdout, &stderr)
	Expect(code).To(Equal(expected), "%v: exit=%d want=%d stdout=%s stderr=%s", args, code, expected, stdout.String(), stderr.String())
	return stdout.Bytes(), stderr.Bytes()
}

func wCLIWithStdin(w *memWorld, stdin io.Reader, expected int, args ...string) []byte {
	GinkgoHelper()
	w.mu.Lock()
	prev := w.stdin
	w.stdin = stdin
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.stdin = prev
		w.mu.Unlock()
	}()
	return wCLI(w, expected, args...)
}

func wInitProfile(w *memWorld, s service.Selection) service.Profile {
	GinkgoHelper()
	wCLI(w, 0, "init", "--profile", s.Profile, "--data-dir", s.DataDir, "--json")
	s.FS = memServiceFS{w.fs}
	p, err := service.Load(s)
	Expect(err).NotTo(HaveOccurred())
	return p
}

func wBootstrapOwner(w *memWorld, s service.Selection, base, label string) (domain.Session, string) {
	GinkgoHelper()
	op, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	s.FS = memServiceFS{w.fs}
	prof, err := service.Load(s)
	Expect(err).NotTo(HaveOccurred())
	id := service.Identity{Endpoint: base, LibraryID: prof.LibraryID, ProfileID: prof.ProfileID, API: service.APIVersion, ControlReady: true}
	issued, err := w.Env().IssueOwnerSession(w.Context(), prof, id, op, label)
	Expect(err).NotTo(HaveOccurred())
	Expect(issued.Session.ID).NotTo(BeEmpty())
	Expect(issued.Token).NotTo(BeEmpty())
	return issued.Session, issued.Token
}
