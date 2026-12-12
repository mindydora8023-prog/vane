//go:build linux || android

package androidbind

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

const tunIfReqSize = unix.IFNAMSIZ + 64

func queryTunInterfaceName(fd int) (string, error) {
	var ifr [tunIfReqSize]byte
	_, _, errno := unix.Syscall(
		unix.SYS_IOCTL,
		uintptr(fd),
		uintptr(unix.TUNGETIFF),
		uintptr(unsafe.Pointer(&ifr[0])),
	)
	if errno != 0 && errno != syscall.Errno(0) {
		return "", fmt.Errorf("ioctl TUNGETIFF: %w", errno)
	}
	return unix.ByteSliceToString(ifr[:]), nil
}
