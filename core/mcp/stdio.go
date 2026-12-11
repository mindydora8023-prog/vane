package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/vane-proxy/vane/core/buildinfo"
)

const (
	// DefaultProtocolVersion is the baseline MCP revision reported on initialize.
	DefaultProtocolVersion = "2024-11-05"

	maxMCPFrameBytes = 8 << 20 // 8 MiB safety bound per JSON-RPC frame

	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// FrameMode identifies the stdio wire framing used by the connected MCP client.
type FrameMode int

const (
	FrameNDJSON FrameMode = iota
	FrameContentLength
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ServeStdio serves the MCP JSON-RPC 2.0 protocol over r (stdin) and w (stdout),
// automatically detecting per-message NDJSON lines vs Content-Length header
// frames and replying in the client's framing style. All diagnostics go strictly
// to errLog (stderr) so stdout remains a pure, fully redacted protocol stream.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer, errLog io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if s == nil || s.backend == nil {
		return errors.New("mcp: Server and Backend are required")
	}

	logf := func(format string, args ...any) {
		if errLog == nil {
			return
		}
		msg := SanitizeText(fmt.Sprintf(format, args...))
		_, _ = fmt.Fprintf(errLog, "vane mcp: %s\n", msg)
	}

	br := bufio.NewReaderSize(r, 64<<10)
	var writeMu sync.Mutex

	sendResponse := func(mode FrameMode, resp rpcResponse) error {
		// Final defense-in-depth scrub across all result and error string leaves
		// before encoding to stdout.
		if resp.Result != nil {
			resp.Result = SanitizePayload(resp.Result)
		}
		if resp.Error != nil {
			resp.Error.Message = SanitizeText(resp.Error.Message)
		}
		encoded, err := json.Marshal(resp)
		if err != nil {
			return err
		}

		writeMu.Lock()
		defer writeMu.Unlock()
		return writeFrame(w, mode, encoded)
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		payload, mode, err := readFrame(br)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			logf("frame read error: %v", err)
			return err
		}
		if len(payload) == 0 {
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			logf("JSON parse error: %v", err)
			if werr := sendResponse(mode, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error: &rpcError{
					Code:    codeParseError,
					Message: "Parse error: invalid JSON message",
				},
			}); werr != nil {
				return werr
			}
			continue
		}

		resp, isNotification := s.handleRPC(ctx, req)
		if isNotification {
			continue
		}
		if werr := sendResponse(mode, resp); werr != nil {
			return werr
		}
	}
}

func (s *Server) handleRPC(ctx context.Context, req rpcRequest) (rpcResponse, bool) {
	idTrimmed := bytes.TrimSpace(req.ID)
	isNotification := len(idTrimmed) == 0
	resp := rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
	}

	method := strings.TrimSpace(req.Method)
	if method == "" {
		if isNotification {
			return rpcResponse{}, true
		}
		resp.Error = &rpcError{Code: codeInvalidRequest, Message: "Invalid Request: missing method"}
		return resp, false
	}

	// Standard MCP notifications produce no response.
	if strings.HasPrefix(method, "notifications/") {
		return rpcResponse{}, true
	}
	if isNotification {
		return rpcResponse{}, true
	}

	switch method {
	case "initialize":
		protoVer := negotiateProtocolVersion(req.Params)
		resp.Result = map[string]any{
			"protocolVersion": protoVer,
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "vane",
				"version": buildinfo.Version,
			},
		}
		return resp, false

	case "ping":
		resp.Result = map[string]any{}
		return resp, false

	case "tools/list":
		resp.Result = map[string]any{
			"tools": s.ListTools(),
		}
		return resp, false

	case "tools/call":
		var callParams struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if len(bytes.TrimSpace(req.Params)) == 0 || json.Unmarshal(req.Params, &callParams) != nil {
			resp.Error = &rpcError{
				Code:    codeInvalidParams,
				Message: "Invalid params: expected {name, arguments}",
			}
			return resp, false
		}
		if strings.TrimSpace(callParams.Name) == "" {
			resp.Error = &rpcError{
				Code:    codeInvalidParams,
				Message: "Invalid params: tool name is required",
			}
			return resp, false
		}
		res, err := s.CallTool(ctx, callParams.Name, callParams.Arguments)
		if err != nil {
			resp.Error = &rpcError{
				Code:    codeInvalidParams,
				Message: SanitizeText(err.Error()),
			}
			return resp, false
		}
		resp.Result = res
		return resp, false

	case "resources/list":
		resp.Result = map[string]any{"resources": []any{}}
		return resp, false

	case "prompts/list":
		resp.Result = map[string]any{"prompts": []any{}}
		return resp, false

	default:
		resp.Error = &rpcError{
			Code:    codeMethodNotFound,
			Message: fmt.Sprintf("Method not found: %s", method),
		}
		return resp, false
	}
}

