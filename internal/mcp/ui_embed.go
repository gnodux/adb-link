package mcp

import (
	"embed"
	"fmt"
	"strings"
	"sync"
)

//go:embed ui/datasources.html ui/query-result.html ui/explain-plan.html ui/admin.html ui/bridge.js ui/styles.css
var uiFS embed.FS

const (
	uiStylesToken = "/*@@STYLES@@*/"
	uiBridgeToken = "/*@@BRIDGE@@*/"
)

// renderedUI caches the fully inlined App pages. MCP Apps run under a default
// CSP that allows inline script/style but no external sources, so styles.css
// and bridge.js must be embedded into every page.
var renderedUI = sync.OnceValues(func() (map[string]string, error) {
	styles, err := uiFS.ReadFile("ui/styles.css")
	if err != nil {
		return nil, err
	}
	bridge, err := uiFS.ReadFile("ui/bridge.js")
	if err != nil {
		return nil, err
	}

	pages := make(map[string]string, len(uiApps))
	for _, app := range uiApps {
		raw, err := uiFS.ReadFile(app.File)
		if err != nil {
			return nil, err
		}
		html := strings.ReplaceAll(string(raw), uiStylesToken, string(styles))
		html = strings.ReplaceAll(html, uiBridgeToken, string(bridge))
		if strings.Contains(html, uiStylesToken) || strings.Contains(html, uiBridgeToken) {
			return nil, fmt.Errorf("%s: unresolved inline token", app.File)
		}
		pages[app.URI] = html
	}
	return pages, nil
})
