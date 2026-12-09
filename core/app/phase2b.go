package app

// The Phase 2B surface: encrypted sync and the MCP approval gate.
//
// Both are thin here, and that is the point: the logic lives in core/sync and core/mcp,
// which have no dependency on the app. This file is the wiring - it holds the two
// managers, answers the API, and decides what has to be recompiled when a pull replaces
// shared.json.
//
// The one rule that shapes it: Snapshot() runs once a second and must not touch the disk
// or the network. So the sync view is read from memory (the manager keeps its state in a
// struct, not in a file per read), and the approval list comes from a mutex-guarded map.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/mcp"
	"github.com/vane-proxy/vane/core/platform"
	"github.com/vane-proxy/vane/core/provider"
	"github.com/vane-proxy/vane/core/ruleset"
	vanesync "github.com/vane-proxy/vane/core/sync"
)

// hydrateItemTimeout bounds one missing subscription or rule-set download after a pull.
//
// Per item, not per sync: a blocked host costs this much and no more, and the providers
// behind it still load. It is a var so a test can shorten it.
var hydrateItemTimeout = 20 * time.Second

// mcpBroker is the approval gate. It is a field on App so a test can replace it.
type mcpBroker interface {
	Request(ctx context.Context, tool, summary string, arguments any) (mcp.Decision, error)
	Decide(id string, approve bool) error
	Pending() []mcp.Pending
	Count() int
}

// initPhase2B wires sync and the approval gate. It is called from New.
//
// The broker's window check is a method on App rather than a flag, because the answer
// changes: the window can be closed while a request waits, and a flag would need someone
// to keep it current.
func (a *App) initPhase2B() {
	box := a.opts.SecretBox
	if box == nil {
		box = platform.DefaultSecretBox()
	}
	a.secretBox = box
	a.syncMgr = vanesync.NewManager(a.opts.DataDir, a.store, box)
	// The fallback route for a WebDAV server that only the proxy can reach. On Android
	// Vane is excluded from its own tunnel, so its sockets leave the phone directly.
	a.syncMgr.SetProxyAddrFunc(a.syncProxyAddr)
	broker := mcp.NewApprovalBroker(a.HasActiveUI)
	broker.OnChange = a.broadcastSnapshot
	a.mcpBroker = broker
	a.autoSyncTimer = nil
}

// HasActiveUI reports whether a client is connected that could show a dialog.
//
// A WebSocket subscriber is the only thing that counts. The tray popover connects one
// too, so a request can be approved from there - which is the case that matters, because
// the main window is often closed while an agent is working.
func (a *App) HasActiveUI() bool {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	return len(a.subscribers) > 0
}

// --- sync -------------------------------------------------------------------

// SyncView is the snapshot's sync block.
//
// It is called from Snapshot, so it must not read a file: the manager keeps its state in
// memory and writes on change.
func (a *App) SyncView() api.SyncView {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return api.SyncView{Status: "not-configured"}
	}
	view := manager.View()

	out := api.SyncView{
		Configured: view.Configured,
		Status:     string(view.Status),
		LastSyncAt: view.LastSyncAt,
		RemoteHash: view.RemoteHash,
		BaseHash:   view.BaseHash,
		CanUndo:    view.CanUndo,
		Message:    view.Message,
	}
	if view.Conflict != nil {
		out.Conflict = &api.SyncConflictView{
			RemoteDevice: view.Conflict.RemoteDevice,
			RemoteTime:   view.Conflict.RemoteTime,
			LocalHash:    view.Conflict.LocalHash,
			RemoteHash:   view.Conflict.RemoteHash,
		}
	}
	return out
}

// SyncConfigView is the sync setup, without secrets.
func (a *App) SyncConfigView() api.SyncConfigView {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return api.SyncConfigView{}
	}
	view := manager.View()
	return api.SyncConfigView{
		Configured:    view.Configured,
		URL:           view.URL,
		RemotePath:    view.RemotePath,
		Username:      view.Username,
		DeviceName:    view.DeviceName,
		AutoSync:      view.AutoSync,
		HasPassword:   view.HasPassword,
		HasPassphrase: view.HasPassphrase,
		Backend:       a.secretBox.Describe(),
	}
}

