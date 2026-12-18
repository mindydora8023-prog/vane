package androidbind

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/process"
	"github.com/sagernet/sing-box/experimental/libbox/platform"
	boxlog "github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/control"
	"github.com/sagernet/sing/common/logger"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/common/x/list"
)

var (
	_ platform.Interface    = (*androidPlatformAdapter)(nil)
	_ boxlog.PlatformWriter = (*androidPlatformAdapter)(nil)
)

type tunOpenPayload struct {
	MTU                    uint32   `json:"mtu"`
	AutoRoute              bool     `json:"autoRoute"`
	StrictRoute            bool     `json:"strictRoute"`
	Inet4Address           []string `json:"inet4Address,omitempty"`
	Inet6Address           []string `json:"inet6Address,omitempty"`
	Inet4Routes            []string `json:"inet4Routes,omitempty"`
	Inet6Routes            []string `json:"inet6Routes,omitempty"`
	DNSServers             []string `json:"dnsServers,omitempty"`
	IncludePackage         []string `json:"includePackage,omitempty"`
	ExcludePackage         []string `json:"excludePackage,omitempty"`
	HTTPProxyEnabled       bool     `json:"httpProxyEnabled,omitempty"`
	HTTPProxyServer        string   `json:"httpProxyServer,omitempty"`
	HTTPProxyPort          uint16   `json:"httpProxyPort,omitempty"`
	HTTPProxyBypassDomains []string `json:"httpProxyBypassDomains,omitempty"`
}

type androidPlatformAdapter struct {
	bridge         PlatformBridge
	networkManager adapter.NetworkManager

	mu               sync.Mutex
	defaultInterface *control.Interface
	isExpensive      bool
	isConstrained    bool
	monitors         []*androidInterfaceMonitor
}

var defaultFallbackInterfaceAddresses = []netip.Prefix{
	netip.MustParsePrefix("192.0.0.2/29"),
}

func newAndroidPlatformAdapter(bridge PlatformBridge) *androidPlatformAdapter {
	return &androidPlatformAdapter{
		bridge: bridge,
		defaultInterface: &control.Interface{
			Index:     1,
			MTU:       1500,
			Name:      "wlan0",
			Addresses: append([]netip.Prefix(nil), defaultFallbackInterfaceAddresses...),
			Flags:     net.FlagUp | net.FlagRunning | net.FlagMulticast,
		},
	}
}

func (a *androidPlatformAdapter) Initialize(networkManager adapter.NetworkManager) error {
	a.mu.Lock()
	a.networkManager = networkManager
	a.mu.Unlock()
	if networkManager != nil {
		return networkManager.UpdateInterfaces()
	}
	return nil
}

func (a *androidPlatformAdapter) UsePlatformAutoDetectInterfaceControl() bool {
	return a.bridge != nil
}

func (a *androidPlatformAdapter) AutoDetectInterfaceControl(fd int) error {
	if a.bridge == nil {
		return nil
	}
	return a.bridge.ProtectSocket(int32(fd))
}

