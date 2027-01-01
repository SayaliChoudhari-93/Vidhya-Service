import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, fillPath, getToken, keepSignedIn, onSessionExpired, onSessionTimes, refreshSession, restoreToken, sessionTimes, setKeepSignedIn, setToken, type SessionTimes } from "../api/client";

function reply(status: number, body: unknown, headers: Record<string, string> = { "Content-Type": "application/json" }) {
  return vi.fn().mockResolvedValue(new Response(body === undefined ? null : JSON.stringify(body), { status, headers }));
}

afterEach(() => { vi.restoreAllMocks(); setToken(null); setKeepSignedIn(false); });

describe("fillPath", () => {
  it("URL-encodes every value so an ID cannot change the path", () => {
    expect(fillPath("/v1/schools/{school_id}/students/{student_id}", { school_id: "s1", student_id: "../users?x=1" }))
      .toBe("/v1/schools/s1/students/..%2Fusers%3Fx%3D1");
  });
  it("refuses a missing ID with a plain-language message", () => {
    expect(() => fillPath("/v1/schools/{school_id}/exams/{exam_id}", { school_id: "s1" })).toThrow(/Choose a value for exam first/);
  });
});

describe("api", () => {
  it("sends the token only in the Authorization header, never in the URL", async () => {
    const f = reply(200, { ok: true });
    vi.stubGlobal("fetch", f);
    setToken("secret-token");
    await api("GET", "/v1/schools/s1/students", { query: { classId: "c1", empty: "" } });
    const [url, init] = f.mock.calls[0];
    expect(url).toBe("/vidhyaservice/v1/schools/s1/students?classId=c1");
    expect(String(url)).not.toContain("secret-token");
    expect(init.headers.Authorization).toBe("Bearer secret-token");
    expect(init.credentials).toBe("same-origin");
  });

  it("keeps the token for this tab only (sessionStorage, not localStorage)", () => {
    setToken("t1");
    expect(sessionStorage.getItem("vidhya.session")).toBe("t1");
    expect(localStorage.length).toBe(0);
    expect(restoreToken()).toBe("t1");
    setToken(null);
    expect(sessionStorage.getItem("vidhya.session")).toBeNull();
    expect(getToken()).toBeNull();
  });

  it("turns the error body into ApiError with the requestId", async () => {
    vi.stubGlobal("fetch", reply(403, { error: { code: "FORBIDDEN", message: "Not your class" }, requestId: "req-123" }));
    const e = (await api("GET", "/x").catch((x: unknown) => x)) as ApiError;
    expect(e).toBeInstanceOf(ApiError);
    expect(e.status).toBe(403);
    expect(e.code).toBe("FORBIDDEN");
    expect(e.message).toBe("Not your class");
    expect(e.requestId).toBe("req-123");
  });

  it("signs out when a signed-in call gets 401", async () => {
    vi.stubGlobal("fetch", reply(401, { error: { code: "UNAUTHORIZED", message: "expired" } }));
    const expired = vi.fn();
    onSessionExpired(expired);
    setToken("old");
    await api("GET", "/x").catch(() => undefined);
    expect(expired).toHaveBeenCalledOnce();
  });

  it("does not sign out on 401 from sign-in itself (wrong password)", async () => {
    vi.stubGlobal("fetch", reply(401, { error: { code: "UNAUTHORIZED", message: "bad" } }));
    const expired = vi.fn();
    onSessionExpired(expired);
    await api("POST", "/v1/auth/login", { body: {} }).catch(() => undefined);
    expect(expired).not.toHaveBeenCalled();
  });

  it("sends JSON bodies and an Idempotency-Key for writes", async () => {
    const f = reply(201, { id: "p1" });
    vi.stubGlobal("fetch", f);
    await api("POST", "/v1/schools/s1/students/u1/payments", { body: { amount: 500 }, idempotencyKey: "k1" });
    const init = f.mock.calls[0][1];
    expect(init.body).toBe('{"amount":500}');
    expect(init.headers["Content-Type"]).toBe("application/json");
    expect(init.headers["Idempotency-Key"]).toBe("k1");
  });

  it("returns undefined for 204", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(null, { status: 204 })));
    expect(await api("DELETE", "/x")).toBeUndefined();
  });
});

