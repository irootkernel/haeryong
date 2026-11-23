package foundation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"haeryong.local/haeryong/internal/adapters/sqlite"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func retentionJSONBytes(v any) []byte { b, _ := json.Marshal(v); return b }

var copyUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// Lock the actual directory inode across verification/restore. Retention uses
// an exclusive nonblocking lock and can only dispose of whole owned sets.
func copyUse(path string, exclusive bool) (func(), error) {
	return copyUseContext(context.Background(), path, exclusive)
}
func copyUseContext(ctx context.Context, path string, exclusive bool) (func(), error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	op := syscall.LOCK_SH
	if exclusive {
		op = syscall.LOCK_EX | syscall.LOCK_NB
	}
	for {
		e = syscall.Flock(int(f.Fd()), op|syscall.LOCK_NB)
		if e == nil {
			break
		}
		if exclusive || (e != syscall.EWOULDBLOCK && e != syscall.EAGAIN) {
			f.Close()
			return nil, e
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			f.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}

func retentionDuration(raw string) (time.Duration, bool) {
	if raw == "indefinite" || len(raw) < 2 {
		return 0, false
	}
	n, e := strconv.ParseInt(raw[:len(raw)-1], 10, 64)
	if e != nil || n <= 0 {
		return 0, false
	}
	unit := map[byte]time.Duration{'s': time.Second, 'm': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour}[raw[len(raw)-1]]
	if unit == 0 || n > int64((1<<63-1)/unit) {
		return 0, false
	}
	return time.Duration(n) * unit, true
}

// ownedBackupTx is a pure in-transaction predicate checking backup ownership
// without ever nesting Store.Write.
func ownedBackupTx(tx app.WriteTx, profileID string, set domain.CopySet, allowedStages ...string) (domain.CopySet, domain.Library, domain.AuthState, error) {
	lib, err := tx.Library()
	if err != nil {
		return domain.CopySet{}, domain.Library{}, domain.AuthState{}, err
	}
	owner, err := tx.AuthState()
	if err != nil {
		return domain.CopySet{}, domain.Library{}, domain.AuthState{}, err
	}
	if owner.OwnerID == "" || owner.OwnerID != set.OwnerID {
		return domain.CopySet{}, domain.Library{}, domain.AuthState{}, domain.ErrDenied
	}
	current, err := tx.CopySet(set.ID)
	if err != nil {
		return domain.CopySet{}, domain.Library{}, domain.AuthState{}, err
	}
	stageAllowed := false
	for _, st := range allowedStages {
		if current.Stage == st {
			stageAllowed = true
			break
		}
	}
	if !stageAllowed || set.Kind != "backup" || current.Kind != "backup" || current.Runtime != lib.RuntimeGeneration || set.Runtime != lib.RuntimeGeneration || current.LibraryID != lib.ID || lib.ProfileID != profileID || current.Directory != set.Directory {
		return domain.CopySet{}, domain.Library{}, domain.AuthState{}, domain.ErrDenied
	}
	return current, lib, owner, nil
}

func openDirSelf(dirFD int, expectedID dirID) (*os.File, error) {
	scanFD, err := unix.Openat(dirFD, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(scanFD, &st); err != nil {
		_ = unix.Close(scanFD)
		return nil, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR || (dirID{dev: uint64(st.Dev), ino: uint64(st.Ino)}) != expectedID {
		_ = unix.Close(scanFD)
		return nil, ErrTargetIdentityMismatch
	}
	return os.NewFile(uintptr(scanFD), "dir"), nil
}

func openRegularAt(dirFD int, name string) (*os.File, error) {
	fd, err := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, domain.ErrContentIntegrity
	}
	return os.NewFile(uintptr(fd), name), nil
}

func readFileAt(dirFD int, name string) ([]byte, error) {
	f, err := openRegularAt(dirFD, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func hashFileAt(ctx context.Context, dirFD int, name string) (string, int64, error) {
	f, err := openRegularAt(dirFD, name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := copyStream(ctx, h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func validateBackupTreeFD(ctx context.Context, dirFD int, expectedID dirID) (int, int64, error) {
	dirFile, err := openDirSelf(dirFD, expectedID)
	if err != nil {
		return -1, 0, err
	}
	defer dirFile.Close()
	var count int64
	objectsFD := -1
	closeObjects := func() {
		if objectsFD >= 0 {
			_ = unix.Close(objectsFD)
			objectsFD = -1
		}
	}
	for {
		if ctx.Err() != nil {
			closeObjects()
			return -1, 0, ctx.Err()
		}
		entries, err := dirFile.ReadDir(64)
		if err != nil && err != io.EOF {
			closeObjects()
			return -1, 0, err
		}
		for _, entry := range entries {
			name := entry.Name()
			_, st, stErr := fstatAtNoFollow(dirFD, name)
			if stErr != nil {
				closeObjects()
				return -1, 0, stErr
			}
			kind := st.Mode & unix.S_IFMT
			if name == "objects" && kind == unix.S_IFDIR {
				if objectsFD >= 0 {
					closeObjects()
					return -1, 0, domain.ErrContentIntegrity
				}
				ofd, oid, _, oErr := openDirAt(dirFD, "objects")
				if oErr != nil {
					closeObjects()
					return -1, 0, oErr
				}
				objectsFD = ofd
				objScan, sErr := openDirSelf(objectsFD, oid)
				if sErr != nil {
					closeObjects()
					return -1, 0, sErr
				}
				for {
					if ctx.Err() != nil {
						_ = objScan.Close()
						closeObjects()
						return -1, 0, ctx.Err()
					}
					batch, bErr := objScan.ReadDir(64)
					if bErr != nil && bErr != io.EOF {
						_ = objScan.Close()
						closeObjects()
						return -1, 0, bErr
					}
					for _, o := range batch {
						oname := o.Name()
						_, ost, ostErr := fstatAtNoFollow(objectsFD, oname)
						if ostErr != nil || ost.Mode&unix.S_IFMT != unix.S_IFREG || len(oname) != 64 {
							_ = objScan.Close()
							closeObjects()
							return -1, 0, domain.ErrContentIntegrity
						}
						if _, dErr := hex.DecodeString(oname); dErr != nil {
							_ = objScan.Close()
							closeObjects()
							return -1, 0, dErr
						}
						count++
					}
					if bErr == io.EOF {
						break
					}
				}
				if cErr := objScan.Close(); cErr != nil {
					closeObjects()
					return -1, 0, cErr
				}
				continue
			}
			if kind != unix.S_IFREG {
				closeObjects()
				return -1, 0, domain.ErrContentIntegrity
			}
			switch name {
			case "database.sqlite", "inventory.jsonl", "manifest.json", "COMPLETE.json":
			default:
				closeObjects()
				return -1, 0, domain.ErrContentIntegrity
			}
		}
		if err == io.EOF {
			break
		}
	}
	if objectsFD < 0 {
		return -1, 0, domain.ErrContentIntegrity
	}
	return objectsFD, count, nil
}

// verifyBackupAt verifies the exact locked directory descriptor dirFD anchored
// at (parentFD, name, expectedID) strictly via openat/fstatat with O_NOFOLLOW —
// performing zero pathname resolution of the backup root or any ancestor.
func verifyBackupAt(ctx context.Context, parentFD int, name string, dirFD int, expectedID dirID) (backupManifest, error) {
	return verifyBackupAtWithDBCheck(ctx, parentFD, name, dirFD, expectedID, nil)
}

func verifyBackupAtWithDBCheck(ctx context.Context, parentFD int, name string, dirFD int, expectedID dirID, dbCheck func(tmpDBPath string) error) (backupManifest, error) {
	checkIdentity := func() error {
		var dirSt unix.Stat_t
		if err := unix.Fstat(dirFD, &dirSt); err != nil {
			return err
		}
		if dirSt.Mode&unix.S_IFMT != unix.S_IFDIR || (dirID{dev: uint64(dirSt.Dev), ino: uint64(dirSt.Ino)}) != expectedID {
			return ErrTargetIdentityMismatch
		}
		actual, st, err := fstatAtNoFollow(parentFD, name)
		if err != nil {
			return err
		}
		if st.Mode&unix.S_IFMT != unix.S_IFDIR || actual != expectedID {
			return ErrTargetIdentityMismatch
		}
		return nil
	}
	if err := checkIdentity(); err != nil {
		return backupManifest{}, err
	}

	objectsFD, actualObjects, err := validateBackupTreeFD(ctx, dirFD, expectedID)
	if err != nil {
		return backupManifest{}, err
	}
	defer unix.Close(objectsFD)

	var m, marker backupManifest
	raw, err := readFileAt(dirFD, "manifest.json")
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, err
	}
	raw, err = readFileAt(dirFD, "COMPLETE.json")
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(raw, &marker); err != nil {
		return m, err
	}
	if m != marker || m.Format != 1 || m.Schema != sqlite.SchemaRevision || m.SchemaFingerprint != sqlite.CopySchemaFingerprint() || name != m.SetID {
		return m, errors.New("backup completion/format mismatch")
	}

	invHash, _, err := hashFileAt(ctx, dirFD, "inventory.jsonl")
	if err != nil || invHash != m.InventorySHA {
		return m, errors.New("backup inventory checksum mismatch")
	}

	// Stream database.sqlite strictly from dirFD into a private 0600 file while
	// computing its SHA-256, so SQLite inspects the exact descriptor-verified bytes.
	dbSrc, err := openRegularAt(dirFD, "database.sqlite")
	if err != nil {
		return m, err
	}
	tmpDir, err := os.MkdirTemp("", "haeryong-backup-verify-*")
	if err != nil {
		_ = dbSrc.Close()
		return m, err
	}
	defer os.RemoveAll(tmpDir)
	tmpDBPath := filepath.Join(tmpDir, "database.sqlite")
	tmpDB, err := os.OpenFile(tmpDBPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = dbSrc.Close()
		return m, err
	}
	dbHasher := sha256.New()
	_, copyErr := copyStream(ctx, io.MultiWriter(tmpDB, dbHasher), dbSrc)
	closeErr := errors.Join(dbSrc.Close(), tmpDB.Close())
	if copyErr != nil || closeErr != nil {
		return m, errors.Join(copyErr, closeErr)
	}
	if hex.EncodeToString(dbHasher.Sum(nil)) != m.SnapshotSHA {
		return m, errors.New("backup database checksum mismatch")
	}
	if err := sqlite.CheckCopyDatabase(ctx, tmpDBPath); err != nil {
		return m, err
	}
	library, err := sqlite.CopyLibrary(ctx, tmpDBPath)
	if err != nil {
		return m, err
	}
	if library.ID != m.LibraryID || library.ProfileID != m.OriginProfileID || library.SchemaRevision != m.Schema || !copyUUID.MatchString(m.SetID) {
		return m, domain.ErrContentIntegrity
	}

	after := ""
	count := int64(0)
	expectedInv := sha256.New()
	inventory := json.NewEncoder(expectedInv)
	for {
		objects, err := sqlite.CopyObjectPage(ctx, tmpDBPath, after)
		if err != nil {
			return m, err
		}
		if len(objects) == 0 {
			break
		}
		for _, o := range objects {
			hash, size, err := hashFileAt(ctx, objectsFD, o.Hash)
			if err != nil || hash != o.Hash || size != o.Size {
				return m, errors.New("backup object checksum mismatch")
			}
			if err := inventory.Encode(backupObject{o.Hash, o.Size}); err != nil {
				return m, err
			}
			after = o.Hash
			count++
		}
	}
	if actualObjects != m.ObjectCount || count != m.ObjectCount || hex.EncodeToString(expectedInv.Sum(nil)) != m.InventorySHA {
		return m, errors.New("backup object inventory count mismatch")
	}
	if dbCheck != nil {
		if err := dbCheck(tmpDBPath); err != nil {
			return m, err
		}
	}
	if err := checkIdentity(); err != nil {
		return backupManifest{}, err
	}
	return m, nil
}

func manifestMatchesBackupRow(m backupManifest, row domain.CopySet, lib domain.Library, profileID string) bool {
	if m.SetID != row.ID || m.LibraryID != row.LibraryID || row.LibraryID != lib.ID {
		return false
	}
	if m.OriginProfileID != profileID || lib.ProfileID != profileID {
		return false
	}
	if row.SnapshotSHA == "" || m.SnapshotSHA != row.SnapshotSHA {
		return false
	}
	if row.InventorySHA == "" || m.InventorySHA != row.InventorySHA {
		return false
	}
	if m.ObjectCount != row.ObjectCount {
		return false
	}
	return true
}

func retirementBackoff(attempts int, wallNow time.Time) string {
	waits := []time.Duration{time.Second, 5 * time.Second, 15 * time.Second, 60 * time.Second, 5 * time.Minute}
	idx := attempts - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(waits) {
		idx = len(waits) - 1
	}
	return wallNow.UTC().Round(0).Add(waits[idx]).Format(time.RFC3339Nano)
}

func (s *Store) listOwnedCompleteBackupsNewestFirst(ctx context.Context) ([]domain.CopySet, domain.Library, domain.AuthState, error) {
	var sets []domain.CopySet
	var lib domain.Library
	var owner domain.AuthState
	profileID := s.CopyProfile().ProfileID
	after := ""
	for {
		if ctx.Err() != nil {
			return nil, domain.Library{}, domain.AuthState{}, ctx.Err()
		}
		var page []domain.CopySet
		err := s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			lib, err = tx.Library()
			if err != nil {
				return err
			}
			owner, err = tx.AuthState()
			if err != nil {
				return err
			}
			if lib.ProfileID != profileID {
				return domain.ErrDenied
			}
			page, err = tx.CopySets("backup", after, 64)
			return err
		})
		if err != nil {
			return nil, domain.Library{}, domain.AuthState{}, err
		}
		if len(page) == 0 {
			break
		}
		for _, set := range page {
			after = set.ID
			if set.Kind == "backup" && set.Stage == "complete" && set.Runtime == lib.RuntimeGeneration && set.LibraryID == lib.ID && set.OwnerID == owner.OwnerID {
				sets = append(sets, set)
			}
		}
		if len(page) < 64 {
			break
		}
	}
	sort.Slice(sets, func(i, j int) bool {
		if sets[i].CompletedAt != sets[j].CompletedAt {
			return sets[i].CompletedAt > sets[j].CompletedAt
		}
		return sets[i].ID > sets[j].ID
	})
	return sets, lib, owner, nil
}

type fallbackLease struct {
	set      domain.CopySet
	manifest backupManifest
	parentFD int // -1 if shared with targetParentFD
	dirFD    int
	release  func()
}

// selectAndLockFallback acquires locks in canonical Tier 1 -> Tier 2 order and
// returns a verified distinct fallback bound to its exact current owned row,
// plus locked targetParentFD (LOCK_EX|LOCK_NB) and optional targetFD (LOCK_EX|LOCK_NB).
func (s *Store) lockRetirementWithFallback(ctx context.Context, target domain.CopySet, lockTargetDir bool) (targetParentFD int, targetParentID dirID, targetResolvedDest string, targetFD int, targetDirID dirID, fb *fallbackLease, reason string, err error) {
	targetParentFD, targetFD = -1, -1
	profileID := s.CopyProfile().ProfileID

	// Layer A verification on target destination.
	tpFD, tpID, resolvedDest, err := verifyPrivateDestinationNamespace(target.Destination)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return -1, dirID{}, "", -1, dirID{}, nil, "destination_unavailable", nil
		}
		if errors.Is(err, ErrDestinationUncontrolled) {
			return -1, dirID{}, "", -1, dirID{}, nil, "destination_namespace_uncontrolled", nil
		}
		if errors.Is(err, ErrUnsupportedFSIdentity) {
			return -1, dirID{}, "", -1, dirID{}, nil, "unsupported_filesystem_identity", nil
		}
		return -1, dirID{}, "", -1, dirID{}, nil, "destination_unavailable", err
	}
	if !copyUUID.MatchString(target.ID) || filepath.Clean(target.Directory) != filepath.Join(resolvedDest, target.ID) {
		_ = unix.Close(tpFD)
		return -1, dirID{}, "", -1, dirID{}, nil, "destination_namespace_uncontrolled", nil
	}

	candidates, lib, _, err := s.listOwnedCompleteBackupsNewestFirst(ctx)
	if err != nil {
		_ = unix.Close(tpFD)
		return -1, dirID{}, "", -1, dirID{}, nil, "", err
	}

	for _, cand := range candidates {
		if cand.ID == target.ID || !copyUUID.MatchString(cand.ID) {
			continue
		}
		// Open fallback parent (or share targetParentFD when same destination).
		fbParentFD := -1
		var fbParentID dirID
		sameParent := false

		resolvedCandDest, evalErr := filepath.EvalSymlinks(cand.Destination)
		if evalErr != nil {
			continue
		}
		resolvedCandDest = filepath.Clean(resolvedCandDest)
		if filepath.Clean(cand.Directory) != filepath.Join(resolvedCandDest, cand.ID) {
			continue
		}
		if resolvedCandDest == resolvedDest {
			sameParent = true
			fbParentFD = tpFD
			fbParentID = tpID
		} else {
			pfd, pid, _, _, openErr := openAnchoredPathNoFollow(resolvedCandDest)
			if openErr != nil {
				continue
			}
			if pid == tpID {
				_ = unix.Close(pfd)
				sameParent = true
				fbParentFD = tpFD
				fbParentID = tpID
			} else {
				fbParentFD = pfd
				fbParentID = pid
			}
		}

		// Acquire Tier 1 parent locks in strictly ascending (Dev, Ino) order.
		type pLock struct {
			id   dirID
			fd   int
			excl bool
		}
		pLocks := []pLock{{id: tpID, fd: tpFD, excl: true}}
		if !sameParent {
			pLocks = append(pLocks, pLock{id: fbParentID, fd: fbParentFD, excl: false})
			sort.Slice(pLocks, func(i, j int) bool { return pLocks[i].id.less(pLocks[j].id) })
		}
		lockedT1 := []int{}
		t1Busy := false
		var t1Err error
		for _, pl := range pLocks {
			if err := flockFD(ctx, pl.fd, pl.excl, true); err != nil {
				if errors.Is(err, ErrDestinationBusy) {
					t1Busy = true
				} else {
					t1Err = err
				}
				break
			}
			lockedT1 = append(lockedT1, pl.fd)
		}
		releaseT1 := func() {
			for i := len(lockedT1) - 1; i >= 0; i-- {
				_ = unix.Flock(lockedT1[i], unix.LOCK_UN)
			}
			if !sameParent {
				_ = unix.Close(fbParentFD)
			}
		}
		if t1Busy {
			releaseT1()
			_ = unix.Close(tpFD)
			return -1, dirID{}, "", -1, dirID{}, nil, "destination_namespace_busy", nil
		}
		if t1Err != nil {
			releaseT1()
			continue
		}

		// Open Tier 2 directory fds (fbFD and optionally targetFD) anchored on locked parents.
		candFD, candID, _, openErr := openDirAt(fbParentFD, cand.ID)
		if openErr != nil {
			releaseT1()
			continue
		}
		var tFD int = -1
		var tID dirID
		if lockTargetDir {
			tFD, tID, _, openErr = openDirAt(tpFD, target.ID)
			if openErr != nil {
				_ = unix.Close(candFD)
				releaseT1()
				if errors.Is(openErr, unix.ENOENT) {
					_ = unix.Close(tpFD)
					return -1, dirID{}, "", -1, dirID{}, nil, "pre_custody_target_missing", nil
				}
				_ = unix.Close(tpFD)
				return -1, dirID{}, "", -1, dirID{}, nil, "target_identity_mismatch", nil
			}
			if tID == candID {
				// Distinct fallback cannot be the same physical directory inode as target.
				_ = unix.Close(tFD)
				_ = unix.Close(candFD)
				releaseT1()
				continue
			}
		}

		// Acquire Tier 2 locks in strictly ascending (Dev, Ino) order.
		type dLock struct {
			id   dirID
			fd   int
			excl bool
		}
		dLocks := []dLock{{id: candID, fd: candFD, excl: false}}
		if lockTargetDir {
			dLocks = append(dLocks, dLock{id: tID, fd: tFD, excl: true})
			sort.Slice(dLocks, func(i, j int) bool { return dLocks[i].id.less(dLocks[j].id) })
		}
		lockedT2 := []int{}
		t2Busy := false
		var t2Err error
		for _, dl := range dLocks {
			if err := flockFD(ctx, dl.fd, dl.excl, true); err != nil {
				if errors.Is(err, ErrDestinationBusy) {
					t2Busy = true
				} else {
					t2Err = err
				}
				break
			}
			lockedT2 = append(lockedT2, dl.fd)
		}
		releaseAll := func() {
			for i := len(lockedT2) - 1; i >= 0; i-- {
				_ = unix.Flock(lockedT2[i], unix.LOCK_UN)
			}
			if tFD >= 0 {
				_ = unix.Close(tFD)
			}
			_ = unix.Close(candFD)
			releaseT1()
		}
		if t2Busy {
			releaseAll()
			_ = unix.Close(tpFD)
			return -1, dirID{}, "", -1, dirID{}, nil, "backup_in_use", nil
		}
		if t2Err != nil {
			releaseAll()
			continue
		}

		// Verify fallback directly on shared-locked candFD and bind to exact current row.
		m, vErr := verifyBackupAt(ctx, fbParentFD, cand.ID, candFD, candID)
		if vErr != nil || !manifestMatchesBackupRow(m, cand, lib, profileID) {
			releaseAll()
			continue
		}

		// Success! Return held locks to caller.
		var separateFBParent int = -1
		if !sameParent {
			separateFBParent = fbParentFD
		}
		lease := &fallbackLease{
			set:      cand,
			manifest: m,
			parentFD: separateFBParent,
			dirFD:    candFD,
			release: func() {
				unlockAndClose(candFD)
				if separateFBParent >= 0 {
					unlockAndClose(separateFBParent)
				}
			},
		}
		return tpFD, tpID, resolvedDest, tFD, tID, lease, "", nil
	}

	_ = unix.Close(tpFD)
	return -1, dirID{}, "", -1, dirID{}, nil, "last_verified_backup", nil
}

// ExpireBackupSet executes the full guarded backup retirement protocol for one
// eligible complete backup set under live confirmed policy, re-sampling clock
// and run authority at the destructive complete -> expiring commit boundary and
// returning the exact deciding configuration revision and wall sample.
func (s *Store) ExpireBackupSet(ctx context.Context, target domain.CopySet, runJobID string, runGen int64, liveConfigRev int64, liveDuration time.Duration, wallNow time.Time, checkClockTx func(tx app.WriteTx) (time.Time, bool, string, func(), error)) (domain.BackupRetirementDecision, error) {
	profileID := s.CopyProfile().ProfileID
	wallNow = wallNow.UTC().Round(0)
	baseDecision := func(outcome, reason string) domain.BackupRetirementDecision {
		return domain.BackupRetirementDecision{
			Outcome:        outcome,
			Reason:         reason,
			ConfigRevision: liveConfigRev,
			DecidedAt:      wallNow,
		}
	}

	parentFD, parentID, resolvedDest, targetFD, targetID, fb, reason, err := s.lockRetirementWithFallback(ctx, target, true)
	if err != nil {
		return baseDecision("failed", "io_error"), err
	}
	if reason != "" {
		outcome := "protected"
		if reason == "target_identity_mismatch" {
			outcome = "failed"
		}
		return baseDecision(outcome, reason), nil
	}
	fbReleased := false
	releaseFB := func() {
		if !fbReleased && fb != nil {
			fbReleased = true
			fb.release()
		}
	}
	defer releaseFB()
	targetReleased := false
	releaseTarget := func() {
		if !targetReleased {
			targetReleased = true
			unlockAndClose(targetFD)
		}
	}
	defer releaseTarget()
	defer unlockAndClose(parentFD)

	// Verify target backup manifest directly on the locked directory.
	if ferr := s.copyFault("retention_verify"); ferr != nil {
		return baseDecision("failed", "io_error"), ferr
	}
	targetManifest, vErr := verifyBackupAt(ctx, parentFD, target.ID, targetFD, targetID)
	if vErr != nil {
		return baseDecision("failed", "target_identity_mismatch"), nil
	}

	custodyName := "." + target.ID + ".expiring"
	retiringPath := filepath.Join(resolvedDest, custodyName)
	if _, _, statErr := fstatAtNoFollow(parentFD, custodyName); statErr == nil {
		return baseDecision("failed", "custody_path_exists"), nil
	} else if !errors.Is(statErr, unix.ENOENT) {
		return baseDecision("failed", "io_error"), statErr
	}

	// Cutpoint hook between initial identity check and logical authorization / mutation.
	if ferr := s.copyFault("retirement_after_identity_check"); ferr != nil {
		return baseDecision("failed", "io_error"), ferr
	}

	// Step 3: Logical authorization commit (complete -> expiring) inside ONE short
	// Store.Write transaction using pure ownedBackupTx (NO nested Store.Write, NO
	// lock-order flip) while re-sampling live wall/monotonic clock authority and
	// attributing every guarded decision to the exact live config revision.
	var expiringSet domain.CopySet
	var abortDecision domain.BackupRetirementDecision
	var publishBaseline func()
	effectiveWall := wallNow
	err = s.Write(ctx, func(tx app.WriteTx) error {
		if checkClockTx != nil {
			freshWall, paused, pauseReason, publish, cErr := checkClockTx(tx)
			if cErr != nil {
				return cErr
			}
			publishBaseline = publish
			effectiveWall = freshWall.UTC().Round(0)
			if paused {
				decRev := liveConfigRev
				if ev, eErr := tx.ConfirmedRetentionPolicy(); eErr == nil && ev.ConfigRevision > 0 {
					decRev = ev.ConfigRevision
				}
				abortDecision = domain.BackupRetirementDecision{
					Outcome:        "paused",
					Reason:         pauseReason,
					ConfigRevision: decRev,
					DecidedAt:      effectiveWall,
					AuditRecorded:  true,
				}
				return nil
			}
		} else {
			effectiveWall = tx.WallNow().UTC().Round(0)
		}
		eval, err := tx.ConfirmedRetentionPolicy()
		if err != nil {
			return err
		}
		decRev := eval.ConfigRevision
		if decRev < 1 {
			decRev = liveConfigRev
		}
		if decRev < 1 {
			decRev = 1
		}
		recordAuditDecision := func(outcome, reason string) error {
			var runPtr *string
			if runJobID != "" {
				v := runJobID
				runPtr = &v
			}
			if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
				JobID:             runPtr,
				RunConfigRevision: decRev,
				Category:          "backups",
				TargetKind:        "backup_set",
				TargetID:          target.ID,
				Outcome:           outcome,
				Reason:            reason,
				CreatedAt:         effectiveWall.Format(time.RFC3339Nano),
			}); err != nil {
				return err
			}
			abortDecision = domain.BackupRetirementDecision{
				Outcome:        outcome,
				Reason:         reason,
				ConfigRevision: decRev,
				DecidedAt:      effectiveWall,
				AuditRecorded:  true,
			}
			return nil
		}

		state, err := tx.RetentionState()
		if err != nil {
			return err
		}
		if state.ClockAnomalyPaused {
			r := state.ClockAnomalyReason
			if r == "" {
				r = "clock_anomaly_paused"
			}
			abortDecision = domain.BackupRetirementDecision{
				Outcome:        "paused",
				Reason:         r,
				ConfigRevision: decRev,
				DecidedAt:      effectiveWall,
				AuditRecorded:  true,
			}
			return nil
		}
		if runJobID != "" {
			rj, err := tx.JobRow(runJobID)
			if err != nil {
				return err
			}
			if rj.CancelRequested || rj.State == "cancelled" || rj.State == "completed" || rj.State == "failed" || rj.State == "paused" || (runGen > 0 && rj.AttemptGeneration != runGen) {
				abortDecision = domain.BackupRetirementDecision{
					Outcome:        "skipped",
					Reason:         "run_cancelled_or_paused",
					ConfigRevision: decRev,
					DecidedAt:      effectiveWall,
					AuditRecorded:  true,
				}
				return nil
			}
		}
		if !eval.Authorized {
			abortDecision = domain.BackupRetirementDecision{
				Outcome:        "skipped",
				Reason:         eval.Reason,
				ConfigRevision: decRev,
				DecidedAt:      effectiveWall,
				AuditRecorded:  false,
			}
			return nil
		}
		dur, ok := retentionDuration(eval.Policy.Backups)
		if !ok {
			return recordAuditDecision("skipped", "category_indefinite")
		}
		curTarget, lib, _, err := ownedBackupTx(tx, profileID, target, "complete")
		if err != nil {
			return recordAuditDecision("protected", "backup_ownership_changed")
		}
		if !manifestMatchesBackupRow(targetManifest, curTarget, lib, profileID) {
			return recordAuditDecision("failed", "target_identity_mismatch")
		}
		curFB, _, _, err := ownedBackupTx(tx, profileID, fb.set, "complete")
		if err != nil || !manifestMatchesBackupRow(fb.manifest, curFB, lib, profileID) {
			return recordAuditDecision("protected", "last_verified_backup")
		}
		completedAt, err := time.Parse(time.RFC3339Nano, curTarget.CompletedAt)
		if err != nil {
			return recordAuditDecision("skipped", "missing_timestamp")
		}
		completedAt = completedAt.UTC().Round(0)
		if completedAt.After(effectiveWall) {
			return recordAuditDecision("skipped", "future_timestamp")
		}
		if effectiveWall.Sub(completedAt) < dur {
			if liveDuration > 0 && dur > liveDuration && effectiveWall.Sub(completedAt) >= liveDuration {
				return recordAuditDecision("skipped", "duration_lengthened_ineligible")
			}
			abortDecision = domain.BackupRetirementDecision{
				Outcome:        "skipped",
				Reason:         "within_retention_window",
				ConfigRevision: decRev,
				DecidedAt:      effectiveWall,
				AuditRecorded:  true,
			}
			return nil
		}

		curTarget.Stage = "expiring"
		curTarget.Retirement = &domain.CopyRetirementIdentity{
			RetiringPath: retiringPath,
			DirDev:       targetID.dev,
			DirIno:       targetID.ino,
			ParentDev:    parentID.dev,
			ParentIno:    parentID.ino,
		}
		curTarget.CustodyUnlinkStarted = false
		curTarget.RetirementAttempts = 0
		curTarget.RetirementNextRetryAt = ""
		curTarget.RetirementLastError = ""
		curTarget.RetirementConfigRevision = decRev
		curTarget.RetirementRunJobID = runJobID
		if err := tx.SetCopySetRetirement(curTarget, "complete"); err != nil {
			return err
		}
		expiringSet = curTarget
		return nil
	})
	if err != nil {
		return baseDecision("failed", "io_error"), err
	}
	if publishBaseline != nil {
		publishBaseline()
	}
	if abortDecision.Reason != "" {
		return abortDecision, nil
	}
	if ferr := s.copyFault("retirement_after_expiring_commit"); ferr != nil {
		return domain.BackupRetirementDecision{
			Outcome:        "failed",
			Reason:         "interrupted_after_expiring_commit",
			ConfigRevision: expiringSet.RetirementConfigRevision,
			DecidedAt:      effectiveWall,
			AuditRecorded:  true,
		}, ferr
	}

	// Step 4: Guarded no-replace move + parent fsync + durable custody commit (expiring -> retiring_custody).
	out, outReason, moveErr := s.moveToCustodyAndFinish(ctx, expiringSet, parentFD, parentID, targetFD, targetID, custodyName, releaseFB, releaseTarget, effectiveWall)
	return domain.BackupRetirementDecision{
		Outcome:        out,
		Reason:         outReason,
		ConfigRevision: expiringSet.RetirementConfigRevision,
		DecidedAt:      effectiveWall,
		AuditRecorded:  true,
	}, moveErr
}

func (s *Store) moveToCustodyAndFinish(ctx context.Context, expiringSet domain.CopySet, parentFD int, parentID dirID, targetFD int, targetID dirID, custodyName string, releaseFB func(), releaseTarget func(), wallNow time.Time) (string, string, error) {
	actualID, st, err := fstatAtNoFollow(parentFD, expiringSet.ID)
	if err != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || actualID != targetID {
		_ = s.markRetirementUnavailable(ctx, expiringSet, "expiring", "target_identity_mismatch", wallNow)
		return "protected", "target_identity_mismatch", nil
	}
	if _, _, err := fstatAtNoFollow(parentFD, custodyName); err == nil {
		_ = s.markRetirementUnavailable(ctx, expiringSet, "expiring", "custody_path_exists", wallNow)
		return "protected", "custody_path_exists", nil
	} else if !errors.Is(err, unix.ENOENT) {
		return "failed", "io_error", err
	}

	if ferr := s.copyFault("retirement_no_replace"); ferr != nil {
		if errors.Is(ferr, ErrUnsupportedFSNoReplace) {
			_ = s.markRetirementUnavailable(ctx, expiringSet, "expiring", "unsupported_filesystem_noreplace", wallNow)
			return "protected", "unsupported_filesystem_noreplace", nil
		}
		return "failed", "io_error", ferr
	}
	if err := renameNoReplaceAt(parentFD, expiringSet.ID, parentFD, custodyName); err != nil {
		if errors.Is(err, ErrCustodyPathExists) {
			_ = s.markRetirementUnavailable(ctx, expiringSet, "expiring", "custody_path_exists", wallNow)
			return "protected", "custody_path_exists", nil
		}
		if errors.Is(err, ErrUnsupportedFSNoReplace) {
			_ = s.markRetirementUnavailable(ctx, expiringSet, "expiring", "unsupported_filesystem_noreplace", wallNow)
			return "protected", "unsupported_filesystem_noreplace", nil
		}
		return "failed", "io_error", err
	}
	if ferr := s.copyFault("retirement_after_rename_before_sync"); ferr != nil {
		return "failed", "interrupted_after_rename", ferr
	}
	if err := fsyncFD(parentFD); err != nil {
		return "failed", "io_error", err
	}
	movedID, movedSt, err := fstatAtNoFollow(parentFD, custodyName)
	if err != nil || movedSt.Mode&unix.S_IFMT != unix.S_IFDIR || movedID != targetID {
		_ = s.markRetirementUnavailable(ctx, expiringSet, "expiring", "custody_path_replaced", wallNow)
		return "protected", "custody_path_replaced", nil
	}
	if ferr := s.copyFault("retirement_after_rename_before_custody_commit"); ferr != nil {
		return "failed", "interrupted_before_custody_commit", ferr
	}

	custodySet := expiringSet
	custodySet.Stage = "retiring_custody"
	if err := s.Write(ctx, func(tx app.WriteTx) error {
		return tx.SetCopySetRetirement(custodySet, "expiring")
	}); err != nil {
		return "failed", "io_error", err
	}
	// Fallback custody is no longer needed once target is durably moved into retiring_custody.
	if releaseFB != nil {
		releaseFB()
	}
	if ferr := s.copyFault("retirement_after_custody_commit"); ferr != nil {
		return "failed", "interrupted_after_custody_commit", ferr
	}
	return s.finishCustodyDeletion(ctx, custodySet, parentFD, targetFD, targetID, custodyName, releaseTarget, wallNow)
}

func (s *Store) finishCustodyDeletion(ctx context.Context, custodySet domain.CopySet, parentFD int, custodyFD int, expectedID dirID, custodyName string, releaseCustody func(), wallNow time.Time) (string, string, error) {
	if err := removeDirChildrenAnchored(ctx, custodyFD, s.copyFault); err != nil {
		return "failed", "interrupted_partial_deletion", err
	}
	// Persist durable pre-unlink checkpoint before unlinking the empty custody directory itself.
	if !custodySet.CustodyUnlinkStarted {
		custodySet.CustodyUnlinkStarted = true
		if err := s.Write(ctx, func(tx app.WriteTx) error {
			return tx.SetCopySetRetirement(custodySet, "retiring_custody")
		}); err != nil {
			return "failed", "io_error", err
		}
	}
	actualID, st, err := fstatAtNoFollow(parentFD, custodyName)
	if err != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || actualID != expectedID {
		_ = s.markRetirementUnavailable(ctx, custodySet, "retiring_custody", "custody_path_replaced", wallNow)
		return "protected", "custody_path_replaced", nil
	}
	if ferr := s.copyFault("retirement_before_final_unlink"); ferr != nil {
		return "failed", "interrupted_before_unlink", ferr
	}
	if err := unix.Unlinkat(parentFD, custodyName, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
		return "failed", "io_error", err
	}
	if releaseCustody != nil {
		releaseCustody()
	}
	if ferr := s.copyFault("retirement_after_unlink_before_expired_commit"); ferr != nil {
		return "failed", "interrupted_after_unlink", ferr
	}
	if err := fsyncFD(parentFD); err != nil {
		return "failed", "io_error", err
	}
	return s.commitBackupExpired(ctx, custodySet, "retiring_custody", "authorized_backup_retired", "owned_unlink_verified", wallNow)
}

func (s *Store) commitBackupExpired(ctx context.Context, set domain.CopySet, fromStage, reason, observed string, wallNow time.Time) (string, string, error) {
	expired := set
	expired.Stage = "expired"
	expired.Retirement = nil
	expired.CustodyUnlinkStarted = false
	expired.RetirementAttempts = 0
	expired.RetirementNextRetryAt = ""
	expired.RetirementLastError = ""
	cfgRev := set.RetirementConfigRevision
	if cfgRev < 1 {
		cfgRev = 1
	}
	var runJobPtr *string
	if set.RetirementRunJobID != "" {
		v := set.RetirementRunJobID
		runJobPtr = &v
	}
	err := s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.SetCopySetRetirement(expired, fromStage); err != nil {
			return err
		}
		return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
			JobID:             runJobPtr,
			RunConfigRevision: cfgRev,
			Category:          "backups",
			TargetKind:        "backup_set",
			TargetID:          set.ID,
			Outcome:           "expired",
			Reason:            reason,
			Detail:            retentionJSONBytes(map[string]any{"deletion_observed": observed}),
			CreatedAt:         wallNow.UTC().Round(0).Format(time.RFC3339Nano),
		})
	})
	if err != nil {
		return "failed", "io_error", err
	}
	return "expired", reason, nil
}

