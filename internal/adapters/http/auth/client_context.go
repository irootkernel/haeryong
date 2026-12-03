package auth

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

var clientPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}/[A-Za-z0-9][A-Za-z0-9.+-]{0,63}$`)
var actorViaPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
var principalRefPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}:[A-Za-z0-9_-]{16,128}$`)
var clientRequestPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
var contextRefPattern = regexp.MustCompile(`^aq:[a-z][a-z0-9]{0,31}:[a-z][a-z0-9-]{0,31}:[A-Za-z0-9][A-Za-z0-9._-]{0,186}$`)

func parseClientContext(headers http.Header) domain.CockpitRequestAudit {
	out := domain.CockpitRequestAudit{ContextSource: "local_host"}
	read := func(name string) string {
		values := headers.Values("Aquarium-" + name)
		if len(values) == 0 {
			return ""
		}
		out.ContextSource = "aquarium"
		if len(values) != 1 {
			return ""
		}
		for _, b := range []byte(values[0]) {
			if b < ' ' || b > '~' {
				return ""
			}
		}
		return values[0]
	}
	field := func(name string, valid func(string) bool) *string {
		if value := read(name); valid(value) {
			return &value
		}
		return nil
	}
	out.Client = field("Client", clientPattern.MatchString)
	out.Actor = field("Actor", func(s string) bool { return s == "user" })
	out.ActorVia = field("Actor-Via", actorViaPattern.MatchString)
	out.PrincipalRef = field("Principal-Ref", principalRefPattern.MatchString)
	out.ClientRequestID = field("Request-Id", clientRequestPattern.MatchString)
	out.DeclaredOrigin = field("Origin", func(s string) bool { return s == "local" || s == "remote" })
	out.AuthStrength = field("Auth-Strength", func(s string) bool { return s == "session" || s == "step-up" })
	out.StepUpAt = field("Step-Up-At", func(s string) bool {
		const format = "2006-01-02T15:04:05Z"
		at, err := time.Parse(format, s)
		return out.AuthStrength != nil && *out.AuthStrength == "step-up" && err == nil && at.Format(format) == s
	})
	if raw := read("Context"); raw != "" && len(raw) <= 4096 {
		refs := strings.Split(raw, ",")
		if len(refs) <= 16 {
			valid := true
			for i, ref := range refs {
				if i != 0 {
					ref = strings.TrimPrefix(ref, " ")
				}
				if len(ref) > 256 || !contextRefPattern.MatchString(ref) {
					valid = false
					break
				}
				refs[i] = ref
			}
			if valid {
				encoded, _ := json.Marshal(refs)
				value := string(encoded)
				out.ContextRefsJSON = &value
			}
		}
	}
	// I2 markers without a stored column still identify a client header set.
	read("Shell-Origin")
	read("Passive-Read")
	return out
}
