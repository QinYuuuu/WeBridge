import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { RegisterAppTool } from "./app-tools.js";
import { z } from "zod";
import path from "node:path";
import { cloudCallExpression, cloudHookExpression, cloudReferences, navigateExpression, navigationActionExpression, redirectGuardExpression, routesExpression } from "./runtime-tools.js";
import { summarizeCloudReferences } from "./cloud-analysis.js";
import { extractPackage, listPackages, readPackage } from "./wxapkg.js";
import { exportScan, scanDirectory, scanFiles } from "./scanner.js";
import { featureState, type RuntimeAccess } from "./feature-state.js";

export function registerFeatureTools(server: McpServer, registerAppTool: RegisterAppTool, runtime: RuntimeAccess): void {
  const state = featureState(runtime);
  const result = (handler: () => unknown | Promise<unknown>) => (async () => {
    try {
      const value = await handler();
      return { isError: !!value && typeof value === "object" && "ok" in value && value.ok === false, content: [{ type: "text" as const, text: JSON.stringify(value, null, 2) }] };
    }
    catch (error) { return { isError: true, content: [{ type: "text" as const, text: JSON.stringify({ok:false,error: error instanceof Error ? error.message : String(error)}) }] }; }
  })();
  const scanSchema = {
    rulesPath: z.string().optional(),
    maxFindings: z.number().int().min(1).max(5000).default(1000),
    maxFiles: z.number().int().min(1).max(20_000).default(5000),
    maxFileSize: z.number().int().min(1).max(20 * 1024 * 1024).default(5 * 1024 * 1024),
    fileTimeoutMs: z.number().int().min(100).max(10_000).default(2000)
  };

  registerAppTool("miniapp_get_routes", {description:"Enumerate main/subpackage routes and tabBar in the selected appservice.",inputSchema:{}}, async () =>
    result(() => runtime.evalAppservice(routesExpression())));
  registerAppTool("miniapp_get_current_route", {description:"Read the current mini program route and page stack from appservice.",inputSchema:{}}, async () =>
    result(() => runtime.evalAppservice(`(() => { const pages=typeof getCurrentPages==='function'?getCurrentPages():[];return {ok:true,route:pages.at(-1)?.route || pages.at(-1)?.__route__ || '',stack:pages.map(p=>({route:p.route||p.__route__||'',options:p.options||{}}))};})()`)));
  registerAppTool("miniapp_navigate", {
    description:"Navigate one mini program route using wx navigation APIs. Supports tabBar. dryRun previews without navigation.",
    inputSchema:{route:z.string().min(1).max(2048),dryRun:z.boolean().default(false)}
  }, async ({route,dryRun}) => result(() => dryRun ? {ok:true,dryRun:true,route} : runtime.evalAppservice(navigateExpression(route))));
  registerAppTool("miniapp_navigate_back", {
    description: "Go back through the mini program page stack. Validates delta against the current stack.",
    inputSchema: { delta: z.number().int().min(1).max(10).default(1), dryRun: z.boolean().default(false) }
  }, async ({ delta, dryRun }) => result(() => dryRun ? { ok: true, dryRun, delta } : runtime.evalAppservice(navigationActionExpression("back", delta))));
  registerAppTool("miniapp_refresh", {
    description: "Reload the current mini program route using reLaunch and URL-encoded current page options.",
    inputSchema: { dryRun: z.boolean().default(false) }
  }, async ({ dryRun }) => result(() => dryRun ? { ok: true, dryRun } : runtime.evalAppservice(navigationActionExpression("refresh"))));
  registerAppTool("miniapp_redirect_guard", {
    description: "Enable/disable automatic redirectTo/reLaunch blocking, inspect or clear blocked redirects. Captured fields are returned without masking. Bridge navigation bypasses its own guard. Re-enable after appservice recreation.",
    inputSchema: { action: z.enum(["enable", "disable", "status", "clear"]).default("status"), limit: z.number().int().min(1).max(300).default(100) }
  }, async ({ action, limit }) => result(() => runtime.evalAppservice(redirectGuardExpression(action, limit))));
  registerAppTool("miniapp_stop_visit", { description: "Request stop of the shared route traversal and interrupt its delay. An already dispatched navigation is allowed to settle.", inputSchema: {} }, async () => result(() => state.stopVisit()));
  registerAppTool("miniapp_visit_status", { description: "Get current/last route traversal progress, outcomes and stop reason.", inputSchema: {} }, async () => result(() => state.visitStatus()));
  registerAppTool("miniapp_auto_visit", {
    description:"Visit a bounded route list. Defaults to dry-run; actual traversal requires dryRun=false and requireConfirm=true. Reports each navigation outcome.",
    inputSchema:{routes:z.array(z.string().min(1).max(2048)).max(50).optional(),delay:z.number().int().min(100).max(5000).default(1000),maxPages:z.number().int().min(1).max(50).default(10),dryRun:z.boolean().default(true),requireConfirm:z.boolean().default(false)}
  }, async args => result(async () => {
    const info = await runtime.evalAppservice<{pages:string[]}>(routesExpression());
    const pages = [...new Set(args.routes || info.pages)].slice(0,args.maxPages);
    if (args.dryRun || !args.requireConfirm) return {ok:true,dryRun:true,routes:pages,message:"Set dryRun=false and requireConfirm=true to traverse routes."};
    const progress = await state.startVisit(pages, args.delay);
    return { ...progress, totalAvailable: (args.routes || info.pages).length, limitedByMaxPages: (args.routes || info.pages).length > pages.length };
  }));

  for (const [name,action,description] of [
    ["cloud_start_hook","start","Hook wx.cloud.callFunction in appservice, preserving calls and results across MCP tool invocations."],
    ["cloud_stop_hook","stop","Restore the original cloud callFunction and retain captured evidence."],
    ["cloud_clear_calls","clear","Clear captured cloud invocation records."]
  ] as const) registerAppTool(name,{description,inputSchema:{}},async()=>result(()=>runtime.evalAppservice(cloudHookExpression(action))));
  registerAppTool("cloud_get_calls",{description:"Read captured cloud invocation arguments, results, errors and call stacks without masking fields.",inputSchema:{limit:z.number().int().min(1).max(300).default(100)}},async({limit})=>
    result(()=>runtime.evalAppservice(cloudHookExpression("read",limit))));
  server.registerTool("cloud_manual_call",{
    description:"Preview or explicitly invoke a cloud function. Actual call requires dryRun=false and requireConfirm=true; no automatic replay.",
    inputSchema:{name:z.string().min(1).max(256),data:z.record(z.string(),z.unknown()).default({}),dryRun:z.boolean().default(true),requireConfirm:z.boolean().default(false)}
  },async({name,data,dryRun,requireConfirm})=>result(async()=>{
    if(dryRun || !requireConfirm) return {ok:true,dryRun:true,name,data:runtime.sanitize(data),message:"Set dryRun=false and requireConfirm=true to invoke this cloud function."};
    return runtime.sanitize(await runtime.evalAppservice(cloudCallExpression(name,data)));
  }));
  server.registerTool("cloud_static_scan",{
    description:"Scan loaded appservice script sources for cloud function, collection and storage references. Produces references, not vulnerability conclusions.",
    inputSchema:{maxScripts:z.number().int().min(1).max(200).default(50)}
  },async({maxScripts})=>result(async()=>{
    const {sessionId} = await runtime.selectAppservice();
    await runtime.cdp.send("Debugger.enable",{},10_000,sessionId);
    await new Promise(resolve=>setTimeout(resolve,300));
    const scripts = runtime.cdp.getScripts(sessionId);
    const references: ReturnType<typeof cloudReferences> = [];
    const errors: {scriptId:string;error:string}[] = [];
    let scanned = 0;
    let skippedScripts = 0;
    const started = Date.now();
    for(const script of scripts.slice(-maxScripts)) {
      if(Date.now()-started>20_000 || references.length>=5000) break;
      try {
        const source=await runtime.cdp.send("Debugger.getScriptSource",{scriptId:script.scriptId},3000,sessionId);
        const text = String(source.scriptSource || "");
        if (text.length > 5 * 1024 * 1024) { skippedScripts++; errors.push({ scriptId: script.scriptId, error: "Script exceeds 5 MiB" }); continue; }
        references.push(...cloudReferences(text,script.url));
        scanned++;
      } catch(error) {errors.push({scriptId:script.scriptId,error:String(error)});}
    }
    return {ok:true,scannedScripts:scanned,skippedScripts,totalScripts:scripts.length,truncated:scanned+errors.length<scripts.length || references.length>=1000,references:references.slice(0,1000),summaries:summarizeCloudReferences(references),errors};
  }));

  server.registerTool("wxapkg_list_packages",{
    description:"Find local wxapkg files. Optional baseDir; otherwise searches standard Windows/macOS cache paths. Does not need CDP.",
    inputSchema:{baseDir:z.string().optional(),limit:z.number().int().min(1).max(1000).default(300)}
  },async({baseDir,limit})=>result(async()=>({ok:true,...await listPackages(baseDir,limit)})));
  server.registerTool("wxapkg_decrypt",{
    description:"Decrypt V1MMWX or read plaintext wxapkg and extract into a NEW output directory. Rejects malformed indexes and unsafe archive paths. Does not need CDP.",
    inputSchema:{path:z.string().min(1),appId:z.string().optional(),outputDir:z.string().min(1)}
  },async({path,appId,outputDir})=>result(async()=>({ok:true,...await extractPackage(path,outputDir,appId)})));
  server.registerTool("scan_directory",{
    description:"Scan local source files for sensitive information. Values are redacted. Accepts a compatible secret_rules.json via rulesPath; does not need CDP.",
    inputSchema:{path:z.string().min(1),...scanSchema}
  },async({path,...options})=>result(async()=>state.saveScan(await scanDirectory(path,options,state.rules))));
  server.registerTool("scan_wxapkg",{
    description:"Decrypt/read wxapkg and scan its contents in memory without temporary extraction. Values are redacted; does not need CDP.",
    inputSchema:{wxapkgPath:z.string().min(1),appId:z.string().optional(),...scanSchema}
  },async({wxapkgPath,appId,...options})=>result(async()=>state.saveScan(await scanFiles(await readPackage(wxapkgPath,appId),options,state.rules))));
  server.registerTool("scan_rules_list", {
    description: "List bundled or selected rules, custom rules, enabled states and actual source/config paths. Does not need CDP.",
    inputSchema: { rulesPath: z.string().optional() }
  }, async ({ rulesPath }) => result(async () => ({ ok: true, ...await state.rules.list(rulesPath) })));
  server.registerTool("scan_rules_add", {
    description: "Persist one custom regex rule. Its id is namespaced with custom:. Rejects invalid regex and duplicate ids.",
    inputSchema: { id: z.string().min(1).max(120), name: z.string().min(1).max(256), pattern: z.string().min(1).max(10_000), category: z.string().default("custom"), severity: z.enum(["critical", "high", "medium", "low"]).default("medium"), flags: z.string().default("g") }
  }, async rule => result(() => state.rules.add(rule)));
  server.registerTool("scan_rules_remove", {
    description: "Remove a persisted custom rule. Bundled rules can be disabled with scan_rules_toggle instead.",
    inputSchema: { id: z.string().min(1) }
  }, async ({ id }) => result(() => state.rules.remove(id)));
  server.registerTool("scan_rules_toggle", {
    description: "Persist enabled/disabled state for a bundled or custom rule id. Does not edit the source rule file.",
    inputSchema: { id: z.string().min(1), enabled: z.boolean(), rulesPath: z.string().optional() }
  }, async ({ id, enabled, rulesPath }) => result(() => state.rules.toggle(id, enabled, rulesPath)));
  server.registerTool("scan_export", {
    description: "Export a retained scan (last five per bridge process) as redacted JSON or standalone HTML. Defaults to the latest scan; never overwrites an existing file.",
    inputSchema: { scanId: z.string().optional(), format: z.enum(["json", "html"]).default("json"), outputPath: z.string().optional() }
  }, async ({ scanId, format, outputPath }) => result(async () => {
    const saved = state.getScan(scanId);
    const destination = outputPath || path.join(process.cwd(), "reports", `scan-${saved.scanId}-${Date.now()}.${format}`);
    return { ...await exportScan(saved.scan, destination, format), scanId: saved.scanId };
  }));
  server.registerTool("antidebug_toggle",{
    description:"Enable/disable Debugger.setSkipAllPauses. Reapplies on new appservice contexts while enabled, and restores all affected live sessions when disabled.",
    inputSchema:{enable:z.boolean()}
  },async({enable})=>result(()=>state.setAntiDebug(enable)));
  server.registerTool("antidebug_status", { description: "Read desired anti-debug bypass state, affected sessions and last application error.", inputSchema: {} }, async () => result(() => state.antiStatus()));
}
