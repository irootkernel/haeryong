package v1

import (
	"io"
	"net/http"

	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

func (h *Handler) renderIngress(r *http.Request) (render.Ingress, error) {
	if appauth.IsCockpit(r.Context()) {
		scopes := r.Header.Values("Aquarium-Origin")
		origins := r.Header.Values("Aquarium-Shell-Origin")
		if appauth.CockpitPrincipalRef(r.Context()) == "" || len(scopes) != 1 || len(origins) != 1 {
			return render.Ingress{}, sec.ErrInvalid
		}
		// Recognize syntactically valid origins independently of scope so
		// a registered origin presented with the wrong scope gets 403.
		if scopes[0] != "remote" && scopes[0] != "local" {
			return render.Ingress{}, sec.ErrInvalid
		}
		raw := origins[0]
		if raw == "http://127.0.0.1" {
			raw += ":80"
		}
		origin, local := appconfig.CanonicalShellOrigin(raw, "local")
		if !local {
			var remote bool
			origin, remote = appconfig.CanonicalShellOrigin(raw, "remote")
			if !remote {
				return render.Ingress{}, sec.ErrInvalid
			}
		}
		return render.Ingress{Remote: scopes[0] == "remote", ParentOrigin: origin, ShellScope: scopes[0]}, nil
	}
	local, external := h.endpoints()
	if h.ingressRemote(r) {
		if len(r.Header.Values("Haeryong-Companion-Origin")) != 0 {
			return render.Ingress{}, domain.ErrDenied
		}
		return render.Ingress{Remote: true, ParentOrigin: external}, nil
	}
	companion := r.Header.Values("Haeryong-Companion-Origin")
	if len(companion) != 0 {
		if len(companion) != 1 || companion[0] != render.CompanionUIOrigin ||
			r.Header.Get("Origin") != "" ||
			r.Header.Get("Sec-Fetch-Site") != "" ||
			r.Header.Get("Sec-Fetch-Mode") != "" ||
			r.Header.Get("Sec-Fetch-Dest") != "" {
			return render.Ingress{}, domain.ErrDenied
		}
		return render.Ingress{ParentOrigin: local, CompanionLocal: true}, nil
	}
	return render.Ingress{ParentOrigin: local}, nil
}

func (h *Handler) endRenderPrincipal(w http.ResponseWriter, r *http.Request) {
	if !appauth.IsCockpit(r.Context()) {
		failure(w, r, domain.ErrDenied)
		return
	}
	if appauth.CockpitPrincipalRef(r.Context()) == "" || r.URL.RawQuery != "" {
		failure(w, r, sec.ErrInvalid)
		return
	}
	if r.Body != nil {
		if data, err := io.ReadAll(io.LimitReader(r.Body, 1)); err != nil || len(data) != 0 {
			failure(w, r, sec.ErrInvalid)
			return
		}
	}
	if h.Render != nil {
		if err := h.Render.EndPrincipal(r.Context()); err != nil {
			failure(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
