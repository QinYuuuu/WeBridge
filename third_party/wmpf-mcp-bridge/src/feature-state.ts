import crypto from "node:crypto";
import type { WmpfCdpClient } from "./cdp.js";
import { navigateExpression } from "./runtime-tools.js";
import { RuleManager } from "./scan-rules.js";
import type { ScanResult } from "./scanner.js";

export interface RuntimeAccess {
  cdp: WmpfCdpClient;
  currentSession: () => string | undefined;
  evalAppservice: <T = unknown>(expression: string) => Promise<T>;
  selectAppservice: () => Promise<{ sessionId: string; contextId: number }>;
  sanitize: (value: unknown) => unknown;
}

interface VisitJob {
  id: string;
  startedAt: string;
  finishedAt?: string;
  running: boolean;
  stopRequested: boolean;
  reason?: string;
  currentRoute?: string;
  total: number;
  visited: Record<string, unknown>[];
  abort: AbortController;
}

function wait(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise(resolve => {
    if (signal.aborted) return resolve();
    const done = () => { clearTimeout(timer); signal.removeEventListener("abort", done); resolve(); };
    const timer = setTimeout(done, ms);
    signal.addEventListener("abort", done, { once: true });
  });
}

export class FeatureState {
  readonly rules = new RuleManager();
  private readonly visits = new Map<string, VisitJob>();
  private readonly scans = new Map<string, ScanResult>();
  private antiEnabled = false;
  private antiGeneration = 0;
  private antiTimer?: NodeJS.Timeout;
  private antiQueue: Promise<unknown> = Promise.resolve();
  private readonly antiSessions = new Set<string>();
  private antiError?: string;
  private readonly unsubscribe: () => void;

  constructor(private readonly runtime: RuntimeAccess) {
    const offContext = runtime.cdp.onEvent("Runtime.executionContextCreated", () => {
      if (!this.antiEnabled) return;
      if (this.antiTimer) clearTimeout(this.antiTimer);
      this.antiTimer = setTimeout(() => {
        this.antiTimer = undefined;
        this.enqueueAnti(this.antiGeneration).catch(() => { /* Reported through antiStatus. */ });
      }, 50);
      this.antiTimer.unref();
    });
    const offDetach = runtime.cdp.onEvent("Target.detachedFromTarget", ({ params }) => {
      const session = String(params.sessionId);
      this.stopVisit(session);
      this.visits.delete(session);
    });
    const offDisconnect = runtime.cdp.onEvent("Bridge.disconnected", () => {
      this.antiSessions.clear();
      this.stopAllVisits();
    });
    this.unsubscribe = () => { offContext(); offDisconnect(); offDetach(); };
  }

  private stopAllVisits() {
    for (const session of this.visits.keys()) this.stopVisit(session);
    this.visits.clear();
  }

  visitStatus(session = this.runtime.currentSession()) {
    const visit = session && this.visits.get(session);
    if (!visit) return { ok: true, running: false, visited: [], total: 0 };
    const { abort, ...job } = visit;
    return { ok: true, ...job, visited: [...job.visited], truncated: job.visited.length < job.total };
  }

  stopVisit(session = this.runtime.currentSession()) {
    const visit = session ? this.visits.get(session) : undefined;
    if (visit?.running) {
      visit.stopRequested = true;
      visit.abort.abort();
    }
    return this.visitStatus(session);
  }

