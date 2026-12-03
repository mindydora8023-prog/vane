//go:build !windows

package platform

// UWP app containers are a Windows feature. Elsewhere the backend reports that it has
// none, so the UI shows "not supported" instead of an error.

// windowsLoopback is the non-Windows backend.
type windowsLoopback struct{}

// NewLoopbackBackend returns a backend that has nothing to report.
func NewLoopbackBackend() LoopbackBackend { return windowsLoopback{} }

// Supported is false: there are no app containers here.
func (windowsLoopback) Supported() bool { return false }

// Containers is empty.
func (windowsLoopback) Containers() ([]string, error) { return nil, nil }

// Exempted is empty.
func (windowsLoopback) Exempted() ([]string, error) { return nil, nil }

// Exempt refuses, rather than silently doing nothing and letting the UI claim success.
func (windowsLoopback) Exempt([]string) error { return errNoLoopback }
