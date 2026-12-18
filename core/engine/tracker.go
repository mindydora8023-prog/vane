package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/bufio"
	N "github.com/sagernet/sing/common/network"
)

const (
	TrafficFileName      = "traffic.json"
	SpeedRingCapacity    = 300
	MaxClosedConnections = 200
)

// SpeedSample represents a 1-second bandwidth measurement in bytes/sec.
type SpeedSample struct {
	Timestamp int64 `json:"timestamp"` // Unix seconds
	UpBps     int64 `json:"upBps"`
	DownBps   int64 `json:"downBps"`
}

// TrafficSnapshot summarizes live bandwidth, 5-minute (300s) history, session totals, and
// persisted daily totals (automatically rolling over at local midnight).
type TrafficSnapshot struct {
	UpBps       int64         `json:"upBps"`
	DownBps     int64         `json:"downBps"`
	SessionUp   int64         `json:"sessionUp"`
	SessionDown int64         `json:"sessionDown"`
	TodayDate   string        `json:"todayDate"`
	TodayUp     int64         `json:"todayUp"`
	TodayDown   int64         `json:"todayDown"`
	History     []SpeedSample `json:"history"`
	ActiveConns int           `json:"activeConns"`
}

// ConnectionRecord summarizes an active or recently closed routed connection.
type ConnectionRecord struct {
	ID          string    `json:"id"`
	Network     string    `json:"network"`
	Protocol    string    `json:"protocol"`
	Inbound     string    `json:"inbound"`
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	Domain      string    `json:"domain,omitempty"`
	IP          string    `json:"ip,omitempty"`
	Port        uint16    `json:"port"`
	App         string    `json:"app,omitempty"`
	ProcessPath string    `json:"processPath,omitempty"`
	Rule        string    `json:"rule"`
	Chains      []string  `json:"chains"`
	Outbound    string    `json:"outbound"`
	Upload      int64     `json:"upload"`
	Download    int64     `json:"download"`
	StartedAt   time.Time `json:"startedAt"`
	ClosedAt    time.Time `json:"closedAt,omitempty"`
	Active      bool      `json:"active"`
}

// ConnectionsView groups currently active connections and up to 200 recently
// closed connections (ordered newest first).
type ConnectionsView struct {
	Active []ConnectionRecord `json:"active"`
	Closed []ConnectionRecord `json:"closed"`
}

