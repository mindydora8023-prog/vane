package sub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	mDNS "github.com/miekg/dns"
)

const (
	echPEMBlockType     = "ECH CONFIGS"
	defaultECHDoHServer = "https://223.5.5.5/dns-query"
	backupECHDoHServer  = "https://223.6.6.6/dns-query"
	echLookupTimeout    = 3 * time.Second
)

// ECHLookupFunc resolves a domain's DNS HTTPS (type 65) SvcParam "ech" record
// and returns raw ECHConfigList bytes.
type ECHLookupFunc func(ctx context.Context, domain string) ([]byte, error)

var (
	echLookupMu   sync.RWMutex
	echLookupFunc ECHLookupFunc = defaultLookupECHConfigList
)

// SetECHLookupFuncForTest overrides the DNS HTTPS ECH lookup function in tests
// and returns a restore callback.
func SetECHLookupFuncForTest(fn ECHLookupFunc) func() {
	echLookupMu.Lock()
	prev := echLookupFunc
	if fn == nil {
		echLookupFunc = defaultLookupECHConfigList
	} else {
		echLookupFunc = fn
	}
	echLookupMu.Unlock()
	return func() {
		echLookupMu.Lock()
		echLookupFunc = prev
		echLookupMu.Unlock()
	}
}

func currentECHLookupFunc() ECHLookupFunc {
	echLookupMu.RLock()
	fn := echLookupFunc
	echLookupMu.RUnlock()
	return fn
}

type echCacheEntry struct {
	pem string
	err error
}

// echResolver memoizes DNS HTTPS ECH lookups across all nodes within a single
// subscription parse pass so shared domains (e.g. "cloudflare-ech.com") only
// incur at most one lookup.
type echResolver struct {
	mu    sync.Mutex
	cache map[string]echCacheEntry
}

func newECHResolver() *echResolver {
	return &echResolver{
		cache: make(map[string]echCacheEntry),
	}
}

func (r *echResolver) lookupPEM(ctx context.Context, domain string) (string, error) {
	clean := strings.ToLower(strings.Trim(strings.TrimSpace(domain), "."))
	if clean == "" {
		return "", fmt.Errorf("empty ECH query domain")
	}
	if r != nil {
		r.mu.Lock()
		if hit, ok := r.cache[clean]; ok {
			r.mu.Unlock()
			return hit.pem, hit.err
		}
		r.mu.Unlock()
	}

	rawList, err := currentECHLookupFunc()(ctx, clean)
	var pemStr string
	if err == nil {
		if !isValidECHConfigList(rawList) {
			err = fmt.Errorf("invalid ECHConfigList wire payload for %q", clean)
		} else {
			pemStr = encodeECHConfigPEM(rawList)
		}
	}

	if r != nil {
		r.mu.Lock()
		r.cache[clean] = echCacheEntry{pem: pemStr, err: err}
		r.mu.Unlock()
	}
	return pemStr, err
}

// isValidECHConfigList checks the RFC TLS ECHConfigList outer uint16 length
// prefix (total payload length minus 2 bytes, with >= 1 inner byte).
func isValidECHConfigList(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	listLen := int(binary.BigEndian.Uint16(b[0:2]))
	return listLen > 0 && listLen == len(b)-2
}

func encodeECHConfigPEM(configList []byte) string {
	return strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{
		Type:  echPEMBlockType,
		Bytes: configList,
	})))
}

// normalizeECHConfigPEM accepts either an "ECH CONFIGS" PEM string or a Base64
// (standard or URL-safe, padded or unpadded) ECHConfigList and returns the
// canonical PEM block expected by sing-box v1.12.25.
func normalizeECHConfigPEM(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.Contains(s, "-----BEGIN") {
		block, _ := pem.Decode([]byte(s))
		if block == nil || block.Type != echPEMBlockType || len(block.Bytes) == 0 {
			return "", fmt.Errorf("invalid ECH PEM config")
		}
		return encodeECHConfigPEM(block.Bytes), nil
	}
	dec, ok := tryDecodeSubscriptionBase64(s)
	if !ok || !isValidECHConfigList(dec) {
		return "", fmt.Errorf("invalid ECH base64 config")
	}
	return encodeECHConfigPEM(dec), nil
}

// parseURIQueryECH parses a share-URI `?ech=...` value, supporting boolean
// flags, inline Base64/PEM ECHConfigLists, and Xray/Mihomo query domain syntax
// (`cloudflare-ech.com` or `cloudflare-ech.com+https://...`).
func parseURIQueryECH(raw string) (enabled bool, configRaw string, queryServerName string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false, "", ""
	}
	lower := strings.ToLower(s)
	switch lower {
	case "0", "false", "no", "none", "off":
		return false, "", ""
	case "1", "true", "yes", "on":
		return true, "", ""
	}
	if strings.Contains(s, "-----BEGIN") {
		return true, s, ""
	}
	if dec, ok := tryDecodeSubscriptionBase64(s); ok && isValidECHConfigList(dec) {
		return true, s, ""
	}
	domainPart, _, _ := strings.Cut(s, "+")
	domainPart = strings.Trim(strings.TrimSpace(domainPart), ".")
	if isPlausibleDNSName(domainPart) {
		return true, "", domainPart
	}
	return true, s, ""
}

func isPlausibleDNSName(s string) bool {
	if s == "" || !strings.Contains(s, ".") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isAlpha && !isDigit && c != '.' && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func defaultLookupECHConfigList(ctx context.Context, domain string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var msg mDNS.Msg
	msg.SetQuestion(mDNS.Fqdn(domain), mDNS.TypeHTTPS)
	msg.RecursionDesired = true
	wireReq, err := msg.Pack()
	if err != nil {
		return nil, err
	}

	client := &http.Client{
		Transport: &http.Transport{
			Proxy:             nil,
			ForceAttemptHTTP2: true,
		},
		Timeout: echLookupTimeout,
	}
	defer client.CloseIdleConnections()

	var lastErr error
	for _, endpoint := range []string{defaultECHDoHServer, backupECHDoHServer} {
		qCtx, cancel := context.WithTimeout(ctx, echLookupTimeout)
		echBytes, qerr := queryDoHECHRecord(qCtx, client, endpoint, wireReq)
		cancel()
		if qerr == nil && len(echBytes) > 0 {
			return echBytes, nil
		}
		if qerr != nil {
			lastErr = qerr
		}
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("no HTTPS ECH record found for %q", domain)
}

func queryDoHECHRecord(ctx context.Context, client *http.Client, endpoint string, wireReq []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(wireReq))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DoH HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var dnsResp mDNS.Msg
	if err := dnsResp.Unpack(body); err != nil {
		return nil, err
	}
	if dnsResp.Rcode != mDNS.RcodeSuccess {
		return nil, fmt.Errorf("DNS rcode %d", dnsResp.Rcode)
	}
	for _, rr := range dnsResp.Answer {
		httpsRR, ok := rr.(*mDNS.HTTPS)
		if !ok {
			continue
		}
		for _, kv := range httpsRR.Value {
			if kv.Key().String() == "ech" {
				rawB64 := strings.TrimSpace(kv.String())
				if rawB64 == "" {
					continue
				}
				decoded, derr := base64.StdEncoding.DecodeString(rawB64)
				if derr != nil {
					if dec2, ok := tryDecodeSubscriptionBase64(rawB64); ok {
						decoded = dec2
					} else {
						continue
					}
				}
				if isValidECHConfigList(decoded) {
					return decoded, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("HTTPS record without ech SvcParam")
}
