package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gnodux/adb-link/internal/models"
	"github.com/gnodux/adb-link/internal/services"
)

// userFromCtx extracts the authenticated user name from the context.
// When accessed via HTTP transport, the BearerAuth middleware injects the user.
// When accessed via stdio transport, the context carries "mcp_stdio_user" so
// that permission rules can be applied consistently.
func userFromCtx(ctx context.Context) string {
	return models.AuthUserNameFromContext(ctx)
}

// RegisterCoreTools attaches the standard set of MCP tools backed by the
// service container.
func RegisterCoreTools(srv *Server, c *services.Container) {
	// list_datasources
	srv.RegisterTool(Tool{
		Name:        "list_datasources",
		Description: "List all configured datasources, including name, type, description, dialect info, and server metadata (version, sql_mode, timezone, extensions).",
		InputSchema: schemaObject(nil, nil),
		Meta:        uiMeta("ui://adb-link/datasources.html"),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		user := userFromCtx(ctx)
		all := c.ConfigService.ListDatasources()
		filtered := make([]models.DatasourceInfo, 0, len(all))
		for _, ds := range all {
			if c.PermissionService.CheckDatasource(user, ds.Name) {
				// Enrich with server info (cached on first connection)
				if info, err := c.ConnectionService.GetServerInfo(ctx, ds.Name); err == nil {
					ds.ServerInfo = info
				}
				filtered = append(filtered, ds)
			}
		}
		return jsonString(map[string]any{"datasources": filtered})
	})

	// list_databases
	srv.RegisterTool(Tool{
		Name:        "list_databases",
		Description: "List all databases in a specified datasource, returning name and comment information.",
		InputSchema: schemaObject(map[string]any{
			"datasource_name": prop("string", "Datasource name"),
		}, []string{"datasource_name"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		ds, _ := args["datasource_name"].(string)
		dbs, err := c.SchemaService.GetDatabases(ctx, ds, userFromCtx(ctx))
		if err != nil {
			return "", err
		}
		return jsonString(dbs)
	})

	// get_schema
	srv.RegisterTool(Tool{
		Name:        "get_schema",
		Description: "Get the complete schema of a specified database (tables, columns, types, and comments).",
		InputSchema: schemaObject(map[string]any{
			"datasource_name": prop("string", "Datasource name"),
			"database":        prop("string", "Database name (index for ES, schema for Oracle, database for MongoDB/Milvus/GaussDB/TiDB, ignored for Redis)"),
		}, []string{"datasource_name", "database"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		ds, _ := args["datasource_name"].(string)
		db, _ := args["database"].(string)
		schema, err := c.SchemaService.GetSchema(ctx, ds, db, userFromCtx(ctx))
		if err != nil {
			return "", err
		}
		return jsonString(schema)
	})

	// get_table_info
	srv.RegisterTool(Tool{
		Name:        "get_table_info",
		Description: "Get detailed column information for a specified table.",
		InputSchema: schemaObject(map[string]any{
			"datasource_name": prop("string", "Datasource name"),
			"database":        prop("string", "Database name (index for ES, schema for Oracle, database for MongoDB/Milvus/GaussDB/TiDB, ignored for Redis)"),
			"table":           prop("string", "Table name"),
		}, []string{"datasource_name", "database", "table"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		ds, _ := args["datasource_name"].(string)
		db, _ := args["database"].(string)
		t, _ := args["table"].(string)
		ti, err := c.SchemaService.GetTableInfo(ctx, ds, db, t, userFromCtx(ctx))
		if err != nil {
			return "", err
		}
		return jsonString(ti)
	})

	// get_view_info
	srv.RegisterTool(Tool{
		Name:        "get_view_info",
		Description: "Get detailed column information for a specified view.",
		InputSchema: schemaObject(map[string]any{
			"datasource_name": prop("string", "Datasource name"),
			"database":        prop("string", "Database name (index for ES, schema for Oracle, database for MongoDB/Milvus/GaussDB/TiDB, ignored for Redis)"),
			"view":            prop("string", "View name"),
		}, []string{"datasource_name", "database", "view"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		ds, _ := args["datasource_name"].(string)
		db, _ := args["database"].(string)
		v, _ := args["view"].(string)
		vi, err := c.SchemaService.GetViewInfo(ctx, ds, db, v, userFromCtx(ctx))
		if err != nil {
			return "", err
		}
		return jsonString(vi)
	})

	// execute_query
	srv.RegisterTool(Tool{
		Name:        "execute_query",
		Description: "Execute a query on a specified datasource and database, returning structured results.",
		Meta:        uiMeta("ui://adb-link/query-result.html"),
		InputSchema: schemaObject(map[string]any{
			"datasource_name": prop("string", "Datasource name"),
			"database":        prop("string", "Database name (index for ES, schema for Oracle, database for MongoDB/Milvus/GaussDB/TiDB, ignored for Redis)"),
			"sql":             prop("string", "Query statement: SQL for relational DBs; JSON DSL for Elasticsearch; Redis command string; JSON filter/pipeline for MongoDB; JSON query/search for Milvus"),
			"limit":           propWithDefault("integer", "Maximum number of rows to return", 100),
		}, []string{"datasource_name", "database", "sql"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		req := &models.QueryRequest{
			DatasourceName: stringArg(args, "datasource_name"),
			Database:       stringArg(args, "database"),
			SQL:            stringArg(args, "sql"),
			Limit:          intArg(args, "limit", 100),
			TimeoutSeconds: 30,
		}
		result, err := c.QueryService.Execute(ctx, req, userFromCtx(ctx))
		if err != nil {
			return "", err
		}
		return jsonString(result)
	})

	// explain_query
	srv.RegisterTool(Tool{
		Name:        "explain_query",
		Description: "Get the execution plan for a SQL statement. Supports MySQL, PostgreSQL, SQLite, ClickHouse, GaussDB, TiDB, and MSSQL.",
		Meta:        uiMeta("ui://adb-link/explain-plan.html"),
		InputSchema: schemaObject(map[string]any{
			"datasource_name": prop("string", "Datasource name"),
			"database":        prop("string", "Database name"),
			"sql":             prop("string", "SQL statement"),
		}, []string{"datasource_name", "database", "sql"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		req := &models.ExplainRequest{
			DatasourceName: stringArg(args, "datasource_name"),
			Database:       stringArg(args, "database"),
			SQL:            stringArg(args, "sql"),
			TimeoutSeconds: 30,
		}
		result, err := c.QueryService.Explain(ctx, req, userFromCtx(ctx))
		if err != nil {
			if _, ok := err.(*services.UnsupportedOperationError); ok {
				return jsonString(map[string]any{"success": false, "error": "unsupported: " + err.Error()})
			}
			return "", err
		}
		return jsonString(map[string]any{"success": true, "data": result})
	})

	// submit_async_query
	srv.RegisterTool(Tool{
		Name:        "submit_async_query",
		Description: "Submit an async query task, returns a query_id for polling status and retrieving results.",
		InputSchema: schemaObject(map[string]any{
			"datasource_name": prop("string", "Datasource name"),
			"database":        prop("string", "Database name"),
			"sql":             prop("string", "SQL query statement"),
			"limit":           propWithDefault("integer", "Maximum number of rows to return", 100),
			"timeout_seconds": propWithDefault("integer", "Query timeout in seconds", 300),
		}, []string{"datasource_name", "database", "sql"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		ds := stringArg(args, "datasource_name")
		cfg, err := c.ConfigService.GetDatasource(ds)
		if err != nil {
			return "", err
		}
		if cfg.Shadow {
			return jsonString(map[string]any{"success": false, "error": "shadow数据源不允许直接查询"})
		}
		req := &models.AsyncQueryRequest{
			DatasourceName: ds,
			Database:       stringArg(args, "database"),
			SQL:            stringArg(args, "sql"),
			Limit:          intArg(args, "limit", 100),
			TimeoutSeconds: intArg(args, "timeout_seconds", 300),
		}
		queryID, err := c.AsyncQueryService.Submit(req, userFromCtx(ctx))
		if err != nil {
			return "", err
		}
		return jsonString(map[string]any{"success": true, "query_id": queryID})
	})

	// submit_async_tool
	srv.RegisterTool(Tool{
		Name:        "submit_async_tool",
		Description: "Submit a tool for async execution, returns a query_id.",
		InputSchema: schemaObject(map[string]any{
			"tool_name":       prop("string", "Tool name"),
			"parameters":      propWithDefault("string", "Tool parameters as JSON string", "{}"),
			"timeout_seconds": propWithDefault("integer", "Execution timeout in seconds", 300),
		}, []string{"tool_name"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		toolName := stringArg(args, "tool_name")
		paramsStr := stringArg(args, "parameters")
		if paramsStr == "" {
			paramsStr = "{}"
		}
		var params map[string]any
		if err := json.Unmarshal([]byte(paramsStr), &params); err != nil {
			return jsonString(map[string]any{"success": false, "error": fmt.Sprintf("Invalid JSON parameters: %s", err)})
		}
		queryID, err := c.AsyncQueryService.SubmitTool(toolName, params, intArg(args, "timeout_seconds", 300), userFromCtx(ctx))
		if err != nil {
			return jsonString(map[string]any{"success": false, "error": err.Error()})
		}
		return jsonString(map[string]any{"success": true, "query_id": queryID})
	})

	// get_async_query_status
	srv.RegisterTool(Tool{
		Name:        "get_async_query_status",
		Description: "Get the execution status of an async query.",
		InputSchema: schemaObject(map[string]any{
			"query_id": prop("string", "Async query ID"),
		}, []string{"query_id"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		status, err := c.AsyncQueryService.GetStatus(stringArg(args, "query_id"))
		if err != nil {
			return jsonString(map[string]any{"success": false, "error": err.Error()})
		}
		return jsonString(map[string]any{"success": true, "data": status})
	})

	// get_async_query_result
	srv.RegisterTool(Tool{
		Name:        "get_async_query_result",
		Description: "Get the result of an async query. Only available after the query completes.",
		InputSchema: schemaObject(map[string]any{
			"query_id": prop("string", "Async query ID"),
		}, []string{"query_id"}),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		result, err := c.AsyncQueryService.GetResult(stringArg(args, "query_id"))
		if err != nil {
			return jsonString(map[string]any{"success": false, "error": err.Error()})
		}
		return jsonString(map[string]any{"success": true, "data": result})
	})

	// register_tool (admin, app-only). The model never sees this tool; the
	// admin App calls it through the bridge.
	srv.RegisterTool(Tool{
		Name:        "register_tool",
		Description: "Admin only: register a query tool and persist it to config.",
		InputSchema: schemaObject(map[string]any{
			"name":         prop("string", "Tool name (unique identifier)"),
			"description":  prop("string", "Tool description"),
			"datasource":   prop("string", "Associated datasource name"),
			"template":     prop("string", "SQL/DSL template, use :param_name as parameter placeholders"),
			"database":     propWithDefault("string", "Target database", ""),
			"input_schema": prop("object", "JSON Schema object defining the tool's input parameters (type, properties, required)"),
		}, []string{"name", "description", "datasource", "template", "input_schema"}),
		AdminOnly: true,
		AppOnly:   true,
		Meta:      appOnlyMeta(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		schemaBytes, err := parseInputSchemaArg(args)
		if err != nil {
			return "", err
		}
		tool := &models.ToolConfig{
			Kind:        "tool",
			Name:        stringArg(args, "name"),
			Description: stringArg(args, "description"),
			Datasource:  stringArg(args, "datasource"),
			Database:    stringArg(args, "database"),
			Template:    stringArg(args, "template"),
			InputSchema: schemaBytes,
		}
		filePath, err := c.AdminService.RegisterTool(ctx, tool)
		if err != nil {
			return "", err
		}
		RegisterDynamicTool(srv, c, tool)
		return jsonString(map[string]any{"success": true, "name": tool.Name, "persisted_to": filePath})
	})

	// update_tool (admin, app-only)
	srv.RegisterTool(Tool{
		Name:        "update_tool",
		Description: "Admin only: update a registered query tool in place and re-register it.",
		InputSchema: schemaObject(map[string]any{
			"name":         prop("string", "Tool name (immutable identifier)"),
			"description":  prop("string", "Tool description"),
			"datasource":   prop("string", "Associated datasource name"),
			"template":     prop("string", "SQL/DSL template, use :param_name as parameter placeholders"),
			"database":     propWithDefault("string", "Target database", ""),
			"input_schema": prop("object", "JSON Schema object defining the tool's input parameters (type, properties, required)"),
		}, []string{"name", "description", "datasource", "template", "input_schema"}),
		AdminOnly: true,
		AppOnly:   true,
		Meta:      appOnlyMeta(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		schemaBytes, err := parseInputSchemaArg(args)
		if err != nil {
			return "", err
		}
		tool := &models.ToolConfig{
			Name:        stringArg(args, "name"),
			Description: stringArg(args, "description"),
			Datasource:  stringArg(args, "datasource"),
			Database:    stringArg(args, "database"),
			Template:    stringArg(args, "template"),
			InputSchema: schemaBytes,
		}
		filePath, err := c.AdminService.UpdateTool(ctx, tool)
		if err != nil {
			return "", err
		}
		if updated, err := c.ConfigService.GetTool(tool.Name); err == nil {
			RegisterDynamicTool(srv, c, updated)
		}
		return jsonString(map[string]any{"success": true, "name": tool.Name, "persisted_to": filePath})
	})

	// unregister_tool (admin, app-only)
	srv.RegisterTool(Tool{
		Name:        "unregister_tool",
		Description: "Admin only: unregister a tool, removing it from memory and config.",
		InputSchema: schemaObject(map[string]any{
			"name": prop("string", "Name of the tool to unregister"),
		}, []string{"name"}),
		AdminOnly: true,
		AppOnly:   true,
		Meta:      appOnlyMeta(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		name := stringArg(args, "name")
		if err := c.AdminService.UnregisterTool(ctx, name); err != nil {
			return "", err
		}
		srv.UnregisterTool(name)
		return jsonString(map[string]any{"success": true, "name": name})
	})

	// register_datasource (admin, app-only)
	srv.RegisterTool(Tool{
		Name:        "register_datasource",
		Description: "Admin only: validate, register and persist a datasource.",
		InputSchema: schemaObject(map[string]any{
			"name":        prop("string", "Datasource name (unique identifier)"),
			"type":        prop("string", "Database type: mysql, postgresql, sqlite, clickhouse, mssql, elasticsearch, hive, gaussdb, redis, mongodb, milvus, oracle, tidb"),
			"description": propWithDefault("string", "Datasource description", ""),
			"connection":  prop("object", "Connection config: {host, port, username, password, default_database, path}"),
			"options":     prop("object", "Additional options (pool_size, etc.)"),
		}, []string{"name", "type", "connection"}),
		AdminOnly: true,
		AppOnly:   true,
		Meta:      appOnlyMeta(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		conn, err := parseConnectionArg(args)
		if err != nil {
			return "", err
		}
		var options map[string]any
		if v, ok := args["options"].(map[string]any); ok {
			options = v
		}
		cfg := &models.DatasourceConfig{
			Kind:        "datasource",
			Name:        stringArg(args, "name"),
			Type:        models.DatabaseType(stringArg(args, "type")),
			Description: stringArg(args, "description"),
			Connection:  conn,
			Options:     options,
		}
		filePath, err := c.AdminService.RegisterDatasource(ctx, cfg)
		if err != nil {
			return "", err
		}
		return jsonString(map[string]any{"success": true, "name": cfg.Name, "persisted_to": filePath})
	})

	// update_datasource (admin, app-only)
	srv.RegisterTool(Tool{
		Name:        "update_datasource",
		Description: "Admin only: update a datasource in place; blank secrets keep the stored values.",
		InputSchema: schemaObject(map[string]any{
			"name":        prop("string", "Datasource name (immutable identifier)"),
			"type":        prop("string", "Database type: mysql, postgresql, sqlite, clickhouse, mssql, elasticsearch, hive, gaussdb, redis, mongodb, milvus, oracle, tidb"),
			"description": propWithDefault("string", "Datasource description", ""),
			"connection":  prop("object", "Connection config: {host, port, username, password, default_database, path}"),
			"options":     prop("object", "Additional options (pool_size, etc.)"),
		}, []string{"name", "type", "connection"}),
		AdminOnly: true,
		AppOnly:   true,
		Meta:      appOnlyMeta(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		conn, err := parseConnectionArg(args)
		if err != nil {
			return "", err
		}
		var options map[string]any
		if v, ok := args["options"].(map[string]any); ok {
			options = v
		}
		cfg := &models.DatasourceConfig{
			Name:        stringArg(args, "name"),
			Type:        models.DatabaseType(stringArg(args, "type")),
			Description: stringArg(args, "description"),
			Connection:  conn,
			Options:     options,
		}
		filePath, err := c.AdminService.UpdateDatasource(ctx, cfg)
		if err != nil {
			return "", err
		}
		return jsonString(map[string]any{"success": true, "name": cfg.Name, "persisted_to": filePath})
	})

	// unregister_datasource (admin, app-only)
	srv.RegisterTool(Tool{
		Name:        "unregister_datasource",
		Description: "Admin only: unregister a datasource, closing connections and deleting its config.",
		InputSchema: schemaObject(map[string]any{
			"name": prop("string", "Name of the datasource to unregister"),
		}, []string{"name"}),
		AdminOnly: true,
		AppOnly:   true,
		Meta:      appOnlyMeta(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		name := stringArg(args, "name")
		if err := c.AdminService.UnregisterDatasource(ctx, name); err != nil {
			return "", err
		}
		return jsonString(map[string]any{"success": true, "name": name})
	})

	// list_datasources_admin (admin, app-only): full configs with credentials
	// masked, used by the admin App. Never exposed to the model.
	srv.RegisterTool(Tool{
		Name:        "list_datasources_admin",
		Description: "Admin only: list datasource configs with credentials masked.",
		InputSchema: schemaObject(nil, nil),
		AdminOnly:   true,
		AppOnly:     true,
		Meta:        appOnlyMeta(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		list, err := c.AdminService.ListDatasources(ctx)
		if err != nil {
			return "", err
		}
		return jsonString(list)
	})

	// list_tools_admin (admin, app-only)
	srv.RegisterTool(Tool{
		Name:        "list_tools_admin",
		Description: "Admin only: list registered query tools.",
		InputSchema: schemaObject(nil, nil),
		AdminOnly:   true,
		AppOnly:     true,
		Meta:        appOnlyMeta(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		list, err := c.AdminService.ListTools(ctx)
		if err != nil {
			return "", err
		}
		return jsonString(list)
	})

	// open_datasource_admin: the only model-visible admin entry. It carries the
	// admin.html resource binding so Apps hosts can render the console.
	srv.RegisterTool(Tool{
		Name:        "open_datasource_admin",
		Description: "Open the datasource/tool admin console (MCP App). Admin only; management tools stay app-only.",
		InputSchema: schemaObject(nil, nil),
		AdminOnly:   true,
		Meta:        uiMeta("ui://adb-link/admin.html"),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		if err := c.AdminService.RequireAdmin(ctx); err != nil {
			return "", err
		}
		return jsonString(map[string]any{
			"success":  true,
			"admin_ui": "ui://adb-link/admin.html",
			"message":  "Admin console opened. Management tools are only reachable from this app.",
		})
	})
}

// RegisterDynamicTools registers all YAML-configured tools as MCP tools.
func RegisterDynamicTools(srv *Server, c *services.Container) {
	for _, tool := range c.ConfigService.AllTools() {
		RegisterDynamicTool(srv, c, tool)
	}
}

// RegisterDynamicTool registers a single dynamic tool against the MCP server.
func RegisterDynamicTool(srv *Server, c *services.Container, tool *models.ToolConfig) {
	tc := tool
	srv.RegisterTool(Tool{
		Name:        tc.Name,
		Description: tc.Description,
		InputSchema: tc.BuildInputSchema(),
	}, func(ctx context.Context, args map[string]any) (string, error) {
		user := userFromCtx(ctx)
		if !c.PermissionService.CheckTool(user, tc.Name) {
			return jsonString(map[string]any{"success": false, "error": "Access denied: user '" + user + "' cannot execute tool '" + tc.Name + "'"})
		}
		result, err := c.QueryService.ExecuteTemplate(ctx, tc, args, user)
		if err != nil {
			return jsonString(map[string]any{"success": false, "error": "Error executing tool '" + tc.Name + "': " + err.Error()})
		}
		return jsonString(map[string]any{
			"columns":   result.Columns,
			"rows":      result.Rows,
			"row_count": result.RowCount,
		})
	})
}

// helpers

func parseConnectionArg(args map[string]any) (models.ConnectionConfig, error) {
	var conn models.ConnectionConfig
	switch v := args["connection"].(type) {
	case map[string]any:
		b, err := json.Marshal(v)
		if err != nil {
			return conn, fmt.Errorf("invalid connection: %w", err)
		}
		if err := json.Unmarshal(b, &conn); err != nil {
			return conn, fmt.Errorf("invalid connection: %w", err)
		}
	case string:
		if err := json.Unmarshal([]byte(v), &conn); err != nil {
			return conn, fmt.Errorf("invalid connection: %w", err)
		}
	default:
		return conn, fmt.Errorf("connection must be an object")
	}
	return conn, nil
}

func parseInputSchemaArg(args map[string]any) ([]byte, error) {
	switch v := args["input_schema"].(type) {
	case string:
		return []byte(v), nil
	case map[string]any:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("invalid input_schema: %w", err)
		}
		return b, nil
	default:
		return nil, fmt.Errorf("input_schema must be a JSON Schema object")
	}
}

func schemaObject(props map[string]any, required []string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	out := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func prop(t, desc string) map[string]any {
	return map[string]any{"type": t, "description": desc}
}

func propWithDefault(t, desc string, def any) map[string]any {
	return map[string]any{"type": t, "description": desc, "default": def}
}

func stringArg(args map[string]any, key string) string {
	if v, ok := args[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
		return fmt.Sprintf("%v", v)
	}
	return ""
}

func intArg(args map[string]any, key string, def int) int {
	if v, ok := args[key]; ok {
		switch n := v.(type) {
		case float64:
			return int(n)
		case int:
			return n
		case int64:
			return int(n)
		}
	}
	return def
}

func jsonString(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
