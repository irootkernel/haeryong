//go:build darwin || linux

package foundation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"haeryong.local/haeryong/internal/domain"
)

var (
	ErrDestinationUncontrolled        = errors.New("destination_namespace_uncontrolled")
	ErrUnsupportedFSNoReplace         = errors.New("unsupported_filesystem_noreplace")
	ErrUnsupportedFSIdentity          = errors.New("unsupported_filesystem_identity")
	ErrDestinationBusy                = errors.New("destination_namespace_busy")
	ErrCustodyPathExists              = errors.New("custody_path_exists")
	ErrCustodyPathReplaced            = errors.New("custody_path_replaced")
	ErrTargetIdentityMismatch         = errors.New("target_identity_mismatch")
	ErrPreCustodyMissing              = errors.New("pre_custody_target_missing")
	ErrPostCustodyMissingBeforeUnlink = errors.New("post_custody_target_missing_before_unlink")
)

type dirID struct {
	dev uint64
	ino uint64
}

func (a dirID) less(b dirID) bool {
	if a.dev != b.dev {
		return a.dev < b.dev
	}
	return a.ino < b.ino
}

func fstatDirID(fd int) (dirID, unix.Stat_t, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return dirID{}, st, err
	}
	if st.Ino == 0 {
		return dirID{}, st, ErrUnsupportedFSIdentity
	}
	return dirID{dev: uint64(st.Dev), ino: uint64(st.Ino)}, st, nil
}

func fstatAtNoFollow(parentFD int, name string) (dirID, unix.Stat_t, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(parentFD, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return dirID{}, st, err
	}
	if st.Ino == 0 {
		return dirID{}, st, ErrUnsupportedFSIdentity
	}
	return dirID{dev: uint64(st.Dev), ino: uint64(st.Ino)}, st, nil
}

func openDirAt(parentFD int, name string) (int, dirID, unix.Stat_t, error) {
	fd, err := unix.Openat(parentFD, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, dirID{}, unix.Stat_t{}, err
	}
	id, st, err := fstatDirID(fd)
	if err != nil {
		_ = unix.Close(fd)
		return -1, dirID{}, unix.Stat_t{}, err
	}
	return fd, id, st, nil
}

func fsyncFD(fd int) error {
	return unix.Fsync(fd)
}

func flockFD(ctx context.Context, fd int, exclusive, nonblocking bool) error {
	op := unix.LOCK_SH
	if exclusive {
		op = unix.LOCK_EX
	}
	if nonblocking {
		err := unix.Flock(fd, op|unix.LOCK_NB)
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return ErrDestinationBusy
		}
		return err
	}
	for {
		err := unix.Flock(fd, op|unix.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
			return err
		}
		timer := time.NewTimer(15 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func unlockAndClose(fd int) {
	if fd >= 0 {
		_ = unix.Flock(fd, unix.LOCK_UN)
		_ = unix.Close(fd)
	}
}

func pathComponents(absPath string) []string {
	clean := filepath.Clean(absPath)
	if clean == "/" || clean == "." {
		return nil
	}
	trimmed := strings.TrimPrefix(clean, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// openAnchoredPathNoFollow walks from / down absPath using O_NOFOLLOW|O_DIRECTORY
// on every component, returning the final fd and fstat info for every ancestor.
func openAnchoredPathNoFollow(absPath string) (int, dirID, unix.Stat_t, []unix.Stat_t, error) {
	if !filepath.IsAbs(absPath) {
		return -1, dirID{}, unix.Stat_t{}, nil, ErrDestinationUncontrolled
	}
	cur, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, dirID{}, unix.Stat_t{}, nil, err
	}
	curID, curSt, err := fstatDirID(cur)
	if err != nil {
		_ = unix.Close(cur)
		return -1, dirID{}, unix.Stat_t{}, nil, err
	}
	ancestors := []unix.Stat_t{curSt}
	for _, part := range pathComponents(absPath) {
		next, nextID, nextSt, err := openDirAt(cur, part)
		if err != nil {
			_ = unix.Close(cur)
			return -1, dirID{}, unix.Stat_t{}, nil, err
		}
		_ = unix.Close(cur)
		cur, curID, curSt = next, nextID, nextSt
		ancestors = append(ancestors, curSt)
	}
	return cur, curID, curSt, ancestors, nil
}

// verifyPrivateDestinationNamespace enforces Layer A custody:
// non-symlink anchored ancestry, supported local FS (and non-ignored ownership on Darwin),
// current-UID non-group/world-writable destination, and private-or-sticky ancestors.
func verifyPrivateDestinationNamespace(dest string) (int, dirID, string, error) {
	if dest == "" || !filepath.IsAbs(dest) {
		return -1, dirID{}, "", ErrDestinationUncontrolled
	}
	clean := filepath.Clean(dest)
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return -1, dirID{}, "", err
		}
		return -1, dirID{}, "", ErrDestinationUncontrolled
	}
	resolved = filepath.Clean(resolved)
	if resolved != clean {
		return -1, dirID{}, "", ErrDestinationUncontrolled
	}
	fd, id, st, ancestors, err := openAnchoredPathNoFollow(resolved)
	if err != nil {
		if errors.Is(err, unix.ENOENT) {
			return -1, dirID{}, "", os.ErrNotExist
		}
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
			return -1, dirID{}, "", ErrDestinationUncontrolled
		}
		return -1, dirID{}, "", err
	}
	euid := uint32(os.Geteuid())
	// Check every ancestor strictly above the destination leaf.
	for i := 0; i < len(ancestors)-1; i++ {
		ast := ancestors[i]
		if ast.Uid != 0 && ast.Uid != euid {
			_ = unix.Close(fd)
			return -1, dirID{}, "", ErrDestinationUncontrolled
		}
		if ast.Mode&0o022 != 0 && ast.Mode&unix.S_ISVTX == 0 {
			_ = unix.Close(fd)
			return -1, dirID{}, "", ErrDestinationUncontrolled
		}
	}
	// Leaf destination directory must be owned by current euid and non-group/world-writable.
	if st.Uid != euid || st.Mode&0o022 != 0 {
		_ = unix.Close(fd)
		return -1, dirID{}, "", ErrDestinationUncontrolled
	}
	if err := checkSupportedLocalBackupFS(fd); err != nil {
		_ = unix.Close(fd)
		return -1, dirID{}, "", err
	}
	return fd, id, resolved, nil
}

