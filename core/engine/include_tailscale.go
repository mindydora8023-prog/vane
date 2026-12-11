//go:build with_tailscale

package engine

import _ "github.com/sagernet/sing-box/include"

// TailscaleEnabled reports whether embedded tsnet endpoint support is compiled in.
// Enabled exclusively on Android builds; must remain false on Windows builds.
const TailscaleEnabled = true
