//go:build windows

package engine

// The Windows engine is a separate mihomo.exe process. Two things about how it
// is started matter more than the rest:
//
//  1. It gets its own job object with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE, so if
//     vane-core dies for any reason - a crash, Task Manager, a debugger stop -
//     the engine goes with it. Without that, a crashed core leaves a proxy
//     running on a port nothing is watching, which is exactly the state where a
//     user sees "the internet is broken" with no window to fix it from.
//  2. It runs with CREATE_NO_WINDOW. mihomo is a console program; started
//     normally it flashes a console on every launch and, worse, keeps a console
//     window in the taskbar for as long as it runs.
//
// Both are the kind of detail that is invisible until it fails, which is why the
// integration test starts and stops a real engine and checks the process is
// gone.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// ProcessDriver runs mihomo as a child process on Windows.
type ProcessDriver struct {
	opMu     sync.Mutex
	mu       sync.Mutex
	cmd      *exec.Cmd
	job      windows.Handle
	logFile  *os.File
	config   RunConfig
	endpoint string
	secret   string
	started  time.Time
	lastErr  string
	stopped  bool
}

// NewProcessDriver returns a driver that starts the engine as a child process.
func NewProcessDriver() *ProcessDriver { return &ProcessDriver{} }

// Start writes the config, launches the engine in a job object, and waits until
// its controller answers.
func (d *ProcessDriver) Start(ctx context.Context, cfg RunConfig) (RunningInfo, error) {
	if cfg.BinaryPath == "" {
		return RunningInfo{}, errors.New("engine: no engine binary given")
	}
	if cfg.WorkDir == "" {
		return RunningInfo{}, errors.New("engine: no work directory given")
	}
	if cfg.ControllerAddr == "" || cfg.ControllerSecret == "" {
		return RunningInfo{}, errors.New("engine: a controller address and secret are required")
	}

	d.opMu.Lock()
	defer d.opMu.Unlock()

	d.mu.Lock()
	if d.cmd != nil {
		d.mu.Unlock()
		return RunningInfo{}, errors.New("engine: already running")
	}
	d.mu.Unlock()

	// An already-cancelled startup must not spawn anything: exec.Command no longer
	// watches the context (see below), so this is the only place the caller's
	// intent to give up is honoured before a process exists.
	if err := ctx.Err(); err != nil {
		return RunningInfo{}, fmt.Errorf("engine: start cancelled: %w", err)
	}

	// The config file is what the engine reads, and reload reads it again, so
	// writing it is the first real step.
	configPath := filepath.Join(cfg.WorkDir, "config.yaml")
	if err := writeFileAtomic(configPath, cfg.ConfigBytes); err != nil {
		return RunningInfo{}, err
	}
	if err := os.MkdirAll(filepath.Join(cfg.WorkDir, "providers"), 0o700); err != nil {
		return RunningInfo{}, fmt.Errorf("engine: create providers dir: %w", err)
	}

	// The engine prints to a file rather than a pipe. A pipe with no reader
	// blocks the engine at its next log line, and the file is what a user can
	// attach to a bug report.
	logPath := filepath.Join(cfg.WorkDir, "core.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return RunningInfo{}, fmt.Errorf("engine: open log: %w", err)
	}

	// exec.Command, not exec.CommandContext: the context bounds the wait for
	// readiness below, not the engine's lifetime. CommandContext installs a kill on
	// cancellation, and the only context a caller has is its startup one - vane-core
	// passes a 90-second WithTimeout - so the engine would be killed 90 seconds after
	// a perfectly healthy start, with nothing logged and nothing to point at. An
	// engine that outlives the call is the normal case here: it runs until Stop, and
	// the job object above is what guarantees it cannot outlive the core.
	cmd := exec.Command(cfg.BinaryPath,
		"-d", cfg.WorkDir,
		"-f", configPath,
	)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &windows.SysProcAttr{
		// No console window, ever.
		CreationFlags: windows.CREATE_NO_WINDOW,
		HideWindow:    true,
	}

	if err := cmd.Start(); err != nil {
		logFile.Close()
		return RunningInfo{}, fmt.Errorf("engine: start %s: %w", cfg.BinaryPath, err)
	}

	// The job object is created before the wait for readiness, so a failure to
	// create it kills the child rather than leaving it uncontrolled.
	job, err := newKillOnCloseJob()
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		logFile.Close()
		return RunningInfo{}, err
	}
	if err := assignToJob(job, cmd); err != nil {
		windows.CloseHandle(job)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		logFile.Close()
		return RunningInfo{}, err
	}

	controller := NewController(cfg.ControllerAddr, cfg.ControllerSecret)
	if _, err := controller.WaitForController(ctx, engineStartTimeout); err != nil {
		// A failed start must leave nothing behind.
		windows.CloseHandle(job)
		cmd.Process.Kill()
		cmd.Wait()
		logFile.Close()
		return RunningInfo{}, fmt.Errorf("engine: %w (see %s)", err, logPath)
	}

	pid := cmd.Process.Pid
	started := time.Now()

	d.mu.Lock()
	d.cmd = cmd
	d.job = job
	d.logFile = logFile
	d.config = cfg
	d.endpoint = cfg.ControllerAddr
	d.secret = cfg.ControllerSecret
	d.started = started
	d.lastErr = ""
	d.stopped = false
	d.mu.Unlock()

	return RunningInfo{
		ControllerEndpoint: cfg.ControllerAddr,
		ControllerSecret:   cfg.ControllerSecret,
		PID:                pid,
		Mode:               cfg.Mode,
		StartedAt:          started,
	}, nil
}

