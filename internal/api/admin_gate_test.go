package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	_ "modernc.org/sqlite"

	"github.com/gnodux/adb-link/internal/config"
	"github.com/gnodux/adb-link/internal/services"
)

func newAdminContainer(t *testing.T) (*services.Container, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("users.yaml", `
kind: users
users:
  - name: admin
    api_key: admin-key
  - name: viewer
    api_key: viewer-key
`)
	write("permission.yaml", `
kind: permission
users: [admin]
admin: true
`)
	settings := &config.Settings{ConfigDir: dir, LogDir: dir, AsyncQueryTTL: 3600}
	return services.NewContainer(settings), dir
}

func postJSON(t *testing.T, h http.Handler, key, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAdminEndpoints_ForbiddenForViewer(t *testing.T) {
	c, dir := newAdminContainer(t)
	h := NewRouter(c)
	dbPath := filepath.Join(t.TempDir(), "sys.db")

	cases := []struct {
		path string
		body string
	}{
		{"/api/datasources/register", `{"name":"vds","type":"sqlite","connection":{"path":"` + dbPath + `"}}`},
		{"/api/datasources/unregister", `{"name":"vds"}`},
		{"/api/tool/register", `{"name":"vtool","datasource":"vds","template":"SELECT 1","input_schema":{"type":"object"}}`},
		{"/api/tool/unregister", `{"name":"vtool"}`},
	}
	for _, tc := range cases {
		rec := postJSON(t, h, "viewer-key", tc.path, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403 (body %s)", tc.path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "admin") {
			t.Errorf("%s: body should mention admin: %s", tc.path, rec.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "datasource-vds.yaml")); err == nil {
		t.Error("viewer request persisted a datasource")
	}
}

func TestAdminEndpoints_AdminLifecycle(t *testing.T) {
	c, dir := newAdminContainer(t)
	h := NewRouter(c)
	dbPath := filepath.Join(t.TempDir(), "shop.db")

	rec := postJSON(t, h, "admin-key", "/api/datasources/register",
		`{"name":"shop","type":"sqlite","connection":{"path":"`+dbPath+`"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register datasource: %d %s", rec.Code, rec.Body.String())
	}
	file := filepath.Join(dir, "datasource-shop.yaml")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("config file missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config perm = %o, want 600", perm)
	}

	rec = postJSON(t, h, "admin-key", "/api/tool/register",
		`{"name":"query_shop","datasource":"shop","template":"SELECT 1","input_schema":{"type":"object"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("register tool: %d %s", rec.Code, rec.Body.String())
	}

	if rec = postJSON(t, h, "admin-key", "/api/tool/unregister", `{"name":"query_shop"}`); rec.Code != http.StatusOK {
		t.Fatalf("unregister tool: %d %s", rec.Code, rec.Body.String())
	}
	if rec = postJSON(t, h, "admin-key", "/api/datasources/unregister", `{"name":"shop"}`); rec.Code != http.StatusOK {
		t.Fatalf("unregister datasource: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("datasource config file should be removed")
	}
}

func TestDatasourceDetail_SanitizesSecrets(t *testing.T) {
	c, dir := newAdminContainer(t)
	h := NewRouter(c)
	seed := `
kind: datasource
name: prod
type: mysql
connection:
  host: db.local
  port: 3306
  username: u
  password: hunter2
options:
  api_token: tok-123
  pool_size: 7
`
	if err := os.WriteFile(filepath.Join(dir, "datasource-prod.yaml"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.ConfigService.Reload(); err != nil {
		t.Fatalf("reload: %v", err)
	}

	rec := postJSON(t, h, "admin-key", "/api/datasources/detail", `{"name":"prod"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Connection struct {
				Password string `json:"password"`
			} `json:"connection"`
			Options map[string]any `json:"options"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if resp.Data.Connection.Password != "***" {
		t.Errorf("password = %q, want ***", resp.Data.Connection.Password)
	}
	if resp.Data.Options["api_token"] != "***" {
		t.Errorf("api_token = %v, want ***", resp.Data.Options["api_token"])
	}
	if resp.Data.Options["pool_size"] != float64(7) {
		t.Errorf("pool_size = %v, want 7", resp.Data.Options["pool_size"])
	}
	orig, err := c.ConfigService.GetDatasource("prod")
	if err != nil {
		t.Fatal(err)
	}
	if orig.Connection.Password != "hunter2" || orig.Options["api_token"] != "tok-123" {
		t.Error("detail handler mutated the live config")
	}
}

func TestDatasourceTest_RedactsPassword(t *testing.T) {
	c, dir := newAdminContainer(t)
	h := NewRouter(c)
	seed := `
kind: datasource
name: broken
type: mysql
connection:
  host: 127.0.0.1
  port: 1
  username: u
  password: topsecret
options:
  connect_timeout: 0.2
`
	if err := os.WriteFile(filepath.Join(dir, "datasource-broken.yaml"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.ConfigService.Reload(); err != nil {
		t.Fatalf("reload: %v", err)
	}

	rec := postJSON(t, h, "admin-key", "/api/datasources/test", `{"name":"broken"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"connected":false`) {
		t.Fatalf("expected connected:false, got %s", body)
	}
	if strings.Contains(body, "topsecret") {
		t.Error("error message leaks the password")
	}
}