// UpdateSyncConfig stores the server and the credentials.
func (a *App) UpdateSyncConfig(req api.SyncConfigRequest) (api.SyncConfigView, error) {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return api.SyncConfigView{}, errors.New("app: sync is not available")
	}
	if err := manager.Configure(vanesync.ConfigureRequest{
		URL:        req.URL,
		RemotePath: req.RemotePath,
		Username:   req.Username,
		Password:   req.Password,
		Passphrase: req.Passphrase,
		DeviceName: req.DeviceName,
		AutoSync:   req.AutoSync,
	}); err != nil {
		return a.SyncConfigView(), err
	}
	a.broadcastSnapshot()
	return a.SyncConfigView(), nil
}

// ClearSyncConfig forgets the server and the credentials.
func (a *App) ClearSyncConfig() error {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return nil
	}
	if err := manager.ClearConfig(); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// TestSync checks the server without changing anything.
func (a *App) TestSync(ctx context.Context, req *api.SyncConfigRequest) error {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return errors.New("app: sync is not available")
	}
	var configure *vanesync.ConfigureRequest
	if req != nil {
		configure = &vanesync.ConfigureRequest{
			URL:        req.URL,
			RemotePath: req.RemotePath,
			Username:   req.Username,
			Password:   req.Password,
			Passphrase: req.Passphrase,
		}
	}
	err := manager.Test(ctx, configure)
	a.broadcastSnapshot()
	return err
}

// SyncNow exchanges the snapshot with the remote.
//
// A pull replaces shared.json, which means the compiled config is stale: the engine would
// keep routing by the rules it was started with. So a pull is followed by a reload, and
// the reload's failure is reported but does not undo the pull: the settings were applied,
// and a failed compile is a separate thing to say.
func (a *App) SyncNow(ctx context.Context) (bool, error) {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return false, errors.New("app: sync is not available")
	}

	pulled, err := manager.Sync(ctx)
	a.afterSyncChange(ctx, pulled)
	return pulled, err
}

// ResolveSync settles a conflict.
func (a *App) ResolveSync(ctx context.Context, choice string) (bool, error) {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return false, errors.New("app: sync is not available")
	}

	pulled, err := manager.Resolve(ctx, choice)
	a.afterSyncChange(ctx, pulled)
	return pulled, err
}

// UndoSync restores the configuration a pull replaced.
func (a *App) UndoSync(ctx context.Context) error {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return errors.New("app: sync is not available")
	}
	if err := manager.Undo(); err != nil {
		return err
	}
	a.afterSyncChange(ctx, true)
	return nil
}

// BackupSync encrypts and uploads the current shared configuration to WebDAV.
func (a *App) BackupSync(ctx context.Context) error {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return errors.New("app: sync is not available")
	}
	err := manager.Backup(ctx)
	a.broadcastSnapshot()
	return err
}

// PreviewRestoreSync fetches the remote backup and returns its structured diff against local.
func (a *App) PreviewRestoreSync(ctx context.Context) (api.SyncRestorePreview, error) {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return api.SyncRestorePreview{}, errors.New("app: sync is not available")
	}
	prev, err := manager.PreviewRestore(ctx)
	if err != nil {
		return api.SyncRestorePreview{}, err
	}
	items := make([]api.SyncDiffItem, 0, len(prev.Items))
	for _, item := range prev.Items {
		items = append(items, api.SyncDiffItem{
			Section:       item.Section,
			Kind:          item.Kind,
			Name:          item.Name,
			LocalSummary:  item.LocalSummary,
			RemoteSummary: item.RemoteSummary,
		})
	}
	return api.SyncRestorePreview{
		Found:        prev.Found,
		Same:         prev.Same,
		RemoteDevice: prev.RemoteDevice,
		RemoteTime:   prev.RemoteTime,
		LocalHash:    prev.LocalHash,
		RemoteHash:   prev.RemoteHash,
		Summary: api.SyncDiffSummary{
			Added:   prev.Summary.Added,
			Changed: prev.Summary.Changed,
			Removed: prev.Summary.Removed,
		},
		Items: items,
	}, nil
}

// RestoreSync restores from the WebDAV backup in "merge" or "overwrite" mode.
func (a *App) RestoreSync(ctx context.Context, mode string) (bool, error) {
	a.mu.RLock()
	manager := a.syncMgr
	a.mu.RUnlock()
	if manager == nil {
		return false, errors.New("app: sync is not available")
	}
	applied, err := manager.Restore(ctx, mode)
	a.afterSyncChange(ctx, applied)
	return applied, err
}

