package storage

import "haeryong.local/haeryong/internal/domain"

// ManagerTx provides durable storage operations for attempt-scoped manager
// tool server credentials and tool call audit records.
type ManagerTx interface {
	CreateManagerCredential(domain.ManagerCredential) error
	ManagerCredentialByAttempt(attemptID string) (domain.ManagerCredential, error)
	ManagerCredentialByHash(tokenHash string) (domain.ManagerCredential, error)
	BindManagerCredentialScanJob(credentialID, scanJobID string) error
	RevokeManagerCredential(attemptID string) error
	AppendManagerToolCall(domain.ManagerToolCall) error
	ListManagerToolCalls(attemptID string, afterSeq int64, limit int) ([]domain.ManagerToolCall, error)
}
