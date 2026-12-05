package service

// The client side, over an injectable transport.
//
// ServiceDriver implements engine.Driver, which is what lets core/app swap between
// running the engine itself and asking the elevated service to. Nothing above this file
// knows which happened.
//
// The transport is an interface because a test needs a client with no pipe and no
// service: a fake Caller that answers from a map proves the driver's translation between
// a Driver call and a protocol request without any Windows API involved.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vane-proxy/vane/core/engine"
)

// Caller is one request/response exchange with the service.
type Caller interface {
	Call(ctx context.Context, req Request) (Response, error)
}

// PipeCaller is a Caller that dials the named pipe once per request.
//
// One connection per request rather than a pooled one: the operations are rare - a start,
// a stop, a status poll - and a fresh connection cannot be stale after the service was
// restarted. The pipe name and ACL are what make this safe, not connection reuse.
type PipeCaller struct {
	// PipeName is the pipe to dial, "" for the default.
	PipeName string
	// Timeout bounds one exchange.
	Timeout time.Duration
}

// Call sends one request and reads one answer.
func (p PipeCaller) Call(_ context.Context, req Request) (Response, error) {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	conn, err := Dial(p.PipeName, timeout)
	if err != nil {
		return Response{}, err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := writeMessage(conn, req); err != nil {
		return Response{}, err
	}

	buffer := newReader(conn)
	var resp Response
	if err := readMessage(buffer, &resp); err != nil {
		return Response{}, err
	}
	return resp, nil
}

// Ping asks whether the service is there.
func Ping(caller Caller) error {
	if caller == nil {
		return ErrNoService
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	resp, err := caller.Call(ctx, Request{Op: OpPing})
	if err != nil {
		return err
	}
	if !resp.OK {
		if resp.Error == "" {
			return errors.New("service: ping was refused")
		}
		return errors.New(resp.Error)
	}
	return nil
}

// ServiceDriver runs the engine through the service.
//
// It satisfies engine.Driver, so core/app can hold one of these without knowing that the
// engine is in another process with elevation. The two things that differ from the local
// driver are worth stating: Start sends a config, never a path, and the service owns the
// binary choice.
type ServiceDriver struct {
	// Caller is the transport. A nil Caller is reported as "no service", not a panic.
	Caller Caller
	// Version is sent so the service can report what a client expects.
	Version string

	// callerPID is the process the service watches; it defaults to this one.
	callerPID uint32
}

// NewServiceDriver returns a driver that talks over the pipe.
func NewServiceDriver(version string) *ServiceDriver {
	return NewServiceDriverWithCaller(version, PipeCaller{})
}

// NewServiceDriverWithCaller returns a driver over a caller the caller supplies.
//
// The point is the caller, not the version: a test needs the driver's own translation
// (mode check, request shape, error mapping) without a pipe or a service behind it.
func NewServiceDriverWithCaller(version string, caller Caller) *ServiceDriver {
	return &ServiceDriver{
		Caller:    caller,
		Version:   version,
		callerPID: uint32(osGetpid()),
	}
}

// Start asks the service to run the engine.
func (d *ServiceDriver) Start(ctx context.Context, cfg engine.RunConfig) (engine.RunningInfo, error) {
	if d.Caller == nil {
		return engine.RunningInfo{}, ErrNoService
	}
	// TUN only: the service exists for the device, and asking it for anything else would
	// run an unnecessary elevated program.
	if cfg.Mode != engine.ModeTUN {
		return engine.RunningInfo{}, fmt.Errorf("service: driver serves only tun mode, not %q", cfg.Mode)
	}

	resp, err := d.Caller.Call(ctx, Request{
		Op:               OpStart,
		ConfigBytes:      cfg.ConfigBytes,
		WorkDir:          cfg.WorkDir,
		ControllerAddr:   cfg.ControllerAddr,
		ControllerSecret: cfg.ControllerSecret,
		CallerPID:        d.callerPID,
		Mode:             string(cfg.Mode),
	})
	if err != nil {
		return engine.RunningInfo{}, err
	}
	if !resp.OK {
		return engine.RunningInfo{}, errors.New(resp.Error)
	}
	return engine.RunningInfo{
		ControllerEndpoint: resp.ControllerEndpoint,
		ControllerSecret:   cfg.ControllerSecret,
		PID:                resp.PID,
		Mode:               engine.Mode(resp.Mode),
		StartedAt:          time.Now(),
	}, nil
}

// Reload applies a new config without restarting the engine.
func (d *ServiceDriver) Reload(ctx context.Context, configBytes []byte) error {
	if d.Caller == nil {
		return ErrNoService
	}
	resp, err := d.Caller.Call(ctx, Request{Op: OpReload, ConfigBytes: configBytes})
	if err != nil {
		return err
	}
	if !resp.OK {
		// A refused reload because nothing is running is ErrNotRunning, which every
		// caller already handles; anything else is the service's own message.
		if !resp.Running {
			return engine.ErrNotRunning
		}
		return errors.New(resp.Error)
	}
	return nil
}

// Stop stops the engine.
func (d *ServiceDriver) Stop(ctx context.Context) error {
	if d.Caller == nil {
		return ErrNoService
	}
	resp, err := d.Caller.Call(ctx, Request{Op: OpStop})
	if err != nil {
		return err
	}
	if !resp.OK {
		return errors.New(resp.Error)
	}
	return nil
}

// Status reports the engine without changing it.
func (d *ServiceDriver) Status(ctx context.Context) (engine.DriverStatus, error) {
	if d.Caller == nil {
		return engine.DriverStatus{}, ErrNoService
	}
	resp, err := d.Caller.Call(ctx, Request{Op: OpStatus})
	if err != nil {
		return engine.DriverStatus{}, err
	}
	if !resp.OK {
		return engine.DriverStatus{}, errors.New(resp.Error)
	}
	return engine.DriverStatus{
		Running:            resp.Running,
		PID:                resp.PID,
		Mode:               engine.Mode(resp.Mode),
		ControllerEndpoint: resp.ControllerEndpoint,
		LastError:          resp.LastError,
	}, nil
}
