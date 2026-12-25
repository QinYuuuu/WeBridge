import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { setTimeout as sleep } from "node:timers/promises";
import { WebSocketServer } from "ws";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";

async function startBridge(t, autoUrl = "") {
  const token = "transport-test-token";
  const child = spawn(process.execPath, [fileURLToPath(new URL("../dist/index.js", import.meta.url))], {
    env: { ...process.env, MCP_HOST: "127.0.0.1", MCP_PORT: "0", MCP_TOKEN: token, WMPF_AUTO_CDP_URL: autoUrl },
    stdio: ["ignore", "pipe", "pipe"],
    windowsHide: true
  });
  t.after(async () => {
    if (child.exitCode === null && child.signalCode === null) {
      const exited = once(child, "exit");
      child.kill();
      await exited;
    }
  });
  let output = "";
  child.stderr.on("data", data => { output += data; });
  const url = await new Promise((resolve, reject) => {
    const timeout = setTimeout(() => reject(new Error(`Bridge did not start: ${output}`)), 10_000);
    child.once("error", error => { clearTimeout(timeout); reject(error); });
    child.once("exit", code => { clearTimeout(timeout); reject(new Error(`Bridge exited (${code}): ${output}`)); });
    child.stdout.on("data", data => {
      output += data;
      const match = output.match(/MCP URL: (http:\/\/127\.0\.0\.1:\d+\/mcp)\?token=/);
      if (match) { clearTimeout(timeout); resolve(new URL(match[1])); }
    });
  });

  return { url, token, output };
}

test("MCP requires a token and supports authenticated sessions", { timeout: 20_000 }, async t => {
  const { url, token, output } = await startBridge(t);
  const home = await fetch(new URL("/", url));
  const html = await home.text();
  assert.ok(html.includes(url.href));
  assert.ok(!html.includes(token));
  assert.ok(!output.includes(token));
  for (const method of ["POST", "GET", "DELETE"]) {
    for (const search of ["", "?token=wrong-token"]) {
      const response = await fetch(`${url}${search}`, { method });
      assert.equal(response.status, 401);
      await response.text();
    }
  }
  url.searchParams.set("token", token);
  for (const method of ["GET", "DELETE"]) {
    const response = await fetch(url, { method });
    assert.equal(response.status, 400, "Missing session should be a protocol error, not an authentication failure");
    await response.text();
  }

  const client = new Client({ name: "transport-test", version: "1.0.0" });
  const transport = new StreamableHTTPClientTransport(url);
  t.after(() => client.close());
  await client.connect(transport);
  const { tools } = await client.listTools();
  assert.ok(tools.some(tool => tool.name === "status"));
  assert.ok(tools.some(tool => tool.name === "wmpf_start"));
  assert.ok(transport.sessionId);
  const deleted = await fetch(url, { method: "DELETE", headers: { "mcp-session-id": transport.sessionId } });
  assert.equal(deleted.status, 200);
  await deleted.text();
});

async function waitFor(read, accept, timeout = 5500) {
  const deadline = Date.now() + timeout;
  let value;
  do {
    value = await read();
    if (accept(value)) return value;
    await sleep(50);
  } while (Date.now() < deadline);
  assert.fail(`Timed out waiting for ${accept}. Last value: ${JSON.stringify(value)}`);
}

