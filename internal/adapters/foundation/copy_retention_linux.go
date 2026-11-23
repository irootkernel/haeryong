//go:build linux

package foundation

import (
	"errors"

	"golang.org/x/sys/unix"
)

func renameNoReplaceAt(oldDirFD int, oldName string, newDirFD int, newName string) error {
	err := unix.Renameat2(oldDirFD, oldName, newDirFD, newName, unix.RENAME_NOREPLACE)
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.EEXIST) {
		return ErrCustodyPathExists
	}
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		return ErrUnsupportedFSNoReplace
	}
	return err
}

func checkSupportedLocalBackupFS(dirFD int) error {
	var st unix.Statfs_t
	if err := unix.Fstatfs(dirFD, &st); err != nil {
		return ErrDestinationUncontrolled
	}
	switch uint64(st.Type) {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC, unix.TMPFS_MAGIC, unix.F2FS_SUPER_MAGIC:
	default:
		return ErrDestinationUncontrolled
	}
	for _, attr := range []string{"system.posix_acl_access", "system.posix_acl_default"} {
		if n, err := unix.Fgetxattr(dirFD, attr, nil); err == nil && n > 0 {
			return ErrDestinationUncontrolled
		}
	}
	return nil
}
