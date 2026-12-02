# MCP Apps

adb-link 内置四个 [MCP Apps](https://modelcontextprotocol.io)（SEP-1865）视图。支持
Apps 的宿主会在对应工具返回结果时内联渲染；查询类 App 保留纯文本回退，不支持的客户端不受影响。
管理控制台刻意不提供文本回退——管理操作不允许退化成模型可见的工具调用。

| 资源 URI | 绑定工具 | 渲染内容 |
|---|---|---|
| `ui://adb-link/datasources.html` | `list_datasources` | 数据源卡片：类型徽标、`server_info`（版本、sql_mode、时区、扩展）、搜索过滤 |
| `ui://adb-link/query-result.html` | `execute_query` | 分页结果表格、列类型、截断提示、“加载更多” |
| `ui://adb-link/explain-plan.html` | `explain_query` | 执行计划树 + 风险高亮（MySQL、PostgreSQL、SQLite、ClickHouse、TiDB、MSSQL） |
| `ui://adb-link/admin.html` | `open_datasource_admin` | 管理控制台：数据源/工具双 Tab、卡片网格、新增/编辑弹窗、凭据经 bridge 直接提交 |

## 管理控制台

管理工具（`register_datasource`、`update_datasource`、`unregister_datasource`、
`register_tool`、`update_tool`、`unregister_tool`、`list_datasources_admin`、
`list_tools_admin`）带 `_meta.ui.visibility: ["app"]` 与 `AdminOnly`。服务端对
非管理员隐藏 `tools/list` 条目、不写入 initialize instructions，并拒绝其
`tools/call`（`forbidden: admin privileges required`）。管理员能在 `tools/list`
看到它们（`cacheScope: private`），以便符合规范的宿主转发 App 的 bridge 调用；
忽略 `visibility` 的宿主仍会在管理员会话里暴露工具名。建议管理操作使用独立的
管理员 key，不要挂在面向模型的会话上。

流程：管理员调用 `open_datasource_admin` → 宿主渲染 `admin.html` → 页面调用
`list_datasources_admin` / `list_tools_admin`，表单经 `McpApp.callTool` 提交。
密码在 App 中输入、直接送到服务端，列表中以 `***` 返回，不写日志、不回显给模型。
删除使用两步确认按钮，因为沙箱 App 无法调用 `window.confirm`。

### stdio

宿主实现 MCP Apps 时，stdio 下同样可用这些资源与工具。管理员身份沿用
`permission` 文档：未配置任何 users 时所有身份（包括 `mcp_stdio_user`）都是
管理员，本地开发开箱即用；一旦存在 `users` 文档，就要给 `mcp_stdio_user`
或其组加 `admin: true`（见 `conf/mcp_stdio.yaml.example`），否则管理能力
fail closed。不支持 Apps 的宿主仍可通过 REST 管理端点操作，管理员校验一致。

## 协议接入

- 服务端在 `capabilities.extensions` 中声明扩展 `io.modelcontextprotocol/ui`，
  MIME 类型为 `text/html;profile=mcp-app`。
- 每个工具携带 `_meta.ui.resourceUri`；`ui://` 资源经 `resources/read` 以相同
  MIME 返回。
- 资源的 `_meta.ui.csp` 置为空域名列表，沿用默认的严格策略：仅允许内联
  `<script>`/`<style>`，不允许外部源。CSS 与 JS 在构建期全部内联
  （`internal/mcp/ui_embed.go`）。
- UI 工具同时返回 `structuredContent`（解析后的 JSON）与文本 `content`。App 优先
  读取 `structuredContent`，回退到文本部分。

## 查询分页

分页在客户端完成。`execute_query` 返回 `truncated: true` 时，“加载更多”会用
`limit = min(limit * 2, 10000)` 重新调用同一 `tools/call execute_query`，并用更大的
结果集整体替换表格（重跑结果已包含此前所有行，因此不追加、不重复）；
请求期间保留滚动位置。不引入 offset 分页，因此无需按方言改写 SQL。

## 执行计划风险

计划视图会把结果归一化为树，并标记：

- **高** — 全表扫描（`type=ALL`、`Seq Scan`、`SCAN TABLE`）、filesort / 临时表、
  无索引 join（`Using join buffer`）、估算行数 > 1e6。
- **中** — 选择性过低（`filtered < 10%`）、成本明显偏高。
- **低** — 提示性信息。

无法识别的格式直接显示原始计划并给出提示，不做猜测。

## 本地预览

`scripts/mcp-apps-preview/` 提供零依赖预览宿主：

```bash
# 在仓库根目录启动：宿主按路径加载 /internal/mcp/ui/* 与 ./mock/*
python3 -m http.server 8787
# 浏览器打开 http://localhost:8787/scripts/mcp-apps-preview/
```

预览宿主加载相同的内联页面，应答 AppBridge 握手，注入 mock 输入/结果，并用截断
数据模拟“加载更多”。

> **未在真实 Apps 宿主中验证。** 协议字段与预览宿主均有测试覆盖，但 Claude
> Desktop / VS Code 等真实宿主的渲染效果未在当前环境验证。

## 传输说明

- HTTP 传输为 Stateless，POST 返回单个 JSON 响应（`JSONResponse` 模式）。
- `normalizeMCPHeaders` 会为缺少头的 POST 补上 `Content-Type: application/json`
  与 `Accept: application/json, text/event-stream`，README 中的 curl 示例保持可用。
- SDK 限制请求体 4 MiB；SQL 请求远小于此。
- 不支持 JSON-RPC batch。
