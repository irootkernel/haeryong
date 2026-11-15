package domain

// ValidDocumentPurpose validates an explicitly supplied classification. Absence
// is unclassified; callers preserve it separately from supplied empty strings.
func ValidDocumentPurpose(purpose string) bool {
	switch purpose {
	case "plan", "result_report", "decision_request", "investigation", "explanation":
		return true
	}
	return false
}

// A discovery selector never becomes stored document metadata.
func ValidPurposeFilter(purpose string) bool {
	return purpose == "" || purpose == "unclassified" || ValidDocumentPurpose(purpose)
}

func MatchesPurposeFilter(filter, purpose string) bool {
	return filter == "" || filter == purpose || filter == "unclassified" && purpose == ""
}
