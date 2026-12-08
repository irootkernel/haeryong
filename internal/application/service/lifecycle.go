package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// Storage is the readiness seam for TASK-002-02 migrations and recovery. Prepare
// runs under the writer lock, before endpoint publication. Its closer runs after
// listener shutdown and before writer release, including failed startup.
type Storage interface {
	Prepare(context.Context, Profile) (StorageState, func() error, error)
}

type StorageState struct {
	Ready bool   `json:"ready"`
	State string `json:"state"`
}

type Identity struct {
	LibraryID    string       `json:"library_id"`
	ProfileID    string       `json:"profile_id"`
	InstanceID   string       `json:"instance_id"`
	API          string       `json:"api"`
	Endpoint     string       `json:"endpoint"`
	ControlReady bool         `json:"control_ready"`
	Storage      StorageState `json:"storage"`
}

// discoveryProcess belongs to the exact instance in endpoint.json. It stays
// separate so earlier strict readers keep the original discovery wire shape.
type discoveryProcess struct {
	InstanceID string `json:"instance_id"`
	ProcessID  int    `json:"process_id"`
}

var ErrDiscoveryProcessMismatch = errors.New("protected discovery does not match the managed process")

const discoveryFile = "endpoint.json"
const discoveryProcessFile = "endpoint-process.json"

// Endpoint owns the configured listener. Start must bind exactly the requested
// port and serve only local control when Storage.Ready is false.
type Endpoint interface {
	Start(context.Context, Profile, Identity, int, func()) (Identity, error)
	Close(context.Context) error
	Done() <-chan error
}

type Runner struct {
	Selection Selection
	Port      int
	Storage   Storage
	Endpoint  Endpoint
	// ValidateProfile checks process-specific ownership under the writer lock,
	// before storage preparation or endpoint publication.
	ValidateProfile func(context.Context, Profile) error
	ProfileFault    func(string) error
	Work            func(context.Context) error
	ListenerPort    func(context.Context) (int, error)
	// CloseDependents drains auxiliary listeners while storage and the writer
	// are still owned, after the management endpoint has stopped accepting work.
	CloseDependents func() error
}

func (r Runner) Run(ctx context.Context, onReady func(Identity)) (result error) {
	if r.Port < 1024 || r.Port > 65535 {
		return errors.New("listener port must be between 1024 and 65535")
	}
	writer, err := OpenWriter(r.Selection)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, writer.Close()) }()
	fsys := fsOrDefault(r.Selection.FS)
	selectedPath, err := r.Selection.path()
	if err != nil {
		return err
	}
	if err := fsys.CheckPrivateDir(selectedPath); err != nil {
		return err
	}
	if r.ValidateProfile != nil {
		if err := r.ValidateProfile(ctx, writer.Profile); err != nil {
			return err
		}
	}
	if err := writer.CheckRecoverySwitch(); err != nil {
		return err
	}
	if r.Storage == nil || r.Endpoint == nil {
		return errors.New("storage and endpoint required")
	}
	if err := writer.PrepareStorageBootstrap(r.ProfileFault); err != nil {
		return err
	}
	storage, closeStorage, err := r.Storage.Prepare(ctx, writer.Profile)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, closeStorage()) }()
	if r.CloseDependents != nil {
		defer func() { result = errors.Join(result, r.CloseDependents()) }()
	}
	if storage.Ready {
		if err := writer.MarkStorageReady(r.ProfileFault); err != nil {
			return err
		}
	}
	if r.ListenerPort != nil {
		r.Port, err = r.ListenerPort(ctx)
		if err != nil {
			return err
		}
		if r.Port < 1024 || r.Port > 65535 {
			return errors.New("configured listener port must be between 1024 and 65535")
		}
	}
	instance, err := NewID()
	if err != nil {
		return err
	}
	controlCtx, stop := context.WithCancel(ctx)
	defer stop()
	id := Identity{LibraryID: writer.Profile.LibraryID, ProfileID: writer.Profile.ProfileID, InstanceID: instance, API: APIVersion, Storage: storage}
	id, err = r.Endpoint.Start(controlCtx, writer.Profile, id, r.Port, stop)
	if err != nil {
		return err
	}
	var workDone <-chan error
	if r.Work != nil {
		workCtx, stopWork := context.WithCancel(controlCtx)
		done := make(chan error, 1)
		workDone = done
		go func() { done <- r.Work(workCtx); close(done) }()
		defer func() { stopWork(); result = errors.Join(result, <-done) }()
	}
	// The adapter's shutdown is bounded; it owns any graceful-drain timeout.
	defer func() { result = errors.Join(result, r.Endpoint.Close(context.Background())) }()
	runtimeDir := filepath.Join(writer.Profile.DataDir, "runtime")
	if err := writeJSONFS(fsys, runtimeDir, discoveryProcessFile, discoveryProcess{id.InstanceID, os.Getpid()}); err != nil {
		return err
	}
	defer func() {
		for _, name := range []string{discoveryFile, discoveryProcessFile} {
			if err := fsys.Remove(filepath.Join(runtimeDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				result = errors.Join(result, err)
			}
		}
		result = errors.Join(result, fsys.SyncDir(runtimeDir))
	}()
	if err := writeJSONFS(fsys, runtimeDir, discoveryFile, id); err != nil {
		return err
	}
	onReady(id)
	select {
	case <-controlCtx.Done():
		return nil
	case err := <-workDone:
		workDone = nil
		return err
	case err := <-r.Endpoint.Done():
		return err
	}
}

func ReadDiscovery(p Profile) (Identity, error) {
	var id Identity
	if err := readJSONFS(fsOrDefault(p.fs), filepath.Join(p.DataDir, "runtime", discoveryFile), &id); err != nil {
		return Identity{}, err
	}
	if id.LibraryID != p.LibraryID || id.ProfileID != p.ProfileID || id.API != APIVersion || !validID(id.InstanceID) || !id.ControlReady {
		return Identity{}, errors.New("discovery library/profile/API identity mismatch")
	}
	return id, nil
}

// ReadDiscoveryForProcess lets an OS service manager bind the protected
// instance to its exact process. Legacy discovery remains usable by ordinary
// local clients, which authorize the selected profile rather than an OS job.
func ReadDiscoveryForProcess(p Profile, pid int) (Identity, error) {
	id, err := ReadDiscovery(p)
	if err != nil {
		return Identity{}, err
	}
	var process discoveryProcess
	if err := readJSONFS(fsOrDefault(p.fs), filepath.Join(p.DataDir, "runtime", discoveryProcessFile), &process); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Identity{}, ErrDiscoveryProcessMismatch
		}
		return Identity{}, err
	}
	if pid <= 0 || process.ProcessID != pid || process.InstanceID != id.InstanceID {
		return Identity{}, ErrDiscoveryProcessMismatch
	}
	return id, nil
}
