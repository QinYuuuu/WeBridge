import WebSocket from "ws";

export const DEFAULT_CDP_WS_URL = "ws://127.0.0.1:62000";
export const DEFAULT_CDP_TIMEOUT_MS = 10_000;
export class CdpTimeoutError extends Error {}
const MAX_EVENTS = 300;

type CdpParams = Record<string, unknown>;
type CdpResult = Record<string, unknown>;

export interface CdpResponse {
  id?: number;
  sessionId?: string;
  result?: CdpResult;
  error?: {
    code?: number;
    message?: string;
    data?: unknown;
  };
  method?: string;
  params?: CdpParams;
}

export interface PendingRequest {
  resolve: (value: CdpResult) => void;
  reject: (reason: Error) => void;
  timer: NodeJS.Timeout;
  method: string;
}

export interface RuntimeEvalOptions {
  returnByValue?: boolean;
  awaitPromise?: boolean;
  timeoutMs?: number;
  sessionId?: string;
  contextId?: number;
}

export interface CapturedCdpEvent {
  type: string;
  method: string;
  timestamp: string;
  sessionId?: string;
  params: CdpParams;
}

export interface CapturedExecutionContext {
  id: number;
  sessionId?: string;
  name?: string;
  origin?: string;
  auxData?: unknown;
  timestamp: string;
 }

export interface CapturedScript { scriptId: string; url: string; sessionId?: string; executionContextId?: number }

export class WmpfCdpClient {
  private ws?: WebSocket;
  private nextId = 1;
  private readonly pending = new Map<number, PendingRequest>();
  private readonly recentRequests = new Map<string | undefined, CapturedCdpEvent[]>();
  private readonly recentConsole = new Map<string | undefined, CapturedCdpEvent[]>();
  private readonly runtimeContexts: CapturedExecutionContext[] = [];
  private readonly scripts: CapturedScript[] = [];
  private readonly detachedSessions = new Set<string>();
  private readonly eventListeners = new Map<string, Set<(event: CapturedCdpEvent) => void>>();
  private currentUrl?: string;

  async connect(wsUrl = DEFAULT_CDP_WS_URL): Promise<{ connected: boolean; wsUrl: string; reused: boolean }> {
    this.assertLocalhostWsUrl(wsUrl);

    if (this.isConnected()) {
      if (wsUrl !== this.currentUrl) throw new Error("Already connected to another CDP URL. Restart the bridge to switch endpoints.");
      return {
        connected: true,
        wsUrl: this.currentUrl ?? wsUrl,
        reused: true
      };
    }

    if (this.ws) this.close();
    this.currentUrl = wsUrl;

    return new Promise((resolve, reject) => {
      const ws = new WebSocket(wsUrl);
      const timer = setTimeout(() => {
        ws.removeAllListeners();
        ws.once("error", () => {}); // terminate() during the handshake emits an error.
        ws.terminate();
        reject(new Error(`Timed out connecting to ${wsUrl}`));
      }, DEFAULT_CDP_TIMEOUT_MS);

      ws.once("open", () => {
        clearTimeout(timer);
        this.ws = ws;
        this.bindSocket(ws);
        resolve({ connected: true, wsUrl, reused: false });
      });

      ws.once("error", error => {
        clearTimeout(timer);
        reject(new Error(`CDP WebSocket connection failed: ${error.message}`));
      });
    });
  }

