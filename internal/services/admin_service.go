package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"

	"github.com/gnodux/adb-link/internal/apperr"
	"github.com/gnodux/adb-link/internal/config"
	"github.com/gnodux/adb-link/internal/models"
)

// AdminService is the single execution path for management operations. Both
// the MCP management tools and the REST handlers delegate here, so admin
// authorization, validation, persistence ordering and error redaction cannot
// drift between transports.
type AdminService struct {
	cfg  *config.ConfigService
	conn *ConnectionService
	perm *PermissionService
}

// NewAdminService wires the admin service.
func NewAdminService(cfg *config.ConfigService, conn *ConnectionService, perm *PermissionService) *AdminService {
	return &AdminService{cfg: cfg, conn: conn, perm: perm}
}

// IsAdmin reports whether the user may manage datasources and tools.
func (a *AdminService) IsAdmin(userName string) bool { return a.perm.IsAdmin(userName) }

// RequireAdmin returns a forbidden error unless the request identity is an
// administrator.
func (a *AdminService) RequireAdmin(ctx context.Context) error {
	if a.perm.IsAdmin(models.AuthUserNameFromContext(ctx)) {
		return nil
	}
	return apperr.Forbidden("admin privileges required")
}

// ListDatasources returns every configured datasource with credentials masked.
func (a *AdminService) ListDatasources(ctx context.Context) ([]models.DatasourceConfig, error) {
	if err := a.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	all := a.cfg.AllDatasources()
	out := make([]models.DatasourceConfig, 0, len(all))
	for _, cfg := range all {
		out = append(out, SanitizeDatasourceConfig(*cfg))
	}
	return out, nil
}

// ListTools returns every configured query tool.
func (a *AdminService) ListTools(ctx context.Context) ([]*models.ToolConfig, error) {
	if err := a.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	return a.cfg.AllTools(), nil
}

// RegisterDatasource validates, persists and registers a new datasource.
func (a *AdminService) RegisterDatasource(ctx context.Context, cfg *models.DatasourceConfig) (string, error) {
	if err := a.RequireAdmin(ctx); err != nil {
		return "", err
	}
	if cfg == nil {
		return "", apperr.BadRequest("datasource config is required")
	}
	if err := config.ValidateResourceName(cfg.Name); err != nil {
		return "", apperr.BadRequest(err.Error())
	}
	if cfg.Type == "" {
		return "", apperr.BadRequest("type is required")
	}
	if cfg.Type != models.DatabaseTypeSQLite && cfg.Connection.Host == "" && cfg.Connection.Path == "" {
		return "", apperr.BadRequest("connection.host or connection.path is required")
	}
	if _, err := a.cfg.GetDatasource(cfg.Name); err == nil {
		return "", apperr.Conflict(fmt.Sprintf("datasource %q already exists", cfg.Name))
	}
	if err := a.conn.ValidateDatasource(ctx, cfg); err != nil {
		slog.Error("datasource validation failed", "datasource", cfg.Name, "type", cfg.Type, "err", err)
		secrets := append([]string{cfg.Connection.Password}, SensitiveOptionValues(cfg.Options)...)
		return "", apperr.BadRequest("connection validation failed: " + RedactSecrets(err, secrets...))
	}
	cfg.Kind = "datasource"
	filePath, err := a.cfg.PersistDatasource(cfg)
	if err != nil {
		slog.Error("persist datasource failed", "datasource", cfg.Name, "err", err)
		return "", apperr.Internal("failed to persist datasource config")
	}
	a.cfg.RegisterDatasource(cfg)
	a.conn.Invalidate(cfg.Name)
	AuditLog().Printf("user=%s | action=register_datasource | datasource=%s | type=%s",
		models.AuthUserNameFromContext(ctx), cfg.Name, cfg.Type)
	return filePath, nil
}

// UpdateDatasource edits an existing datasource. The name is the primary key
// and cannot change; omitted secrets are carried over from the stored config.
func (a *AdminService) UpdateDatasource(ctx context.Context, cfg *models.DatasourceConfig) (string, error) {
	if err := a.RequireAdmin(ctx); err != nil {
		return "", err
	}
	if err := validateDatasourceShape(cfg); err != nil {
		return "", err
	}
	existing, err := a.cfg.GetDatasource(cfg.Name)
	if err != nil {
		return "", apperr.NotFound(fmt.Sprintf("datasource %q not found", cfg.Name))
	}
	merged := mergeDatasourceSecrets(*existing, *cfg)
	if datasourceNeedsValidation(*existing, merged) {
		if err := a.conn.ValidateDatasource(ctx, &merged); err != nil {
			slog.Error("datasource validation failed", "datasource", merged.Name, "type", merged.Type, "err", err)
			secrets := append([]string{merged.Connection.Password}, SensitiveOptionValues(merged.Options)...)
			return "", apperr.BadRequest("connection validation failed: " + RedactSecrets(err, secrets...))
		}
	}
	merged.Kind = "datasource"
	filePath, err := a.cfg.PersistDatasource(&merged)
	if err != nil {
		slog.Error("persist datasource failed", "datasource", merged.Name, "err", err)
		return "", apperr.Internal("failed to persist datasource config")
	}
	a.cfg.RegisterDatasource(&merged)
	a.conn.Invalidate(merged.Name)
	AuditLog().Printf("user=%s | action=update_datasource | datasource=%s | type=%s",
		models.AuthUserNameFromContext(ctx), merged.Name, merged.Type)
	return filePath, nil
}

