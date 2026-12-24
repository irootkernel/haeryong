package manager

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// buildNestedVersionMetadata produces the normalized version metadata JSON
// matching internal/application/import/publication.go:normalizedVersion.
func buildNestedVersionMetadata(docID, projectID, title, docPurpose, projectNameSnapshot, viewerProfile, sourceBasis, versionID, baseVersionID, createdAt, payloadSHA string, defaultPage *string, sourceIntent any) ([]byte, error) {
	if viewerProfile == "" {
		viewerProfile = "html_js_v1"
	}
	if sourceBasis == "" {
		sourceBasis = "unverified"
	}
	doc := map[string]any{
		"id":         docID,
		"project_id": projectID,
		"title":      title,
	}
	if docPurpose != "" {
		doc["purpose"] = docPurpose
	}
	if projectNameSnapshot != "" {
		doc["project_name_snapshot"] = projectNameSnapshot
	}
	var basePtr *string
	if baseVersionID != "" {
		b := baseVersionID
		basePtr = &b
	}
	return json.Marshal(map[string]any{
		"schema_version": "1.0",
		"viewer_profile": viewerProfile,
		"source_basis":   sourceBasis,
		"document":       doc,
		"version": map[string]any{
			"id":              versionID,
			"base_version_id": basePtr,
			"source_intent":   sourceIntent,
			"created_at":      createdAt,
		},
		"content": map[string]any{
			"default_page":   defaultPage,
			"inventory":      "/api/v1/versions/" + versionID + "/files",
			"payload_sha256": payloadSHA,
		},
	})
}

func extractSourceIntent(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	if vm, ok := m["version"].(map[string]any); ok {
		return vm["source_intent"]
	}
	return nil
}

// rewriteSuppliedMetadata preserves author-supplied regions, sources, evidence,
// references, pages, and display fields while updating only the version identity
// and payload digest fields required by PublishDraft's parseMetadata validation.
func rewriteSuppliedMetadata(raw []byte, versionID, baseVersionID, payloadSHA string) ([]byte, error) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if vm, ok := m["version"].(map[string]any); ok {
		vm["id"] = versionID
		if baseVersionID == "" {
			vm["base_version_id"] = nil
		} else {
			vm["base_version_id"] = baseVersionID
		}
	}
	if cm, ok := m["content"].(map[string]any); ok {
		if _, has := cm["payload_sha256"]; has {
			cm["payload_sha256"] = payloadSHA
		}
		if _, has := cm["inventory"]; has {
			cm["inventory"] = "/api/v1/versions/" + versionID + "/files"
		}
	}
	return json.Marshal(m)
}

// AcceptTextCorrection validates an accepted `new_version_proposal` finding
// containing a structured text correction, verifies base_version_id is still
// the document's latest immutable version, enforces an exact non-overlapping
// single match of old_text in the targeted file, preserves nested normalized
// and author-supplied metadata, respects any existing authoring work/lease,
// and materializes a complete unpublished draft candidate through the existing
// local_authoring draft engine.
//
// It never publishes automatically, never mutates original object bytes, and
// transfers no personal Review or Notes.
func (s *Service) AcceptTextCorrection(ctx context.Context, ownerPrincipalID, findingID, expectedETag string) (domain.ManagerCorrectionResult, error) {
	return s.acceptTextCorrection(ctx, nil, domain.Request{}, ownerPrincipalID, findingID, expectedETag, false)
}

func (s *Service) buildPolicyTextCorrectionDraft(ctx context.Context, findingID, expectedETag string) (domain.ManagerCorrectionResult, error) {
	return s.acceptTextCorrection(ctx, nil, domain.Request{}, "", findingID, expectedETag, true)
}

