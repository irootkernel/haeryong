package main

import (
	"context"
	"os"
	"path/filepath"

	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
)

// memoryRunnerStorage adapts storagetest.MemoryStore to service.Storage for
// in-process loopback Runner fixtures without SQLite or foundation storage.
type memoryRunnerStorage struct {
	store *storagetest.MemoryStore
}

func (m memoryRunnerStorage) Prepare(_ context.Context, p service.Profile) (service.StorageState, func() error, error) {
	if err := os.MkdirAll(filepath.Join(p.DataDir, "storage"), 0o700); err != nil {
		return service.StorageState{}, nil, err
	}
	m.store.BaseStore.Lock()
	m.store.Auth.Library.ID = p.LibraryID
	m.store.Auth.Library.ProfileID = p.ProfileID
	m.store.BaseStore.Unlock()
	return service.StorageState{Ready: true, State: "ready"}, func() error { return nil }, nil
}
