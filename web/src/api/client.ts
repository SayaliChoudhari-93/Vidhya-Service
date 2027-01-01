// The one place the UI talks to the API.
//
// Security rules for the browser (docs/engineering/RULES.md, UI section):
//   - The access token lives in memory and in sessionStorage (this tab
//     only, gone when it closes). It is never put in a URL, a cookie set by
//     script, or localStorage, and never logged.
//   - Every sign-in opens a session whose refresh token is an httpOnly,
//     SameSite=Strict cookie (X-Refresh-Transport: cookie); page scripts
//     never see it. "Keep me signed in" only makes that cookie outlive the
//     browser. When the access token expires (or a new tab opens), one
//     silent POST /v1/auth/refresh gets a new one from that cookie.
//   - A session lasts an hour. A silent refresh never extends it: only the
//     user choosing "Continue" does (refreshSession(true)), up to the
//     session's hard end. The times are kept here so SessionTimeout can ask
//     in time. Only the "keep" choice is in localStorage, never a token.
//   - Every error shows the requestId so the user can quote it to support.
export const API_PREFIX = "/vidhyaservice";
const KEY = "vidhya.session";
const KEEP = "vidhya.keep";
// Sign-in calls that may return a refresh token: ask for it as a cookie.
// Logout sends it too, so "sign out here" can end this device's session.
const COOKIE_TRANSPORT = /^\/v1\/auth\/(login|refresh|logout|mfa\/verify|mfa\/enable)$/;
const TIMES = "vidhya.sessionTimes";

/** When the session ends unless continued, and its hard end (ms since epoch). */
export interface SessionTimes { expiresAt: number; endsAt: number }
let times: SessionTimes | null = null;
const timeListeners = new Set<(t: SessionTimes | null) => void>();

/** The current session's times, if known (this tab). */
export function sessionTimes(): SessionTimes | null {
  if (!times) {
    try { times = JSON.parse(sessionStorage.getItem(TIMES) || "null"); } catch { times = null; }
  }
  return times;
}
/** Be told when the session's times change; returns the unsubscribe. */
export function onSessionTimes(fn: (t: SessionTimes | null) => void): () => void {
  timeListeners.add(fn);
  return () => { timeListeners.delete(fn); };
}
function setTimes(t: SessionTimes | null) {
  times = t;
  if (t) sessionStorage.setItem(TIMES, JSON.stringify(t));
  else sessionStorage.removeItem(TIMES);
  timeListeners.forEach((fn) => fn(t));
}
/** Record the session times a sign-in or refresh answered with. */
function noteSession(b: unknown) {
  const r = b as { sessionExpiresAt?: string; sessionEndsAt?: string } | null;
  if (!r?.sessionExpiresAt) return;
  const expiresAt = Date.parse(r.sessionExpiresAt);
  const endsAt = r.sessionEndsAt ? Date.parse(r.sessionEndsAt) : expiresAt;
  if (!Number.isNaN(expiresAt)) setTimes({ expiresAt, endsAt });
}

/** Did the user ask to stay signed in on this device? (A choice, not a secret.) */
export function keepSignedIn(): boolean {
  try { return localStorage.getItem(KEEP) === "1"; } catch { return false; }
}
export function setKeepSignedIn(on: boolean) {
  try { if (on) localStorage.setItem(KEEP, "1"); else localStorage.removeItem(KEEP); } catch { /* private mode */ }
}

let refreshing: Promise<string | null> | null = null;
/** Why the last refresh gave no token: "auth" (the server refused it, so the
 * session is over) or "network" (no answer, a 5xx or a 429: try again, and
 * never sign the person out for it). */
let lastFailure: "auth" | "network" | null = null;
export function lastRefreshFailure() { return lastFailure; }

// Tabs of one browser share one refresh cookie, and a refresh token works
// once. Without care, two tabs whose access tokens run out together both
// send the same cookie: one wins, the other is refused and signs its tab out.
// So one tab refreshes at a time (a Web Lock), and tells the others the new
// token; a tab that waited for the lock takes that token instead of sending
// a cookie that was just used.
const channel: BroadcastChannel | null = typeof BroadcastChannel !== "undefined" ? new BroadcastChannel("vidhya.session") : null;
let shared: { at: number; token: string; times: SessionTimes | null } | null = null;
channel?.addEventListener("message", (e: MessageEvent) => {
  const m = e.data as { kind?: string; at?: number; token?: string; times?: SessionTimes | null };
  if (m?.kind !== "refreshed" || !m.token || typeof m.at !== "number") return;
  shared = { at: m.at, token: m.token, times: m.times ?? null };
  // Only a tab that is signed in takes it (same browser, same person).
  if (token) { setToken(m.token); if (m.times) setTimes(m.times); }
});
function withRefreshLock<T>(fn: () => Promise<T>): Promise<T> {
  type Locks = { request: (name: string, cb: () => Promise<T>) => Promise<T> };
  const locks = typeof navigator !== "undefined" ? (navigator as unknown as { locks?: Locks }).locks : undefined;
  return locks ? locks.request("vidhya.refresh", fn) : fn();
}

