package readerfacade

import "encoding/json"

// Separate closed DTOs reject unsupported fields instead of accepting the union
// of report, member and item controls. No read can start generation or retry.
func (s *ReaderService) maintenanceReportOperation(operation string, payload json.RawMessage, auth authority) (any, *wireError) {
	var id string
	params := map[string]string{}
	resource := "maintenance-report"
	switch operation {
	case "jobMaintenanceReport":
		var in struct {
			JobID string `json:"job_id"`
		}
		if e := decodeGenerationPayload(payload, &in, "job_id"); e != nil {
			return nil, e
		}
		id = in.JobID
	case "jobMembersList":
		var in struct {
			JobID  string  `json:"job_id"`
			Cursor *string `json:"cursor"`
			Impact *string `json:"impact"`
		}
		if e := decodeGenerationPayload(payload, &in, "job_id"); e != nil {
			return nil, e
		}
		id = in.JobID
		resource = "members"
		if in.Cursor != nil {
			if *in.Cursor == "" {
				return nil, generationInvalid()
			}
			params["cursor"] = *in.Cursor
		}
		if in.Impact != nil {
			if *in.Impact != "reviewed" {
				return nil, generationInvalid()
			}
			params["impact"] = *in.Impact
		}
	case "jobItemsList":
		var in struct {
			JobID  string  `json:"job_id"`
			Cursor *string `json:"cursor"`
		}
		if e := decodeGenerationPayload(payload, &in, "job_id"); e != nil {
			return nil, e
		}
		id = in.JobID
		resource = "items"
		if in.Cursor != nil {
			if *in.Cursor == "" {
				return nil, generationInvalid()
			}
			params["cursor"] = *in.Cursor
		}
	default:
		return nil, generationInvalid()
	}
	if !generationID.MatchString(id) {
		return nil, generationInvalid()
	}
	return plain(s.request("GET", "/api/v1/jobs/"+id+"/"+resource, collection(params), nil, nil, auth))
}