// AcceptTextCorrectionIdempotent runs AcceptTextCorrection through the
// standard receipt Replay/Execute pipeline so HTTP retries with the same
// Idempotency-Key replay the original 201 response cleanly.
func (s *Service) AcceptTextCorrectionIdempotent(ctx context.Context, auth app.Authority, req domain.Request, ownerPrincipalID, findingID, expectedETag string) (domain.Response, error) {
	if auth == nil {
		return domain.Response{}, domain.ErrDenied
	}
	if resp, found, err := app.Replay(ctx, s.Store, auth, req); err != nil || found {
		return resp, err
	}
	var result domain.ManagerCorrectionResult
	var commitResp domain.Response
	_, err := s.acceptTextCorrection(ctx, func(fn func(app.WriteTx) error) (domain.Response, error) {
		r, e := app.Execute(ctx, s.Store, auth, req, nil, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
			if err := fn(tx); err != nil {
				return domain.Response{}, err
			}
			body, _ := json.Marshal(result)
			return domain.Response{
				Status:  201,
				Headers: map[string]string{"ETag": result.Draft.ETag},
				Body:    body,
			}, nil
		})
		if e == nil {
			commitResp = r
		}
		return r, e
	}, req, ownerPrincipalID, findingID, expectedETag, false, &result)
	if err != nil {
		return domain.Response{}, err
	}
	if commitResp.Status != 0 {
		return commitResp, nil
	}
	body, _ := json.Marshal(result)
	return domain.Response{
		Status:  201,
		Headers: map[string]string{"ETag": result.Draft.ETag},
		Body:    body,
	}, nil
}

