import fs from "node:fs/promises";
import path from "node:path";
import { Worker } from "node:worker_threads";
import { defaultRuleManager, type RuleManager } from "./scan-rules.js";
import { scanWorkerSource, type WorkerResult } from "./scan-worker.js";
import type { PackageFile } from "./wxapkg.js";

export interface ScanOptions { rulesPath?: string; maxFindings?: number; maxFileSize?: number; maxFiles?: number; fileTimeoutMs?: number }
interface Finding { ruleId: string; ruleName: string; category: string; severity: string; valuePreview: string; locations: { file: string; line: number }[] }
export interface ScanResult {
  rulesSource: string; ruleCount: number; disabledRuleCount: number; scannedFiles: number; skippedFiles: number;
  truncated: boolean; truncationReason?: string; findings: Finding[]; summary: Record<string, number>;
  errors: { path: string; error: string }[]; directory?: string;
}
const textExtensions = /\.(?:[cm]?js|json|html?|wxml|wxss|css|txt|xml|svg|ts|jsx|tsx|md|ya?ml|cfg|ini|conf|env|properties)$/i;

export async function scanFiles(files: Iterable<PackageFile> | AsyncIterable<PackageFile>, options: ScanOptions = {}, manager: RuleManager = defaultRuleManager): Promise<ScanResult> {
  const loaded = await manager.list(options.rulesPath);
  const rules = loaded.rules.filter(rule => rule.enabled);
  const maxFindings = Math.max(1, options.maxFindings ?? 1000);
  const findings: Finding[] = [];
  const seen = new Map<string, number>();
  const errors: ScanResult["errors"] = [];
  let worker: Worker | undefined;
  let scannedFiles = 0, skippedFiles = 0, examinedFiles = 0;
  let truncationReason: string | undefined;
  const deadline = Date.now() + 25_000;
  try {
    for await (const file of files) {
      if (examinedFiles++ >= (options.maxFiles ?? 5000)) { truncationReason = "max_files"; break; }
      if (Date.now() >= deadline) { truncationReason = "time_budget"; break; }
      if (file.content.length > (options.maxFileSize ?? 5 * 1024 * 1024) || file.content.includes(0)) { skippedFiles++; continue; }
      if (!worker) worker = new Worker(scanWorkerSource, { eval: true });
      let output: WorkerResult;
      try {
        output = await new Promise<WorkerResult>((resolve, reject) => {
          const instance = worker!;
          const cleanup = () => { clearTimeout(timer); instance.off("message", message); instance.off("error", failure); instance.off("exit", exited); };
          const message = (value: WorkerResult & { error?: string }) => { cleanup(); value.error ? reject(new Error(value.error)) : resolve(value); };
          const failure = (error: Error) => { cleanup(); reject(error); };
          const exited = (code: number) => failure(new Error(`Scan worker exited: ${code}`));
          const timer = setTimeout(() => failure(new Error("Regular expression processing timed out")), Math.max(1, Math.min(options.fileTimeoutMs ?? 2000, deadline - Date.now())));
          instance.once("message", message); instance.once("error", failure); instance.once("exit", exited);
          instance.postMessage({ content: file.content.toString("utf8"), rules, maxFindings: maxFindings + 1 });
        });
      } catch (error) {
        errors.push({ path: file.name, error: String(error) });
        skippedFiles++;
        truncationReason = "scan_worker_error";
        break;
      }
      scannedFiles++;
      for (const hit of output.findings) {
        const index = seen.get(hit.key);
        const locations = hit.lines.map(line => ({ file: file.name, line }));
        if (index !== undefined) findings[index].locations.push(...locations.slice(0, 20 - findings[index].locations.length));
        else {
          if (findings.length >= maxFindings) { truncationReason = "max_findings"; break; }
          seen.set(hit.key, findings.length);
          findings.push({ ruleId: hit.ruleId, ruleName: hit.ruleName, category: hit.category, severity: hit.severity, valuePreview: hit.valuePreview, locations });
        }
      }
      if (output.truncated) truncationReason ??= "max_matches";
      if (truncationReason) break;
    }
  } finally { if (worker) await worker.terminate(); }
  const order: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3 };
  findings.sort((a, b) => (order[a.severity] ?? 4) - (order[b.severity] ?? 4));
  const summary: Record<string, number> = Object.create(null);
  for (const finding of findings) summary[finding.severity] = (summary[finding.severity] || 0) + 1;
  return { rulesSource: loaded.source, ruleCount: rules.length, disabledRuleCount: loaded.rules.length - rules.length, scannedFiles, skippedFiles, truncated: !!truncationReason, truncationReason, findings, summary, errors };
}

