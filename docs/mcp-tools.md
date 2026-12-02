---
title: MCP Tools
---

# MCP Tools Reference

ADB-Link implements the [Model Context Protocol (MCP)](https://modelcontextprotocol.io) with full JSON-RPC 2.0 support. All tools are available via `tools/call` method.

## Transport Modes

| Mode | Command | Use Case |
|------|---------|----------|
| stdio | `adb-link run-mcp` | IDE/agent integration (Claude Desktop, Cursor) |
| HTTP | `adb-link run-all` | Remote access, multi-client |

---

## Tool List

### list_datasources

List all available datasources.

**Arguments:** none

**Response:**
```json
{
  "datasources": [
    {
      "name": "my-postgres",
      "type": "postgresql",
      "description": "Production PostgreSQL"
    }
  ]
}
```

---

### list_databases

List databases in a datasource.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `datasource_name` | string | Yes | Target datasource |

**Response:**
```json
[
  {"name": "mydb", "comment": "Main database"},
  {"name": "analytics", "comment": ""}
]
```

---

### get_schema

Get full schema (tables and columns) for a database.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `datasource_name` | string | Yes | Target datasource |
| `database` | string | Yes | Target database |

---

### get_table_info

Get detailed column information for a specific table.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `datasource_name` | string | Yes | Target datasource |
| `database` | string | Yes | Target database |
| `table` | string | Yes | Table name |

---

### get_view_info

Get detailed column information for a specific view.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `datasource_name` | string | Yes | Target datasource |
| `database` | string | Yes | Target database |
| `view` | string | Yes | View name |

---

### execute_query

Execute a SQL or DSL query.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `datasource_name` | string | Yes | Target datasource |
| `database` | string | Yes | Target database |
| `sql` | string | Yes | SQL/DSL query string |

**Response:**
```json
{
  "columns": ["id", "username", "created_at"],
  "rows": [[1, "alice", "2026-03-15"]],
  "row_count": 1
}
```

---

### explain_query

Get the execution plan for a query.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `datasource_name` | string | Yes | Target datasource |
| `database` | string | Yes | Target database |
| `sql` | string | Yes | SQL query to explain |

---

### submit_async_query

Submit a long-running query for async execution.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `datasource_name` | string | Yes | Target datasource |
| `database` | string | Yes | Target database |
| `sql` | string | Yes | SQL query |

**Response:**
```json
{
  "query_id": "abc123-def456"
}
```

---

### get_async_query_status

Check the status of an async query.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `query_id` | string | Yes | Async query ID |

**Response:**
```json
{
  "query_id": "abc123-def456",
  "status": "completed"
}
```

Status values: `pending`, `running`, `completed`, `failed`, `cancelled`

---

### get_async_query_result

Retrieve the result of a completed async query.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `query_id` | string | Yes | Async query ID |

---

## Management tools (admin, app-only)

Management tools never reach the model. They are marked
`_meta.ui.visibility: ["app"]`, omitted from `tools/list` for non-admins and
from the initialize instructions, and `tools/call` is rejected with
`forbidden: admin privileges required` unless the caller holds an admin grant
(`admin: true` on a permission document). Administrators normally use them
through the `open_datasource_admin` MCP App, whose HTML form submits passwords
over the bridge so credentials never pass through the model. The REST
management endpoints enforce the same admin check.

### register_tool

Register a dynamic query tool at runtime.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `name` | string | Yes | Tool name (letters, digits, `.`, `_`, `-`) |
| `description` | string | Yes | Tool description |
| `datasource` | string | Yes | Target datasource (must exist) |
| `database` | string | No | Target database |
| `template` | string | Yes | SQL/DSL template with `:param` placeholders |
| `input_schema` | object | Yes | JSON Schema object describing the input |

---

### unregister_tool

Remove a dynamic tool.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `name` | string | Yes | Tool name to remove |

---

### update_tool

Update an existing dynamic tool in place. The name is immutable. Omitted
legacy `parameters` or `input_schema` values are preserved; the tool is
re-registered immediately after the config is persisted.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `name` | string | Yes | Existing tool name (cannot be changed) |
| `description` | string | Yes | Tool description |
| `datasource` | string | Yes | Target datasource (must exist) |
| `database` | string | No | Target database |
| `template` | string | Yes | SQL/DSL template with `:param` placeholders |
| `input_schema` | object | Yes | JSON Schema object describing the input |

---

### register_datasource

Validate, register, and persist a datasource. The config file is written
atomically with `0600` permissions; validation errors are redacted before
they are returned.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `name` | string | Yes | Datasource name (letters, digits, `.`, `_`, `-`) |
| `type` | string | Yes | Database type |
| `connection` | object | Yes | Connection details (`host`, `port`, `username`, `password`, `default_database`, `path`) |
| `description` | string | No | Description |
| `options` | object | No | Extra options (pool size, timeouts, ...) |

---

### update_datasource

Update an existing datasource in place. The name is immutable. A blank or
`***` password keeps the stored password; sensitive option values sent back as
`***` are merged with the stored values. Connectivity is re-validated only when
the type, connection, or options change.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `name` | string | Yes | Existing datasource name (cannot be changed) |
| `type` | string | Yes | Database type |
| `connection` | object | Yes | Connection details (`host`, `port`, `username`, `password`, `default_database`, `path`) |
| `description` | string | No | Description |
| `options` | object | No | Extra options; omitted keeps stored options |

---

### unregister_datasource

Remove a datasource at runtime, closing cached connections and deleting its
config file.

**Arguments:**

| Name | Type | Required | Description |
|------|------|----------|-------------|
| `name` | string | Yes | Datasource name to remove |

---

### list_datasources_admin / list_tools_admin

Admin-only, app-only listings used by the admin console. Datasource entries
are returned with passwords and sensitive option values masked as `***`.

---

### open_datasource_admin

Model-visible entry point for administrators. It is bound to
`ui://adb-link/admin.html`; calling it returns the admin console resource
reference. Non-admins get `forbidden` both in `tools/list` and `tools/call`.

---

## Dynamic Tools

Any tool registered via `register_tool` (API or MCP) becomes immediately available as a new MCP tool. Dynamic tools appear in `tools/list` and can be called like built-in tools. Management tools (`register_*`, `update_*`, `unregister_*`, `list_*_admin`) are the exception: they stay app-only and admin-gated.

Example -- register and call a custom tool:

```json
// 1. Register
{
  "jsonrpc": "2.0", "id": 1, "method": "tools/call",
  "params": {
    "name": "register_tool",
    "arguments": {
      "name": "get_active_users",
      "description": "Get active users from the last N days",
      "datasource": "my-postgres",
      "database": "mydb",
      "template": "SELECT * FROM users WHERE last_active > NOW() - INTERVAL ':days days'",
      "input_schema": {
        "type": "object",
        "properties": {"days": {"type": "integer", "description": "Number of days"}},
        "required": ["days"]
      }
    }
  }
}

// 2. Call the new tool
{
  "jsonrpc": "2.0", "id": 2, "method": "tools/call",
  "params": {
    "name": "get_active_users",
    "arguments": {"days": 7}
  }
}
```

---

## Permission Enforcement

MCP tools respect the same RBAC permissions as the REST API. The MCP stdio transport uses `mcp_stdio_user` as the default identity. Ensure this user has appropriate permissions configured.

Empty/anonymous users bypass permission checks (useful for local development).
