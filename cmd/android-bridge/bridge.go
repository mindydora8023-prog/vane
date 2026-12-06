package main

// The bridge: one long-lived object that owns the app, the API server and the
// engine, and a thin set of functions the Kotlin side calls.
//
// The shape is chosen by what the phone needs rather than by what is convenient:
//
//	Booting the core without the VPN is a first-class state. `bindService` starts the
//	core so the UI can read the snapshot, pick a node and edit rules before the user has
//	granted VPN permission - and the API has to answer in that state, with takeover off.
//
//	Turning the VPN on does not restart the API. The descriptor changes what the engine
//	does, not where the UI talks to it: runtime.json, the token and the WebSocket
//	subscribers all survive, so a connected UI sees routes change rather than the core
//	disappearing and coming back.
//
//	Shutdown is explicit and idempotent. Android kills the :vpn process without warning
//	often enough that a teardown which assumed one call would leak a notification, a
//	socket or a cache file.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/platform"
)

// Version is reported by the API and by the Android shell.
//
// It is not the mihomo version: this is Vane's own build string, and the engine's version
// is visible from the controller. A phone that shows one number should show the one the
// user installed.
var Version = "0.0.0-dev"

// Bridge owns one run.
type Bridge struct {
	mu sync.Mutex

	app *app.App
	srv *api.Server

	// dataDir and assetsDir are kept so a torn-down bridge can be rebuilt.
	dataDir   string
	assetsDir string

	// tunFd is the descriptor the VPN is currently using, or 0.
	//
	// It is read by the compiler through a function on every start and reload, so the
	// value has to be readable without the bridge's own lock - hence the mutex here and
	// the small accessor below.
	tunFd int
	// lastErr is the reason the last operation failed, for the Binder to report.
	lastErr string
	// dns is the resolver list the platform last reported, joined for the UI.
	dns string

	driver *EmbeddedDriver
}

// NewBridge returns a bridge with nothing started.
func NewBridge() *Bridge { return &Bridge{} }

// defaultBridge is the singleton the JNI layer drives.
var defaultBridge = NewBridge()

// Init opens the store, starts the core and serves the local API.
//
// protect and resolvePkg are the platform callbacks; both may be nil, in which case the
// engine runs without them and the VPN cannot be started - which is the honest state for
// a test or a desktop build.
func (b *Bridge) Init(dataDir, assetsDir string, protect ProtectFunc, resolvePkg PackageResolverFunc) error {
	return b.init(dataDir, assetsDir, protect, resolvePkg, nil)
}

// InitWithKeystore is Init with the platform's secret storage supplied.
//
// protectSecret and unprotectSecret are answered by the Android Keystore, and only by the
// :vpn process: the UI process never holds the key and never decrypts a credential. They
// are separate from Init rather than an extra parameter so a workstation test can still
// start a bridge without inventing a Keystore, and so a missing callback is a visible
// compile-time omission at the one call site that has one.
func (b *Bridge) InitWithKeystore(dataDir, assetsDir string, protect ProtectFunc,
	resolvePkg PackageResolverFunc, protectSecret, unprotectSecret SecretTransformFunc) error {
	return b.init(dataDir, assetsDir, protect, resolvePkg, keystoreSecretBox{
		protect:   protectSecret,
		unprotect: unprotectSecret,
	})
}

// init is the one implementation; both entry points differ only in the secret box.
func (b *Bridge) init(dataDir, assetsDir string, protect ProtectFunc,
	resolvePkg PackageResolverFunc, box platform.SecretBox) error {
	b.mu.Lock()
	if b.app != nil {
		b.mu.Unlock()
		return errors.New("vane: the bridge is already initialised")
	}
	b.dataDir = dataDir
	b.assetsDir = assetsDir
	b.lastErr = ""
	b.mu.Unlock()

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return b.record(fmt.Errorf("vane: create the data directory: %w", err))
	}

	driver := NewEmbeddedDriver()
	driver.SetHooks(protect, resolvePkg)

	logger := log.New(os.Stderr, "vane-android: ", log.LstdFlags)

	a, err := app.New(app.Options{
		DataDir:   dataDir,
		AssetsDir: assetsDir,
		// Android has no WinINet and no system-wide proxy setting: the VPN is the only
		// way traffic reaches the core, and a no-op backend says so in the snapshot.
		NoSystemProxy: true,
		Version:       Version,
		Log:           logger,
		Driver:        driver,
		// The platform is named because the snapshot reports what it can do, and
		// because the takeover method is normalised to the VPN at construction.
		Platform:  "android",
		SecretBox: box,
		TUNFileDescriptor: func() int {
			b.mu.Lock()
			defer b.mu.Unlock()
			return b.tunFd
		},
		// The snapshot's takeover switch must mirror the live descriptor, not the stored
		// flag: a killed process leaves local.json saying true with no device behind it.
		TunnelActive: b.IsVPNRunning,
	})
	if err != nil {
		return b.record(fmt.Errorf("vane: open the app: %w", err))
	}

	// A process start has no tunnel. If the app was killed while the VPN was on, the stored
	// takeover flag is still true but no descriptor exists, and compiling with it would ask
	// the engine for a TUN it was never handed. Clear it before the first compile so both
	// the engine and the snapshot start from the truth, not a stale claim.
	if err := a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = false
		c.TakeoverMethod = config.TakeoverTUN
		return nil
	}); err != nil {
		return b.record(fmt.Errorf("vane: reset the stored takeover at start: %w", err))
	}

	startCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := a.Start(startCtx); err != nil {
		return b.record(fmt.Errorf("vane: start: %w", err))
	}

	// From here on the engine is live, so every failure has to undo it. A half-built
	// bridge that leaves the controller listening is worse than no bridge: the Binder
	// reports a start failure while a process keeps a port and a TUN-less engine alive,
	// and the next init in the same process then fights the first one.
	teardown := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = a.Shutdown(ctx)
	}

	token := app.NewToken()
	srv, err := api.NewServer(a, a.Monitor(), token)
	if err != nil {
		teardown()
		return b.record(fmt.Errorf("vane: build the API server: %w", err))
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		teardown()
		return b.record(fmt.Errorf("vane: listen: %w", err))
	}
	if err := a.PublishRuntime(srv.Addr(), token); err != nil {
		ctx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = srv.Close(ctx)
		closeCancel()
		teardown()
		return b.record(fmt.Errorf("vane: publish runtime: %w", err))
	}

	b.mu.Lock()
	b.app = a
	b.srv = srv
	b.driver = driver
	b.mu.Unlock()
	return nil
}

