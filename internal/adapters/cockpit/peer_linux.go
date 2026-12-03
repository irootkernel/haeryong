package cockpit

import "golang.org/x/sys/unix"

const socketPathLimit = 107

func socketPeerUID(fd int) (uint32, error) {
	credential, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0, err
	}
	return credential.Uid, nil
}
