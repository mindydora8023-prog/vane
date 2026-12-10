package monitor

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// ConnHistoryCap bounds how many recent connection records (active + closed/short-lived)
// are retained in memory.
const ConnHistoryCap = 500

// ConnRecord is one tracked connection in the rolling history ring.
type ConnRecord struct {
	ID          string   `json:"id"`
	Upload      int64    `json:"upload"`
	Download    int64    `json:"download"`
	Started     int64    `json:"started"`
	ClosedAt    int64    `json:"closedAt,omitempty"`
	DurationMs  int64    `json:"durationMs"`
	Active      bool     `json:"active"`
	Chains      []string `json:"chains"`
	Rule        string   `json:"rule"`
	RulePayload string   `json:"rulePayload"`
	Network     string   `json:"network"`
	Host        string   `json:"host"`
	DestIP      string   `json:"destIp,omitempty"`
	DestPort    string   `json:"destPort,omitempty"`
	Process     string   `json:"process,omitempty"`
	RouteGroup  string   `json:"routeGroup,omitempty"`
	SourceIP    string   `json:"sourceIp,omitempty"`
	Error       string   `json:"error,omitempty"`
	// Source is "live" when observed via /connections or "log" when captured from stream logs.
	Source string `json:"source"`
}

type connHistory struct {
	mu      sync.Mutex
	seq     int64
	records []ConnRecord // chronological oldest..newest, capped at ConnHistoryCap
}

// RouteGroupFromChains extracts the Vane route group ID from a mihomo outbound chain.
func RouteGroupFromChains(chains []string) string {
	for _, c := range chains {
		if strings.HasPrefix(c, "vane-probe-") {
			return ""
		}
		if strings.HasPrefix(c, "vane-") &&
			!strings.HasSuffix(c, "-auto") &&
			!strings.HasSuffix(c, "-fallback") {
			return strings.TrimPrefix(c, "vane-")
		}
	}
	for _, c := range chains {
		if strings.HasPrefix(c, "vane-probe-") {
			return ""
		}
		if strings.HasPrefix(c, "vane-") {
			id := strings.TrimPrefix(c, "vane-")
			id = strings.TrimSuffix(id, "-auto")
			id = strings.TrimSuffix(id, "-fallback")
			return id
		}
	}
	return ""
}

func isProbeChain(chains []string) bool {
	for _, c := range chains {
		if strings.HasPrefix(c, "vane-probe") {
			return true
		}
	}
	return false
}

