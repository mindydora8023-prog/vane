// Package engine wraps the embedded sing-box v1.12+ instance registry and
// lifecycle primitives shared by Windows vaned and Android gomobile bind.
package engine

import (
	"context"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
)

// NewContext attaches all build-tag-selected sing-box registries
// (gvisor, quic, utls, wireguard, and on Android tailscale) to ctx.
func NewContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return include.Context(ctx)
}

// UnmarshalOptions parses sing-box v1.12+ JSON options with all compiled
// protocol, endpoint, rule-action, and DNS transport registries attached.
func UnmarshalOptions(ctx context.Context, rawJSON []byte) (option.Options, error) {
	var opts option.Options
	err := json.UnmarshalContext(NewContext(ctx), rawJSON, &opts)
	return opts, err
}

// NewBox constructs an unstarted embedded sing-box instance from v1.12+ Options.
func NewBox(ctx context.Context, opts option.Options) (*box.Box, error) {
	return box.New(box.Options{
		Context: NewContext(ctx),
		Options: opts,
	})
}
