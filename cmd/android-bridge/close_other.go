//go:build !(android || linux || darwin)

package main

// The Windows answer, for the host-side tests.
//
// There is no detached TUN descriptor on Windows: the engine creates its own device from
// a name. So the only thing this can be called with is a number a test invented, and
// closing it would close whatever handle happens to share the value. Doing nothing is the
// correct behaviour, and saying so here is better than a silent no-op somewhere else.

// closeFD does nothing on a platform that has no detached descriptors.
func closeFD(int) error { return nil }
