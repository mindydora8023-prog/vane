package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/ipc"
)

const (
	serviceDisplayName  = "Vane 2.0 Network Service"
	serviceDescription  = "Runs Vane 2.0 embedded sing-box engine and user-SID Named Pipe control plane."
	LegacyV1ServiceName = "VaneService"
)

// InstallInput holds raw CLI inputs for `vaned install`.
type InstallInput struct {
	ExePath        string
	UserSID        string
	DataDir        string
	AssetsDir      string
	LocalAppData   string
	CurrentSIDFunc func() (string, error)
}

// InstallPlan holds validated, fully resolved absolute paths, SDDL, and command
// line arguments ready to lock `--data-dir` and register `VaneServiceV2` in SCM.
type InstallPlan struct {
	ServiceName string
	ExePath     string
	Args        []string
	CommandLine string
	UserSID     string
	DataDir     string
	AssetsDir   string
	DataDirSDDL string
}

// SCMBackend abstracts Windows Service Control Manager registration so unit tests
// never touch the host machine's service table.
type SCMBackend interface {
	Install(plan InstallPlan) error
	Uninstall(serviceName string) error
}

// LegacyServiceController abstracts SCM operations used during production
// VaneServiceV2 installation to stop and disable a legacy v1 VaneService so
// port 17890 is released cleanly before cutover.
type LegacyServiceController interface {
	Exists(name string) (bool, error)
	StopIfRunning(name string, timeout time.Duration) (wasRunning bool, err error)
	DisableStart(name string) error
	WaitPortReleased(addr string, timeout time.Duration)
}

// RetireLegacyV1Service stops and disables legacy VaneService (v0.x) when
// installing production VaneServiceV2. It is a strict no-op for non-production
// service names (such as --dev VaneServiceDev) or when VaneService is absent.
func RetireLegacyV1Service(plan InstallPlan, ctrl LegacyServiceController) error {
	if plan.ServiceName != buildinfo.ProdServiceName || ctrl == nil {
		return nil
	}
	exists, err := ctrl.Exists(LegacyV1ServiceName)
	if err != nil {
		return fmt.Errorf("vaned install: check legacy %s: %w", LegacyV1ServiceName, err)
	}
	if !exists {
		return nil
	}
	wasRunning, err := ctrl.StopIfRunning(LegacyV1ServiceName, 15*time.Second)
	if err != nil {
		return fmt.Errorf("vaned install: %w", err)
	}
	if err := ctrl.DisableStart(LegacyV1ServiceName); err != nil {
		return fmt.Errorf("vaned install: %w", err)
	}
	if wasRunning {
		ctrl.WaitPortReleased(fmt.Sprintf("127.0.0.1:%d", buildinfo.ProdMixedPort), 3*time.Second)
	}
	return nil
}

// WaitTCPPortFree polls addr until a local TCP listener can bind and close,
// or until timeout elapses.
func WaitTCPPortFree(addr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if ln, err := net.Listen("tcp", addr); err == nil {
			_ = ln.Close()
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func validateCleanAbsPath(raw, field string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("vaned: %s is required", field)
	}
	if strings.ContainsAny(trimmed, "\"\x00\r\n") {
		return "", fmt.Errorf("vaned: %s %q contains illegal quote or control characters", field, raw)
	}
	if !filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("vaned: %s %q must be an absolute path", field, raw)
	}
	return filepath.Clean(trimmed), nil
}

func quoteWinArg(s string) string {
	return `"` + s + `"`
}

// BuildServiceArgs validates and returns the deterministic argument vector passed
// to `vaned.exe` when launched by Windows SCM in Session 0.
func BuildServiceArgs(userSID, dataDir, assetsDir string) ([]string, error) {
	if err := ipc.ValidateUserSID(userSID); err != nil {
		return nil, fmt.Errorf("vaned: invalid --user-sid: %w", err)
	}
	cleanDataDir, err := validateCleanAbsPath(dataDir, "--data-dir")
	if err != nil {
		return nil, err
	}
	args := []string{
		"run",
		"--user-sid", userSID,
		"--data-dir", cleanDataDir,
	}
	if strings.TrimSpace(assetsDir) != "" {
		cleanAssetsDir, aerr := validateCleanAbsPath(assetsDir, "--assets-dir")
		if aerr != nil {
			return nil, aerr
		}
		args = append(args, "--assets-dir", cleanAssetsDir)
	}
	return args, nil
}

// BuildServiceCommandLine constructs the exact Windows SCM lpBinaryPathName command
// line pinning the caller's explicit `--user-sid` and absolute `--data-dir` (plus
// optional `--assets-dir`). It strictly rejects S-1-5-18 (LocalSystem), malformed
// or injected SIDs, and relative paths.
func BuildServiceCommandLine(exePath, userSID, dataDir, assetsDir string) (string, error) {
	cleanExe, err := validateCleanAbsPath(exePath, "executable path")
	if err != nil {
		return "", err
	}
	args, err := BuildServiceArgs(userSID, dataDir, assetsDir)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString(quoteWinArg(cleanExe))
	for i := 0; i < len(args); i++ {
		b.WriteByte(' ')
		if i == 0 || strings.HasPrefix(args[i], "--") {
			b.WriteString(args[i])
		} else {
			b.WriteString(quoteWinArg(args[i]))
		}
	}
	return b.String(), nil
}

