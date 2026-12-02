package services

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	_ "modernc.org/sqlite"

	"github.com/gnodux/adb-link/internal/apperr"
	"github.com/gnodux/adb-link/internal/config"
	"github.com/gnodux/adb-link/internal/models"
)

func newTestAdminService(t *testing.T) (*AdminService, *config.ConfigService, string, context.Context, context.Context) {
	t.Helper()
	dir := t.TempDir()
	cfgSvc := config.NewConfigService(&config.Settings{ConfigDir: dir})
	connSvc := NewConnectionService(cfgSvc)
	permSvc := NewPermissionService(
		map[string]*models.AuthUser{
			"admin":  {Name: "admin"},
			"viewer": {Name: "viewer"},
		},
		[]*models.PermissionConfig{
			{Users: []string{"admin"}, Admin: true},
			{Users: []string{"viewer"}, Rules: []models.PermissionRule{{Datasource: "*"}}},
		},
	)
	adminSvc := NewAdminService(cfgSvc, connSvc, permSvc)
	adminCtx := models.WithAuthUser(context.Background(), &models.AuthUser{Name: "admin"})
	viewerCtx := models.WithAuthUser(context.Background(), &models.AuthUser{Name: "viewer"})
	return adminSvc, cfgSvc, dir, adminCtx, viewerCtx
}

func sqliteConfig(t *testing.T, name string) *models.DatasourceConfig {
	t.Helper()
	return &models.DatasourceConfig{
		Name: name,
		Type: models.DatabaseTypeSQLite,
		Connection: models.ConnectionConfig{
			Path: filepath.Join(t.TempDir(), name+".db"),
		},
	}
}

func TestAdminService_RequireAdmin(t *testing.T) {
	adminSvc, _, _, adminCtx, viewerCtx := newTestAdminService(t)
	if err := adminSvc.RequireAdmin(adminCtx); err != nil {
		t.Fatalf("admin should pass: %v", err)
	}
	err := adminSvc.RequireAdmin(viewerCtx)
	if ae := apperr.As(err); ae == nil || ae.Status != 403 {
		t.Fatalf("viewer: got %v, want 403 apperr", err)
	}
	if err := adminSvc.RequireAdmin(context.Background()); err == nil {
		t.Fatal("anonymous identity must be rejected when users exist")
	}
}

func TestAdminService_RegisterDatasource(t *testing.T) {
	adminSvc, cfgSvc, dir, adminCtx, viewerCtx := newTestAdminService(t)
	cfg := sqliteConfig(t, "shop")

	if _, err := adminSvc.RegisterDatasource(viewerCtx, cfg); apperr.As(err) == nil || apperr.As(err).Status != 403 {
		t.Fatalf("viewer register: got %v, want 403", err)
	}

	path, err := adminSvc.RegisterDatasource(adminCtx, cfg)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if !strings.HasPrefix(path, dir) {
		t.Errorf("persisted path %q not under config dir %q", path, dir)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("file perm = %o, want 600", perm)
	}
	if _, err := cfgSvc.GetDatasource("shop"); err != nil {
		t.Errorf("datasource not registered in snapshot: %v", err)
	}

	// Duplicate -> 409
	_, err = adminSvc.RegisterDatasource(adminCtx, sqliteConfig(t, "shop"))
	if ae := apperr.As(err); ae == nil || ae.Status != 409 {
		t.Fatalf("duplicate: got %v, want 409", err)
	}

	// Traversal name -> 400
	bad := sqliteConfig(t, "ok")
	bad.Name = "../escape"
	if _, err := adminSvc.RegisterDatasource(adminCtx, bad); apperr.As(err) == nil || apperr.As(err).Status != 400 {
		t.Fatalf("traversal: got %v, want 400", err)
	}
}

func TestAdminService_UnregisterDatasource(t *testing.T) {
	adminSvc, cfgSvc, _, adminCtx, viewerCtx := newTestAdminService(t)
	cfg := sqliteConfig(t, "gone")
	path, err := adminSvc.RegisterDatasource(adminCtx, cfg)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := adminSvc.UnregisterDatasource(viewerCtx, "gone"); apperr.As(err) == nil || apperr.As(err).Status != 403 {
		t.Fatalf("viewer unregister: got %v, want 403", err)
	}
	if err := adminSvc.UnregisterDatasource(adminCtx, "gone"); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("config file should be removed")
	}
	if _, err := cfgSvc.GetDatasource("gone"); err == nil {
		t.Error("datasource should be gone from snapshot")
	}
	if err := adminSvc.UnregisterDatasource(adminCtx, "gone"); apperr.As(err) == nil || apperr.As(err).Status != 404 {
		t.Fatalf("missing: got %v, want 404", err)
	}
}