func targetKey(rec ConnRecord) string {
	target := strings.ToLower(strings.TrimSpace(rec.Host))
	if target == "" {
		target = strings.TrimSpace(rec.DestIP)
	}
	return strings.ToLower(rec.Network) + "|" + target + "|" + rec.DestPort
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func cloneRecord(r ConnRecord) ConnRecord {
	if r.Chains == nil {
		r.Chains = []string{}
	} else {
		r.Chains = append([]string(nil), r.Chains...)
	}
	return r
}

func (h *connHistory) trimLocked() {
	if len(h.records) <= ConnHistoryCap {
		return
	}
	// Prefer dropping closed records oldest-first so long-lived active connections stay intact.
	excess := len(h.records) - ConnHistoryCap
	kept := make([]ConnRecord, 0, ConnHistoryCap)
	for _, rec := range h.records {
		if excess > 0 && !rec.Active {
			excess--
			continue
		}
		kept = append(kept, rec)
	}
	if len(kept) > ConnHistoryCap {
		kept = kept[len(kept)-ConnHistoryCap:]
	}
	h.records = kept
}

// SyncLiveConnections reconciles the engine's live /connections snapshot against the
// retained history, marking disappeared connections closed with their measured duration
// and deduplicating any recent log-captured short connections for the same target.
func (m *Monitor) SyncLiveConnections(now time.Time, live []ConnRecord) {
	nowMs := now.UnixMilli()
	liveByID := make(map[string]ConnRecord, len(live))
	for _, item := range live {
		if item.ID == "" || isProbeChain(item.Chains) {
			continue
		}
		rec := cloneRecord(item)
		rec.Active = true
		rec.Source = "live"
		if rec.RouteGroup == "" {
			rec.RouteGroup = RouteGroupFromChains(rec.Chains)
		}
		if rec.Started > 0 && nowMs >= rec.Started {
			rec.DurationMs = nowMs - rec.Started
		}
		liveByID[rec.ID] = rec
	}

	m.history.mu.Lock()
	defer m.history.mu.Unlock()

	seenLive := make(map[string]bool, len(liveByID))

	// 1. Update existing records in place.
	for i := range m.history.records {
		rec := &m.history.records[i]
		if cur, ok := liveByID[rec.ID]; ok {
			seenLive[rec.ID] = true
			if cur.Error == "" && rec.Error != "" {
				cur.Error = rec.Error
			}
			*rec = cur
			continue
		}
		if rec.Active {
			rec.Active = false
			rec.ClosedAt = nowMs
			if rec.Started > 0 && nowMs >= rec.Started {
				rec.DurationMs = nowMs - rec.Started
			}
		}
	}

	// 2. Append newly observed live connections, absorbing matching recent log-only entries.
	for _, item := range live {
		if item.ID == "" || seenLive[item.ID] || isProbeChain(item.Chains) {
			continue
		}
		rec := liveByID[item.ID]
		key := targetKey(rec)
		mergedIdx := -1
		for i := len(m.history.records) - 1; i >= 0; i-- {
			prev := m.history.records[i]
			if prev.Source != "log" {
				continue
			}
			if absInt64(rec.Started-prev.Started) > 3000 && absInt64(nowMs-prev.Started) > 3000 {
				continue
			}
			if targetKey(prev) == key {
				mergedIdx = i
				break
			}
		}
		if mergedIdx >= 0 {
			if rec.Error == "" {
				rec.Error = m.history.records[mergedIdx].Error
			}
			m.history.records[mergedIdx] = rec
		} else {
			m.history.records = append(m.history.records, rec)
		}
	}

	m.history.trimLocked()
}

// RecordLogConnection records a connection or dial failure parsed from mihomo logs,
// capturing sub-second short-lived connections that /connections polling misses.
func (m *Monitor) RecordLogConnection(now time.Time, item ConnRecord) {
	if isProbeChain(item.Chains) {
		return
	}
	nowMs := now.UnixMilli()
	rec := cloneRecord(item)
	if rec.Started == 0 {
		rec.Started = nowMs
	}
	if rec.RouteGroup == "" {
		rec.RouteGroup = RouteGroupFromChains(rec.Chains)
	}
	rec.Source = "log"
	key := targetKey(rec)

	m.history.mu.Lock()
	defer m.history.mu.Unlock()

	// Attach dial errors or duplicate match lines to a matching record within 3 seconds.
	for i := len(m.history.records) - 1; i >= 0; i-- {
		existing := &m.history.records[i]
		if nowMs-existing.Started > 3000 && (!existing.Active && existing.ClosedAt > 0 && nowMs-existing.ClosedAt > 3000) {
			break
		}
		if targetKey(*existing) != key {
			continue
		}
		if rec.Error != "" {
			existing.Error = rec.Error
			if len(rec.Chains) > 0 && len(existing.Chains) == 0 {
				existing.Chains = rec.Chains
				existing.RouteGroup = rec.RouteGroup
			}
			return
		}
		// Match line arrived slightly after a live record was already polled; keep live data.
		if existing.Source == "live" {
			return
		}
	}

	m.history.seq++
	if rec.ID == "" {
		rec.ID = fmt.Sprintf("log-%d-%d", nowMs, m.history.seq)
	}
	rec.Active = false
	if rec.ClosedAt == 0 {
		rec.ClosedAt = nowMs
	}
	m.history.records = append(m.history.records, rec)
	m.history.trimLocked()
}

// ConnHistory returns connection history ordered newest-first.
func (m *Monitor) ConnHistory(limit int) []ConnRecord {
	m.history.mu.Lock()
	defer m.history.mu.Unlock()

	n := len(m.history.records)
	if limit > 0 && limit < n {
		n = limit
	}
	out := make([]ConnRecord, 0, n)
	for i := len(m.history.records) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, cloneRecord(m.history.records[i]))
	}
	return out
}