func (s *Service) acceptTextCorrection(
	ctx context.Context,
	commitFn func(func(app.WriteTx) error) (domain.Response, error),
	_ domain.Request,
	ownerPrincipalID, findingID, expectedETag string,
	policyDriven bool,
	outTarget ...*domain.ManagerCorrectionResult,
) (domain.ManagerCorrectionResult, error) {
	var zero domain.ManagerCorrectionResult
	if s.Bytes == nil {
		return zero, errors.New("content bytes unavailable")
	}
	if findingID == "" || expectedETag == "" {
		return zero, domain.ErrInvalidTarget
	}

	// Step 1: Load & validate finding, document, base version, authoring guard, and target entry.
	var (
		finding     domain.Finding
		prop        domain.ManagerTextCorrectionProposal
		baseVer     domain.Version
		doc         domain.QueryDocument
		targetObj   domain.Object
		suppliedObj *domain.Object
		allEntries  []domain.Entry
		ownerID     string
		authEpoch   string
		permRev     int64
		configRev   int64
	)
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		authState, err := tx.AuthState()
		if err != nil {
			return err
		}
		if ownerPrincipalID != "" && ownerPrincipalID != authState.OwnerID {
			return domain.ErrDenied
		}
		ownerID = authState.OwnerID
		authEpoch = authState.AuthEpoch

		f, err := tx.Finding(findingID)
		if err != nil {
			return err
		}
		if domain.FindingETag(f) != expectedETag {
			return domain.ErrPrecondition
		}
		if f.Kind != "new_version_proposal" || (f.Status != "proposed" && !(!policyDriven && f.Status == "blocked" && f.Reason == "attempt_no_final_output")) {
			return domain.ErrTransition
		}
		if err := json.Unmarshal(f.Proposal, &prop); err != nil {
			return domain.ErrInvalidTarget
		}
		if prop.OriginUnit.DocumentID == "" || prop.OriginUnit.VersionID == "" ||
			domain.ValidatePayloadPath(prop.Correction.PagePath) != nil ||
			prop.Correction.OldText == "" || prop.Correction.OldText == prop.Correction.NewText {
			return domain.ErrInvalidTarget
		}
		v, d, err := checkVisibleVersion(tx, prop.OriginUnit.VersionID)
		if err != nil {
			return err
		}
		if d.ID != prop.OriginUnit.DocumentID || d.ProjectID != prop.OriginUnit.ProjectID {
			return domain.ErrInvalidTarget
		}
		if d.LatestVersionID != v.ID {
			return domain.ErrManagerStaleBase
		}
		// H2: Guard existing authoring work/lease/ready draft before staging bytes.
		if w, wErr := tx.AuthoringByDocument(d.ID); wErr == nil {
			if err := checkAuthoringWorkCompatible(tx, w, v.ID); err != nil {
				return err
			}
		} else if !errors.Is(wErr, domain.ErrNotFound) {
			return wErr
		}
		entry, err := tx.QueryEntry(v.ContentSetID, prop.Correction.PagePath)
		if err != nil {
			return err
		}
		if entry.Kind != "file" {
			return domain.ErrInvalidTarget
		}
		obj, err := tx.Object(entry.Hash)
		if err != nil {
			return err
		}
		if obj.State != "ready" {
			return domain.ErrDeleting
		}
		if v.MetadataHash != "" {
			mo, err := tx.Object(v.MetadataHash)
			if err != nil {
				return err
			}
			if mo.State != "ready" {
				return domain.ErrDeleting
			}
			suppliedObj = &mo
		}
		sc, err := tx.Scope(d.ProjectID)
		if err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		after := ""
		for {
			rows, err := tx.Entries(v.ContentSetID, after, 128)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			allEntries = append(allEntries, rows...)
			after = rows[len(rows)-1].Path
			if len(rows) < 128 {
				break
			}
		}
		finding = f
		baseVer = v
		doc = d
		targetObj = obj
		permRev = sc.Project.PermissionsRevision
		configRev = cfg.Revision
		return nil
	})
	if err != nil {
		return zero, err
	}

	// Step 2: Read original immutable bytes of ONLY the target file and apply
	// exact single non-overlapping match replacement outside the DB write lock.
	var updatedBytes []byte
	err = s.Bytes.Read(ctx, targetObj, domain.Pin{Kind: "read", OwnerID: "manager-correction:" + findingID}, func(rs io.ReadSeeker) error {
		orig, err := io.ReadAll(rs)
		if err != nil {
			return err
		}
		oldBytes := []byte(prop.Correction.OldText)
		first := bytes.Index(orig, oldBytes)
		if first < 0 {
			return domain.ErrManagerNoMatch
		}
		if bytes.Index(orig[first+1:], oldBytes) >= 0 {
			return domain.ErrManagerAmbiguous
		}
		updatedBytes = make([]byte, 0, len(orig)-len(oldBytes)+len(prop.Correction.NewText))
		updatedBytes = append(updatedBytes, orig[:first]...)
		updatedBytes = append(updatedBytes, prop.Correction.NewText...)
		updatedBytes = append(updatedBytes, orig[first+len(oldBytes):]...)
		return nil
	})
	if err != nil {
		return zero, err
	}

	// If base version had author-supplied metadata, read and rewrite only version identity/digest.
	var origSupplied []byte
	if suppliedObj != nil {
		err = s.Bytes.Read(ctx, *suppliedObj, domain.Pin{Kind: "read", OwnerID: "manager-correction-meta:" + findingID}, func(rs io.ReadSeeker) error {
			var rErr error
			origSupplied, rErr = io.ReadAll(rs)
			return rErr
		})
		if err != nil {
			return zero, err
		}
	}

	// Step 3: Store only the modified file's new bytes into the immutable object store.
	setID, err := service.NewID()
	if err != nil {
		return zero, err
	}
	draftID, err := service.NewID()
	if err != nil {
		return zero, err
	}
	jobID, err := service.NewID()
	if err != nil {
		return zero, err
	}
	newVersionID, err := service.NewID()
	if err != nil {
		return zero, err
	}
	pinID := "manager-correction:" + draftID + ":" + prop.Correction.PagePath
	newObj, err := s.Bytes.Put(ctx, bytes.NewReader(updatedBytes), func(tx app.WriteTx, o domain.Object) error {
		return tx.AcquirePin(domain.Pin{ID: pinID, Kind: "import", OwnerID: draftID, Hash: o.Hash})
	})
	if err != nil {
		return zero, err
	}
	defer func() {
		_ = s.Store.Write(context.Background(), func(tx app.WriteTx) error {
			return tx.ReleasePin(pinID)
		})
	}()

	// Build updated entry list preserving every unchanged file's immutable hash.
	newEntries := make([]domain.Entry, len(allEntries))
	h := sha256.New()
	for i, e := range allEntries {
		ne := e
		ne.ContentSetID = setID
		if e.Path == prop.Correction.PagePath {
			ne.Hash = newObj.Hash
			ne.Size = newObj.Size
		}
		newEntries[i] = ne
		line, err := importer.InventoryLine(ne)
		if err != nil {
			return zero, err
		}
		_, _ = h.Write(line)
	}
	payloadSHA := hex.EncodeToString(h.Sum(nil))
	now := s.now()

	// H1 / B1: Build nested normalized metadata matching import/publication.go:normalizedVersion,
	// preserving source_intent and streaming author-supplied metadata into the candidate manifest.
	sourceIntent := extractSourceIntent(baseVer.Metadata)
	metaBytes, err := buildNestedVersionMetadata(
		doc.ID, doc.ProjectID, baseVer.Title, baseVer.DocumentPurpose, baseVer.ProjectNameSnapshot,
		baseVer.ViewerProfile, baseVer.SourceBasis, newVersionID, baseVer.ID, now, payloadSHA, baseVer.DefaultPage, sourceIntent,
	)
	if err != nil {
		return zero, err
	}

	// Preserve author-supplied metadata (regions/sources/evidence/references) with updated identity/digest.
	var newMetadataHash string
	var rewrittenSupplied []byte
	if len(origSupplied) > 0 {
		rewritten, err := rewriteSuppliedMetadata(origSupplied, newVersionID, baseVer.ID, payloadSHA)
		if err != nil {
			return zero, err
		}
		rewrittenSupplied = rewritten
		metaObj, err := s.Bytes.Put(ctx, bytes.NewReader(rewritten), func(tx app.WriteTx, o domain.Object) error {
			return tx.AcquirePin(domain.Pin{ID: pinID + ":supplied", Kind: "import", OwnerID: draftID, Hash: o.Hash})
		})
		if err != nil {
			return zero, err
		}
		newMetadataHash = metaObj.Hash
		defer func() {
			_ = s.Store.Write(context.Background(), func(tx app.WriteTx) error {
				return tx.ReleasePin(pinID + ":supplied")
			})
		}()
	}

	manifestIntent := domain.ImportIntent{
		JobID:               jobID,
		ProjectID:           doc.ProjectID,
		DocumentID:          doc.ID,
		VersionID:           newVersionID,
		BaseVersionID:       baseVer.ID,
		NewDocument:         false,
		ContentSetID:        setID,
		PayloadSHA:          payloadSHA,
		MetadataHash:        newMetadataHash,
		Title:               baseVer.Title,
		DocumentPurpose:     baseVer.DocumentPurpose,
		ProjectNameSnapshot: baseVer.ProjectNameSnapshot,
		CreatedAt:           now,
	}
	manifestVer := domain.Version{
		ID:                  newVersionID,
		DocumentID:          doc.ID,
		BaseVersionID:       baseVer.ID,
		ContentSetID:        setID,
		Title:               baseVer.Title,
		DefaultPage:         baseVer.DefaultPage,
		ViewerProfile:       baseVer.ViewerProfile,
		SourceBasis:         baseVer.SourceBasis,
		Metadata:            metaBytes,
		PayloadSHA:          payloadSHA,
		MetadataHash:        newMetadataHash,
		DocumentPurpose:     baseVer.DocumentPurpose,
		ProjectNameSnapshot: baseVer.ProjectNameSnapshot,
	}
	var manifestBuf bytes.Buffer
	var suppliedReader io.ReadSeeker
	if len(rewrittenSupplied) > 0 {
		suppliedReader = bytes.NewReader(rewrittenSupplied)
	}
	if err := importer.WriteCandidateManifest(&manifestBuf, manifestIntent, manifestVer, suppliedReader); err != nil {
		return zero, err
	}
	manifestObj, err := s.Bytes.Put(ctx, bytes.NewReader(manifestBuf.Bytes()), func(tx app.WriteTx, o domain.Object) error {
		return tx.AcquirePin(domain.Pin{ID: pinID + ":manifest", Kind: "import", OwnerID: draftID, Hash: o.Hash})
	})
	if err != nil {
		return zero, err
	}
	defer func() {
		_ = s.Store.Write(context.Background(), func(tx app.WriteTx) error {
			return tx.ReleasePin(pinID + ":manifest")
		})
	}()

	// Step 4: Atomically re-check base currency, finding ETag, and authoring guard,
	// stage the new content set, create the unpublished draft through the existing
	// local_authoring draft engine, and link the finding with minimal non-path metadata.
	var out domain.ManagerCorrectionResult
	apply := func(tx app.WriteTx) error {
		curDoc, err := checkVisibleDocument(tx, doc.ID)
		if err != nil {
			return err
		}
		if curDoc.LatestVersionID != baseVer.ID {
			return domain.ErrManagerStaleBase
		}
		curFinding, err := tx.Finding(finding.ID)
		if err != nil {
			return err
		}
		if domain.FindingETag(curFinding) != expectedETag || (curFinding.Status != "proposed" && !(!policyDriven && curFinding.Status == "blocked" && curFinding.Reason == "attempt_no_final_output")) {
			return domain.ErrPrecondition
		}
		if policyDriven {
			if findingSuppressedByOwnerTx(tx, curFinding) {
				return domain.ErrDenied
			}
			cfg, cErr := tx.Configuration()
			if cErr != nil {
				return cErr
			}
			pol, pErr := effectivePolicyForTx(tx, curFinding.JobID, cfg, []string{curDoc.ProjectID})
			if pErr != nil {
				return pErr
			}
			if pol.TextCorrection != "draft" {
				return domain.ErrDenied
			}
			var runPtr *domain.ScanRun
			if r, rErr := tx.ScanRun(curFinding.JobID); rErr == nil {
				runPtr = &r
			}
			var factsWrap struct {
				AttemptFacts *domain.ManagerAttemptFacts `json:"attempt_facts"`
			}
			attemptID := ""
			if json.Unmarshal(curFinding.Proposal, &factsWrap) == nil && factsWrap.AttemptFacts != nil {
				attemptID = factsWrap.AttemptFacts.AttemptID
				if factsWrap.AttemptFacts.WebSearchRecorded {
					return domain.ErrManagerWebSearchHeld
				}
				if factsWrap.AttemptFacts.EndedWithoutOutput {
					return domain.ErrManagerNoOutputHeld
				}
			}
			facts := loadAttemptFactsTx(tx, attemptID, runPtr)
			if facts.WebSearchRecorded {
				return domain.ErrManagerWebSearchHeld
			}
			if facts.EndedWithoutOutput {
				return domain.ErrManagerNoOutputHeld
			}
		}
		if err := tx.CreateContentSet(setID, app.EmptyInventorySHA256); err != nil {
			return err
		}
		for _, ne := range newEntries {
			if err := tx.StageEntry(ne); err != nil {
				return err
			}
		}
		if err := tx.SealContentSetDigest(setID, payloadSHA); err != nil {
			return err
		}

		// H2: Reuse or create authoring_work while refusing active leases,
		// existing preparing/ready drafts, or base-version drift.
		w, err := tx.AuthoringByDocument(curDoc.ID)
		if errors.Is(err, domain.ErrNotFound) {
			workID, wErr := service.NewID()
			if wErr != nil {
				return wErr
			}
			lib, lErr := tx.Library()
			if lErr != nil {
				return lErr
			}
			docPtr := curDoc.ID
			basePtr := baseVer.ID
			w = domain.AuthoringWork{
				ID:            workID,
				ProjectID:     curDoc.ProjectID,
				PrincipalID:   ownerID,
				DocumentID:    &docPtr,
				BaseVersionID: &basePtr,
				DraftID:       draftID,
				Revision:      1,
				Runtime:       lib.RuntimeGeneration,
				Released:      true,
			}
			if err := tx.PutAuthoringWork(w, 0); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if err := checkAuthoringWorkCompatible(tx, w, baseVer.ID); err != nil {
				return err
			}
			w.DraftID = draftID
			basePtr := baseVer.ID
			w.BaseVersionID = &basePtr
			if err := tx.PutAuthoringWork(w, w.Revision); err != nil {
				return err
			}
		}

		jobScope, _ := json.Marshal(map[string]any{
			"principal_id":     ownerID,
			"auth_epoch":       authEpoch,
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		if err := tx.CreateJob(domain.Job{
			ID:             jobID,
			Kind:           "local_authoring",
			Scope:          jobScope,
			ConfigRevision: configRev,
			Permissions:    map[string]int64{curDoc.ProjectID: permRev},
		}); err != nil {
			return err
		}

		docIDPtr := curDoc.ID
		baseIDPtr := baseVer.ID
		draft := domain.Draft{
			Origin:              "local_authoring",
			ID:                  draftID,
			ProjectID:           curDoc.ProjectID,
			DocumentID:          &docIDPtr,
			BaseVersionID:       &baseIDPtr,
			AllocatedDocumentID: curDoc.ID,
			JobID:               jobID,
			ProposedVersionID:   newVersionID,
			State:               "preparing",
			Intent:              "draft",
			CreatedAt:           now,
			UpdatedAt:           now,
			DocumentPurpose:     baseVer.DocumentPurpose,
			ProjectNameSnapshot: baseVer.ProjectNameSnapshot,
		}
		if err := tx.CreateDraft(draft); err != nil {
			return err
		}
		importIntent := domain.ImportIntent{
			JobID:               jobID,
			ProjectID:           curDoc.ProjectID,
			DocumentID:          curDoc.ID,
			VersionID:           newVersionID,
			BaseVersionID:       baseVer.ID,
			NewDocument:         false,
			DocumentRevision:    curDoc.Revision,
			ContentSetID:        setID,
			PayloadSHA:          payloadSHA,
			MetadataHash:        newMetadataHash,
			Title:               baseVer.Title,
			DocumentPurpose:     baseVer.DocumentPurpose,
			ProjectNameSnapshot: baseVer.ProjectNameSnapshot,
			CreatedAt:           now,
		}
		if err := tx.CreateLocalDraftIntent(domain.LocalDraftIntent{
			JobID:               jobID,
			DraftID:             draftID,
			WorkID:              w.ID,
			PrincipalID:         ownerID,
			AuthEpoch:           authEpoch,
			PermissionsRevision: permRev,
			Import:              importIntent,
		}); err != nil {
			return err
		}

		draft, err = tx.Draft(draftID)
		if err != nil {
			return err
		}
		draft.ContentOrigin = "local_authoring"
		draft.State = "ready"
		draft.ProposedVersionID = newVersionID
		draft.ContentSetID = setID
		draft.PayloadSHA = payloadSHA
		draft.ManifestSHA = manifestObj.Hash
		draft.Metadata = metaBytes
		draft.MetadataHash = newMetadataHash
		draft.DocumentPurpose = baseVer.DocumentPurpose
		draft.UpdatedAt = now
		if err := tx.UpdateDraft(draft, draft.Revision); err != nil {
			return err
		}
		j, err := tx.ClaimJob(jobID)
		if err != nil {
			return err
		}
		resJSON, _ := json.Marshal(map[string]any{
			"candidate_origin":       "local_authoring",
			"finding_id":             curFinding.ID,
			"draft_id":               draftID,
			"base_version_id":        baseVer.ID,
			"proposed_version_id":    newVersionID,
			"provider_execute_count": 0,
		})
		if err := tx.SetJobResult(jobID, resJSON); err != nil {
			return err
		}
		if err := tx.FinishJob(jobID, j.AttemptGeneration, "", nil); err != nil {
			return err
		}

		// M10: Store only minimal non-path IDs in applied_ref_json so purged page
		// paths and payload digests do not linger after purge.
		prevRev := curFinding.Revision
		curFinding.Status = "applied"
		curFinding.ApprovalRequired = false
		curFinding.Reason = "correction_draft_created"
		decidedBy := ownerID
		if policyDriven {
			curFinding.Reason = "policy_auto_draft_created"
			decidedBy = "auto"
		}
		curFinding.AppliedRef, _ = json.Marshal(map[string]any{
			"draft_id":            draftID,
			"base_version_id":     baseVer.ID,
			"proposed_version_id": newVersionID,
		})
		curFinding.DecidedBy = &decidedBy
		curFinding.DecidedAt = &now
		curFinding.Revision++
		curFinding.UpdatedAt = now
		if err := tx.ReviseFinding(curFinding, prevRev); err != nil {
			return err
		}

		finalDraft, err := tx.Draft(draftID)
		if err != nil {
			return err
		}
		out = domain.ManagerCorrectionResult{
			FindingID:         curFinding.ID,
			DraftID:           finalDraft.ID,
			BaseVersionID:     baseVer.ID,
			ProposedVersionID: newVersionID,
			PagePath:          prop.Correction.PagePath,
			PayloadSHA256:     payloadSHA,
			Draft:             domain.ViewDraft(finalDraft),
		}
		if len(outTarget) > 0 && outTarget[0] != nil {
			*outTarget[0] = out
		}
		return nil
	}
	if commitFn != nil {
		_, err = commitFn(apply)
	} else {
		err = s.Store.Write(ctx, apply)
	}
	if err != nil {
		return zero, fmt.Errorf("apply text correction: %w", err)
	}
	return out, nil
}

// checkAuthoringWorkCompatible mirrors import/authoring_admission.go:BindGeneration
// so AcceptTextCorrection never overwrites an active lease, an existing
// preparing/ready draft, or shifts the base of an untouched authoring tree.
func checkAuthoringWorkCompatible(tx app.WriteTx, w domain.AuthoringWork, baseVersionID string) error {
	if !w.Released {
		return domain.ErrConflict
	}
	if w.BaseVersionID != nil && *w.BaseVersionID != "" && *w.BaseVersionID != baseVersionID {
		return domain.ErrConflict
	}
	if w.DraftID != "" {
		old, err := tx.Draft(w.DraftID)
		if err != nil {
			return err
		}
		if old.State == "preparing" || old.State == "ready" {
			return domain.ErrConflict
		}
	}
	return nil
}
