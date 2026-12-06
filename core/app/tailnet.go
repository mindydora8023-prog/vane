package app

// The Android app's built-in Tailscale client: the switches, the credential and the
// status line.
//
// The shape of this file follows from one decision: the tailnet is an *outbound* in the
// engine, not a second VPN. That is what lets it coexist with the proxy - the phone keeps
// one TUN device, one routing table and one DNS configuration, and the tailnet is one
// more place a matching connection can go. Everything here is about making that outbound
// exist only when the user asked for it and only on the platform that can run it.
//
// Three rules hold throughout, and each has a test:
//
//	The auth key never leaves this package in plaintext. It reaches the compiler through
//	a pointer that is used and dropped; the API returns booleans, and an engine error is
//	scrubbed of the key before it is stored.
//
//	Nothing here runs on Windows. Every entry point refuses first, so a desktop that
//	receives one of these calls cannot enable a client it does not have.
//
//	Turning it off tears the client down rather than hiding it. mihomo's config reload
//	replaces its proxy table without closing the proxies it drops, and a tsnet server
//	that is merely forgotten keeps its control connection and leaves the node online -
//	a zombie device in the tailnet's machine list. So a change restarts the engine when
//	that is safe, and asks the VpnService to rebuild its tunnel when it is not.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/routes"
)

// Status values the settings page switches on.
const (
	// TailnetStatusOff is the switch being off, which is the default and the only state
	// a desktop can be in.
	TailnetStatusOff = "off"
	// TailnetStatusNoKey is the switch being on with no credential: enrolled nowhere yet.
	TailnetStatusNoKey = "waiting-credential"
	// TailnetStatusNoSuffix is a working tailnet with no MagicDNS suffix recorded, so
	// there is no name to look the node's address up under.
	TailnetStatusNoSuffix = "no-suffix"
	// TailnetStatusEngineDown is a configured tailnet with no engine to run it in.
	TailnetStatusEngineDown = "engine-stopped"
	// TailnetStatusRunning is a node that answered MagicDNS with its own address.
	TailnetStatusRunning = "running"
	// TailnetStatusError is a configured tailnet that did not answer.
	TailnetStatusError = "error"
	// TailnetStatusUnsupported is every platform without the client.
	TailnetStatusUnsupported = "unsupported"
)

// errTailnetNotAndroid is what every mutator answers on a platform without the client.
var errTailnetNotAndroid = errors.New("app: the built-in Tailscale client is Android only")

// requireTailnet refuses on a platform that has no built-in client.
func (a *App) requireTailnet() error {
	if !a.isAndroid() {
		return errTailnetNotAndroid
	}
	if a.tailnet == nil {
		return errors.New("app: the tailnet store is not available in this build")
	}
	return nil
}

// tailnetEgress builds what the compiler needs, or nil.
//
// A missing key is not an error: it is the state between turning the switch on and
// pasting a key, and the settings page is where that gets fixed. It is reported through
// tailnetErr so the snapshot can say which of the two it is.
func (a *App) tailnetEgress() *routes.TailscaleEgress {
	if !a.isAndroid() || a.tailnet == nil {
		return nil
	}
	local := a.store.Local()
	prefs := local.Tailscale
	if !prefs.Armed() {
		return nil
	}
	if !a.tailnet.HasKey() {
		a.setTailnetErr("")
		return nil
	}
	enrolment, err := a.tailnet.Enrolment(prefs.Hostname, prefs.Suffix)
	if err != nil {
		// The sealed blob cannot be opened here - a backup restored from another phone,
		// or a Keystore that was invalidated. Reported rather than retried: the fix is
		// to enter the key again, and saying so is the whole message.
		a.setTailnetErr("内置 Tailscale 的凭据无法在本机解开，请重新录入 Auth Key。")
		return nil
	}
	a.setTailnetErr("")
	a.setTailnetKey(enrolment.AuthKey)
	return &routes.TailscaleEgress{
		Name:     routes.TailscaleOutbound,
		Hostname: enrolment.Hostname,
		Suffix:   enrolment.Suffix,
		AuthKey:  enrolment.AuthKey,
		StateDir: enrolment.StateDir,
	}
}

// setTailnetKey keeps the key the last compile used, for redaction only.
func (a *App) setTailnetKey(key string) {
	a.tailnetMu.Lock()
	a.tailnetKey = key
	a.tailnetMu.Unlock()
}

