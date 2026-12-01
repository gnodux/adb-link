/* MCP Apps AppBridge (dependency-free, ES2019).
   JSON-RPC 2.0 over window.parent.postMessage with targetOrigin "*".
   Exposes window.McpApp. Handlers may be registered before init(); host
   notifications are buffered until the initialize handshake completes. */
(function (global) {
  'use strict';

  /* Idempotent: a page may load bridge.js directly and also receive the
     same implementation inlined into the page by the server. */
  if (global.McpApp) return;

  var PROTOCOL_VERSION = '2026-01-26';
  var REQUEST_TIMEOUT_MS = 30000;

  var pending = {};
  var nextId = 1;
  var initialized = false;
  var initPromise = null;
  var hostContext = {};
  var queue = [];
  var tornDown = false;

  var handlers = {
    toolInput: [],
    toolResult: [],
    toolCancelled: [],
    hostContext: []
  };

  var NOTIFICATION_KEYS = {
    'ui/notifications/tool-input': 'toolInput',
    'ui/notifications/tool-result': 'toolResult',
    'ui/notifications/tool-cancelled': 'toolCancelled',
    'ui/notifications/host-context-changed': 'hostContext'
  };

  function isObject(value) {
    return value !== null && typeof value === 'object';
  }

  function post(message) {
    if (!global.parent) return;
    try {
      global.parent.postMessage(message, '*');
    } catch (err) {
      /* Host may have gone away; nothing useful to do. */
    }
  }

  function notify(method, params) {
    var message = { jsonrpc: '2.0', method: method };
    if (params !== undefined) message.params = params;
    post(message);
  }

  function request(method, params) {
    var id = nextId++;
    return new Promise(function (resolve, reject) {
      var entry = { resolve: resolve, reject: reject, timer: 0 };
      entry.timer = global.setTimeout(function () {
        if (pending[String(id)]) {
          delete pending[String(id)];
          reject(new Error('MCP Apps request timed out: ' + method));
        }
      }, REQUEST_TIMEOUT_MS);
      pending[String(id)] = entry;
      var message = { jsonrpc: '2.0', id: id, method: method };
      if (params !== undefined) message.params = params;
      post(message);
    });
  }

  function clearHandlers() {
    handlers.toolInput = [];
    handlers.toolResult = [];
    handlers.toolCancelled = [];
    handlers.hostContext = [];
    queue = [];
  }

  function applyHostContext(context) {
    if (!isObject(context)) return;
    hostContext = Object.assign({}, hostContext, context);

    var theme = context.theme;
    if (theme === 'dark' || theme === 'light') {
      document.documentElement.setAttribute('data-theme', theme);
    } else if (theme === 'system') {
      document.documentElement.removeAttribute('data-theme');
    }

    var variables = context.styles && context.styles.variables;
    if (isObject(variables)) {
      Object.keys(variables).forEach(function (key) {
        var value = variables[key];
        if (typeof value === 'string' || typeof value === 'number') {
          try {
            document.documentElement.style.setProperty(key, String(value));
          } catch (err) {
            /* Ignore invalid custom property names. */
          }
        }
      });
    }
  }

  function deliver(key, params) {
    if (tornDown) return;
    if (key === 'hostContext') applyHostContext(params);
    var list = handlers[key] || [];
    for (var i = 0; i < list.length; i += 1) {
      try {
        list[i](params);
      } catch (err) {
        if (global.console) global.console.error('[McpApp] notification handler failed', err);
      }
    }
  }

  function dispatchNotification(method, params) {
    if (method === 'ui/resource-teardown') {
      tornDown = true;
      clearHandlers();
      return;
    }
    var key = NOTIFICATION_KEYS[method];
    if (!key) return;
    if (!initialized) {
      queue.push({ key: key, params: params });
      return;
    }
    deliver(key, params);
  }

  function onMessage(event) {
    var data = event && event.data;
    if (!isObject(data) || data.jsonrpc !== '2.0') return;

    var hasId = data.id !== undefined && data.id !== null;

    if (hasId && (Object.prototype.hasOwnProperty.call(data, 'result') ||
        Object.prototype.hasOwnProperty.call(data, 'error'))) {
      var key = String(data.id);
      var entry = pending[key];
      if (!entry) return;
      delete pending[key];
      if (entry.timer) global.clearTimeout(entry.timer);
      if (data.error) {
        var message = isObject(data.error) ? (data.error.message || 'MCP Apps error') : 'MCP Apps error';
        entry.reject(new Error(String(message)));
      } else {
        entry.resolve(data.result);
      }
      return;
    }

    if (typeof data.method !== 'string') return;

    if (hasId) {
      /* Request initiated by the host. */
      if (data.method === 'ui/resource-teardown') {
        tornDown = true;
        clearHandlers();
        post({ jsonrpc: '2.0', id: data.id, result: {} });
      } else {
        post({
          jsonrpc: '2.0',
          id: data.id,
          error: { code: -32601, message: 'Method not found: ' + data.method }
        });
      }
      return;
    }

    dispatchNotification(data.method, data.params);
  }

  function measure() {
    var doc = document.documentElement;
    var body = document.body;
    var height = Math.max(
      doc ? doc.scrollHeight : 0,
      body ? body.scrollHeight : 0,
      doc ? doc.clientHeight : 0
    );
    var width = Math.max(doc ? doc.scrollWidth : 0, body ? body.scrollWidth : 0);
    return { width: Math.round(width), height: Math.round(height) };
  }

  var lastSize = { width: -1, height: -1 };
  var sizeScheduled = false;
  var resizeObservers = [];

  function sendSizeNow() {
    if (!initialized) return;
    var size = measure();
    if (Math.abs(size.width - lastSize.width) < 2 && Math.abs(size.height - lastSize.height) < 2) {
      return;
    }
    lastSize = size;
    notify('ui/notifications/size-changed', { width: size.width, height: size.height });
  }

  function setSize() {
    if (sizeScheduled) return;
    sizeScheduled = true;
    var run = function () {
      sizeScheduled = false;
      sendSizeNow();
    };
    if (typeof global.requestAnimationFrame === 'function') {
      global.requestAnimationFrame(run);
    } else {
      global.setTimeout(run, 16);
    }
  }

  function observeResize() {
    if (typeof global.ResizeObserver !== 'function') return;
    var targets = [document.documentElement, document.body];
    targets.forEach(function (target) {
      if (!target) return;
      try {
        var observer = new global.ResizeObserver(function () { setSize(); });
        observer.observe(target);
        resizeObservers.push(observer);
      } catch (err) {
        /* Older engines: fall back to the window resize listener. */
      }
    });
  }

  function init(options) {
    if (initPromise) return initPromise;
    options = options || {};
    var clientInfo = {
      name: options.name || 'adb-link-app',
      version: options.version || '0.0.0'
    };

    initPromise = request('ui/initialize', {
      protocolVersion: PROTOCOL_VERSION,
      appCapabilities: {},
      clientInfo: clientInfo
    }).then(function (result) {
      var context = isObject(result) && isObject(result.hostContext) ? result.hostContext : {};
      applyHostContext(context);
      initialized = true;
      notify('ui/notifications/initialized', {});
      var buffered = queue.slice();
      queue = [];
      buffered.forEach(function (item) { deliver(item.key, item.params); });
      observeResize();
      global.addEventListener('resize', setSize);
      setSize();
      return hostContext;
    }).catch(function (err) {
      initPromise = null;
      throw err;
    });

    return initPromise;
  }

  function register(name) {
    return function (fn) {
      if (typeof fn !== 'function') return function () {};
      if (tornDown) return function () {};
      handlers[name].push(fn);
      return function () {
        var index = handlers[name].indexOf(fn);
        if (index >= 0) handlers[name].splice(index, 1);
      };
    };
  }

  function extractData(result) {
    if (!isObject(result)) return result === undefined ? null : result;
    if (isObject(result.structuredContent)) return result.structuredContent;
    if (Array.isArray(result.structuredContent)) return result.structuredContent;

    if (Array.isArray(result.content)) {
      for (var i = 0; i < result.content.length; i += 1) {
        var item = result.content[i];
        if (item && item.type === 'text' && typeof item.text === 'string') {
          try {
            return JSON.parse(item.text);
          } catch (err) {
            return { text: item.text };
          }
        }
      }
    }

    /* Tolerate hosts that hand over an unwrapped tool result. */
    if (Array.isArray(result.rows) || Object.prototype.hasOwnProperty.call(result, 'columns')) {
      return result;
    }
    return { text: '' };
  }

  function openLink(url) {
    var target = String(url == null ? '' : url);
    return request('ui/open-link', { url: target }).then(function () {
      return true;
    }, function () {
      try {
        global.open(target, '_blank', 'noopener');
      } catch (err) {
        /* Sandboxed without allow-popups; host must handle it. */
      }
      return false;
    });
  }

  function updateModelContext(text) {
    return request('ui/update-model-context', {
      content: [{ type: 'text', text: String(text == null ? '' : text) }]
    }).then(function (result) { return result; }, function () { return null; });
  }

  function requestDisplayMode(mode) {
    var wanted = String(mode || 'inline');
    return request('ui/request-display-mode', { mode: wanted }).then(function (result) {
      if (isObject(result) && typeof result.mode === 'string') return result.mode;
      return wanted;
    }, function () {
      return wanted;
    });
  }

  global.addEventListener('message', onMessage);

  global.McpApp = {
    protocolVersion: PROTOCOL_VERSION,
    init: init,
    onToolInput: register('toolInput'),
    onToolResult: register('toolResult'),
    onToolCancelled: register('toolCancelled'),
    onHostContext: register('hostContext'),
    callTool: function (name, args) {
      return request('tools/call', {
        name: String(name || ''),
        arguments: isObject(args) ? args : {}
      });
    },
    openLink: openLink,
    updateModelContext: updateModelContext,
    requestDisplayMode: requestDisplayMode,
    setSize: setSize,
    extractData: extractData,
    getHostContext: function () { return hostContext; }
  };
}(window));
