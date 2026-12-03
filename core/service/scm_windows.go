//go:build windows

package service

// The only file in this package that talks to the Service Control Manager.
//
// It is never reached by a test, and it is never reached by the core: installing is a
// one-off action a user takes from Settings, behind a single UAC prompt. Everything here
// assumes it is already running elevated.

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// scmBackend is the real SCM backend.
type scmBackend struct{}

// NewSCMBackend returns a backend that talks to the Service Control Manager.
//
// A caller that is not elevated gets a clear error from the first call rather than at
// the end of an install.
func NewSCMBackend() SCMBackend { return scmBackend{} }

// Install registers the service.
func (scmBackend) Install(opts InstallOptions) error {
	if err := ValidateInstallPath(opts.ExePath); err != nil {
		return err
	}
	// The SID is validated here as well as in StageAndInstall, because it becomes a
	// command-line argument: a value containing a space or a quote would change which
	// arguments the service is started with.
	if _, err := BuildPipeSDDL(opts.UserSID); err != nil {
		return err
	}

	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("service: open the service manager (needs administrator): %w", err)
	}
	defer manager.Disconnect()

	// An existing registration is reused rather than refused: reinstalling after an
	// update should replace the path, not fail because the name is taken.
	if existing, err := manager.OpenService(ServiceName); err == nil {
		defer existing.Close()
		if err := existing.Delete(); err != nil {
			return fmt.Errorf("service: remove the previous registration: %w", err)
		}
	}

	service, err := manager.CreateService(
		ServiceName,
		opts.ExePath,
		mgr.Config{
			DisplayName: DisplayName,
			Description: "Runs Vane's TUN engine with the rights a TUN device needs.",
			StartType:   mgr.StartManual,
		},
		// The SID is passed through because the SCM starts the service as LocalSystem.
		// Without it, the service would resolve its own SID, build the pipe's ACL for
		// SYSTEM, and lock out the user who installed it - a pipe nobody can connect to.
		"-user-sid", opts.UserSID,
	)
	if err != nil {
		return fmt.Errorf("service: create the service: %w", err)
	}
	defer service.Close()

	_ = opts.Version // The version is in the executable's own banner; the SCM has no field.
	return nil
}

// Uninstall stops and removes the service.
func (scmBackend) Uninstall() error {
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("service: open the service manager (needs administrator): %w", err)
	}
	defer manager.Disconnect()

	service, err := manager.OpenService(ServiceName)
	if err != nil {
		// Already absent: the goal is "not installed".
		return nil
	}
	defer service.Close()

	// A running service is stopped before it is deleted, because a delete of a running
	// service leaves it marked for deletion until the process ends.
	status, err := service.Query()
	if err == nil && status.State != svc.Stopped {
		_, _ = service.Control(svc.Stop)
	}
	if err := service.Delete(); err != nil {
		return fmt.Errorf("service: delete the service: %w", err)
	}
	return nil
}

// Status reports the registration state.
func (scmBackend) Status() (SCMStatus, error) {
	manager, err := mgr.Connect()
	if err != nil {
		return SCMStatus{Error: err.Error()}, nil
	}
	defer manager.Disconnect()

	service, err := manager.OpenService(ServiceName)
	if err != nil {
		// Not installed is a normal answer, not an error.
		return SCMStatus{Installed: false}, nil
	}
	defer service.Close()

	status, err := service.Query()
	if err != nil {
		return SCMStatus{Installed: true, Error: err.Error()}, nil
	}
	return SCMStatus{
		Installed: true,
		Running:   status.State == svc.Running,
	}, nil
}

// RunService runs the service's main loop under the SCM.
//
// It blocks until the SCM stops the service, which is why the caller is main.
func RunService(handle func(stop <-chan struct{}) error) error {
	return svc.Run(ServiceName, &serviceHandler{handle: handle})
}

// serviceHandler adapts a stop channel to svc.Handler.
type serviceHandler struct {
	handle func(stop <-chan struct{}) error
}

// Execute is what the SCM calls.
func (h *serviceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}

	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- h.handle(stop) }()

	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for {
		select {
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				changes <- request.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				close(stop)
				<-done
				return false, 0
			}
		case err := <-done:
			// The loop ended on its own; the SCM still owns the process, so it is told
			// the service stopped rather than left "running" forever.
			if err != nil && !errors.Is(err, ErrNoService) {
				return false, 1
			}
			return false, 0
		}
	}
}

// Elevated reports whether this process can manage the service.
//
// It is a read: no prompt, no change. The UI uses it to decide whether to show the
// install button as available.
func Elevated() bool {
	return windowsElevated()
}
