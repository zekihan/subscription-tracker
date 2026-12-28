import type { HistoryPage, Me, OpResponse, Snapshot, Subscription } from "../types.ts";

export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

const READ_TIMEOUT_MS = 20000;
const WRITE_TIMEOUT_MS = 30000;

async function handle(response: Response): Promise<Response> {
  if (response.status === 401) throw new ApiError(401, "signed out");
  if (!response.ok) {
    let message = `request failed: ${response.status}`;
    try {
      const body = (await response.json()) as { error?: { message?: string } };
      if (body.error?.message) message = body.error.message;
    } catch {
      // keep default
    }
    throw new ApiError(response.status, message);
  }
  return response;
}

async function get<T>(path: string): Promise<T> {
  const response = await handle(await fetch(path, {
    credentials: "same-origin", signal: AbortSignal.timeout(READ_TIMEOUT_MS),
  }));
  return (await response.json()) as T;
}

export const getSnapshot = (): Promise<Snapshot> => get("/api/snapshot");

export const getMe = (): Promise<Me> => get("/auth/me");

export async function getSimilar(name: string): Promise<Subscription[]> {
  const body = await get<{ subscriptions: Subscription[] }>(`/api/similar?name=${encodeURIComponent(name)}`);
  return body.subscriptions;
}

export function getHistory(cursor: string, subscriptionId = ""): Promise<HistoryPage> {
  const query = new URLSearchParams({ limit: "50" });
  if (cursor) query.set("cursor", cursor);
  if (subscriptionId) query.set("subscription_id", subscriptionId);
  return get(`/api/history?${query}`);
}

/** One change. The body is built once, so that a repeated request is the same one. */
export interface Op {
  op_id: string;
  body: string;
}

/** `seen` has the revs that the change is based on. It is refused when one is no longer the same or is left out. */
export function newOp(type: string, input: object, seen: Record<string, string> = {}): Op {
  const id = ulid();
  return { op_id: id, body: JSON.stringify({ op_id: id, type, input, seen }) };
}

export async function postOp(op: Op): Promise<OpResponse> {
  const response = await handle(await fetch("/api/ops", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Subscription-Tracker-Request": "1" },
    body: op.body,
    credentials: "same-origin",
    signal: AbortSignal.timeout(WRITE_TIMEOUT_MS),
  }));
  return (await response.json()) as OpResponse;
}

export async function postLogout(timeoutMs = 10000): Promise<void> {
  // Only the endpoint's own 204 confirms the session ended; a proxy answer or redirect does not.
  const response = await fetch("/auth/logout", {
    method: "POST",
    credentials: "same-origin",
    redirect: "error",
    signal: AbortSignal.timeout(timeoutMs),
  });
  if (response.status !== 204) throw new ApiError(response.status, `logout failed: ${response.status}`);
}

export async function downloadExport(): Promise<void> {
  const response = await handle(await fetch("/api/export", { credentials: "same-origin" }));
  const blob = await response.blob();
  const match = /filename="?([^";]+)"?/.exec(response.headers.get("Content-Disposition") ?? "");
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = match ? match[1] : "subscription-tracker.json";
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}

const CROCKFORD = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";

export function ulid(now = Date.now()): string {
  let time = "";
  for (let index = 0, rest = now; index < 10; index += 1) {
    time = CROCKFORD[rest % 32] + time;
    rest = Math.floor(rest / 32);
  }
  return time + Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => CROCKFORD[byte % 32]).join("");
}
