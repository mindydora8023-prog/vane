package main

// The embedded driver: mihomo linked into the process, behind the same Driver interface
// the Windows process driver satisfies.
//
// Three things make an embedded engine different from a spawned one, and each is a line of
// code here plus a comment saying why:
//
//	It has no executable, so a "start" is a config applied to this process rather than a
//	child spawned. The work directory has to be set on mihomo's own path package first,
//	or every relative provider path resolves against a directory that does not exist.
//
//	Its controller is a real HTTP server on loopback, started by the config. That is
//	deliberate: the UI, the CLI and the MCP bridge all speak to the controller, and an
//	in-process shortcut would mean a second implementation of every read.
//
//	On Android the cmfa build puts the controller in "embed mode", which disables the
//	endpoints that would let a client rewrite the config behind the app's back. Vane is
//	the app, and its own UI drives mode and policy through those endpoints, so embed mode
//	is switched off before the first apply.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/metacubex/mihomo/component/dialer"
	"github.com/metacubex/mihomo/component/process"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/hub/route"
	"github.com/metacubex/mihomo/listener"
	"github.com/metacubex/mihomo/tunnel"

	"github.com/vane-proxy/vane/core/engine"
)

// ProtectFunc asks the platform to keep a socket out of the tunnel.
//
// It is called for every outbound socket the engine opens, and it must answer for the
// socket it is given: a socket that is not protected is routed back into the TUN device,
// which is how an embedded engine ends up in an infinite loop and takes the phone's
// networking down with it.
type ProtectFunc func(fd int) bool

// PackageResolverFunc maps a connection to the app that owns it.
//
// The addresses arrive as strings because that is the only shape that crosses the JNI
// boundary safely. An empty answer means "unknown", which mihomo reports as not found
// rather than as an empty package name.
type PackageResolverFunc func(network, srcIP string, srcPort int, dstIP string, dstPort int) string

// EmbeddedDriver runs mihomo in this process.
type EmbeddedDriver struct {
	mu sync.Mutex
	// running is set after a config was applied and the controller answered.
	running bool
	info    engine.RunningInfo
	// workDir is the engine's own directory, set on mihomo's path package each start
	// because it is global there.
	workDir string
	// protect and resolvePkg are the platform hooks, installed once.
	protect    ProtectFunc
	resolvePkg PackageResolverFunc
	// tunClaimed tracks whether the most recent applyConfig handed a TUN FD to mihomo.
	tunClaimed atomic.Bool
}

// LastApplyClaimedTUN reports whether the last Start handed the TUN descriptor to mihomo.
func (d *EmbeddedDriver) LastApplyClaimedTUN() bool { return d.tunClaimed.Load() }

// NewEmbeddedDriver returns a driver with no hooks installed.
func NewEmbeddedDriver() *EmbeddedDriver { return &EmbeddedDriver{} }

// SetHooks installs the platform callbacks.
//
// It must be called before the first Start: mihomo reads both hooks at the moment a
// socket or a connection is made, so installing them after the engine is up would leave
// the first connections unprotected.
func (d *EmbeddedDriver) SetHooks(protect ProtectFunc, resolvePkg PackageResolverFunc) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.protect = protect
	d.resolvePkg = resolvePkg

	if protect != nil {
		dialer.DefaultSocketHook = func(_, _ string, conn syscall.RawConn) error {
			var denied bool
			// Control runs while the socket is being created, before it is connected.
			// Protecting it there is the only moment the platform will accept the call.
			if err := conn.Control(func(fd uintptr) {
				denied = !protect(int(fd))
			}); err != nil {
				return err
			}
			if denied {
				// Closing the socket is the honest outcome: letting it through would
				// send the engine's own traffic back into its own tunnel.
				return errors.New("vane: the platform refused to protect an outbound socket")
			}
			return nil
		}
	}

	if resolvePkg != nil {
		process.DefaultPackageNameResolver = func(metadata *C.Metadata) (string, error) {
			name := resolvePkg(
				metadata.NetWork.String(),
				metadata.SrcIP.String(), int(metadata.SrcPort),
				metadata.DstIP.String(), int(metadata.DstPort),
			)
			if name == "" {
				return "", process.ErrNotFound
			}
			return name, nil
		}
	}
}

