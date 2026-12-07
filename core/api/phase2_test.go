package api

// The Phase 2A endpoints, driven through the real HTTP surface with the fake app.
//
// Each test checks the two things a UI depends on: the status code the client branches on,
// and the call the app actually received. A wrong method, a wrong body and a refusal all
// have to be distinguishable, because "it did nothing" is the hardest failure to diagnose
// from a screen.

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestProbeSpeedAcceptsAnEmptyBodyAndAGroup(t *testing.T) {
	_, app, url := newTestServer(t)

	// An empty body means every proxy group, which is what a "test everything" button
	// sends.
	resp := do(t, "POST", url+"/v1/probe/speed", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("empty body: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = do(t, "POST", url+"/v1/probe/speed", "test-token", `{"groupId":"ai"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("with a group: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	calls := app.callsSnapshot()
	if len(calls) != 2 || calls[0] != "ProbeSpeed:" || calls[1] != "ProbeSpeed:ai" {
		t.Fatalf("the app saw %v", calls)
	}
}

func TestProbeSpeedRequiresAPost(t *testing.T) {
	_, _, url := newTestServer(t)
	resp := do(t, "GET", url+"/v1/probe/speed", "test-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("want 405, got %d", resp.StatusCode)
	}
}

func TestProbeExitReturnsTheAnswer(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "POST", url+"/v1/probe/exit", "test-token", `{"node":"hk-01"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var result ExitProbeResult
	if err := decodeBody(resp, &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.Node != "hk-01" || result.Country != "DE" || result.Source != "probe" {
		t.Fatalf("result = %+v", result)
	}
	if calls := app.callsSnapshot(); len(calls) != 1 || calls[0] != "ProbeExit:hk-01" {
		t.Errorf("the app saw %v", calls)
	}
}

func TestProbeExitReturnsAPartialAnswerWithAnErrorHeader(t *testing.T) {
	// A failed probe still names a country by guess, and the header is how a caller learns
	// the answer is a guess rather than a measurement without parsing prose.
	_, app, url := newTestServer(t)
	app.probeExitErr = errTestProbe

	resp := do(t, "POST", url+"/v1/probe/exit", "test-token", `{"node":"sg-02"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("a partial answer should still be 200, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Vane-Probe-Error"); got == "" {
		t.Error("no X-Vane-Probe-Error header on a failed probe")
	}

	var result ExitProbeResult
	if err := decodeBody(resp, &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.Country != "HK" || result.Source != "name" {
		t.Errorf("the fallback guess is not labelled as one: %+v", result)
	}
}

func TestProbeExitRefusesAnEmptyNode(t *testing.T) {
	_, _, url := newTestServer(t)
	resp := do(t, "POST", url+"/v1/probe/exit", "test-token", `{"node":"  "}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestDevNetReadsAndRefreshes(t *testing.T) {
	_, app, url := newTestServer(t)
	app.devnet = DevNetView{
		Enabled: true, TailscaleRunning: true, TailscaleSuffix: "tail1.ts.net",
		PeerCount: 3, LanBypassCount: 12, RuleCount: 14,
	}

	resp := do(t, "GET", url+"/v1/devnet", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET: want 200, got %d", resp.StatusCode)
	}
	var view DevNetView
	if err := decodeBody(resp, &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()
	if view.PeerCount != 3 || view.TailscaleSuffix != "tail1.ts.net" {
		t.Fatalf("view = %+v", view)
	}

	// The refresh is a POST because it runs a program and can reload the engine.
	resp = do(t, "POST", url+"/v1/devnet/refresh", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("refresh: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	calls := app.callsSnapshot()
	if len(calls) != 2 || calls[0] != "DevNetView" || calls[1] != "RefreshDevNet" {
		t.Fatalf("the app saw %v", calls)
	}
}

func TestDevNetRefreshReturnsTheViewEvenWhenTheReloadFailed(t *testing.T) {
	// The overlay was rebuilt; the error is about applying it. Returning the view lets the
	// settings page show the new counts and the failure together.
	_, app, url := newTestServer(t)
	app.devnet = DevNetView{Enabled: true, RuleCount: 9}
	app.refreshDevNetErr = errTestReload

	resp := do(t, "POST", url+"/v1/devnet/refresh", "test-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200 with a header, got %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Vane-Refresh-Error") == "" {
		t.Error("no X-Vane-Refresh-Error header on a failed reload")
	}
	var view DevNetView
	if err := decodeBody(resp, &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.RuleCount != 9 {
		t.Errorf("the rebuilt view was lost: %+v", view)
	}
}

func TestAppRulesRoundTrip(t *testing.T) {
	_, app, url := newTestServer(t)

	resp := do(t, "GET", url+"/v1/app-rules", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = do(t, "POST", url+"/v1/app-rules", "test-token", `{"groupId":"dev","process":"cursor.exe"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = do(t, "DELETE", url+"/v1/app-rules/cursor.exe", "test-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE: want 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	calls := app.callsSnapshot()
	want := []string{"AddAppRule:dev:cursor.exe", "DeleteAppRule:cursor.exe"}
	for _, expected := range want {
		found := false
		for _, call := range calls {
			if call == expected {
				found = true
			}
		}
		if !found {
			t.Errorf("the app never saw %q; calls: %v", expected, calls)
		}
	}
}

func TestAppRulesRefuseAnEmptyProcess(t *testing.T) {
	_, _, url := newTestServer(t)
	// The trailing slash with nothing after it is the shape a UI sends when a field was
	// left blank.
	resp := do(t, "DELETE", url+"/v1/app-rules/", "test-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

// readBody returns a response's body and closes it, for the tests that assert on the
// bytes rather than on a decoded shape. A null and an empty array decode to the same
// thing in some clients; the raw text is where they differ.
func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(body)
}

// TestEmptyListsSerializeAsArrays is the regression test for a white window.
//
// A nil Go slice marshals to JSON null, and null is not an array: the routes page read
// .length on the app-rules response the moment it mounted and threw, taking the whole
// UI down with an empty window and no message. The contract these endpoints owe a
// client is "an array, always" - so it is asserted on the raw body, where null and []
// are actually different bytes.
func TestEmptyListsSerializeAsArrays(t *testing.T) {
	_, _, url := newTestServer(t)

	resp := do(t, "GET", url+"/v1/app-rules", "test-token", "")
	body := readBody(t, resp)
	if strings.Contains(body, "null") {
		t.Fatalf("an empty app-rules list serialised as null: %q", body)
	}
	if !strings.Contains(body, "[") {
		t.Fatalf("app-rules did not serialise as an array: %q", body)
	}

	resp = do(t, "GET", url+"/v1/settings", "test-token", "")
	body = readBody(t, resp)
	for _, field := range []string{"appRules", "excludedApps", "includedApps"} {
		if strings.Contains(body, `"`+field+`":null`) {
			t.Errorf("%s serialised as null in the settings view: %q", field, body)
		}
	}
}

func TestAppRulesReportAFailedAdd(t *testing.T) {
	_, app, url := newTestServer(t)
	app.appRuleErr = errTestAppRule

	resp := do(t, "POST", url+"/v1/app-rules", "test-token", `{"groupId":"dev","process":"x.exe"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestExemptLoopbackReportsWhatItChanged(t *testing.T) {
	_, app, url := newTestServer(t)
	app.loopbackAdded = 7

	resp := do(t, "POST", url+"/v1/uwp/loopback/exempt", "test-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var ok OKResponse
	if err := decodeBody(resp, &ok); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !ok.OK || ok.Added != 7 {
		t.Fatalf("response = %+v", ok)
	}
}

func TestExemptLoopbackRefusesInSafeMode(t *testing.T) {
	// 409 rather than 403: authorised and well-formed, but the run may not change this
	// machine. The message has to say that, or a user cannot tell why the button failed.
	_, app, url := newTestServer(t)
	app.loopbackErr = errTestSafeMode

	resp := do(t, "POST", url+"/v1/uwp/loopback/exempt", "test-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("want 409, got %d", resp.StatusCode)
	}
}

func TestServiceStatusIsReadOnly(t *testing.T) {
	_, app, url := newTestServer(t)
	app.service = ServiceStatusView{Installed: true, Running: true, PipeReady: true, Version: "0.1.0"}

	resp := do(t, "GET", url+"/v1/service/status", "test-token", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var view ServiceStatusView
	if err := decodeBody(resp, &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !view.PipeReady || view.Version != "0.1.0" {
		t.Fatalf("view = %+v", view)
	}

	// A POST must be refused: reporting status is a read.
	resp2 := do(t, "POST", url+"/v1/service/status", "test-token", "")
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST: want 405, got %d", resp2.StatusCode)
	}
}

func TestPhase2EndpointsRequireTheToken(t *testing.T) {
	// Every new endpoint goes through the same bearer check. A missed one is an
	// unauthenticated way to change the machine, so this is checked rather than assumed.
	_, _, url := newTestServer(t)

	cases := []struct{ method, path, body string }{
		{"POST", "/v1/probe/speed", ""},
		{"POST", "/v1/probe/bandwidth", `{"node":"x"}`},
		{"DELETE", "/v1/probe/bandwidth", ""},
		{"POST", "/v1/probe/exit", `{"node":"x"}`},
		{"POST", "/v1/cache/flush", ""},
		{"POST", "/v1/assets/update", ""},
		{"POST", "/v1/routes/block/reject-drop", `{"rejectDrop":true}`},
		{"POST", "/v1/routes/direct/services", `{"services":["private","cn","apple"]}`},
		{"PATCH", "/v1/rules/block/r-1", `{"drop":true}`},
		{"GET", "/v1/devnet", ""},
		{"POST", "/v1/devnet/refresh", ""},
		{"GET", "/v1/app-rules", ""},
		{"POST", "/v1/uwp/loopback/exempt", ""},
		{"GET", "/v1/service/status", ""},
	}
	for _, tc := range cases {
		resp := do(t, tc.method, url+tc.path, "", tc.body)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: want 401, got %d", tc.method, tc.path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestDailyExperienceEndpoints(t *testing.T) {
	_, app, url := newTestServer(t)

	for _, tc := range []struct {
		method, path, body string
		wantStatus         int
		wantCall           string
	}{
		{"POST", "/v1/cache/flush", "", http.StatusOK, "FlushCache"},
		{"POST", "/v1/assets/update", "", http.StatusOK, "UpdateRuleAssets"},
		{"POST", "/v1/routes/block/reject-drop", `{"rejectDrop":true}`, http.StatusOK, "rejectdrop:block:true"},
		{"POST", "/v1/routes/direct/services", `{"services":["private","cn","apple","microsoft"]}`, http.StatusOK, "SetRouteServices:direct:private,cn,apple,microsoft"},
		{"PATCH", "/v1/rules/block/r-1", `{"drop":true}`, http.StatusOK, "ruledrop:block/r-1:true"},
		{"POST", "/v1/probe/bandwidth", `{"node":"HK-01"}`, http.StatusOK, "ProbeBandwidth:HK-01|"},
		{"POST", "/v1/probe/bandwidth", `{"node":"HK-01","groupId":"ai"}`, http.StatusBadRequest, ""},
		{"DELETE", "/v1/probe/bandwidth", "", http.StatusOK, "CancelBandwidthProbe"},
	} {
		resp := do(t, tc.method, url+tc.path, "test-token", tc.body)
		if resp.StatusCode != tc.wantStatus {
			t.Fatalf("%s %s: status = %d, want %d", tc.method, tc.path, resp.StatusCode, tc.wantStatus)
		}
		resp.Body.Close()
		if tc.wantCall != "" {
			calls := app.callsSnapshot()
			if len(calls) == 0 || calls[len(calls)-1] != tc.wantCall {
				t.Fatalf("%s %s: last call = %v, want %q", tc.method, tc.path, calls, tc.wantCall)
			}
		}
	}
}

// decodeBody reads a JSON body.
func decodeBody(resp *http.Response, out any) error {
	return json.NewDecoder(resp.Body).Decode(out)
}

// The test errors, named so a failure message says what went wrong rather than "boom".
var (
	errTestProbe    = testError("probe: no route to the trace server")
	errTestReload   = testError("app: the engine is not running")
	errTestAppRule  = testError("app: no route group \"nope\"")
	errTestSafeMode = testError("app: 安全调试模式（--no-system-proxy）下禁止修改 UWP 回环豁免")

	// The Phase 2B failures, one per status class so the mapping is checked against a
	// message that reads like the one a user would see.
	errTestSync           = testError("sync: a passphrase is required")
	errTestPolicy         = testError("app: \"maybe\" is not a policy (want allow, ask or deny)")
	errTestDenied         = testError("app: the request to run \"vane_set_mode\" was denied")
	errTestTimedOut       = testError("app: the request to run \"vane_set_mode\" timed out; nobody answered")
	errTestBadInput       = testError("app: vane_set_mode needs a mode")
	errTestNotImplemented = testError("app: the tool \"vane_future\" is not implemented")
	errTestExpired        = testError("vane: no approval request \"gone\" is waiting; it may have expired")
)

// testError is a plain error for a test fixture.
type testError string

func (e testError) Error() string { return string(e) }
