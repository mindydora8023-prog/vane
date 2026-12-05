// Package platform holds the pieces that touch the operating system.
//
// This file is the UWP loopback exemption.
//
// Windows sandboxes packaged apps - the ones from the Store, and many modern desktop
// apps - from the machine's loopback interface. That is a good default and it breaks
// every local proxy: the app cannot reach 127.0.0.1:17890, so its traffic goes out
// directly. The fix is an administrative exemption per app container, which is what
// CheckNetIsolation.exe manages.
//
// The rules here, which are the whole reason this is not three lines:
//
//   - Reading is free: enumerating containers and reading the exemption list asks for no
//     rights, so the status is available without a prompt.
//   - Writing needs elevation and changes a machine-wide setting, so it is a deliberate
//     action behind one prompt, never a side effect of turning the proxy on.
//   - Nothing in a test runs CheckNetIsolation.exe. The backend is an interface, and
//     every test uses a mock.
package platform

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
)

// appContainerSID matches an app container SID, e.g. S-1-15-2-1-2-3-4-5-6-7.
//
// The shape matters: the enumeration also returns the user's own SID and capability SIDs,
// and exempting those would be meaningless at best. App containers are S-1-15-2-*.
var appContainerSID = regexp.MustCompile(`^S-1-15-2(-[0-9]+)+$`)

// ValidateAppContainerSID reports whether a SID is an app container's.
func ValidateAppContainerSID(sid string) bool { return appContainerSID.MatchString(sid) }

// LoopbackStatus is what the settings page shows.
type LoopbackStatus struct {
	// Supported is false on a platform with no app containers.
	Supported bool `json:"supported"`
	// Total is how many app containers exist.
	Total int `json:"total"`
	// Exempted is how many of them may reach loopback.
	Exempted int `json:"exempted"`
	// Error is why the status could not be read, when it could not.
	Error string `json:"error,omitempty"`
}

// LoopbackBackend is what the manager needs from the operating system.
//
// An interface because the real implementation opens FirewallAPI and, for a write,
// starts an elevated process: neither belongs in a unit test.
type LoopbackBackend interface {
	// Supported reports whether this platform has app containers.
	Supported() bool
	// Containers returns every app container's SID.
	Containers() ([]string, error)
	// Exempted returns the SIDs already on the loopback exemption list.
	Exempted() ([]string, error)
	// Exempt adds SIDs to the list. It requires elevation.
	Exempt(sids []string) error
}

// LoopbackManager answers questions about UWP loopback and performs the one action.
type LoopbackManager struct {
	backend LoopbackBackend
}

// NewLoopbackManager returns a manager over the platform's backend.
func NewLoopbackManager(backend LoopbackBackend) *LoopbackManager {
	if backend == nil {
		backend = NewLoopbackBackend()
	}
	return &LoopbackManager{backend: backend}
}

// Status reads the current state without changing anything.
func (m *LoopbackManager) Status() LoopbackStatus {
	if m.backend == nil || !m.backend.Supported() {
		return LoopbackStatus{Supported: false}
	}

	containers, err := m.backend.Containers()
	if err != nil {
		return LoopbackStatus{Supported: true, Error: err.Error()}
	}
	exempted, err := m.backend.Exempted()
	if err != nil {
		// A read of the exemption list can fail where the enumeration did not, and the
		// count of containers is still worth showing.
		return LoopbackStatus{Supported: true, Total: countValid(containers), Error: err.Error()}
	}

	return LoopbackStatus{
		Supported: true,
		Total:     countValid(containers),
		Exempted:  countExempted(containers, exempted),
	}
}

// Missing returns the app containers that are not yet exempted, sorted.
//
// Sorted so a caller's log and the UI agree on the order, and so two reads that differ
// only in the enumeration's order produce the same answer.
func (m *LoopbackManager) Missing() ([]string, error) {
	if m.backend == nil || !m.backend.Supported() {
		return nil, nil
	}
	containers, err := m.backend.Containers()
	if err != nil {
		return nil, err
	}
	exempted, err := m.backend.Exempted()
	if err != nil {
		return nil, err
	}

	already := map[string]bool{}
	for _, sid := range exempted {
		already[sid] = true
	}

	var missing []string
	for _, sid := range containers {
		if !ValidateAppContainerSID(sid) || already[sid] {
			continue
		}
		missing = append(missing, sid)
	}
	sort.Strings(missing)
	return missing, nil
}

