package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/ipc"
	"github.com/vane-proxy/vane/core/sysproxy"
)

// DaemonConfig holds resolved runtime settings for `vaned --dev` or `vaned run`.
type DaemonConfig struct {
	Profile             buildinfo.Profile
	UserSID             string
	DataDir             string
	AssetsDir           string
	PipeName            string
	MixedPort           uint16
	NoSystemProxy       bool
	WindowsService      bool
	DisableEngineStart  bool
	SysProxyBaseBackend sysproxy.RegistryBackend
}

func resolveDefaultAssetsDir(explicit string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		if abs, err := filepath.Abs(trimmed); err == nil {
			return abs
		}
		return trimmed
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "resources")
		if info, serr := os.Stat(cand); serr == nil && info.IsDir() {
			return cand
		}
	}
	if abs, err := filepath.Abs("resources"); err == nil {
		if info, serr := os.Stat(abs); serr == nil && info.IsDir() {
			return abs
		}
	}
	return ""
}

// RunDaemon starts app.Service and the user-SID Named Pipe ipc.Server, blocks
// until ctx is cancelled, shuts down cleanly, and executes Session 0
// HKEY_USERS\<UserSID> proxy cleanup fallback so shutdown never leaves a dead proxy.
func RunDaemon(ctx context.Context, cfg DaemonConfig) error {
	if ctx == nil {
		ctx = context.Background()
	}

	prof := cfg.Profile
	// Hard safety constraint: --dev ALWAYS enforces NoSystemProxy = true.
	noSysProxy := prof.Dev || prof.NoSystemProxy || cfg.NoSystemProxy
	prof.NoSystemProxy = noSysProxy

	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		dataDir = strings.TrimSpace(prof.DataDir)
	}
	if dataDir == "" {
		return errors.New("vaned: --data-dir is required")
	}
	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return fmt.Errorf("vaned: resolve --data-dir: %w", err)
	}
	prof.DataDir = absDataDir

	pipeName := strings.TrimSpace(cfg.PipeName)
	if pipeName == "" {
		pipeName = strings.TrimSpace(prof.PipeName)
	}
	if pipeName == "" {
		return errors.New("vaned: --pipe is required")
	}
	prof.PipeName = pipeName

	if cfg.MixedPort > 0 {
		prof.MixedPort = cfg.MixedPort
	}

	userSID := strings.TrimSpace(cfg.UserSID)
	if cfg.WindowsService && userSID == "" {
		return errors.New("vaned: Windows Service mode requires explicit --user-sid")
	}
	if userSID != "" {
		if err := ipc.ValidateUserSID(userSID); err != nil {
			return fmt.Errorf("vaned: %w", err)
		}
	}

	// When running in Session 0 (Windows Service as LocalSystem) or whenever an
	// explicit userSID is configured with system proxy enabled, route all
	// ReadCurrentUser/WriteCurrentUser calls to HKEY_USERS\<userSID> so S-1-5-18's
	// .DEFAULT HKCU is never mutated.
	var activeBackend sysproxy.RegistryBackend = cfg.SysProxyBaseBackend
	if !noSysProxy && (cfg.WindowsService || cfg.SysProxyBaseBackend != nil) && userSID != "" {
		sidBackend, berr := sysproxy.NewUserSIDRegistryBackend(userSID, cfg.SysProxyBaseBackend)
		if berr != nil {
			return berr
		}
		activeBackend = sidBackend
	}

	svc, err := app.NewService(ctx, app.Options{
		Profile:            prof,
		DataDir:            absDataDir,
		AssetsDir:          resolveDefaultAssetsDir(cfg.AssetsDir),
		Platform:           compiler.PlatformWindows,
		NoSystemProxy:      noSysProxy,
		SysProxyBackend:    activeBackend,
		DisableEngineStart: cfg.DisableEngineStart,
	})
	if err != nil {
		return err
	}

	ipcSrv, err := ipc.NewServer(svc, ipc.ServerOptions{
		PipeName: pipeName,
		UserSID:  userSID,
	})
	if err != nil {
		_ = svc.Close()
		return err
	}

	ipcSrv.Start()
	<-ctx.Done()

	ipcErr := ipcSrv.Close()
	activePort := svc.Snapshot().Local.MixedPort
	if activePort == 0 {
		activePort = prof.MixedPort
	}
	svcErr := svc.Close()

	// Session 0 / service stop belt-and-suspenders fallback:
	// Explicitly reset HKEY_USERS\<userSID> ProxyEnable = 0 if it still points to activePort.
	if !noSysProxy && userSID != "" {
		cleanupMgr := sysproxy.NewManager(sysproxy.Options{
			NoSystemProxy: false,
			Backend:       cfg.SysProxyBaseBackend,
		})
		_ = cleanupMgr.DisableForSID(userSID, activePort)
	}

	return errors.Join(ipcErr, svcErr)
}
