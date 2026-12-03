package service

// The supervisor is what the pipe handler actually calls.
//
// Its job is to be the only place that decides whether the elevated process runs
// something, and it makes three promises:
//
//  1. It runs only the engine inside its own directory, after the digest matches the
//     manifest. A request carries a config, never a path.
//  2. The engine dies with the caller. A core that crashed leaving a TUN device
//     pointing at a dead port is a machine with no network, so the caller's process
//     handle is watched and the engine is stopped when it closes.
//  3. Stopping is idempotent. A service that errors on "stop while stopped" makes every
//     retry path in the client have to know about the difference.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/vane-proxy/vane/core/engine"
)

// CallerWatcher reports when a process exits.
//
// It is an interface because the real implementation holds a Windows handle to another
// process, which a test cannot arrange for itself; a test supplies a channel it closes.
type CallerWatcher interface {
	// WatchExit closes the returned channel when the process exits, or immediately if
	// it already has. A pid of zero means "no caller to watch", which never fires.
	WatchExit(pid uint32) (<-chan struct{}, error)
}

// Config is how the supervisor is built.
type Config struct {
	// ServiceDir is the folder the service runs from. The engine must be inside
	// ServiceDir\resources\bin.
	ServiceDir string
	// ExpectedSHA256 is the engine digest the manifest records.
	ExpectedSHA256 string
	// Version is reported to clients.
	Version string
	// Driver starts the engine. The default is a process driver with a job object.
	Driver engine.Driver
	// Watcher watches the caller. The default is the Windows implementation.
	Watcher CallerWatcher
	// VerifyDigest is false only for a development run that has no manifest. It is a
	// deliberate hole, and the field's name says so: a production build never sets it.
	VerifyDigest bool
	// Log receives one line per lifecycle decision. Optional.
	Log func(format string, args ...any)
}

// Supervisor owns the engine the service runs.
type Supervisor struct {
	cfg Config

	mu sync.Mutex
	// running is the engine's current state, or nil.
	running *engine.RunningInfo
	// binarySHA256 is what was actually started.
	binarySHA256 string
	// lastError is the reason the engine is not running.
	lastError string
	// stopWatch cancels the caller watch for the current engine.
	stopWatch context.CancelFunc
	// startedAt is when the current engine came up.
	startedAt time.Time
}

// NewSupervisor builds a supervisor and its defaults.
func NewSupervisor(cfg Config) *Supervisor {
	if cfg.Driver == nil {
		cfg.Driver = engine.NewProcessDriver()
	}
	if cfg.Watcher == nil {
		cfg.Watcher = newProcessWatcher()
	}
	if cfg.Log == nil {
		cfg.Log = func(string, ...any) {}
	}
	return &Supervisor{cfg: cfg}
}

// Handle answers one request.
//
// Every path through here either returns a Response or an error that becomes one; the
// pipe layer does not interpret operations.
func (s *Supervisor) Handle(ctx context.Context, req Request) Response {
	if !validOperation(req.Op) {
		return Response{OK: false, Error: fmt.Sprintf("service: unknown operation %q", req.Op)}
	}

	switch req.Op {
	case OpPing:
		return Response{OK: true, Version: s.cfg.Version, Running: s.isRunning()}

	case OpStatus:
		s.mu.Lock()
		defer s.mu.Unlock()
		resp := Response{OK: true, Version: s.cfg.Version, LastError: s.lastError}
		if s.running != nil {
			resp.Running = true
			resp.PID = s.running.PID
			resp.ControllerEndpoint = s.running.ControllerEndpoint
			resp.Mode = string(s.running.Mode)
		}
		resp.BinarySHA256 = s.binarySHA256
		return resp

	case OpStart:
		return s.start(ctx, req)

	case OpReload:
		return s.reload(ctx, req)

	case OpStop:
		return s.stop(ctx)
	}
	return Response{OK: false, Error: "service: unreachable operation"}
}

// isRunning reports whether an engine is up.
func (s *Supervisor) isRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running != nil
}

