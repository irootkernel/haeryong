// Package profilepath allocates socket-safe temporary test profiles.
package profilepath

import (
	"os"
	"path/filepath"

	"haeryong.local/haeryong/internal/adapters/cockpit"
)

type test interface {
	Cleanup(func())
	Fatalf(string, ...any)
}

func Private(t test, path string) string {
	if err := Check(path); err == nil {
		return path
	}
	dir, err := os.MkdirTemp("/tmp", "hy-profile-")
	if err != nil {
		t.Fatalf("allocate short test profile: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path = filepath.Join(dir, "library")
	if err := Check(path); err != nil {
		t.Fatalf("check short test profile: %v", err)
	}
	return path
}

// Check resolves physical ancestors, including when the profile has not been
// initialized. The selected last component is still checked by the daemon.
func Check(path string) error {
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	return cockpit.CheckPath(cockpit.Path(filepath.Join(parent, filepath.Base(path))))
}