// syncProxyAddr is the fallback route for sync, or "" when there is none.
//
// Empty is the honest answer in three states: the engine is stopped, there is no port, or
// no enabled provider has nodes yet. Trying the proxy in those states costs a connect
// timeout per request and cannot succeed, because a mixed port with no nodes answers
// nothing. A provider that has a staged file but no reported nodes yet - the moment right
// after a pull - still counts, because the engine is about to have them.
func (a *App) syncProxyAddr() string {
	a.mu.RLock()
	running := a.controller != nil && a.engineErr == ""
	providerNodes := a.providerNodes
	a.mu.RUnlock()
	if !running {
		return ""
	}
	port := a.mixedPort()
	if port <= 0 {
		return ""
	}
	providersDir := filepath.Join(a.opts.DataDir, "providers")
	for _, p := range a.store.Shared().Providers {
		if !p.Enabled {
			continue
		}
		if len(providerNodes[p.ID]) > 0 {
			return fmt.Sprintf("127.0.0.1:%d", port)
		}
		if p.FileName != "" {
			if _, err := os.Stat(filepath.Join(providersDir, p.FileName)); err == nil {
				return fmt.Sprintf("127.0.0.1:%d", port)
			}
		}
	}
	return ""
}

// afterSyncChange fills in what a pull referenced but did not carry, then recompiles.
func (a *App) afterSyncChange(ctx context.Context, replaced bool) {
	if replaced {
		a.hydrateSyncedAssets(ctx)
		if err := a.reload(ctx); err != nil {
			// The settings were applied and the engine did not accept them. Saying so is
			// the only useful thing: undoing the pull would discard the user's choice.
			a.opts.Log.Printf("sync: the pulled settings did not compile: %v", err)
		}
	}
	a.broadcastSnapshot()
}

