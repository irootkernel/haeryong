//go:build darwin

package foundation

import (
	"errors"
	"strings"

	"golang.org/x/sys/unix"
)

func renameNoReplaceAt(oldDirFD int, oldName string, newDirFD int, newName string) error {
	err := unix.RenameatxNp(oldDirFD, oldName, newDirFD, newName, unix.RENAME_EXCL)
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
	if st.Flags&unix.MNT_LOCAL == 0 {
		return ErrDestinationUncontrolled
	}
	// TE v3 delivery note: refuse Darwin volumes mounted with ignored ownership.
	if st.Flags&unix.MNT_IGNORE_OWNERSHIP != 0 {
		return ErrDestinationUncontrolled
	}
	fsType := strings.ToLower(unix.ByteSliceToString(st.Fstypename[:]))
	switch fsType {
	case "apfs", "hfs", "ufs", "tmpfs":
	default:
		return ErrDestinationUncontrolled
	}
	// Refuse destinations carrying observable extended security ACLs.
	if n, err := unix.Fgetxattr(dirFD, "com.apple.system.Security", nil); err == nil && n > 0 {
		return ErrDestinationUncontrolled
	}
	return nil
}
