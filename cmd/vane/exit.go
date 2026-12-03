package main

// The exit codes, in one place.
//
// They are a contract: a script that branches on the status of `vane status` needs
// "the core is not running" to be distinguishable from "the core refused", because the
// first is a thing to fix by starting it and the second is a thing to fix in the core.
//
// The numbers stay small: a value above 127 is a signal on Unix, and a shell's own errors
// would be indistinguishable from ours.

import (
	"errors"
	"fmt"
)

const (
	// ExitOK means the command did what it was asked.
	ExitOK = 0
	// ExitError is a failure with no better classification.
	ExitError = 1
	// ExitUsage is a command line the CLI cannot interpret.
	ExitUsage = 2
	// ExitCoreNotRunning means there is no core to talk to. The CLI never starts one: a
	// script that ran `vane status` and found no core should learn that, not start a proxy.
	ExitCoreNotRunning = 3
	// ExitAPIError means the core answered, and the answer was a failure.
	ExitAPIError = 4
)

// exitError carries a status alongside a message, so a command can say what went wrong and
// which code it belongs to without a table of messages at the top.
type exitError struct {
	code int
	msg  string
	err  error
}

// Error implements error.
func (e *exitError) Error() string {
	if e.msg != "" {
		return e.msg
	}
	if e.err != nil {
		return e.err.Error()
	}
	return "vane: failed"
}

// Unwrap exposes the cause, so errors.Is still works through it.
func (e *exitError) Unwrap() error { return e.err }

// codeOf reports the exit status for an error.
//
// An error that carries no status is a plain failure, which is the honest answer: a
// command that did not classify its own failure should not be given a code that implies it
// did.
func codeOf(err error) int {
	if err == nil {
		return ExitOK
	}
	var coded *exitError
	if errors.As(err, &coded) {
		return coded.code
	}
	return ExitError
}

// usagef reports a command line the CLI cannot interpret.
func usagef(format string, args ...any) error {
	return &exitError{code: ExitUsage, msg: fmt.Sprintf(format, args...)}
}

// coreNotRunning reports that there is no core to talk to.
func coreNotRunning(format string, args ...any) error {
	return &exitError{code: ExitCoreNotRunning, msg: fmt.Sprintf(format, args...)}
}

// apiError reports that the core answered with a failure.
func apiError(err error) error {
	return &exitError{code: ExitAPIError, err: err}
}
