package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/urltest"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/group"
	"github.com/sagernet/sing/service"
)

var (
	// ErrNotRunning indicates no embedded sing-box instance is currently started.
	ErrNotRunning = errors.New("engine: sing-box instance is not running")
	// ErrManagerClosed indicates Manager.Close() has already been invoked.
	ErrManagerClosed = errors.New("engine: manager is closed")
)

var defaultWindowsTUNBackoffs = []time.Duration{
	60 * time.Millisecond,
	80 * time.Millisecond,
	100 * time.Millisecond,
	120 * time.Millisecond,
}

// ManagerOptions configures an embedded sing-box lifecycle Manager.
type ManagerOptions struct {
	DataDir           string
	PlatformInterface adapter.PlatformInterface
	PlatformLogWriter log.PlatformWriter
	TUNRetryBackoffs  []time.Duration
}

// Manager owns the single in-process sing-box instance, mutex-serializing
// Close -> New -> Start rebuilds, immediate Selector state restoration,
// cache.db flushing, and telemetry tracking.
type Manager struct {
	tracker     *Tracker
	history     *urltest.HistoryStorage
	tunBackoffs []time.Duration

	mu                sync.Mutex
	closed            bool
	platformInterface adapter.PlatformInterface
	platformLogWriter log.PlatformWriter

	box       *box.Box
	boxCtx    context.Context
	boxCancel context.CancelFunc
	dnsRouter adapter.DNSRouter
	startedAt time.Time

	latMu      sync.RWMutex
	latencies  map[string]uint16
	dnsQueryMu sync.Mutex
}

// NewManager creates an unstarted embedded sing-box lifecycle Manager.
func NewManager(opts ManagerOptions) *Manager {
	backoffs := opts.TUNRetryBackoffs
	if len(backoffs) == 0 {
		backoffs = append([]time.Duration(nil), defaultWindowsTUNBackoffs...)
	}
	return &Manager{
		tracker:           NewTracker(opts.DataDir),
		history:           urltest.NewHistoryStorage(),
		tunBackoffs:       backoffs,
		platformInterface: opts.PlatformInterface,
		platformLogWriter: opts.PlatformLogWriter,
		latencies:         make(map[string]uint16),
	}
}

// Tracker returns the persistent traffic and connection Tracker.
func (m *Manager) Tracker() *Tracker {
	return m.tracker
}

// SetPlatformInterface updates the optional sing-box platform.Interface (used
// on Android :vpn before starting or rebuilding).
func (m *Manager) SetPlatformInterface(pi adapter.PlatformInterface, lw log.PlatformWriter) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.platformInterface = pi
	m.platformLogWriter = lw
}

// Running reports whether an embedded sing-box instance is currently active.
func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.box != nil && !m.closed
}

// StartedAt returns the start timestamp of the active sing-box instance (or zero).
func (m *Manager) StartedAt() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.box == nil {
		return time.Time{}
	}
	return m.startedAt
}

// SelectOutbound switches groupTag to targetTag directly in memory via
// *group.Selector.SelectOutbound without restarting sing-box.
func (m *Manager) SelectOutbound(groupTag, targetTag string) error {
	groupTag = strings.TrimSpace(groupTag)
	targetTag = strings.TrimSpace(targetTag)
	if groupTag == "" || targetTag == "" {
		return errors.New("engine: groupTag and targetTag are required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return ErrManagerClosed
	}
	if m.box == nil {
		return ErrNotRunning
	}
	ob, loaded := m.box.Outbound().Outbound(groupTag)
	if !loaded {
		return fmt.Errorf("engine: outbound group %q not found", groupTag)
	}
	sel, isSelector := ob.(*group.Selector)
	if !isSelector {
		return fmt.Errorf("engine: outbound %q (type %s) is not a manual selector", groupTag, ob.Type())
	}
	if !sel.SelectOutbound(targetTag) {
		return fmt.Errorf("engine: target %q is not a member of selector %q", targetTag, groupTag)
	}
	return nil
}

// GroupStates returns a map of groupTag -> currently active member tag for all
// running Selector and URLTest groups.
func (m *Manager) GroupStates() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make(map[string]string)
	if m.box == nil {
		return out
	}
	for _, ob := range m.box.Outbound().Outbounds() {
		if grp, ok := ob.(adapter.OutboundGroup); ok {
			if selected := selectedGroupTag(grp); selected != "" {
				out[ob.Tag()] = selected
			}
		}
	}
	return out
}

// Latencies returns a copy of all cached node latency measurements in milliseconds.
func (m *Manager) Latencies() map[string]uint16 {
	m.latMu.RLock()
	defer m.latMu.RUnlock()

	out := make(map[string]uint16, len(m.latencies))
	for k, v := range m.latencies {
		out[k] = v
	}
	return out
}

