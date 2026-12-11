//go:build !windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultDialTimeout = 5 * time.Second

func resolveUnixSocketPath(name string) string {
	trimmed := strings.TrimSpace(name)
	const winPrefix = `\\.\pipe\`
	if strings.HasPrefix(strings.ToLower(trimmed), winPrefix) {
		leaf := trimmed[len(winPrefix):]
		leaf = strings.NewReplacer(`\`, "-", `/`, "-").Replace(leaf)
		return filepath.Join(os.TempDir(), "vane-"+leaf+".sock")
	}
	return trimmed
}

type unixPipeListener struct {
	net.Listener
	sockPath string
}

func (l *unixPipeListener) Close() error {
	err := l.Listener.Close()
	_ = os.Remove(l.sockPath)
	return err
}

// ListenPipe listens on a Unix domain socket on non-Windows platforms so
// cross-platform builds (including GOOS=android) compile and test cleanly.
func ListenPipe(name, sddl string) (net.Listener, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("ipc: pipe name is required")
	}
	if strings.TrimSpace(sddl) == "" {
		return nil, errors.New("ipc: pipe SDDL security descriptor is required")
	}
	sockPath := resolveUnixSocketPath(name)
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("ipc: listen unix socket %s: %w", sockPath, err)
	}
	_ = os.Chmod(sockPath, 0o600)
	return &unixPipeListener{Listener: ln, sockPath: sockPath}, nil
}

// DialPipe connects to a Unix domain socket on non-Windows platforms.
func DialPipe(ctx context.Context, name string, timeout time.Duration) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("ipc: pipe name is required")
	}
	if timeout <= 0 {
		timeout = defaultDialTimeout
	}
	sockPath := resolveUnixSocketPath(name)
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "unix", sockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w (%s)", ErrDaemonUnavailable, sockPath)
		}
		return nil, err
	}
	return conn, nil
}