async function frameBridge(t, { replayContext, workerReady }) {
  const proxy = new WebSocketServer({ host: "127.0.0.1", port: 0 });
  await once(proxy, "listening");
  t.after(() => {
    for (const ws of proxy.clients) ws.terminate();
    proxy.close();
  });
  const attached = [], refreshes = [];
  const frame = { targetId: "frame", type: "page", url: "https://servicewechat.com/wxtest/135/page-frame.html" };
  const worker = { targetId: "worker", type: "worker", url: "" };
  proxy.on("connection", ws => {
    let frameEnabled = false;
    ws.on("message", raw => {
      const { id, method, params, sessionId } = JSON.parse(raw);
      const reply = result => ws.send(JSON.stringify({ id, result, sessionId }));
      const created = contextId => ws.send(JSON.stringify({
        sessionId, method: "Runtime.executionContextCreated", params: { context: { id: contextId, name: "" } }
      }));
      if (method === "Target.getTargets") {
        reply({ targetInfos: [worker, frame] });
      } else if (method === "Target.attachToTarget") {
        attached.push(params.targetId);
        reply({ sessionId: params.targetId });
      } else if (method === "Runtime.enable") {
        if (sessionId === "worker") {
          created(1);
        } else if (!frameEnabled) {
          frameEnabled = true;
          created(1);
          if (refreshes.length && replayContext) created(17);
        }
        reply({});
      } else if (method === "Runtime.disable") {
        refreshes.push(sessionId);
        if (!replayContext) {
          ws.send(JSON.stringify({ id, sessionId, error: { code: -32601, message: "Unsupported" } }));
          return;
        }
        frameEnabled = false;
        reply({});
      } else if (method === "Runtime.evaluate") {
        if (sessionId === "worker" && !workerReady) return; // unresponsive worker
        reply({ result: { value: { hasWxRequest: sessionId === "worker" || params.contextId === 17 } } });
      } else assert.fail(`Unexpected command ${method}`);
    });
  });
  const { url, token } = await startBridge(t, `ws://127.0.0.1:${proxy.address().port}`);
  url.searchParams.set("token", token);
  const client = new Client({ name: "frame-test", version: "1.0" });
  t.after(() => client.close());
  await client.connect(new StreamableHTTPClientTransport(url));
  const call = async (name, args = {}) => JSON.parse((await client.callTool({ name, arguments: args })).content[0].text);
  return { call, attached, refreshes };
}

test("replays missing page-frame contexts before waiting for stalled workers", async t => {
  const { call, attached, refreshes } = await frameBridge(t, { replayContext: true, workerReady: false });
  const ready = await waitFor(() => call("status"), s => s.appserviceState === "READY");
  assert.equal(ready.appserviceSelected.contextId, 17);
  assert.equal((await call("select_appservice_context", { force: true })).selected.sessionId, "frame");
  assert.deepEqual(attached, ["frame"]);
  assert.deepEqual(refreshes, ["frame"]);
});

test("limits page-frame refreshes and still selects a worker AppService", async t => {
  const { call, attached, refreshes } = await frameBridge(t, { replayContext: false, workerReady: true });
  const ready = await waitFor(() => call("status"), s => s.appserviceState === "READY");
  assert.equal(ready.appserviceSelected.sessionId, "worker");
  assert.equal((await call("select_appservice_context", { force: true })).selected.sessionId, "worker");
  assert.deepEqual(attached, ["frame", "worker"]);
  assert.deepEqual(refreshes, ["frame"]);
});

