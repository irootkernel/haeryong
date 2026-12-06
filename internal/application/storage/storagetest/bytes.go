package storagetest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"

	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// NewUUID generates a lowercase RFC 4122 version-4 UUID string for tests.
func NewUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("storagetest: uuid rand failed: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// MemoryBytes is a race-safe in-memory content object store satisfying every
// application Bytes/CaptureBytes/ProviderBytes port with verified SHA-256 reads,
// transient read-pin acquisition/release, and deterministic fault/corruption hooks.
type MemoryBytes struct {
	mu         sync.RWMutex
	objects    map[string][]byte
	writeFault func() error
	readFault  func() error
	store      storage.Store
}

// NewMemoryBytes constructs an isolated MemoryBytes attached to store for
// transactional Put and pin-guarded Read calls.
func NewMemoryBytes(store storage.Store) *MemoryBytes {
	return &MemoryBytes{
		objects: map[string][]byte{},
		store:   store,
	}
}

// SetStore attaches or updates the backing store used by Put and Read.
func (m *MemoryBytes) SetStore(store storage.Store) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = store
}

// SetWriteFault installs or clears a fault hook invoked at the start of Put.
func (m *MemoryBytes) SetWriteFault(fn func() error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writeFault = fn
}

// SetReadFault installs or clears a fault hook invoked inside Read after pin acquisition.
func (m *MemoryBytes) SetReadFault(fn func() error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.readFault = fn
}

// SeedObject stores immutable bytes directly in MemoryBytes without opening a tx.
func (m *MemoryBytes) SeedObject(data []byte) domain.Object {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	copied := append([]byte(nil), data...)
	m.mu.Lock()
	if m.objects == nil {
		m.objects = map[string][]byte{}
	}
	m.objects[hash] = copied
	m.mu.Unlock()
	return domain.Object{Hash: hash, Size: int64(len(copied)), State: "ready"}
}

// CorruptObject replaces the stored bytes for hash to simulate on-disk corruption.
func (m *MemoryBytes) CorruptObject(hash string, bad []byte) {
	copied := append([]byte(nil), bad...)
	m.mu.Lock()
	if m.objects == nil {
		m.objects = map[string][]byte{}
	}
	m.objects[hash] = copied
	m.mu.Unlock()
}

// DeleteObject removes raw bytes for hash (used during GC collection).
func (m *MemoryBytes) DeleteObject(hash string) {
	m.mu.Lock()
	delete(m.objects, hash)
	m.mu.Unlock()
}

// RawBytes returns a detached copy of stored bytes for hash.
func (m *MemoryBytes) RawBytes(hash string) ([]byte, bool) {
	m.mu.RLock()
	data, ok := m.objects[hash]
	if !ok {
		m.mu.RUnlock()
		return nil, false
	}
	copied := append([]byte(nil), data...)
	m.mu.RUnlock()
	return copied, true
}

// Put streams input, hashes it, checks for write faults, and coordinates with
// store.Write + PutDurableObject + commit callback.
func (m *MemoryBytes) Put(ctx context.Context, input io.Reader, commit func(storage.WriteTx, domain.Object) error) (domain.Object, error) {
	if err := ctx.Err(); err != nil {
		return domain.Object{}, err
	}
	m.mu.RLock()
	wf := m.writeFault
	st := m.store
	m.mu.RUnlock()
	if wf != nil {
		if err := wf(); err != nil {
			return domain.Object{}, err
		}
	}
	data, err := io.ReadAll(input)
	if err != nil {
		return domain.Object{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.Object{}, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	obj := domain.Object{Hash: hash, Size: int64(len(data)), State: "ready"}
	if st == nil {
		m.mu.Lock()
		if m.objects == nil {
			m.objects = map[string][]byte{}
		}
		m.objects[hash] = data
		m.mu.Unlock()
		return obj, nil
	}
	err = st.Write(ctx, func(tx storage.WriteTx) error {
		old, e := tx.Object(hash)
		if e != nil && !errors.Is(e, domain.ErrNotFound) {
			return e
		}
		if e == nil && old.State == "deleting" {
			return domain.ErrDeleting
		}
		m.mu.Lock()
		if m.objects == nil {
			m.objects = map[string][]byte{}
		}
		m.objects[hash] = append([]byte(nil), data...)
		m.mu.Unlock()
		if e := tx.PutDurableObject(obj); e != nil {
			return e
		}
		if commit != nil {
			return commit(tx, obj)
		}
		return nil
	})
	if err != nil {
		return domain.Object{}, err
	}
	return obj, nil
}

// Read acquires a unique transient read pin, verifies exact object size and
// SHA-256 digest before invoking consume, and always releases the pin.
func (m *MemoryBytes) Read(ctx context.Context, object domain.Object, pin domain.Pin, consume func(io.ReadSeeker) error) (result error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.RLock()
	rf := m.readFault
	st := m.store
	m.mu.RUnlock()
	if st != nil {
		pin.ID = NewUUID()
		pin.Hash = object.Hash
		if err := st.Write(ctx, func(tx storage.WriteTx) error { return tx.AcquirePin(pin) }); err != nil {
			return err
		}
		defer func() {
			result = errors.Join(result, st.Write(context.Background(), func(tx storage.WriteTx) error { return tx.ReleasePin(pin.ID) }))
		}()
	}
	if rf != nil {
		if err := rf(); err != nil {
			return err
		}
	}
	data, ok := m.RawBytes(object.Hash)
	if !ok {
		return domain.ErrContentIntegrity
	}
	if int64(len(data)) != object.Size {
		return domain.ErrContentIntegrity
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != object.Hash {
		return domain.ErrContentIntegrity
	}
	// Hide bytes.Reader's io.WriterTo so io.Copy streams in 32 KiB chunks like
	// a real file rather than flushing an entire payload in a single Write call.
	return consume(struct{ io.ReadSeeker }{bytes.NewReader(data)})
}
