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
