package api

// The server needs a few things from the app whose shapes are the app's business,
// not the API's. They live here so server.go stays about HTTP.

import (
	"fmt"
	"strings"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/monitor"
)

// settingsView builds the settings page's view of both files.
func settingsView(a App) SettingsView {
	store := a.Store()
	shared := store.Shared()
	local := store.Local()
	mode := local.SplitTunnelMode
	if mode == "" {
		mode = config.SplitTunnelExclude
	}
	return SettingsView{
		General: shared.General,
		Local: LocalSettingsView{
			MixedPort:      local.MixedPort,
			AllowLan:       local.AllowLan,
			TakeoverMethod: local.TakeoverMethod,
			Mode:           ProxyMode(local.Mode),
			TUNStrictDNS:   local.TUNStrictDNS,
			ThemeOverride:  local.ThemeOverride,
			// Every list on this view goes through nonNil: the settings page reads
			// them as arrays on every paint, and a nil slice serialises as null,
			// which is not an array at all. appRules was the one that was missed,
			// and it took the whole window down when the routes page read its
			// length.
			AppRules:        nonNil(local.AppRules),
			SplitTunnelMode: mode,
			ExcludedApps:    nonNil(local.ExcludedApps),
			IncludedApps:    nonNil(local.IncludedApps),
		},
	}
}

// nonNil returns a list that serialises as [] rather than null.
//
// A nil Go slice marshals to null, and null is not an array: a client that reads
// .length on it throws. The distinction costs one allocation and removes a whole
// class of frontend crash, on both the desktop UI and the phone.
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// normalisePackages trims, drops blanks and duplicates, and keeps the order the user
// gave. Order matters to nobody in the tunnel, but it matters to the settings page:
// reordering a list that was just saved and shown back would look like a bug.
func normalisePackages(list []string) []string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, name := range list {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

// patchLocal applies the fields present in the patch, so a settings page can save
// one field without sending the others back.
func patchLocal(a App, patch LocalSettingsPatch) error {
	if patch.MixedPort != nil && (*patch.MixedPort < 1 || *patch.MixedPort > 65535) {
		return fmt.Errorf("mixedPort must be between 1 and 65535")
	}
	if patch.ThemeOverride != nil {
		switch *patch.ThemeOverride {
		case "", "light", "dark", "system":
		default:
			return fmt.Errorf("invalid themeOverride %q", *patch.ThemeOverride)
		}
	}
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
		if patch.SplitTunnelMode != nil {
			if *patch.SplitTunnelMode == config.SplitTunnelInclude {
				c.SplitTunnelMode = config.SplitTunnelInclude
			} else {
				c.SplitTunnelMode = config.SplitTunnelExclude
			}
		}
		if patch.ExcludedApps != nil {
			c.ExcludedApps = normalisePackages(*patch.ExcludedApps)
		}
		if patch.IncludedApps != nil {
			c.IncludedApps = normalisePackages(*patch.IncludedApps)
		}
		return nil
	})
}

// patchShared applies the fields present in the patch.
func patchShared(a App, patch SharedSettingsPatch) error {
	if patch.SpeedTestIntervalSec != nil && (*patch.SpeedTestIntervalSec < 1 || *patch.SpeedTestIntervalSec > 86400) {
		return fmt.Errorf("speedTestIntervalSec must be between 1 and 86400")
	}
	if patch.SpeedTestConcurrency != nil && (*patch.SpeedTestConcurrency < 1 || *patch.SpeedTestConcurrency > 64) {
		return fmt.Errorf("speedTestConcurrency must be between 1 and 64")
	}
	if patch.LogLevel != nil {
		switch *patch.LogLevel {
		case "silent", "error", "warning", "info", "debug":
		default:
			return fmt.Errorf("invalid logLevel %q", *patch.LogLevel)
		}
	}
	if patch.Theme != nil {
		switch *patch.Theme {
		case "light", "dark", "system":
		default:
			return fmt.Errorf("invalid theme %q", *patch.Theme)
		}
	}
	if patch.AutoAvoidBadExit != nil {
		switch *patch.AutoAvoidBadExit {
		case "", "strict", "cn-only", "off":
		default:
			return fmt.Errorf("invalid autoAvoidBadExit %q", *patch.AutoAvoidBadExit)
		}
	}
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
		if patch.Language != nil {
			if lang := strings.TrimSpace(*patch.Language); lang != "" {
				c.General.Language = lang
			}
		}
		if patch.AutoUpdateAssets != nil {
			c.General.AutoUpdateAssets = *patch.AutoUpdateAssets
		}
		if patch.AutoAvoidBadExit != nil {
			c.General.AutoAvoidBadExit = *patch.AutoAvoidBadExit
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
