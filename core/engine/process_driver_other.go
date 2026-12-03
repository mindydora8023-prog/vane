//go:build !windows

package engine

// The embedded driver and the Android bridge are the only non-Windows shapes.
// This file exists so the package compiles everywhere, which keeps `go vet` and
// editor tooling useful while working on the shared parts; the real non-Windows
// driver is added with the Android bridge in Phase 3.

import (
	"context"
	"errors"
)

// ProcessDriver is not available off Windows: there is no mihomo executable to
// launch, because Android links mihomo into the app instead.
type ProcessDriver struct{}

// NewProcessDriver is only useful on Windows.
func NewProcessDriver() *ProcessDriver { return &ProcessDriver{} }

// Start reports that this platform has no process engine.
func (d *ProcessDriver) Start(context.Context, RunConfig) (RunningInfo, error) {
	return RunningInfo{}, errors.New("engine: a process engine is only available on Windows")
}

// Reload reports that this platform has no process engine.
func (d *ProcessDriver) Reload(context.Context, []byte) error { return ErrNotRunning }

// Stop does nothing: there is no process to stop.
func (d *ProcessDriver) Stop(context.Context) error { return nil }

// Status reports a stopped engine.
func (d *ProcessDriver) Status(context.Context) (DriverStatus, error) {
	return DriverStatus{}, nil
}