// Rebuild atomically tears down any existing sing-box instance under a mutex,
// constructs and starts a new instance from opts (with up to 4 Wintun handle
// release backoff retries of 60ms..120ms when isWindowsTUN is true), attaches
// the connection Tracker, and immediately restores all Selector selections.
func (m *Manager) Rebuild(
	ctx context.Context,
	opts option.Options,
	selections map[string]string,
	isWindowsTUN bool,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return ErrManagerClosed
	}
	_ = m.stopLocked()
	return m.startNewLocked(ctx, opts, selections, isWindowsTUN)
}

// FlushCacheDB stops the active sing-box instance under the lifecycle mutex,
// deletes cacheDBPath (and any companion lock/journal files) after bbolt closes
// its file handle, and starts a fresh instance restoring all Selector selections.
func (m *Manager) FlushCacheDB(
	ctx context.Context,
	cacheDBPath string,
	opts option.Options,
	selections map[string]string,
	isWindowsTUN bool,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return ErrManagerClosed
	}
	_ = m.stopLocked()

	if trimmed := strings.TrimSpace(cacheDBPath); trimmed != "" {
		if err := removeCacheDBFiles(trimmed); err != nil {
			return fmt.Errorf("engine: remove cache.db: %w", err)
		}
	}
	return m.startNewLocked(ctx, opts, selections, isWindowsTUN)
}

// Stop shuts down the currently running sing-box instance while keeping the
// Manager and Tracker reusable for subsequent Rebuild calls.
func (m *Manager) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopLocked()
}

// ResetNetwork notifies the active sing-box Router, DNSRouter, and NetworkManager
// that underlying host/mobile network interfaces changed.
func (m *Manager) ResetNetwork() {
	m.mu.Lock()
	inst := m.box
	dnsR := m.dnsRouter
	m.mu.Unlock()

	if dnsR != nil {
		dnsR.ResetNetwork()
	}
	if inst != nil {
		inst.Router().ResetNetwork()
		inst.Network().ResetNetwork(context.Background())
	}
}

// Close shuts down the running sing-box instance, stops the 1Hz Tracker sampler,
// flushes persisted daily traffic, and marks the Manager permanently closed.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	stopErr := m.stopLocked()
	m.mu.Unlock()

	_ = m.history.Close()
	trackErr := m.tracker.Close()
	return errors.Join(stopErr, trackErr)
}

func (m *Manager) stopLocked() error {
	if m.box == nil {
		return nil
	}
	m.tracker.CloseAllConnections()
	inst := m.box
	cancel := m.boxCancel
	m.box = nil
	m.boxCtx = nil
	m.boxCancel = nil
	m.dnsRouter = nil
	m.startedAt = time.Time{}

	err := inst.Close()
	if cancel != nil {
		cancel()
	}
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}

func (m *Manager) startNewLocked(
	ctx context.Context,
	opts option.Options,
	selections map[string]string,
	isWindowsTUN bool,
) error {
	maxRetries := 0
	if isWindowsTUN {
		maxRetries = len(m.tunBackoffs)
	}

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			wait := m.tunBackoffs[attempt-1]
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}

		// Build a fresh isolated service.Registry per Box instance so MustRegister
		// inside box.New never collides with previous instances.
		instBaseCtx, cancel := context.WithCancel(context.Background())
		instCtx := include.Context(instBaseCtx)
		instCtx = service.ContextWithPtr(instCtx, m.history)
		if m.platformInterface != nil {
			service.MustRegister[adapter.PlatformInterface](instCtx, m.platformInterface)
		}

		inst, err := box.New(box.Options{
			Context:           instCtx,
			Options:           opts,
			PlatformLogWriter: m.platformLogWriter,
		})
		if err != nil {
			cancel()
			lastErr = err
			continue
		}

		inst.Router().AppendTracker(m.tracker.BindInstance(inst.Outbound()))

		if err := inst.Start(); err != nil {
			// box.Start() invokes inst.Close() internally on failure; cancel context too.
			cancel()
			lastErr = err
			continue
		}

		// Immediately restore all Selector selections from local.json / plan defaults.
		for gTag, targetTag := range selections {
			if gTag == "" || targetTag == "" {
				continue
			}
			if ob, loaded := inst.Outbound().Outbound(gTag); loaded {
				if sel, ok := ob.(*group.Selector); ok {
					sel.SelectOutbound(targetTag)
				}
			}
		}

		m.box = inst
		m.boxCtx = instCtx
		m.boxCancel = cancel
		m.dnsRouter = service.FromContext[adapter.DNSRouter](instCtx)
		m.startedAt = time.Now()
		return nil
	}

	return fmt.Errorf("engine: start sing-box failed: %w", lastErr)
}

func removeCacheDBFiles(cacheDBPath string) error {
	candidates := []string{
		cacheDBPath,
		cacheDBPath + ".lock",
		cacheDBPath + "-wal",
		cacheDBPath + "-shm",
	}
	var lastErr error
	for _, p := range candidates {
		for retry := 0; retry < 4; retry++ {
			err := os.Remove(p)
			if err == nil || errors.Is(err, os.ErrNotExist) {
				lastErr = nil
				break
			}
			lastErr = err
			time.Sleep(20 * time.Millisecond)
		}
		if lastErr != nil {
			return lastErr
		}
	}
	return nil
}
