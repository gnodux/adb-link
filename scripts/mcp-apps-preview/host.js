/* Offline MCP Apps host simulation for adb-link UI preview.
   Serves as the parent window for the three static app pages. */
(function () {
  'use strict';

  var PROTOCOL_VERSION = '2026-01-26';
  var MAX_LOG = 20;

  var APPS = {
    datasources: {
      title: '数据源',
      page: '/internal/mcp/ui/datasources.html',
      mock: 'list_datasources.json'
    },
    query: {
      title: '查询结果',
      page: '/internal/mcp/ui/query-result.html',
      mock: 'execute_query.json'
    },
    explain: {
      title: '执行计划',
      page: '/internal/mcp/ui/explain-plan.html',
      mock: 'explain_query.json'
    },
    admin: {
      title: '数据源管理',
      page: '/internal/mcp/ui/admin.html'
    }
  };

  var EXPLAIN_DATASOURCES = {
    mysql: 'shop_mysql',
    postgresql: 'analytics_pg',
    sqlite: 'local_sqlite',
    clickhouse: 'logs_clickhouse',
    tidb: 'shop_tidb',
    mssql: 'crm_mssql'
  };

  var THEME_VARIABLES = {
    light: {
      '--bg': '#f5f7fa',
      '--panel': '#ffffff',
      '--fg': '#1b2026',
      '--muted': '#5d6a76',
      '--border': '#dce2e8',
      '--accent': '#2f6fed',
      '--accent-fg': '#ffffff',
      '--danger': '#c22f2f',
      '--warn': '#9a6200',
      '--ok': '#1c7a45'
    },
    dark: {
      '--bg': '#131619',
      '--panel': '#1b1f24',
      '--fg': '#e7eaee',
      '--muted': '#9aa6b2',
      '--border': '#2c333b',
      '--accent': '#5b8ef7',
      '--accent-fg': '#08101f',
      '--danger': '#ff7373',
      '--warn': '#e3a63c',
      '--ok': '#5fcf8d'
    }
  };

  var frame = document.getElementById('app-frame');
  var appSelect = document.getElementById('app-select');
  var formatSelect = document.getElementById('format-select');
  var formatField = document.getElementById('format-field');
  var themeBtn = document.getElementById('theme-btn');
  var resendBtn = document.getElementById('resend-btn');
  var clearLogBtn = document.getElementById('clear-log');
  var logList = document.getElementById('log-list');
  var stageTitle = document.getElementById('stage-title');

  var state = {
    app: 'datasources',
    format: 'mysql',
    theme: 'light',
    initialized: false,
    sequence: 0,
    /* In-memory admin dataset for the admin app mocks. Secrets are stored
       masked: the preview must never reflect a submitted password back. */
    admin: { datasources: [], tools: [] }
  };

  var entries = [];

  function isObj(value) {
    return value !== null && typeof value === 'object' && !Array.isArray(value);
  }

  function post(message) {
    if (!frame.contentWindow) return;
    frame.contentWindow.postMessage(message, '*');
  }

  function log(direction, text, isError) {
    entries.push({
      direction: direction,
      text: text,
      error: !!isError,
      time: new Date().toLocaleTimeString('zh-CN', { hour12: false })
    });
    if (entries.length > MAX_LOG) entries = entries.slice(entries.length - MAX_LOG);
    renderLog();
  }

  function renderLog() {
    logList.textContent = '';
    entries.forEach(function (entry) {
      var item = document.createElement('li');
      item.className = 'log-item ' + entry.direction + (entry.error ? ' err' : '');
      var dir = document.createElement('span');
      dir.className = 'log-dir';
      dir.textContent = entry.direction === 'in' ? '←' : '→';
      var text = document.createElement('span');
      text.className = 'log-text';
      text.textContent = entry.text;
      var time = document.createElement('span');
      time.className = 'log-time';
      time.textContent = entry.time;
      item.appendChild(dir);
      item.appendChild(text);
      item.appendChild(time);
      logList.appendChild(item);
    });
    logList.scrollTop = logList.scrollHeight;
  }

  function send(method, params) {
    var message = { jsonrpc: '2.0', method: method };
    if (params !== undefined) message.params = params;
    post(message);
    log('out', method);
  }

  function reply(id, result) {
    post({ jsonrpc: '2.0', id: id, result: result });
    log('out', '响应 #' + id);
  }

  function replyError(id, code, message) {
    post({ jsonrpc: '2.0', id: id, error: { code: code, message: message } });
    log('out', '错误响应 #' + id + ' ' + message, true);
  }

  function themeVariables(theme) {
    var source = THEME_VARIABLES[theme] || THEME_VARIABLES.light;
    var out = {};
    Object.keys(source).forEach(function (key) { out[key] = source[key]; });
    return out;
  }

  function hostContext() {
    return {
      theme: state.theme,
      styles: { variables: themeVariables(state.theme) },
      containerDimensions: {
        width: frame.clientWidth || 800,
        height: frame.clientHeight || 620
      },
      availableDisplayModes: ['inline']
    };
  }

  /* ---------- deterministic query mock ---------- */

  var NAMES = ['张伟', '王芳', '李娜', '刘洋', '陈静', '杨磊', '赵敏', '黄强'];

  function mockQuery(args) {
    var limit = parseInt(args && args.limit, 10);
    if (!isFinite(limit) || limit <= 0) limit = 100;
    limit = Math.min(limit, 10000);

    var rows = [];
    for (var i = 1; i <= limit; i += 1) {
      var created = new Date(Date.UTC(2026, 0, 1) + i * 3600 * 1000)
        .toISOString()
        .replace('.000Z', 'Z');
      var amount = Math.round((((i * 7919) % 500000) / 100) * 100) / 100;
      var notes = i % 7 === 0
        ? null
        : '这是一条用于演示长文本截断与展开的备注，包含订单来源、物流状态与客服跟进记录。订单编号 ' +
          (100000 + i) + '，请结合上下文查看。';
      rows.push([
        i,
        NAMES[i % NAMES.length] + ' · #' + i,
        'user' + i + '@example.com',
        created,
        amount,
        notes
      ]);
    }

    return {
      columns: [
        { name: 'id', type: 'int' },
        { name: 'name', type: 'varchar' },
        { name: 'email', type: 'varchar' },
        { name: 'created_at', type: 'timestamp' },
        { name: 'amount', type: 'decimal' },
        { name: 'notes', type: 'text' }
      ],
      rows: rows,
      row_count: limit,
      execution_time_ms: Math.round((8 + limit * 0.06) * 100) / 100,
      truncated: limit < 10000,
      limit: limit
    };
  }

  function adminResult(data) {
    return {
      content: [{ type: 'text', text: JSON.stringify(data) }],
      structuredContent: data
    };
  }

  function adminError(message) {
    return {
      isError: true,
      content: [{ type: 'text', text: 'Error: ' + message }]
    };
  }

  function maskSecrets(cfg) {
    var copy = JSON.parse(JSON.stringify(cfg));
    if (copy.connection && copy.connection.password) copy.connection.password = '***';
    if (isObj(copy.options)) {
      Object.keys(copy.options).forEach(function (key) {
        if (/pass|secret|token|key|credential|auth/i.test(key)) copy.options[key] = '***';
      });
    }
    return copy;
  }

  function mergeOptions(base, incoming) {
    var out = JSON.parse(JSON.stringify(base || {}));
    Object.keys(incoming || {}).forEach(function (key) {
      var value = incoming[key];
      if (/pass|secret|token|key|credential|auth/i.test(key) && value === '***' &&
          Object.prototype.hasOwnProperty.call(out, key)) {
        return;
      }
      if (isObj(value) && isObj(out[key])) {
        out[key] = mergeOptions(out[key], value);
      } else {
        out[key] = JSON.parse(JSON.stringify(value));
      }
    });
    return out;
  }

  function callAdminTool(name, args) {
    if (name === 'list_datasources_admin') return adminResult(state.admin.datasources);
    if (name === 'list_tools_admin') return adminResult(state.admin.tools);

    if (name === 'register_datasource') {
      if (!args.name) return adminError('name is required');
      if (state.admin.datasources.some(function (d) { return d.name === args.name; })) {
        return adminError('datasource ' + args.name + ' already exists');
      }
      var cfg = {
        kind: 'datasource',
        name: String(args.name),
        type: String(args.type || ''),
        description: String(args.description || ''),
        connection: isObj(args.connection) ? args.connection : {},
        options: isObj(args.options) ? args.options : undefined
      };
      state.admin.datasources.push(maskSecrets(cfg));
      log('out', 'mock 注册数据源 ' + cfg.name);
      return adminResult({ success: true, name: cfg.name, persisted_to: '/preview/datasource-' + cfg.name + '.yaml' });
    }

    if (name === 'unregister_datasource') {
      var before = state.admin.datasources.length;
      state.admin.datasources = state.admin.datasources.filter(function (d) { return d.name !== args.name; });
      if (state.admin.datasources.length === before) return adminError('datasource ' + args.name + ' not found');
      log('out', 'mock 删除数据源 ' + args.name);
      return adminResult({ success: true, name: args.name });
    }

    if (name === 'update_datasource') {
      var dsIndex = -1;
      state.admin.datasources.forEach(function (d, i) { if (d.name === args.name) dsIndex = i; });
      if (dsIndex < 0) return adminError('datasource ' + args.name + ' not found');
      var old = state.admin.datasources[dsIndex];
      var incoming = isObj(args.connection) ? JSON.parse(JSON.stringify(args.connection)) : {};
      if (!incoming.password || incoming.password === '***') {
        incoming.password = old.connection ? old.connection.password : '';
      }
      var nextOptions = isObj(args.options) ? mergeOptions(old.options || {}, args.options) : old.options;
      var updated = {
        kind: 'datasource',
        name: old.name,
        type: String(args.type || old.type || ''),
        description: String(args.description || ''),
        shadow: old.shadow,
        enable: old.enable,
        connection: incoming,
        options: nextOptions
      };
      state.admin.datasources[dsIndex] = maskSecrets(updated);
      log('out', 'mock 更新数据源 ' + old.name);
      return adminResult({ success: true, name: old.name, persisted_to: '/preview/datasource-' + old.name + '.yaml' });
    }

    if (name === 'register_tool') {
      if (!args.name) return adminError('name is required');
      if (!state.admin.datasources.some(function (d) { return d.name === args.datasource; })) {
        return adminError('datasource ' + args.datasource + ' not found');
      }
      if (state.admin.tools.some(function (t) { return t.name === args.name; })) {
        return adminError('tool ' + args.name + ' already exists');
      }
      var tool = {
        kind: 'tool',
        name: String(args.name),
        description: String(args.description || ''),
        datasource: String(args.datasource || ''),
        database: String(args.database || ''),
        template: String(args.template || ''),
        input_schema: args.input_schema
      };
      state.admin.tools.push(tool);
      log('out', 'mock 注册工具 ' + tool.name);
      return adminResult({ success: true, name: tool.name, persisted_to: '/preview/tool-' + tool.name + '.yaml' });
    }

    if (name === 'update_tool') {
      var toolIndex = -1;
      state.admin.tools.forEach(function (t, i) { if (t.name === args.name) toolIndex = i; });
      if (toolIndex < 0) return adminError('tool ' + args.name + ' not found');
      if (!state.admin.datasources.some(function (d) { return d.name === args.datasource; })) {
        return adminError('datasource ' + args.datasource + ' not found');
      }
      var oldTool = state.admin.tools[toolIndex];
      state.admin.tools[toolIndex] = {
        kind: 'tool',
        name: oldTool.name,
        description: String(args.description || ''),
        datasource: String(args.datasource || ''),
        database: String(args.database || ''),
        template: String(args.template || ''),
        enable: oldTool.enable,
        parameters: oldTool.parameters,
        input_schema: args.input_schema || oldTool.input_schema
      };
      log('out', 'mock 更新工具 ' + oldTool.name);
      return adminResult({ success: true, name: oldTool.name, persisted_to: '/preview/tool-' + oldTool.name + '.yaml' });
    }

    if (name === 'unregister_tool') {
      var n = state.admin.tools.length;
      state.admin.tools = state.admin.tools.filter(function (t) { return t.name !== args.name; });
      if (state.admin.tools.length === n) return adminError('tool ' + args.name + ' not found');
      log('out', 'mock 删除工具 ' + args.name);
      return adminResult({ success: true, name: args.name });
    }

    if (name === 'open_datasource_admin') {
      return adminResult({ success: true, admin_ui: 'ui://adb-link/admin.html' });
    }
    return adminError('unknown admin tool: ' + name);
  }

  var ADMIN_TOOLS = {
    list_datasources_admin: true,
    list_tools_admin: true,
    register_datasource: true,
    update_datasource: true,
    unregister_datasource: true,
    register_tool: true,
    update_tool: true,
    unregister_tool: true,
    open_datasource_admin: true
  };

  function callTool(params) {
    var name = params && params.name;
    var args = (params && isObj(params.arguments)) ? params.arguments : {};

    if (ADMIN_TOOLS[name]) return callAdminTool(name, args);

    if (name === 'execute_query') {
      var result = mockQuery(args);
      return {
        content: [{ type: 'text', text: JSON.stringify(result) }],
        structuredContent: result
      };
    }

    var generic = {
      ok: true,
      tool: name || 'unknown',
      note: '预览宿主未实现该工具的完整逻辑，已返回模拟结果。',
      arguments: args
    };
    return {
      content: [{ type: 'text', text: JSON.stringify(generic) }],
      structuredContent: generic
    };
  }

  /* ---------- mock fixtures ---------- */

  function loadMock(file) {
    return fetch('mock/' + file, { cache: 'no-store' }).then(function (response) {
      if (!response.ok) throw new Error('HTTP ' + response.status + ' · ' + file);
      return response.json();
    });
  }

  function buildPayload(fixture) {
    if (state.app === 'datasources') {
      return {
        input: {},
        result: {
          content: [{ type: 'text', text: JSON.stringify(fixture) }],
          structuredContent: fixture
        }
      };
    }

    if (state.app === 'query') {
      return {
        input: {
          datasource_name: 'shop_mysql',
          database: 'shop',
          sql: 'SELECT id, name, email, created_at, amount, notes FROM orders ORDER BY created_at DESC LIMIT 100',
          limit: 100
        },
        result: {
          content: [{ type: 'text', text: JSON.stringify(fixture) }],
          structuredContent: fixture
        }
      };
    }

    var selected = isObj(fixture) ? fixture[state.format] : null;
    if (!selected) throw new Error('mock 中缺少 ' + state.format + ' 的执行计划');
    return {
      input: {
        datasource_name: EXPLAIN_DATASOURCES[state.format] || 'shop_mysql',
        database: state.format === 'clickhouse' ? 'analytics' : 'shop',
        sql: 'SELECT o.id, o.amount, u.name FROM orders o JOIN users u ON u.id = o.user_id WHERE o.created_at > ? ORDER BY o.created_at DESC',
        timeout_seconds: 30
      },
      result: {
        content: [{ type: 'text', text: JSON.stringify(selected) }],
        structuredContent: selected
      }
    };
  }

  function sendData() {
    if (!state.initialized) {
      log('out', '尚未初始化，等待 ui/initialize', true);
      return;
    }
    if (state.app === 'admin') {
      /* The admin app pulls its own data through tools/call. */
      log('out', '管理 App 通过 bridge 自行加载数据');
      return;
    }
    var app = APPS[state.app];
    var sequence = ++state.sequence;
    log('out', '加载 mock/' + app.mock);

    loadMock(app.mock).then(function (fixture) {
      if (sequence !== state.sequence) return;
      var payload = buildPayload(fixture);
      send('ui/notifications/tool-input', { arguments: payload.input });
      window.setTimeout(function () {
        if (sequence !== state.sequence) return;
        if (!state.initialized) return;
        send('ui/notifications/tool-result', payload.result);
      }, 60);
    }).catch(function (err) {
      if (sequence !== state.sequence) return;
      log('out', 'mock 加载失败: ' + err.message, true);
      send('ui/notifications/tool-result', {
        isError: true,
        content: [{
          type: 'text',
          text: 'Error: 无法加载 mock 数据（' + err.message + '）。请确认从仓库根目录通过 HTTP 提供文件。'
        }]
      });
    });
  }

  /* ---------- app -> host messages ---------- */

  function handleRequest(message) {
    var method = message.method;
    var params = isObj(message.params) ? message.params : {};

    if (method === 'ui/initialize') {
      reply(message.id, {
        protocolVersion: PROTOCOL_VERSION,
        hostContext: hostContext()
      });
      return;
    }

    if (method === 'tools/call') {
      reply(message.id, callTool(params));
      return;
    }

    if (method === 'ui/open-link') {
      var url = typeof params.url === 'string' ? params.url : '';
      log('out', 'open-link ' + url);
      try {
        window.open(url, '_blank', 'noopener');
      } catch (err) {
        log('out', 'open-link 被浏览器拦截', true);
      }
      reply(message.id, {});
      return;
    }

    if (method === 'ui/update-model-context') {
      var text = '';
      if (Array.isArray(params.content)) {
        text = params.content.map(function (item) {
          return item && typeof item.text === 'string' ? item.text : '';
        }).join(' ');
      }
      log('out', 'update-model-context: ' + text.slice(0, 80));
      reply(message.id, {});
      return;
    }

    if (method === 'ui/request-display-mode') {
      reply(message.id, { mode: params.mode === 'fullscreen' ? 'fullscreen' : 'inline' });
      return;
    }

    replyError(message.id, -32601, 'Method not found: ' + method);
  }

  function handleNotification(message) {
    var method = message.method;
    var params = isObj(message.params) ? message.params : {};

    if (method === 'ui/notifications/initialized') {
      state.initialized = true;
      sendData();
      return;
    }

    if (method === 'ui/notifications/size-changed') {
      var height = Number(params.height);
      if (isFinite(height)) {
        var clamped = Math.max(320, Math.min(900, Math.round(height)));
        frame.style.height = clamped + 'px';
      }
    }
  }

  window.addEventListener('message', function (event) {
    if (!frame.contentWindow || event.source !== frame.contentWindow) return;
    var message = event.data;
    if (!isObj(message) || message.jsonrpc !== '2.0') return;

    if (typeof message.method === 'string') {
      var suffix = message.id !== undefined && message.id !== null ? ' #' + message.id : '';
      log('in', message.method + suffix);
      if (message.id !== undefined && message.id !== null) handleRequest(message);
      else handleNotification(message);
      return;
    }

    if (message.id !== undefined && message.id !== null) {
      if (message.error) log('in', '错误响应 #' + message.id + ' ' + message.error.message, true);
      else log('in', '响应 #' + message.id);
    }
  });

  /* ---------- controls ---------- */

  /* ---------- page loading (inline assets like the Go server) ---------- */

  var assetsPromise = null;

  function fetchText(url) {
    return fetch(url, { cache: 'no-store' }).then(function (response) {
      if (!response.ok) throw new Error(url + ': HTTP ' + response.status);
      return response.text();
    });
  }

  function loadAssets() {
    if (!assetsPromise) {
      assetsPromise = Promise.all([
        fetchText('/internal/mcp/ui/styles.css'),
        fetchText('/internal/mcp/ui/bridge.js')
      ]).then(function (parts) {
        return { styles: parts[0], bridge: parts[1] };
      });
    }
    return assetsPromise;
  }

  function loadPage(app) {
    state.initialized = false;
    return Promise.all([fetchText(APPS[app].page), loadAssets()]).then(function (parts) {
      var html = parts[0]
        .replace('/*@@STYLES@@*/', function () { return parts[1].styles; })
        .replace('/*@@BRIDGE@@*/', function () { return parts[1].bridge; });
      frame.srcdoc = html;
    }).catch(function (err) {
      log('in', '加载页面失败: ' + err.message, true);
    });
  }

  function applyTheme(theme) {
    state.theme = theme;
    document.documentElement.setAttribute('data-theme', theme);
    themeBtn.textContent = theme === 'dark' ? '亮色' : '暗色';
  }

  themeBtn.addEventListener('click', function () {
    applyTheme(state.theme === 'dark' ? 'light' : 'dark');
    send('ui/notifications/host-context-changed', {
      theme: state.theme,
      styles: { variables: themeVariables(state.theme) }
    });
  });

  resendBtn.addEventListener('click', function () {
    if (!state.initialized) {
      log('out', '应用尚未初始化，无法重新发送', true);
      return;
    }
    sendData();
  });

  appSelect.addEventListener('change', function () {
    var app = APPS[appSelect.value] ? appSelect.value : 'datasources';
    state.app = app;
    state.initialized = false;
    state.sequence += 1;
    formatField.classList.toggle('hidden', app !== 'explain');
    stageTitle.textContent = APPS[app].title;
    loadPage(app);
    log('out', '切换应用: ' + APPS[app].title);
  });

  formatSelect.addEventListener('change', function () {
    state.format = formatSelect.value;
    if (state.app === 'explain' && state.initialized) sendData();
  });

  clearLogBtn.addEventListener('click', function () {
    entries = [];
    renderLog();
  });

  frame.addEventListener('load', function () {
    log('in', 'iframe 已加载');
  });

  function loadAdminFixtures() {
    return Promise.all([
      loadMock('admin_datasources.json').catch(function () { return []; }),
      loadMock('admin_tools.json').catch(function () { return []; })
    ]).then(function (parts) {
      state.admin.datasources = Array.isArray(parts[0]) ? parts[0] : [];
      state.admin.tools = Array.isArray(parts[1]) ? parts[1] : [];
    });
  }

  applyTheme(state.theme);
  stageTitle.textContent = APPS[state.app].title;
  renderLog();
  // Load admin fixtures before booting the page: the admin App calls
  // list_datasources_admin/list_tools_admin during its own init, so a race
  // here would render an empty console.
  loadAdminFixtures().then(function () {
    loadPage(state.app);
  });
}());
