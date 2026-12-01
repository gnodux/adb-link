package mcp

import (
	"context"
	"log/slog"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// uiApp describes one MCP Apps page served as a ui:// resource.
type uiApp struct {
	URI         string
	File        string
	Name        string
	Description string
}

// uiApps binds the HTML pages to the tools that render them. The URI values
// must match the `_meta.ui.resourceUri` set on the tools in tools.go.
var uiApps = []uiApp{
	{
		URI:         "ui://adb-link/datasources.html",
		File:        "ui/datasources.html",
		Name:        "adb-link datasources",
		Description: "Datasource cards rendered by list_datasources",
	},
	{
		URI:         "ui://adb-link/query-result.html",
		File:        "ui/query-result.html",
		Name:        "adb-link query result",
		Description: "Paginated query results rendered by execute_query",
	},
	{
		URI:         "ui://adb-link/explain-plan.html",
		File:        "ui/explain-plan.html",
		Name:        "adb-link explain plan",
		Description: "Execution plan tree with risk highlighting rendered by explain_query",
	},
	{
		URI:         "ui://adb-link/admin.html",
		File:        "ui/admin.html",
		Name:        "adb-link datasource admin",
		Description: "Datasource and tool management rendered by open_datasource_admin",
	},
}

// uiMeta returns the tool `_meta` binding a tool to a UI resource.
func uiMeta(resourceURI string) map[string]any {
	return map[string]any{"ui": map[string]any{"resourceUri": resourceURI}}
}

// appOnlyMeta marks a tool as callable only from an MCP App. Spec-compliant
// hosts hide these tools from the model; non-admin callers never see them in
// tools/list thanks to the server-side guard.
func appOnlyMeta() map[string]any {
	return map[string]any{"ui": map[string]any{"visibility": []string{"app"}}}
}

// uiResourceMeta returns the resource-level `_meta` advertised by MCP Apps.
// The empty CSP lists keep the default restrictive policy (inline script and
// style only, no external origins).
func uiResourceMeta() sdkmcp.Meta {
	return sdkmcp.Meta{
		"ui": map[string]any{
			"prefersBorder": true,
			"csp": map[string]any{
				"connectDomains":  []string{},
				"resourceDomains": []string{},
			},
		},
	}
}

// RegisterUIApps registers the MCP Apps HTML resources with the server.
// The pages are inlined once and served as static resources.
func RegisterUIApps(s *Server) {
	pages, err := renderedUI()
	if err != nil {
		slog.Error("failed to render MCP Apps resources", "err", err)
		return
	}
	for _, app := range uiApps {
		html := pages[app.URI]
		if html == "" {
			slog.Warn("MCP App page missing from bundle", "uri", app.URI)
			continue
		}
		app := app
		s.sdk.AddResource(&sdkmcp.Resource{
			URI:         app.URI,
			Name:        app.Name,
			Description: app.Description,
			MIMEType:    UIAppMIMEType,
			Meta:        uiResourceMeta(),
		}, func(_ context.Context, req *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
			uri := app.URI
			if req != nil && req.Params != nil && req.Params.URI != "" {
				uri = req.Params.URI
			}
			return &sdkmcp.ReadResourceResult{
				Contents: []*sdkmcp.ResourceContents{{
					URI:      uri,
					MIMEType: UIAppMIMEType,
					Text:     html,
					Meta:     uiResourceMeta(),
				}},
			}, nil
		})
	}
}
