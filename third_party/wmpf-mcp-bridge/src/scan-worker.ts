export interface WorkerFinding { key: string; ruleId: string; ruleName: string; category: string; severity: string; valuePreview: string; lines: number[] }
export interface WorkerResult { findings: WorkerFinding[]; truncated: boolean }

// Self-contained JavaScript runs in both `tsx src/index.ts` and compiled deployments.
export const scanWorkerSource = String.raw`
const crypto = require('node:crypto');
const {parentPort} = require('node:worker_threads');
parentPort.on("message", ({ content, rules, maxFindings }) => {
  try {
    const positions = [0];
    for (let i = 0; i < content.length; i++) if (content[i] === "\n") positions.push(i + 1);
    const lineAt = (offset) => {
      let lo = 0, hi = positions.length;
      while (lo < hi) { const mid = (lo + hi) >>> 1; if (positions[mid] <= offset) lo = mid + 1; else hi = mid; }
      return lo;
    };
    const findings = new Map();
    let truncated = false;
    let matches = 0;
    outer: for (const rule of rules) {
      const flags = rule.flags || "g";
      const regex = new RegExp(rule.pattern, flags.includes("g") ? flags : flags + "g");
      let match;
      while ((match = regex.exec(content))) {
        if (++matches > 100_000) { truncated = true; break outer; }
        if (match[0].length === 0) {
          regex.lastIndex = match.index + ((flags.includes("u") || flags.includes("v")) && (content.codePointAt(match.index) ?? 0) > 0xffff ? 2 : 1);
          continue;
        }
        const key = rule.id + ':' + crypto.createHash("sha256").update(match[0]).digest("hex");
        let finding = findings.get(key);
        if (!finding) {
          if (findings.size >= maxFindings) { truncated = true; break outer; }
          const value = match[0];
          finding = { key, ruleId: rule.id, ruleName: rule.name, category: rule.category, severity: rule.severity, valuePreview: value.length < 12 ? "[redacted]" : value.slice(0,3)+'…[redacted]…'+value.slice(-3), lines: [] };
          findings.set(key, finding);
        }
        if (finding.lines.length < 20) finding.lines.push(lineAt(match.index));
      }
    }
    parentPort.postMessage({ findings: [...findings.values()], truncated });
  } catch (error) { parentPort.postMessage({ error: String(error) }); }
});
`;
