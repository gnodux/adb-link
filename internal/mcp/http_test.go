package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func postMCP(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTPInitializeWithoutAcceptHeader(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	h := srv.HTTPHandler()

	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}`
	rec := postMCP(t, h, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}
	trimmed := strings.TrimSpace(rec.Body.String())
	if strings.HasPrefix(trimmed, "[") {
		t.Fatalf("expected single JSON object, got %s", trimmed)
	}
	var envelope map[string]any
	if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, trimmed)
	}
	if envelope["result"] == nil {
		t.Fatalf("missing result: %s", trimmed)
	}
}

func TestHTTPToolsListWithoutInitialize(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	srv.RegisterTool(Tool{Name: "ping_tool", InputSchema: schemaObject(nil, nil)},
		func(_ context.Context, _ map[string]any) (string, error) { return "pong", nil })
	h := srv.HTTPHandler()

	rec := postMCP(t, h, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "ping_tool") {
		t.Fatalf("tools missing: %s", rec.Body.String())
	}
}

func TestHTTPGetMethodNotAllowed(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	rec := httptest.NewRecorder()
	srv.HTTPHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", rec.Code)
	}
}

// Registering a tool inside a tools/call must not turn the JSON response into
// a batch containing a list_changed notification.
func TestHTTPToolRegistrationKeepsSingleResponse(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	srv.RegisterTool(Tool{Name: "spawn", InputSchema: schemaObject(nil, nil)},
		func(context.Context, map[string]any) (string, error) {
			srv.RegisterTool(Tool{Name: "spawned", InputSchema: schemaObject(nil, nil)},
				func(context.Context, map[string]any) (string, error) { return "ok", nil })
			return `{"ok":true}`, nil
		})

	rec := postMCP(t, srv.HTTPHandler(),
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"spawn","arguments":{}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	trimmed := strings.TrimSpace(rec.Body.String())
	if strings.HasPrefix(trimmed, "[") {
		t.Fatalf("response became a batch: %s", trimmed)
	}
	var envelope struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, trimmed)
	}
	if len(envelope.Result.Content) == 0 || !strings.Contains(envelope.Result.Content[0].Text, `"ok":true`) {
		t.Fatalf("unexpected body: %s", trimmed)
	}
}
