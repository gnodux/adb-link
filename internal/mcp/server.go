// Package mcp exposes adb-link capabilities over the Model Context Protocol.
//
// The protocol and transports are provided by the official Go SDK; this package
// keeps the tool registry and the adb-link specific glue (auth identity,
// dynamic instructions, MCP Apps resources).
package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gnodux/adb-link/internal/models"
)

// Tool describes an MCP tool exposed to clients.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	// Meta is emitted as the tool's `_meta` field (e.g. MCP Apps UI binding).
	Meta map[string]any `json:"_meta,omitempty"`
	// AdminOnly tools are hidden from non-admin tools/list results, rejected
	// in tools/call and excluded from initialize instructions.
	AdminOnly bool `json:"-"`
	// AppOnly tools are intended for MCP Apps bridge calls only and are
	// excluded from initialize instructions.
	AppOnly bool `json:"-"`
}

// ToolHandler is the function signature for tool execution. Handlers return
// the JSON text payload that is sent as the tool result content.
type ToolHandler func(ctx context.Context, args map[string]any) (string, error)

// toolEntry pairs a tool definition with its handler.
type toolEntry struct {
	tool    Tool
	handler ToolHandler
}

// Server is an MCP server with a tool registry backed by the official SDK.
type Server struct {
	mu      sync.RWMutex
	name    string
	version string
	sdk     *sdkmcp.Server
	tools   map[string]*toolEntry
	metaFn  func() (name, instructions string)
	adminFn func(userName string) bool
}

// UIExtension is the MCP Apps extension identifier.
const UIExtension = "io.modelcontextprotocol/ui"

// UIAppMIMEType is the MIME type required for MCP Apps HTML resources.
const UIAppMIMEType = "text/html;profile=mcp-app"

// NewServer creates a new MCP server.
func NewServer(name, version string) *Server {
	caps := &sdkmcp.ServerCapabilities{}
	caps.AddExtension(UIExtension, map[string]any{
		"mimeTypes": []string{UIAppMIMEType},
	})
	// Notifications/tools/list_changed must stay disabled: the HTTP transport
	// answers POSTs with a single JSON object, and an in-request notification
	// (e.g. register_tool) would otherwise turn the body into a JSON array.
	caps.Tools = &sdkmcp.ToolCapabilities{ListChanged: false}
	// UI resources are static, so no list_changed notifications are needed.
	caps.Resources = &sdkmcp.ResourceCapabilities{ListChanged: false}

	s := &Server{
		name:    name,
		version: version,
		tools:   make(map[string]*toolEntry),
	}
	s.sdk = sdkmcp.NewServer(
		&sdkmcp.Implementation{Name: name, Version: version},
		&sdkmcp.ServerOptions{Capabilities: caps},
	)
	// The first middleware runs first: auth identity, then initialize metadata,
	// then admin visibility/guard (which needs the identity in context).
	s.sdk.AddReceivingMiddleware(s.authMiddleware, s.metaMiddleware, s.adminGuardMiddleware)
	return s
}

// RegisterTool registers (or replaces) a tool.
func (s *Server) RegisterTool(tool Tool, handler ToolHandler) {
	s.mu.Lock()
	s.tools[tool.Name] = &toolEntry{tool: tool, handler: handler}
	s.mu.Unlock()

	s.sdk.AddTool(&sdkmcp.Tool{
		Name:        tool.Name,
		Description: tool.Description,
		InputSchema: normalizeInputSchema(tool.Name, tool.InputSchema),
		Meta:        sdkmcp.Meta(tool.Meta),
	}, s.makeSDKHandler(tool, handler))
}

// UnregisterTool removes a tool.
func (s *Server) UnregisterTool(name string) bool {
	s.mu.Lock()
	_, ok := s.tools[name]
	if ok {
		delete(s.tools, name)
	}
	s.mu.Unlock()
	if ok {
		s.sdk.RemoveTools(name)
	}
	return ok
}

// SetMetaProvider registers a callback that supplies the server name and the
// MCP initialize instructions. It is invoked per initialize/discover request
// so that configuration hot-reloads reach new sessions.
func (s *Server) SetMetaProvider(fn func() (name, instructions string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.metaFn = fn
}

// makeSDKHandler adapts an adb-link tool handler to the SDK's low-level
// handler contract while preserving the previous result shape:
// JSON text content, isError for failures, and structuredContent for UI tools.
func (s *Server) makeSDKHandler(tool Tool, handler ToolHandler) sdkmcp.ToolHandler {
	return func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		args := make(map[string]any)
		if req != nil && req.Params != nil && len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return errorResult("invalid arguments: " + err.Error()), nil
			}
		}

		out, err := handler(ctx, args)
		if err != nil {
			return errorResult("Error: " + err.Error()), nil
		}

		res := &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: out}},
		}
		// Only UI-rendering tools (resourceUri binding) emit structuredContent;
		// visibility-only admin metadata must not change the result shape.
		if uri := uiResourceURI(tool.Meta); uri != "" {
			// Echo the binding on the result too; spec hosts read tools/list,
			// but some clients only inspect the tool result.
			res.Meta = sdkmcp.Meta{"ui": map[string]any{"resourceUri": uri}}
			var structured any
			if json.Unmarshal([]byte(out), &structured) == nil {
				// MCP requires structuredContent to be a JSON object; arrays
				// break hosts that validate the result shape.
				if _, isObject := structured.(map[string]any); isObject {
					res.StructuredContent = structured
				}
			}
		}
		return res, nil
	}
}