// removeDirChildrenAnchored deletes all entries inside dirFD without following
// symlinks or using path-based os.RemoveAll.
func removeDirChildrenAnchored(ctx context.Context, dirFD int, fault func(string) error) error {
	dupFD, err := unix.Dup(dirFD)
	if err != nil {
		return err
	}
	unix.CloseOnExec(dupFD)
	f := os.NewFile(uintptr(dupFD), "custody-dir")
	defer f.Close()

	entries, err := f.ReadDir(-1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	// Deterministic order so manifest.json is predictable for partial-deletion fault tests.
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := entry.Name()
		if name == "." || name == ".." {
			continue
		}
		_, st, err := fstatAtNoFollow(dirFD, name)
		if errors.Is(err, unix.ENOENT) {
			continue
		}
		if err != nil {
			return err
		}
		if st.Mode&unix.S_IFMT == unix.S_IFDIR {
			subFD, _, _, err := openDirAt(dirFD, name)
			if errors.Is(err, unix.ENOENT) {
				continue
			}
			if err != nil {
				return err
			}
			err = removeDirChildrenAnchored(ctx, subFD, fault)
			_ = unix.Close(subFD)
			if err != nil {
				return err
			}
			if err := unix.Unlinkat(dirFD, name, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
				return err
			}
		} else {
			if err := unix.Unlinkat(dirFD, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
				return err
			}
			if name == "manifest.json" && fault != nil {
				if ferr := fault("retirement_after_manifest_unlink"); ferr != nil {
					return ferr
				}
			}
		}
	}
	return nil
}

func isManagedBackupRootCandidateName(name string) string {
	if copyUUID.MatchString(name) {
		return "complete"
	}
	if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".incomplete") {
		inner := strings.TrimSuffix(strings.TrimPrefix(name, "."), ".incomplete")
		if copyUUID.MatchString(inner) {
			return "incomplete"
		}
	}
	if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".expiring") {
		inner := strings.TrimSuffix(strings.TrimPrefix(name, "."), ".expiring")
		if copyUUID.MatchString(inner) {
			return "expiring"
		}
	}
	return ""
}

func readSmallFileAt(dirFD int, name string, maxBytes int64) ([]byte, error) {
	// Pre-check entry type without following symlinks and open with O_NONBLOCK so a
	// pre-existing FIFO or device node can never block inside Store.Write normalization.
	_, preSt, err := fstatAtNoFollow(dirFD, name)
	if err != nil {
		return nil, err
	}
	if preSt.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, domain.ErrInvalidTarget
	}
	fd, err := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Size > maxBytes {
		_ = unix.Close(fd)
		return nil, domain.ErrInvalidTarget
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxBytes))
}

