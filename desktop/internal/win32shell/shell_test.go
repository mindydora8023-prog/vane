package win32shell

import (
	"path/filepath"
	"strings"
	"testing"
)

type memRunBackend struct {
	entries map[string]string
}

func (m *memRunBackend) Get(name string) (string, bool, error) {
	v, ok := m.entries[name]
	return v, ok, nil
}

func (m *memRunBackend) Set(name, command string) error {
	if m.entries == nil {
		m.entries = map[string]string{}
	}
	m.entries[name] = command
	return nil
}

func (m *memRunBackend) Delete(name string) error {
	delete(m.entries, name)
	return nil
}

func TestAutoStartManager(t *testing.T) {
	mem := &memRunBackend{}
	mgr := NewAutoStartManager(AutoStartOptions{
		ExePath: `E:\vane\desktop\build\vane-desktop.exe`,
		Backend: mem,
	})

	en, err := mgr.IsEnabled()
	if err != nil || en {
		t.Fatalf("initial IsEnabled = %v, err=%v; want false", en, err)
	}

	if err := mgr.SetEnabled(true); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	en, err = mgr.IsEnabled()
	if err != nil || !en {
		t.Fatalf("after enable IsEnabled = %v, err=%v; want true", en, err)
	}
	wantCmd := `"E:\vane\desktop\build\vane-desktop.exe" --minimized`
	if got := mem.entries["Vane"]; got != wantCmd {
		t.Fatalf("registered command = %q, want %q", got, wantCmd)
	}

	if err := mgr.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	en, _ = mgr.IsEnabled()
	if en {
		t.Fatalf("expected autostart disabled after SetEnabled(false)")
	}
}

func TestAutoStartDevFileIsolation(t *testing.T) {
	tmp := t.TempDir()
	mgr := NewAutoStartManager(AutoStartOptions{
		Dev:       true,
		DataDir:   tmp,
		ExePath:   `E:\vane\desktop\build\vane-desktop.exe`,
		ExtraArgs: []string{"--dev"},
	})
	if err := mgr.SetEnabled(true); err != nil {
		t.Fatalf("dev SetEnabled(true): %v", err)
	}
	en, err := mgr.IsEnabled()
	if err != nil || !en {
		t.Fatalf("dev IsEnabled = %v, err=%v", en, err)
	}
	// Verify persistence across new manager instance in tmp dir without touching HKCU.
	mgr2 := NewAutoStartManager(AutoStartOptions{
		Dev:     true,
		DataDir: tmp,
		ExePath: filepath.Join(tmp, "vane-desktop.exe"),
	})
	en2, err := mgr2.IsEnabled()
	if err != nil || !en2 {
		t.Fatalf("persisted dev IsEnabled = %v, err=%v", en2, err)
	}
}

func TestBuildTerminalProxyCommand(t *testing.T) {
	ps, err := BuildTerminalProxyCommand("powershell", 17891)
	if err != nil || !strings.Contains(ps, `$env:HTTP_PROXY="http://127.0.0.1:17891"`) || !strings.Contains(ps, `socks5://127.0.0.1:17891`) {
		t.Fatalf("unexpected powershell cmd: %q, err=%v", ps, err)
	}
	cmd, err := BuildTerminalProxyCommand("cmd", 17891)
	if err != nil || !strings.Contains(cmd, "set HTTP_PROXY=http://127.0.0.1:17891") {
		t.Fatalf("unexpected cmd: %q, err=%v", cmd, err)
	}
	bash, err := BuildTerminalProxyCommand("bash", 17891)
	if err != nil || !strings.Contains(bash, `export http_proxy="http://127.0.0.1:17891"`) {
		t.Fatalf("unexpected bash: %q, err=%v", bash, err)
	}
}

func TestResolveEffectiveTheme(t *testing.T) {
	if got := ResolveEffectiveTheme("system", true); got != "light" {
		t.Fatalf("system+light => %q", got)
	}
	if got := ResolveEffectiveTheme("system", false); got != "dark" {
		t.Fatalf("system+dark => %q", got)
	}
	if got := ResolveEffectiveTheme("dark", true); got != "dark" {
		t.Fatalf("dark+light => %q", got)
	}
	if got := ResolveEffectiveTheme("light", false); got != "light" {
		t.Fatalf("light+dark => %q", got)
	}
}
