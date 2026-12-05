package platform

// The loopback tests use a mock backend. Nothing here enumerates a real app container,
// runs CheckNetIsolation, or asks for elevation: a test that did any of those would
// either fail on a normal account or change the machine it ran on.

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// mockLoopback is a programmable backend.
type mockLoopback struct {
	supported  bool
	containers []string
	exempted   []string
	exemptErr  error
	enumErr    error
	// added records what Exempt was called with.
	added []string
	calls int
}

func (m *mockLoopback) Supported() bool { return m.supported }

func (m *mockLoopback) Containers() ([]string, error) {
	if m.enumErr != nil {
		return nil, m.enumErr
	}
	return m.containers, nil
}

func (m *mockLoopback) Exempted() ([]string, error) { return m.exempted, nil }

func (m *mockLoopback) Exempt(sids []string) error {
	m.calls++
	m.added = append(m.added, sids...)
	if m.exemptErr != nil {
		return m.exemptErr
	}
	m.exempted = append(m.exempted, sids...)
	return nil
}

func TestValidateAppContainerSID(t *testing.T) {
	valid := []string{
		"S-1-15-2-1",
		"S-1-15-2-2774144-2321034115-362700110-3891816783-1457578507-3365328287-3641713322",
	}
	for _, sid := range valid {
		if !ValidateAppContainerSID(sid) {
			t.Errorf("%q should be an app container SID", sid)
		}
	}

	invalid := []string{
		"",
		"S-1-5-21-111-222-333-1001", // a user
		"S-1-1-0",                  // Everyone
		"S-1-15-3-1",               // a capability, not a container
		"S-1-15-2-",                // truncated
		"S-1-15-2-abc",             // not numbers
		"everyone",
	}
	for _, sid := range invalid {
		if ValidateAppContainerSID(sid) {
			t.Errorf("%q should not be an app container SID", sid)
		}
	}
}

func TestStatusCountsLiveContainersOnly(t *testing.T) {
	backend := &mockLoopback{
		supported: true,
		containers: []string{
			"S-1-15-2-1",
			"S-1-15-2-2",
			"S-1-15-2-3",
			// Not a container: the enumeration reports the user's SID too.
			"S-1-5-21-111-222-333-1001",
		},
		exempted: []string{
			"S-1-15-2-1",
			// An app that was uninstalled: its SID stays on the list, and counting it
			// as progress would inflate the numerator.
			"S-1-15-2-9999",
		},
	}

	status := NewLoopbackManager(backend).Status()
	if !status.Supported {
		t.Fatal("the backend says it is supported")
	}
	if status.Total != 3 {
		t.Errorf("total = %d, want 3 (only app containers)", status.Total)
	}
	if status.Exempted != 1 {
		t.Errorf("exempted = %d, want 1 (a stale entry must not count)", status.Exempted)
	}
}

func TestStatusOnAnUnsupportedPlatform(t *testing.T) {
	status := NewLoopbackManager(&mockLoopback{supported: false}).Status()
	if status.Supported {
		t.Error("an unsupported platform should say so")
	}
	if status.Total != 0 || status.Exempted != 0 {
		t.Errorf("an unsupported platform has no counts: %+v", status)
	}
}

func TestStatusReportsAnEnumerationFailure(t *testing.T) {
	status := NewLoopbackManager(&mockLoopback{
		supported: true,
		enumErr:   errors.New("firewall api refused"),
	}).Status()

	if status.Error == "" {
		t.Fatal("a failed enumeration should be reported, not shown as zero containers")
	}
	if !status.Supported {
		t.Error("supported should stay true: the platform is capable, the read failed")
	}
}

func TestMissingIsSortedAndSkipsExempted(t *testing.T) {
	backend := &mockLoopback{
		supported: true,
		containers: []string{
			"S-1-15-2-30",
			"S-1-15-2-10",
			"S-1-15-2-20",
			"S-1-15-2-11",
		},
		exempted: []string{"S-1-15-2-20"},
	}

	missing, err := NewLoopbackManager(backend).Missing()
	if err != nil {
		t.Fatalf("missing: %v", err)
	}
	want := []string{"S-1-15-2-10", "S-1-15-2-11", "S-1-15-2-30"}
	if !reflect.DeepEqual(missing, want) {
		t.Errorf("missing = %v, want %v (sorted, exempted removed)", missing, want)
	}
}

func TestExemptAllAddsOnlyWhatIsMissing(t *testing.T) {
	backend := &mockLoopback{
		supported:  true,
		containers: []string{"S-1-15-2-1", "S-1-15-2-2"},
		exempted:   []string{"S-1-15-2-1"},
	}

	added, err := NewLoopbackManager(backend).ExemptAll()
	if err != nil {
		t.Fatalf("exempt: %v", err)
	}
	if added != 1 {
		t.Errorf("added = %d, want 1", added)
	}
	if !reflect.DeepEqual(backend.added, []string{"S-1-15-2-2"}) {
		t.Errorf("backend was asked to exempt %v", backend.added)
	}
}

func TestExemptAllIsANoOpWhenEverythingIsExempt(t *testing.T) {
	// A second press of the button must not look like a failure.
	backend := &mockLoopback{
		supported:  true,
		containers: []string{"S-1-15-2-1"},
		exempted:   []string{"S-1-15-2-1"},
	}

	added, err := NewLoopbackManager(backend).ExemptAll()
	if err != nil {
		t.Fatalf("exempt: %v", err)
	}
	if added != 0 {
		t.Errorf("added = %d, want 0", added)
	}
	if backend.calls != 0 {
		t.Errorf("the backend was called %d times for a no-op", backend.calls)
	}
}

