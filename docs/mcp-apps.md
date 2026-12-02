# MCP Apps

adb-link ships four [MCP Apps](https://modelcontextprotocol.io) (SEP-1865) views. A
compatible host renders them inline when the bound tool returns a result; the
query apps also have a plain-text fallback, so clients without Apps support keep
working. The admin console has no text fallback by design — management must not
degrade into model-visible tool calls.

| Resource URI | Bound tool | What it renders |
|---|---|---|
| `ui://adb-link/datasources.html` | `list_datasources` | Datasource cards with type badges, `server_info` (version, sql_mode, timezone, extensions), search filter |
| `ui://adb-link/query-result.html` | `execute_query` | Paginated result table, column types, truncation indicator, "load more" |
| `ui://adb-link/explain-plan.html` | `explain_query` | Execution plan tree with risk highlighting (MySQL, PostgreSQL, SQLite, ClickHouse, TiDB, MSSQL) |
| `ui://adb-link/admin.html` | `open_datasource_admin` | Admin console: datasource/tool tabs, card grids, create/edit dialogs, credentials submitted over the bridge |

## Admin console

Management tools (`register_datasource`, `update_datasource`,
`unregister_datasource`, `register_tool`, `update_tool`, `unregister_tool`,
`list_datasources_admin`, `list_tools_admin`) carry
`_meta.ui.visibility: ["app"]` and `AdminOnly`. The
server hides them from non-admin `tools/list`, omits them from initialize
instructions, and rejects non-admin `tools/call` with `forbidden: admin
privileges required`. Admins see them in `tools/list` (marked `cacheScope:
private`) so spec-compliant hosts can forward the App's bridge calls; compliant
hosts hide app-only tools from the model, but hosts that ignore `visibility`
will show the tool names in an admin session. Keep management on a dedicated
admin key rather than a model-facing session.

Flow: admin calls `open_datasource_admin` → host renders `admin.html` → the page
calls `list_datasources_admin`/`list_tools_admin` and submits the forms via
`McpApp.callTool`. Passwords are typed into the App, sent straight to the
server, masked as `***` in listings, and never logged or echoed by the model.
Deleting uses a two-step button because sandboxed Apps cannot call
`window.confirm`.

### stdio

The same resources and tools work over stdio when the host implements MCP
Apps. Admin status follows `permission` documents: with no users configured
every identity (including `mcp_stdio_user`) is admin, so local development works
out of the box; once a `users` document exists, grant `admin: true` to
`mcp_stdio_user` or its group (see `conf/mcp_stdio.yaml.example`), otherwise
management fails closed. Hosts without Apps support can still manage through
the REST endpoints, which enforce the same admin check.

## Protocol wiring

- The server advertises the extension `io.modelcontextprotocol/ui` with MIME type
  `text/html;profile=mcp-app` in `capabilities.extensions`.
- Each tool carries `_meta.ui.resourceUri`; each `ui://` resource is served with
  the same MIME type through `resources/read`.
- Resources set `_meta.ui.csp` to empty domain lists, so the default restrictive
  policy applies: inline `<script>`/`<style>` only, no external origins. All CSS
  and JS is inlined at build time (`internal/mcp/ui_embed.go`).
- UI tools return `structuredContent` (the parsed JSON payload) plus a text
  `content` part. The Apps read `structuredContent` first and fall back to the
  text part.

## Query result pagination

Pagination is client-side. When `execute_query` reports `truncated: true`, the
"load more" button re-runs the same `tools/call execute_query` with
`limit = min(limit * 2, 10000)` and replaces the table with the larger result set
(the re-run already includes the earlier rows). The app keeps the scroll
position while the request is in flight. There is no offset-based pagination, so
no per-dialect SQL changes are required.

## Explain plan risks

The explain view normalizes the plan into a tree and flags:

- **High** — full table scan (`type=ALL`, `Seq Scan`, `SCAN TABLE`), filesort /
  temporary table, join without index (`Using join buffer`), estimated rows > 1e6.
- **Medium** — low selectivity (`filtered < 10%`), noticeably high cost.
- **Low** — informational notes.

Unrecognized formats show the raw plan with a hint instead of guessing.

## Local preview

A dependency-free host lives in `scripts/mcp-apps-preview/`:

```bash
# from the repository root: the host loads /internal/mcp/ui/* and ./mock/* by path
python3 -m http.server 8787
# open http://localhost:8787/scripts/mcp-apps-preview/
```

The preview serves the same inline-built pages, answers the AppBridge handshake,
injects mock tool input/results, and simulates "load more" with truncated data.

> **Not verified in a real Apps host.** The protocol fields and preview host are
> covered by tests, but rendering inside Claude Desktop / VS Code / other Apps
> hosts has not been validated in this environment.

## Transport notes

- HTTP transport is stateless and answers POSTs with a single JSON body
  (`JSONResponse` mode).
- `normalizeMCPHeaders` fills in `Content-Type: application/json` and
  `Accept: application/json, text/event-stream` for POSTs that omit them, so the
  curl examples in the README keep working.
- Request bodies are limited to 4 MiB by the SDK; SQL payloads are far smaller.
- Batch JSON-RPC is not supported.
