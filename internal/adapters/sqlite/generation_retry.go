package sqlite

import (
	"encoding/json"
	"fmt"
	"haeryong.local/haeryong/internal/domain"
	"reflect"
)

// Only exact same-input predecessor attempts need the existing finite retry
// authorization. A linked draft ID alone never bypasses duplicate accounting.
func (t *writeTx) authorizeFindingRetry(g domain.GenerationIntent) error {
	if g.Link == nil || g.Link.AdmissionKind != "owner_retry" || g.Link.PredecessorDraftID == nil {
		return nil
	}
	prior, err := t.Draft(*g.Link.PredecessorDraftID)
	if err != nil {
		return err
	}
	j, err := t.Job(g.JobID)
	if err != nil {
		return err
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil {
		return domain.ErrInvalidTarget
	}
	attempts, err := t.ProviderAttempts(prior.JobID)
	if err != nil {
		return err
	}
	ids := []string{}
	for _, a := range attempts {
		if a.RequestSHA == scope.RequestSHA {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	if err = t.AuthorizeProviderRetry(g.JobID, ids); err != nil {
		return fmt.Errorf("finding retry accounting: %w", err)
	}
	return nil
}

func (t *writeTx) findingRetryTarget(job, prior string, a, b json.RawMessage) bool {
	link, err := t.GenerationLink(job)
	if err != nil || link.AdmissionKind != "owner_retry" || link.PredecessorDraftID == nil {
		return false
	}
	draft, err := t.Draft(*link.PredecessorDraftID)
	if err != nil || draft.JobID != prior {
		return false
	}
	var left, right map[string]any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	// The new durable operation owns a new K. Every semantic target field and
	// the independently checked request digest must still match.
	delete(left, "operation_id")
	delete(right, "operation_id")
	return reflect.DeepEqual(left, right)
}