func (a *androidPlatformAdapter) OpenTun(options *tun.Options, platformOptions option.TunPlatformOptions) (tun.Tun, error) {
	if a.bridge == nil {
		return nil, errors.New("androidbind: PlatformBridge is nil; cannot open Android VpnService TUN")
	}
	if options == nil {
		return nil, errors.New("androidbind: nil tun.Options")
	}

	routeRanges, err := options.BuildAutoRouteRanges(true)
	if err != nil {
		return nil, err
	}

	payload := tunOpenPayload{
		MTU:            options.MTU,
		AutoRoute:      options.AutoRoute,
		StrictRoute:    options.StrictRoute,
		Inet4Address:   prefixesToStrings(options.Inet4Address),
		Inet6Address:   prefixesToStrings(options.Inet6Address),
		DNSServers:     deriveTunDNSServers(options),
		IncludePackage: append([]string(nil), options.IncludePackage...),
		ExcludePackage: append([]string(nil), options.ExcludePackage...),
	}
	if hp := platformOptions.HTTPProxy; hp != nil && hp.Enabled && strings.TrimSpace(hp.Server) != "" && hp.ServerPort > 0 {
		payload.HTTPProxyEnabled = true
		payload.HTTPProxyServer = strings.TrimSpace(hp.Server)
		payload.HTTPProxyPort = hp.ServerPort
		if len(hp.BypassDomain) > 0 {
			payload.HTTPProxyBypassDomains = append([]string(nil), hp.BypassDomain...)
		}
	}
	for _, pfx := range routeRanges {
		if pfx.Addr().Is4() {
			payload.Inet4Routes = append(payload.Inet4Routes, pfx.String())
		} else {
			payload.Inet6Routes = append(payload.Inet6Routes, pfx.String())
		}
	}

	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("androidbind: marshal tun options: %w", err)
	}
	tunFD, err := a.bridge.OpenTun(string(rawJSON))
	if err != nil {
		return nil, err
	}
	if tunFD <= 0 {
		return nil, fmt.Errorf("androidbind: OpenTun returned invalid fd %d", tunFD)
	}
	options.FileDescriptor = int(tunFD)
	if actualName, nerr := queryTunInterfaceName(int(tunFD)); nerr == nil && actualName != "" {
		options.Name = actualName
	} else if options.Name == "" {
		options.Name = "tun0"
	}
	if options.InterfaceMonitor != nil {
		options.InterfaceMonitor.RegisterMyInterface(options.Name)
	}
	return tun.New(*options)
}

func (a *androidPlatformAdapter) CreateDefaultInterfaceMonitor(_ logger.Logger) tun.DefaultInterfaceMonitor {
	mon := &androidInterfaceMonitor{parent: a}
	a.mu.Lock()
	a.monitors = append(a.monitors, mon)
	a.mu.Unlock()
	return mon
}

func (a *androidPlatformAdapter) Interfaces() ([]adapter.NetworkInterface, error) {
	a.mu.Lock()
	def := a.defaultInterface
	exp := a.isExpensive
	con := a.isConstrained
	a.mu.Unlock()

	if def == nil {
		return nil, nil
	}
	return []adapter.NetworkInterface{
		{
			Interface:   *def,
			Expensive:   exp,
			Constrained: con,
		},
	}, nil
}

func (a *androidPlatformAdapter) UnderNetworkExtension() bool { return false }

func (a *androidPlatformAdapter) IncludeAllNetworks() bool { return false }

func (a *androidPlatformAdapter) ClearDNSCache() {}

func (a *androidPlatformAdapter) ReadWIFIState() adapter.WIFIState {
	return adapter.WIFIState{}
}

func (a *androidPlatformAdapter) SystemCertificates() []string {
	return nil
}

func (a *androidPlatformAdapter) FindProcessInfo(
	_ context.Context,
	network string,
	source netip.AddrPort,
	destination netip.AddrPort,
) (*process.Info, error) {
	if a.bridge == nil {
		return nil, os.ErrUnsupportedProcess
	}
	var proto int32
	switch N.NetworkName(network) {
	case N.NetworkTCP:
		proto = syscall.IPPROTO_TCP
	case N.NetworkUDP:
		proto = syscall.IPPROTO_UDP
	default:
		return nil, fmt.Errorf("androidbind: unknown network %q", network)
	}
	uid, err := a.bridge.FindConnectionOwner(
		proto,
		source.Addr().Unmap().String(),
		int32(source.Port()),
		destination.Addr().Unmap().String(),
		int32(destination.Port()),
	)
	if err != nil {
		return nil, err
	}
	var pkg string
	if uid >= 0 {
		pkg, _ = a.bridge.PackageNameByUID(uid)
	}
	return &process.Info{
		UserId:      uid,
		PackageName: strings.TrimSpace(pkg),
	}, nil
}

