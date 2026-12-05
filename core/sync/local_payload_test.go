package sync

// An imported local file has no URL to re-fetch from, so its bytes must travel
// inside the encrypted snapshot or the other device comes up with a provider it
// cannot stage. These tests pin both halves: the payload survives the envelope, and
// it changes the canonical hash so a changed file is a syncable change.

import (
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

const sampleLocalPayload = "proxies:\n  - { name: HK-01, type: ss, server: 192.0.2.1, port: 443, cipher: aes-128-gcm, password: x }\n"

func sharedWithLocalFile(payload string) config.SharedConfig {
	shared := config.DefaultShared()
	shared.Providers = []config.ProviderSpec{{
		ID: "p-local", Name: "本地导入", Kind: config.ProviderFile,
		FileName: "p-local.yaml", Enabled: true, LocalPayload: payload,
	}}
	return shared
}

func TestSnapshotRoundTripsAnImportedFilePayload(t *testing.T) {
	const passphrase = "correct horse battery staple"
	body, err := Seal(SnapshotPayload{
		DeviceName: "desktop",
		Shared:     sharedWithLocalFile(sampleLocalPayload),
	}, passphrase, DefaultKDFParams())
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	opened, err := Open(body, passphrase)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(opened.Shared.Providers) != 1 {
		t.Fatalf("provider count = %d, want 1", len(opened.Shared.Providers))
	}
	if got := opened.Shared.Providers[0].LocalPayload; got != sampleLocalPayload {
		t.Fatalf("local payload did not survive the envelope:\n got: %q\nwant: %q", got, sampleLocalPayload)
	}
}

func TestLocalPayloadChangesTheCanonicalHash(t *testing.T) {
	a, err := sharedWithLocalFile(sampleLocalPayload).CanonicalHash()
	if err != nil {
		t.Fatalf("hash a: %v", err)
	}
	b, err := sharedWithLocalFile("proxies:\n  - { name: JP-01, type: ss, server: 192.0.2.2, port: 443, cipher: aes-128-gcm, password: y }\n").CanonicalHash()
	if err != nil {
		t.Fatalf("hash b: %v", err)
	}
	if a == b {
		t.Fatal("a changed local file payload did not change the canonical hash, so a sync would miss it")
	}
}
