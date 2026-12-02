package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gnodux/adb-link/internal/api"
	"github.com/gnodux/adb-link/internal/config"
	"github.com/gnodux/adb-link/internal/services"
)

func registerAdminFixtures(srv *Server, calls *int32counter) {
	srv.RegisterTool(Tool{
		Name:        "admin_tool",
		Description: "admin only",
		InputSchema: schemaObject(nil, nil),
		AdminOnly:   true,
		AppOnly:     true,
		Meta:        appOnlyMeta(),
	}, func(context.Context, map[string]any) (string, error) {
		calls.add(1)
		return `{"ok":true}`, nil
	})
	srv.RegisterTool(Tool{
		Name:        "open_tool",
		Description: "admin entry",
		InputSchema: schemaObject(nil, nil),
		AdminOnly:   true,
		Meta:        uiMeta("ui://adb-link/admin.html"),
	}, func(context.Context, map[string]any) (string, error) {
		calls.add(1)
		return `{"success":true}`, nil
	})
	srv.RegisterTool(Tool{
		Name:        "plain_tool",
		InputSchema: schemaObject(nil, nil),
	}, func(context.Context, map[string]any) (string, error) {
		return `{"ok":true}`, nil
	})
}

type int32counter struct {
	mu sync.Mutex
	n  int
}

func (c *int32counter) add(d int) { c.mu.Lock(); c.n += d; c.mu.Unlock() }
func (c *int32counter) get() int  { c.mu.Lock(); defer c.mu.Unlock(); return c.n }