var os = struct{ ErrUnsupportedProcess error }{
	ErrUnsupportedProcess: errors.New("androidbind: process owner lookup unavailable"),
}

func (a *androidPlatformAdapter) SendNotification(n *platform.Notification) error {
	if n == nil || a.bridge == nil {
		return nil
	}
	payload, err := json.Marshal(map[string]string{
		"identifier": n.Identifier, "title": n.Title, "body": n.Body, "openUrl": n.OpenURL,
	})
	if err != nil {
		return err
	}
	a.bridge.OnEvent("tailscale.notification", string(payload))
	return nil
}

func (a *androidPlatformAdapter) DisableColors() bool {
	return true
}

func (a *androidPlatformAdapter) WriteMessage(_ boxlog.Level, message string) {
	if a.bridge != nil {
		a.bridge.WriteLog(message)
	}
}

func (a *androidPlatformAdapter) updateDefaultInterface(name string, index int32, expensive, constrained bool) bool {
	cleanName, addrs := parseInterfaceNameAndAddresses(name)
	var nextDef *control.Interface
	if index >= 0 && cleanName != "" {
		nextDef = &control.Interface{
			Index:     int(index),
			MTU:       1500,
			Name:      cleanName,
			Addresses: addrs,
			Flags:     net.FlagUp | net.FlagRunning | net.FlagMulticast,
		}
	}

	a.mu.Lock()
	sameIf := (a.defaultInterface == nil && nextDef == nil) ||
		(a.defaultInterface != nil && nextDef != nil &&
			a.defaultInterface.Name == nextDef.Name &&
			a.defaultInterface.Index == nextDef.Index &&
			slices.Equal(a.defaultInterface.Addresses, nextDef.Addresses))
	sameMeta := a.isExpensive == expensive && a.isConstrained == constrained
	if sameIf && sameMeta {
		a.mu.Unlock()
		return false
	}
	a.isExpensive = expensive
	a.isConstrained = constrained
	a.defaultInterface = nextDef
	def := a.defaultInterface
	nm := a.networkManager
	var mons []*androidInterfaceMonitor
	if !sameIf {
		mons = append([]*androidInterfaceMonitor(nil), a.monitors...)
	}
	a.mu.Unlock()

	if nm != nil {
		_ = nm.UpdateInterfaces()
	}
	for _, mon := range mons {
		mon.notify(def)
	}
	return !sameIf
}

type androidInterfaceMonitor struct {
	parent      *androidPlatformAdapter
	mu          sync.Mutex
	myInterface string
	callbacks   list.List[tun.DefaultInterfaceUpdateCallback]
}

func (m *androidInterfaceMonitor) Start() error {
	m.parent.mu.Lock()
	nm := m.parent.networkManager
	m.parent.mu.Unlock()
	if nm != nil {
		return nm.UpdateInterfaces()
	}
	return nil
}

func (m *androidInterfaceMonitor) Close() error {
	m.parent.mu.Lock()
	filtered := m.parent.monitors[:0]
	for _, item := range m.parent.monitors {
		if item != m {
			filtered = append(filtered, item)
		}
	}
	m.parent.monitors = filtered
	m.parent.mu.Unlock()
	return nil
}

func (m *androidInterfaceMonitor) DefaultInterface() *control.Interface {
	m.parent.mu.Lock()
	defer m.parent.mu.Unlock()
	return m.parent.defaultInterface
}

func (m *androidInterfaceMonitor) OverrideAndroidVPN() bool { return false }
func (m *androidInterfaceMonitor) AndroidVPNEnabled() bool  { return true }

func (m *androidInterfaceMonitor) RegisterCallback(cb tun.DefaultInterfaceUpdateCallback) *list.Element[tun.DefaultInterfaceUpdateCallback] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.callbacks.PushBack(cb)
}

