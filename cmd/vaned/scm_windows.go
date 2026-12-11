//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func detectWindowsService() bool {
	isSvc, err := svc.IsWindowsService()
	return err == nil && isSvc
}

type vanedServiceHandler struct {
	cfg DaemonConfig
}

func (h *vanedServiceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := h.cfg
	cfg.WindowsService = true

	done := make(chan error, 1)
	go func() {
		done <- RunDaemon(ctx, cfg)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}

	for {
		select {
		case err := <-done:
			changes <- svc.Status{State: svc.StopPending}
			if err != nil {
				return false, 1
			}
			return false, 0

		case req := <-r:
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				err := <-done
				if err != nil {
					return false, 1
				}
				return false, 0
			}
		}
	}
}

func runWindowsService(serviceName string, cfg DaemonConfig) error {
	return svc.Run(serviceName, &vanedServiceHandler{cfg: cfg})
}

type windowsSCMBackend struct{}

func defaultSCMBackend() SCMBackend { return windowsSCMBackend{} }

func (windowsSCMBackend) Install(plan InstallPlan) error {
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("vaned install: connect to Windows SCM (administrator privileges required): %w", err)
	}
	defer manager.Disconnect()

	if existing, openErr := manager.OpenService(plan.ServiceName); openErr == nil {
		if st, qerr := existing.Query(); qerr == nil && st.State != svc.Stopped {
			_, _ = existing.Control(svc.Stop)
			waitServiceStopped(existing, 10*time.Second)
		}
		delErr := existing.Delete()
		_ = existing.Close()
		if delErr != nil {
			return fmt.Errorf("vaned install: remove previous %s registration: %w", plan.ServiceName, delErr)
		}
		waitServiceGone(manager, plan.ServiceName, 5*time.Second)
	}

	service, err := manager.CreateService(
		plan.ServiceName,
		plan.ExePath,
		mgr.Config{
			DisplayName: serviceDisplayName,
			Description: serviceDescription,
			StartType:   mgr.StartAutomatic,
		},
		plan.Args...,
	)
	if err != nil {
		return fmt.Errorf("vaned install: create service %s: %w", plan.ServiceName, err)
	}
	defer service.Close()

	if err := service.Start(); err != nil {
		return fmt.Errorf("vaned install: start service %s: %w", plan.ServiceName, err)
	}
	if state, ok := waitServiceRunning(service, 8*time.Second); !ok {
		if state == svc.Stopped {
			return fmt.Errorf("vaned install: service %s stopped immediately after start", plan.ServiceName)
		}
		return fmt.Errorf("vaned install: service %s did not reach running state (state=%d)", plan.ServiceName, state)
	}
	return nil
}

func (windowsSCMBackend) Uninstall(serviceName string) error {
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("vaned uninstall: connect to Windows SCM (administrator privileges required): %w", err)
	}
	defer manager.Disconnect()

	service, err := manager.OpenService(serviceName)
	if err != nil {
		return nil
	}
	if st, qerr := service.Query(); qerr == nil && st.State != svc.Stopped {
		_, _ = service.Control(svc.Stop)
		if !waitServiceStopped(service, 15*time.Second) {
			_ = service.Close()
			return errors.New("vaned uninstall: service did not stop within timeout")
		}
	}
	delErr := service.Delete()
	_ = service.Close()
	if delErr != nil {
		return fmt.Errorf("vaned uninstall: delete service %s: %w", serviceName, delErr)
	}
	waitServiceGone(manager, serviceName, 5*time.Second)
	return nil
}

func waitServiceStopped(s *mgr.Service, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if st, err := s.Query(); err == nil && st.State == svc.Stopped {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func waitServiceRunning(s *mgr.Service, timeout time.Duration) (svc.State, bool) {
	deadline := time.Now().Add(timeout)
	var last svc.State
	for {
		if st, err := s.Query(); err == nil {
			last = st.State
			if st.State == svc.Running {
				return st.State, true
			}
			if st.State == svc.Stopped {
				return st.State, false
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func waitServiceGone(m *mgr.Mgr, name string, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		s, err := m.OpenService(name)
		if err != nil {
			return
		}
		_ = s.Close()
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
