package platform

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// mockBackend is a fake system proxy. Every test in this file uses it, so no test
// can change this machine's real setting.
type mockBackend struct {
	mu    sync.Mutex
	state SysProxyState
	err   error
	reads int
}

func (m *mockBackend) Read() (SysProxyState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reads++
	if m.err != nil {
		return SysProxyState{}, m.err
	}
	return m.state, nil
}

func (m *mockBackend) Write(s SysProxyState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.state = s
	return nil
}

func (m *mockBackend) Describe() string { return "mock" }

func newMock(initial SysProxyState) *mockBackend { return &mockBackend{state: initial} }

func TestNoopBackendNeverChangesAnything(t *testing.T) {
	var b SysProxyBackend = NoopSysProxyBackend{}
	if state, err := b.Read(); err != nil || state.Enabled {
		t.Fatalf("noop read: %+v, %v", state, err)
	}
	if err := b.Write(SysProxyState{Enabled: true, Server: "127.0.0.1:1"}); err != nil {
		t.Fatalf("noop write: %v", err)
	}
	// Reading again must still be empty: a no-op backend that remembered a write
	// would lie to the watchdog.
	if state, _ := b.Read(); state.Enabled {
		t.Fatal("the noop backend stored a write")
	}
	if b.Describe() != "noop" {
		t.Fatalf("describe: %q", b.Describe())
	}
}

func TestEnableSavesAndWrites(t *testing.T) {
	dir := t.TempDir()
	original := SysProxyState{Enabled: false}
	mock := newMock(original)
	m := NewProxyManager(mock, dir, 17890)

	if err := m.Enable([]string{"10.0.0.0/8"}); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	got, _ := mock.Read()
	if !got.Enabled || got.Server != "127.0.0.1:17890" {
		t.Fatalf("proxy was not pointed at Vane: %+v", got)
	}
	if !strings.Contains(got.Bypass, "10.*") {
		t.Fatalf("bypass list lost the network: %q", got.Bypass)
	}
	// The backup must exist on disk, since a crash before disable is what it is
	// for.
	if _, err := os.Stat(filepath.Join(dir, bypassBeforeFile)); err != nil {
		t.Fatalf("backup not written: %v", err)
	}
	if status, _ := m.Status(); status != EntryActive {
		t.Fatalf("status: %q", status)
	}
}

