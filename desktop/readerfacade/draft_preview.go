package readerfacade

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Candidate channel IDs belong only to the isolated draft renderer. They are
// never placed in renderRef or used with a published /versions route.
type draftRenderRef struct {
	draftID, sessionID, channelID, pagePath string
	revision                                int64
	auth                                    authority
	epoch                                   uint64
	opMu                                    sync.Mutex
	closed                                  bool
}

type draftFileRef struct {
	draftID, path, etag string
	revision            int64
	epoch               uint64
}

func nativeDraftPath(value string) bool {
	return value != "" && utf8.ValidString(value) && !strings.ContainsRune(value, 0) &&
		!path.IsAbs(value) && value != "." && value != ".." && !strings.HasPrefix(value, "../") &&
		path.Clean(value) == value
}

func (s *ReaderService) draftEra(auth authority, epoch uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.contextCurrentLocked(auth) && s.attachmentID == auth.attachmentID && s.fsEpoch == epoch
}

func draftSessionMissing() *wireError {
	return &wireError{Status: 404, Code: "RENDER_SESSION_NOT_FOUND"}
}

func (s *ReaderService) draftPreviewOperation(operation string, payload json.RawMessage, auth authority) (any, *wireError) {
	switch operation {
	case "draftFiles", "draftFile":
		var in struct {
			ID       string `json:"draft_id"`
			Revision int64  `json:"revision"`
			Cursor   string `json:"cursor"`
			Path     string `json:"path"`
		}
		// Distinct closed structs prevent accepting a path on a list, or a
		// cursor on a byte stream, including explicitly supplied empty fields.
		if operation == "draftFiles" {
			var list struct {
				ID       string `json:"draft_id"`
				Revision int64  `json:"revision"`
				Cursor   string `json:"cursor"`
			}
			if e := decodeGenerationPayload(payload, &list, "draft_id", "revision"); e != nil {
				return nil, e
			}
			in.ID, in.Revision, in.Cursor = list.ID, list.Revision, list.Cursor
		} else {
			var file struct {
				ID       string `json:"draft_id"`
				Revision int64  `json:"revision"`
				Path     string `json:"path"`
			}
			if e := decodeGenerationPayload(payload, &file, "draft_id", "revision", "path"); e != nil {
				return nil, e
			}
			in.ID, in.Revision, in.Path = file.ID, file.Revision, file.Path
		}
		if !generationID.MatchString(in.ID) || in.Revision < 1 || in.Revision > 9007199254740991 {
			return nil, generationInvalid()
		}
		query := collection(map[string]string{"revision": strconv.FormatInt(in.Revision, 10), "cursor": in.Cursor})
		target := "/api/v1/drafts/" + url.PathEscape(in.ID)
		if operation == "draftFiles" {
			return s.referenceRead(target+"/files", query, auth)
		}
		if !nativeDraftPath(in.Path) {
			return nil, generationInvalid()
		}
		return s.openDraftFile(in.ID, in.Revision, in.Path, auth)
	case "draftRenderSessionCreate":
		var in struct {
			ID   string `json:"draft_id"`
			Page string `json:"page_path"`
			ETag string `json:"etag"`
			Key  string `json:"operation_id"`
		}
		if e := decodeGenerationPayload(payload, &in, "draft_id", "page_path", "etag", "operation_id"); e != nil {
			return nil, e
		}
		if !generationID.MatchString(in.ID) || !generationID.MatchString(in.Key) ||
			!generationETag.MatchString(in.ETag) || !nativeDraftPath(in.Page) {
			return nil, generationInvalid()
		}
		if remoteNativeEndpoint(auth.endpoint) {
			return nil, remoteNativeRendererRefusal(auth.endpoint)
		}
		s.mu.Lock()
		epoch := s.fsEpoch
		s.mu.Unlock()
		if !s.draftEra(auth, epoch) {
			return nil, eraReplaced()
		}
		target := "/api/v1/drafts/" + url.PathEscape(in.ID) + "/render-sessions"
		result := s.request("POST", target, nil, map[string]string{"If-Match": in.ETag, "Idempotency-Key": in.Key},
			jsonBody(map[string]string{"page_path": in.Page}), auth)
		view, _ := result.value.(map[string]any)
		ref := &draftRenderRef{draftID: in.ID, pagePath: in.Page, auth: auth, epoch: epoch}
		if view != nil {
			ref.sessionID, _ = view["session_id"].(string)
			ref.channelID, _ = view["version_id"].(string)
			revision, _ := view["revision"].(float64)
			if revision > 0 && revision <= 9007199254740991 && revision == float64(int64(revision)) {
				ref.revision = int64(revision)
			}
		}
		receipt := ref.receipt("POST", target, result.status)
		s.receipt("draftRenderSessionCreate", receipt)
		if result.werr != nil {
			return nil, result.werr
		}
		if result.status != http.StatusCreated || view["draft_id"] != in.ID || view["page_path"] != in.Page ||
			!generationID.MatchString(ref.sessionID) || ref.channelID == "" || ref.revision < 1 {
			if generationID.MatchString(ref.sessionID) {
				s.closeDraftRender(ref, "invalid_response")
			}
			return nil, uncertain(result.status)
		}
		s.mu.Lock()
		current := s.contextCurrentLocked(auth) && s.attachmentID == auth.attachmentID && s.fsEpoch == epoch
		if current {
			for _, existing := range s.draftRenders {
				if existing.draftID == ref.draftID && existing.sessionID == ref.sessionID {
					// Same-K receipt replay may name the already tracked delivery.
					current = existing.channelID == ref.channelID && existing.revision == ref.revision && existing.pagePath == ref.pagePath
					s.mu.Unlock()
					if !current {
						return nil, uncertain(result.status)
					}
					return view, nil
				}
			}
			s.draftRenders = append(s.draftRenders, ref)
		}
		s.mu.Unlock()
		if !current {
			s.closeDraftRender(ref, "late_candidate")
			return nil, eraReplaced()
		}
		return view, nil
	case "draftRenderSessionRenew", "draftRenderSessionClose":
		var in struct {
			ID      string `json:"draft_id"`
			Session string `json:"session_id"`
		}
		if e := decodeGenerationPayload(payload, &in, "draft_id", "session_id"); e != nil {
			return nil, e
		}
		if !generationID.MatchString(in.ID) || !generationID.MatchString(in.Session) {
			return nil, generationInvalid()
		}
		s.mu.Lock()
		var ref *draftRenderRef
		for _, owned := range s.draftRenders {
			if owned.draftID == in.ID && owned.sessionID == in.Session &&
				owned.auth.gen == auth.gen && owned.auth.attachmentID == auth.attachmentID && owned.epoch == s.fsEpoch {
				ref = owned
				break
			}
		}
		s.mu.Unlock()
		if ref == nil {
			return nil, draftSessionMissing()
		}
		if operation == "draftRenderSessionClose" {
			_, e := s.closeDraftRender(ref, "explicit")
			return nil, e
		}
		if remoteNativeEndpoint(auth.endpoint) {
			return nil, remoteNativeRendererRefusal(auth.endpoint)
		}
		ref.opMu.Lock()
		defer ref.opMu.Unlock()
		if ref.closed || !s.draftEra(auth, ref.epoch) {
			return nil, eraReplaced()
		}
		target := "/api/v1/drafts/" + url.PathEscape(ref.draftID) + "/render-sessions/" + url.PathEscape(ref.sessionID) + "/renew"
		result := s.request("POST", target, nil, nil, jsonBody(map[string]any{}), auth)
		s.receipt("draftRenderSessionRenew", ref.receipt("POST", target, result.status))
		if !s.draftEra(auth, ref.epoch) {
			return nil, eraReplaced()
		}
		if result.werr == nil && result.status != http.StatusNoContent && result.status != http.StatusOK {
			return nil, uncertain(result.status)
		}
		return result.value, result.werr
	}
	return nil, generationInvalid()
}

