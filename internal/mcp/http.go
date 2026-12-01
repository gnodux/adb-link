package mcp

import (
	"log/slog"
	"net/http"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// HTTPHandler returns the streamable HTTP transport for the MCP server.
//
// It runs in stateless mode (matching the previous behavior: no session store,
// GET/DELETE return 405) and answers POSTs with a single JSON object.
func (s *Server) HTTPHandler() http.Handler {
	h := sdkmcp.NewStreamableHTTPHandler(
		func(*http.Request) *sdkmcp.Server { return s.sdk },
		&sdkmcp.StreamableHTTPOptions{
			Stateless:    true,
			JSONResponse: true,
			// The server is commonly reached through a local reverse proxy with
			// a public Host header. Access control is enforced by BearerAuth
			// before this handler runs, so the loopback DNS-rebinding guard is
			// counterproductive here.
			DisableLocalhostProtection: true,
			Logger:                     slog.Default(),
		},
	)
	return normalizeMCPHeaders(h)
}

// normalizeMCPHeaders fills in the headers required by the SDK transport so
// that simple JSON-RPC POSTs (including the README curl examples) keep working.
func normalizeMCPHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if r.Header.Get("Content-Type") == "" {
				r.Header.Set("Content-Type", "application/json")
			}
			accept := r.Header.Get("Accept")
			if !strings.Contains(accept, "application/json") ||
				!strings.Contains(accept, "text/event-stream") {
				r.Header.Set("Accept", "application/json, text/event-stream")
			}
		}
		next.ServeHTTP(w, r)
	})
}