// ClearConnHistory drops all retained connection history entries.
func (m *Monitor) ClearConnHistory() {
	m.history.mu.Lock()
	defer m.history.mu.Unlock()
	m.history.records = nil
}

// ParseMihomoConnLog parses connection match and dial error lines emitted by mihomo.
func ParseMihomoConnLog(payload string) (ConnRecord, bool) {
	line := strings.TrimSpace(payload)
	if !strings.HasPrefix(line, "[") {
		return ConnRecord{}, false
	}
	closeNet := strings.IndexByte(line, ']')
	if closeNet <= 1 {
		return ConnRecord{}, false
	}
	network := strings.ToLower(strings.TrimSpace(line[1:closeNet]))
	if network != "tcp" && network != "udp" {
		return ConnRecord{}, false
	}
	rest := strings.TrimSpace(line[closeNet+1:])
	arrowIdx := strings.Index(rest, " --> ")
	if arrowIdx <= 0 {
		return ConnRecord{}, false
	}
	srcToken := strings.TrimSpace(rest[:arrowIdx])
	afterArrow := strings.TrimSpace(rest[arrowIdx+5:])
	spIdx := strings.IndexByte(afterArrow, ' ')
	if spIdx <= 0 {
		return ConnRecord{}, false
	}
	dstToken := strings.TrimSpace(afterArrow[:spIdx])
	tail := strings.TrimSpace(afterArrow[spIdx+1:])

	// Mihomo v1.18+ dial failure format puts "dial <chain> (match <rule>) <src>(<proc>)" before "-->",
	// e.g. "[TCP] dial vane-dev (match RuleSet/geosite-google) 127.0.0.1:51779(chrome.exe) --> www.google.com:443 error: ...".
	var prefixChains []string
	var prefixRule, prefixPayload, prefixProcess string
	if strings.HasPrefix(srcToken, "dial ") && strings.HasPrefix(tail, "error: ") {
		body := strings.TrimSpace(strings.TrimPrefix(srcToken, "dial "))
		// Separate trailing source endpoint token (e.g. "127.0.0.1:51779(chrome.exe)" or "127.0.0.1:51779").
		if lastSp := strings.LastIndexByte(body, ' '); lastSp > 0 {
			srcPart := strings.TrimSpace(body[lastSp+1:])
			metaPart := strings.TrimSpace(body[:lastSp])
			if openProc := strings.IndexByte(srcPart, '('); openProc > 0 && strings.HasSuffix(srcPart, ")") {
				prefixProcess = strings.TrimSpace(srcPart[openProc+1 : len(srcPart)-1])
				srcPart = strings.TrimSpace(srcPart[:openProc])
			}
			srcToken = srcPart
			if matchIdx := strings.Index(metaPart, " (match "); matchIdx > 0 && strings.HasSuffix(metaPart, ")") {
				chainPart := strings.TrimSpace(metaPart[:matchIdx])
				ruleRaw := strings.TrimSpace(metaPart[matchIdx+8 : len(metaPart)-1])
				prefixChains = parseChainExpr(chainPart)
				if slash := strings.IndexByte(ruleRaw, '/'); slash > 0 {
					prefixRule = strings.TrimSpace(ruleRaw[:slash])
					prefixPayload = strings.TrimSpace(ruleRaw[slash+1:])
				} else {
					prefixRule, prefixPayload = parseRuleExpr(ruleRaw)
				}
			} else if metaPart != "" {
				prefixChains = parseChainExpr(metaPart)
			}
		}
	}

	srcHost, _ := splitEndpoint(srcToken)
	dstHost, dstPort := splitEndpoint(dstToken)
	if dstHost == "" {
		return ConnRecord{}, false
	}

	rec := ConnRecord{
		Network:     network,
		SourceIP:    srcHost,
		DestPort:    dstPort,
		Process:     prefixProcess,
		Rule:        prefixRule,
		RulePayload: prefixPayload,
		Chains:      []string{},
		Source:      "log",
	}
	if net.ParseIP(dstHost) != nil {
		rec.DestIP = dstHost
	} else {
		rec.Host = dstHost
	}

	switch {
	case strings.HasPrefix(tail, "error: ") && len(prefixChains) > 0:
		rec.Chains = prefixChains
		rec.RouteGroup = RouteGroupFromChains(rec.Chains)
		rec.Error = strings.TrimSpace(strings.TrimPrefix(tail, "error: "))
		return rec, true

	case strings.HasPrefix(tail, "match "):
		body := strings.TrimPrefix(tail, "match ")
		usingIdx := strings.LastIndex(body, " using ")
		if usingIdx < 0 {
			return ConnRecord{}, false
		}
		rulePart := strings.TrimSpace(body[:usingIdx])
		chainPart := strings.TrimSpace(body[usingIdx+7:])
		rec.Rule, rec.RulePayload = parseRuleExpr(rulePart)
		rec.Chains = parseChainExpr(chainPart)
		rec.RouteGroup = RouteGroupFromChains(rec.Chains)
		return rec, true

	case strings.HasPrefix(tail, "doesn't match any rule using "):
		chainPart := strings.TrimSpace(strings.TrimPrefix(tail, "doesn't match any rule using "))
		rec.Rule = "Match"
		rec.Chains = parseChainExpr(chainPart)
		rec.RouteGroup = RouteGroupFromChains(rec.Chains)
		return rec, true

	case strings.HasPrefix(tail, "dial "):
		body := strings.TrimPrefix(tail, "dial ")
		errIdx := strings.Index(body, " error: ")
		if errIdx < 0 {
			return ConnRecord{}, false
		}
		chainPart := strings.TrimSpace(body[:errIdx])
		errMsg := strings.TrimSpace(body[errIdx+8:])
		rec.Chains = parseChainExpr(chainPart)
		rec.RouteGroup = RouteGroupFromChains(rec.Chains)
		rec.Error = errMsg
		return rec, true
	}

	return ConnRecord{}, false
}

