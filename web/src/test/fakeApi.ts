// A tiny fake of the API for render tests: routes are "METHOD /path"
// (after /vidhyaservice), values are the JSON reply or a function.
import { vi } from "vitest";

type Handler = unknown | ((body: unknown, url: URL) => unknown);
export interface Fake { calls: { method: string; path: string; body: unknown; auth?: string }[] }

export function fakeApi(routes: Record<string, Handler>): Fake {
  const fake: Fake = { calls: [] };
  vi.stubGlobal("fetch", vi.fn(async (input: string, init: RequestInit = {}) => {
    const url = new URL(input, "http://localhost");
    const path = url.pathname.replace(/^\/vidhyaservice/, "");
    const method = (init.method ?? "GET").toUpperCase();
    const body = init.body ? JSON.parse(String(init.body)) : undefined;
    fake.calls.push({ method, path, body, auth: (init.headers as Record<string, string>)?.Authorization });
    const key = `${method} ${path}`;
    const h = key in routes ? routes[key] : Object.entries(routes).find(([k]) => k.endsWith("*") && key.startsWith(k.slice(0, -1)))?.[1];
    if (h === undefined) return new Response(JSON.stringify({ error: { code: "NOT_FOUND", message: `no fake for ${key}` }, requestId: "req-test" }), { status: 404, headers: { "Content-Type": "application/json" } });
    const v = typeof h === "function" ? (h as (b: unknown, u: URL) => unknown)(body, url) : h;
    if (v instanceof Response) return v;
    return new Response(JSON.stringify(v ?? {}), { status: 200, headers: { "Content-Type": "application/json" } });
  }));
  return fake;
}

export const user = (role: string, extra: Record<string, unknown> = {}) => ({ id: `u-${role.toLowerCase()}`, email: `${role.toLowerCase()}@example.test`, firstName: "Asha", lastName: "Verma", role, schoolId: "s1", mfaEnabled: false, ...extra });
