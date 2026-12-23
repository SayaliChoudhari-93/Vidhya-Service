// The one place the UI talks to the API.
//
// Security rules for the browser (docs/engineering/RULES.md, UI section):
//   - The access token lives in memory and in sessionStorage (this tab
//     only, gone when it closes). It is never put in a URL, a cookie set by
//     script, or localStorage, and never logged.
//   - "Remember this device" is not offered: the API returns the refresh
//     token in the body, and a long-lived token readable by page scripts is
//     not acceptable. See docs/ui/pending-backend.md (httpOnly cookie).
//   - Every error shows the requestId so the user can quote it to support.
export const API_PREFIX = "/vidhyaservice";
const KEY = "vidhya.session";

export interface ApiErrorBody { error?: { code?: string; message?: string }; requestId?: string }

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public requestId?: string) {
    super(message);
  }
}

let token: string | null = null;
let onUnauthorized: (() => void) | null = null;

export function setToken(t: string | null) {
  token = t;
  if (t) sessionStorage.setItem(KEY, t);
  else sessionStorage.removeItem(KEY);
}
export function restoreToken(): string | null {
  token = sessionStorage.getItem(KEY);
  return token;
}
export function getToken() {
  return token;
}
export function onSessionExpired(fn: () => void) {
  onUnauthorized = fn;
}

/** Fill {param} in a path; every value is URL-encoded. */
export function fillPath(path: string, values: Record<string, string | undefined>): string {
  return path.replace(/\{([a-z_]+)\}/g, (_, name: string) => {
    const v = values[name];
    if (!v) throw new ApiError(0, "MISSING_PARAM", `Choose a value for ${name.replace(/_id$/, "").replace(/_/g, " ")} first`);
    return encodeURIComponent(v);
  });
}

export interface RequestOptions {
  query?: Record<string, string | number | boolean | undefined | null>;
  body?: unknown;
  token?: string | null;
  raw?: boolean; // return the Response (downloads)
  idempotencyKey?: string;
}

export async function api<T = unknown>(method: string, path: string, opts: RequestOptions = {}): Promise<T> {
  const url = new URL(API_PREFIX + path, window.location.origin);
  for (const [k, v] of Object.entries(opts.query || {})) {
    if (v !== undefined && v !== null && v !== "") url.searchParams.set(k, String(v));
  }
  const headers: Record<string, string> = { Accept: "application/json" };
  const t = opts.token === undefined ? token : opts.token;
  if (t) headers.Authorization = `Bearer ${t}`;
  if (opts.body !== undefined) headers["Content-Type"] = "application/json";
  if (opts.idempotencyKey) headers["Idempotency-Key"] = opts.idempotencyKey;
  const res = await fetch(url.pathname + url.search, {
    method, headers, credentials: "same-origin",
    body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
  });
  if (!res.ok) {
    let b: ApiErrorBody = {};
    try { b = await res.json(); } catch { /* not JSON */ }
    if (res.status === 401 && t && onUnauthorized) onUnauthorized();
    throw new ApiError(res.status, b.error?.code || String(res.status), b.error?.message || res.statusText || "Request failed", b.requestId || res.headers.get("X-Request-ID") || undefined);
  }
  if (opts.raw) return res as unknown as T;
  if (res.status === 204) return undefined as T;
  const type = res.headers.get("Content-Type") || "";
  return (type.includes("json") ? res.json() : res.text()) as Promise<T>;
}

/** Download a CSV or PDF the API returns, without putting the token in a URL. */
export async function download(path: string, filename: string, query?: RequestOptions["query"]) {
  const res = await api<Response>("GET", path, { raw: true, query });
  const blob = await res.blob();
  const href = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = href;
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
}

export function newIdempotencyKey(): string {
  return crypto.randomUUID ? crypto.randomUUID() : String(Date.now()) + Math.random().toString(16).slice(2);
}
