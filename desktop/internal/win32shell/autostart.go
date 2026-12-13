package win32shell

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	runRegistryKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	prodRunValueName   = "Vane"
)

// RunRegistryBackend abstracts HKCU\...\Run persistence so unit tests and --dev
// mode never touch or clobber the host machine's active v0.6.0 autostart entry.
type RunRegistryBackend interface {
	Get(name string) (string, bool, error)
	Set(name, command string) error
	Delete(name string) error
}

// AutoStartManager manages silent-to-tray login startup (--minimized).
type AutoStartManager struct {
	valueName string
	exePath   string
	extraArgs []string
	backend   RunRegistryBackend
}

// AutoStartOptions configures an AutoStartManager.
type AutoStartOptions struct {
	Dev       bool
	DataDir   string
	ExePath   string
	ExtraArgs []string
	Backend   RunRegistryBackend
}

// NewAutoStartManager constructs an AutoStartManager. When Dev is true and no
// explicit Backend is supplied, it persists to <DataDir>/desktop-autostart.json
// so --dev runs never overwrite the host's production HKCU\...\Run\Vane entry.
func NewAutoStartManager(opts AutoStartOptions) *AutoStartManager {
	exePath := strings.TrimSpace(opts.ExePath)
	if exePath == "" {
		if resolved, err := os.Executable(); err == nil {
			exePath = resolved
		}
	}
	backend := opts.Backend
	if backend == nil {
		if opts.Dev {
			dir := strings.TrimSpace(opts.DataDir)
			if dir == "" {
				dir = os.TempDir()
			}
			backend = newFileRunBackend(filepath.Join(dir, "desktop-autostart.json"))
		} else {
			backend = defaultPlatformRunBackend()
		}
	}
	return &AutoStartManager{
		valueName: prodRunValueName,
		exePath:   exePath,
		extraArgs: append([]string(nil), opts.ExtraArgs...),
		backend:   backend,
	}
}