func TestAdminService_RegisterDatasource_RedactsPassword(t *testing.T) {
	adminSvc, _, _, adminCtx, _ := newTestAdminService(t)
	cfg := &models.DatasourceConfig{
		Name: "unreachable",
		Type: models.DatabaseTypeMySQL,
		Connection: models.ConnectionConfig{
			Host:     "127.0.0.1",
			Port:     1,
			Username: "u",
			Password: "s3cr3t-pass",
		},
		Options: map[string]any{"connect_timeout": 0.2},
	}
	_, err := adminSvc.RegisterDatasource(adminCtx, cfg)
	if err == nil {
		t.Fatal("expected validation failure")
	}
	if ae := apperr.As(err); ae == nil || ae.Status != 400 {
		t.Fatalf("got %v, want 400", err)
	}
	if strings.Contains(err.Error(), "s3cr3t-pass") {
		t.Error("error leaks the password")
	}
}

func TestAdminService_PersistFailureLeavesSnapshotUntouched(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgSvc := config.NewConfigService(&config.Settings{ConfigDir: filepath.Join(blocker, "conf")})
	connSvc := NewConnectionService(cfgSvc)
	permSvc := NewPermissionService(nil, nil) // no users -> everyone admin
	adminSvc := NewAdminService(cfgSvc, connSvc, permSvc)
	ctx := context.Background()

	_, err := adminSvc.RegisterDatasource(ctx, sqliteConfig(t, "nofile"))
	if ae := apperr.As(err); ae == nil || ae.Status != 500 {
		t.Fatalf("got %v, want 500 persist failure", err)
	}
	if _, err := cfgSvc.GetDatasource("nofile"); err == nil {
		t.Error("snapshot must not contain a datasource whose persist failed")
	}
}