// hydrateSyncedAssets downloads the providers and rule sets a pulled shared.json names but
// this device does not have yet.
//
// shared.json holds a provider's URL and its file name, never its nodes: the downloaded
// copy lives in the data directory. A phone that pulls a desktop's configuration therefore
// has every provider described and none of them staged, and the compiler skips a provider
// whose file is missing - so the phone would come up with zero nodes and a tunnel that
// carries nothing. That is what this fills in.
//
// Three rules keep it from becoming a liability:
//
//	Only a missing file is fetched. A file already here is the user's own copy and is
//	left alone, so a sync costs no network round trip on a device that has everything.
//
//	Each item has its own deadline. A blocked subscription host costs hydrateItemTimeout
//	and no more, and every provider behind it still loads.
//
//	A failure is recorded, never fatal. The configuration the user chose has already been
//	written; rolling it back because one subscription did not answer would undo their
//	decision, and refusing to recompile would leave the engine on the old rules.
func (a *App) hydrateSyncedAssets(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	shared := a.store.Shared()
	providersDir := filepath.Join(a.opts.DataDir, "providers")
	rulesetsDir := filepath.Join(a.opts.DataDir, "rulesets")

	proxyAddr := a.syncProxyAddr()
	metas, _ := provider.LoadMeta(a.opts.DataDir)
	metaChanged := false

	for _, p := range shared.Providers {
		if ctx.Err() != nil {
			return
		}
		if !p.Enabled || p.FileName == "" {
			continue
		}
		dest := filepath.Join(providersDir, p.FileName)
		// A file that is already here is the user's own copy and is left alone -
		// except for an imported-file provider whose payload is authoritative, or an
		// inline provider whose links are stored in shared.json: both are compared by
		// bytes and overwritten when they differ, so a same-name update and an Undo
		// both leave disk and shared.json in agreement.
		if _, statErr := os.Stat(dest); statErr == nil &&
			!(p.Kind == config.ProviderFile && p.LocalPayload != "") &&
			!(p.Kind == config.ProviderInline && len(p.Links) > 0) {
			continue
		}

		switch p.Kind {
		case config.ProviderInline:
			// Pasted links travel inside shared.json, so this needs no network at all.
			if len(p.Links) == 0 {
				continue
			}
			wrapped, count, err := provider.WrapLinks(p.Links)
			if err != nil {
				a.recordProviderError(&metas, p, err)
				metaChanged = true
				a.opts.Log.Printf("sync: inline provider %s: %v", p.Name, err)
				continue
			}
			if onDisk, err := os.ReadFile(dest); err == nil && bytes.Equal(onDisk, wrapped) {
				continue
			}
			if err := provider.Save(providersDir, p.FileName, wrapped); err != nil {
				a.opts.Log.Printf("sync: save inline provider %s: %v", p.Name, err)
				continue
			}
			metas[p.ID] = provider.Meta{ID: p.ID, NodeCount: count, Fetched: time.Now()}
			metaChanged = true

		case config.ProviderFile:
			// An imported local file has no source to re-fetch, so its payload
			// travels inside shared.json. Writing it here is what turns a pulled
			// provider description into a staged file the compiler can read.
			if p.LocalPayload == "" {
				continue
			}
			desired := []byte(p.LocalPayload)
			if existing, readErr := os.ReadFile(dest); readErr == nil && bytes.Equal(existing, desired) {
				continue
			}
			if err := provider.Save(providersDir, p.FileName, desired); err != nil {
				a.opts.Log.Printf("sync: save imported file %s: %v", p.Name, err)
				continue
			}
			count := 0
			if inspected, err := provider.Inspect(desired); err == nil {
				count = inspected.NodeCount
			}
			metas[p.ID] = provider.Meta{ID: p.ID, NodeCount: count, Fetched: time.Now()}
			metaChanged = true

		case config.ProviderSubscription:
			rawURL := strings.TrimSpace(p.URL)
			if rawURL == "" {
				continue
			}
			itemCtx, cancel := context.WithTimeout(ctx, hydrateItemTimeout)
			var (
				body  []byte
				usage provider.Usage
				err   error
			)
			if proxyAddr != "" {
				body, usage, err = provider.FetchWithFallbackContext(itemCtx, rawURL, proxyAddr)
			} else {
				body, usage, err = provider.FetchContext(itemCtx, rawURL)
			}
			cancel()
			if err != nil {
				a.recordProviderError(&metas, p, err)
				metaChanged = true
				a.opts.Log.Printf("sync: fetch provider %s: %v", p.Name, err)
				continue
			}
			inspected, err := provider.Inspect(body)
			if err != nil {
				a.recordProviderError(&metas, p, err)
				metaChanged = true
				a.opts.Log.Printf("sync: inspect provider %s: %v", p.Name, err)
				continue
			}
			if err := provider.Save(providersDir, p.FileName, body); err != nil {
				a.opts.Log.Printf("sync: save provider %s: %v", p.Name, err)
				continue
			}
			metas[p.ID] = provider.Meta{
				ID: p.ID, Usage: usage, Fetched: time.Now(),
				NodeCount:          inspected.NodeCount,
				HasImportedRouting: inspected.HasImportedRouting,
				ImportedGroupNames: inspected.ImportedGroupNames,
			}
			metaChanged = true
		}
	}
	if metaChanged {
		// The row's own error text is where a failed refresh is shown, so it has to land.
		_ = provider.SaveMeta(a.opts.DataDir, metas)
	}

	rsMetas, _ := ruleset.LoadMeta(a.opts.DataDir)
	rsMetaChanged := false
	for _, rs := range shared.RuleSets {
		if ctx.Err() != nil {
			break
		}
		if !rs.Enabled || rs.FileName == "" || strings.TrimSpace(rs.URL) == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(rulesetsDir, rs.FileName)); err == nil {
			continue
		}
		itemCtx, cancel := context.WithTimeout(ctx, hydrateItemTimeout)
		body, err := ruleset.FetchContext(itemCtx, rs.URL)
		cancel()
		if err != nil {
			a.opts.Log.Printf("sync: fetch rule set %s: %v", rs.Name, err)
			meta := rsMetas[rs.ID]
			meta.ID = rs.ID
			meta.LastError = err.Error()
			rsMetas[rs.ID] = meta
			rsMetaChanged = true
			continue
		}
		lines, skipped, err := ruleset.Parse(body)
		if err != nil {
			a.opts.Log.Printf("sync: parse rule set %s: %v", rs.Name, err)
			meta := rsMetas[rs.ID]
			meta.ID = rs.ID
			meta.LastError = err.Error()
			rsMetas[rs.ID] = meta
			rsMetaChanged = true
			continue
		}
		if err := ruleset.Save(rulesetsDir, rs.FileName, lines); err != nil {
			a.opts.Log.Printf("sync: save rule set %s: %v", rs.Name, err)
			meta := rsMetas[rs.ID]
			meta.ID = rs.ID
			meta.LastError = err.Error()
			rsMetas[rs.ID] = meta
			rsMetaChanged = true
			continue
		}
		rsMetas[rs.ID] = ruleset.Meta{
			ID:        rs.ID,
			RuleCount: len(lines),
			Skipped:   skipped,
			UpdatedAt: time.Now(),
		}
		rsMetaChanged = true
	}
	if rsMetaChanged {
		_ = ruleset.SaveMeta(a.opts.DataDir, rsMetas)
	}
}

