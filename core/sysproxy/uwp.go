package sysproxy

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
)

var appContainerSIDPattern = regexp.MustCompile(`^S-1-15-2(-[0-9]+)+$`)

// ValidateAppContainerSID reports whether sid is a valid Windows AppContainer SID (S-1-15-2-*).
func ValidateAppContainerSID(sid string) bool {
	return appContainerSIDPattern.MatchString(sid)
}

// UWPStatus describes Windows UWP AppContainer loopback exemption coverage.
type UWPStatus struct {
	Supported bool   `json:"supported"`
	Total     int    `json:"total"`
	Exempted  int    `json:"exempted"`
	Error     string `json:"error,omitempty"`
}

// UWPBackend abstracts AppContainer enumeration and CheckNetIsolation invocation.
type UWPBackend interface {
	Supported() bool
	Containers() ([]string, error)
	Exempted() ([]string, error)
	Exempt(sids []string) error
}

// UWPLoopbackStatus inspects the current user's UWP loopback exemption coverage.
// On non-Windows platforms it returns UWPStatus{Supported: false}.
func UWPLoopbackStatus() UWPStatus {
	return UWPLoopbackStatusWith(defaultUWPBackend())
}

// UWPLoopbackStatusWith inspects UWP loopback exemption coverage against b.
func UWPLoopbackStatusWith(b UWPBackend) UWPStatus {
	if b == nil || !b.Supported() {
		return UWPStatus{Supported: false}
	}
	containers, err := b.Containers()
	if err != nil {
		return UWPStatus{Supported: true, Error: err.Error()}
	}
	total, validSet := uniqueAppContainerSIDs(containers)
	exempted, err := b.Exempted()
	if err != nil {
		return UWPStatus{Supported: true, Total: total, Error: err.Error()}
	}
	exemptCount := 0
	seenExempt := make(map[string]struct{}, len(exempted))
	for _, sid := range exempted {
		if _, ok := validSet[sid]; !ok {
			continue
		}
		if _, dup := seenExempt[sid]; dup {
			continue
		}
		seenExempt[sid] = struct{}{}
		exemptCount++
	}
	return UWPStatus{
		Supported: true,
		Total:     total,
		Exempted:  exemptCount,
	}
}

// ExemptAllUWP exempts all installed UWP AppContainers not yet on the loopback
// exemption list and returns the count of newly exempted containers.
func ExemptAllUWP() (int, error) {
	return ExemptAllUWPWith(defaultUWPBackend())
}

// ExemptAllUWPWith exempts all non-exempted UWP AppContainers using b.
func ExemptAllUWPWith(b UWPBackend) (int, error) {
	if b == nil || !b.Supported() {
		return 0, errors.New("sysproxy: UWP loopback exemption is only supported on Windows")
	}
	containers, err := b.Containers()
	if err != nil {
		return 0, err
	}
	exempted, err := b.Exempted()
	if err != nil {
		return 0, err
	}

	already := make(map[string]struct{}, len(exempted))
	for _, sid := range exempted {
		already[sid] = struct{}{}
	}

	_, validSet := uniqueAppContainerSIDs(containers)
	missing := make([]string, 0, len(validSet))
	for sid := range validSet {
		if _, ok := already[sid]; !ok {
			missing = append(missing, sid)
		}
	}
	sort.Strings(missing)
	if len(missing) == 0 {
		return 0, nil
	}
	if err := b.Exempt(missing); err != nil {
		return 0, err
	}
	return len(missing), nil
}

func uniqueAppContainerSIDs(sids []string) (int, map[string]struct{}) {
	set := make(map[string]struct{}, len(sids))
	for _, sid := range sids {
		if ValidateAppContainerSID(sid) {
			set[sid] = struct{}{}
		}
	}
	return len(set), set
}

// buildCheckNetIsolationArgs builds one CheckNetIsolation argument slice per
// unique AppContainer SID (CheckNetIsolation silently ignores all but the last
// -p= flag when multiple SIDs are passed to one process).
func buildCheckNetIsolationArgs(sids []string) ([][]string, error) {
	seen := make(map[string]struct{}, len(sids))
	invocations := make([][]string, 0, len(sids))
	for _, sid := range sids {
		if !ValidateAppContainerSID(sid) {
			return nil, fmt.Errorf("sysproxy: invalid AppContainer SID %q", sid)
		}
		if _, dup := seen[sid]; dup {
			continue
		}
		seen[sid] = struct{}{}
		invocations = append(invocations, []string{"LoopbackExempt", "-a", "-p=" + sid})
	}
	return invocations, nil
}
