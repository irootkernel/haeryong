package configuration

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	originHostnameRE = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
	numericLabelRE   = regexp.MustCompile(`^(?:[0-9]+|0[xX][0-9a-fA-F]*)$`)
)

func validOriginHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, r := range host {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	if ip := net.ParseIP(host); ip != nil {
		return true
	}
	if !originHostnameRE.MatchString(host) {
		return false
	}
	last := host
	if idx := strings.LastIndexByte(host, '.'); idx >= 0 {
		last = host[idx+1:]
	}
	return !numericLabelRE.MatchString(last)
}

func canonicalHost(host string) string {
	lower := strings.ToLower(host)
	if ip := net.ParseIP(lower); ip != nil {
		return ip.String()
	}
	return lower
}

func hasControlOrWhitespace(text string) bool {
	for _, r := range text {
		if r <= 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// RendererMapping describes configuration intent, not an allocated origin or
// reachable listener. Callers supply a configuration accepted by Validate.
type RendererMapping struct {
	VersionID string `json:"version_id"`
	Origin    string `json:"origin"`
	Upstream  string `json:"upstream"`
}

func RendererMappings(value map[string]any) []RendererMapping {
	network, _ := value["network"].(map[string]any)
	configured, _ := network["renderer_mappings"].([]any)
	mappings := make([]RendererMapping, 0, len(configured))
	for _, item := range configured {
		entry := item.(map[string]any)
		mappings = append(mappings, RendererMapping{
			VersionID: entry["version_id"].(string),
			Origin:    entry["origin"].(string),
			Upstream:  entry["upstream"].(string),
		})
	}
	return mappings
}

// originAuthority compares the wire Host, including implicit default ports.
// Scheme does not distinguish two requests with the same Host header.
func originAuthority(origin *url.URL) string {
	port := origin.Port()
	if port == "" {
		if origin.Scheme == "https" {
			port = "443"
		} else if origin.Scheme == "http" {
			port = "80"
		}
	}
	if number, e := strconv.Atoi(port); e == nil {
		port = strconv.Itoa(number)
	}
	return net.JoinHostPort(canonicalHost(origin.Hostname()), port)
}

// EffectiveOriginPort returns the explicit or scheme-default TCP port of a
// validated HTTP/HTTPS origin.
func EffectiveOriginPort(raw string) (int, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return 0, false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return 0, false
		}
		return n, true
	}
	if u.Scheme == "https" {
		return 443, true
	}
	return 80, true
}

// CanonicalOrigin normalizes a valid HTTP or HTTPS origin to its browser URL
// origin (lowercased host, canonical IPv6 compression, default port omitted,
// numeric port without leading zeros), its corresponding browser wire Host, and
// its scheme-independent host:port authority.
func CanonicalOrigin(raw string) (string, string, string, bool) {
	if raw == "" || hasControlOrWhitespace(raw) || strings.ContainsAny(raw, "*\\?#") {
		return "", "", "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Host == "" || strings.ContainsAny(u.Host, "/") || !validOriginHost(u.Hostname()) || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || raw != u.Scheme+"://"+u.Host {
		return "", "", "", false
	}
	host := canonicalHost(u.Hostname())
	defaultPort := 80
	if u.Scheme == "https" {
		defaultPort = 443
	}
	effectivePort := defaultPort
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", "", "", false
		}
		effectivePort = n
	}
	authority := net.JoinHostPort(host, strconv.Itoa(effectivePort))
	wireHost := authority
	if effectivePort == defaultPort {
		if strings.Contains(host, ":") {
			wireHost = "[" + host + "]"
		} else {
			wireHost = host
		}
	}
	return u.Scheme + "://" + wireHost, wireHost, authority, true
}

// PrivateRendererMappingReason describes the supported same-host HTTPS
// construction without opening storage or a socket. Empty means configured
// support only; actual ownership, bind and reachability checks remain at Open.
func PrivateRendererMappingReason(parent string, mapping RendererMapping, local string) string {
	const unavailable = "renderer_remote_ingress"
	management, e := url.Parse(parent)
	if e != nil || management.Scheme != "https" || management.Host == "" {
		return unavailable
	}
	renderer, e := url.Parse(mapping.Origin)
	if e != nil || renderer.Scheme != "https" || !strings.EqualFold(management.Hostname(), renderer.Hostname()) {
		return unavailable
	}
	upstream, e := url.Parse(mapping.Upstream)
	if e != nil || upstream.Scheme != "http" || upstream.Hostname() != "127.0.0.1" || upstream.Port() == "" {
		return unavailable
	}
	localManagement, e := url.Parse(local)
	if e != nil || localManagement.Host == "" {
		return unavailable
	}
	parentHost, rendererHost := originAuthority(management), originAuthority(renderer)
	localHost, upstreamHost := originAuthority(localManagement), originAuthority(upstream)
	if rendererHost == parentHost || rendererHost == localHost || rendererHost == upstreamHost || upstreamHost == parentHost || upstreamHost == localHost {
		return unavailable
	}
	return ""
}