// recordProviderError puts a failed hydration where the provider's row can show it.
func (a *App) recordProviderError(metas *map[string]provider.Meta, p config.ProviderSpec, err error) {
	meta := (*metas)[p.ID]
	meta.ID = p.ID
	meta.LastError = err.Error()
	(*metas)[p.ID] = meta
}

// ScheduleAutoSync arms the debounced automatic WebDAV sync after a user edit.
func (a *App) ScheduleAutoSync() { a.scheduleAutoSync() }

// scheduleAutoSync arms the debounced automatic sync.
//
// Thirty seconds of quiet after the last change: a user editing three rules in a row gets
// one upload, not three, and a sync while a rule is half-typed would publish a
// configuration that is about to change.
func (a *App) scheduleAutoSync() {
	a.mu.Lock()
	manager := a.syncMgr
	if manager == nil || !manager.View().Configured || !manager.View().AutoSync {
		a.mu.Unlock()
		return
	}
	if a.autoSyncTimer != nil {
		a.autoSyncTimer.Stop()
	}
	a.autoSyncTimer = time.AfterFunc(30*time.Second, func() {
		if a.shuttingDown.Load() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		pulled, err := manager.Sync(ctx)
		if err != nil {
			a.opts.Log.Printf("sync: automatic sync failed: %v", err)
			a.broadcastSnapshot()
			return
		}
		a.afterSyncChange(ctx, pulled)
	})
	a.mu.Unlock()
}

// stopAutoSync cancels a pending automatic sync. Called on shutdown.
func (a *App) stopAutoSync() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.autoSyncTimer != nil {
		a.autoSyncTimer.Stop()
		a.autoSyncTimer = nil
	}
}

// --- MCP --------------------------------------------------------------------

// MCPPolicyView is the tool policy table.
func (a *App) MCPPolicyView() api.MCPPolicyView {
	local := a.store.Local()
	overrides := local.MCPToolPolicy

	list := mcp.PolicyList(overrides)
	tools := make([]api.MCPToolPolicyView, 0, len(list))
	for _, entry := range list {
		tools = append(tools, api.MCPToolPolicyView{
			Name:        entry.Name,
			Default:     string(entry.Default),
			Effective:   string(entry.Effective),
			Summary:     entry.Summary,
			Description: entry.Description,
		})
	}
	return api.MCPPolicyView{Tools: tools, ActiveUI: a.HasActiveUI()}
}

// UpdateMCPPolicy changes one tool's policy.
func (a *App) UpdateMCPPolicy(tool, policy string) error {
	if _, ok := mcp.ToolByName(tool); !ok {
		return fmt.Errorf("app: no MCP tool named %q", tool)
	}
	candidate := mcp.Policy(policy)
	if !mcp.ValidPolicy(candidate) {
		// A value the server does not understand is refused here rather than ignored:
		// the UI has three buttons, and a fourth spelling means a bug worth reporting.
		return fmt.Errorf("app: %q is not a policy (want allow, ask or deny)", policy)
	}

	if err := a.store.UpdateLocal(func(c *config.LocalConfig) error {
		if c.MCPToolPolicy == nil {
			c.MCPToolPolicy = map[string]string{}
		}
		c.MCPToolPolicy[tool] = string(candidate)
		return nil
	}); err != nil {
		return err
	}
	a.broadcastSnapshot()
	return nil
}

// DecideMCPApproval answers a pending request.
func (a *App) DecideMCPApproval(id string, approve bool) error {
	a.mu.RLock()
	broker := a.mcpBroker
	a.mu.RUnlock()
	if broker == nil {
		return errors.New("app: no approval is being asked")
	}
	return broker.Decide(id, approve)
}