test("Worker waits for a mini program, selects once and recovers after context and socket loss", { timeout: 25_000 }, async t => {
  let debuggerReady = false;
  const proxy = new WebSocketServer({ host: "127.0.0.1", port: 0, verifyClient: () => debuggerReady });
  await once(proxy, "listening");
  t.after(() => {
    for (const ws of proxy.clients) ws.terminate();
    proxy.close();
  });
  const commands = [];
  let socket, release, contextId = 1, hasWx = false, connections = 0;
  proxy.on("connection", ws => {
    socket = ws;
    connections++;
    let waiting = true;
    ws.on("message", raw => {
      const { id, method, sessionId } = JSON.parse(raw);
      commands.push(method);
      const reply = result => ws.send(JSON.stringify({ id, result, sessionId }));
      if (method === "Target.getTargets") {
        const respond = () => reply({ targetInfos: [{ targetId: "page", type: "page" }] });
        if (waiting) {
          release = () => { waiting = false; release = undefined; respond(); };
        } else respond();
      } else if (method === "Target.attachToTarget") {
        reply({ sessionId: "app" });
      } else if (method === "Runtime.enable") {
        ws.send(JSON.stringify({ sessionId, method: "Runtime.executionContextCreated", params: { context: { id: contextId } } }));
        reply({});
      } else if (method === "Runtime.evaluate") {
        reply({ result: { value: { hasWxRequest: hasWx } } });
      } else assert.fail(`Unexpected background command ${method}`);
    });
  });
  const { url, token } = await startBridge(t, `ws://127.0.0.1:${proxy.address().port}`);
  url.searchParams.set("token", token);
  const client = new Client({ name: "auto-selection-test", version: "1.0" });
  t.after(() => client.close());
  await client.connect(new StreamableHTTPClientTransport(url));
  const call = async (name, args = {}) => JSON.parse((await client.callTool({ name, arguments: args })).content[0].text);
  const status = () => call("status");
  await waitFor(status, s => s.appserviceState === "DISCONNECTED" && !s.cdpConnected);
  debuggerReady = true;
  await waitFor(status, s => s.appserviceState === "WAITING_MINIAPP" && release);
  const manual = call("select_appservice_context", { force: true });
  await sleep(200);
  assert.deepEqual(commands, ["Target.getTargets"]);
  release();
  await waitFor(status, s => s.appserviceState === "SELECTING");
  assert.equal((await manual).ok, false);
  hasWx = true;
  const ready = await waitFor(status, s => s.appserviceState === "READY");
  assert.equal(ready.appserviceSelected.contextId, 1);
  assert.equal(commands.filter(m => m === "Target.attachToTarget").length, 1);
  assert.equal(commands.filter(m => m === "Runtime.evaluate").length, 2);
  const count = commands.length;
  await sleep(2200);
  assert.equal(commands.length, count, "no polling while ready");

  contextId++;
  socket.send(JSON.stringify({ method: "Runtime.executionContextsCleared", sessionId: "app", params: {} }));
  await waitFor(status, s => !s.appserviceSelected);
  await waitFor(status, s => s.appserviceSelected?.contextId === 2);

  socket.close();
  await waitFor(status, s => s.appserviceState === "DISCONNECTED" && !s.appserviceSelected);
  await waitFor(status, s => s.appserviceState === "WAITING_MINIAPP" && release);
  assert.equal(connections, 2);
  contextId++;
  release();
  await waitFor(status, s => s.appserviceSelected?.contextId === 3);
  assert.equal(commands.filter(m => m === "Target.attachToTarget").length, 2);
});

