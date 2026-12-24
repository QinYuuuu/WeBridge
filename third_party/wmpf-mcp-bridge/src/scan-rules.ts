import crypto from "node:crypto";
import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

export interface ScanRule { id: string; name: string; category: string; severity: string; pattern: string; flags?: string }
interface RuleConfig { version: 1; customRules: ScanRule[]; disabledIds: string[] }
export const bundledRulesPath = fileURLToPath(new URL("../rules/secret_rules.json", import.meta.url));

export function validateRule(value: unknown): ScanRule {
  const rule = value as Partial<ScanRule> | null;
  if (!rule || typeof rule.id !== "string" || !/^[\w:.-]{1,128}$/.test(rule.id) || typeof rule.pattern !== "string" || !rule.pattern || rule.pattern.length > 10_000) throw new Error("Rule needs a valid id and a pattern of 1–10000 characters");
  const flags = rule.flags || "g";
  new RegExp(rule.pattern, flags);
  const severity = rule.severity || "medium";
  if (!["critical", "high", "medium", "low"].includes(severity)) throw new Error(`Invalid rule severity: ${rule.id}`);
  return { id: rule.id, name: String(rule.name || rule.id).slice(0, 256), category: String(rule.category || "custom").slice(0, 128), severity, pattern: rule.pattern, flags };
}

export class RuleManager {
  private queue: Promise<unknown> = Promise.resolve();
  constructor(readonly configPath = process.env.WMPF_CUSTOM_RULES_PATH || path.join(os.homedir(), ".wmpf-mcp-bridge/custom_rules.json")) {}

  private async config(): Promise<RuleConfig> {
    let raw;
    try { raw = JSON.parse(await fs.readFile(this.configPath, "utf8")); }
    catch (error) { if ((error as NodeJS.ErrnoException).code === "ENOENT") return { version: 1, customRules: [], disabledIds: [] }; throw error; }
    if (raw.version !== 1 || !Array.isArray(raw.customRules) || !Array.isArray(raw.disabledIds) || raw.disabledIds.some((id: unknown) => typeof id !== "string")) throw new Error("Invalid custom rule configuration");
    return { version: 1, customRules: raw.customRules.map(validateRule), disabledIds: raw.disabledIds };
  }

  async list(rulesPath?: string) {
    const source = path.resolve(rulesPath || process.env.WMPF_RULES_PATH || bundledRulesPath);
    const raw = JSON.parse(await fs.readFile(source, "utf8"));
    if (!Array.isArray(raw) || raw.length === 0 || raw.length > 1000) throw new Error("Rules must be a nonempty array with at most 1000 entries");
    const config = await this.config();
    const seen = new Set<string>();
    const rules = [...raw.map(validateRule), ...config.customRules].map(rule => {
      if (seen.has(rule.id)) throw new Error(`Duplicate rule id: ${rule.id}`);
      seen.add(rule.id);
      return { ...rule, enabled: !config.disabledIds.includes(rule.id), custom: rule.id.startsWith("custom:") };
    });
    return { source, configPath: path.resolve(this.configPath), rules };
  }

  private update(change: (config: RuleConfig) => Promise<void> | void) {
    const run = this.queue.catch(() => {}).then(async () => {
      const config = await this.config();
      await change(config);
      await fs.mkdir(path.dirname(this.configPath), { recursive: true });
      const temporary = `${this.configPath}.${crypto.randomUUID()}.tmp`;
      try {
        await fs.writeFile(temporary, JSON.stringify(config, null, 2) + "\n", { flag: "wx" });
        await fs.rename(temporary, this.configPath);
      } finally { await fs.unlink(temporary).catch(() => {}); }
    });
    this.queue = run;
    return run;
  }

  async add(value: ScanRule) {
    const rule = validateRule({ ...value, id: value.id.startsWith("custom:") ? value.id : `custom:${value.id}` });
    await this.update(config => {
      if (config.customRules.length >= 200) throw new Error("At most 200 custom rules are supported");
      if (config.customRules.some(item => item.id === rule.id)) throw new Error(`Rule already exists: ${rule.id}`);
      config.customRules.push(rule);
    });
    return { ok: true, rule, configPath: path.resolve(this.configPath) };
  }

  async remove(id: string) {
    const key = id.startsWith("custom:") ? id : `custom:${id}`;
    await this.update(config => {
      if (!config.customRules.some(rule => rule.id === key)) throw new Error(`Custom rule not found: ${key}`);
      config.customRules = config.customRules.filter(rule => rule.id !== key);
      config.disabledIds = config.disabledIds.filter(value => value !== key);
    });
    return { ok: true, id: key };
  }

  async toggle(id: string, enabled: boolean, rulesPath?: string) {
    if (!(await this.list(rulesPath)).rules.some(rule => rule.id === id)) throw new Error(`Rule not found: ${id}`);
    await this.update(config => {
      config.disabledIds = config.disabledIds.filter(value => value !== id);
      if (!enabled) config.disabledIds.push(id);
    });
    return { ok: true, id, enabled };
  }
}

export const defaultRuleManager = new RuleManager();