// Command returns the exact "--minimized" command registered for login startup.
func (m *AutoStartManager) Command() string {
	parts := []string{fmt.Sprintf(`"%s"`, m.exePath), "--minimized"}
	for _, a := range m.extraArgs {
		t := strings.TrimSpace(a)
		if t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// IsEnabled reports whether login silent autostart is currently enabled and
// points to the current executable path (case-insensitive, rejecting stale v1 paths).
func (m *AutoStartManager) IsEnabled() (bool, error) {
	if m == nil || m.backend == nil {
		return false, nil
	}
	val, ok, err := m.backend.Get(m.valueName)
	if err != nil {
		return false, err
	}
	trimmed := strings.TrimSpace(val)
	if !ok || trimmed == "" {
		return false, nil
	}
	if strings.TrimSpace(m.exePath) == "" {
		return true, nil
	}
	regExe := extractCommandExePath(trimmed)
	if regExe == "" {
		return false, nil
	}
	return sameWindowsExePath(regExe, m.exePath), nil
}

func extractCommandExePath(cmd string) string {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		rest := s[1:]
		if end := strings.IndexByte(rest, '"'); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
		return strings.TrimSpace(strings.Trim(s, `"`))
	}
	lower := strings.ToLower(s)
	if idx := strings.Index(lower, ".exe"); idx >= 0 {
		after := idx + 4
		if after == len(s) || unicode.IsSpace(rune(s[after])) {
			return strings.TrimSpace(s[:after])
		}
	}
	if fields := strings.Fields(s); len(fields) > 0 {
		return fields[0]
	}
	return ""
}

func sameWindowsExePath(a, b string) bool {
	na := filepath.Clean(strings.ReplaceAll(strings.TrimSpace(a), "/", `\`))
	nb := filepath.Clean(strings.ReplaceAll(strings.TrimSpace(b), "/", `\`))
	return na != "" && nb != "" && strings.EqualFold(na, nb)
}

// StripLeadingFlagEmoji strips leading Unicode Regional Indicator flag symbols
// (U+1F1E6..U+1F1FF), variation selectors (U+FE0F), and separating whitespace
// so Win32 GDI menus never render broken two-letter Regional Indicator glyphs.
func StripLeadingFlagEmoji(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	consumed := 0
	sawFlag := false
	for idx, r := range trimmed {
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			sawFlag = true
			consumed = idx + utf8.RuneLen(r)
		} else if sawFlag && (r == 0xFE0F || unicode.IsSpace(r)) {
			consumed = idx + utf8.RuneLen(r)
		} else {
			break
		}
	}
	if !sawFlag || consumed <= 0 {
		return trimmed
	}
	stripped := strings.TrimSpace(trimmed[consumed:])
	if stripped == "" {
		return trimmed
	}
	return stripped
}

// SetEnabled enables or disables login silent autostart (--minimized).
func (m *AutoStartManager) SetEnabled(enabled bool) error {
	if m == nil || m.backend == nil {
		return errors.New("autostart: backend unavailable")
	}
	if !enabled {
		return m.backend.Delete(m.valueName)
	}
	if strings.TrimSpace(m.exePath) == "" {
		return errors.New("autostart: executable path is empty")
	}
	return m.backend.Set(m.valueName, m.Command())
}

// BuildTerminalProxyCommand formats terminal proxy environment variable commands
// for PowerShell, CMD, or Bash targeting 127.0.0.1:<port>.
func BuildTerminalProxyCommand(shell string, port uint16) (string, error) {
	if port == 0 {
		port = 17890
	}
	httpURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	socksURL := fmt.Sprintf("socks5://127.0.0.1:%d", port)

	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "powershell", "pwsh", "ps":
		return fmt.Sprintf(
			`$env:HTTP_PROXY="%s"; $env:HTTPS_PROXY="%s"; $env:ALL_PROXY="%s"`,
			httpURL, httpURL, socksURL,
		), nil
	case "cmd", "bat":
		return fmt.Sprintf(
			`set HTTP_PROXY=%s&& set HTTPS_PROXY=%s&& set ALL_PROXY=%s`,
			httpURL, httpURL, socksURL,
		), nil
	case "bash", "sh", "zsh":
		return fmt.Sprintf(
			`export http_proxy="%s" https_proxy="%s" all_proxy="%s"`,
			httpURL, httpURL, socksURL,
		), nil
	default:
		return "", fmt.Errorf("unsupported shell %q", shell)
	}
}

// ResolveEffectiveTheme maps a LocalConfig theme preference ("system" | "light" | "dark")
// and the OS AppsUseLightTheme boolean into "light" or "dark".
func ResolveEffectiveTheme(pref string, systemLight bool) string {
	switch strings.ToLower(strings.TrimSpace(pref)) {
	case "light":
		return "light"
	case "dark":
		return "dark"
	default:
		if systemLight {
			return "light"
		}
		return "dark"
	}
}

type fileRunBackend struct {
	path string
}

func newFileRunBackend(path string) *fileRunBackend {
	return &fileRunBackend{path: path}
}

func (b *fileRunBackend) readMap() map[string]string {
	raw, err := os.ReadFile(b.path)
	if err != nil {
		return map[string]string{}
	}
	var m map[string]string
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return map[string]string{}
	}
	return m
}

func (b *fileRunBackend) writeMap(m map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(b.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(b.path, append(raw, '\n'), 0o600)
}

func (b *fileRunBackend) Get(name string) (string, bool, error) {
	m := b.readMap()
	v, ok := m[name]
	return v, ok, nil
}

func (b *fileRunBackend) Set(name, command string) error {
	m := b.readMap()
	m[name] = command
	return b.writeMap(m)
}

func (b *fileRunBackend) Delete(name string) error {
	m := b.readMap()
	if _, ok := m[name]; !ok {
		return nil
	}
	delete(m, name)
	return b.writeMap(m)
}
