// Package engine is the boundary between Vane's product logic and whatever
// actually runs mihomo.
//
// Nothing in this package imports mihomo. On Windows the engine is a separate
// mihomo.exe process, spawned either directly (system-proxy mode) or through
// vane-service (TUN mode). On Android it is mihomo linked into the app, driven
// in-process. Both shapes are reached through the same small Driver interface,
// so routing, providers, speed tests, sync and the UI never learn which one is
// underneath.
//
// Whatever the shape, the engine exposes mihomo's own controller on a loopback
// address, and both platforms talk to it with the same controller client
// (see controller.go). The Driver only covers the lifecycle: start, reload,
// stop, status.
package engine

import (
	"context"
	"errors"
	"time"
)

// Mode says how the engine receives traffic.
type Mode string

const (
	// ModeSystemProxy runs a normal engine whose local mixed port the system
	// proxy points at. No TUN device is involved.
	ModeSystemProxy Mode = "system-proxy"
	// ModeTUN runs the engine with a TUN device. This is the only mode in
	// which the exit lock can keep traffic from falling back to a direct
	// connection, so the UI must not claim full leak protection otherwise.
	ModeTUN Mode = "tun"
)

// ErrNotRunning is returned when a Driver is asked about an engine it has
// not started, or after it was stopped.
var ErrNotRunning = errors.New("engine: not running")

// ErrUnsupported is returned by a Driver that cannot serve a request in the
// shape it was asked (for example a reload without a controller).
var ErrUnsupported = errors.New("engine: unsupported")

// RunConfig is everything a Driver needs to bring the engine up. The config
// bytes are a complete mihomo configuration already compiled by the caller:
// the ports, controller address and secret in it are the caller's, and a
// Driver must not rewrite routing, DNS or rules inside them.
type RunConfig struct {
	// ConfigBytes is the compiled mihomo YAML.
	ConfigBytes []byte
	// WorkDir is where the engine keeps its own files (providers, rule sets,
	// logs). It must exist before Start is called.
	WorkDir string
	// ControllerAddr is the loopback address the controller listens on, as
	// host:port with an explicitly chosen port. Callers listen on :0 to pick
	// a free port first, then pass it here.
	ControllerAddr string
	// ControllerSecret is the bearer token the controller requires. It is
	// regenerated per run and lives only in memory and in runtime.json.
	ControllerSecret string
	// Mode tells the Driver whether a TUN device is wanted.
	Mode Mode
	// BinaryPath is the engine executable to run, for process-backed drivers
	// only. An in-process driver ignores it.
	BinaryPath string
}

// RunningInfo is what a Driver reports after a successful Start.
type RunningInfo struct {
	// ControllerEndpoint is the address the controller is reachable on,
	// without a scheme, e.g. "127.0.0.1:51321".
	ControllerEndpoint string
	// ControllerSecret is the token that endpoint requires.
	ControllerSecret string
	// PID is the engine's process id where it has one, 0 in-process.
	PID int
	// Mode is the mode the engine actually came up in. A Driver that could
	// not get a TUN device falls back to ModeSystemProxy and says so here.
	Mode Mode
	// StartedAt is when the engine came up.
	StartedAt time.Time
}

// DriverStatus describes a running engine without touching it.
type DriverStatus struct {
	Running bool
	PID     int
	Mode    Mode
	// ControllerEndpoint is empty when the engine has no reachable
	// controller, which a caller treats as a degraded engine.
	ControllerEndpoint string
	StartedAt          time.Time
	// LastError carries the reason an engine is not running when a caller
	// expected it to be, and is cleared on a successful start.
	LastError string
}

// Driver runs one engine. Implementations must be safe for concurrent use and
// must be idempotent enough that Stop after Stop, or Reload after Stop, returns
// ErrNotRunning rather than panicking.
type Driver interface {
	// Start brings the engine up and waits until its controller answers, so a
	// returned RunningInfo is a usable one. It returns an error rather than a
	// half-started engine.
	Start(ctx context.Context, cfg RunConfig) (RunningInfo, error)

	// Reload applies a new compiled config to a running engine without
	// restarting it, so existing connections survive. It returns
	// ErrNotRunning when nothing is up.
	Reload(ctx context.Context, configBytes []byte) error

	// Stop ends the engine and waits for it to go. It is not an error to
	// stop an engine that is already stopped.
	Stop(ctx context.Context) error

	// Status reports the current engine without changing it.
	Status(ctx context.Context) (DriverStatus, error)
}
