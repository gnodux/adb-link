package mcp

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectTestClient(t *testing.T, srv *Server) *sdkmcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	serverTransport, clientTransport := sdkmcp.NewInMemoryTransports()
	go func() {
		_ = srv.sdk.Run(ctx, serverTransport)
	}()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		cancel()
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		cancel()
	})
	return session
}

func TestInitializeUsesLiveMeta(t *testing.T) {
	srv := NewServer("adb-link", "9.9.9")
	srv.SetMetaProvider(func() (string, string) {
		return "adb-link-prod", "# adb-link-prod\n...instructions..."
	})
	session := connectTestClient(t, srv)

	res := session.InitializeResult()
	if res == nil {
		t.Fatal("missing initialize result")
	}
	if res.ProtocolVersion == "" {
		t.Fatal("empty protocol version")
	}
	if res.ServerInfo == nil || res.ServerInfo.Name != "adb-link-prod" {
		t.Fatalf("serverInfo = %+v", res.ServerInfo)
	}
	if res.Instructions != "# adb-link-prod\n...instructions..." {
		t.Fatalf("instructions = %q", res.Instructions)
	}
	if res.Capabilities == nil || res.Capabilities.Extensions[UIExtension] == nil {
		t.Fatalf("ui extension not advertised: %+v", res.Capabilities)
	}
	if res.Capabilities.Resources == nil {
		t.Fatal("resources capability missing")
	}
}

func TestInitializeMetaIsPerSession(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	var n atomic.Int32
	srv.SetMetaProvider(func() (string, string) {
		i := n.Add(1)
		if i == 1 {
			return "first", "first-instructions"
		}
		return "second", "second-instructions"
	})

	first := connectTestClient(t, srv)
	if got := first.InitializeResult().ServerInfo.Name; got != "first" {
		t.Fatalf("first name = %q", got)
	}

	second := connectTestClient(t, srv)
	if got := second.InitializeResult().ServerInfo.Name; got != "second" {
		t.Fatalf("second name = %q", got)
	}
	// The first session's result must not have been mutated via the shared
	// SDK implementation pointer.
	if got := first.InitializeResult().ServerInfo.Name; got != "first" {
		t.Fatalf("first name mutated to %q", got)
	}
}

func TestToolsListAndUIMeta(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	srv.RegisterTool(Tool{
		Name:        "list_datasources",
		Description: "list",
		InputSchema: schemaObject(nil, nil),
		Meta:        uiMeta("ui://adb-link/datasources.html"),
	}, func(context.Context, map[string]any) (string, error) { return `[]`, nil })

	session := connectTestClient(t, srv)
	res, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(res.Tools) != 1 {
		t.Fatalf("tools = %d", len(res.Tools))
	}
	tool := res.Tools[0]
	ui, ok := tool.Meta["ui"].(map[string]any)
	if !ok || ui["resourceUri"] != "ui://adb-link/datasources.html" {
		t.Fatalf("tool _meta = %#v", tool.Meta)
	}
}

func TestCallToolTextStructuredAndError(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	srv.RegisterTool(Tool{
		Name:        "plain",
		InputSchema: schemaObject(nil, nil),
	}, func(context.Context, map[string]any) (string, error) {
		return `{"ok":true}`, nil
	})
	srv.RegisterTool(Tool{
		Name:        "ui_tool",
		InputSchema: schemaObject(nil, nil),
		Meta:        uiMeta("ui://adb-link/query-result.html"),
	}, func(context.Context, map[string]any) (string, error) {
		return `{"columns":[],"rows":[]}`, nil
	})
	srv.RegisterTool(Tool{
		Name:        "boom",
		InputSchema: schemaObject(nil, nil),
	}, func(context.Context, map[string]any) (string, error) {
		return "", errors.New("boom")
	})

	session := connectTestClient(t, srv)
	ctx := context.Background()

	plain, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "plain"})
	if err != nil {
		t.Fatalf("plain: %v", err)
	}
	if plain.IsError || plain.StructuredContent != nil {
		t.Fatalf("plain result = %+v", plain)
	}
	if _, hasUI := plain.Meta["ui"]; hasUI {
		t.Fatalf("plain result must not carry ui meta: %#v", plain.Meta)
	}
	if text := textContent(t, plain); text != `{"ok":true}` {
		t.Fatalf("plain text = %q", text)
	}

	ui, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "ui_tool"})
	if err != nil {
		t.Fatalf("ui_tool: %v", err)
	}
	if ui.StructuredContent == nil {
		t.Fatal("missing structuredContent")
	}
	metaUI, ok := ui.Meta["ui"].(map[string]any)
	if !ok || metaUI["resourceUri"] != "ui://adb-link/query-result.html" {
		t.Fatalf("result _meta = %#v", ui.Meta)
	}
	if text := textContent(t, ui); !strings.Contains(text, `"columns"`) {
		t.Fatalf("text fallback missing: %q", text)
	}

	boom, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "boom"})
	if err != nil {
		t.Fatalf("boom: %v", err)
	}
	if !boom.IsError || !strings.Contains(textContent(t, boom), "Error: boom") {
		t.Fatalf("boom result = %+v", boom)
	}
}

