//go:build !windows

package service

// The non-Windows half of the process watcher and the pipe.
//
// Vane targets Windows and Android, and the Tauri shell runs only on Windows. These
// stubs exist so the package still compiles on a machine being used to work on the
// frontend elsewhere, and so `go vet ./...` stays meaningful there. Every entry point
// says plainly that it is unimplemented rather than pretending to work.

import (
	"errors"
	"time"
)

// ErrUnsupported is what a non-Windows build returns.
//
// Exported because a caller checking "can this machine do TUN" wants to tell "not
// implemented" apart from "installed but not running".
var ErrUnsupported = errors.New("service: only implemented on Windows")

// windowsOnlyWatcher is the non-Windows process watcher: it cannot watch.
type windowsOnlyWatcher struct{}

// newProcessWatcher returns a watcher that refuses.
func newProcessWatcher() CallerWatcher { return windowsOnlyWatcher{} }

// WatchExit refuses rather than returning a channel that never fires, so a caller
// notices at startup instead of after a crash it cannot see.
func (windowsOnlyWatcher) WatchExit(uint32) (<-chan struct{}, error) {
	return nil, ErrUnsupported
}

// Listen is the non-Windows pipe server: there is no named pipe, so it refuses.
func Listen(_ string, _ string) (Listener, error) { return nil, ErrUnsupported }

// Dial is the non-Windows pipe client.
func Dial(_ string, _ time.Duration) (Conn, error) { return nil, ErrUnsupported }
