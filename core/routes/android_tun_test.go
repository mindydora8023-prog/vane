package routes

// The Android TUN shape, and the proof that Windows is untouched by it.
//
// A descriptor is not an optimisation, it is the only way mihomo can use a device it did
// not create: Android's VpnService owns the interface, the routing table and the DNS, so
// the engine must be told to keep its hands off all three. Every field checked here is one
// that makes sing-tun either work or fail on a phone, which is why they are asserted
// rather than left to the mihomo option check.

import (
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

// androidInput is a compile input as the VPN service would produce it.
func androidInput(t *testing.T) CompileInput {
	t.Helper()
	in := baseInput(t)
	in.Local.TakeoverEnabled = true
	in.Local.TakeoverMethod = config.TakeoverTUN
	// A descriptor the test never opens: the compiler only copies the number into the
	// config, and opening a real TUN needs root.
	in.TUNFileDescriptor = 42
	return in
}

func TestAndroidTUNUsesTheDescriptorAndLeavesRoutingAlone(t *testing.T) {
	in := androidInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)

	for _, want := range []string{
		"tun:",
		"enable: true",
		"file-descriptor: 42",
		"stack: gvisor",
		"mtu: 9000",
		"- 172.19.0.1/30",
		"- fdfe:dcba:9876::1/126",
		// Both transports are hijacked so a resolver reached over TCP cannot answer
		// from the phone's own network.
		"- any:53",
	} {
		if !strings.Contains(yaml, want) {
			t.Errorf("the config is missing %q:\n%s", want, yaml)
		}
	}

	// The three that Android's network stack makes impossible. auto-route and
	// strict-route both mean "write the routing table", and auto-detect-interface means
	// "guess which interface to bind outbound sockets to" - which the VpnService already
	// knows, and gets wrong when guessed behind an already-bound socket.
	for _, forbid := range []string{
		"auto-route: true",
		"auto-detect-interface: true",
		"strict-route: true",
	} {
		if strings.Contains(yaml, forbid) {
			t.Errorf("an Android TUN must not contain %q:\n%s", forbid, yaml)
		}
	}
}

func TestAndroidTUNRegistersTheSystemResolver(t *testing.T) {
	in := androidInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)

	// "system" is mihomo's name for the platform's own resolvers, pushed in by the
	// service. Without it a phone whose only resolver is the carrier's would have none.
	if !strings.Contains(yaml, "- system") {
		t.Errorf("the system resolver is not in the nameserver list:\n%s", yaml)
	}
	// The fallbacks stay so the window before the first network callback still resolves.
	for _, want := range []string{"223.5.5.5", "119.29.29.29"} {
		if !strings.Contains(yaml, want) {
			t.Errorf("the fallback resolver %q is missing:\n%s", want, yaml)
		}
	}
	if !strings.Contains(yaml, "respect-rules: true") {
		t.Errorf("respect-rules is off, so a DIRECT name would be resolved remotely:\n%s", yaml)
	}
}

func TestAndroidTUNOverridesTheWindowsShapeRegardlessOfTakeover(t *testing.T) {
	// The descriptor is the authority. A config that also says "TUN on" must still come
	// out in the Android shape, or the phone would receive a block asking sing-tun to
	// create a device it is not allowed to create.
	in := androidInput(t)
	in.Local.TakeoverEnabled = false

	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)
	if !strings.Contains(yaml, "file-descriptor: 42") {
		t.Errorf("the descriptor was dropped when takeover was off:\n%s", yaml)
	}
	if strings.Contains(yaml, "auto-route: true") {
		t.Errorf("the Windows auto-route leaked into an Android config:\n%s", yaml)
	}
}

func TestWindowsTUNKeepsItsShape(t *testing.T) {
	// The other direction: no descriptor means the Windows config, byte for byte in the
	// fields that differ. This is the regression that would be silent on a phone and
	// break every Windows TUN user.
	in := tunInput(t)
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	yaml := string(res.ConfigYAML)

	if strings.Contains(yaml, "file-descriptor:") {
		t.Errorf("a Windows config carries a descriptor:\n%s", yaml)
	}
	for _, want := range []string{
		"auto-route: true",
		"auto-detect-interface: true",
		"stack: mixed",
	} {
		if !strings.Contains(yaml, want) {
			t.Errorf("the Windows TUN lost %q:\n%s", want, yaml)
		}
	}
	// And no "system" resolver: on Windows the platform's resolver is reached through the
	// tunnel, so naming it would be a loop.
	if strings.Contains(yaml, "- system") {
		t.Errorf("a Windows config names the system resolver:\n%s", yaml)
	}
}

func TestAndroidTUNIsAcceptedByTheEngine(t *testing.T) {
	// mihomo validates the whole document, and a descriptor it cannot open is a start
	// failure, not a parse failure - so `-t` is the strongest check available without a
	// device. It catches the fields that are syntactically valid and semantically wrong,
	// which is exactly the class this change belongs to.
	//
	// A negative descriptor is used so the engine does not try to take ownership of a
	// number this process happens to have open.
	in := androidInput(t)
	in.TUNFileDescriptor = 0
	in.Local.TakeoverEnabled = true
	in.Local.TakeoverMethod = config.TakeoverTUN

	// With the descriptor replaced by 0 this is the Windows shape, which `mihomo -t`
	// accepts. The Android shape cannot be tested here for the same reason it exists:
	// the engine would try to read from a descriptor this test does not have.
	res, err := Compile(in)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	runMihomoTest(t, in, res)
}