// record stores the reason and returns it, so a failure is reported once at the call site
// and still available to a later Binder call.
func (b *Bridge) record(err error) error {
	b.mu.Lock()
	b.lastErr = err.Error()
	b.mu.Unlock()
	return err
}

// StartVPN hands a TUN descriptor to the engine.
//
// The descriptor is owned by the platform's VpnService. If the engine fails before it
// takes the descriptor, the bridge closes it: a descriptor left open keeps the VPN
// interface up, which is a phone whose traffic goes to a device nothing reads.
func (b *Bridge) StartVPN(tunFd int) error {
	if tunFd <= 0 {
		return b.record(fmt.Errorf("vane: %d is not a TUN descriptor", tunFd))
	}

	b.mu.Lock()
	a := b.app
	already := b.tunFd > 0
	b.mu.Unlock()

	// The descriptor is handed over by VpnService, which has already made it the
	// tunnel's reader. Every path that does not reach the engine must close it, or the
	// operating system keeps a TUN interface whose reader nobody holds: traffic is
	// routed into it and the phone goes dark until the interface is torn down.
	if a == nil {
		closeDescriptor(tunFd)
		return b.record(errors.New("vane: the bridge is not initialised"))
	}
	if already {
		closeDescriptor(tunFd)
		return b.record(errors.New("vane: the VPN is already running"))
	}

	// The store is the source of truth for what the next compile should do, so the
	// takeover flags are written before the engine is restarted. Writing them after would
	// compile a config that still says "no TUN" and hand it a descriptor it ignores.
	//
	// The method is the VPN's own, never "system-proxy": Android has no system proxy,
	// and a local.json left behind by a desktop run must not make the phone's snapshot
	// claim otherwise.
	if err := a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = true
		c.TakeoverMethod = config.TakeoverTUN
		return nil
	}); err != nil {
		closeDescriptor(tunFd)
		return b.record(fmt.Errorf("vane: record the takeover for the VPN: %w", err))
	}

	b.mu.Lock()
	b.tunFd = tunFd
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := a.RestartEngine(ctx); err != nil {
		b.mu.Lock()
		b.tunFd = 0
		drv := b.driver
		b.mu.Unlock()
		// Close tunFd only if the driver did not already hand ownership to sing_tun/executor,
		// preventing a double-close fdsan abort on Android 11+.
		if drv == nil || !drv.LastApplyClaimedTUN() {
			closeDescriptor(tunFd)
		}
		// And the takeover flag goes back, so the next compile does not claim a TUN that
		// is not there. The method stays the VPN: this platform has no other mechanism,
		// and writing "system-proxy" here is what made the stopped snapshot lie.
		_ = a.Store().UpdateLocal(func(c *config.LocalConfig) error {
			c.TakeoverEnabled = false
			c.TakeoverMethod = config.TakeoverTUN
			return nil
		})
		return b.record(fmt.Errorf("vane: start the VPN: %w", err))
	}
	return nil
}

// closeDescriptor releases a descriptor the engine did not take.
func closeDescriptor(fd int) {
	// Closing a raw descriptor has no Go wrapper on Android; a failed close is not
	// actionable here, and the process exits without leaking anything the kernel will
	// not reclaim.
	_ = syscallClose(fd)
}