// UpdateTool edits an existing query tool. Kind, Enable and unsubmitted legacy
// parameters/schema are preserved from the stored config.
func (a *AdminService) UpdateTool(ctx context.Context, tool *models.ToolConfig) (string, error) {
	if err := a.RequireAdmin(ctx); err != nil {
		return "", err
	}
	if err := validateToolShape(tool); err != nil {
		return "", err
	}
	existing, err := a.cfg.GetTool(tool.Name)
	if err != nil {
		return "", apperr.NotFound(fmt.Sprintf("tool %q not found", tool.Name))
	}
	merged := *tool
	merged.Kind = "tool"
	merged.Enable = existing.Enable
	if len(merged.Parameters) == 0 {
		merged.Parameters = existing.Parameters
	}
	if len(merged.InputSchema) == 0 {
		merged.InputSchema = existing.InputSchema
	}
	if _, err := a.cfg.GetDatasource(merged.Datasource); err != nil {
		return "", apperr.NotFound(fmt.Sprintf("datasource %q not found", merged.Datasource))
	}
	filePath, err := a.cfg.PersistTool(&merged)
	if err != nil {
		slog.Error("persist tool failed", "tool", merged.Name, "err", err)
		return "", apperr.Internal("failed to persist tool config")
	}
	a.cfg.RegisterTool(&merged)
	AuditLog().Printf("user=%s | action=update_tool | tool=%s | datasource=%s",
		models.AuthUserNameFromContext(ctx), merged.Name, merged.Datasource)
	return filePath, nil
}

func (a *AdminService) UnregisterDatasource(ctx context.Context, name string) error {
	if err := a.RequireAdmin(ctx); err != nil {
		return err
	}
	if _, err := a.cfg.GetDatasource(name); err != nil {
		return apperr.NotFound(fmt.Sprintf("datasource %q not found", name))
	}
	removed, err := a.cfg.RemoveDatasourceFile(name)
	if err != nil {
		slog.Error("remove datasource file failed", "datasource", name, "err", err)
		return apperr.Internal("failed to remove datasource config file")
	}
	if !removed {
		slog.Warn("datasource config file not found; a multi-document config may resurrect it on reload", "datasource", name)
	}
	a.cfg.UnregisterDatasource(name)
	a.conn.Invalidate(name)
	AuditLog().Printf("user=%s | action=unregister_datasource | datasource=%s",
		models.AuthUserNameFromContext(ctx), name)
	return nil
}

// RegisterTool validates, persists and registers a new query tool.
func (a *AdminService) RegisterTool(ctx context.Context, tool *models.ToolConfig) (string, error) {
	if err := a.RequireAdmin(ctx); err != nil {
		return "", err
	}
	if tool == nil {
		return "", apperr.BadRequest("tool config is required")
	}
	if err := config.ValidateResourceName(tool.Name); err != nil {
		return "", apperr.BadRequest(err.Error())
	}
	if tool.Datasource == "" {
		return "", apperr.BadRequest("datasource is required")
	}
	if _, err := a.cfg.GetTool(tool.Name); err == nil {
		return "", apperr.Conflict(fmt.Sprintf("tool %q already exists", tool.Name))
	}
	if _, err := a.cfg.GetDatasource(tool.Datasource); err != nil {
		return "", apperr.NotFound(fmt.Sprintf("datasource %q not found", tool.Datasource))
	}
	if len(tool.InputSchema) > 0 {
		var schema map[string]any
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil || schema == nil {
			return "", apperr.BadRequest("input_schema must be a JSON object")
		}
	}
	tool.Kind = "tool"
	filePath, err := a.cfg.PersistTool(tool)
	if err != nil {
		slog.Error("persist tool failed", "tool", tool.Name, "err", err)
		return "", apperr.Internal("failed to persist tool config")
	}
	a.cfg.RegisterTool(tool)
	AuditLog().Printf("user=%s | action=register_tool | tool=%s | datasource=%s",
		models.AuthUserNameFromContext(ctx), tool.Name, tool.Datasource)
	return filePath, nil
}

