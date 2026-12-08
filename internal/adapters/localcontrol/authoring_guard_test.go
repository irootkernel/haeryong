package localcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

type memAuthoringStub struct {
	workID   string
	draftID  string
	released bool
}

func (s *memAuthoringStub) ValidateSelection(_ context.Context, _ string, _ importer.AuthoringRequest) error {
	return nil
}

func (s *memAuthoringStub) Request(_ context.Context, _, _, _ string, req importer.AuthoringRequest) (domain.Response, error) {
	switch req.Action {
	case "open":
		s.workID = workflowTestID()
		body, _ := json.Marshal(importer.AuthoringView{
			WorkID:       s.workID,
			AbsolutePath: "/mem/work/" + s.workID,
			Precondition: domain.WorkspaceUpdate{},
		})
		return domain.Response{Status: http.StatusOK, Body: body}, nil
	case "submit":
		s.draftID = workflowTestID()
		body, _ := json.Marshal(struct {
			Work  importer.AuthoringView `json:"work"`
			Draft importer.DraftView     `json:"draft"`
		}{
			Work:  importer.AuthoringView{WorkID: s.workID, DraftID: s.draftID, Precondition: domain.WorkspaceUpdate{}},
			Draft: importer.DraftView{ID: s.draftID},
		})
		return domain.Response{Status: http.StatusOK, Body: body}, nil
	case "show":
		body, _ := json.Marshal(importer.AuthoringView{WorkID: s.workID, DraftID: s.draftID, Precondition: domain.WorkspaceUpdate{}})
		return domain.Response{Status: http.StatusOK, Body: body}, nil
	case "release":
		s.released = true
		body, _ := json.Marshal(importer.AuthoringView{WorkID: s.workID, DraftID: s.draftID, Precondition: domain.WorkspaceUpdate{}})
		return domain.Response{Status: http.StatusOK, Body: body}, nil
	default:
		return domain.Response{}, domain.ErrInvalidTarget
	}
}