func (s *Store) markRetirementUnavailable(ctx context.Context, set domain.CopySet, fromStage, reason string, wallNow time.Time) error {
	updated := set
	updated.Stage = "retirement_unavailable"
	updated.RetirementLastError = reason
	updated.RetirementNextRetryAt = ""
	cfgRev := set.RetirementConfigRevision
	if cfgRev < 1 {
		cfgRev = 1
	}
	var runJobPtr *string
	if set.RetirementRunJobID != "" {
		v := set.RetirementRunJobID
		runJobPtr = &v
	}
	return s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.SetCopySetRetirement(updated, fromStage); err != nil {
			return err
		}
		return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
			JobID:             runJobPtr,
			RunConfigRevision: cfgRev,
			Category:          "backups",
			TargetKind:        "backup_set",
			TargetID:          set.ID,
			Outcome:           "protected",
			Reason:            reason,
			Detail:            retentionJSONBytes(map[string]any{"disposition": "reconciliation_required", "from_stage": fromStage}),
			CreatedAt:         wallNow.UTC().Round(0).Format(time.RFC3339Nano),
		})
	})
}

func (s *Store) scheduleRetirementRetry(ctx context.Context, set domain.CopySet, reason string, wallNow time.Time) error {
	updated := set
	updated.RetirementAttempts++
	updated.RetirementLastError = reason
	updated.RetirementNextRetryAt = retirementBackoff(updated.RetirementAttempts, wallNow)
	return s.Write(ctx, func(tx app.WriteTx) error {
		return tx.SetCopySetRetirement(updated, set.Stage)
	})
}

