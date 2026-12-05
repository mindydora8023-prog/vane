package app

// An imported file's node payload is a secret: it can carry proxy credentials. It
// travels only inside the encrypted sync envelope and on disk; no API response, log
// line or MCP tool result may expose it. These tests lock the two outward paths -
// the snapshot and the MCP provider list - against a regression that adds the field.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vane-proxy/vane/core/config"
)

func TestSnapshotAndMCPHideLocalPayload(t *testing.T) {
	a := androidApp(t)
	const secret = "SECRET-P5B-PAYLOAD-NODE"
	payload := "proxies:\n  - { name: " + secret + ", type: ss, server: 192.0.2.1, port: 443 }\n"

	shared := config.DefaultShared()
	shared.Providers = []config.ProviderSpec{{
		ID: "p-local", Name: "本地文件", Kind: config.ProviderFile,
		FileName: "p-local.yaml", Enabled: true, Suffix: " · loc", LocalPayload: payload,
	}}
	if err := a.store.ReplaceShared(shared); err != nil {
		t.Fatalf("ReplaceShared: %v", err)
	}

	snapJSON, err := json.Marshal(a.Snapshot())
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if strings.Contains(string(snapJSON), secret) {
		t.Error("the snapshot exposes the imported node payload")
	}
	if strings.Contains(string(snapJSON), "localPayload") {
		t.Error("the snapshot exposes the localPayload field")
	}

	result, err := a.runMCPTool(context.Background(), "vane_list_providers", nil)
	if err != nil {
		t.Fatalf("vane_list_providers: %v", err)
	}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal mcp result: %v", err)
	}
	if strings.Contains(string(resultJSON), secret) || strings.Contains(string(resultJSON), "localPayload") {
		t.Error("the MCP provider list exposes the imported node payload")
	}
}