func TestDisableRestoresOriginal(t *testing.T) {
	dir := t.TempDir()
	original := SysProxyState{Enabled: true, Server: "127.0.0.1:7899", Bypass: "localhost"}
	mock := newMock(original)
	m := NewProxyManager(mock, dir, 17890)

	if err := m.Enable(nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if err := m.Disable(); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	got, _ := mock.Read()
	if !got.Same(original) {
		t.Fatalf("original setting was not restored: got %+v, want %+v", got, original)
	}
	if _, err := os.Stat(filepath.Join(dir, bypassBeforeFile)); !os.IsNotExist(err) {
		t.Fatal("the backup was not cleared after a successful restore")
	}
}

func TestDisableLeavesSomeoneElsesChange(t *testing.T) {
	// If another program took the setting while Vane held it, putting the old
	// value back would undo that program's change. Leave it alone.
	dir := t.TempDir()
	mock := newMock(SysProxyState{Enabled: false})
	m := NewProxyManager(mock, dir, 17890)

	if err := m.Enable(nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	mock.Write(SysProxyState{Enabled: true, Server: "127.0.0.1:10808"})

	if err := m.Disable(); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	got, _ := mock.Read()
	if got.Server != "127.0.0.1:10808" {
		t.Fatalf("another program's setting was overwritten: %+v", got)
	}
}

func TestCheckDetectsTampering(t *testing.T) {
	dir := t.TempDir()
	mock := newMock(SysProxyState{Enabled: false})
	m := NewProxyManager(mock, dir, 17890)

	if err := m.Enable(nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if status := m.Check(); status != EntryActive {
		t.Fatalf("status after enable: %q", status)
	}

	// Another program changes it.
	mock.Write(SysProxyState{Enabled: true, Server: "127.0.0.1:9999"})
	if status := m.Check(); status != EntryTampered {
		// This is the state the UI must show: traffic the user thinks is proxied
		// is going out directly.
		t.Fatalf("status after tampering: %q, want tampered", status)
	}

	// Repair puts it back.
	if err := m.Repair(nil); err != nil {
		t.Fatalf("Repair: %v", err)
	}
	if status := m.Check(); status != EntryActive {
		t.Fatalf("status after repair: %q", status)
	}
}

func TestCheckReportsUnusedWhenNeverEnabled(t *testing.T) {
	m := NewProxyManager(newMock(SysProxyState{}), t.TempDir(), 17890)
	if status := m.Check(); status != EntryUnused {
		t.Fatalf("status: %q", status)
	}
}

func TestCheckReportsErrorWhenUnreadable(t *testing.T) {
	mock := newMock(SysProxyState{})
	m := NewProxyManager(mock, t.TempDir(), 17890)
	if err := m.Enable(nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	mock.mu.Lock()
	mock.err = os.ErrPermission
	mock.mu.Unlock()

	if status := m.Check(); status != EntryError {
		t.Fatalf("status: %q", status)
	}
}

func TestRestoreOnStartUndoesACrash(t *testing.T) {
	// A crash left Vane's setting in place with a backup on disk. The next start
	// must put it back, or the machine stays pointed at a dead port.
	dir := t.TempDir()
	original := SysProxyState{Enabled: true, Server: "127.0.0.1:7899"}
	mock := newMock(original)
	m := NewProxyManager(mock, dir, 17890)
	if err := m.Enable(nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	// A new manager, as after a restart, with the machine still pointing at Vane.
	m2 := NewProxyManager(mock, dir, 17890)
	restored, err := m2.RestoreOnStart()
	if err != nil {
		t.Fatalf("RestoreOnStart: %v", err)
	}
	if !restored {
		t.Fatal("the crash was not cleaned up")
	}
	got, _ := mock.Read()
	if !got.Same(original) {
		t.Fatalf("not restored: %+v", got)
	}
}

func TestRestoreOnStartLeavesAUserChange(t *testing.T) {
	dir := t.TempDir()
	mock := newMock(SysProxyState{Enabled: false})
	m := NewProxyManager(mock, dir, 17890)
	if err := m.Enable(nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	// The user pointed the machine somewhere else.
	mock.Write(SysProxyState{Enabled: true, Server: "127.0.0.1:8888"})

	m2 := NewProxyManager(mock, dir, 17890)
	restored, err := m2.RestoreOnStart()
	if err != nil {
		t.Fatalf("RestoreOnStart: %v", err)
	}
	if restored {
		t.Fatal("a user's own change was overwritten")
	}
	got, _ := mock.Read()
	if got.Server != "127.0.0.1:8888" {
		t.Fatalf("the user's setting was changed: %+v", got)
	}
}

func TestRestoreOnStartWithoutBackupIsQuiet(t *testing.T) {
	m := NewProxyManager(newMock(SysProxyState{}), t.TempDir(), 17890)
	restored, err := m.RestoreOnStart()
	if err != nil {
		t.Fatalf("RestoreOnStart: %v", err)
	}
	if restored {
		t.Fatal("nothing should have been restored")
	}
}

func TestSecondEnableDoesNotOverwriteTheBackup(t *testing.T) {
	// The backup describes the machine before Vane. A second Enable must not
	// replace it with Vane's own setting, or disabling would leave Vane's value
	// in place as "the original".
	dir := t.TempDir()
	original := SysProxyState{Enabled: true, Server: "127.0.0.1:7899"}
	mock := newMock(original)
	m := NewProxyManager(mock, dir, 17890)

	if err := m.Enable(nil); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if err := m.Enable(nil); err != nil {
		t.Fatalf("second Enable: %v", err)
	}
	if err := m.Disable(); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	got, _ := mock.Read()
	if !got.Same(original) {
		t.Fatalf("the original was lost: got %+v, want %+v", got, original)
	}
}

func TestFormatWindowsBypass(t *testing.T) {
	got := FormatWindowsBypass([]string{
		"10.0.0.0/8",
		"172.16.0.0/12", // not expressible honestly; dropped
		"192.168.1.0/24",
		"203.0.113.7",
		"example.com",
		"2001:db8::/32", // IPv6; dropped
		"*.internal",
	})
	for _, want := range []string{"10.*", "192.168.1.*", "203.0.113.7", "example.com", "*.example.com", "*.internal"} {
		if !strings.Contains(got, want) {
			t.Fatalf("bypass %q missing %q", got, want)
		}
	}
	for _, unwanted := range []string{"172.16.", "2001:db8", "172.20."} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("bypass %q should not contain %q", got, unwanted)
		}
	}
	// Local names must always be there.
	for _, required := range []string{"localhost", "127.*", "<local>"} {
		if !strings.Contains(got, required) {
			t.Fatalf("bypass %q missing %q", got, required)
		}
	}
}

func TestFormatWindowsBypassOverlongFallsBack(t *testing.T) {
	// A list too long for WinINet must be replaced, not truncated: a cut list can
	// end mid-pattern and match something else entirely.
	var entries []string
	for i := 0; i < 500; i++ {
		entries = append(entries, "host"+itoa(i)+".example.com")
	}
	got := FormatWindowsBypass(entries)
	if len(got) > maxWindowsBypass {
		t.Fatalf("list is still %d characters", len(got))
	}
	if got != windowsBypassFallback {
		t.Fatalf("an over-long list should have been replaced by the fallback, got %q", got)
	}
}

func TestFormatWindowsBypassDeduplicates(t *testing.T) {
	got := FormatWindowsBypass([]string{"10.0.0.0/8", "10.0.0.0/8", "10.1.0.0/16"})
	if strings.Count(got, "10.*") != 1 {
		t.Fatalf("duplicate pattern kept: %q", got)
	}
}

func TestSameTreatsWhitespaceAndCaseAsEqual(t *testing.T) {
	a := SysProxyState{Enabled: true, Server: "127.0.0.1:17890", Bypass: "localhost; 127.* ;<local>"}
	b := SysProxyState{Enabled: true, Server: " 127.0.0.1:17890 ", Bypass: "localhost;127.*;<local>"}
	if !a.Same(b) {
		t.Fatal("a harmless rewrite was read as a change")
	}
}

func TestParseServerPort(t *testing.T) {
	cases := map[string]int{
		"127.0.0.1:17890": 17890,
		"17890":           17890,
		"":                0,
		"nonsense:abc":    0,
	}
	for in, want := range cases {
		if got := parseServerPort(in); got != want {
			t.Fatalf("parseServerPort(%q) = %d, want %d", in, got, want)
		}
	}
}

// itoa avoids importing strconv in the test for one call.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
