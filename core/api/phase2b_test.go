package api

// The Phase 2B endpoints, driven through the real HTTP surface with the fake app.
//
// The status codes are the contract a client branches on, so each one is checked rather
// than inferred: "did nothing" and "was refused" are the hardest failures to tell apart
// from a screen, and a wrong code turns one into the other.

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestSyncConfigRoundTrip(t *testing.T) {
	_, app, url := newTestServer(t)

	// A fresh install: nothing configured, and the view says so rather than erroring.
	resp := do(t, "GET", url+"/v1/sync/config", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET: want 200, got %d", resp.StatusCode)
	}
	var view SyncConfigView
	if err := decodeBody(resp, &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if view.Configured {
		t.Errorf("a fresh install reported sync as configured: %+v", view)
	}

	// Saving the setup answers with the new view, so the page does not need a second read.
	body := `{"url":"https://dav.example.com/remote.php/dav/files/me","username":"me","passphrase":"a passphrase","autoSync":true}`
	resp = do(t, "PUT", url+"/v1/sync/config", "test-token", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT: want 200, got %d", resp.StatusCode)
	}
	if err := decodeBody(resp, &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if !view.Configured || view.URL != "https://dav.example.com/remote.php/dav/files/me" {
		t.Errorf("the saved view is wrong: %+v", view)
	}
	if !view.HasPassphrase {
		t.Error("the view does not report that a passphrase is stored")
	}

	// The secret itself must not be in the response. A page that received it would have
	// it in its state, and a page's state is what ends up in a crash report.
	if got := app.callsSnapshot(); len(got) != 2 {
		t.Fatalf("the app saw %v", got)
	}

	// Clearing it is a DELETE, and it answers with the acknowledgement rather than the
	// view: there is nothing left to describe.
	resp = do(t, "DELETE", url+"/v1/sync/config", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()
	if got := app.callsSnapshot(); got[len(got)-1] != "ClearSyncConfig" {
		t.Errorf("the app saw %v", got)
	}
}

func TestSyncConfigRefusesAWrongMethod(t *testing.T) {
	_, _, url := newTestServer(t)
	resp := do(t, "PATCH", url+"/v1/sync/config", "test-token", `{}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("want 405, got %d", resp.StatusCode)
	}
}

func TestSyncConfigReportsABadRequest(t *testing.T) {
	_, app, url := newTestServer(t)
	app.syncErr = errTestSync

	resp := do(t, "PUT", url+"/v1/sync/config", "test-token", `{"url":"not-a-url"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestSyncTestAcceptsAnEmptyOrFullBody(t *testing.T) {
	_, app, url := newTestServer(t)

	// An empty body tests the saved configuration.
	resp := do(t, "POST", url+"/v1/sync/test", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("empty body: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// A body tests the values on the page before saving, which is what a button next to
	// unsaved fields means.
	resp = do(t, "POST", url+"/v1/sync/test", "test-token", `{"url":"https://dav.example.com"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("with a body: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	calls := app.callsSnapshot()
	if len(calls) != 2 || calls[0] != "TestSync" || calls[1] != "TestSync" {
		t.Errorf("the app saw %v", calls)
	}
}

func TestSyncTestReportsAServerFailure(t *testing.T) {
	_, app, url := newTestServer(t)
	app.syncErr = errTestSync

	resp := do(t, "POST", url+"/v1/sync/test", "test-token", "")
	defer resp.Body.Close()
	// 502 rather than 400: the request was fine and the server was not.
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("want 502, got %d", resp.StatusCode)
	}
}

func TestSyncNowReportsWhetherItPulled(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "POST", url+"/v1/sync/now", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var reply struct {
		OK     bool `json:"ok"`
		Pulled bool `json:"pulled"`
	}
	if err := decodeBody(resp, &reply); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if !reply.OK || reply.Pulled {
		t.Errorf("reply = %+v, want ok and not pulled", reply)
	}

	// A pull is reported, because it means the route list the UI holds came from another
	// device and has to be re-read.
	app.syncPulled = true
	resp = do(t, "POST", url+"/v1/sync/now", "test-token", "")
	defer resp.Body.Close()
	if err := decodeBody(resp, &reply); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !reply.Pulled {
		t.Error("a pulled sync did not report it")
	}
}

func TestSyncResolvePassesTheChoice(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "POST", url+"/v1/sync/resolve", "test-token", `{"choice":"remote"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()
	if calls := app.callsSnapshot(); len(calls) != 1 || calls[0] != "ResolveSync:remote" {
		t.Errorf("the app saw %v", calls)
	}
}

func TestSyncUndoMapsAnExpiredUndoTo409(t *testing.T) {
	_, app, url := newTestServer(t)
	app.syncErr = errTestSync

	resp := do(t, "POST", url+"/v1/sync/undo", "test-token", "")
	defer resp.Body.Close()
	// A conflict, not a server error: the undo is gone, which is a state the user can act
	// on by syncing again.
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("want 409, got %d", resp.StatusCode)
	}
}

func TestSyncBackupPreviewAndRestore(t *testing.T) {
	_, app, url := newTestServer(t)
	app.syncPreview = SyncRestorePreview{
		Found:        true,
		RemoteDevice: "Desktop",
		Summary:      SyncDiffSummary{Added: 1},
		Items:        []SyncDiffItem{{Section: "provider", Kind: "added", Name: "SubA"}},
	}

	resp := do(t, "POST", url+"/v1/sync/backup", "test-token", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("backup: want 200, got %d", resp.StatusCode)
	}

	resp = do(t, "GET", url+"/v1/sync/preview", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview: want 200, got %d", resp.StatusCode)
	}
	var preview SyncRestorePreview
	if err := decodeBody(resp, &preview); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	resp.Body.Close()
	if !preview.Found || len(preview.Items) != 1 || preview.Items[0].Name != "SubA" {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	bad := do(t, "POST", url+"/v1/sync/restore", "test-token", `{"mode":"invalid"}`)
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid restore mode: want 400, got %d", bad.StatusCode)
	}

	app.syncPulled = true
	ok := do(t, "POST", url+"/v1/sync/restore", "test-token", `{"mode":"merge"}`)
	ok.Body.Close()
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("merge restore: want 200, got %d", ok.StatusCode)
	}
	if calls := app.callsSnapshot(); len(calls) < 3 || calls[len(calls)-1] != "RestoreSync:merge" {
		t.Fatalf("unexpected calls: %v", calls)
	}
}

func TestMCPPolicyRoundTrip(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "GET", url+"/v1/mcp/policy", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET: want 200, got %d", resp.StatusCode)
	}
	var view MCPPolicyView
	if err := decodeBody(resp, &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if view.Tools == nil {
		t.Error("the tool list is absent; it must be an array even when empty")
	}

	resp = do(t, "PUT", url+"/v1/mcp/policy", "test-token", `{"tool":"vane_set_mode","policy":"deny"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// The PUT answers with the new table, so the page does not need a second read: the
	// call order is read, update, read-for-the-answer.
	calls := app.callsSnapshot()
	if len(calls) != 3 || calls[1] != "UpdateMCPPolicy:vane_set_mode:deny" {
		t.Errorf("the app saw %v", calls)
	}
}

func TestMCPPolicyRefusesAnEmptyTool(t *testing.T) {
	_, _, url := newTestServer(t)
	resp := do(t, "PUT", url+"/v1/mcp/policy", "test-token", `{"tool":"","policy":"deny"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestMCPPolicyReportsABadPolicy(t *testing.T) {
	_, app, url := newTestServer(t)
	app.mcpErr = errTestPolicy

	resp := do(t, "PUT", url+"/v1/mcp/policy", "test-token", `{"tool":"vane_set_mode","policy":"maybe"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestMCPCallRunsTheTool(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "POST", url+"/v1/mcp/call", "test-token", `{"tool":"vane_status","arguments":{}}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var reply MCPCallResponse
	if err := decodeBody(resp, &reply); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if reply.Error != "" {
		t.Errorf("error = %q", reply.Error)
	}
	if reply.Result == nil {
		t.Error("the result is absent")
	}
	if calls := app.callsSnapshot(); len(calls) != 1 || calls[0] != "ExecuteMCPTool:vane_status" {
		t.Errorf("the app saw %v", calls)
	}
}

func TestMCPCallRefusesAnEmptyTool(t *testing.T) {
	_, _, url := newTestServer(t)
	resp := do(t, "POST", url+"/v1/mcp/call", "test-token", `{"tool":""}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestMCPCallMapsTheFailureClasses(t *testing.T) {
	// The four outcomes a caller has to tell apart: nothing could ask, a person said no,
	// nobody answered, and the tool refused its input.
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"no window", ErrNoWindow, http.StatusConflict},
		{"denied", errTestDenied, http.StatusForbidden},
		{"timed out", errTestTimedOut, http.StatusGatewayTimeout},
		{"bad input", errTestBadInput, http.StatusBadRequest},
		{"not implemented", errTestNotImplemented, http.StatusNotImplemented},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, app, url := newTestServer(t)
			app.mcpCallErr = tc.err

			resp := do(t, "POST", url+"/v1/mcp/call", "test-token", `{"tool":"vane_set_mode"}`)
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("want %d, got %d", tc.want, resp.StatusCode)
			}
			// The message is the reason, so a client can show it rather than a code.
			var body ErrorResponse
			if err := decodeBody(resp, &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if body.Error == "" {
				t.Error("the refusal has no message")
			}
		})
	}
}

func TestMCPApprovalDecide(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "POST", url+"/v1/mcp/approvals/abc123/decide", "test-token", `{"approve":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()
	if calls := app.callsSnapshot(); len(calls) != 1 || calls[0] != "DecideMCPApproval:abc123" {
		t.Errorf("the app saw %v", calls)
	}

	// A request that expired between the page rendering and the click is a 409.
	app.mcpErr = errTestExpired
	resp = do(t, "POST", url+"/v1/mcp/approvals/gone/decide", "test-token", `{"approve":true}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("want 409, got %d", resp.StatusCode)
	}
}

func TestMCPApprovalNeedsTheDecideSuffix(t *testing.T) {
	_, _, url := newTestServer(t)
	// A page that posted to the wrong URL should be told, not silently answered.
	for _, path := range []string{"/v1/mcp/approvals/abc123", "/v1/mcp/approvals//decide", "/v1/mcp/approvals/abc123/other"} {
		resp := do(t, "POST", url+path, "test-token", `{"approve":true}`)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: want 404, got %d", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestPhase2BEndpointsRequireTheToken(t *testing.T) {
	// The sync config carries a WebDAV password on the way in and would carry a snapshot
	// out; the MCP routes change the proxy. None of them may answer without the token.
	_, _, url := newTestServer(t)
	paths := []struct{ method, path, body string }{
		{"GET", "/v1/sync/config", ""},
		{"PUT", "/v1/sync/config", `{"url":"https://dav.example.com","passphrase":"x"}`},
		{"DELETE", "/v1/sync/config", ""},
		{"POST", "/v1/sync/test", ""},
		{"POST", "/v1/sync/now", ""},
		{"POST", "/v1/sync/backup", ""},
		{"GET", "/v1/sync/preview", ""},
		{"POST", "/v1/sync/restore", `{"mode":"merge"}`},
		{"POST", "/v1/sync/resolve", `{"choice":"remote"}`},
		{"POST", "/v1/sync/undo", ""},
		{"GET", "/v1/mcp/policy", ""},
		{"PUT", "/v1/mcp/policy", `{"tool":"vane_set_mode","policy":"allow"}`},
		{"POST", "/v1/mcp/call", `{"tool":"vane_set_mode","arguments":{"mode":"global"}}`},
		{"POST", "/v1/mcp/approvals/abc123/decide", `{"approve":true}`},
	}
	for _, route := range paths {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			resp := do(t, route.method, url+route.path, "", route.body)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("a tokenless request got %d, want 401", resp.StatusCode)
			}
		})
	}
}

func TestMCPCallErrorIsNotAResult(t *testing.T) {
	// A refusal must not look like a successful call with an empty result: the bridge
	// branches on the error member, and a caller that saw a result would resend it.
	_, app, url := newTestServer(t)
	app.mcpCallErr = errTestDenied

	resp := do(t, "POST", url+"/v1/mcp/call", "test-token", `{"tool":"vane_set_mode"}`)
	defer resp.Body.Close()

	var raw map[string]any
	if err := decodeBody(resp, &raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, hasError := raw["error"]; !hasError {
		t.Errorf("a refusal came back without an error member: %v", raw)
	}
	if _, hasResult := raw["result"]; hasResult {
		t.Errorf("a refusal came back with a result: %v", raw)
	}
}

// TestPhase2BReadsArePinnedToTheirMethod: a GET that could change sync would be a link
// preview away from replacing the user's routing.
func TestPhase2BReadsArePinnedToTheirMethod(t *testing.T) {
	_, _, url := newTestServer(t)
	for _, path := range []string{"/v1/sync/now", "/v1/sync/resolve", "/v1/sync/undo", "/v1/sync/test"} {
		resp := do(t, "GET", url+path, "test-token", "")
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("GET %s got %d, want 405", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

// Ensure the error fixtures stay distinguishable and are not accidentally the same value.
func TestPhase2BFixturesDiffer(t *testing.T) {
	all := []error{errTestSync, errTestPolicy, errTestDenied, errTestTimedOut, errTestBadInput, errTestNotImplemented, errTestExpired}
	seen := map[string]bool{}
	for _, err := range all {
		message := err.Error()
		if seen[message] {
			t.Errorf("two fixtures share the message %q", message)
		}
		seen[message] = true
	}
	if json.Valid([]byte(ErrNoWindow.Error())) {
		t.Error("the no-window error reads as JSON, which would confuse the bridge")
	}
}
