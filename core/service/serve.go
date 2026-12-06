package service

// serveConn answers one client. It is shared by both platforms, so the request loop is
// the same shape whatever carries the bytes.

import (
	"bufio"
	"context"
	"errors"
	"io"
	"time"
)

// connReadTimeout bounds how long a connection may sit idle.
//
// A caller that connects and then says nothing is a caller that is gone; holding the
// connection open costs a handle and, on a pipe, a thread. Two minutes is longer than
// any request here and short enough that a crash cleans up.
const connReadTimeout = 2 * time.Minute

type peerPIDProvider interface {
	ClientPID() (uint32, error)
}

// serveConn reads requests until the client closes or fails, one answer each.
func serveConn(ctx context.Context, conn Conn, handle func(context.Context, Request) Response) {
	defer conn.Close()

	reader := bufio.NewReader(conn)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// The deadline is per read, so a long-running start does not expire the
		// connection while the engine is coming up.
		_ = conn.SetDeadline(time.Now().Add(connReadTimeout))

		var req Request
		if err := readMessage(reader, &req); err != nil {
			if !errors.Is(err, io.EOF) {
				// A malformed request is answered rather than dropped, so the client gets
				// a reason instead of a closed pipe.
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				_ = writeMessage(conn, Response{OK: false, Error: err.Error()})
			}
			return
		}
		if req.Op == OpStart && req.CallerPID == 0 {
			if p, ok := conn.(peerPIDProvider); ok {
				if pid, err := p.ClientPID(); err == nil && pid != 0 {
					req.CallerPID = pid
				}
			}
		}

		// An explicit deadline for the answer as well: the request may have been cheap
		// and a client that stopped reading should not pin the goroutine.
		_ = conn.SetDeadline(time.Now().Add(connReadTimeout))
		if err := writeMessage(conn, handle(ctx, req)); err != nil {
			return
		}
	}
}
