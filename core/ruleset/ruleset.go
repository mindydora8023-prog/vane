package ruleset

// A rule set is a list of rules someone else maintains, which Vane fetches,
// sanitises and hands to mihomo as a local file provider.
//
// Why Vane fetches rather than mihomo: mihomo can download a rule provider
// itself, but then Vane cannot say how many rules a set holds before it is
// used, cannot drop the lines the core will refuse, and cannot keep the last
// good copy when an update fails. Fetching here means the list the engine reads
// is one Vane has already checked.
//
// The format Vane writes is a mihomo rule provider payload: a YAML document
// with a `payload:` list of `TYPE,value` lines. That is what the core reads
// without a conversion step.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// MaxDownloadBytes caps a rule set download.
const MaxDownloadBytes = 20 << 20

// userAgent matches what subscription servers expect.
const userAgent = "clash.meta"

// allowedTypes are the rule types a rule-list line may use. A list with a
// MATCH line, a RULE-SET line or a SUB-RULE line cannot be a plain list: those
// change routing order or point at another list, and accepting them would let a
// remote file decide more than its own domain matches.
var allowedTypes = map[string]bool{
	"DOMAIN":         true,
	"DOMAIN-SUFFIX":  true,
	"DOMAIN-KEYWORD": true,
	"DOMAIN-REGEX":   true,
	"IP-CIDR":        true,
	"IP-CIDR6":       true,
	"IP-SUFFIX":      true,
	"GEOIP":          true,
	"GEOSITE":        true,
	"PROCESS-NAME":   true,
	"DST-PORT":       true,
	"SRC-PORT":       true,
	"NETWORK":        true,
}

// Payload is what Vane writes for mihomo: a rule-provider document.
type Payload struct {
	Payload []string `yaml:"payload"`
}

// Parse reads a rule list in either shape Vane accepts and returns the usable
// lines plus how many were dropped.
//
// Accepted:
//   - YAML with a `payload:` list (what mihomo's own rule providers use)
//   - plain text, one rule per line, `#` comments allowed
//
// Dropped: blank lines, comments, lines whose type Vane does not compile, and
// lines that carry a target (a list's target is the group it belongs to, so a
// target in the text would be a second, invisible route).
func Parse(body []byte) (lines []string, skipped int, err error) {
	// A payload document first: it is unambiguous.
	var doc Payload
	if yamlErr := yaml.Unmarshal(body, &doc); yamlErr == nil && len(doc.Payload) > 0 {
		return sanitize(doc.Payload)
	}

	// Otherwise plain text.
	var raw []string
	for _, line := range strings.Split(string(body), "\n") {
		raw = append(raw, line)
	}
	if len(raw) == 0 {
		return nil, 0, errors.New("ruleset: the list is empty")
	}
	return sanitize(raw)
}

// sanitize keeps the lines Vane can compile and counts the rest.
func sanitize(raw []string) ([]string, int, error) {
	var out []string
	skipped := 0
	for _, line := range raw {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") ||
			strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") {
			continue
		}
		// A YAML list item marker, so a hand-written "- DOMAIN,x" works too.
		line = strings.TrimSpace(strings.TrimPrefix(line, "-"))
		line = strings.Trim(line, `"'`)

		fields := strings.Split(line, ",")
		if len(fields) < 2 {
			skipped++
			continue
		}
		typ := strings.ToUpper(strings.TrimSpace(fields[0]))
		if !allowedTypes[typ] {
			skipped++
			continue
		}
		if len(fields) > 3 {
			// TYPE,value,target,extra: a target is not allowed.
			skipped++
			continue
		}
		if len(fields) == 3 {
			// TYPE,value,target: drop the target, keep the match. The rule
			// belongs to the group the set is in.
			line = typ + "," + strings.TrimSpace(fields[1])
		} else {
			line = typ + "," + strings.TrimSpace(fields[1])
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil, skipped, errors.New("ruleset: the list holds no rule Vane can use")
	}
	return out, skipped, nil
}

// Encode writes the payload in the form mihomo reads.
func Encode(lines []string) ([]byte, error) {
	return yaml.Marshal(Payload{Payload: lines})
}

// Fetch downloads a rule set with a deadline and a size cap.
func Fetch(rawURL string) ([]byte, error) {
	return FetchContext(context.Background(), rawURL)
}

// FetchContext is Fetch bounded by ctx, so one unreachable list does not hold a sync.
func FetchContext(ctx context.Context, rawURL string) ([]byte, error) {
	return fetchWithClient(ctx, rawURL, &http.Client{Timeout: 30 * time.Second})
}

// FetchWithFallback tries the local mixed proxy first and falls back to a direct
// connection if the proxy cannot reach the host (or is not carrying traffic yet).
func FetchWithFallback(ctx context.Context, rawURL, proxyAddr string) ([]byte, error) {
	if strings.TrimSpace(proxyAddr) == "" {
		return FetchContext(ctx, rawURL)
	}
	proxyURL := &url.URL{Scheme: "http", Host: proxyAddr}
	proxyClient := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		},
	}
	if body, err := fetchWithClient(ctx, rawURL, proxyClient); err == nil {
		return body, nil
	}
	return FetchContext(ctx, rawURL)
}