  async startVisit(routes: string[], delay: number, budgetMs = 25_000) {
    const selected = await this.runtime.selectAppservice();
    if (this.visits.get(selected.sessionId)?.running) throw new Error("A route traversal is already running. Use miniapp_stop_visit first.");
    const job: VisitJob = { id: crypto.randomUUID(), startedAt: new Date().toISOString(), running: true, stopRequested: false, total: routes.length, visited: [], abort: new AbortController() };
    this.visits.set(selected.sessionId, job);
    const deadline = Date.now() + budgetMs;
    try {
      for (const route of routes) {
        if (job.abort.signal.aborted) { job.reason = "stopped"; break; }
        if (Date.now() >= deadline) { job.reason = "time_budget"; break; }
        const alive = this.runtime.cdp.getRuntimeContexts().some(context => context.sessionId === selected.sessionId && context.id === selected.contextId);
        if (!alive) { job.reason = "context_lost"; break; }
        job.currentRoute = route;
        try {
          const response = await this.runtime.cdp.eval(navigateExpression(route), { sessionId: selected.sessionId, contextId: selected.contextId });
          if (response.exceptionDetails) throw new Error(JSON.stringify(response.exceptionDetails));
          const outcome = (response.result as { value?: Record<string, unknown> })?.value;
          if (!outcome || typeof outcome.ok !== "boolean") throw new Error("Invalid navigation response");
          job.visited.push(outcome);
          if (outcome.outcomeUnknown) { job.reason = "outcome_unknown"; break; }
        } catch (error) {
          job.visited.push({ ok: false, route, error: String(error) });
          job.reason = "runtime_error";
          break;
        }
        if (job.visited.length < routes.length) await wait(Math.min(delay, Math.max(0, deadline - Date.now())), job.abort.signal);
      }
      job.reason ??= job.stopRequested ? "stopped" : "completed";
    } catch (error) {
      job.reason = "runtime_error";
      throw error;
    } finally {
      job.running = false;
      job.currentRoute = undefined;
      job.finishedAt = new Date().toISOString();
    }
    return this.visitStatus(selected.sessionId);
  }

  saveScan(result: ScanResult) {
    const scanId = crypto.randomUUID();
    this.scans.set(scanId, result);
    if (this.scans.size > 5) this.scans.delete(this.scans.keys().next().value!);
    return { ok: true, scanId, ...result };
  }

  getScan(scanId?: string) {
    const id = scanId || [...this.scans.keys()].at(-1);
    const scan = id ? this.scans.get(id) : undefined;
    if (!scan) throw new Error("Scan not found. Run scan_directory or scan_wxapkg first; only the last five scans are retained.");
    return { scanId: id!, scan };
  }

  antiStatus() {
    return { ok: !this.antiError, enabled: this.antiEnabled, appliedSessions: [...this.antiSessions], error: this.antiError };
  }

  private enqueueAnti(generation: number) {
    const run = this.antiQueue.catch(() => {}).then(async () => {
      if (!this.antiEnabled || generation !== this.antiGeneration) return;
      try {
        const { sessionId } = await this.runtime.selectAppservice();
        if (!this.antiEnabled || generation !== this.antiGeneration) return;
        await this.runtime.cdp.send("Debugger.enable", {}, 10_000, sessionId);
        if (!this.antiEnabled || generation !== this.antiGeneration) return;
        this.antiSessions.add(sessionId);
        await this.runtime.cdp.send("Debugger.setSkipAllPauses", { skip: true }, 10_000, sessionId);
        this.antiError = undefined;
      } catch (error) { this.antiError = String(error); throw error; }
    });
    this.antiQueue = run;
    return run;
  }

  async setAntiDebug(enable: boolean) {
    this.antiEnabled = enable;
    const generation = ++this.antiGeneration;
    if (this.antiTimer) clearTimeout(this.antiTimer);
    if (enable) await this.enqueueAnti(generation);
    else {
      const run = this.antiQueue.catch(() => {}).then(async () => {
        const errors: string[] = [];
        for (const sessionId of this.antiSessions) {
          if (this.runtime.cdp.isSessionDetached(sessionId) || !this.runtime.cdp.isConnected()) { this.antiSessions.delete(sessionId); continue; }
          try {
            await this.runtime.cdp.send("Debugger.setSkipAllPauses", { skip: false }, 10_000, sessionId);
            this.antiSessions.delete(sessionId);
          } catch (error) { errors.push(String(error)); }
        }
        this.antiError = errors.length ? errors.join("; ") : undefined;
      });
      this.antiQueue = run;
      await run;
    }
    return this.antiStatus();
  }

  dispose() {
    this.stopAllVisits();
    this.antiEnabled = false;
    this.antiGeneration++;
    if (this.antiTimer) clearTimeout(this.antiTimer);
    this.unsubscribe();
  }
}

const states = new WeakMap<WmpfCdpClient, FeatureState>();
export function featureState(runtime: RuntimeAccess): FeatureState {
  let state = states.get(runtime.cdp);
  if (!state) { state = new FeatureState(runtime); states.set(runtime.cdp, state); }
  return state;
}
