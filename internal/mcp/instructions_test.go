package mcp

import (
	"strings"
	"testing"

	"github.com/gnodux/adb-link/internal/models"
)

func TestComposeInstructions_FullMetadata(t *testing.T) {
	include := true
	meta := &models.ServerMeta{
		Name:                "adb-link-prod",
		Title:               "prod gateway",
		Description:         "DESC",
		Environment:         "ENV",
		Role:                "ROLE",
		Intro:               "INTRO",
		Instructions:        "NOTES",
		IncludeCapabilities: &include,
	}
	datasources := []models.DatasourceInfo{
		{Name: "pg1", Type: models.DatabaseTypePostgreSQL, Description: "main"},
		{Name: "es1", Type: models.DatabaseTypeElasticsearch},
	}
	tools := []Tool{
		{Name: "list_datasources", Description: "List"},
		{Name: "execute_query", Description: "Run SQL"},
	}

	name, text := ComposeInstructions(meta, "1.0.16", datasources, tools)
	if name != "adb-link-prod" {
		t.Fatalf("name = %q", name)
	}
	for _, want := range []string{
		"# adb-link-prod",
		"prod gateway",
		"DESC",
		"INTRO",
		"- Environment: ENV",
		"- Role: ROLE",
		"- Version: 1.0.16",
		"## Datasources (2)",
		"- es1 (elasticsearch)",
		"- pg1 (postgresql): main",
		"## Tools (2)",
		"- execute_query: Run SQL",
		"- list_datasources: List",
		"## Usage",
		"## Instance notes",
		"NOTES",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("instructions missing %q\n---\n%s", want, text)
		}
	}
	// Tools are sorted by name: execute_query before list_datasources.
	if strings.Index(text, "- execute_query") > strings.Index(text, "- list_datasources") {
		t.Errorf("tools not sorted by name:\n%s", text)
	}
}

func TestComposeInstructions_DefaultsWithoutMeta(t *testing.T) {
	name, text := ComposeInstructions(nil, "1.0.0", nil, nil)
	if name != DefaultServerName {
		t.Fatalf("name = %q, want %q", name, DefaultServerName)
	}
	for _, want := range []string{
		"# adb-link",
		defaultDescription,
		"## Datasources",
		"No datasources configured yet.",
		"## Tools (0)",
		"## Usage",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("instructions missing %q\n---\n%s", want, text)
		}
	}
	if strings.Contains(text, "- Environment:") || strings.Contains(text, "- Role:") {
		t.Errorf("unexpected environment/role lines:\n%s", text)
	}
	if strings.Contains(text, "## Instance notes") {
		t.Errorf("unexpected instance notes without instructions:\n%s", text)
	}
}

func TestComposeInstructions_IncludeCapabilitiesDisabled(t *testing.T) {
	include := false
	meta := &models.ServerMeta{
		Name:                "minimal",
		Description:         "DESC",
		Instructions:        "NOTES",
		IncludeCapabilities: &include,
	}
	name, text := ComposeInstructions(meta, "1.0.0", []models.DatasourceInfo{{Name: "pg1"}}, []Tool{{Name: "execute_query"}})
	if name != "minimal" {
		t.Fatalf("name = %q", name)
	}
	for _, absent := range []string{"## Datasources", "## Tools", "## Usage"} {
		if strings.Contains(text, absent) {
			t.Errorf("expected %q to be omitted\n---\n%s", absent, text)
		}
	}
	if !strings.Contains(text, "NOTES") || !strings.Contains(text, "DESC") {
		t.Errorf("configured content missing:\n%s", text)
	}
}

func TestToolSnapshot_SortedByName(t *testing.T) {
	srv := NewServer("test", "1.0.0")
	srv.RegisterTool(Tool{Name: "zeta"}, nil)
	srv.RegisterTool(Tool{Name: "alpha"}, nil)
	srv.RegisterTool(Tool{Name: "mu"}, nil)

	snap := srv.ToolSnapshot()
	if len(snap) != 3 {
		t.Fatalf("len = %d", len(snap))
	}
	want := []string{"alpha", "mu", "zeta"}
	for i, n := range want {
		if snap[i].Name != n {
			t.Fatalf("snap[%d] = %q, want %q", i, snap[i].Name, n)
		}
	}
}