// isManagedBackupRootAt recognizes a Haeryong-managed backup root across profiles
// without requiring current schema match and without inferring ownership from a bare UUID.
func isManagedBackupRootAt(parentFD int, name string) (bool, error) {
	kind := isManagedBackupRootCandidateName(name)
	if kind == "" {
		return false, nil
	}
	_, st, err := fstatAtNoFollow(parentFD, name)
	if errors.Is(err, unix.ENOENT) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return false, nil
	}
	if kind == "expiring" {
		// Dedicated .<UUID>.expiring custody namespace is always a managed backup
		// retirement root even after manifest.json is removed during partial deletion.
		return true, nil
	}
	dirFD, _, _, err := openDirAt(parentFD, name)
	if errors.Is(err, unix.ENOENT) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer unix.Close(dirFD)

	if kind == "complete" {
		for _, marker := range []string{"manifest.json", "COMPLETE.json"} {
			raw, err := readSmallFileAt(dirFD, marker, 64*1024)
			if err != nil {
				continue
			}
			var m struct {
				Format          int    `json:"format_version"`
				SetID           string `json:"set_id"`
				LibraryID       string `json:"library_id"`
				OriginProfileID string `json:"origin_profile_id"`
				SnapshotSHA     string `json:"database_sha256"`
				InventorySHA    string `json:"inventory_sha256"`
			}
			if json.Unmarshal(raw, &m) == nil && m.Format == 1 && m.SetID == name && copyUUID.MatchString(m.LibraryID) && copyUUID.MatchString(m.OriginProfileID) && m.SnapshotSHA != "" && m.InventorySHA != "" {
				return true, nil
			}
		}
		return false, nil
	}
	// kind == "incomplete": recognize active Haeryong copy staging root (objects/ or database.sqlite or manifest.json).
	for _, entry := range []string{"objects", "database.sqlite", "manifest.json"} {
		if _, _, err := fstatAtNoFollow(dirFD, entry); err == nil {
			return true, nil
		}
	}
	return false, nil
}

// CheckCopyTargetOverlapPassive performs an advisory NO-FLOCK, NO-WRITE anchored
// marker scan safe to invoke inside Store.Write normalization (recovery/service.go).
func (s *Store) CheckCopyTargetOverlapPassive(paths ...string) error {
	for _, raw := range paths {
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			return domain.ErrInvalidTarget
		}
		clean := filepath.Clean(abs)
		cur, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		parts := pathComponents(clean)
		for idx, part := range parts {
			managed, err := isManagedBackupRootAt(cur, part)
			if err != nil {
				_ = unix.Close(cur)
				return err
			}
			if managed {
				_ = unix.Close(cur)
				return domain.ErrConflict
			}
			if idx == len(parts)-1 {
				break
			}
			next, _, _, err := openDirAt(cur, part)
			_ = unix.Close(cur)
			if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
				cur = -1
				break
			}
			if err != nil {
				return err
			}
			cur = next
		}
		if cur >= 0 {
			_ = unix.Close(cur)
		}
	}
	return nil
}

type lockedHandle struct {
	id         dirID
	fd         int
	locked     bool
	parentFD   int
	nameInPar  string
	isBackupRt bool
}