func (m *androidInterfaceMonitor) UnregisterCallback(el *list.Element[tun.DefaultInterfaceUpdateCallback]) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callbacks.Remove(el)
}

func (m *androidInterfaceMonitor) RegisterMyInterface(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.myInterface = name
}

func (m *androidInterfaceMonitor) MyInterface() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.myInterface
}

func (m *androidInterfaceMonitor) notify(ifc *control.Interface) {
	m.mu.Lock()
	cbs := m.callbacks.Array()
	m.mu.Unlock()
	for _, cb := range cbs {
		cb(ifc, 0)
	}
}

func prefixesToStrings(in []netip.Prefix) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, p := range in {
		out[i] = p.String()
	}
	return out
}

func addrsToStrings(in []netip.Addr) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, a := range in {
		out[i] = a.String()
	}
	return out
}

// deriveTunDNSServers populates virtual peer DNS addresses (e.g. 172.19.0.1/30 ->
// 172.19.0.2 and fdfe:dcba:9876::1/126 -> fdfe:dcba:9876::2) when sing-box leaves
// tun.Options.DNSServers empty under platformInterface != nil, ensuring Android
// VpnService.Builder always registers in-tunnel DNS servers for hijack-dns + Fake-IP.
func deriveTunDNSServers(options *tun.Options) []string {
	if options == nil {
		return nil
	}
	if len(options.DNSServers) > 0 {
		return addrsToStrings(options.DNSServers)
	}
	var dns []string
	for _, pfx := range options.Inet4Address {
		addr := pfx.Addr().Unmap()
		if addr.Is4() && pfx.Bits() < 32 {
			peer := addr.Next()
			if peer.IsValid() && pfx.Contains(peer) {
				dns = append(dns, peer.String())
				break
			}
		}
	}
	for _, pfx := range options.Inet6Address {
		addr := pfx.Addr()
		if addr.Is6() && !addr.Is4In6() && pfx.Bits() < 128 {
			peer := addr.Next()
			if peer.IsValid() && pfx.Contains(peer) {
				dns = append(dns, peer.String())
				break
			}
		}
	}
	return dns
}

// parseInterfaceNameAndAddresses splits an optional "ifName|cidr1,cidr2,..."
// spec from Android LinkProperties into a clean interface name and non-empty
// interface prefixes (falling back to RFC 7335 192.0.0.2/29 when no usable CIDR
// was supplied so embedded tsnet netmon.AnyInterfaceUp() never stalls false).
func parseInterfaceNameAndAddresses(rawSpec string) (string, []netip.Prefix) {
	trimmed := strings.TrimSpace(rawSpec)
	if trimmed == "" {
		return "", nil
	}
	namePart, addrPart, hasAddrs := strings.Cut(trimmed, "|")
	cleanName := strings.TrimSpace(namePart)
	if cleanName == "" {
		return "", nil
	}
	var parsed []netip.Prefix
	if hasAddrs {
		for _, tok := range strings.Split(addrPart, ",") {
			cand := strings.TrimSpace(tok)
			if cand == "" {
				continue
			}
			if idx := strings.IndexByte(cand, '%'); idx > 0 {
				if slash := strings.IndexByte(cand, '/'); slash > idx {
					cand = cand[:idx] + cand[slash:]
				}
			}
			pfx, err := netip.ParsePrefix(cand)
			if err != nil {
				continue
			}
			addr := pfx.Addr().Unmap()
			if addr.IsLoopback() || addr.IsUnspecified() {
				continue
			}
			normPfx := netip.PrefixFrom(addr, pfx.Bits())
			if !slices.Contains(parsed, normPfx) {
				parsed = append(parsed, normPfx)
			}
		}
	}
	if len(parsed) == 0 {
		parsed = append([]netip.Prefix(nil), defaultFallbackInterfaceAddresses...)
	}
	return cleanName, parsed
}
