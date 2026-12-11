package androidbind

import "github.com/vane-proxy/vane/core/engine"

func hasTailscaleTag() bool {
	return engine.TailscaleEnabled
}