  async send(method: string, params: CdpParams = {}, timeoutMs = DEFAULT_CDP_TIMEOUT_MS, sessionId?: string): Promise<CdpResult> {
    if (!this.isConnected() || !this.ws) {
      throw new Error("CDP WebSocket is not connected. Call connect_wmpf first.");
    }

    const id = this.nextId++;
    const payload = JSON.stringify(sessionId ? { id, method, params, sessionId } : { id, method, params });

    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new CdpTimeoutError(`CDP call timed out after ${timeoutMs}ms: ${method}`));
      }, timeoutMs);

      this.pending.set(id, { resolve, reject, timer, method });

      this.ws!.send(payload, error => {
        if (!error) {
          return;
        }

        clearTimeout(timer);
        this.pending.delete(id);
        reject(new Error(`Failed to send CDP call ${method}: ${error.message}`));
      });
    });
  }

  async eval(expression: string, options: RuntimeEvalOptions = {}): Promise<CdpResult> {
    const {
      returnByValue = true,
      awaitPromise = true,
      timeoutMs = DEFAULT_CDP_TIMEOUT_MS,
      sessionId,
      contextId
    } = options;

    return this.send(
      "Runtime.evaluate",
      {
        expression,
        returnByValue,
        awaitPromise,
        ...(typeof contextId === "number" ? { contextId } : {})
      },
      timeoutMs,
      sessionId
    );
  }

  async enableRuntime(): Promise<CdpResult> {
    return this.send("Runtime.enable");
  }

  async enableNetwork(): Promise<CdpResult> {
    return this.send("Network.enable");
  }

  getRecentRequests(limit = 50, sessionId?: string): CapturedCdpEvent[] {
    return this.recentRequests.get(sessionId)?.slice(-this.normalizeLimit(limit)) ?? [];
  }

  getRecentConsole(limit = 50, sessionId?: string): CapturedCdpEvent[] {
    return this.recentConsole.get(sessionId)?.slice(-this.normalizeLimit(limit)) ?? [];
  }

  private recordEvent(buffers: Map<string | undefined, CapturedCdpEvent[]>, event: CapturedCdpEvent) {
    const events = buffers.get(event.sessionId) ?? [];
    this.pushLimited(events, event);
    buffers.set(event.sessionId, events);
  }

  getRuntimeContexts(): CapturedExecutionContext[] {
    return [...this.runtimeContexts];
  }

  getScripts(sessionId?: string): CapturedScript[] {
    return this.scripts.filter(script => script.sessionId === sessionId);
  }

  isSessionDetached(sessionId: string): boolean { return this.detachedSessions.has(sessionId); }

  onEvent(method: string, listener: (event: CapturedCdpEvent) => void): () => void {
    const listeners = this.eventListeners.get(method) || new Set();
    listeners.add(listener);
    this.eventListeners.set(method, listeners);
    return () => {
      listeners.delete(listener);
      if (listeners.size === 0) this.eventListeners.delete(method);
    };
  }

  private clearCapturedState(): void {
    this.runtimeContexts.length = 0;
    this.scripts.length = 0;
    this.recentRequests.clear();
    this.recentConsole.clear();
    this.detachedSessions.clear();
  }

  getRecentRequestsCount(sessionId?: string): number {
    return this.recentRequests.get(sessionId)?.length ?? 0;
  }

  getRecentConsoleCount(sessionId?: string): number {
    return this.recentConsole.get(sessionId)?.length ?? 0;
  }

  isConnected(): boolean {
    return this.ws?.readyState === WebSocket.OPEN;
  }

  close(): void {
    this.clearCapturedState();
    this.emitEvent("Bridge.disconnected", {});
    for (const [id, request] of this.pending.entries()) {
      clearTimeout(request.timer);
      request.reject(new Error(`CDP client closed before response for ${request.method} (${id})`));
    }
    this.pending.clear();

    if (this.ws) {
      const ws = this.ws;
      this.ws = undefined;
      ws.removeAllListeners();
      if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) {
        ws.close();
      }
    }
  }

  private bindSocket(ws: WebSocket): void {
    ws.on("message", data => {
      this.handleMessage(data.toString());
    });

    ws.on("close", () => {
      if (this.ws === ws) {
        this.ws = undefined;
        this.clearCapturedState();
        this.emitEvent("Bridge.disconnected", {});
        this.rejectAllPending("CDP WebSocket closed");
      }
    });

    ws.on("error", error => {
      this.rejectAllPending(`CDP WebSocket error: ${error.message}`);
    });
  }

  private handleMessage(raw: string): void {
    let message: CdpResponse;

    try {
      message = JSON.parse(raw) as CdpResponse;
    } catch {
      return;
    }

    if (typeof message.id === "number") {
      this.handleResponse(message);
      return;
    }

    if (message.method && message.params) {
      this.handleEvent(message.method, message.params, message.sessionId);
      this.emitEvent(message.method, message.params, message.sessionId);
    }
  }

  private emitEvent(method: string, params: CdpParams, sessionId?: string) {
    const event: CapturedCdpEvent = { type: this.eventType(method), method, params, sessionId, timestamp: new Date().toISOString() };
    for (const listener of this.eventListeners.get(method) || []) {
      try { listener(event); } catch { /* Listener failures must not break CDP dispatch. */ }
    }
  }

  private handleResponse(message: CdpResponse): void {
    if (typeof message.id !== "number") {
      return;
    }

    const pending = this.pending.get(message.id);
    if (!pending) {
      return;
    }

    clearTimeout(pending.timer);
    this.pending.delete(message.id);

    if (message.error) {
      const error = new Error(
        `CDP ${pending.method} failed: ${message.error.message ?? "Unknown error"}`
      );
      (error as Error & { code?: number; data?: unknown }).code = message.error.code;
      (error as Error & { code?: number; data?: unknown }).data = message.error.data;
      pending.reject(error);
      return;
    }

    pending.resolve(message.result ?? {});
  }

  private handleEvent(method: string, params: CdpParams, sessionId?: string): void {
    const event: CapturedCdpEvent = {
      type: this.eventType(method),
      method,
      timestamp: new Date().toISOString(),
      sessionId,
      params
    };

    if (method === "Runtime.executionContextCreated") {
      this.upsertRuntimeContext(params.context as CdpParams | undefined, sessionId, event.timestamp);
      return;
    }

    if (method === "Runtime.executionContextDestroyed" || method === "Runtime.executionContextsCleared" || method === "Target.detachedFromTarget") {
      const detached = method === "Target.detachedFromTarget" ? String(params.sessionId || "") : undefined;
      const scope = detached ?? sessionId;
      if (detached) {
        this.detachedSessions.add(detached);
        this.recentRequests.delete(detached);
        this.recentConsole.delete(detached);
      }
      for (let i = this.runtimeContexts.length - 1; i >= 0; i--) {
        const context = this.runtimeContexts[i];
        if (context.sessionId === scope && (method !== "Runtime.executionContextDestroyed" || context.id === params.executionContextId)) this.runtimeContexts.splice(i, 1);
      }
      for (let i = this.scripts.length - 1; i >= 0; i--) {
        const script = this.scripts[i];
        if (script.sessionId === scope && (method !== "Runtime.executionContextDestroyed" || script.executionContextId === params.executionContextId)) this.scripts.splice(i, 1);
      }
      return;
    }

    if (method === "Debugger.scriptParsed" && typeof params.scriptId === "string") {
      const script: CapturedScript = {scriptId:params.scriptId,url:String(params.url || ""),sessionId,executionContextId: typeof params.executionContextId === "number" ? params.executionContextId : undefined};
      const index = this.scripts.findIndex(item => item.scriptId === script.scriptId && item.sessionId === sessionId);
      if (index >= 0) this.scripts[index] = script;
      else { this.scripts.push(script); if (this.scripts.length > 2000) this.scripts.shift(); }
      return;
    }

    if (
      method === "Network.requestWillBeSent" ||
      method === "Network.responseReceived" ||
      method === "Network.loadingFinished"
    ) {
      this.recordEvent(this.recentRequests, event);
      return;
    }

    if (method === "Runtime.consoleAPICalled" || method === "Runtime.exceptionThrown") {
      this.recordEvent(this.recentConsole, event);
    }
  }

  private eventType(method: string): string {
    return method.slice(method.lastIndexOf(".") + 1);
  }

  private pushLimited<T>(target: T[], value: T): void {
    target.push(value);
    if (target.length > MAX_EVENTS) {
      target.splice(0, target.length - MAX_EVENTS);
    }
  }

  private upsertRuntimeContext(context: CdpParams | undefined, sessionId: string | undefined, timestamp: string): void {
    if (!context || typeof context.id !== "number") {
      return;
    }

    const next: CapturedExecutionContext = {
      id: context.id,
      sessionId,
      name: typeof context.name === "string" ? context.name : undefined,
      origin: typeof context.origin === "string" ? context.origin : undefined,
      auxData: context.auxData,
      timestamp
    };

    const index = this.runtimeContexts.findIndex(item => item.id === next.id && item.sessionId === next.sessionId);
    if (index >= 0) {
      this.runtimeContexts[index] = next;
    } else {
      this.pushLimited(this.runtimeContexts, next);
    }
  }

  private rejectAllPending(message: string): void {
    for (const [id, request] of this.pending.entries()) {
      clearTimeout(request.timer);
      request.reject(new Error(`${message}; pending ${request.method} (${id}) was rejected`));
    }
    this.pending.clear();
  }

  private normalizeLimit(limit: number): number {
    if (!Number.isFinite(limit)) {
      return 50;
    }

    return Math.max(1, Math.min(MAX_EVENTS, Math.floor(limit)));
  }

  assertLocalhostWsUrl(wsUrl: string): void {
    let parsed: URL;

    try {
      parsed = new URL(wsUrl);
    } catch {
      throw new Error(`Invalid CDP WebSocket URL: ${wsUrl}`);
    }

    if (parsed.protocol !== "ws:") {
      throw new Error("Only ws:// CDP URLs are allowed.");
    }

    if (parsed.hostname !== "127.0.0.1" && parsed.hostname !== "localhost") {
      throw new Error("Only local CDP WebSocket hosts are allowed: 127.0.0.1 or localhost.");
    }
  }
}