func negotiateProtocolVersion(rawParams json.RawMessage) string {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(rawParams) > 0 && json.Unmarshal(rawParams, &p) == nil {
		switch strings.TrimSpace(p.ProtocolVersion) {
		case "2024-11-05", "2025-03-26", "2025-06-18":
			return strings.TrimSpace(p.ProtocolVersion)
		}
	}
	return DefaultProtocolVersion
}

func readFrame(br *bufio.Reader) ([]byte, FrameMode, error) {
	for {
		b, err := br.ReadByte()
		if err != nil {
			return nil, FrameNDJSON, err
		}
		if b == ' ' || b == '\t' || b == '\r' || b == '\n' {
			continue
		}
		if uerr := br.UnreadByte(); uerr != nil {
			return nil, FrameNDJSON, uerr
		}
		if b == '{' || b == '[' {
			line, lerr := readBoundedLine(br, maxMCPFrameBytes)
			if lerr != nil {
				return nil, FrameNDJSON, lerr
			}
			return bytes.TrimSpace(line), FrameNDJSON, nil
		}
		body, herr := readContentLengthFrame(br, maxMCPFrameBytes)
		return body, FrameContentLength, herr
	}
}

func readBoundedLine(br *bufio.Reader, maxBytes int) ([]byte, error) {
	var out []byte
	for {
		frag, err := br.ReadSlice('\n')
		out = append(out, frag...)
		if len(out) > maxBytes {
			return nil, fmt.Errorf("mcp: NDJSON frame exceeds %d bytes", maxBytes)
		}
		if err == nil {
			return out, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && len(out) > 0 {
			return out, nil
		}
		return nil, err
	}
}

func readContentLengthFrame(br *bufio.Reader, maxBytes int) ([]byte, error) {
	contentLen := -1
	for {
		rawLine, err := readBoundedLine(br, 16<<10)
		if err != nil {
			return nil, fmt.Errorf("mcp: read header line: %w", err)
		}
		line := strings.TrimRight(string(rawLine), "\r\n")
		if line == "" {
			break
		}
		name, val, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("mcp: malformed header line %q", line)
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, perr := strconv.Atoi(strings.TrimSpace(val))
			if perr != nil || n < 0 {
				return nil, fmt.Errorf("mcp: invalid Content-Length %q", val)
			}
			contentLen = n
		}
	}
	if contentLen < 0 {
		return nil, errors.New("mcp: missing Content-Length header")
	}
	if contentLen > maxBytes {
		return nil, fmt.Errorf("mcp: Content-Length %d exceeds limit %d", contentLen, maxBytes)
	}
	body := make([]byte, contentLen)
	if _, err := io.ReadFull(br, body); err != nil {
		return nil, fmt.Errorf("mcp: read Content-Length body: %w", err)
	}
	return bytes.TrimSpace(body), nil
}

func writeFrame(w io.Writer, mode FrameMode, payload []byte) error {
	if mode == FrameContentLength {
		header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(payload))
		if _, err := io.WriteString(w, header); err != nil {
			return err
		}
		_, err := w.Write(payload)
		return err
	}
	buf := make([]byte, len(payload)+1)
	copy(buf, payload)
	buf[len(payload)] = '\n'
	_, err := w.Write(buf)
	return err
}
