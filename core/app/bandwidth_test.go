package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vane-proxy/vane/core/api"
	"github.com/vane-proxy/vane/core/config"
	"github.com/vane-proxy/vane/core/probe"
)

func TestProbeBandwidthSingleAndCache(t *testing.T) {
	a, _, _, _ := testApp(t)
	a.bwProbeFn = func(_ context.Context, node string) (probe.BandwidthInfo, error) {
		return probe.BandwidthInfo{
			BytesPerSec: 12_500_000,
			Bytes:       10 << 20,
			DurationMs:  840,
			TestedAt:    time.Now().UnixMilli(),
		}, nil
	}

	res, err := a.ProbeBandwidth(context.Background(), api.BandwidthProbeRequest{Node: "HK-01"})
	if err != nil {
		t.Fatalf("ProbeBandwidth: %v", err)
	}
	if len(res.Results) != 1 || res.Results[0].BytesPerSec != 12_500_000 || res.Failed != 0 {
		t.Fatalf("res = %+v", res)
	}
	var nv api.NodeView
	nv.Name = "HK-01"
	a.fillBandwidth(&nv)
	if nv.BandwidthBps != 12_500_000 || nv.BandwidthAt == 0 {
		t.Fatalf("fillBandwidth = %+v", nv)
	}
}

func TestProbeBandwidthGroupFiltersBadLatencyAndSerialises(t *testing.T) {
	a, _, _, _ := testApp(t)
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = []config.ProviderSpec{{ID: "p1", Name: "p1", Kind: config.ProviderInline, Enabled: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.providerNodes["p1"] = []string{"HK-01", "JP-01", "DEAD-01"}
	a.speedResults[config.GroupAI+"\x00HK-01"] = probe.Result{Node: "HK-01", Status: probe.StatusOK}
	a.speedResults[config.GroupAI+"\x00JP-01"] = probe.Result{Node: "JP-01", Status: probe.StatusOK}
	a.speedResults[config.GroupAI+"\x00DEAD-01"] = probe.Result{Node: "DEAD-01", Status: probe.StatusTimeout}
	a.mu.Unlock()

	var inFlight, maxInFlight atomic.Int32
	a.bwProbeFn = func(_ context.Context, node string) (probe.BandwidthInfo, error) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)
		time.Sleep(15 * time.Millisecond)
		if node == "JP-01" {
			return probe.BandwidthInfo{Error: "timeout"}, errors.New("timeout")
		}
		return probe.BandwidthInfo{BytesPerSec: 8_000_000, Bytes: 4 << 20, DurationMs: 500, TestedAt: 1}, nil
	}

	res, err := a.ProbeBandwidth(context.Background(), api.BandwidthProbeRequest{GroupID: config.GroupAI})
	if err != nil {
		t.Fatalf("ProbeBandwidth group: %v", err)
	}
	if maxInFlight.Load() != 1 {
		t.Fatalf("want serial execution (1), saw %d concurrent", maxInFlight.Load())
	}
	if len(res.Results) != 2 || res.Failed != 1 {
		t.Fatalf("DEAD-01 should be skipped; got %+v", res)
	}
}

func TestProbeBandwidthCancelAndConflict(t *testing.T) {
	a, _, _, _ := testApp(t)
	a.mu.Lock()
	a.providerNodes["p1"] = []string{"N1", "N2"}
	a.mu.Unlock()
	if err := a.store.UpdateShared(func(c *config.SharedConfig) error {
		c.Providers = []config.ProviderSpec{{ID: "p1", Name: "p1", Kind: config.ProviderInline, Enabled: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{}, 1)
	a.bwProbeFn = func(ctx context.Context, node string) (probe.BandwidthInfo, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return probe.BandwidthInfo{}, ctx.Err()
	}

	done := make(chan api.BandwidthProbeResult, 1)
	go func() {
		r, _ := a.ProbeBandwidth(context.Background(), api.BandwidthProbeRequest{GroupID: config.GroupAI})
		done <- r
	}()
	<-started
	if _, err := a.ProbeBandwidth(context.Background(), api.BandwidthProbeRequest{Node: "N1"}); err == nil {
		t.Fatal("overlapping run must fail")
	}
	a.CancelBandwidthProbe()
	res := <-done
	if !res.Cancelled {
		t.Fatalf("expected Cancelled=true, got %+v", res)
	}
}
