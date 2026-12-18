// Package vane is the isolated gomobile bind wrapper submodule for Android :vpn.
//
// Keeping gomobile's golang.org/x/mobile dependency inside android/gobind leaves
// the root E:\vane\go.mod 100% untouched. This module tracks the x/net version
// required by sing-box v1.14.9 and its gRPC/HTTP2 dependencies.
package vane

import (
	"github.com/vane-proxy/vane/cmd/androidbind"
	_ "golang.org/x/mobile/bind"
)

// PlatformBridge mirrors androidbind.PlatformBridge for gomobile Kotlin generation.
type PlatformBridge interface {
	ProtectSocket(fd int32) error
	OpenTun(optionsJSON string) (int32, error)
	FindConnectionOwner(ipProtocol int32, sourceAddress string, sourcePort int32, destAddress string, destPort int32) (int32, error)
	PackageNameByUID(uid int32) (string, error)
	SealSecret(plain []byte) ([]byte, error)
	OpenSecret(sealed []byte) ([]byte, error)
	OnEvent(eventType string, payloadJSON string)
	WriteLog(message string)
}

func Version() string {
	return androidbind.Version()
}

func HasEmbeddedTailscale() bool {
	return androidbind.HasEmbeddedTailscale()
}

func StartService(dataDir, assetsDir string, bridge PlatformBridge) error {
	return androidbind.StartService(dataDir, assetsDir, bridge)
}

func StartServiceWithOptions(
	dataDir string,
	assetsDir string,
	dev bool,
	mixedPort int32,
	enableTUN bool,
	bridge PlatformBridge,
) error {
	return androidbind.StartServiceWithOptions(dataDir, assetsDir, dev, mixedPort, enableTUN, bridge)
}

func StartStandbyService(
	dataDir string,
	assetsDir string,
	dev bool,
	mixedPort int32,
	bridge PlatformBridge,
) error {
	return androidbind.StartStandbyService(dataDir, assetsDir, dev, mixedPort, bridge)
}

func StartEngineStandbyService(
	dataDir string,
	assetsDir string,
	dev bool,
	mixedPort int32,
	bridge PlatformBridge,
) error {
	return androidbind.StartEngineStandbyService(dataDir, assetsDir, dev, mixedPort, bridge)
}

func StartGuardService(dataDir string, bridge PlatformBridge) error {
	return androidbind.StartGuardService(dataDir, bridge)
}

func ReloadGuardService(dataDir string) error {
	return androidbind.ReloadGuardService(dataDir)
}

func StopGuardService() error {
	return androidbind.StopGuardService()
}

func IsGuardRunning() bool {
	return androidbind.IsGuardRunning()
}

func StopService() error {
	return androidbind.StopService()
}

func IsRunning() bool {
	return androidbind.IsRunning()
}

func IsTunnelActive() bool {
	return androidbind.IsTunnelActive()
}

func SetTickForwarding(enabled bool) {
	androidbind.SetTickForwarding(enabled)
}

func SnapshotJSON(redacted bool) (string, error) {
	return androidbind.SnapshotJSON(redacted)
}

func TickJSON() (string, error) {
	return androidbind.TickJSON()
}

func UpdateDefaultInterface(name string, index int32, isExpensive bool, isConstrained bool) {
	androidbind.UpdateDefaultInterface(name, index, isExpensive, isConstrained)
}

func ResetNetwork() {
	androidbind.ResetNetwork()
}

func InvokeJSON(method, payloadJSON string) (string, error) {
	return androidbind.InvokeJSON(method, payloadJSON)
}
