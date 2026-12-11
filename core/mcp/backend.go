// Package mcp implements Vane 2.0's stdio Model Context Protocol (JSON-RPC 2.0)
// server with automatic NDJSON / Content-Length frame negotiation, mandatory
// multi-layer credential redaction, and static local MCPAllowWrite gating
// (zero interactive hanging approval bars, zero raw vane.yaml exposure).
package mcp

import (
	"context"

	"github.com/vane-proxy/vane/core/app"
	"github.com/vane-proxy/vane/core/compiler"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/engine"
)

// Backend defines the strictly bounded capability surface exposed to MCP tools.
// Notice that raw YAML read/write methods and unredacted Snapshot() do not exist
// on this interface, enforcing raw-config isolation at the Go type level.
// *ipc.Client satisfies Backend directly.
type Backend interface {
	RedactedSnapshot(ctx context.Context) (app.SnapshotView, error)
	Explain(ctx context.Context, query compiler.ExplainQuery) (compiler.ExplainResult, error)
	QueryDNS(ctx context.Context, domain string) (engine.DNSQueryResult, error)
	Connections(ctx context.Context) (engine.ConnectionsView, error)
	ProbeLatency(ctx context.Context, target string) (map[string]uint16, error)
	ProbeExit(ctx context.Context, nodeID string) (engine.ExitInfo, error)

	// Structured write operations (only invoked after MCPAllowWrite check passes).
	SetTakeover(ctx context.Context, enabled bool, method string) (app.SnapshotView, error)
	SetMode(ctx context.Context, mode string) (app.SnapshotView, error)
	SelectOutbound(ctx context.Context, groupID, targetID string) (app.SnapshotView, error)
	SetRouteTarget(ctx context.Context, index int, to string) (app.SnapshotView, error)
	UpsertRoute(ctx context.Context, match config.MatchList, to string) (app.SnapshotView, error)
	RemoveRoute(ctx context.Context, index int) (app.SnapshotView, error)
	RefreshProviders(ctx context.Context, ids []string) ([]app.ProviderView, error)
	SetProviderEnabled(ctx context.Context, id string, enabled bool) (app.SnapshotView, error)
	FlushDNSCache(ctx context.Context) (app.SnapshotView, error)
	CloseConnection(ctx context.Context, id string) (bool, error)
	CloseAllConnections(ctx context.Context) (int, error)
}

type serviceBackend struct {
	svc *app.Service
}

// NewServiceBackend adapts an in-process *app.Service to Backend, always
// returning deep-redacted snapshots.
func NewServiceBackend(svc *app.Service) Backend {
	return &serviceBackend{svc: svc}
}

func (b *serviceBackend) RedactedSnapshot(_ context.Context) (app.SnapshotView, error) {
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) Explain(_ context.Context, query compiler.ExplainQuery) (compiler.ExplainResult, error) {
	return b.svc.Explain(query), nil
}

func (b *serviceBackend) QueryDNS(ctx context.Context, domain string) (engine.DNSQueryResult, error) {
	return b.svc.QueryDNS(ctx, domain)
}

func (b *serviceBackend) Connections(_ context.Context) (engine.ConnectionsView, error) {
	return b.svc.Connections(), nil
}

func (b *serviceBackend) ProbeLatency(ctx context.Context, target string) (map[string]uint16, error) {
	return b.svc.ProbeLatency(ctx, target)
}

func (b *serviceBackend) ProbeExit(ctx context.Context, nodeID string) (engine.ExitInfo, error) {
	return b.svc.ProbeExit(ctx, nodeID)
}

func (b *serviceBackend) SetTakeover(ctx context.Context, enabled bool, method string) (app.SnapshotView, error) {
	if err := b.svc.SetTakeover(ctx, enabled, method); err != nil {
		return app.SnapshotView{}, err
	}
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) SetMode(ctx context.Context, mode string) (app.SnapshotView, error) {
	if err := b.svc.SetMode(ctx, mode); err != nil {
		return app.SnapshotView{}, err
	}
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) SelectOutbound(ctx context.Context, groupID, targetID string) (app.SnapshotView, error) {
	if err := b.svc.SelectOutbound(ctx, groupID, targetID); err != nil {
		return app.SnapshotView{}, err
	}
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) SetRouteTarget(ctx context.Context, index int, to string) (app.SnapshotView, error) {
	if err := b.svc.SetRouteTarget(ctx, index, to); err != nil {
		return app.SnapshotView{}, err
	}
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) UpsertRoute(ctx context.Context, match config.MatchList, to string) (app.SnapshotView, error) {
	if err := b.svc.UpsertRoute(ctx, match, to); err != nil {
		return app.SnapshotView{}, err
	}
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) RemoveRoute(ctx context.Context, index int) (app.SnapshotView, error) {
	if err := b.svc.RemoveRoute(ctx, index); err != nil {
		return app.SnapshotView{}, err
	}
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) RefreshProviders(ctx context.Context, ids []string) ([]app.ProviderView, error) {
	return b.svc.RefreshProviders(ctx, ids)
}

func (b *serviceBackend) SetProviderEnabled(ctx context.Context, id string, enabled bool) (app.SnapshotView, error) {
	if err := b.svc.SetProviderEnabled(ctx, id, enabled); err != nil {
		return app.SnapshotView{}, err
	}
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) FlushDNSCache(ctx context.Context) (app.SnapshotView, error) {
	if err := b.svc.FlushDNSCache(ctx); err != nil {
		return app.SnapshotView{}, err
	}
	return b.svc.RedactedSnapshot(), nil
}

func (b *serviceBackend) CloseConnection(_ context.Context, id string) (bool, error) {
	return b.svc.CloseConnection(id), nil
}

func (b *serviceBackend) CloseAllConnections(_ context.Context) (int, error) {
	return b.svc.CloseAllConnections(), nil
}
