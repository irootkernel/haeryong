package clientstate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

// CommandIntent identifies the caller's pending command before local file reads
// or fresh default capture. Request bytes and resolved defaults remain in the
// operation journal; this index never replaces those original semantics.
type CommandIntent struct {
	QuestionSelectors  string `json:"question_selectors,omitempty"`
	AuthoringSelectors string `json:"authoring_selectors,omitempty"`
	CopyAction         string `json:"copy_action,omitempty"`
	Method             string `json:"method"`
	Target             string `json:"target"`
	SourcePath         string `json:"source_path,omitempty"`
	MetadataPath       string `json:"metadata_path,omitempty"`
	ProjectID          string `json:"explicit_project_id,omitempty"`
	SourceID           string `json:"explicit_source_id,omitempty"`
	ExpectedRevision   string `json:"explicit_expected_revision,omitempty"`
}

func commandKey(identity transfer.Identity, intent CommandIntent) (string, error) {
	if identity.LibraryID == "" || identity.PrincipalID == "" || intent.Method == "" || intent.Method != strings.ToUpper(intent.Method) || (!strings.HasPrefix(intent.Target, "/api/v1/") && intent.Target != "/local/v1/copy-requests" && intent.Target != "/local/v1/authoring" && intent.Target != "/local/v1/workflow-grants" && !(strings.HasPrefix(intent.Target, "/local/v1/workflow-grants/") && strings.HasSuffix(intent.Target, "/revoke"))) || strings.ContainsAny(intent.Target, "\r\n") {
		return "", fmt.Errorf("invalid pending command binding")
	}
	if intent.CopyAction != "" {
		if intent.Target != "/local/v1/copy-requests" || intent.Method != "POST" {
			return "", fmt.Errorf("invalid copy command binding")
		}
		switch intent.CopyAction {
		case "backup.create", "backup.resume", "backup.abandon", "export.plan", "export.create":
		default:
			return "", fmt.Errorf("invalid copy command action")
		}
	}
	if intent.SourcePath != "" {
		var e error
		intent.SourcePath, e = filepath.Abs(intent.SourcePath)
		if e != nil {
			return "", e
		}
	}
	b, e := json.Marshal([]any{"command-v1", identity.LibraryID, identity.PrincipalID, intent})
	if e != nil {
		return "", e
	}
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:]), nil
}

func (s *Store) UseCommandPending(ctx context.Context, identity transfer.Identity, intent CommandIntent, candidate string) (string, error) {
	if !validID(candidate) {
		return "", fmt.Errorf("invalid pending operation identity")
	}
	key, e := commandKey(identity, intent)
	if e != nil {
		return "", e
	}
	release, e := s.Lock(ctx, pendingLockID(key))
	if e != nil {
		return "", e
	}
	defer release()
	saved, e := s.commandPending(key)
	if e == nil {
		return saved, nil
	}
	if !errors.Is(e, domain.ErrNotFound) {
		return "", e
	}
	if e = s.write(filepath.Join("pending", key+".json"), map[string]string{"operation_id": candidate}); e != nil {
		return "", e
	}
	return candidate, nil
}

// CommandPending reads the durable command index without acquiring a write lock.
func (s *Store) CommandPending(identity transfer.Identity, intent CommandIntent) (string, error) {
	key, err := commandKey(identity, intent)
	if err != nil {
		return "", err
	}
	return s.commandPending(key)
}

func (s *Store) commandPending(key string) (string, error) {
	var saved struct {
		ID string `json:"operation_id"`
	}
	if err := s.read(filepath.Join("pending", key+".json"), &saved); err != nil {
		return "", err
	}
	if !validID(saved.ID) {
		return "", fmt.Errorf("invalid pending operation identity")
	}
	return saved.ID, nil
}

// FinishCommandPending removes only the acknowledged command's own index.
// The durable operation journal and original response remain available.
func (s *Store) FinishCommandPending(ctx context.Context, identity transfer.Identity, intent CommandIntent, operation string) error {
	key, e := commandKey(identity, intent)
	if e != nil {
		return e
	}
	release, e := s.Lock(ctx, pendingLockID(key))
	if e != nil {
		return e
	}
	defer release()
	var saved struct {
		ID string `json:"operation_id"`
	}
	name := filepath.Join("pending", key+".json")
	if e = s.read(name, &saved); errors.Is(e, domain.ErrNotFound) {
		return nil
	}
	if e != nil {
		return e
	}
	if saved.ID != operation {
		return transfer.ErrIntent
	}
	if e = s.fsys().Remove(filepath.Join(s.Root, name)); e != nil {
		return e
	}
	return s.fsys().SyncDir(filepath.Join(s.Root, "pending"))
}
