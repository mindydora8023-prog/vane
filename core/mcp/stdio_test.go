package mcp

// The stdio protocol, checked for the one failure that breaks every client: a byte on
// stdout that is not a JSON-RPC message.
//
// Each test decodes stdout line by line rather than searching it, because searching would
// pass on a log line that happened to contain JSON. The assertion that matters is that
// every line parses and carries jsonrpc "2.0" - a stray diagnostic produces a line that
// does not.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

// stubCaller records the calls it received and returns what the test asked for.
type stubCaller struct {
	mu     sync.Mutex
	calls  []string
	args   []map[string]any
	result any
	err    error
	onCall func(tool string)
}

func (s *stubCaller) Call(ctx context.Context, tool string, args map[string]any) (any, error) {
	s.mu.Lock()
	s.calls = append(s.calls, tool)
	s.args = append(s.args, args)
	onCall := s.onCall
	result, err := s.result, s.err
	s.mu.Unlock()

	if onCall != nil {
		onCall(tool)
	}
	return result, err
}

func (s *stubCaller) received() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// messages is one decoded stdout line.
type messages struct {
	lines []map[string]any
}

// decodeStdout parses every line and fails on anything that is not a JSON-RPC message.
//
// This is the whole point of the file: a client parses stdout as a protocol stream, and
// one bad byte breaks every later message. The check is per line rather than on the whole
// buffer because the protocol is newline-delimited.
func decodeStdout(t *testing.T, raw []byte) messages {
	t.Helper()
	if len(raw) == 0 {
		return messages{}
	}
	// A trailing newline is normal; anything else after the last complete line is not.
	text := string(raw)
	if !strings.HasSuffix(text, "\n") {
		t.Errorf("stdout does not end with a newline, so a client sees an incomplete message: %q", text)
	}

	var out messages
	for index, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if line == "" {
			t.Errorf("stdout line %d is empty, which is a stray byte on the protocol stream", index+1)
			continue
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("stdout line %d is not JSON (%v): %q", index+1, err, line)
		}
		if decoded["jsonrpc"] != "2.0" {
			t.Errorf("stdout line %d is not a JSON-RPC 2.0 message: %q", index+1, line)
		}
		out.lines = append(out.lines, decoded)
	}
	return out
}

// run feeds requests to ServeStdio and returns stdout and stderr.
func run(t *testing.T, caller ToolCaller, requests ...string) ([]byte, []byte) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	body := strings.Join(requests, "\n")
	if body != "" {
		body += "\n"
	}
	if err := ServeStdio(context.Background(), strings.NewReader(body), &stdout, &stderr, caller); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	return stdout.Bytes(), stderr.Bytes()
}

func TestInitializeAndList(t *testing.T) {
	caller := &stubCaller{}
	stdout, _ := run(t, caller,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	)

	messages := decodeStdout(t, stdout)
	// The notification gets no reply: answering one is a protocol violation, and the
	// count is how that is checked.
	if len(messages.lines) != 2 {
		t.Fatalf("got %d replies, want 2:\n%s", len(messages.lines), stdout)
	}

	init := messages.lines[0]["result"].(map[string]any)
	if init["protocolVersion"] != ProtocolVersion {
		t.Errorf("protocolVersion = %v, want %v", init["protocolVersion"], ProtocolVersion)
	}
	info := init["serverInfo"].(map[string]any)
	if info["name"] != "vane" {
		t.Errorf("serverInfo.name = %v", info["name"])
	}

	list := messages.lines[1]["result"].(map[string]any)
	tools, ok := list["tools"].([]any)
	if !ok || len(tools) == 0 {
		t.Fatalf("tools = %v", list["tools"])
	}
	// Every tool the catalogue names is offered, with a schema: a tool with no schema is
	// one a model cannot call correctly.
	names := map[string]bool{}
	for _, entry := range tools {
		tool := entry.(map[string]any)
		names[tool["name"].(string)] = true
		if tool["description"] == "" {
			t.Errorf("%v has no description", tool["name"])
		}
		if tool["inputSchema"] == nil {
			t.Errorf("%v has no input schema", tool["name"])
		}
	}
	for _, want := range []string{"vane_status", "vane_set_mode", "vane_sync_now"} {
		if !names[want] {
			t.Errorf("%s is not offered", want)
		}
	}
}

