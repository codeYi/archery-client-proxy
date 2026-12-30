package mcpbridge

import (
	"os"

	"golang.org/x/sys/unix"
)

func sameUser(fd int) bool {
	u, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	return err == nil && int(u.Uid) == os.Geteuid()
}