// PrepareInstallPlan resolves caller defaults (extracting CurrentUserSID when
// `--user-sid` is omitted while rejecting S-1-5-18 LocalSystem, and converting
// `--data-dir` / `--assets-dir` to absolute paths) into a validated InstallPlan.
func PrepareInstallPlan(in InstallInput) (InstallPlan, error) {
	sidFn := in.CurrentSIDFunc
	if sidFn == nil {
		sidFn = ipc.CurrentUserSID
	}

	userSID := strings.TrimSpace(in.UserSID)
	if userSID == "" {
		detected, err := sidFn()
		if err != nil {
			return InstallPlan{}, fmt.Errorf("vaned install: detect current user SID: %w", err)
		}
		if ipc.IsSystemSID(detected) {
			return InstallPlan{}, errors.New("vaned install: current token is LocalSystem (S-1-5-18); explicit --user-sid <SID> is required")
		}
		userSID = detected
	}
	if err := ipc.ValidateUserSID(userSID); err != nil {
		return InstallPlan{}, fmt.Errorf("vaned install: %w", err)
	}

	exeRaw := strings.TrimSpace(in.ExePath)
	if exeRaw == "" {
		exe, err := os.Executable()
		if err != nil {
			return InstallPlan{}, fmt.Errorf("vaned install: resolve executable path: %w", err)
		}
		exeRaw = exe
	}
	absExe, err := filepath.Abs(exeRaw)
	if err != nil {
		return InstallPlan{}, fmt.Errorf("vaned install: resolve absolute executable path: %w", err)
	}

	localAppData := strings.TrimSpace(in.LocalAppData)
	if localAppData == "" {
		localAppData = os.Getenv("LOCALAPPDATA")
	}
	prof := buildinfo.ResolveProfile(false, localAppData)

	dataRaw := strings.TrimSpace(in.DataDir)
	if dataRaw == "" {
		dataRaw = prof.DataDir
	}
	if strings.TrimSpace(dataRaw) == "" {
		return InstallPlan{}, errors.New("vaned install: --data-dir is required when %LOCALAPPDATA% is empty")
	}
	absDataDir, err := filepath.Abs(dataRaw)
	if err != nil {
		return InstallPlan{}, fmt.Errorf("vaned install: resolve absolute --data-dir: %w", err)
	}

	assetsRaw := strings.TrimSpace(in.AssetsDir)
	var absAssetsDir string
	if assetsRaw != "" {
		absAssetsDir, err = filepath.Abs(assetsRaw)
		if err != nil {
			return InstallPlan{}, fmt.Errorf("vaned install: resolve absolute --assets-dir: %w", err)
		}
	} else {
		candidate := filepath.Join(filepath.Dir(absExe), "resources")
		if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
			absAssetsDir = candidate
		}
	}

	args, err := BuildServiceArgs(userSID, absDataDir, absAssetsDir)
	if err != nil {
		return InstallPlan{}, err
	}
	cmdLine, err := BuildServiceCommandLine(absExe, userSID, absDataDir, absAssetsDir)
	if err != nil {
		return InstallPlan{}, err
	}
	dirSDDL, err := ipc.BuildDataDirSDDL(userSID)
	if err != nil {
		return InstallPlan{}, err
	}

	return InstallPlan{
		ServiceName: buildinfo.ProdServiceName,
		ExePath:     filepath.Clean(absExe),
		Args:        args,
		CommandLine: cmdLine,
		UserSID:     userSID,
		DataDir:     filepath.Clean(absDataDir),
		AssetsDir:   absAssetsDir,
		DataDirSDDL: dirSDDL,
	}, nil
}

// ExecuteInstall creates plan.DataDir, locks its DACL exclusively to SYSTEM +
// Administrators + plan.UserSID, and registers/starts plan.ServiceName in SCM.
func ExecuteInstall(plan InstallPlan, acl ipc.ACLSetter, scm SCMBackend) error {
	if scm == nil {
		return errors.New("vaned install: SCM backend is required")
	}
	if acl == nil {
		acl = ipc.DefaultACLSetter()
	}
	if err := os.MkdirAll(plan.DataDir, 0o700); err != nil {
		return fmt.Errorf("vaned install: create data directory %s: %w", plan.DataDir, err)
	}
	if err := acl.LockDir(plan.DataDir, plan.DataDirSDDL); err != nil {
		return fmt.Errorf("vaned install: lock data directory DACL: %w", err)
	}
	return scm.Install(plan)
}
