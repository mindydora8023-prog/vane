package redact_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/redact"
)

func TestMaskSecret(t *testing.T) {
	if got := redact.MaskSecret(""); got != "" {
		t.Fatalf("MaskSecret(\"\") = %q, want \"\"", got)
	}
	for _, secret := range []string{"a", "s3cr3t-token", "tskey-auth-123"} {
		if got := redact.MaskSecret(secret); got != "<redacted>" {
			t.Fatalf("MaskSecret(%q) = %q, want \"<redacted>\"", secret, got)
		}
	}
}

func TestRedactURL(t *testing.T) {
	vmessJSON := `{"v":"2","ps":"HK-01","add":"vmess.example.com","port":"8443","id":"11111111-2222-3333-4444-555555555555"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))
	ssLegacy := "ss://" + base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:my-secret-pw@198.51.100.8:8388")) + "#SG-01"

	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty",
			in:   "   ",
			want: "",
		},
		{
			name: "https with custom port path query fragment",
			in:   "https://sub.example.com:8443/api/v1/sub?token=abc123&flag=clash#main",
			want: "https://sub.example.com:8443",
		},
		{
			name: "https with default 443 port and userinfo",
			in:   "https://alice:supersecret@dav.example.com:443/remote.php/dav/files/alice/vane.bin",
			want: "https://dav.example.com",
		},
		{
			name: "http with default 80 port",
			in:   "http://sub.example.com:80/clash.yaml?key=secret",
			want: "http://sub.example.com",
		},
		{
			name: "http with explicit non-default port",
			in:   "http://127.0.0.1:17891/sub?token=xyz",
			want: "http://127.0.0.1:17891",
		},
		{
			name: "ipv6 literal with custom port and bad percent escape in query",
			in:   "https://user:p%zz@[2001:db8::1]:9443/sub?token=%zz#hk",
			want: "https://[2001:db8::1]:9443",
		},
		{
			name: "ipv6 literal with default 443 port",
			in:   "https://[2001:db8::1]:443/path",
			want: "https://[2001:db8::1]",
		},
		{
			name: "vmess base64 share link never leaks uuid as host",
			in:   vmessURI,
			want: "vmess://vmess.example.com:8443",
		},
		{
			name: "ss legacy base64 share link never leaks password as host",
			in:   ssLegacy,
			want: "ss://198.51.100.8:8388",
		},
		{
			name: "malformed non-url string falls back to redacted placeholder",
			in:   "raw-secret-without-scheme",
			want: "<redacted>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redact.RedactURL(tc.in)
			if got != tc.want {
				t.Fatalf("RedactURL(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestRedactText(t *testing.T) {
	vmessJSON := `{"v":"2","ps":"US","add":"us.node.test","port":443,"id":"deadbeef-0000-1111-2222-333333333333"}`
	vmessURI := "vmess://" + base64.RawURLEncoding.EncodeToString([]byte(vmessJSON))
	ssSIP002 := "ss://" + base64.RawURLEncoding.EncodeToString([]byte("2022-blake3-aes-128-gcm:secretkey==")) + "@203.0.113.10:9000#JP"

	rawLog := strings.Join([]string{
		`fetch failed: Get "https://sub.example.com:8443/api/v1/client/subscribe?token=my_sub_token_999": context deadline exceeded`,
		`psns failed: quic://dns.example.com:8446/dns-query/psns_secret_token_777 and h3://198.51.100.9:8446/dns-query/psns_h3_token_888`,
		`bad node vless://8f9d1234-abcd-4321-9999-abcdef012345@hk1.edge.example.com:443?security=reality&pbk=SecretPubKey123&sid=01ab#HK-01,`,
		`hy2://hy2pass_secret@hy2.example.com:8443/?obfs=salamander&obfs-password=obfspw#HY2;`,
		`hysteria2://hy2pass2@hy2b.example.com:443?sni=example.com#HY2B`,
		`trojan://trojan_secret@tj.example.com:443?sni=tj.example.com#TJ`,
		`tuic://uuid-123:tuic_secret@tuic.example.com:443?alpn=h3#TUIC`,
		`anytls://anytls_secret@any.example.com:443?sni=any.example.com#ANY`,
		vmessURI,
		ssSIP002,
		`ssr://dGVzdC1zc3ItcGF5bG9hZA==`,
		`tailnet key tskey-auth-kAbCdEf123-987654321xyz auth_key=ak_secret_42 password="my-dav-password" token=abcd1234 secret=topsecret`,
		`json snippet: {"password": "json-pw-value", "uuid": "550e8400-e29b-41d4-a716-446655440000"}`,
	}, "\n")

	got := redact.RedactText(rawLog)

	forbidden := []string{
		"my_sub_token_999",
		"psns_secret_token_777",
		"psns_h3_token_888",
		"/api/v1/client/subscribe",
		"8f9d1234-abcd-4321-9999-abcdef012345",
		"SecretPubKey123",
		"hy2pass_secret",
		"obfspw",
		"hy2pass2",
		"trojan_secret",
		"tuic_secret",
		"anytls_secret",
		"deadbeef-0000-1111-2222-333333333333",
		"secretkey==",
		"dGVzdC1zc3ItcGF5bG9hZA",
		"kAbCdEf123-987654321xyz",
		"ak_secret_42",
		"my-dav-password",
		"abcd1234",
		"topsecret",
		"json-pw-value",
		"550e8400-e29b-41d4-a716-446655440000",
	}
	for _, leak := range forbidden {
		if strings.Contains(got, leak) {
			t.Fatalf("RedactText leaked %q in output:\n%s", leak, got)
		}
	}

	expectedFragments := []string{
		`"https://sub.example.com:8443": context deadline exceeded`,
		`vless://<redacted>@hk1.edge.example.com:443,`,
		`hy2://<redacted>@hy2.example.com:8443;`,
		`hysteria2://<redacted>@hy2b.example.com:443`,
		`trojan://<redacted>@tj.example.com:443`,
		`tuic://<redacted>@tuic.example.com:443`,
		`anytls://<redacted>@any.example.com:443`,
		`vmess://<redacted>@us.node.test:443`,
		`ss://<redacted>@203.0.113.10:9000`,
		`ssr://<redacted>`,
		`tskey-<redacted>`,
		`password=<redacted>`,
		`token=<redacted>`,
		`secret=<redacted>`,
		`"password": "<redacted>"`,
		`"uuid": "<redacted>"`,
	}
	for _, want := range expectedFragments {
		if !strings.Contains(got, want) {
			t.Fatalf("RedactText missing expected fragment %q in output:\n%s", want, got)
		}
	}
}