// ContinueBackupRetirement drives an already-committed expiring or retiring_custody
// backup set to closure independently of the originating sweep lifetime or later
// policy disablement, strictly within the same runtime_generation & owner and
// while no unreviewed RecoveryHold exists.
func (s *Store) ContinueBackupRetirement(ctx context.Context, set domain.CopySet, wallNow time.Time) (string, string, error) {
	wallNow = wallNow.UTC().Round(0)
	profileID := s.CopyProfile().ProfileID
	if set.Retirement == nil || set.Retirement.DirIno == 0 || set.Retirement.ParentIno == 0 {
		_ = s.markRetirementUnavailable(ctx, set, set.Stage, "unsupported_filesystem_identity", wallNow)
		return "protected", "unsupported_filesystem_identity", nil
	}
	// Verify same-runtime ownership and no active RecoveryHold before touching filesystem.
	var current domain.CopySet
	var lib domain.Library
	err := s.Write(ctx, func(tx app.WriteTx) error {
		if hold, err := tx.RecoveryHold(); err != nil {
			return err
		} else if hold != nil && hold.State != "reviewed" {
			return domain.ErrReconciliation
		}
		var err error
		current, lib, _, err = ownedBackupTx(tx, profileID, set, "expiring", "retiring_custody")
		return err
	})
	if err != nil {
		return "skipped", "ownership_or_hold", nil
	}
	set = current
	expectedParentID := dirID{dev: set.Retirement.ParentDev, ino: set.Retirement.ParentIno}
	expectedDirID := dirID{dev: set.Retirement.DirDev, ino: set.Retirement.DirIno}
	custodyName := "." + set.ID + ".expiring"

	// Stage 1: retiring_custody recovery (resumes solely on recorded (DirDev, DirIno) + custody path).
	if set.Stage == "retiring_custody" {
		parentFD, parentID, _, err := verifyPrivateDestinationNamespace(set.Destination)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				_ = s.markRetirementUnavailable(ctx, set, "retiring_custody", "destination_unavailable", wallNow)
				return "protected", "destination_unavailable", nil
			}
			_ = s.markRetirementUnavailable(ctx, set, "retiring_custody", "destination_namespace_uncontrolled", wallNow)
			return "protected", "destination_namespace_uncontrolled", nil
		}
		defer unlockAndClose(parentFD)
		if parentID != expectedParentID {
			_ = s.markRetirementUnavailable(ctx, set, "retiring_custody", "destination_namespace_uncontrolled", wallNow)
			return "protected", "destination_namespace_uncontrolled", nil
		}
		if err := flockFD(ctx, parentFD, true, true); err != nil {
			if errors.Is(err, ErrDestinationBusy) {
				_ = s.scheduleRetirementRetry(ctx, set, "destination_namespace_busy", wallNow)
				return "skipped", "destination_namespace_busy", nil
			}
			_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
			return "failed", "io_error", err
		}

		actualID, st, statErr := fstatAtNoFollow(parentFD, custodyName)
		if errors.Is(statErr, unix.ENOENT) {
			if set.CustodyUnlinkStarted {
				if err := fsyncFD(parentFD); err != nil {
					_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
					return "failed", "io_error", err
				}
				return s.commitBackupExpired(ctx, set, "retiring_custody", "post_custody_unlink_reconciled", "post_unlink_checkpoint_reconciled", wallNow)
			}
			_ = s.markRetirementUnavailable(ctx, set, "retiring_custody", "post_custody_target_missing_before_unlink", wallNow)
			return "protected", "post_custody_target_missing_before_unlink", nil
		}
		if statErr != nil {
			_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
			return "failed", "io_error", statErr
		}
		if st.Mode&unix.S_IFMT != unix.S_IFDIR || actualID != expectedDirID {
			_ = s.markRetirementUnavailable(ctx, set, "retiring_custody", "custody_path_replaced", wallNow)
			return "protected", "custody_path_replaced", nil
		}
		custodyFD, openedID, _, openErr := openDirAt(parentFD, custodyName)
		if openErr != nil {
			_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
			return "failed", "io_error", openErr
		}
		if openedID != expectedDirID {
			_ = unix.Close(custodyFD)
			_ = s.markRetirementUnavailable(ctx, set, "retiring_custody", "custody_path_replaced", wallNow)
			return "protected", "custody_path_replaced", nil
		}
		if err := flockFD(ctx, custodyFD, true, true); err != nil {
			_ = unix.Close(custodyFD)
			if errors.Is(err, ErrDestinationBusy) {
				_ = s.scheduleRetirementRetry(ctx, set, "backup_in_use", wallNow)
				return "skipped", "backup_in_use", nil
			}
			_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
			return "failed", "io_error", err
		}
		custodyReleased := false
		releaseCustody := func() {
			if !custodyReleased {
				custodyReleased = true
				unlockAndClose(custodyFD)
			}
		}
		defer releaseCustody()
		return s.finishCustodyDeletion(ctx, set, parentFD, custodyFD, expectedDirID, custodyName, releaseCustody, wallNow)
	}

	// Stage 2: expiring recovery (interrupted before retiring_custody commit).
	parentFD, parentID, _, _, _, fb, reason, err := s.lockRetirementWithFallback(ctx, set, false)
	if err != nil {
		_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
		return "failed", "io_error", err
	}
	if reason == "destination_namespace_busy" || reason == "backup_in_use" {
		_ = s.scheduleRetirementRetry(ctx, set, reason, wallNow)
		return "skipped", reason, nil
	}
	if reason != "" {
		_ = s.markRetirementUnavailable(ctx, set, "expiring", reason, wallNow)
		return "protected", reason, nil
	}
	fbReleased := false
	releaseFB := func() {
		if !fbReleased && fb != nil {
			fbReleased = true
			fb.release()
		}
	}
	defer releaseFB()
	defer unlockAndClose(parentFD)

	if parentID != expectedParentID {
		_ = s.markRetirementUnavailable(ctx, set, "expiring", "destination_namespace_uncontrolled", wallNow)
		return "protected", "destination_namespace_uncontrolled", nil
	}

	// Check if rename already occurred before crash (custodyName exists).
	if cID, cSt, cErr := fstatAtNoFollow(parentFD, custodyName); cErr == nil {
		if cSt.Mode&unix.S_IFMT != unix.S_IFDIR || cID != expectedDirID {
			_ = s.markRetirementUnavailable(ctx, set, "expiring", "custody_path_replaced", wallNow)
			return "protected", "custody_path_replaced", nil
		}
		custodyFD, openedID, _, openErr := openDirAt(parentFD, custodyName)
		if openErr != nil || openedID != expectedDirID {
			if custodyFD >= 0 {
				_ = unix.Close(custodyFD)
			}
			_ = s.markRetirementUnavailable(ctx, set, "expiring", "custody_path_replaced", wallNow)
			return "protected", "custody_path_replaced", nil
		}
		if err := flockFD(ctx, custodyFD, true, true); err != nil {
			_ = unix.Close(custodyFD)
			_ = s.scheduleRetirementRetry(ctx, set, "backup_in_use", wallNow)
			return "skipped", "backup_in_use", nil
		}
		custodyReleased := false
		releaseCustody := func() {
			if !custodyReleased {
				custodyReleased = true
				unlockAndClose(custodyFD)
			}
		}
		defer releaseCustody()
		if err := fsyncFD(parentFD); err != nil {
			_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
			return "failed", "io_error", err
		}
		custodySet := set
		custodySet.Stage = "retiring_custody"
		if err := s.Write(ctx, func(tx app.WriteTx) error {
			return tx.SetCopySetRetirement(custodySet, "expiring")
		}); err != nil {
			_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
			return "failed", "io_error", err
		}
		releaseFB()
		return s.finishCustodyDeletion(ctx, custodySet, parentFD, custodyFD, expectedDirID, custodyName, releaseCustody, wallNow)
	} else if !errors.Is(cErr, unix.ENOENT) {
		_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
		return "failed", "io_error", cErr
	}

	// custodyName does not exist; inspect target.ID.
	tID, tSt, tErr := fstatAtNoFollow(parentFD, set.ID)
	if errors.Is(tErr, unix.ENOENT) {
		// Pre-custody disappearance: NEVER claim expired!
		_ = s.markRetirementUnavailable(ctx, set, "expiring", "pre_custody_target_missing", wallNow)
		return "protected", "pre_custody_target_missing", nil
	}
	if tErr != nil {
		_ = s.scheduleRetirementRetry(ctx, set, "io_error", wallNow)
		return "failed", "io_error", tErr
	}
	if tSt.Mode&unix.S_IFMT != unix.S_IFDIR || tID != expectedDirID {
		// Even a byte-identical replacement directory has a different (Dev, Ino) and is refused!
		_ = s.markRetirementUnavailable(ctx, set, "expiring", "target_identity_mismatch", wallNow)
		return "protected", "target_identity_mismatch", nil
	}
	targetFD, openedID, _, openErr := openDirAt(parentFD, set.ID)
	if openErr != nil || openedID != expectedDirID {
		if targetFD >= 0 {
			_ = unix.Close(targetFD)
		}
		_ = s.markRetirementUnavailable(ctx, set, "expiring", "target_identity_mismatch", wallNow)
		return "protected", "target_identity_mismatch", nil
	}
	if err := flockFD(ctx, targetFD, true, true); err != nil {
		_ = unix.Close(targetFD)
		_ = s.scheduleRetirementRetry(ctx, set, "backup_in_use", wallNow)
		return "skipped", "backup_in_use", nil
	}
	targetReleased := false
	releaseTarget := func() {
		if !targetReleased {
			targetReleased = true
			unlockAndClose(targetFD)
		}
	}
	defer releaseTarget()

	m, vErr := verifyBackupAt(ctx, parentFD, set.ID, targetFD, expectedDirID)
	if vErr != nil || !manifestMatchesBackupRow(m, set, lib, profileID) {
		_ = s.markRetirementUnavailable(ctx, set, "expiring", "target_identity_mismatch", wallNow)
		return "protected", "target_identity_mismatch", nil
	}
	return s.moveToCustodyAndFinish(ctx, set, parentFD, parentID, targetFD, expectedDirID, custodyName, releaseFB, releaseTarget, wallNow)
}

