//go:build !windows

package ipcclient

import (
	"context"
	"errors"
	"net"
	"time"
)

const defaultDialTimeout = 3 * time.Second

func DialPipe(_ context.Context, _ string, _ time.Duration) (net.Conn, error) {
	return nil, errors.New("ipc: Windows Named Pipe is only supported on windows")
}

func ListenLocalTestPipe(_ string) (net.Listener, error) {
	return nil, errors.New("ipc: Windows Named Pipe is only supported on windows")
}