// AcquireCopyTargetGuard runs strictly OUTSIDE Store.Write before any staging,
// resume, write, cleanup (AbandonCopy), or publication effect. It collects and
// dedupes Tier 1 (all parent/namespace dirs) and Tier 2 (inner candidate roots),
// acquires Tier 1 LOCK_SH in sorted (Dev, Ino) order, then Tier 2 LOCK_SH in
// sorted (Dev, Ino) order, and revalidates every anchored name & backup marker.
func (s *Store) AcquireCopyTargetGuard(ctx context.Context, paths ...string) (func(), error) {
	tier1 := map[dirID]*lockedHandle{}
	tier2 := map[dirID]*lockedHandle{}
	type checkEntry struct {
		parentID dirID
		name     string
		expectID *dirID
	}
	var checks []checkEntry

	cleanupAll := func() {
		for _, h := range tier2 {
			if h.locked {
				unlockAndClose(h.fd)
			} else if h.fd >= 0 {
				_ = unix.Close(h.fd)
			}
		}
		for _, h := range tier1 {
			if h.locked {
				unlockAndClose(h.fd)
			} else if h.fd >= 0 {
				_ = unix.Close(h.fd)
			}
		}
	}

	addTier1 := func(fd int, id dirID) {
		if _, exists := tier1[id]; exists {
			_ = unix.Close(fd)
			return
		}
		tier1[id] = &lockedHandle{id: id, fd: fd}
	}

	for _, raw := range paths {
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			cleanupAll()
			return nil, domain.ErrInvalidTarget
		}
		clean := filepath.Clean(abs)
		cur, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			cleanupAll()
			return nil, err
		}
		curID, _, err := fstatDirID(cur)
		if err != nil {
			_ = unix.Close(cur)
			cleanupAll()
			return nil, err
		}
		parts := pathComponents(clean)
		for idx, part := range parts {
			isLeaf := idx == len(parts)-1
			candKind := isManagedBackupRootCandidateName(part)
			if isLeaf || candKind != "" {
				dupParent, dupErr := unix.Dup(cur)
				if dupErr != nil {
					_ = unix.Close(cur)
					cleanupAll()
					return nil, dupErr
				}
				unix.CloseOnExec(dupParent)
				addTier1(dupParent, curID)
				var exp *dirID
				if candKind != "" {
					if childFD, childID, _, openErr := openDirAt(cur, part); openErr == nil {
						cCopy := childID
						exp = &cCopy
						if _, in1 := tier1[childID]; !in1 {
							if _, in2 := tier2[childID]; !in2 {
								tier2[childID] = &lockedHandle{id: childID, fd: childFD, isBackupRt: true}
							} else {
								_ = unix.Close(childFD)
							}
						} else {
							_ = unix.Close(childFD)
						}
					}
				}
				checks = append(checks, checkEntry{parentID: curID, name: part, expectID: exp})
			}
			if isLeaf {
				break
			}
			next, nextID, _, err := openDirAt(cur, part)
			_ = unix.Close(cur)
			if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
				cur = -1
				break
			}
			if err != nil {
				cleanupAll()
				return nil, err
			}
			cur, curID = next, nextID
		}
		if cur >= 0 {
			_ = unix.Close(cur)
		}
	}

	// Remove any Tier 2 entry already present in Tier 1 (disjoint tiers).
	for id, h := range tier2 {
		if _, in1 := tier1[id]; in1 {
			_ = unix.Close(h.fd)
			delete(tier2, id)
		}
	}

	// Acquire Tier 1 in strictly ascending (Dev, Ino) order (context-aware wait so
	// ordinary same-parent sibling exports wait cleanly while retirement holds parentFD).
	t1IDs := make([]dirID, 0, len(tier1))
	for id := range tier1 {
		t1IDs = append(t1IDs, id)
	}
	sort.Slice(t1IDs, func(i, j int) bool { return t1IDs[i].less(t1IDs[j]) })
	for _, id := range t1IDs {
		h := tier1[id]
		if err := flockFD(ctx, h.fd, false, false); err != nil {
			cleanupAll()
			return nil, err
		}
		h.locked = true
	}

	// Acquire Tier 2 in strictly ascending (Dev, Ino) order (nonblocking on candidate
	// backup roots: EWOULDBLOCK means an active exclusive backup operation owns it).
	t2IDs := make([]dirID, 0, len(tier2))
	for id := range tier2 {
		t2IDs = append(t2IDs, id)
	}
	sort.Slice(t2IDs, func(i, j int) bool { return t2IDs[i].less(t2IDs[j]) })
	for _, id := range t2IDs {
		h := tier2[id]
		if err := flockFD(ctx, h.fd, false, true); err != nil {
			cleanupAll()
			if errors.Is(err, ErrDestinationBusy) {
				return nil, domain.ErrConflict
			}
			return nil, err
		}
		h.locked = true
	}

	// Revalidate every anchored name and backup root marker under held Tier 1 + Tier 2 locks.
	for _, chk := range checks {
		parent := tier1[chk.parentID]
		if parent == nil {
			continue
		}
		managed, err := isManagedBackupRootAt(parent.fd, chk.name)
		if err != nil {
			cleanupAll()
			return nil, err
		}
		if managed {
			cleanupAll()
			return nil, domain.ErrConflict
		}
		if chk.expectID != nil {
			actualID, _, err := fstatAtNoFollow(parent.fd, chk.name)
			if err == nil && actualID != *chk.expectID {
				// Ancestor swapped concurrently; re-check new inode.
				if m2, err2 := isManagedBackupRootAt(parent.fd, chk.name); err2 != nil || m2 {
					cleanupAll()
					return nil, domain.ErrConflict
				}
			}
		}
	}

	return cleanupAll, nil
}

// acquireParentNamespaceLock locks a single destination parent directory under
// the unified Tier 1 protocol (used by completeBackup, VerifyBackup, PlanRestore,
// admitRestoreInput).
func acquireParentNamespaceLock(ctx context.Context, destDir string, exclusive, nonblocking bool) (int, dirID, func(), error) {
	resolved, err := filepath.EvalSymlinks(destDir)
	if err != nil {
		return -1, dirID{}, nil, err
	}
	fd, id, _, _, err := openAnchoredPathNoFollow(filepath.Clean(resolved))
	if err != nil {
		return -1, dirID{}, nil, err
	}
	if err := flockFD(ctx, fd, exclusive, nonblocking); err != nil {
		_ = unix.Close(fd)
		return -1, dirID{}, nil, err
	}
	return fd, id, func() { unlockAndClose(fd) }, nil
}