export async function scanDirectory(directory: string, options: ScanOptions = {}, manager: RuleManager = defaultRuleManager) {
  const root = path.resolve(directory);
  if (!(await fs.stat(root)).isDirectory()) throw new Error("Scan path must be a directory");
  const errors: ScanResult["errors"] = [];
  let visited = 0;
  let traversalTruncated = false;
  async function* walk(dir: string, depth = 0): AsyncGenerator<PackageFile> {
    if (depth > 32 || visited >= 20_000) { traversalTruncated = true; return; }
    let entries;
    try { entries = await fs.readdir(dir, { withFileTypes: true }); }
    catch (error) { errors.push({ path: dir, error: String(error) }); return; }
    for (const entry of entries) {
      if (++visited > 20_000) { traversalTruncated = true; break; }
      if (entry.name === "node_modules" || entry.name === ".git") continue;
      const filename = path.join(dir, entry.name);
      if (entry.isDirectory()) yield* walk(filename, depth + 1);
      else if (entry.isFile() && (textExtensions.test(entry.name) || /^\.env(?:\.|$)/.test(entry.name))) {
        try {
          const stat = await fs.stat(filename);
          // Count oversized files toward maxFiles without reading their contents.
          if (stat.size > (options.maxFileSize ?? 5 * 1024 * 1024)) { errors.push({ path: filename, error: "File exceeds maxFileSize" }); yield { name: path.relative(root, filename), content: Buffer.from([0]) }; continue; }
          yield { name: path.relative(root, filename), content: await fs.readFile(filename) };
        } catch (error) { errors.push({ path: filename, error: String(error) }); }
      }
    }
  }
  const result = await scanFiles(walk(root), options, manager);
  return { ...result, directory: root, truncated: result.truncated || traversalTruncated, truncationReason: result.truncationReason || (traversalTruncated ? "directory_limit" : undefined), errors: [...result.errors, ...errors] };
}

function html(value: unknown): string {
  return String(value ?? "").replace(/[&<>"']/g, char => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[char]!);
}

export async function exportScan(scan: ScanResult, filename: string, format: "json" | "html") {
  const report = { ...scan, exportedAt: new Date().toISOString() };
  const rows = scan.findings.map(finding => `<tr><td>${html(finding.severity)}</td><td>${html(finding.ruleName)}</td><td>${html(finding.valuePreview)}</td><td>${finding.locations.map(location => `${html(location.file)}:${location.line}`).join("<br>")}</td></tr>`).join("\n");
  const content = format === "json" ? JSON.stringify(report, null, 2) + "\n" : `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>敏感信息扫描结果</title><style>body{font:14px system-ui;margin:32px}table{border-collapse:collapse;width:100%}td,th{border:1px solid #ccc;padding:8px;text-align:left;overflow-wrap:anywhere}</style><h1>敏感信息扫描结果</h1><p>扫描文件：${scan.scannedFiles}；跳过：${scan.skippedFiles}；命中：${scan.findings.length}；截断：${scan.truncated}</p><p>规则：${html(scan.rulesSource)}</p><table><thead><tr><th>级别</th><th>规则</th><th>脱敏预览</th><th>位置</th></tr></thead><tbody>${rows}</tbody></table></html>`;
  const outputPath = path.resolve(filename);
  await fs.mkdir(path.dirname(outputPath), { recursive: true });
  await fs.writeFile(outputPath, content, { flag: "wx" });
  return { ok: true, outputPath, format, findings: scan.findings.length };
}