describe("keep me signed in (refresh token in an httpOnly cookie)", () => {
  it("asks for cookie transport on sign-in, and nowhere else", async () => {
    const f = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ ok: true }), { status: 200, headers: { "Content-Type": "application/json" } })));
    vi.stubGlobal("fetch", f);
    await api("POST", "/v1/auth/login", { body: { email: "a@b.c", password: "x", rememberDevice: true } });
    await api("POST", "/v1/auth/mfa/verify", { body: {} });
    await api("GET", "/v1/schools/s1/students");
    expect(f.mock.calls[0][1].headers["X-Refresh-Transport"]).toBe("cookie");
    expect(f.mock.calls[1][1].headers["X-Refresh-Transport"]).toBe("cookie");
    expect(f.mock.calls[2][1].headers["X-Refresh-Transport"]).toBeUndefined();
  });

  it("stores only the choice, never a token, in localStorage", () => {
    setKeepSignedIn(true);
    expect(keepSignedIn()).toBe(true);
    expect(Object.keys(localStorage)).toEqual(["vidhya.keep"]);
    expect(localStorage.getItem("vidhya.keep")).toBe("1");
    setKeepSignedIn(false);
    expect(localStorage.length).toBe(0);
  });

  it("refreshes once from the cookie when the access token expires, then retries", async () => {
    setKeepSignedIn(true);
    setToken("old");
    const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
    const f = vi.fn()
      .mockResolvedValueOnce(json(401, { error: { code: "UNAUTHORIZED", message: "expired" } }))
      .mockResolvedValueOnce(json(200, { accessToken: "new", refreshInCookie: true }))
      .mockResolvedValueOnce(json(200, [{ id: 1 }]));
    vi.stubGlobal("fetch", f);
    const expired = vi.fn();
    onSessionExpired(expired);
    expect(await api("GET", "/v1/schools/s1/students")).toEqual([{ id: 1 }]);
    const [rurl, rinit] = f.mock.calls[1];
    expect(rurl).toBe("/vidhyaservice/v1/auth/refresh");
    expect(rinit.headers["X-Refresh-Transport"]).toBe("cookie");
    expect(rinit.body).toBeUndefined(); // the token travels only as the cookie
    expect(f.mock.calls[2][1].headers.Authorization).toBe("Bearer new");
    expect(getToken()).toBe("new");
    expect(expired).not.toHaveBeenCalled();
  });

  it("a background refresh never extends the session; Continue does, and the times are kept for the prompt", async () => {
    setToken("old");
    const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
    const f = vi.fn()
      .mockResolvedValueOnce(json(200, { accessToken: "a1", sessionExpiresAt: "2030-01-01T10:00:00Z", sessionEndsAt: "2030-01-01T21:00:00Z" }))
      .mockResolvedValueOnce(json(200, { accessToken: "a2", sessionExpiresAt: "2030-01-01T11:00:00Z", sessionEndsAt: "2030-01-01T21:00:00Z" }));
    vi.stubGlobal("fetch", f);
    const seen: (SessionTimes | null)[] = [];
    const off = onSessionTimes((t) => seen.push(t));
    expect(await refreshSession()).toBe("a1");
    expect(f.mock.calls[0][1].body).toBeUndefined();
    expect(sessionTimes()).toEqual({ expiresAt: Date.parse("2030-01-01T10:00:00Z"), endsAt: Date.parse("2030-01-01T21:00:00Z") });
    expect(await refreshSession(true)).toBe("a2");
    expect(JSON.parse(f.mock.calls[1][1].body)).toEqual({ extend: true });
    expect(sessionTimes()?.expiresAt).toBe(Date.parse("2030-01-01T11:00:00Z"));
    expect(seen).toHaveLength(2);
    setToken(null); // signing out forgets the times
    expect(sessionTimes()).toBeNull();
    off();
  });

  it("sign-out sends the cookie header so the server can end this device's session", async () => {
    const f = reply(204, undefined);
    vi.stubGlobal("fetch", f);
    setToken("t");
    await api("POST", "/v1/auth/logout", { query: { device: true } });
    expect(f.mock.calls[0][0]).toBe("/vidhyaservice/v1/auth/logout?device=true");
    expect(f.mock.calls[0][1].headers["X-Refresh-Transport"]).toBe("cookie");
  });

  it("a refused refresh forgets the choice and signs out", async () => {
    setKeepSignedIn(true);
    setToken("old");
    const f = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ error: { message: "no" } }), { status: 401, headers: { "Content-Type": "application/json" } })));
    vi.stubGlobal("fetch", f);
    const expired = vi.fn();
    onSessionExpired(expired);
    await expect(api("GET", "/v1/schools/s1/students")).rejects.toBeInstanceOf(ApiError);
    expect(f).toHaveBeenCalledTimes(2);
    expect(keepSignedIn()).toBe(false);
    expect(expired).toHaveBeenCalled();
  });
});