func TestAdminService_ToolLifecycle(t *testing.T) {
	adminSvc, cfgSvc, _, adminCtx, viewerCtx := newTestAdminService(t)
	if _, err := adminSvc.RegisterDatasource(adminCtx, sqliteConfig(t, "shop")); err != nil {
		t.Fatalf("seed datasource: %v", err)
	}

	tool := &models.ToolConfig{
		Name:        "query_orders",
		Datasource:  "shop",
		Template:    "SELECT 1",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}

	if _, err := adminSvc.RegisterTool(viewerCtx, tool); apperr.As(err) == nil || apperr.As(err).Status != 403 {
		t.Fatalf("viewer tool: got %v, want 403", err)
	}

	// Missing datasource -> 404
	orphan := *tool
	orphan.Name = "orphan"
	orphan.Datasource = "nope"
	if _, err := adminSvc.RegisterTool(adminCtx, &orphan); apperr.As(err) == nil || apperr.As(err).Status != 404 {
		t.Fatalf("orphan: got %v, want 404", err)
	}

	// Invalid schema -> 400
	badSchema := *tool
	badSchema.Name = "bad_schema"
	badSchema.InputSchema = json.RawMessage(`"not-an-object"`)
	if _, err := adminSvc.RegisterTool(adminCtx, &badSchema); apperr.As(err) == nil || apperr.As(err).Status != 400 {
		t.Fatalf("bad schema: got %v, want 400", err)
	}

	// Traversal -> 400
	badName := *tool
	badName.Name = "../x"
	if _, err := adminSvc.RegisterTool(adminCtx, &badName); apperr.As(err) == nil || apperr.As(err).Status != 400 {
		t.Fatalf("traversal tool: got %v, want 400", err)
	}

	path, err := adminSvc.RegisterTool(adminCtx, tool)
	if err != nil {
		t.Fatalf("register tool: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("tool file perm = %o, want 600", perm)
	}

	// Duplicate -> 409
	if _, err := adminSvc.RegisterTool(adminCtx, tool); apperr.As(err) == nil || apperr.As(err).Status != 409 {
		t.Fatalf("duplicate tool: got %v, want 409", err)
	}

	if err := adminSvc.UnregisterTool(adminCtx, "query_orders"); err != nil {
		t.Fatalf("unregister tool: %v", err)
	}
	if _, err := cfgSvc.GetTool("query_orders"); err == nil {
		t.Error("tool should be gone from snapshot")
	}
}

func TestAdminService_UpdateDatasource(t *testing.T) {
	adminSvc, cfgSvc, dir, adminCtx, viewerCtx := newTestAdminService(t)
	seed := sqliteConfig(t, "shop")
	if _, err := adminSvc.RegisterDatasource(adminCtx, seed); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if _, err := adminSvc.UpdateDatasource(viewerCtx, seed); apperr.As(err) == nil || apperr.As(err).Status != 403 {
		t.Fatalf("viewer update: got %v, want 403", err)
	}
	missing := *seed
	missing.Name = "missing"
	if _, err := adminSvc.UpdateDatasource(adminCtx, &missing); apperr.As(err) == nil || apperr.As(err).Status != 404 {
		t.Fatalf("missing update: got %v, want 404", err)
	}

	updated := *seed
	updated.Description = "updated description"
	path, err := adminSvc.UpdateDatasource(adminCtx, &updated)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !strings.HasPrefix(path, dir) {
		t.Errorf("path %q not under config dir", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("file perm = %o, want 600", perm)
	}
	stored, err := cfgSvc.GetDatasource("shop")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Description != "updated description" {
		t.Errorf("description = %q", stored.Description)
	}
}

func TestAdminService_UpdateDatasourceMergesSecrets(t *testing.T) {
	adminSvc, cfgSvc, _, adminCtx, _ := newTestAdminService(t)
	seed := &models.DatasourceConfig{
		Name: "secure",
		Type: models.DatabaseTypeMySQL,
		Connection: models.ConnectionConfig{
			Host:     "db.local",
			Port:     3306,
			Username: "u",
			Password: "hunter2",
		},
		Options: map[string]any{
			"api_key":   "abc",
			"pool_size": 5,
			"nested": map[string]any{
				"token": "t0ken",
				"keep":  1,
			},
		},
	}
	cfgSvc.RegisterDatasource(seed)

	for _, password := range []string{"", "***"} {
		incoming := *seed
		incoming.Connection.Password = password
		incoming.Options = map[string]any{
			"api_key":   "***",
			"pool_size": 5,
			"nested": map[string]any{
				"token": "***",
				"keep":  1,
			},
		}
		if _, err := adminSvc.UpdateDatasource(adminCtx, &incoming); err != nil {
			t.Fatalf("update with password %q: %v", password, err)
		}
		stored, _ := cfgSvc.GetDatasource("secure")
		if stored.Connection.Password != "hunter2" {
			t.Errorf("password after %q update = %q", password, stored.Connection.Password)
		}
		if stored.Options["api_key"] != "abc" {
			t.Errorf("api_key after %q update = %v", password, stored.Options["api_key"])
		}
		nested, _ := stored.Options["nested"].(map[string]any)
		if nested["token"] != "t0ken" {
			t.Errorf("nested token after %q update = %v", password, nested["token"])
		}
		if seed.Options["api_key"] != "abc" || seed.Connection.Password != "hunter2" {
			t.Error("update mutated the caller's config")
		}
	}
}

func TestAdminService_UpdateDatasourceValidation(t *testing.T) {
	adminSvc, cfgSvc, dir, adminCtx, _ := newTestAdminService(t)
	seed := &models.DatasourceConfig{
		Name: "unreachable",
		Type: models.DatabaseTypeMySQL,
		Connection: models.ConnectionConfig{
			Host:     "127.0.0.1",
			Port:     1,
			Username: "u",
			Password: "s3cr3t-pass",
		},
		Options: map[string]any{"connect_timeout": 0.1},
	}
	cfgSvc.RegisterDatasource(seed)

	incoming := *seed
	incoming.Connection.Host = "127.0.0.2"
	_, err := adminSvc.UpdateDatasource(adminCtx, &incoming)
	if ae := apperr.As(err); ae == nil || ae.Status != 400 {
		t.Fatalf("host change: got %v, want 400", err)
	}
	if strings.Contains(err.Error(), "s3cr3t-pass") {
		t.Error("error leaks the password")
	}
	stored, _ := cfgSvc.GetDatasource("unreachable")
	if stored.Connection.Host != "127.0.0.1" {
		t.Errorf("failed update changed the snapshot host to %q", stored.Connection.Host)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "datasource-unreachable.yaml")); !os.IsNotExist(statErr) {
		t.Error("failed update must not persist a config file")
	}
}

func TestAdminService_UpdateTool(t *testing.T) {
	adminSvc, cfgSvc, _, adminCtx, viewerCtx := newTestAdminService(t)
	if _, err := adminSvc.RegisterDatasource(adminCtx, sqliteConfig(t, "shop")); err != nil {
		t.Fatalf("seed datasource: %v", err)
	}
	tool := &models.ToolConfig{
		Name:        "query_orders",
		Datasource:  "shop",
		Template:    "SELECT 1",
		Parameters:  []models.ToolParameter{{Name: "id", Type: "integer"}},
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}
	if _, err := adminSvc.RegisterTool(adminCtx, tool); err != nil {
		t.Fatalf("seed tool: %v", err)
	}

	if _, err := adminSvc.UpdateTool(viewerCtx, tool); apperr.As(err) == nil || apperr.As(err).Status != 403 {
		t.Fatalf("viewer update tool: got %v, want 403", err)
	}
	missing := *tool
	missing.Name = "missing"
	if _, err := adminSvc.UpdateTool(adminCtx, &missing); apperr.As(err) == nil || apperr.As(err).Status != 404 {
		t.Fatalf("missing tool: got %v, want 404", err)
	}
	badSchema := *tool
	badSchema.InputSchema = json.RawMessage(`"not-an-object"`)
	if _, err := adminSvc.UpdateTool(adminCtx, &badSchema); apperr.As(err) == nil || apperr.As(err).Status != 400 {
		t.Fatalf("bad schema: got %v, want 400", err)
	}
	orphan := *tool
	orphan.Datasource = "nope"
	if _, err := adminSvc.UpdateTool(adminCtx, &orphan); apperr.As(err) == nil || apperr.As(err).Status != 404 {
		t.Fatalf("orphan tool: got %v, want 404", err)
	}

	updated := *tool
	updated.Description = "updated"
	updated.Template = "SELECT 2"
	updated.Parameters = nil
	updated.InputSchema = nil
	path, err := adminSvc.UpdateTool(adminCtx, &updated)
	if err != nil {
		t.Fatalf("update tool: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("tool file perm = %o, want 600", perm)
	}
	stored, err := cfgSvc.GetTool("query_orders")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Description != "updated" || stored.Template != "SELECT 2" {
		t.Errorf("tool not updated: %+v", stored)
	}
	if len(stored.Parameters) != 1 || stored.Parameters[0].Name != "id" {
		t.Errorf("legacy parameters not preserved: %+v", stored.Parameters)
	}
	if len(stored.InputSchema) == 0 {
		t.Error("input schema should be preserved when omitted")
	}
}

func TestAdminService_ListDatasources_Sanitized(t *testing.T) {
	adminSvc, cfgSvc, _, adminCtx, viewerCtx := newTestAdminService(t)
	cfg := &models.DatasourceConfig{
		Name: "secrets",
		Type: models.DatabaseTypeMySQL,
		Connection: models.ConnectionConfig{
			Host:     "db.local",
			Port:     3306,
			Username: "u",
			Password: "hunter2",
		},
		Options: map[string]any{"api_key": "abc", "pool_size": 5},
	}
	cfgSvc.RegisterDatasource(cfg)

	if _, err := adminSvc.ListDatasources(viewerCtx); apperr.As(err) == nil || apperr.As(err).Status != 403 {
		t.Fatalf("viewer list: got %v, want 403", err)
	}
	list, err := adminSvc.ListDatasources(adminCtx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("got %d datasources, want 1", len(list))
	}
	if list[0].Connection.Password != "***" {
		t.Errorf("password = %q, want ***", list[0].Connection.Password)
	}
	if list[0].Options["api_key"] != "***" {
		t.Errorf("sensitive option = %v, want ***", list[0].Options["api_key"])
	}
	if list[0].Options["pool_size"] != 5 {
		t.Errorf("pool_size = %v, want 5", list[0].Options["pool_size"])
	}
	// The snapshot itself must keep the real values.
	orig, _ := cfgSvc.GetDatasource("secrets")
	if orig.Connection.Password != "hunter2" {
		t.Error("sanitize mutated the config snapshot")
	}
}
