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
