package storage

import "haeryong.local/haeryong/internal/domain"

// ManagerTx provides durable storage operations for attempt-scoped manager
// tool server credentials, tool call audit records, and reference-only scoped notes.
type ManagerTx interface {
	CreateManagerCredential(domain.ManagerCredential) error
	ManagerCredentialByAttempt(attemptID string) (domain.ManagerCredential, error)
	ManagerCredentialByHash(tokenHash string) (domain.ManagerCredential, error)
	BindManagerCredentialScanJob(credentialID, scanJobID string) error
	RevokeManagerCredential(attemptID string) error
	AppendManagerToolCall(domain.ManagerToolCall) error
	ListManagerToolCalls(attemptID string, afterSeq int64, limit int) ([]domain.ManagerToolCall, error)
	CreateManagerNote(domain.ManagerNote) error
	ManagerNote(noteID string) (domain.ManagerNote, error)
	ListManagerNotes(filter domain.ManagerNoteFilter, afterCreatedAt, afterID string, limit int) ([]domain.ManagerNote, error)
	DeleteManagerNote(noteID, deletedAt string) error
	ListManagerProposals(filter domain.ManagerProposalFilter, afterCreatedAt, afterID string, limit int) ([]domain.Finding, error)
	ListFindingsByAttempt(attemptID string) ([]domain.Finding, error)
	CountActiveManagerJobs() (int, error)
}
