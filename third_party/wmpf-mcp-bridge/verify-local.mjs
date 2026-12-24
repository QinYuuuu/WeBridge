import fs from 'node:fs';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
const settings = JSON.parse(fs.readFileSync(new URL('./.local/settings.json', import.meta.url), 'utf8'));
const client = new Client({ name: 'local-install-verifier', version: '1.0.0' });
const transport = new StreamableHTTPClientTransport(new URL(`http://127.0.0.1:43827/mcp?token=${settings.token}`));
try {
  await client.connect(transport);
  const list = await client.listTools();
  const status = await client.callTool({ name: 'status', arguments: {} });
  console.log(JSON.stringify({ server: client.getServerVersion(), toolCount: list.tools.length, hasStart: list.tools.some(t => t.name === 'wmpf_start'), status }, null, 2));
} finally {
  await client.close();
}
