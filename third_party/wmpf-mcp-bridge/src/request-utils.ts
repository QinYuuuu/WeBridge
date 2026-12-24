export function uniqueRequests<T extends { id: string }>(requests: T[]): T[] {
  return [...new Map(requests.map(request => [request.id, request])).values()];
}

export interface RequestIdentity { id: string; cdpRequestId?: string; sessionId?: string }
export interface CdpRequestAddress { requestId: string; sessionId?: string }

export function cdpRequestIdentity(requestId: string, sessionId?: string): string {
  // null identifies the root connection; JSON encoding avoids delimiter collisions.
  return `cdp:${JSON.stringify([sessionId || null, requestId])}`;
}

export function decodeCdpRequestIdentity(id: string): CdpRequestAddress | undefined {
  if (!id.startsWith("cdp:[")) return undefined;
  try {
    const pair: unknown = JSON.parse(id.slice(4));
    if (!Array.isArray(pair) || pair.length !== 2 || (pair[0] !== null && (typeof pair[0] !== "string" || !pair[0])) || typeof pair[1] !== "string" || !pair[1]) return undefined;
    return { requestId: pair[1], sessionId: pair[0] ?? undefined };
  } catch { return undefined; }
}

function assertSession(address: CdpRequestAddress, sessionId?: string): void {
  if (sessionId !== undefined && address.sessionId !== (sessionId || undefined)) {
    throw new Error("sessionId conflicts with the selected request identity");
  }
}

export function findRequest<T extends RequestIdentity>(requests: T[], id: string, sessionId?: string): T | undefined {
  const exact = requests.find(request => request.id === id);
  if (exact) {
    assertSession({ requestId: exact.cdpRequestId || id, sessionId: exact.sessionId }, sessionId);
    return exact;
  }
  // Accept old cdp:<requestId> aliases when they can be resolved unambiguously.
  const rawIds = new Set([id]);
  if (id.startsWith("cdp:") && !decodeCdpRequestIdentity(id)) rawIds.add(id.slice(4));
  const candidates = requests.filter(request => request.cdpRequestId !== undefined && rawIds.has(request.cdpRequestId) && (sessionId === undefined || request.sessionId === (sessionId || undefined)));
  if (candidates.length > 1) {
    throw new Error(`Ambiguous CDP requestId ${JSON.stringify(id)}; supply sessionId or use a unique request id: ${JSON.stringify(candidates.map(request => ({ id: request.id, sessionId: request.sessionId ?? null })))}`);
  }
  return candidates[0];
}

export function resolveCdpRequestAddress(requests: RequestIdentity[], id: string, sessionId?: string): CdpRequestAddress {
  const decoded = decodeCdpRequestIdentity(id);
  if (decoded) {
    assertSession(decoded, sessionId);
    return decoded;
  }
  const request = findRequest(requests.filter(item => item.cdpRequestId !== undefined), id, sessionId);
  if (request) return { requestId: request.cdpRequestId!, sessionId: request.sessionId };
  // Preserve direct CDP use for uncached raw IDs; omitted/empty session means root.
  return { requestId: id, sessionId: sessionId || undefined };
}

export function apiIdentity(request: { method: string; url: string; path: string }): string {
  let origin = "";
  try { origin = new URL(request.url).origin; } catch { /* relative/unknown URL */ }
  return `${request.method} ${origin}${request.path}`;
}
