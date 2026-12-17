package docker

import "golang.org/x/sys/unix"

// peerUser is the user of the process at the other end of a connected
// unix socket, as the kernel gives it (LOCAL_PEERCRED): no cgo.
func peerUser(fd uintptr) (int, error) {
	cred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return 0, err
	}

	return int(cred.Uid), nil
}