// Start applies a config and waits for its controller.
func (d *EmbeddedDriver) Start(ctx context.Context, cfg engine.RunConfig) (engine.RunningInfo, error) {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		// A second start without a stop is not a lifecycle the app uses, and applying a
		// second config over a live one is how two engines end up sharing a TUN device.
		return engine.RunningInfo{}, errors.New("vane: the embedded engine is already running")
	}
	workDir := cfg.WorkDir
	d.mu.Unlock()
	d.tunClaimed.Store(false)

	claimedTUN, err := d.applyConfig(workDir, cfg.ConfigBytes, cfg.ControllerAddr, cfg.ControllerSecret)
	if err != nil {
		return engine.RunningInfo{}, err
	}
	if claimedTUN && !listener.GetTunConf().Enable {
		shutdownEmbeddedListeners()
		return engine.RunningInfo{}, errors.New("vane: the embedded TUN interface did not start")
	}

	// The controller is an HTTP server the apply started. Waiting for it here is what
	// makes a returned RunningInfo a usable one: the caller's next call is usually a
	// proxy lookup, and a 502 because the listener had not bound yet is a bug that looks
	// like a network problem.
	controller := engine.NewController(cfg.ControllerAddr, cfg.ControllerSecret)
	if _, err := controller.WaitForController(ctx, 15*time.Second); err != nil {
		// Shut down the half-started engine so its listeners and claimed TUN FD are
		// torn down cleanly instead of running orphaned in-process.
		shutdownEmbeddedListeners()
		return engine.RunningInfo{}, fmt.Errorf("vane: the embedded controller did not answer: %w", err)
	}

	info := engine.RunningInfo{
		ControllerEndpoint: cfg.ControllerAddr,
		ControllerSecret:   cfg.ControllerSecret,
		PID:                0, // in-process: there is no child to name
		Mode:               cfg.Mode,
		StartedAt:          time.Now(),
	}
	d.mu.Lock()
	d.running = true
	d.info = info
	d.workDir = workDir
	d.mu.Unlock()
	return info, nil
}

// applyConfig sets the engine's home, unlocks the controller and applies the document.
func (d *EmbeddedDriver) applyConfig(workDir string, configBytes []byte, controllerAddr, secret string) (bool, error) {
	if workDir != "" {
		// mihomo resolves a provider's relative path against its home directory, which
		// is a process global. Setting it per apply is what lets a test and a phone use
		// different directories in the same binary.
		C.SetHomeDir(workDir)
	}

	// The Android build turns embed mode on at init, which disables the endpoints that
	// rewrite configs. Vane's own UI uses them - the mode switch is a PATCH - so embed
	// mode is turned off before the first apply. It is idempotent, so a second apply
	// costs a store.
	route.SetEmbedMode(false)

	parsed, err := executor.ParseWithBytes(configBytes)
	if err != nil {
		return false, fmt.Errorf("vane: the compiled config did not parse: %w", err)
	}
	// The controller address and secret are the caller's, not the document's: a document
	// written by an imported provider could otherwise move the controller to a port
	// nobody knows, or leave it open.
	if controllerAddr != "" {
		parsed.Controller.ExternalController = controllerAddr
	}
	if secret != "" {
		parsed.Controller.Secret = secret
	}

	claimedTUN := parsed.General != nil && parsed.General.Tun.Enable && parsed.General.Tun.FileDescriptor > 0
	if claimedTUN {
		d.tunClaimed.Store(true)
	}
	hub.ApplyConfig(parsed)
	return claimedTUN, nil
}

// Reload applies a new config without replacing the controller.
func (d *EmbeddedDriver) Reload(ctx context.Context, configBytes []byte) error {
	d.mu.Lock()
	running := d.running
	workDir := d.workDir
	addr := d.info.ControllerEndpoint
	secret := d.info.ControllerSecret
	d.mu.Unlock()

	if !running {
		return engine.ErrNotRunning
	}

	parsed, err := executor.ParseWithBytes(configBytes)
	if err != nil {
		return fmt.Errorf("vane: the reloaded config did not parse: %w", err)
	}
	// The controller keeps its address across a reload, so a connected UI does not have
	// to rediscover it - which is the whole reason a reload exists instead of a restart.
	if addr != "" {
		parsed.Controller.ExternalController = addr
	}
	if secret != "" {
		parsed.Controller.Secret = secret
	}
	C.SetHomeDir(workDir)
	executor.ApplyConfig(parsed, true)
	return nil
}

// Stop shuts the engine down. Stopping a stopped engine is not an error.
func (d *EmbeddedDriver) Stop(ctx context.Context) error {
	d.mu.Lock()
	wasRunning := d.running
	d.running = false
	d.info = engine.RunningInfo{}
	d.mu.Unlock()

	if !wasRunning {
		return nil
	}
	shutdownEmbeddedListeners()
	return nil
}

func shutdownEmbeddedListeners() {
	executor.Shutdown()
	listener.ReCreateMixed(0, tunnel.Tunnel)
	listener.ReCreateHTTP(0, tunnel.Tunnel)
	listener.ReCreateSocks(0, tunnel.Tunnel)
	listener.PatchInboundListeners(nil, tunnel.Tunnel, true)
	route.ReCreateServer(&route.Config{})
}

// Status reports the engine without changing it.
func (d *EmbeddedDriver) Status(ctx context.Context) (engine.DriverStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.running {
		return engine.DriverStatus{}, nil
	}
	return engine.DriverStatus{
		Running:            true,
		PID:                0,
		Mode:               d.info.Mode,
		ControllerEndpoint: d.info.ControllerEndpoint,
		StartedAt:          d.info.StartedAt,
	}, nil
}
