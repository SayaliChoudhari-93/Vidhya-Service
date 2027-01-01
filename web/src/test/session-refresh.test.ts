// Why a working person must not be signed out: a dropped connection during
// a token refresh keeps the session, another tab's refresh is shared, and
// only a refresh the server refuses ends it.
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, getToken, lastRefreshFailure, onSessionExpired, setToken } from "../api/client";

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

afterEach(() => { vi.unstubAllGlobals(); setToken(null); });

describe("token refresh", () => {
  it("a network failure during refresh keeps the person signed in", async () => {
    setToken("old");
    const expired = vi.fn();
    onSessionExpired(expired);
    vi.stubGlobal("fetch", vi.fn(async (input: string) => {
      if (String(input).includes("/v1/auth/refresh")) throw new TypeError("Failed to fetch");
      return json(401, { error: { code: "UNAUTHORIZED", message: "token expired" } });
    }));
    await expect(api("GET", "/v1/schools/s1/students")).rejects.toMatchObject({ code: "NETWORK" });
    expect(lastRefreshFailure()).toBe("network");
    expect(expired).not.toHaveBeenCalled();
    expect(getToken()).toBe("old");
  });

  it("a rate-limited or failing server (429, 5xx) is not a sign-out either", async () => {
    for (const status of [429, 502]) {
      setToken("old");
      const expired = vi.fn();
      onSessionExpired(expired);
      vi.stubGlobal("fetch", vi.fn(async (input: string) =>
        String(input).includes("/v1/auth/refresh") ? json(status, {}) : json(401, {})));
      await expect(api("GET", "/v1/schools/s1/students")).rejects.toMatchObject({ code: "NETWORK" });
      expect(expired).not.toHaveBeenCalled();
    }
  });

  it("a refresh the server refuses (401) ends the session", async () => {
    setToken("old");
    const expired = vi.fn();
    onSessionExpired(expired);
    vi.stubGlobal("fetch", vi.fn(async () => json(401, { error: { code: "UNAUTHORIZED", message: "invalid refresh token" } })));
    await expect(api("GET", "/v1/schools/s1/students")).rejects.toMatchObject({ status: 401 });
    expect(lastRefreshFailure()).toBe("auth");
    expect(expired).toHaveBeenCalled();
  });

  it("a successful refresh retries the call with the new token", async () => {
    setToken("old");
    const seen: string[] = [];
    vi.stubGlobal("fetch", vi.fn(async (input: string, init: RequestInit = {}) => {
      if (String(input).includes("/v1/auth/refresh")) return json(200, { accessToken: "new" });
      const auth = (init.headers as Record<string, string>)?.Authorization ?? "";
      seen.push(auth);
      return auth === "Bearer new" ? json(200, [{ id: "x" }]) : json(401, {});
    }));
    await expect(api("GET", "/v1/schools/s1/students")).resolves.toEqual([{ id: "x" }]);
    expect(seen).toEqual(["Bearer old", "Bearer new"]);
    expect(getToken()).toBe("new");
  });

  it.skipIf(typeof BroadcastChannel === "undefined")("a signed-in tab takes the token another tab just refreshed", async () => {
    setToken("old");
    const other = new BroadcastChannel("vidhya.session");
    other.postMessage({ kind: "refreshed", at: Date.now(), token: "from-other-tab", times: null });
    await vi.waitFor(() => expect(getToken()).toBe("from-other-tab"));
    other.close();
  });
});