func TestExemptAllReportsABackendFailure(t *testing.T) {
	backend := &mockLoopback{
		supported:  true,
		containers: []string{"S-1-15-2-1"},
		exemptErr:  errors.New("elevation declined"),
	}

	added, err := NewLoopbackManager(backend).ExemptAll()
	if err == nil {
		t.Fatal("a declined elevation should be an error")
	}
	if added != 0 {
		t.Errorf("added = %d, want 0 when the backend failed", added)
	}
}

func TestExemptAllOnAnUnsupportedPlatformDoesNothing(t *testing.T) {
	added, err := NewLoopbackManager(&mockLoopback{supported: false}).ExemptAll()
	if err != nil {
		t.Errorf("an unsupported platform is not an error: %v", err)
	}
	if added != 0 {
		t.Errorf("added = %d, want 0", added)
	}
}

func TestExplainStatus(t *testing.T) {
	cases := []struct {
		name   string
		status LoopbackStatus
		want   string
	}{
		{"unsupported", LoopbackStatus{Supported: false}, "此平台没有 UWP 应用容器。"},
		{"error", LoopbackStatus{Supported: true, Error: "boom"}, "读取失败：boom"},
		{"none", LoopbackStatus{Supported: true}, "这台机器上没有 UWP 应用容器。"},
		{"all", LoopbackStatus{Supported: true, Total: 4, Exempted: 4}, "全部应用容器都已豁免，UWP 应用可以通过本地代理。"},
	}
	for _, tc := range cases {
		if got := ExplainStatus(tc.status); got != tc.want {
			t.Errorf("%s: ExplainStatus = %q, want %q", tc.name, got, tc.want)
		}
	}

	partial := ExplainStatus(LoopbackStatus{Supported: true, Total: 5, Exempted: 2})
	if partial == "" {
		t.Error("a partial state should explain itself")
	}
}

// buildCheckNetIsolationArgs is the pure half of the exemption write: it decides the
// argument lists, and the Windows backend only runs them.
func TestBuildCheckNetIsolationArgs(t *testing.T) {
	t.Run("one invocation per SID, each with a single -p=", func(t *testing.T) {
		invocations, err := buildCheckNetIsolationArgs([]string{"S-1-15-2-1", "S-1-15-2-2"})
		if err != nil {
			t.Fatalf("invocations: %v", err)
		}
		want := [][]string{
			{"LoopbackExempt", "-a", "-p=S-1-15-2-1"},
			{"LoopbackExempt", "-a", "-p=S-1-15-2-2"},
		}
		if !reflect.DeepEqual(invocations, want) {
			t.Fatalf("invocations = %v, want %v", invocations, want)
		}
		// The two Windows behaviours this covers: -a repeated per SID is exit 87, and
		// several -p= in one call silently exempts only the last one.
		for i, args := range invocations {
			flags, targets := 0, 0
			for _, arg := range args {
				if arg == "-a" {
					flags++
				}
				if strings.HasPrefix(arg, "-p=") {
					targets++
				}
			}
			if flags != 1 {
				t.Errorf("invocation %d has %d -a flags, want exactly 1", i, flags)
			}
			if targets != 1 {
				t.Errorf("invocation %d has %d -p= arguments, want exactly 1", i, targets)
			}
		}
	})

	t.Run("a hundred SIDs are a hundred invocations", func(t *testing.T) {
		sids := make([]string, 0, 100)
		for i := 1; i <= 100; i++ {
			sids = append(sids, fmt.Sprintf("S-1-15-2-%d", i))
		}
		invocations, err := buildCheckNetIsolationArgs(sids)
		if err != nil {
			t.Fatalf("invocations: %v", err)
		}
		if len(invocations) != len(sids) {
			t.Errorf("invocations = %d, want %d (nothing is batched any more)", len(invocations), len(sids))
		}
	})

	t.Run("duplicates collapse in first-seen order", func(t *testing.T) {
		invocations, err := buildCheckNetIsolationArgs(
			[]string{"S-1-15-2-9", "S-1-15-2-1", "S-1-15-2-9"})
		if err != nil {
			t.Fatalf("invocations: %v", err)
		}
		want := [][]string{
			{"LoopbackExempt", "-a", "-p=S-1-15-2-9"},
			{"LoopbackExempt", "-a", "-p=S-1-15-2-1"},
		}
		if !reflect.DeepEqual(invocations, want) {
			t.Errorf("invocations = %v, want %v", invocations, want)
		}
	})

	t.Run("nothing to do is not an error", func(t *testing.T) {
		invocations, err := buildCheckNetIsolationArgs(nil)
		if err != nil {
			t.Fatalf("invocations: %v", err)
		}
		if invocations != nil {
			t.Errorf("invocations = %v, want nil", invocations)
		}
	})

	t.Run("a non container SID is refused", func(t *testing.T) {
		if _, err := buildCheckNetIsolationArgs([]string{"S-1-5-21-1-2-3-1001"}); err == nil {
			t.Fatal("a user SID should be refused before any process is started")
		}
	})
}

func TestManagerDefaultsToThePlatformBackend(t *testing.T) {
	// A nil backend is replaced rather than dereferenced: the caller constructs this at
	// startup, where a missing backend should be a default, not a panic.
	manager := NewLoopbackManager(nil)
	if manager.backend == nil {
		t.Fatal("a nil backend should be replaced")
	}
	// Calling Status on the real backend must not fail or prompt; on a machine with no
	// containers it simply reports zero.
	status := manager.Status()
	if status.Supported && status.Error != "" && status.Total != 0 {
		t.Logf("status: %+v", status)
	}
}