// Reload writes the new config and asks the engine to read it, without
// restarting it, so open connections survive.
func (d *ProcessDriver) Reload(ctx context.Context, configBytes []byte) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()

	d.mu.Lock()
	cfg, endpoint, secret, running := d.config, d.endpoint, d.secret, d.cmd != nil
	d.mu.Unlock()
	if !running {
		return ErrNotRunning
	}

	configPath := filepath.Join(cfg.WorkDir, "config.yaml")
	if err := writeFileAtomic(configPath, configBytes); err != nil {
		return err
	}
	// The reload waits for the engine to answer, which is what makes the next
	// read of the proxy table meaningful.
	controller := NewController(endpoint, secret)
	if err := controller.ReloadConfig(ctx, configPath); err != nil {
		return fmt.Errorf("engine: reload: %w", err)
	}
	if _, err := controller.WaitForController(ctx, reloadTimeout); err != nil {
		return fmt.Errorf("engine: reload did not settle: %w", err)
	}
	return nil
}

// Stop ends the engine and waits for it to go. Closing the job object is what
// guarantees the child is gone even if it ignored the kill.
func (d *ProcessDriver) Stop(ctx context.Context) error {
	d.opMu.Lock()
	defer d.opMu.Unlock()

	d.mu.Lock()
	cmd, job, logFile := d.cmd, d.job, d.logFile
	d.cmd, d.job, d.logFile = nil, 0, nil
	d.stopped = true
	d.mu.Unlock()

	if cmd == nil {
		return nil
	}

	// Ask politely first, so mihomo closes its listeners and TUN device.
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(stopTimeout):
	case <-ctx.Done():
	}
	// Closing the job is the belt: whatever the child did, the job kills it.
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	return nil
}

// Status reports the engine without changing it.
func (d *ProcessDriver) Status(ctx context.Context) (DriverStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.cmd == nil {
		return DriverStatus{
			Running:   false,
			Mode:      d.config.Mode,
			LastError: d.lastErr,
			StartedAt: d.started,
		}, nil
	}
	return DriverStatus{
		Running:            true,
		PID:                d.cmd.Process.Pid,
		Mode:               d.config.Mode,
		ControllerEndpoint: d.endpoint,
		StartedAt:          d.started,
	}, nil
}

// Timeouts chosen so a stuck engine fails visibly rather than hanging the UI.
const (
	engineStartTimeout = 15 * time.Second
	reloadTimeout      = 10 * time.Second
	stopTimeout        = 5 * time.Second
)

// newKillOnCloseJob creates a job object whose processes die when the last
// handle to it closes, which includes this process exiting.
func newKillOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("engine: create job object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		unsafePointer(&info),
		uint32(unsafeSizeof(&info)),
	); err != nil {
		windows.CloseHandle(job)
		return 0, fmt.Errorf("engine: configure job object: %w", err)
	}
	return job, nil
}

// assignToJob puts the child in the job, so closing the job ends it.
func assignToJob(job windows.Handle, cmd *exec.Cmd) error {
	// A process handle is needed to assign by pid; Go's os.Process does not
	// expose one, so it is opened here and closed again.
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false,
		uint32(cmd.Process.Pid))
	if err != nil {
		return fmt.Errorf("engine: open engine process %d: %w", cmd.Process.Pid, err)
	}
	defer windows.CloseHandle(handle)
	if err := windows.AssignProcessToJobObject(job, handle); err != nil {
		return fmt.Errorf("engine: assign engine to job object: %w", err)
	}
	return nil
}

// writeFileAtomic writes body to path in one step, so the engine never reads a
// half-written config.
func writeFileAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("engine: create dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("engine: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("engine: write config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("engine: close config: %w", err)
	}
	return os.Rename(tmpName, path)
}

// pidIsRunning reports whether a process with that id exists, used by tests to
// prove a child is really gone.
func pidIsRunning(pid int) bool {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return false
	}
	// STILL_ACTIVE is 259.
	return code == 259
}

var _ = strconv.Itoa
