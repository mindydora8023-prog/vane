// Encrypted WebDAV snapshot sync, diff backup/restore, auto-sync scheduling, and post-pull hydration.
package app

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
	"github.com/vane-proxy/vane/core/provider"
	"github.com/vane-proxy/vane/core/ruleset"
	vanesync "github.com/vane-proxy/vane/core/sync"
)

// hydrateItemTimeout bounds one missing subscription or rule-set download after a pull.
//
// Per item, not per sync: a blocked host costs this much and no more, and the providers
// behind it still load. It is a var so a test can shorten it.
var hydrateItemTimeout = 20 * time.Second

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
