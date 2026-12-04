package main

// Closing a descriptor and starting the process: the two platform facts the bridge needs
// that Go does not spell the same way on every OS.

// syscallClose releases a file descriptor the engine did not take.
//
// It lives behind a build tag because the call is a syscall: on Android it is close(2) on
// a number the VpnService detached, and on a workstation the same number belongs to
// something else entirely, so a shared implementation would close a file the host test
// still needs.
func syscallClose(fd int) error { return closeFD(fd) }