// MCPApprovalsView is the pending list, for the snapshot.
func (a *App) MCPApprovalsView() []api.MCPApprovalView {
	a.mu.RLock()
	broker := a.mcpBroker
	a.mu.RUnlock()
	if broker == nil {
		return []api.MCPApprovalView{}
	}
	pending := broker.Pending()
	out := make([]api.MCPApprovalView, 0, len(pending))
	for _, entry := range pending {
		out = append(out, api.MCPApprovalView{
			ID:        entry.ID,
			Tool:      entry.Tool,
			Summary:   entry.Summary,
			Arguments: entry.Arguments,
			CreatedAt: entry.CreatedAt,
			ExpiresAt: entry.ExpiresAt,
		})
	}
	return out
}

// ExecuteMCPTool runs one tool, enforcing its policy.
//
// The order is the safety model:
//
//  1. An unknown tool is refused, so a typo cannot reach the executor.
//  2. A denied tool is refused without asking: the user said no once.
//  3. An allowed tool runs.
//  4. An ask tool asks, which is where a headless run fails immediately rather than
//     waiting for a window that is not there.
//
// The result is redacted before it is returned, so no caller can leak what the tool read.
func (a *App) ExecuteMCPTool(ctx context.Context, tool string, args map[string]any) (any, error) {
	definition, ok := mcp.ToolByName(tool)
	if !ok {
		return nil, fmt.Errorf("app: no MCP tool named %q", tool)
	}
	policy := mcp.EffectivePolicy(tool, a.store.Local().MCPToolPolicy)

	switch policy {
	case mcp.PolicyDeny:
		return nil, fmt.Errorf("app: the tool %q is denied by policy", tool)

	case mcp.PolicyAsk:
		a.mu.RLock()
		broker := a.mcpBroker
		a.mu.RUnlock()
		if broker == nil {
			return nil, errors.New("app: no approval gate is available")
		}
		// The arguments are redacted before they reach the dialog: a passphrase typed
		// into a form is not something a banner should display.
		decision, err := broker.Request(ctx, tool, definition.Summary, mcp.RedactValue(args))
		if err != nil {
			// The gate distinguishes "nothing could ask" from "a person refused". The
			// first is the case a headless run always hits, and the API maps it to a
			// status the caller can branch on, so it is wrapped rather than flattened.
			if errors.Is(err, mcp.ErrNoUI) {
				return nil, fmt.Errorf("%w: %v", api.ErrNoWindow, err)
			}
			return nil, err
		}
		if !decision.Approved {
			switch decision.Reason {
			case "timeout":
				return nil, fmt.Errorf("app: the request to run %q timed out; nobody answered", tool)
			case "cancelled":
				return nil, fmt.Errorf("app: the request to run %q was cancelled", tool)
			default:
				return nil, fmt.Errorf("app: the request to run %q was denied", tool)
			}
		}
	}

	result, err := a.runMCPTool(ctx, tool, args)
	if err != nil {
		return nil, err
	}
	return mcp.RedactValue(result), nil
}

