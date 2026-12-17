package docker

import "golang.org/x/sys/unix"

// peerUser is the user of the process at the other end of a connected
// unix socket, as the kernel gives it (SO_PEERCRED).
func peerUser(fd uintptr) (int, error) {
	cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0, err
	}

	return int(cred.Uid), nil
}