func splitEndpoint(raw string) (host, port string) {
	s := strings.TrimSpace(raw)
	// Strip outer brackets if mihomo logs "[127.0.0.1:5000]".
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") && strings.Count(s, ":") == 1 {
		s = s[1 : len(s)-1]
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		return h, p
	}
	return strings.Trim(s, "[]"), ""
}

func parseRuleExpr(raw string) (rule, payload string) {
	open := strings.IndexByte(raw, '(')
	if open > 0 && strings.HasSuffix(raw, ")") {
		return strings.TrimSpace(raw[:open]), strings.TrimSpace(raw[open+1 : len(raw)-1])
	}
	return strings.TrimSpace(raw), ""
}

// parseChainExpr turns "vane-ai[vane-ai-auto[JP-01]]" into ["JP-01", "vane-ai-auto", "vane-ai"].
func parseChainExpr(raw string) []string {
	var parts []string
	cur := strings.TrimSpace(raw)
	for cur != "" {
		open := strings.IndexByte(cur, '[')
		if open < 0 || !strings.HasSuffix(cur, "]") {
			parts = append(parts, cur)
			break
		}
		head := strings.TrimSpace(cur[:open])
		inner := strings.TrimSpace(cur[open+1 : len(cur)-1])
		if head != "" {
			parts = append(parts, head)
		}
		cur = inner
	}
	// Reverse to innermost-first to match mihomo /connections.
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	if len(parts) == 0 {
		return []string{}
	}
	return parts
}
