import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, fillPath, getToken, onSessionExpired, restoreToken, setToken } from "../api/client";

function reply(status: number, body: unknown, headers: Record<string, string> = { "Content-Type": "application/json" }) {
  return vi.fn().mockResolvedValue(new Response(body === undefined ? null : JSON.stringify(body), { status, headers }));
}

afterEach(() => { vi.restoreAllMocks(); setToken(null); });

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
