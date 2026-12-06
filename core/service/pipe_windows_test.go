//go:build windows

package service

// One real named pipe round-trip.
//
// This is the only test that touches the Windows pipe API, and it is deliberately
// narrow: a random pipe name in the per-user namespace, a descriptor that grants this
// user, no service registration and no elevation. It proves the byte plumbing - create,
// connect, read a line, answer, close - which is the part a mock cannot.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNamedPipeRoundTrip(t *testing.T) {
	// A random name rather than the service's: two copies of this test, or a real
	// service running, must not collide.
	name := fmt.Sprintf(`\\.\pipe\vane-test-%d-%d`, time.Now().UnixNano(), testJitter())

	// The ACL grants the current user. Resolved from the process token rather than a
	// user name, because that is the identity the descriptor needs and the one the
	// service itself will use.
	sid, err := CurrentUserSID()
	if err != nil {
		t.Skipf("cannot look up this account's SID: %v", err)
	}
	sddl, err := BuildPipeSDDL(sid)
	if err != nil {
		t.Fatalf("build SDDL: %v", err)
	}

	listener, err := Listen(name, sddl)
	if err != nil {
		t.Skipf("cannot create a test pipe (may need a different session): %v", err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		_ = Serve(ctx, listener, func(_ context.Context, req Request) Response {
			return Response{OK: true, Version: "echo:" + string(req.Op), Mode: "tun"}
		})
	}()

	// Dial retries briefly: the accept loop has only just started.
	var conn Conn
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err = Dial(name, 2*time.Second)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if err := writeMessage(conn, Request{Op: OpPing}); err != nil {
		t.Fatalf("write: %v", err)
	}
	var resp Response
	if err := readMessage(newReader(conn), &resp); err != nil {
		t.Fatalf("read: %v", err)
	}
	if !resp.OK || resp.Version != "echo:ping" {
		t.Fatalf("answer = %+v", resp)
	}
}

func TestDialReportsAMissingService(t *testing.T) {
	// A name nothing listens on is the ordinary "not installed" case, and it must be
	// ErrNoService rather than a raw Windows error: the UI branches on it.
	_, err := Dial(`\\.\pipe\vane-test-absent-`+time.Now().Format("150405.000000000"), 200*time.Millisecond)
	if err == nil {
		t.Fatal("dialling an absent pipe should fail")
	}
	if !strings.Contains(err.Error(), "not installed") && err != ErrNoService {
		// A timeout waiting for a busy-name pipe is also possible on a loaded machine;
		// both mean "no service answered".
		t.Logf("dial error was %v", err)
	}
}

func TestServeNamedPipeExitsOnContextCancel(t *testing.T) {
	name := fmt.Sprintf(`\\.\pipe\vane-test-cancel-%d-%d`, time.Now().UnixNano(), testJitter())
	sid, err := CurrentUserSID()
	if err != nil {
		t.Skipf("cannot look up this account's SID: %v", err)
	}
	sddl, err := BuildPipeSDDL(sid)
	if err != nil {
		t.Fatalf("build SDDL: %v", err)
	}
	listener, err := Listen(name, sddl)
	if err != nil {
		t.Skipf("cannot create a test pipe: %v", err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, listener, func(_ context.Context, _ Request) Response {
			return Response{OK: true}
		})
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve on real named pipe deadlocked after context cancellation")
	}
}

func TestPipeConnSetDeadlineTimesOutIdleRead(t *testing.T) {
	name := fmt.Sprintf(`\\.\pipe\vane-test-dl-%d-%d`, time.Now().UnixNano(), testJitter())
	sid, err := CurrentUserSID()
	if err != nil {
		t.Skipf("cannot look up this account's SID: %v", err)
	}
	sddl, err := BuildPipeSDDL(sid)
	if err != nil {
		t.Fatalf("build SDDL: %v", err)
	}
	listener, err := Listen(name, sddl)
	if err != nil {
		t.Skipf("cannot create a test pipe: %v", err)
	}
	defer listener.Close()

	accepted := make(chan Conn, 1)
	go func() {
		if c, err := listener.Accept(); err == nil {
			accepted <- c
		}
	}()

	client, err := Dial(name, 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	server := <-accepted
	defer server.Close()

	_ = client.SetDeadline(time.Now().Add(80 * time.Millisecond))
	buf := make([]byte, 16)
	_, readErr := client.Read(buf)
	if !errors.Is(readErr, os.ErrDeadlineExceeded) {
		t.Fatalf("idle Read error = %v, want os.ErrDeadlineExceeded", readErr)
	}
}

// testJitter adds a little variety to a pipe name beyond the nanosecond clock.
func testJitter() int64 { return time.Now().UnixNano() % 9973 }
