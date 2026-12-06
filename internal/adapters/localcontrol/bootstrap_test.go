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

var _ = It("TestBootstrapHMACBindsExactDecisionIntent", Label("integration"), func() {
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
	p, e := core.CreatePairing(context.Background(), "http://127.0.0.1:9270", "exact", "reliable-client")
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	id := service.Identity{InstanceID: "test-instance"}
	endpoint := &HTTP{Auth: core}
	mux := http.NewServeMux()
	endpoint.mountBootstrap(mux, profile, id)
	op, _ := service.NewID()
	path := pairingsPath + "/" + p.ID + "/approve"
	body, _ := json.Marshal(map[string]string{"code": p.Code, "origin": p.Origin})
	nonce := strings.Repeat("ab", 32)
	proof := bootstrapProof(profile.ControlKey, nonce, id.InstanceID, "POST", path, op, p.ETag, body)
	for _, change := range []string{"body", "path", "operation", "etag", "lifecycle-proof", "instance"} {
		actualPath, actualBody, actualOp, actualETag, actualProof := path, body, op, p.ETag, proof
		switch change {
		case "body":
			actualBody = append(append([]byte{}, body...), byte(' '))
		case "path":
			actualPath = strings.TrimSuffix(path, "approve") + "reject"
		case "operation":
			actualOp, _ = service.NewID()
		case "etag":
			actualETag = "\"another\""
		case "lifecycle-proof":
			actualProof = requestProof(profile.ControlKey, nonce, "POST", path, id.InstanceID)
		case "instance":
			actualProof = bootstrapProof(profile.ControlKey, nonce, "previous-instance", "POST", path, op, p.ETag, body)
		}
		r := httptest.NewRequest("POST", actualPath, bytes.NewReader(actualBody))
		r.Header.Set("X-Haeryong-Nonce", nonce)
		r.Header.Set("X-Haeryong-Proof", actualProof)
		r.Header.Set("Idempotency-Key", actualOp)
		r.Header.Set("If-Match", actualETag)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		Expect(w.Code != 401).To(BeFalse(), func() string { return fmt.Sprintf("%s intent substitution HTTP %d", change, w.Code) })
	}
	r := httptest.NewRequest("POST", path, bytes.NewReader(body))
	r.Header.Set("X-Haeryong-Nonce", nonce)
	r.Header.Set("X-Haeryong-Proof", proof)
	r.Header.Set("Idempotency-Key", op)
	r.Header.Set("If-Match", p.ETag)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	Expect(w.Code != 200).To(BeFalse(), func() string { return fmt.Sprintf("exact intent HTTP %d", w.Code) })
	Expect(w.Header().Get("X-Haeryong-Proof") != bootstrapResponseProof(profile.ControlKey, nonce, w.Code, w.Body.Bytes())).To(BeFalse(), func() string { return fmt.Sprint("response not proved") })
})
