package win32shell

import (
	"path/filepath"
	"runtime"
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

	// Case-insensitive exePath match must still report enabled.
	mgrLower := NewAutoStartManager(AutoStartOptions{
		ExePath: `e:\VANE\desktop\build\vane-desktop.exe`,
		Backend: mem,
	})
	if enLower, lerr := mgrLower.IsEnabled(); lerr != nil || !enLower {
		t.Fatalf("case-insensitive IsEnabled = %v, err=%v; want true", enLower, lerr)
	}

	// Stale legacy v1 executable path in HKCU\...\Run\Vane must report false.
	_ = mem.Set("Vane", `"C:\Program Files\Vane\Vane.exe" --minimized`)
	if enLegacy, lerr := mgr.IsEnabled(); lerr != nil || enLegacy {
		t.Fatalf("legacy v1 path IsEnabled = %v, err=%v; want false", enLegacy, lerr)
	}
	_ = mem.Set("Vane", `C:\Program Files\Vane\Vane.exe --silent`)
	if enUnquoted, lerr := mgr.IsEnabled(); lerr != nil || enUnquoted {
		t.Fatalf("legacy unquoted v1 path IsEnabled = %v, err=%v; want false", enUnquoted, lerr)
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
	devExe := filepath.Join(tmp, "vane-desktop.exe")
	mgr := NewAutoStartManager(AutoStartOptions{
		Dev:       true,
		DataDir:   tmp,
		ExePath:   devExe,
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
		ExePath: devExe,
	})
	en2, err := mgr2.IsEnabled()
	if err != nil || !en2 {
		t.Fatalf("persisted dev IsEnabled = %v, err=%v", en2, err)
	}
}

func TestStripLeadingFlagEmoji(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"🇭🇰 香港 IEPL 01", "香港 IEPL 01"},
		{"🇺🇸 🇹🇼 US-TW Relay", "US-TW Relay"},
		{"🇸🇬新加坡直连", "新加坡直连"},
		{"US-West 01", "US-West 01"},
		{"主力专线", "主力专线"},
		{"🇭🇰", "🇭🇰"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := StripLeadingFlagEmoji(tc.in); got != tc.want {
			t.Fatalf("StripLeadingFlagEmoji(%q) = %q, want %q", tc.in, got, tc.want)
		}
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

func TestEmbeddedTrayIconRendering(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows tray icon DIB rendering test")
	}
	base := loadEmbeddedTrayBaseRGBA()
	if base == nil {
		t.Fatal("expected embedded vane_icon_64.png to decode into non-nil *image.RGBA")
	}
	if base.Bounds().Dx() != 64 || base.Bounds().Dy() != 64 {
		t.Fatalf("expected 64x64 embedded tray base PNG, got %dx%d", base.Bounds().Dx(), base.Bounds().Dy())
	}

	const size = 24 // 150% DPI SM_CXSMICON
	activePix := renderTrayIconPixels(base, size, true)
	idlePix := renderTrayIconPixels(base, size, false)
	if len(activePix) != size*size || len(idlePix) != size*size {
		t.Fatalf("unexpected pixel buffer lengths: active=%d idle=%d", len(activePix), len(idlePix))
	}

	// Exterior corner (0, 0) must be 100% transparent (alpha == 0, zero white halo).
	if (activePix[0] >> 24) != 0 {
		t.Fatalf("expected transparent corner pixel at (0,0), got 0x%08x", activePix[0])
	}

	// Every pixel must satisfy premultiplied alpha invariant (R, G, B <= A).
	for i, px := range activePix {
		a := (px >> 24) & 0xFF
		r := (px >> 16) & 0xFF
		g := (px >> 8) & 0xFF
		b := px & 0xFF
		if r > a || g > a || b > a {
			t.Fatalf("active pixel %d violates premultiplied alpha: a=%d r=%d g=%d b=%d", i, a, r, g, b)
		}
	}

	// Bottom-right badge center (~19, 19 at 24x24) must show #34C759 emerald when active, not when idle.
	dotIdx := 19*size + 19
	actDot := activePix[dotIdx]
	actR := (actDot >> 16) & 0xFF
	actG := (actDot >> 8) & 0xFF
	actB := actDot & 0xFF
	if !(actG > 160 && actG > actR+80 && actG > actB+60) {
		t.Fatalf("expected #34C759 emerald dot at (19,19) when active, got R=%d G=%d B=%d", actR, actG, actB)
	}
	idleDot := idlePix[dotIdx]
	idleR := (idleDot >> 16) & 0xFF
	idleG := (idleDot >> 8) & 0xFF
	if idleG > idleR+80 {
		t.Fatalf("expected no emerald dot when idle, got 0x%08x", idleDot)
	}
}