func TestPing(t *testing.T) {
	stdout, _ := run(t, &stubCaller{}, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	messages := decodeStdout(t, stdout)
	if len(messages.lines) != 1 {
		t.Fatalf("got %d replies, want 1", len(messages.lines))
	}
	if _, ok := messages.lines[0]["result"].(map[string]any); !ok {
		t.Errorf("ping should answer with an empty object: %v", messages.lines[0])
	}
}

func TestToolsCallForwardsAndRedacts(t *testing.T) {
	caller := &stubCaller{
		result: map[string]any{
			"providers": []any{
				map[string]any{
					"id":   "p-1",
					"name": "a subscription",
					"url":  "https://sub.example.com/api?token=deadbeef",
				},
			},
		},
	}
	stdout, _ := run(t, caller,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vane_list_providers","arguments":{}}}`,
	)

	messages := decodeStdout(t, stdout)
	if len(messages.lines) != 1 {
		t.Fatalf("got %d replies, want 1", len(messages.lines))
	}
	if got := caller.received(); len(got) != 1 || got[0] != "vane_list_providers" {
		t.Errorf("the call was not forwarded: %v", got)
	}

	// The result is a text content block whose text is the redacted JSON.
	result := messages.lines[0]["result"].(map[string]any)
	content := result["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)

	if strings.Contains(text, "deadbeef") {
		t.Errorf("the subscription token reached the client: %s", text)
	}
	if !strings.Contains(text, redacted) {
		t.Errorf("nothing was redacted: %s", text)
	}
	// And the result is still usable: the provider's name survived.
	if !strings.Contains(text, "a subscription") {
		t.Errorf("the redaction removed more than the secret: %s", text)
	}
}

func TestToolsCallReportsAToolFailureAsAResult(t *testing.T) {
	// A tool failure is something the model can act on ("the policy denied this"), not a
	// broken stream. So it is a result with isError, not a JSON-RPC error.
	caller := &stubCaller{err: errors.New("vane: no Vane window is open, so this change cannot be approved")}
	stdout, _ := run(t, caller,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vane_set_mode","arguments":{"mode":"global"}}}`,
	)

	messages := decodeStdout(t, stdout)
	if len(messages.lines) != 1 {
		t.Fatalf("got %d replies, want 1", len(messages.lines))
	}
	if _, isProtocolError := messages.lines[0]["error"]; isProtocolError {
		t.Fatal("a tool failure was reported as a protocol error, which a client cannot show")
	}
	result := messages.lines[0]["result"].(map[string]any)
	if result["isError"] != true {
		t.Errorf("isError = %v, want true", result["isError"])
	}
	content := result["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "cannot be approved") {
		t.Errorf("the reason was lost: %s", text)
	}
}

func TestToolsCallRedactsAFailureMessage(t *testing.T) {
	// An error path is where a URL escapes: the message often quotes what it tried to
	// fetch, and the URL is the credential.
	caller := &stubCaller{err: errors.New("failed to fetch https://sub.example.com/x?token=deadbeef")}
	stdout, _ := run(t, caller,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vane_sync_now","arguments":{}}}`,
	)
	if strings.Contains(string(stdout), "deadbeef") {
		t.Errorf("the token reached the client through an error: %s", stdout)
	}
}

func TestUnknownToolIsRefused(t *testing.T) {
	caller := &stubCaller{}
	stdout, _ := run(t, caller,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vane_delete_everything","arguments":{}}}`,
	)
	messages := decodeStdout(t, stdout)
	if len(messages.lines) != 1 {
		t.Fatalf("got %d replies", len(messages.lines))
	}
	errMember, ok := messages.lines[0]["error"].(map[string]any)
	if !ok {
		t.Fatalf("an unknown tool should be a request error: %v", messages.lines[0])
	}
	if errMember["code"].(float64) != codeInvalidParams {
		t.Errorf("code = %v, want %d", errMember["code"], codeInvalidParams)
	}
	// And it was not forwarded: an unknown name must not reach the core.
	if got := caller.received(); len(got) != 0 {
		t.Errorf("an unknown tool was forwarded: %v", got)
	}
}

func TestUnknownMethodIsRefused(t *testing.T) {
	stdout, _ := run(t, &stubCaller{}, `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`)
	messages := decodeStdout(t, stdout)
	errMember, ok := messages.lines[0]["error"].(map[string]any)
	if !ok {
		t.Fatalf("an unknown method should be a request error: %v", messages.lines[0])
	}
	if errMember["code"].(float64) != codeMethodNotFound {
		t.Errorf("code = %v, want %d", errMember["code"], codeMethodNotFound)
	}
}

func TestMalformedMessageAnswersAParseError(t *testing.T) {
	// The line is not JSON at all. A client needs an answer, and the spec's answer is a
	// parse error with a null id.
	stdout, stderr := run(t, &stubCaller{}, `this is not json`)
	messages := decodeStdout(t, stdout)
	if len(messages.lines) != 1 {
		t.Fatalf("got %d replies, want 1", len(messages.lines))
	}
	errMember, ok := messages.lines[0]["error"].(map[string]any)
	if !ok {
		t.Fatalf("want a parse error: %v", messages.lines[0])
	}
	if errMember["code"].(float64) != codeParseError {
		t.Errorf("code = %v, want %d", errMember["code"], codeParseError)
	}
	// The diagnostic went to stderr, which is where a person looks.
	if !strings.Contains(string(stderr), "unparseable") {
		t.Errorf("stderr does not say what arrived: %q", stderr)
	}
}

func TestBlankLinesAreIgnored(t *testing.T) {
	// A client that sends a trailing newline is not making a mistake, and treating the
	// blank line as a message would produce a parse error for nothing.
	stdout, stderr := run(t, &stubCaller{}, "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "")
	messages := decodeStdout(t, stdout)
	if len(messages.lines) != 1 {
		t.Fatalf("got %d replies, want 1:\n%s", len(messages.lines), stdout)
	}
	if len(stderr) != 0 {
		t.Errorf("a blank line produced a diagnostic: %q", stderr)
	}
}

func TestStdoutCarriesNothingButTheProtocol(t *testing.T) {
	// The end-to-end assertion: a full session, including a failure and a malformed
	// message, and every byte on stdout is a JSON-RPC message.
	caller := &stubCaller{err: errors.New("something went wrong")}
	stdout, stderr := run(t, caller,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vane_status","arguments":{}}}`,
		`not json at all`,
		`{"jsonrpc":"2.0","id":4,"method":"ping"}`,
	)

	messages := decodeStdout(t, stdout)
	// initialize, tools/list, the failed call, the parse error, ping: five replies.
	if len(messages.lines) != 5 {
		t.Fatalf("got %d replies, want 5:\n%s", len(messages.lines), stdout)
	}
	// The ids come back in order, which is how a client matches them. A parse error has
	// no id to echo, so its slot is a nil marker rather than a number.
	wantIDs := []any{float64(1), float64(2), float64(3), nil, float64(4)}
	for i, want := range wantIDs {
		got := messages.lines[i]["id"]
		if want == nil {
			if got != nil {
				t.Errorf("reply %d id = %v, want null", i, got)
			}
			continue
		}
		if got != want {
			t.Errorf("reply %d id = %v, want %v", i, got, want)
		}
	}
	// Diagnostics exist, and they are all on stderr. The count is not asserted; the
	// separation is.
	if len(stderr) == 0 {
		t.Error("the failures produced no diagnostic at all")
	}
}

func TestContextCancellationStopsTheLoop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var stdout, stderr bytes.Buffer
	err := ServeStdio(ctx, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"),
		&stdout, &stderr, &stubCaller{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	// Nothing was answered, because the caller had already given up.
	if stdout.Len() != 0 {
		t.Errorf("a cancelled session still wrote: %q", stdout.String())
	}
}

func TestServeStdioRequiresACaller(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := ServeStdio(context.Background(), strings.NewReader(""), &stdout, &stderr, nil); err == nil {
		t.Fatal("a bridge with nothing to call should refuse to start")
	}
}