func toolNames(t *testing.T, body string) []string {
	t.Helper()
	var envelope struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &envelope); err != nil {
		t.Fatalf("invalid JSON-RPC response: %v (%s)", err, body)
	}
	names := make([]string, 0, len(envelope.Result.Tools))
	for _, tool := range envelope.Result.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestAdminGuard_StdioIdentity(t *testing.T) {
	var calls int32counter
	var seen []string
	var mu sync.Mutex

	srv := NewServer("adb-link", "1.0.0")
	srv.SetAdminChecker(func(userName string) bool {
		mu.Lock()
		seen = append(seen, userName)
		mu.Unlock()
		return false
	})
	registerAdminFixtures(srv, &calls)

	session := connectTestClient(t, srv)
	res, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	if got := strings.Join(names, ","); got != "plain_tool" {
		t.Fatalf("non-admin tools = %v, want [plain_tool]", names)
	}
	if res.CacheScope != "private" {
		t.Errorf("cacheScope = %q, want private", res.CacheScope)
	}

	call, err := session.CallTool(context.Background(), toolCall("admin_tool"))
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !call.IsError || !strings.Contains(textOf(call), "forbidden") {
		t.Fatalf("expected forbidden isError, got %+v", call)
	}
	if calls.get() != 0 {
		t.Error("handler ran despite the admin guard")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 || seen[0] != "mcp_stdio_user" {
		t.Errorf("admin checker saw %v, want mcp_stdio_user", seen)
	}
}

func TestAdminGuard_AdminSeesAndCalls(t *testing.T) {
	var calls int32counter
	srv := NewServer("adb-link", "1.0.0")
	srv.SetAdminChecker(func(userName string) bool { return true })
	registerAdminFixtures(srv, &calls)

	session := connectTestClient(t, srv)
	res, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(res.Tools) != 3 {
		t.Fatalf("admin tools = %d, want 3", len(res.Tools))
	}
	found := false
	for _, tool := range res.Tools {
		if tool.Name == "admin_tool" {
			ui, _ := tool.Meta["ui"].(map[string]any)
			vis, _ := ui["visibility"].([]any)
			if len(vis) != 1 || vis[0] != "app" {
				t.Errorf("admin_tool visibility = %#v", tool.Meta)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("admin_tool missing from admin list")
	}

	call, err := session.CallTool(context.Background(), toolCall("admin_tool"))
	if err != nil {
		t.Fatalf("call admin_tool: %v", err)
	}
	if call.IsError {
		t.Fatalf("admin call failed: %s", textOf(call))
	}
	if call.StructuredContent != nil {
		t.Error("visibility-only tool must not emit structuredContent")
	}
	if _, hasUI := call.Meta["ui"]; hasUI {
		t.Errorf("visibility-only tool must not emit ui meta: %#v", call.Meta)
	}

	open, err := session.CallTool(context.Background(), toolCall("open_tool"))
	if err != nil {
		t.Fatalf("call open_tool: %v", err)
	}
	if open.IsError || open.StructuredContent == nil {
		t.Errorf("resourceUri tool should emit structuredContent, got %+v", open)
	}
	if calls.get() != 2 {
		t.Errorf("handler calls = %d, want 2", calls.get())
	}
}

func toolCall(name string) *sdkmcp.CallToolParams {
	return &sdkmcp.CallToolParams{Name: name}
}

func textOf(res *sdkmcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	var b strings.Builder
	for _, content := range res.Content {
		if text, ok := content.(*sdkmcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

func TestToolSnapshot_ExcludesAdminAndAppOnly(t *testing.T) {
	var calls int32counter
	srv := NewServer("adb-link", "1.0.0")
	registerAdminFixtures(srv, &calls)

	snap := srv.ToolSnapshot()
	if len(snap) != 1 || snap[0].Name != "plain_tool" {
		names := make([]string, 0, len(snap))
		for _, tool := range snap {
			names = append(names, tool.Name)
		}
		t.Fatalf("snapshot tools = %v, want [plain_tool]", names)
	}

	_, instructions := ComposeInstructions(nil, "1.0.0", nil, snap)
	for _, hidden := range []string{"admin_tool", "open_tool"} {
		if strings.Contains(instructions, hidden) {
			t.Errorf("instructions must not list %s", hidden)
		}
	}
	if !strings.Contains(instructions, "open_datasource_admin") {
		t.Error("usage note should point administrators at the console entry")
	}
}

func TestPreviewHost_HasAdminMocks(t *testing.T) {
	path := filepath.Join("..", "..", "scripts", "mcp-apps-preview", "host.js")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("preview host not present: %v", err)
	}
	body := string(raw)
	for _, want := range []string{
		"admin.html",
		"list_datasources_admin",
		"list_tools_admin",
		"register_datasource",
		"update_datasource",
		"unregister_datasource",
		"register_tool",
		"update_tool",
		"unregister_tool",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("preview host missing %q", want)
		}
	}
}

func TestUpdateTools_AdminVisibility(t *testing.T) {
	dir := t.TempDir()
	c := services.NewContainer(&config.Settings{ConfigDir: dir, LogDir: dir, AsyncQueryTTL: 3600})

	adminSrv := NewServer("adb-link", "1.0.0")
	adminSrv.SetAdminChecker(func(string) bool { return true })
	RegisterCoreTools(adminSrv, c)
	adminSession := connectTestClient(t, adminSrv)
	adminList, err := adminSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("admin list: %v", err)
	}
	names := make(map[string]bool)
	for _, tool := range adminList.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"update_datasource", "update_tool"} {
		if !names[want] {
			t.Errorf("admin is missing %s", want)
		}
	}
	call, err := adminSession.CallTool(context.Background(), &sdkmcp.CallToolParams{
		Name: "update_tool",
		Arguments: map[string]any{
			"name": "missing", "description": "", "datasource": "missing",
			"template": "SELECT 1", "input_schema": map[string]any{"type": "object"},
		},
	})
	if err != nil {
		t.Fatalf("admin update call: %v", err)
	}
	if strings.Contains(textOf(call), "forbidden") {
		t.Errorf("admin update tool should be callable, got %s", textOf(call))
	}

	viewerSrv := NewServer("adb-link", "1.0.0")
	viewerSrv.SetAdminChecker(func(string) bool { return false })
	RegisterCoreTools(viewerSrv, c)
	viewerSession := connectTestClient(t, viewerSrv)
	viewerList, err := viewerSession.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("viewer list: %v", err)
	}
	for _, tool := range viewerList.Tools {
		if tool.Name == "update_datasource" || tool.Name == "update_tool" {
			t.Errorf("non-admin sees %s", tool.Name)
		}
	}
	forbidden, err := viewerSession.CallTool(context.Background(), toolCall("update_datasource"))
	if err != nil {
		t.Fatalf("viewer update call: %v", err)
	}
	if !forbidden.IsError || !strings.Contains(textOf(forbidden), "forbidden") {
		t.Errorf("viewer update should be forbidden: %+v", forbidden)
	}

	for _, tool := range adminSrv.ToolSnapshot() {
		if tool.Name == "update_datasource" || tool.Name == "update_tool" {
			t.Errorf("model snapshot must exclude %s", tool.Name)
		}
	}
}

func TestAdminGuard_HTTPWithRealIdentities(t *testing.T) {
	dir := t.TempDir()
	users := `
kind: users
users:
  - name: admin
    api_key: admin-key
  - name: viewer
    api_key: viewer-key
`
	perm := `
kind: permission
users: [admin]
admin: true
`
	if err := os.WriteFile(filepath.Join(dir, "users.yaml"), []byte(users), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "permission.yaml"), []byte(perm), 0o600); err != nil {
		t.Fatal(err)
	}

	c := services.NewContainer(&config.Settings{ConfigDir: dir, LogDir: dir, AsyncQueryTTL: 3600})
	var calls int32counter
	srv := NewServer("adb-link", "1.0.0")
	srv.SetAdminChecker(c.PermissionService.IsAdmin)
	registerAdminFixtures(srv, &calls)

	handler := api.NewRouterWithMCP(c, srv.HTTPHandler())
	post := func(key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	listBody := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

	viewer := post("viewer-key", listBody)
	if viewer.Code != http.StatusOK {
		t.Fatalf("viewer status = %d body=%s", viewer.Code, viewer.Body.String())
	}
	viewerNames := toolNames(t, viewer.Body.String())
	if strings.Join(viewerNames, ",") != "plain_tool" {
		t.Fatalf("viewer tools = %v, want [plain_tool]", viewerNames)
	}
	if !strings.Contains(viewer.Body.String(), `"private"`) {
		t.Errorf("viewer response must mark cacheScope private: %s", viewer.Body.String())
	}

	admin := post("admin-key", listBody)
	adminNames := toolNames(t, admin.Body.String())
	if len(adminNames) != 3 {
		t.Fatalf("admin tools = %v, want 3", adminNames)
	}
	if !strings.Contains(admin.Body.String(), `"visibility":["app"]`) {
		t.Errorf("admin list should expose app visibility meta: %s", admin.Body.String())
	}

	callBody := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"admin_tool","arguments":{}}}`
	forbidden := post("viewer-key", callBody)
	if !strings.Contains(forbidden.Body.String(), `"isError":true`) {
		t.Fatalf("viewer call should be rejected: %s", forbidden.Body.String())
	}
	allowed := post("admin-key", callBody)
	if strings.Contains(allowed.Body.String(), `"isError":true`) {
		t.Fatalf("admin call should succeed: %s", allowed.Body.String())
	}
	if calls.get() != 1 {
		t.Errorf("handler calls = %d, want 1", calls.get())
	}
}
