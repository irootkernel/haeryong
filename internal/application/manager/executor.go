package manager

import (
	"context"
	"errors"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

// ExecuteManagerAttempt runs one prepared manager session attempt and records
// durable SQLite attempt/result/transport state without dropping writes on
// context cancellation or swallowing ErrTransition on terminal paths.
func ExecuteManagerAttempt(eCtx context.Context, store app.Store, bytes work.ProviderBytes, drv work.ProviderDriver, att domain.ProviderAttempt, inv domain.ProviderInvocation) (SessionRunOutcome, error) {
	accounting := context.WithoutCancel(eCtx)
	if drv == nil {
		writeErr := store.Write(accounting, func(tx app.WriteTx) error {
			return tx.ObserveProviderAttempt(att.ID, "failed", "", "", "provider_unavailable")
		})
		return SessionRunOutcome{State: "failed", Reason: "provider_unavailable"}, writeErr
	}
	markDispatched := func() error {
		return store.Write(eCtx, func(tx app.WriteTx) error {
			return tx.DispatchProviderAttempt(att.ID)
		})
	}
	ack := func(p work.ProviderProgress) error {
		return store.Write(accounting, func(tx app.WriteTx) error {
			return tx.ObserveProviderAttempt(att.ID, "running", p.RequestID, p.SessionID, "")
		})
	}
	out, err := drv.Execute(eCtx, att, nil, markDispatched, ack)
	res := SessionRunOutcome{
		State:     out.State,
		Reason:    out.Reason,
		RequestID: out.RequestID,
		SessionID: out.SessionID,
	}

	// Commit complete output via SaveProviderResult BEFORE AfterSave so a
	// failed Put never purges remote session output.
	saved := false
	if out.State == "result_saved" && out.Body != nil {
		if out.RequestID != "" || out.SessionID != "" {
			if idErr := store.Write(accounting, func(tx app.WriteTx) error {
				cur, curErr := tx.ProviderAttempt(att.ID)
				if curErr != nil {
					return curErr
				}
				if (cur.State == "dispatching" || cur.State == "running") &&
					((out.RequestID != "" && cur.RequestID == "") || (out.SessionID != "" && cur.SessionID == "")) {
					return tx.ObserveProviderAttempt(att.ID, "running", out.RequestID, out.SessionID, "")
				}
				return nil
			}); idErr != nil {
				err = errors.Join(err, idErr)
			}
		}
		_, putErr := bytes.Put(accounting, out.Body, func(tx app.WriteTx, o domain.Object) error {
			return tx.SaveProviderResult(att.ID, o)
		})
		_ = out.Body.Close()
		if putErr == nil {
			saved = true
		} else {
			out.State = "outcome_unknown"
			out.Reason = "result_retrieval_pending"
			err = errors.Join(err, putErr)
		}
	} else if out.Body != nil {
		_ = out.Body.Close()
	}

	if !saved {
		finalState := out.State
		switch finalState {
		case "failed", "cancelled", "outcome_unknown":
		default:
			finalState = "outcome_unknown"
		}
		finalReason := out.Reason
		if finalReason == "" && finalState == "failed" {
			finalReason = "provider_failed"
		} else if finalReason == "" && finalState == "outcome_unknown" {
			finalReason = "transport_unknown"
		}
		out.State = finalState
		out.Reason = finalReason
		obsWriteErr := store.Write(accounting, func(tx app.WriteTx) error {
			cur, curErr := tx.ProviderAttempt(att.ID)
			if curErr != nil {
				return curErr
			}
			if cur.State == "result_saved" {
				saved = true
				return nil
			}
			if cur.State == "failed" || cur.State == "cancelled" {
				return nil
			}
			obsState, obsReason, reqID, sessID := finalState, finalReason, out.RequestID, out.SessionID
			// SQLite rejects non-empty request/session IDs on prepared rows;
			// Dolgorae's session ID is still recorded in provider_transport.
			if cur.State == "prepared" {
				reqID, sessID = "", ""
				if obsState != "failed" && obsState != "cancelled" {
					obsState = "failed"
					obsReason = "provider_failed"
				}
				if obsState == "cancelled" && obsReason == "cancel_confirmed" {
					obsReason = "cancel_before_dispatch"
				}
				if obsState == "failed" && obsReason == "result_unavailable" {
					obsReason = "provider_failed"
				}
			}
			obsErr := tx.ObserveProviderAttempt(att.ID, obsState, reqID, sessID, obsReason)
			if errors.Is(obsErr, domain.ErrConflict) && cur.State == obsState {
				return nil
			}
			return obsErr
		})
		if obsWriteErr != nil {
			err = errors.Join(err, obsWriteErr)
		}
	}

	if saved && out.AfterSave != nil {
		tr, afterErr := out.AfterSave(accounting)
		if afterErr != nil {
			err = errors.Join(err, afterErr)
		}
		if tr != nil {
			out.Transport = tr
		}
	}

	if out.Transport != nil {
		trWriteErr := store.Write(accounting, func(tx app.WriteTx) error {
			trErr := tx.RecordProviderTransport(att.ID, *out.Transport)
			if errors.Is(trErr, domain.ErrConflict) {
				return nil
			}
			return trErr
		})
		if trWriteErr != nil {
			err = errors.Join(err, trWriteErr)
		}
	}

	if saved {
		res.State = "result_saved"
		res.Reason = ""
	} else {
		res.State = out.State
		res.Reason = out.Reason
	}
	if out.Transport != nil && out.Transport.Dolgorae != nil {
		res.EndedWithoutOutput = out.Transport.Dolgorae.DenialNoOutput
		res.WebSearchRecorded = (out.Transport.Dolgorae.WebSearchActivity != nil && out.Transport.Dolgorae.WebSearchActivity.Used) || (inv.Session != nil && inv.Session.WebSearch)
	}
	res.HasFinalOutput = saved && !res.EndedWithoutOutput
	return res, err
}
