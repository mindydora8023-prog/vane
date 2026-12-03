package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDriver is a minimal Driver used to pin the interface's contract: an
// engine that is not started reports ErrNotRunning from Reload, Stop is safe to
// repeat, and Status reflects Start and Stop.
type fakeDriver struct {
	mu      sync.Mutex
	running bool
	info    RunningInfo
	reloads int
}

func (d *fakeDriver) Start(ctx context.Context, cfg RunConfig) (RunningInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if cfg.ControllerAddr == "" || cfg.ControllerSecret == "" {
		return RunningInfo{}, errors.New("fake: controller required")
	}
	d.running = true
	d.info = RunningInfo{
		ControllerEndpoint: cfg.ControllerAddr,
		ControllerSecret:   cfg.ControllerSecret,
		PID:                4242,
		Mode:               cfg.Mode,
		StartedAt:          time.Now(),
	}
	return d.info, nil
}

func (d *fakeDriver) Reload(ctx context.Context, configBytes []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.running {
		return ErrNotRunning
	}
	d.reloads++
	return nil
}

func (d *fakeDriver) Stop(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.running = false
	return nil
}

func (d *fakeDriver) Status(ctx context.Context) (DriverStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.running {
		return DriverStatus{}, nil
	}
	return DriverStatus{
		Running:            true,
		PID:                d.info.PID,
		Mode:               d.info.Mode,
		ControllerEndpoint: d.info.ControllerEndpoint,
		StartedAt:          d.info.StartedAt,
	}, nil
}

func TestDriverLifecycle(t *testing.T) {
	ctx := context.Background()
	var d Driver = &fakeDriver{}

	if err := d.Reload(ctx, []byte("x")); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Reload before Start: want ErrNotRunning, got %v", err)
	}
	status, err := d.Status(ctx)
	if err != nil {
		t.Fatalf("Status before Start: %v", err)
	}
	if status.Running {
		t.Fatal("Status before Start: want not running")
	}

	info, err := d.Start(ctx, RunConfig{
		ConfigBytes:      []byte("mixed-port: 17890\n"),
		WorkDir:          t.TempDir(),
		ControllerAddr:   "127.0.0.1:51321",
		ControllerSecret: "secret",
		Mode:             ModeTUN,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if info.Mode != ModeTUN {
		t.Fatalf("Start mode: want %q, got %q", ModeTUN, info.Mode)
	}
	if info.ControllerEndpoint != "127.0.0.1:51321" {
		t.Fatalf("controller endpoint: got %q", info.ControllerEndpoint)
	}

	if err := d.Reload(ctx, []byte("mixed-port: 17890\n")); err != nil {
		t.Fatalf("Reload while running: %v", err)
	}
	status, err = d.Status(ctx)
	if err != nil || !status.Running {
		t.Fatalf("Status while running: %+v, %v", status, err)
	}

	if err := d.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := d.Stop(ctx); err != nil {
		t.Fatalf("Stop twice: %v", err)
	}
	if err := d.Reload(ctx, []byte("x")); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Reload after Stop: want ErrNotRunning, got %v", err)
	}
}

// TestCoreHasNoMihomoDependency keeps the Windows side free of mihomo's
// dependency tree and its Go version floor. Only cmd/android-bridge, which has
// its own go.mod, may depend on mihomo.
func TestCoreHasNoMihomoDependency(t *testing.T) {
	root := moduleRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	// Only a require line counts. The file may mention mihomo in a comment
	// saying it must not be depended on.
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "//") {
			continue
		}
		if strings.Contains(line, "metacubex/mihomo") {
			t.Fatalf("core/go.mod requires mihomo (%q); the core must stay buildable without it", line)
		}
	}

	// Walk every .go file under the module and fail on an mihomo import, so a
	// stray import cannot reintroduce the dependency without touching go.mod.
	// This file is skipped: it holds the needle itself, as a string.
	selfPath, _ := filepath.Abs("driver_test.go")
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		if abs, absErr := filepath.Abs(path); absErr == nil && abs == selfPath {
			return nil
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		if importsMihomo(string(body)) {
			t.Errorf("%s imports mihomo; move it to cmd/android-bridge", path)
		}
		return nil
	})

}

// importsMihomo reports whether a Go file's import block names mihomo. It looks
// at the import statements rather than the whole file, so a comment or a string
// that mentions the module is not mistaken for a dependency.
func importsMihomo(src string) bool {
	const needle = "github.com/metacubex/mihomo"
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.Contains(trimmed, needle) {
			continue
		}
		// An import line starts with a quote, or with an alias then a quote.
		if strings.HasPrefix(trimmed, `"`) || strings.HasPrefix(trimmed, "`") ||
			strings.Contains(trimmed, ` "`) || strings.HasPrefix(trimmed, "_ ") ||
			strings.HasPrefix(trimmed, ". ") {
			return true
		}
	}
	return false
}

// moduleRoot walks up from the test's directory to the directory holding
// go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}