/** A refresh from the httpOnly cookie; concurrent silent callers share it.
 * With extend (the user chose "Continue") the session runs another hour. */
export function refreshSession(extend = false): Promise<string | null> {
  const asked = Date.now();
  const run = () => withRefreshLock(async () => {
    // Another tab refreshed while this one waited: its token is ours too.
    if (!extend && shared && shared.at >= asked) { lastFailure = null; setToken(shared.token); if (shared.times) setTimes(shared.times); return shared.token; }
    try {
      const r = await fetch(API_PREFIX + "/v1/auth/refresh", {
        method: "POST", credentials: "same-origin",
        headers: { Accept: "application/json", "X-Refresh-Transport": "cookie", ...(extend ? { "Content-Type": "application/json" } : {}) },
        body: extend ? JSON.stringify({ extend: true }) : undefined,
      });
      if (!r.ok) {
        lastFailure = r.status === 401 || r.status === 403 ? "auth" : "network";
        if (lastFailure === "auth") setKeepSignedIn(false);
        return null;
      }
      const b = (await r.json()) as { accessToken?: string };
      noteSession(b);
      lastFailure = null;
      if (b.accessToken) {
        setToken(b.accessToken);
        channel?.postMessage({ kind: "refreshed", at: Date.now(), token: b.accessToken, times });
      }
      return b.accessToken ?? null;
    } catch {
      lastFailure = "network";
      return null;
    }
  });
  if (extend) return (refreshing ?? Promise.resolve(null)).then(run);
  refreshing ??= run().finally(() => { refreshing = null; });
  return refreshing;
}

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
  else {
    sessionStorage.removeItem(KEY);
    setTimes(null);
  }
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
  if (COOKIE_TRANSPORT.test(path)) headers["X-Refresh-Transport"] = "cookie";
  const res = await fetch(url.pathname + url.search, {
    method, headers, credentials: "same-origin",
    body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
  });
  if (!res.ok) {
    let b: ApiErrorBody = {};
    try { b = await res.json(); } catch { /* not JSON */ }
    // An expired access token: refresh once from the cookie and try again.
    if (res.status === 401 && t && opts.token === undefined && !path.startsWith("/v1/auth/")) {
      const fresh = await refreshSession();
      if (fresh) return api<T>(method, path, { ...opts, token: fresh });
      // No answer from the server is not a signed-out session: keep the
      // person signed in and let them try again.
      if (lastFailure === "network") throw new ApiError(0, "NETWORK", "Could not reach the server. Check the connection and try again.", b.requestId);
    }
    if (res.status === 401 && t && onUnauthorized) onUnauthorized();
    throw new ApiError(res.status, b.error?.code || String(res.status), b.error?.message || res.statusText || "Request failed", b.requestId || res.headers.get("X-Request-ID") || undefined);
  }
  if (opts.raw) return res as unknown as T;
  if (res.status === 204) return undefined as T;
  const type = res.headers.get("Content-Type") || "";
  if (!type.includes("json")) return res.text() as Promise<T>;
  const body = await res.json();
  if (COOKIE_TRANSPORT.test(path)) noteSession(body);
  return body as T;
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

/** Send a file as the raw body of a PUT (a lesson video, a syllabus PDF),
 * reporting progress (0 to 1). The token goes in the header, never a URL. */
export function upload<T = unknown>(path: string, file: File, onProgress?: (p: number) => void, signal?: AbortSignal): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("PUT", API_PREFIX + path);
    if (token) xhr.setRequestHeader("Authorization", `Bearer ${token}`);
    xhr.setRequestHeader("Content-Type", file.type || "application/octet-stream");
    xhr.setRequestHeader("Accept", "application/json");
    // The name shown to readers; the server keeps letters, digits and dots only.
    xhr.setRequestHeader("X-File-Name", file.name.replace(/[^\x20-\x7e]/g, "_"));
    xhr.upload.onprogress = (e) => { if (e.lengthComputable) onProgress?.(e.loaded / e.total); };
    xhr.onload = () => {
      let b: ApiErrorBody & Record<string, unknown> = {};
      try { b = JSON.parse(xhr.responseText || "{}"); } catch { /* not JSON */ }
      if (xhr.status >= 200 && xhr.status < 300) return resolve(b as T);
      if (xhr.status === 401 && onUnauthorized) onUnauthorized();
      const msg = xhr.status === 413 ? "The file is too large." : xhr.status === 415 ? "This kind of file is not accepted." : b.error?.message || xhr.statusText || "Upload failed";
      reject(new ApiError(xhr.status, b.error?.code || String(xhr.status), msg, b.requestId || xhr.getResponseHeader("X-Request-ID") || undefined));
    };
    xhr.onerror = () => reject(new ApiError(0, "NETWORK", "The upload was interrupted. Check the connection and try again."));
    xhr.onabort = () => reject(new ApiError(0, "ABORTED", "Upload cancelled."));
    signal?.addEventListener("abort", () => xhr.abort());
    xhr.send(file);
  });
}