type persistedDailyTraffic struct {
	Date     string `json:"date"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
}

type activeConnHandle struct {
	base   ConnectionRecord
	up     *atomic.Int64
	down   *atomic.Int64
	closer io.Closer
	once   sync.Once
}

func (h *activeConnHandle) snapshot(active bool, closedAt time.Time) ConnectionRecord {
	rec := h.base
	rec.Chains = append([]string(nil), h.base.Chains...)
	rec.Upload = h.up.Load()
	rec.Download = h.down.Load()
	rec.Active = active
	rec.ClosedAt = closedAt
	return rec
}

// Tracker aggregates real-time connection telemetry, 5-minute (300s) speed samples, session
// totals, and daily persisted traffic across sing-box instance rebuilds.
type Tracker struct {
	trafficPath string
	nowFn       func() time.Time

	seq         atomic.Uint64
	sessionUp   atomic.Int64
	sessionDown atomic.Int64

	mu            sync.Mutex
	active        map[string]*activeConnHandle
	closedRing    []ConnectionRecord
	speedRing     []SpeedSample
	curUpBps      int64
	curDownBps    int64
	lastSampleAt  time.Time
	lastSampleUp  int64
	lastSampleDn  int64
	todayDate     string
	todayUp       int64
	todayDown     int64
	dirtyDaily    bool
	lastPersistAt time.Time

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// NewTracker constructs a telemetry Tracker and starts its 1Hz speed sampler.
// If dataDir is non-empty, daily upload/download totals are loaded from and
// persisted to <dataDir>/traffic.json.
func NewTracker(dataDir string) *Tracker {
	var trafficPath string
	if strings.TrimSpace(dataDir) != "" {
		trafficPath = filepath.Join(strings.TrimSpace(dataDir), TrafficFileName)
	}
	now := time.Now()
	today := now.Format("2006-01-02")

	t := &Tracker{
		trafficPath:  trafficPath,
		nowFn:        time.Now,
		active:       make(map[string]*activeConnHandle),
		closedRing:   make([]ConnectionRecord, 0, MaxClosedConnections),
		speedRing:    make([]SpeedSample, 0, SpeedRingCapacity),
		lastSampleAt: now,
		todayDate:    today,
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}
	t.loadDailyFromDisk(today)

	go t.sampleLoop()
	return t
}

// Close stops the 1Hz sampler goroutine and flushes daily traffic to disk.
func (t *Tracker) Close() error {
	var flushErr error
	t.stopOnce.Do(func() {
		close(t.stopCh)
		<-t.doneCh
		t.mu.Lock()
		flushErr = t.persistDailyLocked()
		t.mu.Unlock()
	})
	return flushErr
}

// BindInstance returns a per-Box adapter.ConnectionTracker bound to outboundMgr.
func (t *Tracker) BindInstance(outboundMgr adapter.OutboundManager) adapter.ConnectionTracker {
	return &instanceConnectionTracker{
		parent:      t,
		outboundMgr: outboundMgr,
	}
}

func (t *Tracker) addUploaded(n int64) {
	if n <= 0 {
		return
	}
	t.sessionUp.Add(n)
	now := t.nowFn()
	today := now.Format("2006-01-02")
	t.mu.Lock()
	if t.todayDate != today {
		t.todayDate = today
		t.todayUp = 0
		t.todayDown = 0
	}
	t.todayUp += n
	t.dirtyDaily = true
	t.mu.Unlock()
}

func (t *Tracker) addDownloaded(n int64) {
	if n <= 0 {
		return
	}
	t.sessionDown.Add(n)
	now := t.nowFn()
	today := now.Format("2006-01-02")
	t.mu.Lock()
	if t.todayDate != today {
		t.todayDate = today
		t.todayUp = 0
		t.todayDown = 0
	}
	t.todayDown += n
	t.dirtyDaily = true
	t.mu.Unlock()
}

func (t *Tracker) sampleLoop() {
	defer close(t.doneCh)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-t.stopCh:
			return
		case <-ticker.C:
			t.sampleTick()
		}
	}
}

func (t *Tracker) sampleTick() {
	now := t.nowFn()
	totalUp := t.sessionUp.Load()
	totalDn := t.sessionDown.Load()
	today := now.Format("2006-01-02")

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.todayDate != today {
		t.todayDate = today
		t.todayUp = 0
		t.todayDown = 0
		t.dirtyDaily = true
	}

	elapsed := now.Sub(t.lastSampleAt).Seconds()
	var upBps, dnBps int64
	if elapsed > 0.05 {
		dUp := totalUp - t.lastSampleUp
		dDn := totalDn - t.lastSampleDn
		if dUp > 0 {
			upBps = int64(float64(dUp) / elapsed)
		}
		if dDn > 0 {
			dnBps = int64(float64(dDn) / elapsed)
		}
	}
	t.lastSampleAt = now
	t.lastSampleUp = totalUp
	t.lastSampleDn = totalDn
	t.curUpBps = upBps
	t.curDownBps = dnBps

	sample := SpeedSample{
		Timestamp: now.Unix(),
		UpBps:     upBps,
		DownBps:   dnBps,
	}
	if len(t.speedRing) >= SpeedRingCapacity {
		copy(t.speedRing, t.speedRing[1:])
		t.speedRing[SpeedRingCapacity-1] = sample
	} else {
		t.speedRing = append(t.speedRing, sample)
	}

	if t.dirtyDaily && (t.lastPersistAt.IsZero() || now.Sub(t.lastPersistAt) >= 5*time.Second) {
		_ = t.persistDailyLocked()
	}
}

// Snapshot returns current real-time rates, 60s history, session totals, and daily totals.
func (t *Tracker) Snapshot() TrafficSnapshot {
	now := t.nowFn()
	today := now.Format("2006-01-02")

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.todayDate != today {
		t.todayDate = today
		t.todayUp = 0
		t.todayDown = 0
		t.dirtyDaily = true
	}

	hist := make([]SpeedSample, len(t.speedRing))
	copy(hist, t.speedRing)

	return TrafficSnapshot{
		UpBps:       t.curUpBps,
		DownBps:     t.curDownBps,
		SessionUp:   t.sessionUp.Load(),
		SessionDown: t.sessionDown.Load(),
		TodayDate:   t.todayDate,
		TodayUp:     t.todayUp,
		TodayDown:   t.todayDown,
		History:     hist,
		ActiveConns: len(t.active),
	}
}

// Connections returns snapshots of all active connections and up to 200 recently
// closed connections (both sorted newest first).
func (t *Tracker) Connections() ConnectionsView {
	t.mu.Lock()
	activeList := make([]ConnectionRecord, 0, len(t.active))
	for _, h := range t.active {
		activeList = append(activeList, h.snapshot(true, time.Time{}))
	}
	closedList := make([]ConnectionRecord, len(t.closedRing))
	for i := range t.closedRing {
		// Reverse order so index 0 is the most recently closed connection.
		closedList[i] = t.closedRing[len(t.closedRing)-1-i]
	}
	t.mu.Unlock()

	sort.Slice(activeList, func(i, j int) bool {
		if activeList[i].StartedAt.Equal(activeList[j].StartedAt) {
			return activeList[i].ID > activeList[j].ID
		}
		return activeList[i].StartedAt.After(activeList[j].StartedAt)
	})

	return ConnectionsView{
		Active: activeList,
		Closed: closedList,
	}
}

// CloseConnection terminates an active connection by ID.
func (t *Tracker) CloseConnection(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	t.mu.Lock()
	h, ok := t.active[id]
	t.mu.Unlock()
	if !ok {
		return false
	}
	_ = h.closer.Close()
	t.leave(h)
	return true
}

// CloseAllConnections terminates all currently active connections and returns the count closed.
func (t *Tracker) CloseAllConnections() int {
	t.mu.Lock()
	handles := make([]*activeConnHandle, 0, len(t.active))
	for _, h := range t.active {
		handles = append(handles, h)
	}
	t.mu.Unlock()

	for _, h := range handles {
		_ = h.closer.Close()
		t.leave(h)
	}
	return len(handles)
}

func (t *Tracker) join(h *activeConnHandle) {
	t.mu.Lock()
	t.active[h.base.ID] = h
	t.mu.Unlock()
}

func (t *Tracker) leave(h *activeConnHandle) {
	h.once.Do(func() {
		closedAt := t.nowFn()
		t.mu.Lock()
		defer t.mu.Unlock()

		if _, loaded := t.active[h.base.ID]; !loaded {
			return
		}
		delete(t.active, h.base.ID)
		rec := h.snapshot(false, closedAt)
		if len(t.closedRing) >= MaxClosedConnections {
			copy(t.closedRing, t.closedRing[1:])
			t.closedRing[MaxClosedConnections-1] = rec
		} else {
			t.closedRing = append(t.closedRing, rec)
		}
	})
}

func (t *Tracker) loadDailyFromDisk(today string) {
	if t.trafficPath == "" {
		return
	}
	raw, err := os.ReadFile(t.trafficPath)
	if err != nil {
		return
	}
	var saved persistedDailyTraffic
	if err := json.Unmarshal(raw, &saved); err != nil {
		return
	}
	if saved.Date == today {
		if saved.Upload > 0 {
			t.todayUp = saved.Upload
		}
		if saved.Download > 0 {
			t.todayDown = saved.Download
		}
	}
}

func (t *Tracker) persistDailyLocked() error {
	if t.trafficPath == "" || !t.dirtyDaily {
		return nil
	}
	payload := persistedDailyTraffic{
		Date:     t.todayDate,
		Upload:   t.todayUp,
		Download: t.todayDown,
	}
	body, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')

	dir := filepath.Dir(t.trafficPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".traffic-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, t.trafficPath); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	cleanup = false
	t.dirtyDaily = false
	t.lastPersistAt = t.nowFn()
	return nil
}

type instanceConnectionTracker struct {
	parent      *Tracker
	outboundMgr adapter.OutboundManager
}

func (it *instanceConnectionTracker) RoutedConnection(
	_ context.Context,
	conn net.Conn,
	metadata adapter.InboundContext,
	matchedRule adapter.Rule,
	matchOutbound adapter.Outbound,
) net.Conn {
	chains, leaf, leafType := resolveRuntimeChain(it.outboundMgr, matchOutbound)
	if leafType == C.TypeDNS {
		return conn
	}
	rec := it.buildBaseRecord("tcp", metadata, matchedRule, chains, leaf)
	up := new(atomic.Int64)
	down := new(atomic.Int64)

	counted := bufio.NewCounterConn(conn, []N.CountFunc{func(n int64) {
		up.Add(n)
		it.parent.addUploaded(n)
	}}, []N.CountFunc{func(n int64) {
		down.Add(n)
		it.parent.addDownloaded(n)
	}})

	handle := &activeConnHandle{
		base: rec,
		up:   up,
		down: down,
	}
	wrapped := &trackedTCPConn{
		ExtendedConn: counted,
		parent:       it.parent,
		handle:       handle,
	}
	handle.closer = wrapped
	it.parent.join(handle)
	return wrapped
}

func (it *instanceConnectionTracker) RoutedPacketConnection(
	_ context.Context,
	conn N.PacketConn,
	metadata adapter.InboundContext,
	matchedRule adapter.Rule,
	matchOutbound adapter.Outbound,
) N.PacketConn {
	chains, leaf, leafType := resolveRuntimeChain(it.outboundMgr, matchOutbound)
	if leafType == C.TypeDNS {
		return conn
	}
	rec := it.buildBaseRecord("udp", metadata, matchedRule, chains, leaf)
	up := new(atomic.Int64)
	down := new(atomic.Int64)

	counted := bufio.NewCounterPacketConn(conn, []N.CountFunc{func(n int64) {
		up.Add(n)
		it.parent.addUploaded(n)
	}}, []N.CountFunc{func(n int64) {
		down.Add(n)
		it.parent.addDownloaded(n)
	}})

	handle := &activeConnHandle{
		base: rec,
		up:   up,
		down: down,
	}
	wrapped := &trackedUDPConn{
		PacketConn: counted,
		parent:     it.parent,
		handle:     handle,
	}
	handle.closer = wrapped
	it.parent.join(handle)
	return wrapped
}

// RoutedFlow tracks sing-tun flow-based forwarding (for example auto-redirect
// flows) with the same active-connection records, live byte counters, and
// close semantics as routed TCP/UDP connections.
func (it *instanceConnectionTracker) RoutedFlow(
	_ context.Context,
	metadata adapter.InboundContext,
	matchedRule adapter.Rule,
	matchOutbound adapter.Outbound,
) tun.FlowTracker {
	chains, leaf, leafType := resolveRuntimeChain(it.outboundMgr, matchOutbound)
	if leafType == C.TypeDNS {
		return nil
	}
	network := strings.TrimSpace(metadata.Network)
	if network == "" {
		network = N.NetworkTCP
	}
	rec := it.buildBaseRecord(network, metadata, matchedRule, chains, leaf)
	up := new(atomic.Int64)
	down := new(atomic.Int64)
	closer := &flowHandleCloser{}
	handle := &activeConnHandle{
		base:   rec,
		up:     up,
		down:   down,
		closer: closer,
	}
	it.parent.join(handle)
	return &flowConnectionTracker{
		parent: it.parent,
		handle: handle,
		closer: closer,
	}
}

type flowHandleCloser struct {
	mu     sync.Mutex
	handle tun.FlowHandle
	closed bool
}

func (c *flowHandleCloser) attach(handle tun.FlowHandle) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		handle.CloseFlow()
		return
	}
	c.handle = handle
	c.mu.Unlock()
}

func (c *flowHandleCloser) Close() error {
	c.mu.Lock()
	c.closed = true
	handle := c.handle
	c.handle = nil
	c.mu.Unlock()
	if handle != nil {
		handle.CloseFlow()
	}
	return nil
}

type flowConnectionTracker struct {
	parent *Tracker
	handle *activeConnHandle
	closer *flowHandleCloser
}

func (f *flowConnectionTracker) AttachFlow(handle tun.FlowHandle) {
	f.closer.attach(handle)
}

func (f *flowConnectionTracker) CountForward(n int) {
	if n <= 0 {
		return
	}
	f.handle.up.Add(int64(n))
	f.parent.addUploaded(int64(n))
}

func (f *flowConnectionTracker) CountReverse(n int) {
	if n <= 0 {
		return
	}
	f.handle.down.Add(int64(n))
	f.parent.addDownloaded(int64(n))
}

func (f *flowConnectionTracker) FlowEstablished() {}

func (f *flowConnectionTracker) CloseFlow(_ tun.FlowCloseReason) {
	f.parent.leave(f.handle)
}

func (it *instanceConnectionTracker) buildBaseRecord(
	network string,
	metadata adapter.InboundContext,
	matchedRule adapter.Rule,
	chains []string,
	leaf string,
) ConnectionRecord {
	id := fmt.Sprintf("c-%d", it.parent.seq.Add(1))
	proto := strings.TrimSpace(metadata.Protocol)
	if proto == "" {
		proto = network
	}
	inbound := metadata.Inbound
	if inbound == "" {
		inbound = metadata.InboundType
	} else if metadata.InboundType != "" {
		inbound = metadata.InboundType + "/" + metadata.Inbound
	}

	domain := strings.TrimSpace(metadata.Domain)
	if domain == "" {
		domain = strings.TrimSpace(metadata.Destination.Fqdn)
	}
	var ipStr string
	if metadata.Destination.Addr.IsValid() {
		ipStr = metadata.Destination.Addr.Unmap().String()
	}
	dest := metadata.Destination.String()
	if domain != "" && metadata.Destination.Port > 0 {
		dest = fmt.Sprintf("%s:%d", domain, metadata.Destination.Port)
	}

	var app, procPath string
	if metadata.ProcessInfo != nil {
		if metadata.ProcessInfo.ProcessPath != "" {
			procPath = metadata.ProcessInfo.ProcessPath
			app = filepath.Base(procPath)
		}
		for _, packageName := range metadata.ProcessInfo.AndroidPackageNames {
			packageName = strings.TrimSpace(packageName)
			if packageName == "" {
				continue
			}
			if app == "" {
				app = packageName
			}
			if procPath == "" {
				procPath = packageName
			}
			break
		}
	}

	ruleStr := "final"
	if matchedRule != nil {
		desc := strings.TrimSpace(matchedRule.String())
		if matchedRule.Action() != nil {
			if desc != "" {
				ruleStr = desc + " => " + matchedRule.Action().String()
			} else {
				ruleStr = matchedRule.Action().String()
			}
		} else if desc != "" {
			ruleStr = desc
		}
	}

	return ConnectionRecord{
		ID:          id,
		Network:     network,
		Protocol:    proto,
		Inbound:     inbound,
		Source:      metadata.Source.String(),
		Destination: dest,
		Domain:      domain,
		IP:          ipStr,
		Port:        metadata.Destination.Port,
		App:         app,
		ProcessPath: procPath,
		Rule:        ruleStr,
		Chains:      chains,
		Outbound:    leaf,
		StartedAt:   it.parent.nowFn(),
		Active:      true,
	}
}

func resolveRuntimeChain(outboundMgr adapter.OutboundManager, matchOutbound adapter.Outbound) (chains []string, leaf string, leafType string) {
	var next string
	if matchOutbound != nil {
		next = matchOutbound.Tag()
		leaf = next
		leafType = matchOutbound.Type()
	} else if outboundMgr != nil && outboundMgr.Default() != nil {
		next = outboundMgr.Default().Tag()
		leaf = next
		leafType = outboundMgr.Default().Type()
	}
	if outboundMgr == nil || next == "" {
		if next != "" {
			return []string{next}, next, leafType
		}
		return []string{"direct"}, "direct", C.TypeDirect
	}

	seen := make(map[string]struct{})
	for step := 0; step < 16 && next != ""; step++ {
		if _, dup := seen[next]; dup {
			break
		}
		seen[next] = struct{}{}
		detour, loaded := outboundMgr.Outbound(next)
		if !loaded {
			if len(chains) == 0 {
				chains = append(chains, next)
				leaf = next
			}
			break
		}
		chains = append(chains, next)
		leaf = detour.Tag()
		leafType = detour.Type()
		grp, isGroup := detour.(adapter.OutboundGroup)
		if !isGroup {
			break
		}
		next = selectedGroupTag(grp)
		if next == "" {
			for _, candidate := range grp.All() {
				if candidate != "" {
					next = candidate
					break
				}
			}
		}
	}
	return chains, leaf, leafType
}

// selectedGroupTag returns the current member chosen for new flows. URLTest
// groups may select independently for TCP and UDP; Selector groups ignore the
// network argument.
func selectedGroupTag(grp adapter.OutboundGroup) string {
	if grp == nil {
		return ""
	}
	for _, network := range []string{N.NetworkTCP, N.NetworkUDP} {
		if selected := grp.Selected(network); selected != nil {
			if tag := strings.TrimSpace(selected.Tag()); tag != "" {
				return tag
			}
		}
	}
	return ""
}

type trackedTCPConn struct {
	N.ExtendedConn
	parent *Tracker
	handle *activeConnHandle
}

func (c *trackedTCPConn) Close() error {
	c.parent.leave(c.handle)
	return c.ExtendedConn.Close()
}

func (c *trackedTCPConn) Upstream() any {
	return c.ExtendedConn
}

func (c *trackedTCPConn) ReaderReplaceable() bool {
	return true
}

func (c *trackedTCPConn) WriterReplaceable() bool {
	return true
}

type trackedUDPConn struct {
	N.PacketConn
	parent *Tracker
	handle *activeConnHandle
}

func (c *trackedUDPConn) Close() error {
	c.parent.leave(c.handle)
	return c.PacketConn.Close()
}

func (c *trackedUDPConn) Upstream() any {
	return c.PacketConn
}

func (c *trackedUDPConn) ReaderReplaceable() bool {
	return true
}

func (c *trackedUDPConn) WriterReplaceable() bool {
	return true
}