func (ref *draftRenderRef) receipt(method, target string, status int) map[string]any {
	return map[string]any{"resource_kind": "draft", "draft_id": ref.draftID, "session_id": ref.sessionID,
		"candidate_channel_id": ref.channelID, "revision": ref.revision, "page_path": ref.pagePath,
		"method": method, "path": target, "status": status}
}

// This cleanup always uses the delivery's captured authority, including when a
// newer attachment already owns the service. A success is only a real DELETE204.
func (s *ReaderService) closeDraftRender(ref *draftRenderRef, reason string) (map[string]any, *wireError) {
	ref.opMu.Lock()
	defer ref.opMu.Unlock()
	if ref.closed {
		return nil, nil
	}
	target := "/api/v1/drafts/" + url.PathEscape(ref.draftID) + "/render-sessions/" + url.PathEscape(ref.sessionID)
	result := s.request("DELETE", target, nil, nil, nil, ref.auth)
	row := ref.receipt("DELETE", target, result.status)
	row["reason"] = reason
	s.receipt("draftRenderSessionClose", row)
	if result.werr == nil && result.status == http.StatusNoContent {
		ref.closed = true
		s.mu.Lock()
		kept := s.draftRenders[:0]
		for _, owned := range s.draftRenders {
			if owned != ref {
				kept = append(kept, owned)
			}
		}
		s.draftRenders = kept
		s.mu.Unlock()
	} else if result.werr == nil {
		return row, uncertain(result.status)
	}
	return row, result.werr
}

