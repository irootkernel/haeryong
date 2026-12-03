package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

func gitRealpath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	fd, err := unix.Open(resolved, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	defer unix.Close(fd)
	// F_GETPATH presents the firmlink name by default. An explicit walk
	// through the Data mount instead retains that mount in libc realpath.
	const dataMount = "/System/Volumes/Data"
	command := unix.F_GETPATH
	if len(resolved) >= len(dataMount) && strings.EqualFold(resolved[:len(dataMount)], dataMount) &&
		(len(resolved) == len(dataMount) || resolved[len(dataMount)] == '/') {
		var volume unix.Statfs_t
		if err := unix.Fstatfs(fd, &volume); err != nil {
			return "", err
		}
		if unix.ByteSliceToString(volume.Mntonname[:]) == dataMount {
			command = unix.F_GETPATH_NOFIRMLINK
		}
	}
	var name [unix.PathMax]byte
	_, _, code := unix.Syscall(unix.SYS_FCNTL, uintptr(fd), uintptr(command), uintptr(unsafe.Pointer(&name[0])))
	runtime.KeepAlive(&name)
	if code != 0 {
		return "", code
	}
	if name[0] != '/' {
		return "", os.ErrInvalid
	}
	return unix.ByteSliceToString(name[:]), nil
}
