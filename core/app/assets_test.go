package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/monitor"
)

func TestAssetsAutoDue(t *testing.T) {
	now := time.Unix(1_750_000_000, 0)
	quiet := make([]monitor.Sample, 10)
	for i := range quiet {
		quiet[i] = monitor.Sample{UpBps: 100, DownBps: 200}
	}
	busy := append([]monitor.Sample(nil), quiet...)
	busy[9] = monitor.Sample{DownBps: 10 << 20}

	if !assetsAutoDue(true, true, true, false, time.Time{}, time.Time{}, now, quiet) {
		t.Fatal("fresh install, engine up, takeover on, quiet network should be due")
	}
	if assetsAutoDue(false, true, true, false, time.Time{}, time.Time{}, now, quiet) {
		t.Fatal("disabled pref should not run")
	}
	if assetsAutoDue(true, false, true, false, time.Time{}, time.Time{}, now, quiet) {
		t.Fatal("stopped engine should not run")
	}
	if assetsAutoDue(true, true, false, false, time.Time{}, time.Time{}, now, quiet) {
		t.Fatal("takeover off should not run")
	}
	if assetsAutoDue(true, true, true, true, time.Time{}, time.Time{}, now, quiet) {
		t.Fatal("should not run during a bandwidth test")
	}
	if assetsAutoDue(true, true, true, false, now.Add(-6*24*time.Hour), time.Time{}, now, quiet) {
		t.Fatal("checked within 7 days should wait")
	}
	if !assetsAutoDue(true, true, true, false, now.Add(-8*24*time.Hour), time.Time{}, now, quiet) {
		t.Fatal("checked over 7 days ago should run")
	}
	if assetsAutoDue(true, true, true, false, time.Time{}, now.Add(-time.Hour), now, quiet) {
		t.Fatal("recent attempt should back off")
	}
	if assetsAutoDue(true, true, true, false, time.Time{}, time.Time{}, now, busy) {
		t.Fatal("busy network should skip")
	}
}

func TestUpdateRuleAssetsPopulatesSnapshotAndReloads(t *testing.T) {
	a, drv, _, _ := testApp(t)
	if err := a.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background())

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("fresh-mrs-payload"))
	}))
	defer srv.Close()
	a.assetsUpdater.BaseURL = srv.URL

	reloadsBefore := drv.reloadCount()
	res, err := a.UpdateRuleAssets(context.Background())
	if err != nil {
		t.Fatalf("UpdateRuleAssets: %v", err)
	}
	if res.Updated == 0 || res.Failed != 0 || hits.Load() == 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if drv.reloadCount() <= reloadsBefore {
		t.Fatal("updating rule assets did not reload the engine")
	}
	snap := a.Snapshot()
	if snap.RuleAssets.Updating || snap.RuleAssets.OverrideCount != res.Checked || snap.RuleAssets.LastUpdatedAt == 0 {
		t.Fatalf("snapshot ruleAssets = %+v", snap.RuleAssets)
	}
}

func TestRejectDropAndFlushCacheValidation(t *testing.T) {
	a, _, _, _ := testApp(t)
	if err := a.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background())

	if err := a.SetRejectDrop(config.GroupAI, true); err == nil {
		t.Fatal("non-reject group must refuse rejectDrop")
	}
	if err := a.SetRejectDrop(config.GroupBlock, true); err != nil {
		t.Fatalf("SetRejectDrop block: %v", err)
	}
	rule, err := a.AddRule(config.GroupBlock, "ads.example", true)
	if err != nil || !rule.Drop {
		t.Fatalf("AddRule drop: %+v %v", rule, err)
	}
	if err := a.SetRuleDrop(config.GroupBlock, rule.ID, false); err != nil {
		t.Fatalf("SetRuleDrop: %v", err)
	}
	// Proxy group ignores drop on AddRule.
	proxyRule, err := a.AddRule(config.GroupAI, "ai.example", true)
	if err != nil || proxyRule.Drop {
		t.Fatalf("proxy group should not keep drop: %+v %v", proxyRule, err)
	}
	// Fake driver has no controller; FlushCache returns an explicit error instead of crashing.
	a.mu.Lock()
	a.controller = nil
	a.mu.Unlock()
	if err := a.FlushCache(context.Background()); err == nil {
		t.Fatal("FlushCache without controller must fail")
	}
}

func TestSetRouteServicesAndCatalog(t *testing.T) {
	a, _, _, _ := testApp(t)
	if err := a.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background())

	snap := a.Snapshot()
	catalogIDs := map[string]bool{}
	for _, svc := range snap.ServiceCatalog {
		catalogIDs[svc.ID] = true
	}
	for _, want := range []string{"telegram", "steam", "apple", "microsoft"} {
		if !catalogIDs[want] {
			t.Fatalf("ServiceCatalog missing %q", want)
		}
	}

	if err := a.SetRouteServices(config.GroupDefault, []string{"apple"}); err == nil {
		t.Fatal("default group must refuse built-in services")
	}
	if err := a.SetRouteServices(config.GroupDirect, []string{"nonexistent"}); err == nil {
		t.Fatal("unknown service must be rejected")
	}
	if err := a.SetRouteServices(config.GroupDirect, []string{"private", "cn", "apple", "microsoft", "apple"}); err != nil {
		t.Fatalf("SetRouteServices direct: %v", err)
	}
	g, ok := a.Store().Shared().GroupByID(config.GroupDirect)
	if !ok || len(g.Services) != 4 || g.Services[2] != "apple" || g.Services[3] != "microsoft" {
		t.Fatalf("persisted direct services = %+v", g.Services)
	}
}