// ExemptAll exempts every app container that is not exempted yet.
//
// It returns how many it added. Zero is not an error: it means the machine was already
// in the state the caller wanted, and reporting that as a failure would make every
// second press of a button look broken.
func (m *LoopbackManager) ExemptAll() (int, error) {
	missing, err := m.Missing()
	if err != nil {
		return 0, err
	}
	if len(missing) == 0 {
		return 0, nil
	}
	if err := m.backend.Exempt(missing); err != nil {
		return 0, err
	}
	return len(missing), nil
}

// countValid counts the SIDs that are app containers.
func countValid(sids []string) int {
	count := 0
	for _, sid := range sids {
		if ValidateAppContainerSID(sid) {
			count++
		}
	}
	return count
}

// buildCheckNetIsolationArgs turns SIDs into the argument lists for
// CheckNetIsolation.exe: one invocation per SID, and never more.
//
// This is one SID per process because of two measured behaviours of the tool, both
// of which produce a command that looks like it worked:
//
//   - `-a` given once per SID (`-a -p=A -a -p=B`) is rejected with exit code 87 and
//     a usage banner.
//   - `-a -p=A -p=B` exits 0 and silently applies only the last SID. Nothing on
//     stdout or stderr says that A was ignored, so a batched call reports success
//     while exempting one app out of the batch.
//
// The cost is a process per SID, which measures at roughly 28 ms each: a few seconds
// for a machine with a hundred app containers, once, when a person presses the
// button. A silent no-op is worse than a slow button.
//
// Duplicates are dropped in first-seen order: adding the same exemption twice is
// harmless to Windows, but it costs a process and would make the count the caller
// reports wrong.
func buildCheckNetIsolationArgs(sids []string) ([][]string, error) {
	seen := make(map[string]bool, len(sids))
	unique := make([]string, 0, len(sids))
	for _, sid := range sids {
		if !ValidateAppContainerSID(sid) {
			return nil, fmt.Errorf("platform: %q is not an app container SID", sid)
		}
		if seen[sid] {
			continue
		}
		seen[sid] = true
		unique = append(unique, sid)
	}
	if len(unique) == 0 {
		return nil, nil
	}

	invocations := make([][]string, 0, len(unique))
	for _, sid := range unique {
		invocations = append(invocations, []string{"LoopbackExempt", "-a", "-p=" + sid})
	}
	return invocations, nil
}

// countExempted counts app containers that are both present and exempted.
//
// The exemption list can hold SIDs for apps that have since been uninstalled, so the
// count is of live containers, not of list entries: "3 / 40" is what a user reads as
// progress, and an inflated numerator would be misleading.
func countExempted(containers, exempted []string) int {
	already := map[string]bool{}
	for _, sid := range exempted {
		already[sid] = true
	}
	count := 0
	for _, sid := range containers {
		if ValidateAppContainerSID(sid) && already[sid] {
			count++
		}
	}
	return count
}

// errNoLoopback is returned when a platform has no app containers.
var errNoLoopback = errors.New("platform: loopback exemptions are a Windows feature")

// ExplainStatus is what the UI shows under the numbers.
func ExplainStatus(status LoopbackStatus) string {
	switch {
	case !status.Supported:
		return "此平台没有 UWP 应用容器。"
	case status.Error != "":
		return fmt.Sprintf("读取失败：%s", status.Error)
	case status.Total == 0:
		return "这台机器上没有 UWP 应用容器。"
	case status.Exempted >= status.Total:
		return "全部应用容器都已豁免，UWP 应用可以通过本地代理。"
	default:
		return fmt.Sprintf("%d 个应用容器尚未豁免，它们无法连接本地代理端口。", status.Total-status.Exempted)
	}
}
