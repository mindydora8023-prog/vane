// Package androidbind exposes gomobile-compatible primitive entrypoints for the
// Vane 2.0 Android :vpn process (strictly primitive types and flat callbacks).
package androidbind

import (
	"github.com/vane-proxy/vane/core/buildinfo"
	"github.com/vane-proxy/vane/core/engine"
)

// Version returns the embedded Vane 2.0 core version string.
func Version() string {
	_ = engine.NewContext
	return buildinfo.Version
}

// HasEmbeddedTailscale reports whether this build includes the sing-box Tailscale endpoint.
func HasEmbeddedTailscale() bool {
	return engine.TailscaleEnabled
}
