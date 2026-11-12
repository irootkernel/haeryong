package generation

import "encoding/json"

// Explicit new-document base identity survives private request journals even
// when a Go decoder has no access to the original presence marker.
func (r Request) MarshalJSON() ([]byte, error) {
	type wire Request
	raw, err := json.Marshal(wire(r))
	if err != nil {
		return nil, err
	}
	if !r.BasePresent && r.FindingID == "" {
		return raw, nil
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	fields["base_version_id"], err = json.Marshal(r.BaseVersionID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}
