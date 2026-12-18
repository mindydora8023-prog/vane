package androidbind

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	stdos "os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/engine"
)

var (
	guardMu            sync.Mutex
	activeGuard        *engine.Manager
	activeGuardAdapter *androidPlatformAdapter
	guardLastRaw       []byte
)

func guardPlanPath(dataDir string) string {
	return filepath.Join(strings.TrimSpace(dataDir), compiler.GuardPlanFileName)
}

func isGuardRunning() bool {
	guardMu.Lock()
	mgr := activeGuard
	guardMu.Unlock()
	return mgr != nil && mgr.Running()
}

// StartGuardService starts the resident Android guard sing-box instance in the
// :vpn process. It reads the latest guard-plan.json published by the restartable
// proxy engine, opens TUN through bridge.OpenTun and serves direct/DNS responses
// itself. Proxy-intended flows go through a loopback SOCKS outbound to the
// engine; when the engine is dead that loopback dial fails and only those flows
// are rejected.
func StartGuardService(dataDir string, bridge PlatformBridge) error {
	guardMu.Lock()
	defer guardMu.Unlock()

	if activeGuard != nil {
		_ = activeGuard.Close()
		activeGuard = nil
		activeGuardAdapter = nil
		guardLastRaw = nil
	}

	cleanDir := strings.TrimSpace(dataDir)
	if cleanDir == "" {
		return errors.New("guard: data dir is required")
	}
	if bridge == nil {
		return errors.New("guard: platform bridge is required")
	}
	raw, err := stdos.ReadFile(guardPlanPath(cleanDir))
	if err != nil {
		return fmt.Errorf("guard: read plan: %w", err)
	}
	opts, err := engine.UnmarshalOptions(context.Background(), raw)
	if err != nil {
		return fmt.Errorf("guard: validate plan: %w", err)
	}
	adapter := newAndroidPlatformAdapter(bridge)
	mgr := engine.NewManager(engine.ManagerOptions{
		DataDir:           cleanDir,
		PlatformInterface: adapter,
	})
	if err := mgr.Rebuild(context.Background(), opts, nil, false); err != nil {
		_ = mgr.Close()
		return fmt.Errorf("guard: start: %w", err)
	}
	activeGuard = mgr
	activeGuardAdapter = adapter
	guardLastRaw = append([]byte(nil), raw...)
	return nil
}

// ReloadGuardService atomically applies a newly published guard-plan.json.
// Unchanged plans are a no-op. If the new plan fails to start, the previous
// last-known-good plan is restarted so direct traffic and the fail-closed
// boundary are not lost.
func ReloadGuardService(dataDir string) error {
	guardMu.Lock()
	defer guardMu.Unlock()

	if activeGuard == nil {
		return errors.New("guard: not running")
	}
	cleanDir := strings.TrimSpace(dataDir)
	if cleanDir == "" {
		return errors.New("guard: data dir is required")
	}
	raw, err := stdos.ReadFile(guardPlanPath(cleanDir))
	if err != nil {
		return fmt.Errorf("guard: read plan: %w", err)
	}
	if bytes.Equal(raw, guardLastRaw) {
		return nil
	}
	opts, err := engine.UnmarshalOptions(context.Background(), raw)
	if err != nil {
		return fmt.Errorf("guard: validate reload: %w", err)
	}
	if err := activeGuard.Rebuild(context.Background(), opts, nil, false); err != nil {
		// Rebuild tears down the old instance first; try to restore the previous
		// plan so the guard remains usable even when a new config is broken.
		if len(guardLastRaw) > 0 {
			if oldOpts, uerr := engine.UnmarshalOptions(context.Background(), guardLastRaw); uerr == nil {
				_ = activeGuard.Rebuild(context.Background(), oldOpts, nil, false)
			}
		}
		return fmt.Errorf("guard: reload: %w", err)
	}
	guardLastRaw = append(guardLastRaw[:0], raw...)
	return nil
}

// StopGuardService closes the resident guard instance, releasing TUN.
func StopGuardService() error {
	guardMu.Lock()
	mgr := activeGuard
	activeGuard = nil
	activeGuardAdapter = nil
	guardLastRaw = nil
	guardMu.Unlock()
	if mgr == nil {
		return nil
	}
	return mgr.Close()
}

// IsGuardRunning reports whether the resident guard box is currently running.
func IsGuardRunning() bool {
	return isGuardRunning()
}