// start brings the engine up, after the two checks that make this safe.
func (s *Supervisor) start(ctx context.Context, req Request) Response {
	if len(req.ConfigBytes) == 0 {
		return Response{OK: false, Error: "service: no config to start"}
	}
	// The service exists for the TUN device. Starting a system-proxy engine here would
	// run a program as SYSTEM that had no reason to be elevated.
	if req.Mode != string(engine.ModeTUN) {
		return Response{OK: false, Error: fmt.Sprintf("service: refuses to start in %q mode; only tun is served here", req.Mode)}
	}

	binaryPath, digest, err := s.resolveEngine()
	if err != nil {
		return Response{OK: false, Error: err.Error()}
	}

	info, err := s.cfg.Driver.Start(ctx, engine.RunConfig{
		ConfigBytes:      req.ConfigBytes,
		WorkDir:          req.WorkDir,
		ControllerAddr:   req.ControllerAddr,
		ControllerSecret: req.ControllerSecret,
		Mode:             engine.ModeTUN,
		BinaryPath:       binaryPath,
	})
	if err != nil {
		s.setLastError(err.Error())
		return Response{OK: false, Error: "service: engine did not start: " + err.Error()}
	}

	s.mu.Lock()
	// A previous engine, if any, must not be left running beside this one.
	previous := s.stopWatch
	s.running = &info
	s.binarySHA256 = digest
	s.lastError = ""
	s.startedAt = info.StartedAt
	watchCtx, cancelWatch := context.WithCancel(context.Background())
	s.stopWatch = cancelWatch
	s.mu.Unlock()

	if previous != nil {
		previous()
	}
	s.watchCaller(watchCtx, req.CallerPID)
	s.cfg.Log("service: engine started pid=%d mode=%s digest=%s", info.PID, info.Mode, shortHash(digest))

	return Response{
		OK:                 true,
		Running:            true,
		PID:                info.PID,
		ControllerEndpoint: info.ControllerEndpoint,
		BinarySHA256:       digest,
		Version:            s.cfg.Version,
		Mode:               string(info.Mode),
	}
}

// resolveEngine validates the binary and its digest.
func (s *Supervisor) resolveEngine() (binaryPath, digest string, err error) {
	binaryPath, err = ValidateProtectedBinary(s.cfg.ServiceDir, "")
	if err != nil {
		return "", "", err
	}
	if !s.cfg.VerifyDigest {
		// A development run has no manifest to compare with. The path check above still
		// applies, so the hole is only in the digest.
		return binaryPath, "", nil
	}
	digest, err = VerifyBinarySHA256(binaryPath, s.cfg.ExpectedSHA256)
	if err != nil {
		return "", "", err
	}
	return binaryPath, digest, nil
}

// watchCaller stops the engine when the process that asked for it goes away.
//
// The watch is tied to a context so a new engine or an explicit stop cancels it: a stale
// watch firing on a later engine would stop something nobody asked to stop.
func (s *Supervisor) watchCaller(ctx context.Context, callerPID uint32) {
	if callerPID == 0 {
		// No caller to watch. The job object still guarantees the engine dies with this
		// service, which is the stronger bound.
		return
	}
	exited, err := s.cfg.Watcher.WatchExit(callerPID)
	if err != nil {
		// A caller already gone is not a failure: the engine simply has no one to
		// outlive, so it is stopped now.
		s.cfg.Log("service: cannot watch caller %d (%v); stopping the engine", callerPID, err)
		_ = s.stopNow(context.Background())
		return
	}

	go func() {
		select {
		case <-exited:
			s.cfg.Log("service: caller %d exited; stopping the engine", callerPID)
			_ = s.stopNow(context.Background())
		case <-ctx.Done():
			// Superseded by a newer engine or an explicit stop.
		}
	}()
}

// reload applies a new config to the running engine.
func (s *Supervisor) reload(ctx context.Context, req Request) Response {
	if len(req.ConfigBytes) == 0 {
		return Response{OK: false, Error: "service: no config to reload"}
	}
	if !s.isRunning() {
		return Response{OK: false, Error: "service: no engine is running"}
	}
	if err := s.cfg.Driver.Reload(ctx, req.ConfigBytes); err != nil {
		return Response{OK: false, Error: "service: reload failed: " + err.Error()}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	resp := Response{OK: true, Version: s.cfg.Version, BinarySHA256: s.binarySHA256}
	if s.running != nil {
		resp.Running = true
		resp.PID = s.running.PID
		resp.ControllerEndpoint = s.running.ControllerEndpoint
		resp.Mode = string(s.running.Mode)
	}
	return resp
}

// stop ends the engine. It is not an error to stop an engine that is not running.
func (s *Supervisor) stop(ctx context.Context) Response {
	s.mu.Lock()
	wasRunning := s.running != nil
	cancel := s.stopWatch
	s.stopWatch = nil
	s.running = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if !wasRunning {
		return Response{OK: true, Running: false, Version: s.cfg.Version}
	}

	if err := s.cfg.Driver.Stop(ctx); err != nil && !errors.Is(err, engine.ErrNotRunning) {
		return Response{OK: false, Running: false, Error: "service: stop failed: " + err.Error()}
	}
	s.cfg.Log("service: engine stopped")
	return Response{OK: true, Running: false, Version: s.cfg.Version}
}

// stopNow stops the engine from a goroutine that has no caller to answer.
func (s *Supervisor) stopNow(ctx context.Context) error {
	resp := s.stop(ctx)
	if !resp.OK {
		return errors.New(resp.Error)
	}
	return nil
}

// setLastError records why the engine is not running.
func (s *Supervisor) setLastError(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastError = message
}
