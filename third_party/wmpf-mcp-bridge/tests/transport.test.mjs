import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";

test("MCP requires a token and supports authenticated sessions", { timeout: 20_000 }, async t => {
  const token = "transport-test-token";
  const child = spawn(process.execPath, [fileURLToPath(new URL("../dist/index.js", import.meta.url))], {
    env: { ...process.env, MCP_HOST: "127.0.0.1", MCP_PORT: "0", MCP_TOKEN: token },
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
