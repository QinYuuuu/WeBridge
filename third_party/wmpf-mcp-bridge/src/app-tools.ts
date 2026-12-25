import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";

export const appIdSchema = z.string().trim().regex(/^wx[a-zA-Z0-9]+$/).describe("AppID from list_miniapps. Omit to use the shared default.");

type RunForApp = (id: string | undefined, force: boolean, run: () => Promise<CallToolResult>) => Promise<CallToolResult>;

// Add app_id at registration so tools/list and validation use the same schema.
export function appTools(server: McpServer, runForApp: RunForApp) {
  return function register<S extends z.ZodRawShape>(
    name: string,
    config: { description: string; inputSchema: S },
    handler: (args: z.output<z.ZodObject<S>>) => Promise<CallToolResult>
  ) {
    const inputSchema: z.ZodRawShape = { ...config.inputSchema, app_id: appIdSchema.optional() };
    server.registerTool(name, { ...config, inputSchema }, async ({ app_id, ...args }) => {
      const force = args.force === true || args.forceSelect === true;
      return runForApp(app_id as string | undefined, force, () => handler(args as z.output<z.ZodObject<S>>));
    });
  };
}
export type RegisterAppTool = ReturnType<typeof appTools>;