func TestCallToolUnknown(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	session := connectTestClient(t, srv)
	if _, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "nope"}); err == nil {
		t.Fatal("expected error for unknown tool")
	}
}

func TestResourcesListAndRead(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	RegisterUIApps(srv)
	session := connectTestClient(t, srv)
	ctx := context.Background()

	list, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("list resources: %v", err)
	}
	if len(list.Resources) != len(uiApps) {
		t.Fatalf("resources = %d, want %d", len(list.Resources), len(uiApps))
	}

	for _, app := range uiApps {
		res, err := session.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: app.URI})
		if err != nil {
			t.Fatalf("read %s: %v", app.URI, err)
		}
		if len(res.Contents) != 1 {
			t.Fatalf("%s contents = %d", app.URI, len(res.Contents))
		}
		c := res.Contents[0]
		if c.MIMEType != UIAppMIMEType {
			t.Fatalf("%s mime = %q", app.URI, c.MIMEType)
		}
		if strings.Contains(c.Text, "/*@@STYLES@@*/") || strings.Contains(c.Text, "/*@@BRIDGE@@*/") {
			t.Fatalf("%s still contains inline tokens", app.URI)
		}
		ui, ok := c.Meta["ui"].(map[string]any)
		if !ok || ui["prefersBorder"] != true {
			t.Fatalf("%s meta = %#v", app.URI, c.Meta)
		}
		if !strings.Contains(c.Text, "<!DOCTYPE html>") {
			t.Fatalf("%s is not an HTML document", app.URI)
		}
		if !strings.Contains(c.Text, "appInfo") || !strings.Contains(c.Text, "availableDisplayModes") {
			t.Fatalf("%s is missing the ui/initialize fields", app.URI)
		}
		if strings.Contains(c.Text, `data-theme="dark"`) {
			t.Fatalf("%s must stay on the fixed light theme", app.URI)
		}
		if app.URI == "ui://adb-link/admin.html" {
			for _, want := range []string{
				"update_datasource",
				"update_tool",
				"<dialog",
				"backdrop-filter",
				`role="tablist"`,
				`data-tab-panel="datasources"`,
				`data-tab-panel="tools"`,
			} {
				if !strings.Contains(c.Text, want) {
					t.Errorf("admin app missing %q", want)
				}
			}
		}
	}
}

func TestUIToolStructuredContent(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	srv.RegisterTool(Tool{
		Name:        "execute_query",
		InputSchema: schemaObject(nil, nil),
		Meta:        uiMeta("ui://adb-link/query-result.html"),
	}, func(context.Context, map[string]any) (string, error) {
		return `{"columns":["id"],"rows":[[1]],"truncated":false}`, nil
	})
	session := connectTestClient(t, srv)
	res, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "execute_query"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	sc, ok := res.StructuredContent.(map[string]any)
	if !ok || sc["truncated"] != false {
		t.Fatalf("structuredContent = %#v", res.StructuredContent)
	}
	if text := textContent(t, res); !strings.Contains(text, `"columns"`) {
		t.Fatalf("text fallback = %q", text)
	}
}

func TestUIToolArrayStructuredContentOmitted(t *testing.T) {
	srv := NewServer("adb-link", "1.0.0")
	srv.RegisterTool(Tool{
		Name:        "ui_array",
		InputSchema: schemaObject(nil, nil),
		Meta:        uiMeta("ui://adb-link/datasources.html"),
	}, func(context.Context, map[string]any) (string, error) {
		return `[{"name":"a"}]`, nil
	})
	session := connectTestClient(t, srv)
	res, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "ui_array"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.StructuredContent != nil {
		t.Fatalf("array structuredContent must be omitted, got %#v", res.StructuredContent)
	}
	if text := textContent(t, res); !strings.Contains(text, `"name":"a"`) {
		t.Fatalf("text fallback = %q", text)
	}
}

func textContent(t *testing.T, res *sdkmcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("empty content")
	}
	text, ok := res.Content[0].(*sdkmcp.TextContent)
	if !ok {
		t.Fatalf("content type = %T", res.Content[0])
	}
	return text.Text
}
