// Package service is the boundary between Vane's unprivileged core and the elevated
// service that runs TUN's engine.
//
// Why a service at all: a TUN device needs administrator rights. Without a service, the
// only way to turn TUN on is a UAC prompt, and the only way to turn it off is another.
// A service installed once, behind a single prompt, makes the switch a switch.
//
// The trust rules are the whole design:
//
//   - The pipe's ACL names SYSTEM, Administrators and the installing user. Nobody else
//     can open it, so "any local process may ask the service to run something" is not
//     a thing that exists here.
//   - The service runs only the engine binary inside its own directory, after checking
//     its SHA-256 against the manifest. A caller supplies a config, never a path.
//   - The engine runs in a job object that dies with the service, and the service
//     watches the caller's process: if vane-core crashes, the TUN engine stops rather
//     than leaving a machine whose traffic goes to a port nothing is listening on.
//
// Nothing in this package registers a service, touches the SCM or asks for elevation
// unless it is explicitly told to. Every test uses a mock backend.
package service

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// DefaultPipeName is the pipe the service listens on.
//
// A version suffix rather than a bare name: an update that changes this protocol must
// not have the new client talk to the old service and get a confusing answer.
const DefaultPipeName = `\\.\pipe\vane-service-v1`

// ServiceName is the name the service is registered under.
const ServiceName = "VaneService"

// DisplayName is what the service list shows.
const DisplayName = "Vane network service"

// Operation is what a client asks for.
type Operation string

const (
	// OpPing proves the service is there and speaking this version.
	OpPing Operation = "ping"
	// OpStart brings the engine up under the service's job object.
	OpStart Operation = "start"
	// OpReload applies a new config to the running engine.
	OpReload Operation = "reload"
	// OpStop stops the engine.
	OpStop Operation = "stop"
	// OpStatus reports without changing anything.
	OpStatus Operation = "status"
)

// Request is one call. It carries no path: the binary is the service's own, chosen
// from its own directory.
type Request struct {
	Op Operation `json:"op"`
	// ConfigBytes is the compiled YAML, base64 through JSON's own encoding.
	ConfigBytes []byte `json:"configBytes,omitempty"`
	// WorkDir is the caller's optional read-only asset source directory (providers,
	// rules, rulesets, geoip.metadb). The service validates it and copies allowlisted
	// assets into its own locked work directory; the elevated engine never writes here.
	WorkDir string `json:"workDir,omitempty"`
	// ControllerAddr and ControllerSecret are the addresses the config already names.
	ControllerAddr   string `json:"controllerAddr,omitempty"`
	ControllerSecret string `json:"controllerSecret,omitempty"`
	// CallerPID is the process asking. The service stops the engine when it goes.
	CallerPID uint32 `json:"callerPid,omitempty"`
	// Mode says whether a TUN device is wanted. The service refuses to start anything
	// that is not TUN: without the device there is no reason to be elevated.
	Mode string `json:"mode,omitempty"`
}

// Response is one answer.
type Response struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Running, PID and ControllerEndpoint describe the engine after the call.
	Running            bool   `json:"running"`
	PID                int    `json:"pid,omitempty"`
	ControllerEndpoint string `json:"controllerEndpoint,omitempty"`
	// BinarySHA256 is the hash of the binary that was started, so a caller can record
	// what it is running.
	BinarySHA256 string `json:"binarySha256,omitempty"`
	Version      string `json:"version,omitempty"`
	// Mode is the mode the engine actually came up in.
	Mode string `json:"mode,omitempty"`
	// LastError is the reason nothing is running, for a status answer.
	LastError string `json:"lastError,omitempty"`
}

// maxMessageBytes bounds one message. A config with a large rule set is tens of
// kilobytes; a megabyte is generous and still refuses a body that is not a request.
const maxMessageBytes = 4 << 20

// ErrNoService is returned when the pipe does not exist, which means the service is not
// installed or not running. It is a normal state, not a failure.
var ErrNoService = errors.New("service: not installed or not running")

// writeMessage writes one JSON line.
//
// Lines rather than a length-prefixed frame: the whole protocol is a handful of
// request/response pairs, and a line is something a human can read in a pipe capture.
func writeMessage(w io.Writer, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("service: encode: %w", err)
	}
	if len(body) > maxMessageBytes {
		return fmt.Errorf("service: message is %d bytes, over the %d limit", len(body), maxMessageBytes)
	}
	if _, err := w.Write(append(body, '\n')); err != nil {
		return fmt.Errorf("service: write: %w", err)
	}
	return nil
}

// readMessage reads one JSON line.
func readMessage(r *bufio.Reader, value any) error {
	line, err := r.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("service: read: %w", err)
	}
	if len(line) == 0 {
		return io.EOF
	}
	if len(line) > maxMessageBytes {
		return fmt.Errorf("service: message is over the %d byte limit", maxMessageBytes)
	}
	if err := json.Unmarshal(line, value); err != nil {
		return fmt.Errorf("service: decode: %w", err)
	}
	return nil
}

// validOperation reports whether a request names an operation this version knows. An
// unknown operation is answered rather than ignored, so a newer client gets a clear
// refusal instead of a hang.
func validOperation(op Operation) bool {
	switch op {
	case OpPing, OpStart, OpReload, OpStop, OpStatus:
		return true
	}
	return false
}
