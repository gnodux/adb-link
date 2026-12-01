package mcp

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gnodux/adb-link/internal/models"
)

// DefaultServerName is the MCP serverInfo.name used when no "server:" block
// configures a custom name.
const DefaultServerName = "adb-link"

const defaultDescription = "Universal database gateway exposing MCP tools for querying multiple database types through a unified interface."

// ToolSnapshot returns a copy of the registered tools sorted by name so that
// generated instructions are stable across calls.
func (s *Server) ToolSnapshot() []Tool {
	s.mu.RLock()
	tools := make([]Tool, 0, len(s.tools))
	for _, e := range s.tools {
		// Admin-only and app-only tools never appear in model-facing
		// instructions, regardless of who initializes the session.
		if e.tool.AdminOnly || e.tool.AppOnly {
			continue
		}
		tools = append(tools, e.tool)
	}
	s.mu.RUnlock()
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	return tools
}

// ComposeInstructions builds the MCP initialize server name and instructions
// from the configured server metadata plus the live capability surface
// (datasource catalog, tool inventory and usage conventions).
func ComposeInstructions(meta *models.ServerMeta, version string, datasources []models.DatasourceInfo, tools []Tool) (string, string) {
	name := DefaultServerName
	title, description, environment, role, intro, notes := "", "", "", "", "", ""
	if meta != nil {
		if v := strings.TrimSpace(meta.Name); v != "" {
			name = v
		}
		title = strings.TrimSpace(meta.Title)
		description = strings.TrimSpace(meta.Description)
		environment = strings.TrimSpace(meta.Environment)
		role = strings.TrimSpace(meta.Role)
		intro = strings.TrimSpace(meta.Intro)
		notes = strings.TrimSpace(meta.Instructions)
	}
	if description == "" {
		description = defaultDescription
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s — MCP database gateway\n\n", name)
	if title != "" {
		fmt.Fprintf(&b, "%s\n\n", title)
	}
	fmt.Fprintf(&b, "%s\n", description)
	if intro != "" {
		fmt.Fprintf(&b, "\n%s\n", intro)
	}

	b.WriteString("\n")
	if environment != "" {
		fmt.Fprintf(&b, "- Environment: %s\n", environment)
	}
	if role != "" {
		fmt.Fprintf(&b, "- Role: %s\n", role)
	}
	fmt.Fprintf(&b, "- Version: %s\n", version)

	if meta.CapabilitiesEnabled() {
		b.WriteString("\n## Datasources")
		if len(datasources) == 0 {
			b.WriteString("\nNo datasources configured yet.\n")
		} else {
			sorted := append([]models.DatasourceInfo(nil), datasources...)
			sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
			fmt.Fprintf(&b, " (%d)\n", len(sorted))
			for _, ds := range sorted {
				line := fmt.Sprintf("- %s (%s)", ds.Name, ds.Type)
				if d := strings.TrimSpace(ds.Description); d != "" {
					line += ": " + d
				}
				b.WriteString(line + "\n")
			}
		}

		sortedTools := append([]Tool(nil), tools...)
		sort.Slice(sortedTools, func(i, j int) bool { return sortedTools[i].Name < sortedTools[j].Name })
		fmt.Fprintf(&b, "\n## Tools (%d)\n", len(sortedTools))
		if len(sortedTools) == 0 {
			b.WriteString("No tools registered.\n")
		}
		for _, t := range sortedTools {
			line := "- " + t.Name
			if d := strings.TrimSpace(t.Description); d != "" {
				line += ": " + d
			}
			b.WriteString(line + "\n")
		}

		b.WriteString("\n## Usage\n")
		b.WriteString("1. Call list_datasources first to discover available datasources.\n")
		b.WriteString("2. Access is enforced per API key; calling a denied datasource or tool returns an error.\n")
		b.WriteString("3. Inspect schema with get_schema or get_table_info before writing SQL.\n")
		b.WriteString("4. Prefer read-only queries; use the async tools for long-running work.\n")
		b.WriteString("5. Datasource/tool management is admin-only and app-only. Administrators open the console with open_datasource_admin from an MCP Apps host; the model must not handle credentials.\n")
	}

	if notes != "" {
		fmt.Fprintf(&b, "\n## Instance notes\n%s\n", notes)
	}

	return name, strings.TrimRight(b.String(), "\n")
}
