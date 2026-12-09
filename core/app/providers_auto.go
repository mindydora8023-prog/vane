package app

// Background automatic refresh for subscription providers whose UpdateHours > 0.
//
// Like the weekly rule-asset updater, this loop runs silently in the background,
// skips while a bandwidth probe is in flight, and backs off on failures so an
// unreachable host is retried hourly rather than on every wake-up.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/provider"
)

const (
	providersAutoFirstWait    = 45 * time.Second
	providersAutoWake         = 5 * time.Minute
	providersAutoRetryAfter   = 1 * time.Hour
	providersAutoFetchTimeout = 45 * time.Second
)

func (a *App) clockNow() time.Time {
	if a.nowFn != nil {
		return a.nowFn()
	}
	return time.Now()
}

// providerAutoDue reports whether one subscription should be auto-refreshed now.
// It is a pure function of its inputs so every boundary condition can be tested.
func providerAutoDue(spec config.ProviderSpec, lastFetched, lastAttempt, now time.Time) bool {
	if !spec.Enabled || spec.Kind != config.ProviderSubscription ||
		strings.TrimSpace(spec.URL) == "" || spec.UpdateHours <= 0 {
		return false
	}
	interval := time.Duration(spec.UpdateHours) * time.Hour
	if !lastFetched.IsZero() && now.Sub(lastFetched) < interval {
		return false
	}
	if !lastAttempt.IsZero() && now.Sub(lastAttempt) < providersAutoRetryAfter {
		return false
	}
	return true
}

func (a *App) providersAutoUpdateLoop() {
	timer := time.NewTimer(providersAutoFirstWait)
	defer timer.Stop()
	for {
		select {
		case <-a.shutdownCh:
			return
		case <-timer.C:
		}
		a.maybeAutoUpdateProviders(context.Background())
		timer.Reset(providersAutoWake)
	}
}

func (a *App) maybeAutoUpdateProviders(ctx context.Context) {
	if a.shuttingDown.Load() {
		return
	}
	a.bwMu.Lock()
	probing := a.bwStatus.Running
	a.bwMu.Unlock()
	if probing {
		return
	}
	if !a.providersAutoUpdating.CompareAndSwap(false, true) {
		return
	}
	defer a.providersAutoUpdating.Store(false)

	shared := a.store.Shared()
	metas, _ := provider.LoadMeta(a.opts.DataDir)
	now := a.clockNow()

	a.providersAutoMu.Lock()
	if a.providersAutoAttempt == nil {
		a.providersAutoAttempt = map[string]time.Time{}
	}
	var due []config.ProviderSpec
	anyEnabled := false
	for _, spec := range shared.Providers {
		if spec.Enabled {
			anyEnabled = true
		}
		lastFetched := metas[spec.ID].Fetched
		lastAttempt := a.providersAutoAttempt[spec.ID]
		if providerAutoDue(spec, lastFetched, lastAttempt, now) {
			due = append(due, spec)
		}
	}
	a.providersAutoMu.Unlock()

	if len(due) == 0 {
		return
	}

	proxyAddr := ""
	a.mu.RLock()
	running := a.controller != nil && a.engineErr == ""
	a.mu.RUnlock()
	if running && anyEnabled {
		if port := a.mixedPort(); port > 0 {
			proxyAddr = fmt.Sprintf("127.0.0.1:%d", port)
		}
	}

	fetchFn := a.providerFetchFn
	if fetchFn == nil {
		fetchFn = func(fctx context.Context, rawURL, proxy string) ([]byte, provider.Usage, error) {
			if proxy != "" {
				return provider.FetchWithFallbackContext(fctx, rawURL, proxy)
			}
			return provider.FetchContext(fctx, rawURL)
		}
	}

	providersDir := filepath.Join(a.opts.DataDir, "providers")
	anyUpdated := false
	anyChanged := false

	for _, spec := range due {
		if a.shuttingDown.Load() || ctx.Err() != nil {
			break
		}

		a.providersAutoMu.Lock()
		a.providersAutoAttempt[spec.ID] = now
		a.providersAutoMu.Unlock()

		itemCtx, cancel := context.WithTimeout(ctx, providersAutoFetchTimeout)
		body, usage, err := fetchFn(itemCtx, spec.URL, proxyAddr)
		cancel()

		meta := metas[spec.ID]
		meta.ID = spec.ID

		if err != nil {
			meta.LastError = err.Error()
			metas[spec.ID] = meta
			_ = provider.SaveMeta(a.opts.DataDir, metas)
			a.opts.Log.Printf("provider auto-update %s (%s): %v", spec.Name, spec.ID, err)
			anyChanged = true
			continue
		}

		inspected, err := provider.Inspect(body)
		if err != nil {
			meta.LastError = err.Error()
			metas[spec.ID] = meta
			_ = provider.SaveMeta(a.opts.DataDir, metas)
			a.opts.Log.Printf("provider auto-update %s (%s): inspect: %v", spec.Name, spec.ID, err)
			anyChanged = true
			continue
		}

		if err := provider.Save(providersDir, spec.FileName, body); err != nil {
			meta.LastError = err.Error()
			metas[spec.ID] = meta
			_ = provider.SaveMeta(a.opts.DataDir, metas)
			a.opts.Log.Printf("provider auto-update %s (%s): save: %v", spec.Name, spec.ID, err)
			anyChanged = true
			continue
		}

		meta.Usage = usage
		meta.NodeCount = inspected.NodeCount
		meta.HasImportedRouting = inspected.HasImportedRouting
		meta.ImportedGroupNames = inspected.ImportedGroupNames
		meta.Fetched = now
		meta.LastError = ""
		metas[spec.ID] = meta
		if spec.HasImportedRouting != inspected.HasImportedRouting {
			_ = a.store.UpdateShared(func(c *config.SharedConfig) error {
				for i := range c.Providers {
					if c.Providers[i].ID == spec.ID {
						c.Providers[i].HasImportedRouting = inspected.HasImportedRouting
						break
					}
				}
				return nil
			})
		}
		if err := provider.SaveMeta(a.opts.DataDir, metas); err != nil {
			a.opts.Log.Printf("provider auto-update %s (%s): save meta: %v", spec.Name, spec.ID, err)
		} else {
			a.opts.Log.Printf("provider auto-update %s (%s): refreshed (%d nodes)", spec.Name, spec.ID, inspected.NodeCount)
		}
		anyUpdated = true
		anyChanged = true
	}

	if anyUpdated {
		if err := a.reload(ctx); err != nil {
			a.opts.Log.Printf("provider auto-update reload: %v", err)
		}
	}
	if anyChanged {
		a.broadcastSnapshot()
	}
}
