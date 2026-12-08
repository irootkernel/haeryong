package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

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
	httpClient := w.HTTPClient(base)
	doReq := func(method, target string, body any) (int, json.RawMessage) {
		raw, _ := json.Marshal(body)
		req, err := http.NewRequest(method, base+target, bytes.NewReader(raw))
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Origin", base)
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close()
		var out struct {
			Data json.RawMessage `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out.Data
	}
	status, data := doReq("POST", "/api/v1/auth/pairings", map[string]string{"device_label": label})
	Expect(status).To(Equal(201), "pair create HTTP %d", status)
	var pairing domain.PairingCreated
	Expect(json.Unmarshal(data, &pairing)).To(Succeed())

	wCLI(w, 0, append([]string{"auth", "pairings"}, profileArgs(s)...)...)
	op, _ := service.NewID()
	intent, _ := json.Marshal(map[string]string{"code": pairing.Code, "origin": pairing.Origin, "etag": pairing.ETag, "operation_id": op})
	wCLIWithStdin(w, bytes.NewReader(intent), 0, append([]string{"auth", "approve", pairing.ID}, profileArgs(s)...)...)

	status, data = doReq("POST", "/api/v1/auth/pairings/"+pairing.ID+"/poll", map[string]string{"polling_secret": pairing.PollingSecret})
	Expect(status).To(Equal(200))
	var poll domain.PairingPoll
	Expect(json.Unmarshal(data, &poll)).To(Succeed())
	Expect(poll.Session).NotTo(BeNil())
	Expect(poll.Token).NotTo(BeEmpty())
	return *poll.Session, poll.Token
}