test("mini program sessions stay isolated across simultaneous calls, default changes and detach", { timeout: 20_000 }, async t => {
  const proxy = new WebSocketServer({ host: "127.0.0.1", port: 0 });
  await once(proxy, "listening");
  t.after(() => {
    for (const ws of proxy.clients) ws.terminate();
    proxy.close();
  });
  const frame = (app, id) => ({ targetId: id, type: "page", url: `https://servicewechat.com/${app}/1/page-frame.html` });
  const frames = [frame("wxA", "a"), frame("wxB", "b")];
  const enabled = new Set(), hooks = new Set();
  let socket;
  proxy.on("connection", ws => {
    socket = ws;
    ws.on("message", raw => {
      const { id, method, params, sessionId } = JSON.parse(raw);
      const reply = result => ws.send(JSON.stringify({ id, result, sessionId }));
      const event = (method, params) => ws.send(JSON.stringify({ method, params, sessionId }));
      const value = value => reply({ result: { value } });
      const appId = sessionId === "a" ? "wxA" : "wxB";
      if (method === "Target.getTargets") reply({ targetInfos: frames });
      else if (method === "Target.attachToTarget") reply({ sessionId: params.targetId });
      else if (method === "Runtime.enable") {
        if (!enabled.has(sessionId)) {
          enabled.add(sessionId);
          event("Runtime.executionContextCreated", { context: { id: 3 } });
          event("Runtime.consoleAPICalled", { type: "log", args: [appId] });
          event("Network.requestWillBeSent", { requestId: "same", request: { url: "https://example.test/" + appId } });
        }
        reply({});
      } else if (method === "Runtime.evaluate") {
        const expression = params.expression;
        if (expression.includes("hasWxRequest")) value({ hasWxRequest: true, appId, title: appId });
        else if (expression.includes("appInfo:")) {
          assert.equal(params.contextId, 3);
          setTimeout(() => value({ ok: true, appInfo: { appId } }), sessionId === "a" ? 40 : 5);
        } else if (expression.includes("__WMPF_MCP_WX_REQUESTS__") && !expression.startsWith("(() => Array.isArray")) {
          hooks.add(sessionId);
          value({ ok: true });
        } else if (expression.includes("__WMPF_MCP_WX_REQUESTS__") && hooks.has(sessionId)) {
          value([{ id: "mock", url: "https://example.test/hooked/" + appId }]);
        } else if (expression.includes("__WMPF_MCP_")) value([]);
        else value({ appId, contextId: params.contextId });
      } else if (method === "Network.getResponseBody") reply({ body: appId });
      else if (method === "Network.enable") reply({ appId });
      else assert.fail(`Unexpected command ${method}`);
    });
  });

  const { url, token } = await startBridge(t, `ws://127.0.0.1:${proxy.address().port}`);
  url.searchParams.set("token", token);
  const client = new Client({ name: "multi-app", version: "1" });
  t.after(() => client.close());
  await client.connect(new StreamableHTTPClientTransport(url));
  const call = async (name, args = {}) => JSON.parse((await client.callTool({ name, arguments: args })).content[0].text);
  const a = { app_id: "wxA" }, b = { app_id: "wxB" };
  const { tools } = await client.listTools();
  for (const name of ["wmpf_start", "miniapp_get_routes", "runtime_eval_appservice", "get_all_requests", "hook_wx_request"]) {
    const schema = tools.find(t => t.name === name).inputSchema;
    assert.ok(schema.properties.app_id, name);
    assert.ok(!schema.required?.includes("app_id"), name);
  }
  await waitFor(() => call("status"), s => s.selected_app_id === "wxA");
  const list = await call("list_miniapps");
  assert.deepEqual(list.items.map(i => [i.app_id, i.selected, i.contextId]), [["wxA", true, 3], ["wxB", false, 3]]);
  assert.equal((await call("select_miniapp", b)).ok, true);
  const routes = await Promise.all([call("miniapp_get_routes", a), call("miniapp_get_routes"), call("miniapp_get_routes", b)]);
  assert.deepEqual(routes.map(r => r.appInfo.appId), ["wxA", "wxB", "wxB"]);
  assert.equal((await call("runtime_eval", { ...a, expression: "page" })).result.result.value.appId, "wxA");
  assert.equal((await call("runtime_eval_appservice", { ...a, expression: "app" })).result.result.value.contextId, 3);
  assert.equal((await call("network_enable", a)).result.appId, "wxA");
  const start = await call("wmpf_start", { ...a, enableHooks: false, captureSnapshot: false });
  assert.equal(start.network.result.appId, "wxA");
  assert.equal(start.appservice.selected.sessionId, "a");
  assert.equal((await call("status")).selected_app_id, "wxB");
  assert.equal((await call("get_recent_console", b)).events[0].sessionId, "b");
  assert.equal((await call("get_response_body", { ...a, requestId: "same" })).result.body, "wxA");
  assert.equal((await call("get_response_body", { ...b, requestId: 'cdp:["a","same"]' })).ok, false);
  await call("hook_wx_request", a);
  const [ra, rb] = await Promise.all([call("get_all_requests", a), call("get_all_requests", b)]);
  assert.deepEqual(ra.requests.map(r => r.url).sort(), ["https://example.test/hooked/wxA", "https://example.test/wxA"]);
  assert.deepEqual(rb.requests.map(r => r.url), ["https://example.test/wxB"]);
  const visit = await call("miniapp_auto_visit", { ...a, routes: ["pages/mock"], dryRun: false, requireConfirm: true });
  assert.equal(visit.total, 1);
  assert.equal((await call("miniapp_visit_status", b)).total, 0);
  assert.equal((await call("miniapp_visit_status", a)).total, 1);
  assert.equal((await call("select_miniapp", { app_id: "wxUnknown" })).ok, false);
  assert.equal((await call("status")).selected_app_id, "wxB");
  frames.pop();
  socket.send(JSON.stringify({ method: "Target.detachedFromTarget", params: { sessionId: "b" } }));
  await waitFor(() => call("status"), s => !s.appserviceSelected);
  assert.equal((await call("miniapp_get_routes")).ok, false);
  assert.equal((await call("miniapp_get_routes", b)).ok, false);
  assert.equal((await call("miniapp_get_routes", a)).appInfo.appId, "wxA");
  frames.push(frame("wxB", "b2"));
  await waitFor(() => call("status"), s => s.appserviceSelected?.sessionId === "b2");
  assert.equal((await call("select_miniapp", { app_id: null })).automatic, true);
  await waitFor(() => call("status"), s => s.selected_app_id === "wxA");
});