var _ = It("S2AuthoringGuard returns 503 FEATURE_NOT_READY on generate when AuthoringGenerate is nil while non-AI authoring works", Label("integration"), func() {
	ctx := context.Background()

	store := storagetest.New()
	core := appauth.New(store)
	pair, err := core.CreatePairing(ctx, "http://127.0.0.1:9270", "authoring guard owner", "fixture")
	Expect(err).NotTo(HaveOccurred())
	_, err = core.BootstrapDecide(ctx, domain.PairingDecision{
		ID:          pair.ID,
		Code:        pair.Code,
		Origin:      pair.Origin,
		ETag:        pair.ETag,
		OperationID: workflowTestID(),
		Action:      "approve",
	})
	Expect(err).NotTo(HaveOccurred())
	redeemed, err := core.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(err).NotTo(HaveOccurred())
	owner := redeemed.Token
	health, err := store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	project := health.Library.UnfiledProjectID

	profile := service.Profile{
		Name:         "authoring-guard",
		ProfileID:    health.Library.ProfileID,
		LibraryID:    health.Library.ID,
		DataDir:      "/mem/library",
		ControlKey:   strings.Repeat("ab", 32),
		StorageState: "ready",
	}

	ln := newLoopbackPipeListener(0)
	instanceID := workflowTestID()
	endpoint := &HTTP{
		Auth:              core,
		authoringHandler:  &memAuthoringStub{},
		AuthoringGenerate: nil,
		Listen:            func(string, string) (net.Listener, error) { return ln, nil },
	}
	id := service.Identity{
		InstanceID: instanceID,
		LibraryID:  profile.LibraryID,
		ProfileID:  profile.ProfileID,
		API:        service.APIVersion,
		Storage:    service.StorageState{Ready: true},
	}
	id, err = endpoint.Start(ctx, profile, id, 0, func() {})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(endpoint.Close(ctx)).To(Succeed()); Expect(<-endpoint.Done()).To(Succeed()) })

	callCtx := WithDialContext(ctx, ln.DialContext)

	// Direct unit check on workflowFailure error mapping.
	failureResp := workflowFailure(domain.ErrFeatureNotReady)
	Expect(failureResp.Status).To(Equal(503))
	var parsedFailure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	Expect(json.Unmarshal(failureResp.Body, &parsedFailure)).To(Succeed())
	Expect(parsedFailure.Error.Code).To(Equal("FEATURE_NOT_READY"))

	checkout := "/mem/checkout"

	// 1. Non-AI open -> submit -> show -> release must all succeed when AuthoringGenerate is nil.
	openRaw, err := AuthoringCall(callCtx, profile, id, owner, workflowTestID(), AuthoringInvocation{
		Request:            importer.AuthoringRequest{Action: "open", ProjectID: project},
		InvocationCheckout: checkout,
	})
	Expect(err).NotTo(HaveOccurred())
	var opened importer.AuthoringView
	Expect(json.Unmarshal(openRaw, &opened)).To(Succeed())
	Expect(opened.WorkID).NotTo(BeEmpty())

	submitRaw, err := AuthoringCall(callCtx, profile, id, owner, workflowTestID(), AuthoringInvocation{
		Request: importer.AuthoringRequest{
			Action:          "submit",
			WorkID:          opened.WorkID,
			Precondition:    &opened.Precondition,
			SubmittedDigest: strings.Repeat("11", 32),
			Title:           "Local Non-AI Plan",
		},
		InvocationCheckout: checkout,
	})
	Expect(err).NotTo(HaveOccurred())
	var submitted struct {
		Work  importer.AuthoringView `json:"work"`
		Draft importer.DraftView     `json:"draft"`
	}
	Expect(json.Unmarshal(submitRaw, &submitted)).To(Succeed())
	Expect(submitted.Draft.ID).NotTo(BeEmpty())

	showRaw, err := AuthoringCall(callCtx, profile, id, owner, workflowTestID(), AuthoringInvocation{
		Request:            importer.AuthoringRequest{Action: "show", WorkID: submitted.Work.WorkID},
		InvocationCheckout: checkout,
	})
	Expect(err).NotTo(HaveOccurred())
	var shown importer.AuthoringView
	Expect(json.Unmarshal(showRaw, &shown)).To(Succeed())
	Expect(shown.DraftID).To(Equal(submitted.Draft.ID))

	releaseRaw, err := AuthoringCall(callCtx, profile, id, owner, workflowTestID(), AuthoringInvocation{
		Request:            importer.AuthoringRequest{Action: "release", WorkID: submitted.Work.WorkID, Precondition: &submitted.Work.Precondition},
		InvocationCheckout: checkout,
	})
	Expect(err).NotTo(HaveOccurred())
	var released importer.AuthoringView
	Expect(json.Unmarshal(releaseRaw, &released)).To(Succeed())

	var jobsBefore int
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		jobs, err := tx.Jobs()
		if err != nil {
			return err
		}
		jobsBefore = len(jobs)
		return nil
	})).To(Succeed())

	// 2. Action "generate" with AuthoringGenerate == nil must return 503 FEATURE_NOT_READY (not 400 INVALID_REQUEST).
	genPayload, err := json.Marshal(map[string]any{
		"project_id":       project,
		"document_id":      nil,
		"intent":           "draft",
		"provider_id":      "codex",
		"prompt":           "must not run when AI is disabled",
		"source_selection": map[string]any{"selections": []any{}},
	})
	Expect(err).NotTo(HaveOccurred())
	_, err = AuthoringCall(callCtx, profile, id, owner, workflowTestID(), AuthoringInvocation{
		Request:            importer.AuthoringRequest{Action: "generate", WorkID: released.WorkID, Precondition: &released.Precondition},
		InvocationCheckout: checkout,
		Generation:         genPayload,
	})
	var bootstrapErr *BootstrapError
	Expect(errors.As(err, &bootstrapErr)).To(BeTrue(), "expected BootstrapError, got %v", err)
	Expect(bootstrapErr.Status).To(Equal(503))
	Expect(bootstrapErr.Code).To(Equal("FEATURE_NOT_READY"))

	// Confirm zero new provider/generation jobs were created.
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		jobs, err := tx.Jobs()
		if err != nil {
			return err
		}
		Expect(jobs).To(HaveLen(jobsBefore))
		return nil
	})).To(Succeed())

	// 3. M4: POST /local/v1/authoring rejects unsigned (401), invalid HMAC proof (401),
	// and forwarded (403) requests without creating any work.
	httpClient := ln.HTTPClient()
	postRaw := func(headers map[string]string) int {
		GinkgoHelper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, id.Endpoint+"/local/v1/authoring", strings.NewReader(`{"request":{"action":"open"}}`))
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := httpClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		resp.Body.Close()
		return resp.StatusCode
	}
	Expect(postRaw(map[string]string{"Authorization": "Bearer " + owner})).To(Equal(http.StatusUnauthorized))
	Expect(postRaw(map[string]string{
		"Authorization":    "Bearer " + owner,
		"Idempotency-Key":  workflowTestID(),
		"X-Haeryong-Nonce": strings.Repeat("aa", 32),
		"X-Haeryong-Proof": strings.Repeat("00", 32),
	})).To(Equal(http.StatusUnauthorized))
	Expect(postRaw(map[string]string{
		"Authorization":    "Bearer " + owner,
		"Idempotency-Key":  workflowTestID(),
		"X-Haeryong-Nonce": strings.Repeat("aa", 32),
		"X-Haeryong-Proof": strings.Repeat("00", 32),
		"X-Forwarded-For":  "203.0.113.9",
	})).To(Equal(http.StatusForbidden))
})