// StopVPN turns the engine back into a plain in-process core.
//
// The API stays up. That is the difference between stopping the VPN and shutting down,
// and it is what lets the UI show "VPN off" rather than failing to connect at all.
func (b *Bridge) StopVPN() error {
	b.mu.Lock()
	a := b.app
	had := b.tunFd > 0
	b.tunFd = 0
	b.mu.Unlock()

	if a == nil {
		return b.record(errors.New("vane: the bridge is not initialised"))
	}

	// Clear the persisted takeover even when no descriptor is held. A stale "true" left by
	// a killed process is exactly what made the switch stick on: the only writer that turns
	// it off is here, and skipping it when tunFd==0 left the fact and the flag permanently
	// disagreeing, so a tap on the switch could never clear it.
	stale := a.Store().Local().TakeoverEnabled
	if !had && !stale {
		return nil
	}

	if err := a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = false
		c.TakeoverMethod = config.TakeoverTUN
		return nil
	}); err != nil {
		return b.record(fmt.Errorf("vane: record the takeover for the VPN: %w", err))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := a.RestartEngine(ctx); err != nil {
		return b.record(fmt.Errorf("vane: stop the VPN: %w", err))
	}
	return nil
}

// MarkVPNStopped records that the tunnel is not running, without requiring a descriptor.
//
// The VpnService calls it when establish() returns null, when a rebuild fails and when the
// VPN is revoked: those paths never reach nativeStopVpn (there is no descriptor to stop),
// yet the stored takeover flag is what the switch and the snapshot read. It drops the
// descriptor, clears the flag, records the reason so it is observable, and brings the
// engine back to a plain in-process core. Idempotent.
func (b *Bridge) MarkVPNStopped(reason string) error {
	b.mu.Lock()
	a := b.app
	b.tunFd = 0
	if strings.TrimSpace(reason) != "" {
		b.lastErr = reason
	}
	b.mu.Unlock()

	if a == nil {
		return b.record(errors.New("vane: the bridge is not initialised"))
	}

	if err := a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		c.TakeoverEnabled = false
		c.TakeoverMethod = config.TakeoverTUN
		return nil
	}); err != nil {
		return b.record(fmt.Errorf("vane: record the stopped takeover: %w", err))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := a.RestartEngine(ctx); err != nil {
		return b.record(fmt.Errorf("vane: restart the engine after the tunnel stopped: %w", err))
	}
	return nil
}

// UpdateNetworks pushes the platform's resolvers into the engine.
//
// dnsCSV is a comma or whitespace separated list of addresses, as Android reports them.
// An empty list is a real answer - a network with no resolvers - and is passed through
// rather than skipped, so the engine stops using the previous network's servers.
func (b *Bridge) UpdateNetworks(dnsCSV string) error {
	b.mu.Lock()
	a := b.app
	b.mu.Unlock()
	if a == nil {
		return b.record(errors.New("vane: the bridge is not initialised"))
	}

	addresses := splitList(dnsCSV)
	b.mu.Lock()
	b.dns = strings.Join(addresses, ",")
	b.mu.Unlock()

	updateSystemDNS(addresses)
	return nil
}

// splitList turns a separated list into addresses, dropping blanks and duplicates.
//
// Duplicates are dropped because a phone reports the same resolver on several networks,
// and a repeated entry is a duplicate query on every cache miss.
func splitList(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	seen := make(map[string]bool, len(fields))
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" || seen[field] {
			continue
		}
		seen[field] = true
		out = append(out, field)
	}
	return out
}

// APIEndpoint is where the local API listens, without a scheme.
func (b *Bridge) APIEndpoint() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.srv == nil {
		return ""
	}
	return b.srv.Addr()
}

// APIToken is the bearer token the API requires.
func (b *Bridge) APIToken() string {
	b.mu.Lock()
	a := b.app
	b.mu.Unlock()
	if a == nil {
		return ""
	}
	_, token := a.APIEndpoint()
	return token
}

// IsVPNRunning reports whether a descriptor is in use.
func (b *Bridge) IsVPNRunning() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tunFd > 0
}

// LastError is the reason the last operation failed, "" when it did not.
func (b *Bridge) LastError() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastErr
}

// UnderlyingDNS is the resolver list the platform last reported.
func (b *Bridge) UnderlyingDNS() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dns
}

// Shutdown stops the engine, the API and the runtime file.
//
// It is safe to call twice: Android revokes a VPN and then destroys the service, and a
// teardown that errored on the second call would leave the caller's error handling to
// decide whether the first one worked.
func (b *Bridge) Shutdown() error {
	b.mu.Lock()
	a := b.app
	srv := b.srv
	b.app = nil
	b.srv = nil
	b.tunFd = 0
	b.mu.Unlock()

	if a == nil && srv == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var firstErr error
	if srv != nil {
		if err := srv.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if a != nil {
		if err := a.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return b.record(firstErr)
	}
	return nil
}

// protoNumber maps a network name to the protocol number the Kotlin resolver expects.
//
// It lives here rather than beside the JNI entry points because the number is part of
// the contract between the two layers, and a test that ran only on Android could not
// check it: the mapping is the one thing about the resolver that can silently be wrong
// in a way that reports every connection as unknown.
func protoNumber(network string) int {
	if network == "udp" {
		return 17
	}
	return 6
}
