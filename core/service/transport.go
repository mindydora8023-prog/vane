package service

// The two interfaces a pipe has to satisfy, plus the accept loop that is identical on
// both platforms.
//
// They live in an untagged file so `Listener`, `Conn` and `Serve` exist in every build:
// the Windows file supplies a real implementation and the other file supplies one that
// refuses to work, and the accept loop is shared.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// Listener is one accepted connection's source.
type Listener interface {
	// Accept blocks until a client connects or the listener closes. It returns io.EOF
	// or an error once the listener is closed.
	Accept() (Conn, error)
	// Close stops accepting.
	Close() error
}

// Conn is one pipe connection.
type Conn interface {
	io.Reader
	io.Writer
	io.Closer
	// SetDeadline bounds one read/write cycle.
	SetDeadline(time.Time) error
}

// Serve accepts connections until the listener closes, handing each to handle.
//
// One goroutine per connection: a request is a few hundred bytes and a caller waits for
// its answer, so there is nothing to gain from multiplexing and a slow client is
// isolated by its own deadline.
func Serve(ctx context.Context, listener Listener, handle func(context.Context, Request) Response) error {
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = listener.Close()
		case <-done:
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		conn, err := listener.Accept()
		if err != nil {
			// A closed listener or cancelled context is a normal shutdown.
			if errors.Is(err, io.EOF) || ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("service: accept: %w", err)
		}
		go serveConn(ctx, conn, handle)
	}
}