func (s *Store) AbandonCopy(set domain.CopySet) error {
	if set.Directory == "" {
		return nil
	}
	base := set.Destination
	if set.Kind == "export" {
		base = filepath.Dir(set.Destination)
	}
	incompleteName := "." + set.ID + ".incomplete"
	expected := filepath.Join(base, incompleteName)
	if (set.Kind != "backup" && set.Kind != "export") || !copyUUID.MatchString(set.ID) || set.Directory != expected {
		return domain.ErrInvalidTarget
	}
	// Reject any attempt to abandon inside a managed backup root.
	if err := s.CheckCopyTargetOverlapPassive(base); err != nil {
		return err
	}
	ctx := context.Background()
	// Acquire Tier-1 LOCK_EX directly on base (the parent namespace of .<id>.incomplete),
	// then remove ONLY the verified non-symlink incomplete directory via descriptor-anchored syscalls.
	parentFD, _, releaseParent, err := acquireParentNamespaceLock(ctx, base, true, false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	defer releaseParent()

	_, st, err := fstatAtNoFollow(parentFD, incompleteName)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return domain.ErrInvalidTarget
	}
	dirFD, _, _, err := openDirAt(parentFD, incompleteName)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := removeDirChildrenAnchored(ctx, dirFD, nil); err != nil {
		_ = unix.Close(dirFD)
		return err
	}
	_ = unix.Close(dirFD)
	if err := unix.Unlinkat(parentFD, incompleteName, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	return fsyncFD(parentFD)
}
