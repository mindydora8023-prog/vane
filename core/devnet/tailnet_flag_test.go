package devnet

// The tailnet-running flag: what it reports, and why it belongs in the overlay.
//
// The compiler uses it to decide whether a MagicDNS policy is correct. Getting it wrong in
// either direction is silent: a policy written with no tailnet makes every *.ts.net name
// hang on an address that answers nothing, and a flag that never changes means Tailscale
// coming up late is never noticed because the fingerprint did not move.

import (
	"testing"
)

func TestBuildMarksTailscaleRunningAndChangesFingerprint(t *testing.T) {
	if got := Build(Env{}, Options{}); got.TailscaleRunning {
		t.Error("a machine with no tailnet reports one as running")
	}

	info, err := ParseTailscaleStatus([]byte(runningSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	running := Build(Env{Tailscale: info}, Options{})
	if !running.TailscaleRunning {
		t.Error("a running tailnet is not reported as running, so the MagicDNS policy is never written")
	}

	// Stopped is the same as absent: a stale suffix describes a network that is not up.
	stopped, err := ParseTailscaleStatus([]byte(stoppedSample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if Build(Env{Tailscale: stopped}, Options{}).TailscaleRunning {
		t.Error("a stopped tailnet is reported as running")
	}

	// The scenario switch is the user's: turning the tailnet off means its names are
	// ordinary public names, and the policy must go with it.
	if Build(Env{Tailscale: info}, Options{Disabled: []string{"tailscale"}}).TailscaleRunning {
		t.Error("a tailnet the user turned off is still reported as running")
	}

	// The fingerprint is what decides whether the engine is reloaded. It has to move when
	// the tailnet comes up or goes away, or a late-starting Tailscale is never captured.
	if running.Fingerprint() == Build(Env{}, Options{}).Fingerprint() {
		t.Error("the fingerprint does not change with the tailnet, so a late start is never reloaded")
	}
	if running.Fingerprint() == Build(Env{Tailscale: stopped}, Options{}).Fingerprint() {
		t.Error("a stopped tailnet and a running one have the same fingerprint")
	}
	// And it is stable: two builds from the same state must not trigger a reload by
	// themselves.
	if running.Fingerprint() != Build(Env{Tailscale: info}, Options{}).Fingerprint() {
		t.Error("the same tailnet state produced two different fingerprints")
	}
}
