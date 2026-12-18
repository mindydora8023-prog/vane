//go:build !windows

package main

import "os/exec"

func configureHiddenDaemonCmd(_ *exec.Cmd) {}