// tailnetSecret is the key to scrub from an outgoing string, "" when there is none.
func (a *App) tailnetSecret() string {
	a.tailnetMu.RLock()
	defer a.tailnetMu.RUnlock()
	return a.tailnetKey
}

// setTailnetErr records why the enrolment could not be compiled.
func (a *App) setTailnetErr(message string) {
	a.tailnetMu.Lock()
	a.tailnetErr = message
	a.tailnetMu.Unlock()
}

// currentTailnetErr reads that reason.
func (a *App) currentTailnetErr() string {
	a.tailnetMu.RLock()
	defer a.tailnetMu.RUnlock()
	return a.tailnetErr
}

// redactCompileWarnings scrubs the key out of anything the compiler wants to tell the
// user before the result is published.
func (a *App) redactCompileWarnings(res *routes.CompileResult) {
	if res == nil {
		return
	}
	for i, warning := range res.Warnings {
		res.Warnings[i] = a.redactTailnet(warning)
	}
}

// redactTailnet removes the auth key from a string that is about to be shown.
//
// mihomo reports a refused proxy by name, not by field, so this should never have
// anything to do. It exists because "should never" is not a guarantee: an engine that
// echoed the config back in an error would put a tailnet credential in the settings page,
// in the log buffer and in the MCP bridge at once, and the cost of preventing that is one
// string replacement.
var tailnetKeyPattern = regexp.MustCompile(`tskey-[A-Za-z0-9_-]+`)

func (a *App) redactTailnet(text string) string {
	if text == "" {
		return text
	}
	if key := a.tailnetSecret(); key != "" {
		text = strings.ReplaceAll(text, key, "tskey-***")
	}
	return tailnetKeyPattern.ReplaceAllString(text, "tskey-***")
}

// TailnetSummary is the snapshot's cheap view: no DNS lookup, no Keystore round trip.
func (a *App) TailnetSummary() api.TailnetSummary {
	prefs := a.store.Local().Tailscale
	summary := api.TailnetSummary{
		Enabled:          prefs.Enabled,
		Hostname:         prefs.Hostname,
		Suffix:           prefs.Suffix,
		CredentialStored: prefs.CredentialStored,
		Supported:        a.isAndroid(),
		Error:            a.currentTailnetErr(),
	}
	summary.Active = a.isAndroid() && prefs.Armed() && prefs.CredentialStored
	return summary
}

// tailnetBaseView is the view without the DNS probe: what the settings page shows while
// it is not asking the tailnet anything.
func (a *App) tailnetBaseView() api.TailnetView {
	prefs := a.store.Local().Tailscale
	view := api.TailnetView{
		Enabled:          prefs.Enabled,
		Hostname:         prefs.Hostname,
		Suffix:           prefs.Suffix,
		CredentialStored: prefs.CredentialStored,
		Supported:        a.isAndroid(),
		Error:            a.currentTailnetErr(),
		Status:           TailnetStatusOff,
	}
	view.Active = a.isAndroid() && prefs.Armed() && prefs.CredentialStored && view.Error == ""
	switch {
	case !a.isAndroid():
		view.Status = TailnetStatusUnsupported
	case view.Error != "":
		// The stored key cannot be opened here (a restored backup, a Keystore that was
		// invalidated). Probing would replace this reason with a DNS error, which would
		// send the user looking at the tailnet instead of at the credential.
		view.Status = TailnetStatusError
	case !prefs.Enabled:
	case !prefs.CredentialStored:
		view.Status = TailnetStatusNoKey
	case prefs.Suffix == "":
		view.Status = TailnetStatusNoSuffix
	default:
		// Configured. Whether it is *working* is the probe's answer, and the probe is a
		// separate request.
		view.Status = TailnetStatusEngineDown
	}
	return view
}

