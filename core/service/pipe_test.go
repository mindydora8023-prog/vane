package service

// An in-memory Conn, for the tests that prove the request loop.
//
// It is a net.Pipe wrapped to satisfy Conn: the loop has no platform branch, so the test
// that proves it should not need one either. The real pipe is exercised separately by
// the Windows-only test.

import (
	"net"
	"time"
)

// netConn adapts a net.Conn to Conn.
type netConn struct {
	net.Conn
}

// SetDeadline passes through to the underlying connection.
func (c netConn) SetDeadline(deadline time.Time) error { return c.Conn.SetDeadline(deadline) }

// netPipe returns two connected ends.
func netPipe(t interface {
	Helper()
	Fatalf(string, ...any)
}) (server, client Conn) {
	a, b := net.Pipe()
	// A generous deadline: the test is about the protocol, not about timing, and a
	// short one turns a slow machine into a flaky test.
	deadline := time.Now().Add(10 * time.Second)
	_ = a.SetDeadline(deadline)
	_ = b.SetDeadline(deadline)

	t.Helper()
	return netConn{a}, netConn{b}
}
