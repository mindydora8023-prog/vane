package api

// The server needs a few things from the app whose shapes are the app's business,
// not the API's. They live here so server.go stays about HTTP.

import (
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/monitor"
)

// settingsView builds the settings page's view of both files.
func settingsView(a App) SettingsView {
	store := a.Store()
	shared := store.Shared()
	local := store.Local()
	return SettingsView{
		General: shared.General,
		Local: LocalSettingsView{
			MixedPort:      local.MixedPort,
			AllowLan:       local.AllowLan,
			TakeoverMethod: local.TakeoverMethod,
			Mode:           ProxyMode(local.Mode),
			TUNStrictDNS:   local.TUNStrictDNS,
			ThemeOverride:  local.ThemeOverride,
			AppRules:       local.AppRules,
			ExcludedApps:   local.ExcludedApps,
		},
	}
}

// patchLocal applies the fields present in the patch, so a settings page can save
// one field without sending the others back.
func patchLocal(a App, patch LocalSettingsPatch) error {
	return a.Store().UpdateLocal(func(c *config.LocalConfig) error {
		if patch.MixedPort != nil {
			c.MixedPort = *patch.MixedPort
		}
		if patch.AllowLan != nil {
			c.AllowLan = *patch.AllowLan
		}
		if patch.TUNStrictDNS != nil {
			c.TUNStrictDNS = *patch.TUNStrictDNS
		}
		if patch.ThemeOverride != nil {
			c.ThemeOverride = *patch.ThemeOverride
		}
		return nil
	})
}

// patchShared applies the fields present in the patch.
func patchShared(a App, patch SharedSettingsPatch) error {
	return a.Store().UpdateShared(func(c *config.SharedConfig) error {
		if patch.SpeedTestIntervalSec != nil {
			c.General.SpeedTestIntervalSec = *patch.SpeedTestIntervalSec
		}
		if patch.SpeedTestConcurrency != nil {
			c.General.SpeedTestConcurrency = *patch.SpeedTestConcurrency
		}
		if patch.LogLevel != nil {
			c.General.LogLevel = *patch.LogLevel
		}
		if patch.Theme != nil {
			c.General.Theme = *patch.Theme
		}
		return nil
	})
}

// logLines reads the kept log lines from the monitor, which the app owns.
func (s *Server) logLines(level string) []monitor.LogEntry {
	if s.monitor == nil {
		return []monitor.LogEntry{}
	}
	return s.monitor.Logs(level)
}
