package manager

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

const maxCredentialFileBytes = 4096

// WriteCredentialFile writes cf to path as a new current-user 0600 regular file
// without following symlinks. It refuses to overwrite an existing path.
func WriteCredentialFile(path string, cf domain.ManagerCredentialFile) error {
	if path == "" || !filepath.IsAbs(path) {
		return fmt.Errorf("%w: credential output path must be absolute", domain.ErrInvalidTarget)
	}
	raw, err := json.Marshal(cf)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if len(raw) > maxCredentialFileBytes {
		return domain.ErrInvalidTarget
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		_ = os.Remove(path)
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("%w: credential file must be a 0600 regular file", domain.ErrManagerAuth)
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// ReadCredentialFile reads and strictly validates a private 0600 non-symlink
// regular credential file. Errors never include token bytes.
func ReadCredentialFile(path string) (domain.ManagerCredentialFile, error) {
	var zero domain.ManagerCredentialFile
	if path == "" {
		return zero, domain.ErrManagerAuth
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return zero, domain.ErrManagerAuth
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return zero, domain.ErrManagerAuth
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
		return zero, fmt.Errorf("%w: credential file must be a private 0600 single-link regular file", domain.ErrManagerAuth)
	}
	if info.Size() <= 0 || info.Size() > maxCredentialFileBytes {
		return zero, domain.ErrManagerAuth
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCredentialFileBytes+1))
	if err != nil || len(data) > maxCredentialFileBytes {
		return zero, domain.ErrManagerAuth
	}
	var cf domain.ManagerCredentialFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cf); err != nil {
		return zero, domain.ErrManagerAuth
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return zero, domain.ErrManagerAuth
	}
	if cf.Version != domain.ManagerCredentialVersion ||
		cf.CredentialID == "" ||
		!domain.ValidManagerAttemptID(cf.AttemptID) ||
		!domain.ValidProviderID(cf.ProviderID) ||
		len(cf.Token) < 32 ||
		cf.ExpiresAt == "" {
		return zero, domain.ErrManagerAuth
	}
	if _, err := time.Parse(time.RFC3339Nano, cf.ExpiresAt); err != nil {
		return zero, domain.ErrManagerAuth
	}
	return cf, nil
}

// IssueCredential creates one attempt-scoped manager credential in the store
// and writes its private 0600 credential file to outputPath.
func (s *Service) IssueCredential(ctx context.Context, attemptID, providerID string, ttl time.Duration, outputPath string) (domain.ManagerCredential, error) {
	var zero domain.ManagerCredential
	if !domain.ValidManagerAttemptID(attemptID) {
		return zero, fmt.Errorf("%w: invalid attempt_id", domain.ErrInvalidTarget)
	}
	if !domain.ValidProviderID(providerID) {
		return zero, fmt.Errorf("%w: invalid provider_id", domain.ErrInvalidTarget)
	}
	ttlSec := int64(ttl / time.Second)
	if ttlSec < domain.ManagerMinTTLSeconds || ttlSec > domain.ManagerMaxTTLSeconds || ttl <= 0 {
		return zero, fmt.Errorf("%w: ttl must be between %ds and %ds", domain.ErrInvalidTarget, domain.ManagerMinTTLSeconds, domain.ManagerMaxTTLSeconds)
	}
	// Resolve canonical disclosure provider ID when a registry is installed.
	if s.Providers != nil {
		resolved, ok := s.Providers.ResolveDisclosure(providerID)
		if ok {
			providerID = resolved
		}
	}
	credID, err := service.NewID()
	if err != nil {
		return zero, err
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return zero, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	now := s.nowTime()
	createdAt := now.UTC().Format(time.RFC3339Nano)
	expiresAt := now.Add(ttl).UTC().Format(time.RFC3339Nano)
	cred := domain.ManagerCredential{
		ID:         credID,
		AttemptID:  attemptID,
		ProviderID: providerID,
		TokenHash:  domain.HashManagerToken(token),
		CreatedAt:  createdAt,
		ExpiresAt:  expiresAt,
	}
	cf := domain.ManagerCredentialFile{
		Version:      domain.ManagerCredentialVersion,
		CredentialID: credID,
		AttemptID:    attemptID,
		ProviderID:   providerID,
		Token:        token,
		ExpiresAt:    expiresAt,
	}
	// Write the private file inside the transaction so a filesystem error rolls back DB state cleanly.
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateManagerCredential(cred); err != nil {
			return err
		}
		if err := WriteCredentialFile(outputPath, cf); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return zero, err
	}
	return cred, nil
}

// RevokeCredential marks the credential for attemptID as revoked.
func (s *Service) RevokeCredential(ctx context.Context, attemptID string) error {
	if !domain.ValidManagerAttemptID(attemptID) {
		return domain.ErrInvalidTarget
	}
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		return tx.RevokeManagerCredential(attemptID)
	})
}

// Authenticate validates the private credential file against the durable DB row
// and expectedAttemptID. It enforces non-revocation and expiry on every call.
func (s *Service) Authenticate(ctx context.Context, credPath, expectedAttemptID string) (domain.ManagerCredential, error) {
	var zero domain.ManagerCredential
	cf, err := ReadCredentialFile(credPath)
	if err != nil {
		return zero, err
	}
	if expectedAttemptID != "" && cf.AttemptID != expectedAttemptID {
		return zero, domain.ErrManagerMismatch
	}
	tokenHash := domain.HashManagerToken(cf.Token)
	var stored domain.ManagerCredential
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		stored, e = tx.ManagerCredentialByHash(tokenHash)
		return e
	})
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return zero, domain.ErrManagerAuth
		}
		return zero, err
	}
	if subtle.ConstantTimeCompare([]byte(stored.TokenHash), []byte(tokenHash)) != 1 {
		return zero, domain.ErrManagerAuth
	}
	if stored.ID != cf.CredentialID || stored.AttemptID != cf.AttemptID || stored.ProviderID != cf.ProviderID {
		return zero, domain.ErrManagerMismatch
	}
	if expectedAttemptID != "" && stored.AttemptID != expectedAttemptID {
		return zero, domain.ErrManagerMismatch
	}
	if stored.Revoked {
		return zero, domain.ErrManagerRevoked
	}
	expires, err := time.Parse(time.RFC3339Nano, stored.ExpiresAt)
	if err != nil || !s.nowTime().Before(expires) {
		return zero, domain.ErrManagerExpired
	}
	return stored, nil
}