// runMCPTool is the executor: the tools themselves.
func (a *App) runMCPTool(ctx context.Context, tool string, args map[string]any) (any, error) {
	switch tool {
	case "vane_status":
		return a.mcpStatusView(), nil

	case "vane_list_routes":
		snap := a.Snapshot()
		return snap.Routes, nil

	case "vane_list_providers":
		snap := a.Snapshot()
		return snap.Providers, nil

	case "vane_test_rule":
		host := stringArg(args, "host")
		if host == "" {
			return nil, errors.New("app: vane_test_rule needs a host")
		}
		return a.mcpRuleTest(host)

	case "vane_list_connections":
		return a.mcpConnections(ctx)

	case "vane_conn_history":
		return map[string]any{"items": a.mon.ConnHistory(100)}, nil

	case "vane_query_dns":
		host := stringArg(args, "host")
		if host == "" {
			return nil, errors.New("app: vane_query_dns needs a host")
		}
		qtype := stringArg(args, "type")
		if qtype == "" {
			qtype = "A"
		}
		return a.QueryDNS(ctx, host, qtype)

	case "vane_get_logs":
		level := stringArg(args, "level")
		return a.mcpLogs(level)

	case "vane_set_mode":
		mode := stringArg(args, "mode")
		if err := a.SetMode(config.EngineMode(mode)); err != nil {
			return nil, err
		}
		return map[string]any{"mode": mode}, nil

	case "vane_set_takeover":
		enabled, ok := boolArg(args, "enabled")
		if !ok {
			return nil, errors.New("app: vane_set_takeover needs enabled")
		}
		method := config.TakeoverMethod(stringArg(args, "method"))
		if method == "" {
			method = a.store.Local().TakeoverMethod
		}
		if err := a.SetTakeover(enabled, method); err != nil {
			return nil, err
		}
		return map[string]any{"enabled": enabled, "method": string(method)}, nil

	case "vane_select_node":
		group, node := stringArg(args, "groupId"), stringArg(args, "node")
		if group == "" || node == "" {
			return nil, errors.New("app: vane_select_node needs groupId and node")
		}
		if err := a.SelectNode(group, node); err != nil {
			return nil, err
		}
		return map[string]any{"groupId": group, "node": node}, nil

	case "vane_set_route_lock":
		group := stringArg(args, "groupId")
		locked, ok := boolArg(args, "locked")
		if group == "" || !ok {
			return nil, errors.New("app: vane_set_route_lock needs groupId and locked")
		}
		warning, err := a.SetLock(group, locked)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"groupId": group, "locked": locked}
		if warning != "" {
			// The lock was written and cannot be kept. Passing the warning on is the
			// point: a model that reported "locked" would be lying to its user.
			out["warning"] = warning
		}
		return out, nil

	case "vane_add_rule":
		group, text := stringArg(args, "groupId"), stringArg(args, "text")
		if group == "" || text == "" {
			return nil, errors.New("app: vane_add_rule needs groupId and text")
		}
		drop, _ := boolArg(args, "drop")
		rule, err := a.AddRule(group, text, drop)
		if err != nil {
			return nil, err
		}
		return rule, nil

	case "vane_flush_cache":
		if err := a.FlushCache(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"flushed": true}, nil

	case "vane_probe_speed":
		group := stringArg(args, "groupId")
		if err := a.ProbeSpeed(ctx, group); err != nil {
			return nil, err
		}
		return map[string]any{"started": true}, nil

	case "vane_sync_now":
		pulled, err := a.SyncNow(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"pulled": pulled}, nil

	default:
		return nil, fmt.Errorf("app: the tool %q is not implemented", tool)
	}
}

// mcpStatusView is the status tool's answer.
//
// A summarised view rather than the whole snapshot: a model asking "what is the state"
// needs the health, the mode and the port, and sending the route matrix for it would be
// noise that costs tokens and hides the answer.
func (a *App) mcpStatusView() map[string]any {
	snap := a.Snapshot()
	return map[string]any{
		"version":        snap.Version,
		"health":         snap.Health,
		"mode":           snap.Mode,
		"takeover":       snap.Takeover.Enabled,
		"method":         snap.Takeover.Method,
		"engineRunning":  snap.Takeover.EngineRunning,
		"mixedPort":      snap.Takeover.MixedPort,
		"lockEffective":  snap.LockEffective,
		"routeCount":     len(snap.Routes),
		"providerCount":  len(snap.Providers),
		"alertCount":     len(snap.Alerts),
	}
}

// mcpRuleTest answers where a host would go.
func (a *App) mcpRuleTest(host string) (any, error) {
	result, err := a.TestAddress(host)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// mcpConnections reads the live connection list.
func (a *App) mcpConnections(ctx context.Context) (any, error) {
	a.mu.RLock()
	controller := a.controller
	a.mu.RUnlock()
	if controller == nil {
		return map[string]any{"items": []any{}, "note": "the engine is not running"}, nil
	}
	connections, err := controller.GetConnections(ctx)
	if err != nil {
		return nil, err
	}
	return connections, nil
}

// mcpLogs reads the log ring.
func (a *App) mcpLogs(level string) (any, error) {
	entries := a.mon.Logs(strings.TrimSpace(level))
	return map[string]any{"items": entries}, nil
}

// stringArg reads a string argument.
func stringArg(args map[string]any, name string) string {
	if args == nil {
		return ""
	}
	value, _ := args[name].(string)
	return strings.TrimSpace(value)
}

// boolArg reads a boolean argument, reporting whether it was there.
func boolArg(args map[string]any, name string) (bool, bool) {
	if args == nil {
		return false, false
	}
	value, ok := args[name].(bool)
	return value, ok
}