// UnregisterTool removes the persisted file and the in-memory tool config.
func (a *AdminService) UnregisterTool(ctx context.Context, name string) error {
	if err := a.RequireAdmin(ctx); err != nil {
		return err
	}
	if _, err := a.cfg.GetTool(name); err != nil {
		return apperr.NotFound(fmt.Sprintf("tool %q not found", name))
	}
	removed, err := a.cfg.RemoveToolFile(name)
	if err != nil {
		slog.Error("remove tool file failed", "tool", name, "err", err)
		return apperr.Internal("failed to remove tool config file")
	}
	if !removed {
		slog.Warn("tool config file not found; a multi-document config may resurrect it on reload", "tool", name)
	}
	a.cfg.UnregisterTool(name)
	AuditLog().Printf("user=%s | action=unregister_tool | tool=%s",
		models.AuthUserNameFromContext(ctx), name)
	return nil
}

func validateDatasourceShape(cfg *models.DatasourceConfig) error {
	if cfg == nil {
		return apperr.BadRequest("datasource config is required")
	}
	if err := config.ValidateResourceName(cfg.Name); err != nil {
		return apperr.BadRequest(err.Error())
	}
	if cfg.Type == "" {
		return apperr.BadRequest("type is required")
	}
	if cfg.Type != models.DatabaseTypeSQLite && cfg.Connection.Host == "" && cfg.Connection.Path == "" {
		return apperr.BadRequest("connection.host or connection.path is required")
	}
	return nil
}

func validateToolShape(tool *models.ToolConfig) error {
	if tool == nil {
		return apperr.BadRequest("tool config is required")
	}
	if err := config.ValidateResourceName(tool.Name); err != nil {
		return apperr.BadRequest(err.Error())
	}
	if tool.Datasource == "" {
		return apperr.BadRequest("datasource is required")
	}
	if len(tool.InputSchema) > 0 {
		var schema map[string]any
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil || schema == nil {
			return apperr.BadRequest("input_schema must be a JSON object")
		}
	}
	return nil
}

// mergeDatasourceSecrets returns a copy of incoming that keeps stored secrets
// when the client echoed the masked password or omitted options. Neither input
// is mutated.
func mergeDatasourceSecrets(existing, incoming models.DatasourceConfig) models.DatasourceConfig {
	out := incoming
	out.Shadow = existing.Shadow
	out.Enable = existing.Enable
	out.Kind = existing.Kind
	if out.Kind == "" {
		out.Kind = "datasource"
	}
	if out.Connection.Password == "" || out.Connection.Password == "***" {
		out.Connection.Password = existing.Connection.Password
	}
	if incoming.Options == nil {
		out.Options = cloneOptionMap(existing.Options)
	} else {
		out.Options = mergeOptionMaps(existing.Options, incoming.Options)
	}
	return out
}

func datasourceNeedsValidation(existing, merged models.DatasourceConfig) bool {
	return existing.Type != merged.Type ||
		!reflect.DeepEqual(existing.Connection, merged.Connection) ||
		!reflect.DeepEqual(existing.Options, merged.Options)
}

func cloneOptionMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneOptionValue(v)
	}
	return out
}

func cloneOptionValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return cloneOptionMap(val)
	case map[string]string:
		out := make(map[string]string, len(val))
		for k, item := range val {
			out[k] = item
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = cloneOptionValue(item)
		}
		return out
	default:
		return v
	}
}

// mergeOptionMaps recursively overlays incoming onto existing. Sensitive keys
// whose value is the mask "***" keep the stored value; other keys are replaced.
func mergeOptionMaps(existing, incoming map[string]any) map[string]any {
	out := cloneOptionMap(existing)
	if out == nil {
		out = map[string]any{}
	}
	for k, v := range incoming {
		if sensitiveOptionKeyRE.MatchString(k) && v == "***" {
			if _, ok := out[k]; ok {
				continue
			}
		}
		switch val := v.(type) {
		case map[string]any:
			oldMap, _ := out[k].(map[string]any)
			out[k] = mergeOptionMaps(oldMap, val)
		case map[string]string:
			oldMap, _ := out[k].(map[string]string)
			out[k] = mergeStringOptionMap(oldMap, val)
		default:
			out[k] = cloneOptionValue(v)
		}
	}
	return out
}

func mergeStringOptionMap(existing, incoming map[string]string) map[string]string {
	out := make(map[string]string, len(existing)+len(incoming))
	for k, v := range existing {
		out[k] = v
	}
	for k, v := range incoming {
		if sensitiveOptionKeyRE.MatchString(k) && v == "***" {
			if _, ok := out[k]; ok {
				continue
			}
		}
		out[k] = v
	}
	return out
}
