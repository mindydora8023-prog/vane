package app

// Online refresh of the bundled rule data. Manual runs come from the API; the weekly
// silent run is a loop that only fires when it cannot get in the user's way: takeover is
// on and the engine answers (so the proxy can carry the download), the network is quiet,
// and no bandwidth test is running.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/monitor"
)

const (
	assetsAutoInterval   = 7 * 24 * time.Hour
	assetsAutoFirstWait  = 2 * time.Minute
	assetsAutoWake       = 30 * time.Minute
	assetsAutoRetryAfter = 6 * time.Hour
	// assetsIdleBytesPerSec is the combined up+down rate under which the network counts
	// as quiet.
	assetsIdleBytesPerSec = 256 * 1024
	assetsIdleWindowSec   = 10
)

// ruleAssetsView is the cached summary a snapshot carries. It never touches the network.
func (a *App) ruleAssetsView() api.RuleAssetsView {
	st := a.assetsUpdater.State()
	return api.RuleAssetsView{
		TotalCount:    st.Total,
		OverrideCount: st.Override,
		Updating:      a.assetsUpdating.Load(),
		LastCheckedAt: st.LastCheckedAt,
		LastUpdatedAt: st.LastUpdatedAt,
		LastError:     st.LastError,
	}
}

// UpdateRuleAssets refreshes the rule data and reloads the engine if any file changed.
func (a *App) UpdateRuleAssets(ctx context.Context) (api.RuleAssetsUpdateResult, error) {
	if !a.assetsUpdating.CompareAndSwap(false, true) {
		return api.RuleAssetsUpdateResult{}, errors.New("app: 规则库正在更新")
	}
	a.broadcastSnapshot()
	defer func() {
		a.assetsUpdating.Store(false)
		a.broadcastSnapshot()
	}()

	// Through the engine's own proxy when it is up, so a network that blocks the source
	// still works; the updater falls back to a direct connection by itself.
	proxyAddr := ""
	a.mu.RLock()
	running := a.controller != nil && a.engineErr == ""
	a.mu.RUnlock()
	if running {
		proxyAddr = fmt.Sprintf("127.0.0.1:%d", a.mixedPort())
	}

	res := a.assetsUpdater.Update(ctx, proxyAddr)
	out := api.RuleAssetsUpdateResult{
		Checked: res.Checked, Updated: res.Updated, Unchanged: res.Unchanged,
		Failed: res.Failed, UpdatedAt: res.At, Error: res.Error,
	}
	if res.Changed() {
		if err := a.reload(ctx); err != nil {
			return out, fmt.Errorf("app: 规则库已更新，但重新加载失败：%w", err)
		}
	}
	if res.Checked > 0 && res.Failed == res.Checked {
		return out, fmt.Errorf("app: 规则库更新失败：%s", res.Error)
	}
	return out, ctx.Err()
}

// assetsAutoDue decides whether a silent weekly run may start now. It is a plain
// function of its inputs so every condition can be tested.
func assetsAutoDue(enabled, engineRunning, takeover, probing bool, lastChecked, lastAttempt, now time.Time, window []monitor.Sample) bool {
	if !enabled || !engineRunning || !takeover || probing {
		return false
	}
	if !lastChecked.IsZero() && now.Sub(lastChecked) < assetsAutoInterval {
		return false
	}
	if !lastAttempt.IsZero() && now.Sub(lastAttempt) < assetsAutoRetryAfter {
		return false
	}
	// Quiet means the recent seconds, not an average over the whole minute.
	if len(window) < 5 {
		return false
	}
	recent := window
	if len(recent) > assetsIdleWindowSec {
		recent = recent[len(recent)-assetsIdleWindowSec:]
	}
	var total int64
	for _, s := range recent {
		total += s.UpBps + s.DownBps
	}
	return total/int64(len(recent)) < assetsIdleBytesPerSec
}

func (a *App) assetsAutoUpdateLoop() {
	timer := time.NewTimer(assetsAutoFirstWait)
	defer timer.Stop()
	for {
		select {
		case <-a.shutdownCh:
			return
		case <-timer.C:
		}
		a.maybeAutoUpdateAssets()
		timer.Reset(assetsAutoWake)
	}
}

func (a *App) maybeAutoUpdateAssets() {
	if a.shuttingDown.Load() || a.assetsUpdating.Load() {
		return
	}
	shared := a.store.Shared()
	local := a.store.Local()
	a.mu.RLock()
	running := a.controller != nil && a.engineErr == ""
	a.mu.RUnlock()
	a.bwMu.Lock()
	probing := a.bwStatus.Running
	a.bwMu.Unlock()

	st := a.assetsUpdater.State()
	var lastChecked, lastAttempt time.Time
	if st.LastCheckedAt > 0 {
		lastChecked = time.UnixMilli(st.LastCheckedAt)
	}
	if at := a.assetsAttemptAt.Load(); at > 0 {
		lastAttempt = time.UnixMilli(at)
	}
	now := time.Now()
	if !assetsAutoDue(shared.General.AutoUpdateAssets, running, local.TakeoverEnabled, probing,
		lastChecked, lastAttempt, now, a.mon.Window()) {
		return
	}
	a.assetsAttemptAt.Store(now.UnixMilli())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res, err := a.UpdateRuleAssets(ctx)
	switch {
	case err != nil:
		a.opts.Log.Printf("rule data auto-update: %v", err)
	case res.Updated > 0:
		a.opts.Log.Printf("rule data auto-update: %d of %d files refreshed", res.Updated, res.Checked)
	}
}
