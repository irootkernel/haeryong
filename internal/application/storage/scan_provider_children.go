package storage

import "haeryong.local/haeryong/internal/domain"

// ScanProviderChildren reads only the existing admitted work owned by this run.
// Inspecting one scan unit must not materialize the library's entire job history
// (including every historical provider summary) under the single writer.
func ScanProviderChildren(tx WriteTx, scanID string) ([]domain.Job, error) {
	ids := map[string]bool{}
	maintenance, err := tx.MaintenanceIntentsByScan(scanID)
	if err != nil {
		return nil, err
	}
	for _, intent := range maintenance {
		ids[intent.JobID] = true
	}
	after := ""
	for {
		links, err := tx.GenerationLinks(scanID, after, 256)
		if err != nil {
			return nil, err
		}
		for _, link := range links {
			after = link.DraftID
			if link.AdmissionKind == "scan_policy" {
				ids[link.JobID] = true
			}
		}
		if len(links) < 256 {
			break
		}
	}
	out := []domain.Job{}
	for id := range ids {
		job, err := tx.Job(id)
		if err != nil {
			return nil, err
		}
		if job.ParentID != scanID || !domain.ProviderJob(job.Kind) {
			return nil, domain.ErrReconciliation
		}
		switch job.State {
		case "completed", "failed", "cancelled":
			continue
		}
		out = append(out, job)
	}
	return out, nil
}
