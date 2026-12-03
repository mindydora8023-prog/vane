package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"

	"github.com/gorilla/websocket"
)

// dialStream connects to a controller websocket and pumps messages until the
// context ends or the peer closes.
//
// Vane needs one websocket dependency and only for this; the controller's own
// streams are how live traffic and log lines reach the UI without polling.
func dialStream(ctx context.Context, wsURL, secret string, fn StreamFunc) error {
	dialer := websocket.Dialer{
		Proxy:            nil, // never through the proxy this engine carries
		HandshakeTimeout: streamDialTimeout,
	}
	header := map[string][]string{}
	if secret != "" {
		// The token also goes in the query, which is what mihomo's own UI uses;
		// the header is the stricter of the two and both are accepted.
		header["Authorization"] = []string{"Bearer " + secret}
	}

	conn, resp, err := dialer.DialContext(ctx, wsURL, header)
	if err != nil {
		status := ""
		if resp != nil {
			status = " (HTTP " + resp.Status + ")"
		}
		return errors.New("engine: open stream: " + err.Error() + status)
	}
	defer conn.Close()

	// Closing the socket is what unblocks a read when the context ends; a
	// websocket read has no context of its own.
	var closeOnce sync.Once
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			closeOnce.Do(func() { conn.Close() })
		case <-stop:
		}
	}()
	defer closeOnce.Do(func() { close(stop) })

	for {
		_, message, readErr := conn.ReadMessage()
		if readErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// A closed peer is the normal end of a stream.
			if websocket.IsCloseError(readErr, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				return nil
			}
			return readErr
		}
		if len(message) == 0 {
			continue
		}
		if !json.Valid(message) {
			continue
		}
		if err := fn(json.RawMessage(message)); err != nil {
			return err
		}
	}
}

// isLoopback reports whether an address is a loopback address, so a caller can
// refuse to talk to anything else.
func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
