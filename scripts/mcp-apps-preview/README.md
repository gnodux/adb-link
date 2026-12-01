# MCP Apps 预览宿主

离线预览 `internal/mcp/ui/` 下的四个 MCP Apps 页面（数据源、查询结果、执行计划、数据源管理）。
该目录只用于本地开发与验收，**不是**真实的 MCP Apps 宿主，也不连接任何模型或数据库。

## 运行

必须从**仓库根目录**启动静态服务器，否则 iframe 无法访问 `/internal/mcp/ui/...`：

```bash
cd /mnt/projects/personal/adb-link   # 仓库根目录
python3 -m http.server 8787
```

然后打开：

```
http://localhost:8787/scripts/mcp-apps-preview/
```

不要直接用 `file://` 打开：`fetch` 和 `postMessage` 的源检查会失效，mock 数据也无法加载。

宿主会把 `styles.css` 与 `bridge.js` 读取后替换页面里的
`/*@@STYLES@@*/`、`/*@@BRIDGE@@*/` 占位符，再通过 `iframe.srcdoc` 注入，
与 Go 服务端内联资源的行为一致。

## 可以测试什么

- **数据源**：搜索过滤、类型/影子徽标、方言信息、server_info chips、扩展标签、特性折叠、空状态。
- **查询结果**：粘性表头、行悬停高亮、NULL 样式、数字右对齐、长文本点击展开、50/100/200 分页、
  “加载更多”以更大 limit 重跑 `execute_query` 并整体替换表格（重跑结果已含之前所有行）、错误横幅。
- **执行计划**：顶部“计划格式”切换 mysql/postgresql/sqlite/clickhouse/tidb/mssql，查看解析出的节点树、
  风险徽标（高/中/低）、“树 / 原始”切换、总成本与估算行数 chips。
- **数据源管理**：`open_datasource_admin` 绑定的管理页。加载后通过 bridge 调 `list_datasources_admin` /
  `list_tools_admin`；表单直接提交 `register_datasource` / `register_tool`（密码只出现在本次 args，提交后清空，
  预览 mock 也只保存 `***`）；删除使用两步确认（沙箱内不可用 `window.confirm`）。
  预览宿主在内存里模拟这四个管理工具与两个列表，未知工具返回 isError。
- **宿主能力**：右上角切换亮/暗主题（会向 iframe 发送 `host-context-changed`），
  “重新发送”会重放 tool-input / tool-result，右下角消息日志记录最近 20 条双向 JSON-RPC 方法。
- **尺寸自适应**：拖动窗口宽度，最小到 360px；app 通过 `ui/notifications/size-changed` 调整 iframe 高度（320–900）。

## 文件说明

| 路径 | 作用 |
| --- | --- |
| `index.html` | 宿主页面：应用选择、主题、格式选择、事件日志、iframe |
| `host.js` | 宿主侧 AppBridge：initialize、tools/call、尺寸、主题、日志 |
| `mock/list_datasources.json` | 4 个数据源 fixture（mysql/postgresql/clickhouse/sqlite） |
| `mock/execute_query.json` | 100 行查询结果 fixture（truncated=true，limit=100） |
| `mock/explain_query.json` | 6 种方言的执行计划 fixture |

页面本身位于：

- `/internal/mcp/ui/datasources.html`
- `/internal/mcp/ui/query-result.html`
- `/internal/mcp/ui/explain-plan.html`
- 共享样式 `/internal/mcp/ui/styles.css`
- 共享桥接 `/internal/mcp/ui/bridge.js`

## 构建说明（给 Go 侧）

三个 HTML 中各有一个 `<style>/*@@STYLES@@*/</style>` 和 `<script>/*@@BRIDGE@@*/</script>` 占位符。
Go 服务端在注册 `ui://` 资源时，把 `styles.css` 与 `bridge.js` 的内容分别替换进这两个占位符即可，
无需 npm 或任何前端构建步骤。

预期资源 URI：

- `ui://adb-link/datasources.html`
- `ui://adb-link/query-result.html`
- `ui://adb-link/explain-plan.html`

所有数据库返回的字符串均通过 `textContent` / DOM API 渲染，不拼接 `innerHTML`。

## 限制

- 这是离线宿主模拟：`tools/call` 返回确定性 mock 数据（`execute_query` 最多 10000 行）。
- mock 通过相对路径 `mock/*.json` 加载；若从其他目录提供文件，页面会显示错误横幅并在日志中记录。
- iframe 使用 `sandbox="allow-scripts"`（无 `allow-same-origin`），与真实 MCP Apps 隔离模型一致。
