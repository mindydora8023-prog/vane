//go:build android || linux || darwin

package main

// close(2) on the descriptor a VpnService handed over and the engine refused.
//
// The call is deliberately unconditional: a descriptor that is still open keeps the VPN
// interface up, and an interface nothing reads is a phone whose traffic disappears. A
// failed close is not actionable - the process is about to report the real error - so the
// answer is ignored rather than wrapped.

import "golang.org/x/sys/unix"

// closeFD closes an already-detached descriptor.
func closeFD(fd int) error {
	if fd <= 0 {
		return nil
	}
	return unix.Close(fd)
}
