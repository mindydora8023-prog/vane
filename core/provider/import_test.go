package provider

// Local file import: a complete Clash config is reduced to its proxies, a pure
// provider file is kept, a .txt link list is wrapped, and every malformed input is
// refused with a reason rather than saved as a provider with no nodes.

import (
	"strings"
	"testing"
)

const importFullConfig = `mixed-port: 7890
proxies:
  - { name: HK-01, type: ss, server: 192.0.2.1, port: 443, cipher: aes-128-gcm, password: a }
  - { name: JP-01, type: trojan, server: 192.0.2.2, port: 443, password: b }
proxy-groups:
  - { name: Proxy, type: select, proxies: [HK-01, JP-01] }
rules:
  - MATCH,Proxy
`

func TestImportFileExtractsProxiesFromFullConfig(t *testing.T) {
	out, count, err := ImportFile("my-config.yaml", []byte(importFullConfig))
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	if count != 2 {
		t.Fatalf("node count = %d, want 2", count)
	}
	body := string(out)
	if !strings.Contains(body, "proxies:") {
		t.Errorf("normalised file has no proxies section:\n%s", body)
	}
	// The importer's groups and rules belong to the operator; keeping them would
	// silently replace Vane's routing, so they must be dropped.
	for _, forbidden := range []string{"proxy-groups", "rules:", "mixed-port"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("normalised file kept %q:\n%s", forbidden, body)
		}
	}
	if !strings.Contains(body, "HK-01") || !strings.Contains(body, "JP-01") {
		t.Errorf("normalised file lost a node:\n%s", body)
	}
}

func TestImportFileKeepsPureProviderFile(t *testing.T) {
	body := "proxies:\n  - { name: A, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x }\n"
	out, count, err := ImportFile("nodes.yml", []byte(body))
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	if count != 1 {
		t.Fatalf("node count = %d, want 1", count)
	}
	if !strings.Contains(string(out), "A") {
		t.Errorf("node was lost: %q", out)
	}
}

func TestImportFileAcceptsLinkList(t *testing.T) {
	body := "vmess://eyJhZGQiOiIxLjIuMy40In0=\ntrojan://x@a.example.com:443#n2\n"
	out, count, err := ImportFile("nodes.txt", []byte(body))
	if err != nil {
		t.Fatalf("ImportFile link list: %v", err)
	}
	if count != 2 {
		t.Fatalf("node count = %d, want 2", count)
	}
	if !IsLinkList(out) {
		t.Error("wrapped output does not read as a link list")
	}
}

func TestImportFileRejectsInvalidInput(t *testing.T) {
	oversize := make([]byte, MaxImportBytes+1)
	for i := range oversize {
		oversize[i] = 'a'
	}

	cases := []struct {
		name string
		file string
		body []byte
	}{
		{"empty", "x.yaml", nil},
		{"oversize", "x.yaml", oversize},
		{"non-utf8", "x.yaml", []byte{0xff, 0xfe, 0x00}},
		{"bad extension", "x.exe", []byte("proxies: []\n")},
		{"not yaml", "x.yaml", []byte("this is neither yaml nor a link list\n")},
		{"zero nodes", "x.yaml", []byte("proxies:\n  - { foo: bar }\n")},
		{"empty proxies", "x.yaml", []byte("proxies: []\n")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := ImportFile(tc.file, tc.body); err == nil {
				t.Fatalf("%s was accepted", tc.name)
			}
		})
	}
}
