package scans

import (
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/security/session"
	"net/http"
	"net/url"
)

func maintenanceReadResource(v string) bool {
	return v == "maintenance-report" || v == "members" || v == "items"
}

func (h *handler) maintenanceRead(w http.ResponseWriter, r *http.Request, token, id, resource string) {
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		fail(w, r, session.ErrInvalid)
		return
	}
	for key, values := range q {
		if len(values) != 1 || values[0] == "" || resource == "maintenance-report" || (key != "cursor" && !(key == "impact" && resource == "members" && values[0] == "reviewed")) {
			fail(w, r, session.ErrInvalid)
			return
		}
	}
	var value any
	var etag string
	o := scan.MaintenancePageOptions{Cursor: q.Get("cursor"), Impact: q.Get("impact")}
	switch resource {
	case "maintenance-report":
		v, err := h.core.MaintenanceReport(r.Context(), token, id)
		value, etag, e = v, v.ETag, err
	case "members":
		v, err := h.core.JobMembers(r.Context(), token, id, o)
		value, etag, e = v, v.ETag, err
	case "items":
		v, err := h.core.JobItems(r.Context(), token, id, o)
		value, etag, e = v, v.ETag, err
	}
	if e != nil {
		fail(w, r, e)
		return
	}
	e = h.core.Auth.Guard(r.Context(), token, func() error {
		w.Header().Set("ETag", etag)
		if matchIfNoneMatch(r.Header.Values("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return nil
		}
		respond(w, r, http.StatusOK, value)
		return nil
	})
	if e != nil {
		fail(w, r, e)
	}
}
