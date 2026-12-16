package v1

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"time"

	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

// DraftPreviewHandler shares the trusted host's endpoint classification and
// renderer. The imports router owns the closed draft route namespace.
func (h *Handler) DraftPreviewHandler(drafts *importer.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, err := bearer(r)
		if err != nil {
			failure(w, r, err)
			return
		}
		p := route(r)
		if len(p) < 3 || p[0] != "drafts" || !personalKeyPattern.MatchString(p[1]) {
			failure(w, r, domain.ErrNotFound)
			return
		}
		if _, err = drafts.Auth.Authenticate(r.Context(), token); err != nil {
			failure(w, r, err)
			return
		}
		if p[2] == "files" || p[2] == "file" {
			if len(p) != 3 || r.Method != "GET" && r.Method != "HEAD" {
				failure(w, r, domain.ErrNotFound)
				return
			}
			allowed := []string{"revision", "cursor"}
			if p[2] == "file" {
				allowed = []string{"revision", "path"}
			}
			values, err := parameters(r, allowed)
			if err != nil {
				failure(w, r, err)
				return
			}
			revision, err := strconv.ParseInt(values.Get("revision"), 10, 64)
			if err != nil || revision < 1 || strconv.FormatInt(revision, 10) != values.Get("revision") {
				failure(w, r, sec.ErrInvalid)
				return
			}
			if p[2] == "file" {
				h.draftFile(w, r, drafts, token, p[1], revision, values.Get("path"))
				return
			}
			out, err := drafts.DraftFiles(r.Context(), token, p[1], revision, values.Get("cursor"))
			if err != nil {
				failure(w, r, err)
				return
			}
			err = drafts.GuardDraftCandidate(r.Context(), token, p[1], revision)
			if err != nil {
				failure(w, r, err)
				return
			}
			w.Header().Set("ETag", out.ETag)
			if !matchIfMatch(r.Header.Get("If-Match"), out.ETag) {
				failure(w, r, domain.ErrPrecondition)
				return
			}
			if matchNone(r.Header.Get("If-None-Match"), out.ETag) {
				w.WriteHeader(304)
				return
			}
			respond(w, r, 200, out)
			return
		}
		if p[2] != "render-sessions" {
			failure(w, r, domain.ErrNotFound)
			return
		}
		if _, err := parameters(r, nil); err != nil {
			failure(w, r, err)
			return
		}
		ingress, err := h.renderIngress(r)
		if err != nil {
			failure(w, r, err)
			return
		}
		if appauth.IsCockpit(r.Context()) && ingress.Remote {
			failure(w, r, domain.ErrDenied)
			return
		}
		if h.Render == nil {
			failure(w, r, &render.Error{Reason: render.ReasonUnsupportedAccount})
			return
		}
		var response domain.Response
		switch {
		case len(p) == 3 && r.Method == "POST":
			key, err := personalOperationKey(r)
			if err != nil {
				failure(w, r, err)
				return
			}
			matches := r.Header.Values("If-Match")
			if len(matches) == 0 {
				failure(w, r, sec.ErrMissing)
				return
			}
			if len(matches) != 1 || !draftPreviewETag(matches[0]) {
				failure(w, r, sec.ErrInvalid)
				return
			}
			media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
				failure(w, r, sec.ErrInvalid)
				return
			}
			var input struct {
				Page string `json:"page_path"`
			}
			if err := draftPreviewJSON(r.Body, &input); err != nil {
				failure(w, r, err)
				return
			}
			core, err := h.Render.Get()
			if err != nil {
				failure(w, r, err)
				return
			}
			response, err = core.OpenDraftWithIngress(r.Context(), token, key, p[1], input.Page, matches[0], ingress)
			if err != nil {
				failure(w, r, err)
				return
			}
		case len(p) == 5 && p[4] == "renew" && r.Method == "POST", len(p) == 4 && r.Method == "DELETE":
			if err := emptyRenderControl(r.Body); err != nil {
				failure(w, r, err)
				return
			}
			core := h.Render.Peek()
			if len(p) == 5 && appauth.IsCockpit(r.Context()) {
				core, err = h.Render.Get()
				if err != nil {
					failure(w, r, err)
					return
				}
			}
			if core == nil {
				failure(w, r, &render.Error{Reason: render.ReasonUnknownSession})
				return
			}
			if len(p) == 4 {
				response, err = core.CloseDraftWithIngress(r.Context(), token, p[1], p[3], ingress)
			} else {
				response, err = core.RenewDraftWithIngress(r.Context(), token, p[1], p[3], ingress)
			}
			if err != nil {
				failure(w, r, err)
				return
			}
		default:
			failure(w, r, domain.ErrNotFound)
			return
		}
		for name, value := range response.Headers {
			w.Header().Set(name, value)
		}
		if response.Status == 204 {
			w.WriteHeader(204)
			return
		}
		respond(w, r, response.Status, json.RawMessage(response.Body))
	})
}

func (h *Handler) draftFile(w http.ResponseWriter, r *http.Request, drafts *importer.Service, token, id string, revision int64, name string) {
	started := false
	check := func() error { return drafts.GuardDraftCandidate(r.Context(), token, id, revision) }
	err := drafts.ReadDraftFile(r.Context(), token, id, revision, name, func(info importer.ResolvedDraftFile, handle io.ReadSeeker) error {
		if err := check(); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(info.Path)}))
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("ETag", info.ETag)
		raw, err := hex.DecodeString(info.Object.Hash)
		if err != nil {
			return err
		}
		w.Header().Set("Repr-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(raw)+":")
		if info.Object.Size == 0 && r.Header.Get("Range") != "" && (r.Header.Get("If-Range") == "" || r.Header.Get("If-Range") == info.ETag) && matchIfMatch(r.Header.Get("If-Match"), info.ETag) && !matchNone(r.Header.Get("If-None-Match"), info.ETag) {
			w.Header().Set("Content-Range", "bytes */0")
			failureCode(w, r, 416, "RANGE_NOT_SATISFIABLE", nil, false)
			started = true
			return nil
		}
		writer := &deliveryWriter{ResponseWriter: w, head: r.Method == "HEAD", check: check}
		http.ServeContent(writer, r, info.Path, time.Time{}, handle)
		started = writer.started
		if writer.err != nil {
			return writer.err
		}
		if writer.status >= 400 {
			code := "INVALID_REQUEST"
			if writer.status == 416 {
				code = "RANGE_NOT_SATISFIABLE"
			} else if writer.status == 412 {
				code = "PRECONDITION_FAILED"
			}
			w.Header().Del("Content-Length")
			failureCode(w, r, writer.status, code, nil, false)
			started = true
		}
		return nil
	})
	if err != nil && !started {
		failure(w, r, err)
	}
}

var candidateETagPattern = regexp.MustCompile(`^"draft-[0-9a-f]{64}"$`)

func draftPreviewETag(value string) bool { return candidateETagPattern.MatchString(value) }
func draftPreviewJSON(reader io.Reader, out any) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if decoder.Decode(out) != nil {
		return sec.ErrInvalid
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return sec.ErrInvalid
	}
	return nil
}
