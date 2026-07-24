// Package mcp implements a Model Context Protocol server over stdio, exposing a
// ContextOS index to any MCP-capable AI assistant. The transport is the MCP
// stdio framing — newline-delimited JSON-RPC 2.0 messages — implemented on the
// standard library alone.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"github.com/unisghimire/contextos/internal/domain/entity"
	"github.com/unisghimire/contextos/internal/telemetry"
	"github.com/unisghimire/contextos/pkg/sdk"
)

// protocolVersion is the MCP revision this server implements.
const protocolVersion = "2024-11-05"

// Server serves MCP requests backed by a ContextOS engine.
type Server struct {
	engine *sdk.Engine
	root   string
	log    *slog.Logger

	mu  sync.Mutex // serialises writes to the output stream
	out *bufio.Writer
}

// New constructs an MCP server over an opened engine. root is the repository
// root used to resolve which indexed repository to serve.
func New(engine *sdk.Engine, root string, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{engine: engine, root: root, log: log}
}

// --- JSON-RPC types --------------------------------------------------------

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// JSON-RPC error codes (subset).
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// Serve reads JSON-RPC messages from in and writes responses to out until in is
// exhausted or ctx is cancelled.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.out = bufio.NewWriter(out)
	reader := bufio.NewReaderSize(in, 1<<20)

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			s.handleLine(ctx, line)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (s *Server) handleLine(ctx context.Context, line []byte) {
	var req rpcRequest
	if err := json.Unmarshal(line, &req); err != nil {
		s.writeError(nil, codeParseError, "parse error")
		return
	}
	// Notifications (no id) are handled without a response.
	isNotification := len(req.ID) == 0

	result, rerr := s.dispatch(ctx, req)
	if isNotification {
		return
	}
	if rerr != nil {
		s.writeError(req.ID, rerr.Code, rerr.Message)
		return
	}
	s.write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result})
}

func (s *Server) dispatch(ctx context.Context, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return s.initialize(), nil
	case "ping":
		return map[string]any{}, nil
	case "notifications/initialized", "notifications/cancelled":
		return nil, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		return s.callTool(ctx, req.Params)
	default:
		return nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + req.Method}
	}
}

func (s *Server) initialize() map[string]any {
	return map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities": map[string]any{
			"tools": map[string]any{},
		},
		"serverInfo": map[string]any{
			"name":    "contextos",
			"version": telemetry.Version,
		},
		"instructions": "ContextOS exposes a local code index. Use search_code and " +
			"find_symbol to locate code, find_callers/trace_function to understand " +
			"control flow, and context_export to assemble token-budgeted context.",
	}
}

// callTool handles the tools/call method.
func (s *Server) callTool(ctx context.Context, raw json.RawMessage) (any, *rpcError) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "invalid tool call params"}
	}
	handler, ok := toolHandlers[params.Name]
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool: " + params.Name}
	}

	args := map[string]any{}
	if len(params.Arguments) > 0 {
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: "invalid tool arguments"}
		}
	}

	text, err := handler(ctx, s, args)
	if err != nil {
		// Tool-level errors are reported in-band per the MCP spec.
		return toolResult(fmt.Sprintf("error: %v", err), true), nil
	}
	return toolResult(text, false), nil
}

// toolResult builds an MCP tool result payload from text content.
func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func (s *Server) write(resp rpcResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.Marshal(resp)
	if err != nil {
		s.log.Error("marshal response", "err", err)
		return
	}
	s.out.Write(data)
	s.out.WriteByte('\n')
	s.out.Flush()
}

func (s *Server) writeError(id json.RawMessage, code int, msg string) {
	s.write(rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg}})
}

// resolveRepo resolves the repository this server serves.
func (s *Server) resolveRepo(ctx context.Context) (*entity.Repository, error) {
	if r, err := s.engine.RepositoryByRoot(ctx, s.root); err == nil {
		return r, nil
	}
	return s.engine.PrimaryRepository(ctx)
}
