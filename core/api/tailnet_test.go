package api

// The built-in Tailscale endpoints: what they answer, and what they must never answer.
//
// Two of these tests are about absence rather than presence. A credential field that
// appears in a response is not a bug a type check catches - it would be a string among
// strings - so the only way to hold the line is to read the bytes that actually went out.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// tailnetState is what the fake answers for the Phase 5C endpoints.
type tailnetState struct {
	view      TailnetView
	keyErr    error
	lastKey   string
	resetCall bool
}

func (f *fakeApp) TailnetSummary() TailnetSummary {
	f.record("TailnetSummary")
	view := f.tailnet.view
	return TailnetSummary{
		Supported:        view.Supported,
		Enabled:          view.Enabled,
		Hostname:         view.Hostname,
		Suffix:           view.Suffix,
		CredentialStored: view.CredentialStored,
		Active:           view.Active,
		Error:            view.Error,
	}
}

func (f *fakeApp) TailnetStatus(context.Context) TailnetView {
	f.record("TailnetStatus")
	return f.tailnet.view
}

func (f *fakeApp) SetTailnetPrefs(enabled bool, hostname, suffix string) (TailnetView, error) {
	f.record("SetTailnetPrefs")
	view := f.tailnet.view
	view.Enabled = enabled
	if hostname != "" {
		view.Hostname = hostname
	}
	if suffix != "" {
		view.Suffix = suffix
	}
	f.tailnet.view = view
	return view, nil
}

func (f *fakeApp) SetTailnetKey(authKey string) (TailnetView, error) {
	f.record("SetTailnetKey")
	if f.tailnet.keyErr != nil {
		return TailnetView{}, f.tailnet.keyErr
	}
	f.tailnet.lastKey = authKey
	f.tailnet.view.CredentialStored = true
	return f.tailnet.view, nil
}

func (f *fakeApp) ClearTailnetKey() (TailnetView, error) {
	f.record("ClearTailnetKey")
	f.tailnet.view.CredentialStored = false
	f.tailnet.view.Enabled = false
	return f.tailnet.view, nil
}

func (f *fakeApp) ResetTailnetIdentity() (TailnetView, error) {
	f.record("ResetTailnetIdentity")
	f.tailnet.resetCall = true
	f.tailnet.view.CredentialStored = false
	f.tailnet.view.Enabled = false
	return f.tailnet.view, nil
}

// tailnetServer is a server whose fake is already enrolled and waiting for a key.
func tailnetServer(t *testing.T) (*fakeApp, string) {
	t.Helper()
	_, app, url := newTestServer(t)
	app.tailnet.view = TailnetView{
		Supported: true, Enabled: true, Hostname: "xiao-fold",
		Suffix: "tail000000.ts.net", Status: "waiting-credential",
	}
	return app, url
}

// bodyOf reads and closes a response.
func bodyOf(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(raw)
}

func TestTailnetKeyIsStoredAndNeverEchoed(t *testing.T) {
	app, url := tailnetServer(t)
	const secret = "tskey-auth-kPROBE000000000000000"

	resp := do(t, "PUT", url+"/v1/tailnet/key", "test-token", `{"authKey":"`+secret+`"}`)
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /v1/tailnet/key = %d: %s", resp.StatusCode, body)
	}
	if strings.Contains(body, secret) {
		t.Error("the response echoed the auth key")
	}
	if app.tailnet.lastKey != secret {
		t.Error("the key did not reach the app, so the request was not applied")
	}

	// The read path must be just as silent.
	resp = do(t, "GET", url+"/v1/tailnet", "test-token", "")
	body = bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/tailnet = %d: %s", resp.StatusCode, body)
	}
	if strings.Contains(body, secret) {
		t.Error("GET /v1/tailnet echoed the auth key")
	}
	if !strings.Contains(body, `"credentialStored":true`) {
		t.Errorf("the view does not report the stored credential: %s", body)
	}
}

func TestTailnetPrefsRoundTrip(t *testing.T) {
	_, url := tailnetServer(t)
	resp := do(t, "PUT", url+"/v1/tailnet", "test-token",
		`{"enabled":true,"hostname":"xiao18-fold","suffix":"tail000000.ts.net"}`)
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /v1/tailnet = %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"hostname":"xiao18-fold"`) {
		t.Errorf("the saved hostname is not in the answer: %s", body)
	}
	if !strings.Contains(body, `"suffix":"tail000000.ts.net"`) {
		t.Errorf("the saved suffix is not in the answer: %s", body)
	}
}

func TestTailnetEndpointsRefuseTheWrongMethod(t *testing.T) {
	_, url := tailnetServer(t)
	for _, tc := range []struct{ method, path string }{
		{"DELETE", "/v1/tailnet"},
		{"POST", "/v1/tailnet"},
		{"POST", "/v1/tailnet/key"},
		{"GET", "/v1/tailnet/key"},
		{"GET", "/v1/tailnet/reset"},
	} {
		resp := do(t, tc.method, url+tc.path, "test-token", "")
		bodyOf(t, resp)
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d, want 405", tc.method, tc.path, resp.StatusCode)
		}
	}
}

func TestTailnetResetIsItsOwnRequest(t *testing.T) {
	app, url := tailnetServer(t)
	resp := do(t, "POST", url+"/v1/tailnet/reset", "test-token", "")
	bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /v1/tailnet/reset = %d, want 200", resp.StatusCode)
	}
	if !app.tailnet.resetCall {
		t.Error("reset did not reach the app")
	}

	// Clearing a key must not be the same thing as forgetting the identity: the state
	// directory is what makes the next start the same node.
	app.tailnet.resetCall = false
	resp = do(t, "DELETE", url+"/v1/tailnet/key", "test-token", "")
	bodyOf(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /v1/tailnet/key = %d, want 200", resp.StatusCode)
	}
	if app.tailnet.resetCall {
		t.Error("clearing the key also reset the node identity")
	}
}

func TestTailnetKeyErrorIsReportedNotSwallowed(t *testing.T) {
	app, url := tailnetServer(t)
	app.tailnet.keyErr = errors.New(`tailnet: a Tailscale auth key starts with "tskey-"`)
	resp := do(t, "PUT", url+"/v1/tailnet/key", "test-token", `{"authKey":"hunter2"}`)
	body := bodyOf(t, resp)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a rejected key answered %d, want 400: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "tskey-") {
		t.Errorf("the reason the key was refused is missing: %s", body)
	}
}
