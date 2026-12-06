package mcp

// The stdio bridge: JSON-RPC on stdin and stdout, and nothing else on stdout.
//
// The rule this file exists to keep is that an MCP client parses stdout as a protocol
// stream. One stray byte - a log line, a warning, a panic trace - breaks the stream for
// every later message, and the resulting failure looks like a protocol bug rather than a
// logging one. So every diagnostic goes to errLog, and the only thing written to w is a
// complete JSON-RPC message followed by a newline.
//
// The bridge is deliberately thin: it forwards a tool call to the running core and
// redacts the reply. It holds no routing, because a second copy of the rules would be a
// second thing to keep right.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ProtocolVersion is the MCP revision the bridge speaks.
//
// It is what `initialize` reports. A client that requires a newer one will negotiate
// differently or refuse, which is better than pretending to support it.
const ProtocolVersion = "2024-11-05"

// JSON-RPC error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// rpcRequest is one incoming message.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// rpcResponse is one outgoing message.
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError is the error member.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ToolCaller performs one tool call against the core.
type ToolCaller interface {
	// Call runs the named tool and returns its result.
	Call(ctx context.Context, tool string, args map[string]any) (any, error)
}

// ServeStdio runs the protocol until r is exhausted or ctx is done.
//
// Diagnostics go to errLog, never to w: see the package comment. A message that cannot be
// parsed produces a JSON-RPC error on w and one line on errLog, so the client is told and
// the person running it can see what arrived.
func ServeStdio(ctx context.Context, r io.Reader, w io.Writer, errLog io.Writer, caller ToolCaller) error {
	if caller == nil {
		return errors.New("mcp: no tool caller")
	}
	logf := func(format string, args ...any) {
		if errLog == nil {
			return
		}
		fmt.Fprintf(errLog, "vane mcp: "+format+"\n", args...)
	}

	encoder := json.NewEncoder(w)
	scanner := bufio.NewScanner(r)
	// A single message can be large: a tool result with a connection list is tens of
	// kilobytes. The default 64 KiB limit is not enough, and the failure it produces is
	// "token too long" rather than anything useful.
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var request rpcRequest
		if err := json.Unmarshal(line, &request); err != nil {
			logf("unparseable message: %v", err)
			// A parse error has no id to answer, so it is written with a null id, which
			// is what the JSON-RPC spec says a parser should do.
			if err := encoder.Encode(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: codeParseError, Message: "the message is not valid JSON"},
			}); err != nil {
				return err
			}
			continue
		}

		response, notification := handle(ctx, request, caller, logf)
		if notification {
			// A notification has no id and gets no reply: writing one would be a
			// protocol violation the client did not ask for.
			continue
		}
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("mcp: read stdin: %w", err)
	}
	return nil
}

// handle answers one request, and reports whether it was a notification.
func handle(ctx context.Context, request rpcRequest, caller ToolCaller, logf func(string, ...any)) (rpcResponse, bool) {
	response := rpcResponse{JSONRPC: "2.0", ID: request.ID}

	// A request with no id is a notification: the protocol says so, and answering one is
	// an error the client will not expect.
	isNotification := len(request.ID) == 0 || string(request.ID) == "null"

	switch request.Method {
	case "initialize":
		response.Result = map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "vane",
				"version": "1.0.0",
			},
		}

	case "notifications/initialized":
		// The client confirming the handshake. Nothing to answer.
		return response, true

	case "ping":
		response.Result = map[string]any{}

	case "tools/list":
		list := Tools()
		wire := make([]map[string]any, 0, len(list))
		for _, tool := range list {
			wire = append(wire, map[string]any{
				"name":        tool.Name,
				"description": tool.Description,
				"inputSchema": tool.InputSchema,
			})
		}
		response.Result = map[string]any{"tools": wire}

	case "tools/call":
		return callTool(ctx, request, caller, response, logf), false

	default:
		if isNotification {
			return response, true
		}
		response.Error = &rpcError{
			Code:    codeMethodNotFound,
			Message: fmt.Sprintf("unknown method %q", request.Method),
		}
	}
	return response, isNotification
}

// callTool runs one tool and builds the reply.
func callTool(ctx context.Context, request rpcRequest, caller ToolCaller, response rpcResponse, logf func(string, ...any)) rpcResponse {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(request.Params, &params); err != nil {
		response.Error = &rpcError{Code: codeInvalidParams, Message: "the tool call has no valid params"}
		return response
	}
	if _, ok := ToolByName(params.Name); !ok {
		response.Error = &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("no tool named %q", params.Name)}
		return response
	}

	result, err := caller.Call(ctx, params.Name, params.Arguments)
	if err != nil {
		// A tool failure is a result the model should see, not a protocol error: the
		// model can act on "the policy denied this" but not on a broken stream.
		//
		// The message is redacted like any other output: an approval refusal quotes the
		// tool's summary, and an API error can quote a URL.
		response.Result = map[string]any{
			"isError": true,
			"content": []map[string]any{{
				"type": "text",
				"text": RedactString(err.Error()),
			}},
		}
		logf("tool %s failed: %v", params.Name, err)
		return response
	}

	// The result is redacted here rather than in the caller, so a new tool cannot forget:
	// every path out of this function goes through RedactValue.
	encoded, err := json.Marshal(RedactValue(result))
	if err != nil {
		response.Error = &rpcError{Code: codeInternalError, Message: "the result could not be encoded"}
		return response
	}
	response.Result = map[string]any{
		"content": []map[string]any{{
			"type": "text",
			"text": string(encoded),
		}},
	}
	return response
}

// HTTPToolCaller calls a running core's MCP endpoint.
//
// It is the only implementation in this package, and it exists so the bridge has no
// opinion about the core: the URL comes from runtime.json, and the token is the core's own.
type HTTPToolCaller struct {
	// Endpoint is host:port, without a scheme.
	Endpoint string
	Token    string
	// Timeout bounds one call. It must exceed the approval timeout, or a legitimate
	// approval would be cut off by the transport.
	Timeout time.Duration
	// Client may be supplied by a test.
	Client *http.Client
}

// Call sends one tool call to the core.
func (c *HTTPToolCaller) Call(ctx context.Context, tool string, args map[string]any) (any, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultApprovalTimeout + 15*time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	body, err := json.Marshal(map[string]any{"tool": tool, "arguments": args})
	if err != nil {
		return nil, fmt.Errorf("mcp: encode the call: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+strings.TrimRight(c.Endpoint, "/")+"/v1/mcp/call", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("mcp: build the call: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mcp: vane-core did not answer: %w", err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("mcp: read the answer: %w", err)
	}

	var reply struct {
		Result any    `json:"result"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(payload, &reply); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("mcp: core returned HTTP %s", resp.Status)
		}
		return nil, fmt.Errorf("mcp: the core answered with something that is not JSON")
	}
	if reply.Error != "" {
		return nil, errors.New(reply.Error)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mcp: core returned HTTP %s", resp.Status)
	}
	return reply.Result, nil
}