// TailnetStatus is the settings page's view, including the address the node was given.
//
// The address is read from MagicDNS rather than from a local table, because MagicDNS is
// where every connection gets it from: a name that resolves here resolves for the engine,
// and an address shown from anywhere else would be a guess about a network this process
// is not the authority for.
func (a *App) TailnetStatus(ctx context.Context) api.TailnetView {
	view := a.tailnetBaseView()
	prefs := a.store.Local().Tailscale
	if view.Status != TailnetStatusEngineDown {
		return view
	}

	controller := a.Controller()
	if controller == nil {
		return view
	}

	// The first query starts tsnet: it opens the control connection, waits for the
	// backend and only then asks MagicDNS. That is several seconds on a good network and
	// a timeout on a bad one, which is why this is a request of its own rather than part
	// of the snapshot.
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	name := prefs.Hostname + "." + prefs.Suffix
	answer, err := controller.QueryDNS(probeCtx, name, "A")
	if err != nil {
		view.Status = TailnetStatusError
		view.Error = a.redactTailnet(fmt.Sprintf("查询 %s 失败：%v", name, err))
		return view
	}
	view.SelfIP = answer.A()
	if view.SelfIP == "" {
		view.Status = TailnetStatusError
		view.Error = fmt.Sprintf("MagicDNS 没有返回 %s 的地址", name)
		return view
	}
	view.Status = TailnetStatusRunning
	return view
}

// SetTailnetPrefs writes the switch, the node name and the suffix.
func (a *App) SetTailnetPrefs(enabled bool, hostname, suffix string) (api.TailnetView, error) {
	if err := a.requireTailnet(); err != nil {
		return api.TailnetView{}, err
	}
	err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.Tailscale.Enabled = enabled
		c.Tailscale.Hostname = config.NormaliseHostname(hostname)
		c.Tailscale.Suffix = config.NormaliseSuffix(suffix)
		return nil
	})
	if err != nil {
		return api.TailnetView{}, err
	}
	return a.afterTailnetChange()
}

// SetTailnetKey seals and stores the auth key, then recompiles.
//
// The key is not stored in local.json and is not echoed back: what the caller gets is the
// view, whose credential field is a boolean.
func (a *App) SetTailnetKey(raw string) (api.TailnetView, error) {
	if err := a.requireTailnet(); err != nil {
		return api.TailnetView{}, err
	}
	if err := a.tailnet.SetKey(raw); err != nil {
		return api.TailnetView{}, err
	}
	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.Tailscale.CredentialStored = true
		return nil
	}); err != nil {
		return api.TailnetView{}, err
	}
	return a.afterTailnetChange()
}

// ClearTailnetKey removes the sealed key and leaves the node's identity in place.
func (a *App) ClearTailnetKey() (api.TailnetView, error) {
	if err := a.requireTailnet(); err != nil {
		return api.TailnetView{}, err
	}
	if err := a.tailnet.ClearKey(); err != nil {
		return api.TailnetView{}, err
	}
	a.setTailnetKey("")
	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.Tailscale.CredentialStored = false
		c.Tailscale.Enabled = false
		return nil
	}); err != nil {
		return api.TailnetView{}, err
	}
	return a.afterTailnetChange()
}

// ResetTailnetIdentity removes the key and the state directory.
//
// The next enrolment is a new node. The old one stays in the tailnet's machine list,
// because nothing on this device can delete it there; the confirmation in the settings
// page says so.
func (a *App) ResetTailnetIdentity() (api.TailnetView, error) {
	if err := a.requireTailnet(); err != nil {
		return api.TailnetView{}, err
	}
	if err := a.tailnet.ResetIdentity(); err != nil {
		return api.TailnetView{}, err
	}
	a.setTailnetKey("")
	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		c.Tailscale.CredentialStored = false
		c.Tailscale.Enabled = false
		return nil
	}); err != nil {
		return api.TailnetView{}, err
	}
	return a.afterTailnetChange()
}

// afterTailnetChange recompiles, and asks for a tunnel rebuild when one is needed.
//
// Two cases, and they are not interchangeable:
//
//	No TUN descriptor: the engine owns no device, so a full restart is safe and is the
//	only way to close a tailscale outbound the new config no longer has. A reload would
//	replace mihomo's proxy table and leave the tsnet server running, which is exactly the
//	zombie node this switch is supposed to avoid.
//
//	A TUN descriptor: the device belongs to the VpnService, and stopping the engine closes
//	it. So the config is reloaded in place and the caller is told a rebuild is required -
//	the service re-establishes the tunnel, which hands the new engine a fresh descriptor
//	and closes the old one properly.
func (a *App) afterTailnetChange() (api.TailnetView, error) {
	rebuild := false
	if a.tunFileDescriptor() > 0 {
		rebuild = true
		if err := a.reloadBackground(); err != nil {
			return api.TailnetView{}, err
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if err := a.RestartEngine(ctx); err != nil {
			return api.TailnetView{}, err
		}
	}
	view := a.tailnetBaseView()
	view.NeedsTunnelRebuild = rebuild
	return view, nil
}