func (s *ReaderService) closeDraftRenders(refs []*draftRenderRef, reason string) []map[string]any {
	rows := []map[string]any{}
	for _, ref := range refs {
		if row, _ := s.closeDraftRender(ref, reason); row != nil {
			rows = append(rows, row)
		}
	}
	return rows
}

func (s *ReaderService) openDraftFile(id string, revision int64, selectedPath string, auth authority) (any, *wireError) {
	s.mu.Lock()
	epoch := s.fsEpoch
	s.mu.Unlock()
	if !s.draftEra(auth, epoch) {
		return nil, eraReplaced()
	}
	serverEpoch, e := s.currentEpoch(auth)
	if e != nil {
		return nil, e
	}
	query := collection(map[string]string{"revision": strconv.FormatInt(revision, 10), "path": selectedPath})
	target := "/api/v1/drafts/" + url.PathEscape(id) + "/file"
	result := s.requestRaw("GET", target, query, nil, auth, true)
	if result.werr != nil {
		return nil, result.werr
	}
	if result.status != http.StatusOK {
		_, e := typedResult(result.status, result.body)
		result.close()
		return nil, e
	}
	streamID := randomID()
	if streamID == "" {
		result.close()
		return nil, networkError()
	}
	binding := &draftFileRef{draftID: id, revision: revision, path: selectedPath, epoch: epoch, etag: result.header.Get("ETag")}
	reply := map[string]any{"stream_id": streamID}
	if sum, size, ok := parseFileValidator(result.header); ok {
		reply["validator"] = map[string]any{"sha256": sum, "byte_size": size}
	}
	s.mu.Lock()
	current := s.contextCurrentLocked(auth) && s.attachmentID == auth.attachmentID && s.fsEpoch == epoch
	if current {
		s.streams[streamID] = &readerStream{id: streamID, body: result.response, cancel: result.cancel,
			auth: auth, epoch: serverEpoch, draftFile: binding}
	}
	s.mu.Unlock()
	if !current {
		result.close()
		return nil, eraReplaced()
	}
	s.receipt("draftFile", map[string]any{"draft_id": id, "revision": revision, "stream_id": streamID})
	return reply, nil
}

func (s *ReaderService) validateDraftFilePull(stream *readerStream) *wireError {
	ref := stream.draftFile
	s.mu.Lock()
	live := s.streams[stream.id] == stream && s.fsEpoch == ref.epoch
	s.mu.Unlock()
	if !live {
		return &wireError{Status: 409, Code: "STREAM_ATTACHMENT_REPLACED"}
	}
	query := collection(map[string]string{"revision": strconv.FormatInt(ref.revision, 10), "path": ref.path})
	result := s.requestRaw("HEAD", "/api/v1/drafts/"+url.PathEscape(ref.draftID)+"/file", query, nil, stream.auth, true)
	defer result.close()
	if result.werr != nil {
		return result.werr
	}
	if result.status != http.StatusOK {
		_, e := typedResult(result.status, result.body)
		if e == nil {
			e = uncertain(result.status)
		}
		return e
	}
	if ref.etag != "" && result.header.Get("ETag") != ref.etag {
		return &wireError{Status: 412, Code: "PRECONDITION_FAILED"}
	}
	return nil
}

// The existing nil-by-default observer is the only destination for these
// factual callback receipts. Paths, tokens and transferred bytes are omitted.
func (s *ReaderService) observePicker(event, mode string, canceled bool, err error) {
	result := "selected"
	if err != nil {
		result = "failed"
	} else if canceled {
		result = "canceled"
	}
	s.receipt(event, map[string]any{"mode": mode, "callback_result": result})
}

func (s *ReaderService) observeTransfer(event string, row map[string]any, data []byte, relativePath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.diagnostics == nil {
		return
	}
	sum := sha256.Sum256(data)
	row["bytes_sha256"], row["byte_size"] = hex.EncodeToString(sum[:]), len(data)
	if relativePath != "" {
		identity := sha256.Sum256([]byte(relativePath))
		row["path_sha256"] = hex.EncodeToString(identity[:])
	}
	s.receiptLocked(event, row)
}
