package localcontrol

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
)

var _ = It("TestLocalControlOwnerSessionHMACBindsExactIntentAndRetiresPairings", Label("integration"), func() {
	store := storagetest.New()
	health, e := store.Health(context.Background())
	Expect(e).NotTo(HaveOccurred())
	profile := service.Profile{
		Name:         "bootstrap",
		ProfileID:    health.Library.ProfileID,
		LibraryID:    health.Library.ID,
		ControlKey:   strings.Repeat("cd", 32),
		StorageState: "ready",
	}
	core := appauth.New(store)
	id := service.Identity{InstanceID: "test-instance", Endpoint: "http://127.0.0.1:9270"}
	endpoint := &HTTP{Auth: core}
	mux := http.NewServeMux()
	endpoint.mountBootstrap(mux, profile, id)

	// Retired /local/v1/pairings routes return typed 404 NOT_FOUND.
	for _, retired := range []struct{ method, path string }{
		{"GET", pairingsPath},
		{"POST", pairingsPath + "/11111111-1111-4111-8111-111111111111/approve"},
		{"POST", pairingsPath + "/11111111-1111-4111-8111-111111111111/reject"},
	} {
		req := httptest.NewRequest(retired.method, retired.path, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		Expect(w.Code).To(Equal(http.StatusNotFound))
		Expect(w.Body.String()).To(ContainSubstring(`"NOT_FOUND"`))
	}

	op, _ := service.NewID()
	body, _ := json.Marshal(map[string]string{"device_label": "exact-cli", "origin": id.Endpoint})
	nonce := strings.Repeat("ab", 32)
	proof := ownerSessionRequestProof(profile, id, nonce, "POST", ownerSessionsPath, op, body)
	for _, change := range []string{"body", "operation", "lifecycle-proof", "instance", "profile", "library"} {
		actualBody, actualOp, actualProof := body, op, proof
		switch change {
		case "body":
			actualBody = append(append([]byte{}, body...), byte(' '))
		case "operation":
			actualOp, _ = service.NewID()
		case "lifecycle-proof":
			actualProof = requestProof(profile.ControlKey, nonce, "POST", ownerSessionsPath, id.InstanceID)
		case "instance":
			other := id
			other.InstanceID = "previous-instance"
			actualProof = ownerSessionRequestProof(profile, other, nonce, "POST", ownerSessionsPath, op, body)
		case "profile":
			otherP := profile
			otherP.ProfileID = "other-profile"
			actualProof = ownerSessionRequestProof(otherP, id, nonce, "POST", ownerSessionsPath, op, body)
		case "library":
			otherP := profile
			otherP.LibraryID = "other-library"
			actualProof = ownerSessionRequestProof(otherP, id, nonce, "POST", ownerSessionsPath, op, body)
		}
		r := httptest.NewRequest("POST", ownerSessionsPath, bytes.NewReader(actualBody))
		r.RemoteAddr = "127.0.0.1:41234"
		r.Header.Set("X-Haeryong-Nonce", nonce)
		r.Header.Set("X-Haeryong-Proof", actualProof)
		r.Header.Set("Idempotency-Key", actualOp)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		Expect(w.Code).To(Equal(http.StatusUnauthorized), fmt.Sprintf("%s intent substitution HTTP %d", change, w.Code))
	}

	// Presence of Origin, Forwarded, or any X-Forwarded-* header (even empty) is refused (403) even with valid HMAC.
	for _, tc := range []struct{ key, value string }{
		{"Origin", ""},
		{"Origin", id.Endpoint},
		{"Forwarded", ""},
		{"Forwarded", "for=127.0.0.1"},
		{"X-Forwarded-For", ""},
		{"X-Forwarded-Port", "443"},
		{"x-forwarded-custom", "1"},
	} {
		fwd := httptest.NewRequest("POST", ownerSessionsPath, bytes.NewReader(body))
		fwd.RemoteAddr = "127.0.0.1:41234"
		fwd.Header[tc.key] = []string{tc.value}
		fwd.Header.Set("X-Haeryong-Nonce", nonce)
		fwd.Header.Set("X-Haeryong-Proof", proof)
		fwd.Header.Set("Idempotency-Key", op)
		wFwd := httptest.NewRecorder()
		mux.ServeHTTP(wFwd, fwd)
		Expect(wFwd.Code).To(Equal(http.StatusForbidden), fmt.Sprintf("header %s=%q must be rejected", tc.key, tc.value))
	}

	// Exact signed intent succeeds (201) with signed response and raw token; replay returns 200 without raw token.
	r := httptest.NewRequest("POST", ownerSessionsPath, bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:41234"
	r.Header.Set("X-Haeryong-Nonce", nonce)
	r.Header.Set("X-Haeryong-Proof", proof)
	r.Header.Set("Idempotency-Key", op)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	Expect(w.Code).To(Equal(http.StatusCreated))
	Expect(w.Header().Get("X-Haeryong-Proof")).To(Equal(ownerSessionResponseProof(profile, nonce, w.Code, w.Body.Bytes())))

	rReplay := httptest.NewRequest("POST", ownerSessionsPath, bytes.NewReader(body))
	rReplay.RemoteAddr = "127.0.0.1:41234"
	rReplay.Header.Set("X-Haeryong-Nonce", nonce)
	rReplay.Header.Set("X-Haeryong-Proof", proof)
	rReplay.Header.Set("Idempotency-Key", op)
	wReplay := httptest.NewRecorder()
	mux.ServeHTTP(wReplay, rReplay)
	Expect(wReplay.Code).To(Equal(http.StatusOK))
	Expect(wReplay.Body.String()).NotTo(ContainSubstring(`"token"`))
})