// uiResourceURI extracts the MCP Apps resource binding from tool metadata.
func uiResourceURI(meta map[string]any) string {
	ui, ok := meta["ui"].(map[string]any)
	if !ok {
		return ""
	}
	uri, _ := ui["resourceUri"].(string)
	return uri
}

// SetAdminChecker wires the admin authorization predicate used by the
// visibility middleware. When unset every caller is treated as non-admin.
func (s *Server) SetAdminChecker(fn func(userName string) bool) {
	s.mu.Lock()
	s.adminFn = fn
	s.mu.Unlock()
}

func (s *Server) isAdmin(userName string) bool {
	s.mu.RLock()
	fn := s.adminFn
	s.mu.RUnlock()
	return fn != nil && fn(userName)
}

func (s *Server) toolAdminOnly(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.tools[name]
	return ok && e.tool.AdminOnly
}

// adminGuardMiddleware hides AdminOnly tools from non-admin tools/list results
// and rejects non-admin tools/call requests for them. The guard is server-side
// enforcement; `_meta.ui.visibility` on the tools is the declarative layer for
// spec-compliant Apps hosts.
func (s *Server) adminGuardMiddleware(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
	return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
		admin := s.isAdmin(models.AuthUserNameFromContext(ctx))
		switch method {
		case "tools/list":
			res, err := next(ctx, method, req)
			if err != nil {
				return res, err
			}
			list, ok := res.(*sdkmcp.ListToolsResult)
			if !ok {
				return res, nil
			}
			// Results depend on the caller identity; never cache publicly.
			list.CacheScope = "private"
			if admin {
				return list, nil
			}
			filtered := make([]*sdkmcp.Tool, 0, len(list.Tools))
			for _, t := range list.Tools {
				if t == nil || !s.toolAdminOnly(t.Name) {
					filtered = append(filtered, t)
				}
			}
			list.Tools = filtered
			return list, nil
		case "tools/call":
			// Receiving middleware sees the raw (not yet unmarshaled) params.
			name := ""
			switch p := req.GetParams().(type) {
			case *sdkmcp.CallToolParamsRaw:
				if p != nil {
					name = p.Name
				}
			case *sdkmcp.CallToolParams:
				if p != nil {
					name = p.Name
				}
			}
			if name != "" && !admin && s.toolAdminOnly(name) {
				return errorResult("Error: forbidden: admin privileges required"), nil
			}
		}
		return next(ctx, method, req)
	}
}

// normalizeInputSchema guarantees the object schema required by the SDK. A
// missing or malformed schema would otherwise panic in Server.AddTool.
func normalizeInputSchema(name string, schema map[string]any) map[string]any {
	if schema == nil {
		return map[string]any{"type": "object"}
	}
	if schema["type"] == "object" {
		return schema
	}
	slog.Warn("tool input schema is not an object; using empty object schema", "tool", name)
	return map[string]any{"type": "object"}
}

func errorResult(msg string) *sdkmcp.CallToolResult {
	return &sdkmcp.CallToolResult{
		IsError: true,
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: msg}},
	}
}

// authMiddleware applies the stdio identity fallback. HTTP requests already
// carry the authenticated user in the context set by the API middleware.
func (s *Server) authMiddleware(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
	return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
		// GetExtra is nil only for stdio transports; an unauthenticated HTTP
		// request has a non-nil Extra with an empty header.
		if req.GetExtra() == nil && models.AuthUserNameFromContext(ctx) == "" {
			ctx = models.WithAuthUser(ctx, &models.AuthUser{Name: "mcp_stdio_user"})
		}
		return next(ctx, method, req)
	}
}

// metaMiddleware overrides the initialize/discover results with live server
// metadata. It replaces ServerInfo instead of mutating it: the SDK reuses a
// single *Implementation across sessions.
func (s *Server) metaMiddleware(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
	return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
		res, err := next(ctx, method, req)
		if err != nil {
			return res, err
		}

		s.mu.RLock()
		fn := s.metaFn
		s.mu.RUnlock()
		if fn == nil {
			return res, nil
		}
		name, instructions := fn()
		if name == "" {
			name = s.name
		}

		switch r := res.(type) {
		case *sdkmcp.InitializeResult:
			r.Instructions = instructions
			r.ServerInfo = &sdkmcp.Implementation{Name: name, Version: s.version}
		case *sdkmcp.DiscoverResult:
			r.Instructions = instructions
			// Clients on protocol 2026-07-28 read serverInfo from _meta
			// instead of the initialize result.
			meta := r.GetMeta()
			if meta == nil {
				meta = sdkmcp.Meta{}
			}
			meta[sdkmcp.MetaKeyServerInfo] = &sdkmcp.Implementation{Name: name, Version: s.version}
			r.SetMeta(meta)
		}
		return res, nil
	}
}
