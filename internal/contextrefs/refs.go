// Package contextrefs validates opaque Aquarium correlation identifiers.
package contextrefs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	Field    = "context_refs"
	Env      = "AQUARIUM_CONTEXT"
	Header   = "Aquarium-Context"
	MaxBytes = 4096
	MaxRefs  = 16
)

var ErrInvalid = errors.New("invalid context refs")
var pattern = regexp.MustCompile(`^aq:[a-z][a-z0-9]{0,31}:[a-z][a-z0-9-]{0,31}:[A-Za-z0-9][A-Za-z0-9._-]{0,186}$`)

type Refs []string

func Valid(ref string) bool { return len(ref) <= 256 && pattern.MatchString(ref) }

func (refs Refs) Validate() error {
	if len(refs) > MaxRefs {
		return ErrInvalid
	}
	for _, ref := range refs {
		if !Valid(ref) {
			return ErrInvalid
		}
	}
	return nil
}

func (refs *Refs) UnmarshalJSON(raw []byte) error {
	var values []string
	if !utf8.Valid(raw) || json.Unmarshal(raw, &values) != nil || values == nil {
		return ErrInvalid
	}
	if err := Refs(values).Validate(); err != nil {
		return err
	}
	*refs = values
	return nil
}

func (refs Refs) Array() Refs {
	if refs == nil {
		return Refs{}
	}
	return refs
}

// Scan reads a persisted array, preserving its order.
func (refs *Refs) Scan(value any) error {
	switch v := value.(type) {
	case string:
		return refs.UnmarshalJSON([]byte(v))
	case []byte:
		return refs.UnmarshalJSON(v)
	default:
		return ErrInvalid
	}
}

func ParseHeader(values []string) (Refs, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if len(values) != 1 || len(values[0]) > MaxBytes {
		return nil, ErrInvalid
	}
	refs := Refs(strings.Split(values[0], ","))
	for i := 1; i < len(refs); i++ {
		refs[i] = strings.TrimPrefix(refs[i], " ")
	}
	return refs, refs.Validate()
}

type headerKey struct{}

func WithHeader(ctx context.Context, refs Refs) context.Context {
	return context.WithValue(ctx, headerKey{}, refs)
}

// ForAdmission merges the independently bounded body and socket carriers.
func ForAdmission(ctx context.Context, body Refs) (Refs, error) {
	if err := body.Validate(); err != nil {
		return nil, err
	}
	header, _ := ctx.Value(headerKey{}).(Refs)
	if len(body)+len(header) > MaxRefs {
		return nil, ErrInvalid
	}
	refs, _ := appendUnique(nil, body, false)
	refs, dropped := appendUnique(refs, header, false)
	if dropped {
		return nil, ErrInvalid
	}
	return refs, nil
}

func appendUnique(refs Refs, values Refs, dropInvalid bool) (Refs, bool) {
	dropped := false
	for _, ref := range values {
		if slices.Contains(refs, ref) {
			continue
		}
		if len(refs) == MaxRefs || dropInvalid && !Valid(ref) {
			dropped = true
			continue
		}
		refs = append(refs, ref)
	}
	return refs, dropped
}

// Ambient adds best-effort CLI attribution and reports any discarded input.
func Ambient(explicit Refs, raw string, present bool) (Refs, bool) {
	refs, _ := appendUnique(nil, explicit, false)
	if !present {
		return refs, false
	}
	var fields map[string]json.RawMessage
	var version int
	var ambient []json.RawMessage
	if len(raw) > MaxBytes || !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &fields) != nil ||
		json.Unmarshal(fields["v"], &version) != nil || version != 1 ||
		json.Unmarshal(fields["refs"], &ambient) != nil || ambient == nil {
		return refs, true
	}
	values := make(Refs, len(ambient))
	for i, value := range ambient {
		_ = json.Unmarshal(value, &values[i])
	}
	return appendUnique(refs, values, true)
}

// SplitObject extracts the one exact context_refs member. The remaining raw
// values preserve lexical number and string contents for existing decoders.
func SplitObject(raw []byte) (map[string]json.RawMessage, Refs, bool, error) {
	if !utf8.Valid(raw) {
		return nil, nil, false, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return nil, nil, false, ErrInvalid
	}
	fields := map[string]json.RawMessage{}
	var refs Refs
	var present bool
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return nil, nil, false, ErrInvalid
		}
		key := token.(string)
		if _, exists := fields[key]; exists || strings.EqualFold(key, Field) && (key != Field || present) {
			return nil, nil, false, ErrInvalid
		}
		if key == Field {
			if d.Decode(&refs) != nil {
				return nil, nil, false, ErrInvalid
			}
			present = true
			continue
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil, nil, false, ErrInvalid
		}
		fields[key] = value
	}
	if _, err := d.Token(); err != nil || d.Decode(new(any)) != io.EOF {
		return nil, nil, false, ErrInvalid
	}
	return fields, refs, present, nil
}

func WithoutEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if key != Env {
			out = append(out, entry)
		}
	}
	return out
}