func fetchWithClient(ctx context.Context, rawURL string, client *http.Client) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("ruleset: bad URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("ruleset: %q is not an http(s) URL", parsed.Scheme)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("ruleset: build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")

	resp, err := client.Do(req)
	if err != nil {
		return nil, redactFetchError("ruleset: download", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ruleset: server answered %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("ruleset: read body: %w", err)
	}
	if len(body) > MaxDownloadBytes {
		return nil, fmt.Errorf("ruleset: the download is larger than %d MB", MaxDownloadBytes>>20)
	}
	return body, nil
}

// Save writes the sanitised payload under dir, replacing any previous copy in one
// step so a failed update never leaves a half-written list behind.
func Save(dir, fileName string, lines []string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("ruleset: create dir: %w", err)
	}
	body, err := Encode(lines)
	if err != nil {
		return fmt.Errorf("ruleset: encode: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "."+fileName+".*")
	if err != nil {
		return fmt.Errorf("ruleset: temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("ruleset: write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("ruleset: sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("ruleset: close: %w", err)
	}
	if err := os.Rename(tmpName, filepath.Join(dir, fileName)); err != nil {
		return fmt.Errorf("ruleset: replace: %w", err)
	}
	return nil
}

// Load reads a saved set back, for counting and for matching locally.
func Load(dir, fileName string) ([]string, error) {
	body, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		return nil, fmt.Errorf("ruleset: read: %w", err)
	}
	var doc Payload
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("ruleset: decode: %w", err)
	}
	return doc.Payload, nil
}

// Matches reports whether a host (domain or literal IP) matches any line of a set,
// for "test an address" to look inside a set the way the engine would.
func Matches(lines []string, host string) (matched bool, by string) {
	rawHost := strings.TrimSpace(host)
	host = strings.ToLower(strings.TrimSuffix(rawHost, "."))
	ip := net.ParseIP(rawHost)
	for _, line := range lines {
		typ, rest, ok := strings.Cut(line, ",")
		if !ok {
			continue
		}
		// Strip optional trailing options like ",no-resolve".
		valRaw, _, _ := strings.Cut(rest, ",")
		valTrim := strings.TrimSpace(valRaw)
		value := strings.ToLower(strings.TrimSuffix(valTrim, "."))
		switch strings.ToUpper(strings.TrimSpace(typ)) {
		case "DOMAIN":
			if ip == nil && host == value {
				return true, line
			}
		case "DOMAIN-SUFFIX":
			if ip == nil && (host == value || strings.HasSuffix(host, "."+value)) {
				return true, line
			}
		case "DOMAIN-KEYWORD":
			if ip == nil && strings.Contains(host, value) {
				return true, line
			}
		case "DOMAIN-REGEX":
			if ip == nil {
				if re, err := regexp.Compile(valTrim); err == nil && re.MatchString(host) {
					return true, line
				}
			}
		case "IP-CIDR":
			if ip != nil && ip.To4() != nil {
				if _, network, err := net.ParseCIDR(valTrim); err == nil && network.Contains(ip) {
					return true, line
				}
			}
		case "IP-CIDR6":
			if ip != nil && ip.To4() == nil {
				if _, network, err := net.ParseCIDR(valTrim); err == nil && network.Contains(ip) {
					return true, line
				}
			}
		}
	}
	return false, ""
}

// Meta records the last fetch count, timestamp, and failure for a rule set.
type Meta struct {
	ID        string    `json:"id"`
	RuleCount int       `json:"ruleCount"`
	Skipped   int       `json:"skipped"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
	LastError string    `json:"lastError,omitempty"`
}

// LoadMeta reads the rule-set metadata map from dir. Missing files return an empty map.
func LoadMeta(dir string) (map[string]Meta, error) {
	path := filepath.Join(dir, "rulesets-meta.json")
	body, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]Meta{}, nil
		}
		return map[string]Meta{}, fmt.Errorf("ruleset: read meta: %w", err)
	}
	var metas map[string]Meta
	if err := json.Unmarshal(body, &metas); err != nil {
		return map[string]Meta{}, fmt.Errorf("ruleset: decode meta: %w", err)
	}
	if metas == nil {
		metas = map[string]Meta{}
	}
	return metas, nil
}

// SaveMeta writes the rule-set metadata file atomically under dir.
func SaveMeta(dir string, metas map[string]Meta) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("ruleset: create dir: %w", err)
	}
	body, err := json.MarshalIndent(metas, "", "  ")
	if err != nil {
		return fmt.Errorf("ruleset: encode meta: %w", err)
	}
	body = append(body, '\n')
	path := filepath.Join(dir, "rulesets-meta.json")
	tmp, err := os.CreateTemp(dir, ".rulesets-meta.*")
	if err != nil {
		return fmt.Errorf("ruleset: temp meta: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("ruleset: write meta: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("ruleset: close meta: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("ruleset: replace meta: %w", err)
	}
	return nil
}

// redactFetchError formats a download error without leaking query tokens, userinfo,
// or secret path segments from a wrapped *url.Error.
func redactFetchError(prefix string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		target := ""
		if parsed, parseErr := url.Parse(ue.URL); parseErr == nil && parsed.Host != "" {
			target = parsed.Scheme + "://" + parsed.Host
		}
		if target != "" {
			return fmt.Errorf("%s: %s %s: %w", prefix, ue.Op, target, ue.Err)
		}
		return fmt.Errorf("%s: %s: %w", prefix, ue.Op, ue.Err)
	}
	return fmt.Errorf("%s: %w", prefix, err)
}
