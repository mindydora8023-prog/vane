// Package runtimeinfo owns runtime.json: the small file that tells the UI and
// the command line where a running Vane core is, and how to talk to it.
//
// Both Vane's own API and mihomo's controller listen on loopback ports chosen
// by the operating system (port 0), so nothing has to guess a fixed number and
// two runs can never collide. The chosen ports are useless without the file
// that names them, so the file is written with the user's own permissions and
// removed on a clean exit.
package runtimeinfo

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// FileName is the file's name inside the data directory.
const FileName = "runtime.json"

// Info is the contents of runtime.json.
type Info struct {
	// PID is the Vane core process that wrote the file. A reader compares it
	// with the process it can see so a stale file after a crash is not
	// mistaken for a live one.
	PID int `json:"pid"`
	// APIEndpoint is Vane's own API on loopback, e.g. "127.0.0.1:51321".
	APIEndpoint string `json:"apiEndpoint"`
	// APIToken is the bearer token Vane's API requires.
	APIToken string `json:"apiToken"`
	// ControllerEndpoint is mihomo's controller on loopback, e.g.
	// "127.0.0.1:51322".
	ControllerEndpoint string `json:"controllerEndpoint"`
	// ControllerSecret is the token mihomo's controller requires.
	ControllerSecret string `json:"controllerSecret"`
	// MixedPort is the local proxy port apps may be pointed at. It is not
	// ephemeral: a proxy setting written into another program has to keep
	// working across restarts.
	MixedPort int `json:"mixedPort"`
	// NoSystemProxy records that the core was started with
	// --no-system-proxy, so nothing it does may touch the system proxy.
	NoSystemProxy bool `json:"noSystemProxy"`
	// StartedAt is when this run began.
	StartedAt time.Time `json:"startedAt"`
}

// ErrNotFound is returned by Read when there is no runtime file, which is the
// normal state when no core is running.
var ErrNotFound = errors.New("runtimeinfo: no running core")

// Path returns the runtime file's path inside a data directory.
func Path(dataDir string) string { return filepath.Join(dataDir, FileName) }

// Write stores info in the data directory, replacing any previous file in one
// step so a reader never sees a half-written one.
func Write(dataDir string, info Info) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("runtimeinfo: create data dir: %w", err)
	}
	body, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return fmt.Errorf("runtimeinfo: encode: %w", err)
	}
	final := Path(dataDir)
	tmp, err := os.CreateTemp(dataDir, ".runtime-*.json")
	if err != nil {
		return fmt.Errorf("runtimeinfo: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("runtimeinfo: write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("runtimeinfo: sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("runtimeinfo: close: %w", err)
	}
	if err := os.Rename(tmpName, final); err != nil {
		return fmt.Errorf("runtimeinfo: replace: %w", err)
	}
	return nil
}

// Read returns the runtime file's contents, or ErrNotFound when there is none.
func Read(dataDir string) (Info, error) {
	body, err := os.ReadFile(Path(dataDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Info{}, ErrNotFound
		}
		return Info{}, fmt.Errorf("runtimeinfo: read: %w", err)
	}
	var info Info
	if err := json.Unmarshal(body, &info); err != nil {
		return Info{}, fmt.Errorf("runtimeinfo: decode: %w", err)
	}
	return info, nil
}

// Remove deletes the runtime file. A missing file is not an error.
func Remove(dataDir string) error {
	err := os.Remove(Path(dataDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("runtimeinfo: remove: %w", err)
	}
	return nil
}
