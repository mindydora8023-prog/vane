//go:build !windows

package main

import "errors"

func detectWindowsService() bool { return false }

func runWindowsService(_ string, _ DaemonConfig) error {
	return errors.New("vaned: Windows SCM service execution is only supported on Windows")
}

type unsupportedSCMBackend struct{}

func defaultSCMBackend() SCMBackend { return unsupportedSCMBackend{} }

func (unsupportedSCMBackend) Install(_ InstallPlan) error {
	return errors.New("vaned install: Windows SCM is only supported on Windows")
}

func (unsupportedSCMBackend) Uninstall(_ string) error {
	return errors.New("vaned uninstall: Windows SCM is only supported on Windows")
}
