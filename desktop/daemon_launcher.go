package main

import (
	"fmt"
	"os/exec"
	"sync"
	"time"
)

// ChildDaemonProcess represents a user-mode vaned.exe process spawned and owned
// by DesktopApp when VaneServiceV2 is not installed.
type ChildDaemonProcess interface {
	Done() <-chan struct{}
	Stop(timeout time.Duration) error
}

// DaemonLaunchSpec holds the resolved executable path and CLI arguments for
// launching a user-mode vaned.exe child process.
type DaemonLaunchSpec struct {
	ExePath string
	Args    []string
}

// DaemonLauncher abstracts spawning a hidden user-mode vaned.exe child process
// so unit tests can verify lifecycle contracts without touching host processes.
type DaemonLauncher interface {
	Start(spec DaemonLaunchSpec) (ChildDaemonProcess, error)
}

type execChildDaemonLauncher struct{}

type execChildDaemonProcess struct {
	cmd      *exec.Cmd
	done     chan struct{}
	killOnce sync.Once
}

func (execChildDaemonLauncher) Start(spec DaemonLaunchSpec) (ChildDaemonProcess, error) {
	cmd := exec.Command(spec.ExePath, spec.Args...)
	configureHiddenDaemonCmd(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &execChildDaemonProcess{
		cmd:  cmd,
		done: make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *execChildDaemonProcess) Done() <-chan struct{} {
	return p.done
}

func (p *execChildDaemonProcess) Stop(timeout time.Duration) error {
	select {
	case <-p.done:
		return nil
	default:
	}
	p.killOnce.Do(func() {
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	})
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(timeout):
		return fmt.Errorf("timed out waiting for child vaned process exit")
	}
}
