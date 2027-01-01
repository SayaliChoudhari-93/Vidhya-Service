// The one-hour session: asked before the end, extended only by Continue,
// signed out when nobody answers.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { App } from "../App";
import { SessionProvider } from "../session";
import { setToken } from "../api/client";
import { fakeApi, user } from "./fakeApi";

const S = "/v1/schools/s1";
const base = {
  "GET /v1/auth/me": user("TEACHER"),
  [`GET ${S}`]: { id: "s1", name: "Green Valley School" },
  [`GET ${S}/settings`]: { disabledModules: [] },
  [`GET ${S}/me/role-permissions`]: { blockedRoutes: [] },
  [`GET ${S}/academic-years`]: [{ id: "y1", name: "2026-27", isCurrent: true }],
  [`GET ${S}/me/notifications/unread-count`]: { unread: 0 },
  [`GET ${S}/announcements`]: [],
  [`GET ${S}/me/classes`]: [],
  [`GET ${S}/me/timetable`]: [],
};
const iso = (ms: number) => new Date(ms).toISOString();
const signedIn = (expiresInMs: number, endsInMs = 11 * 3600_000) => {
  setToken("at");
  sessionStorage.setItem("vidhya.sessionTimes", JSON.stringify({ expiresAt: Date.now() + expiresInMs, endsAt: Date.now() + endsInMs }));
};
const renderApp = () => render(<MemoryRouter initialEntries={["/"]}><SessionProvider><App /></SessionProvider></MemoryRouter>);

beforeEach(() => { sessionStorage.clear(); });
afterEach(() => { cleanup(); vi.restoreAllMocks(); setToken(null); });

describe("session timeout", () => {
  it("asks five minutes before the end, and Continue extends the session by an hour", async () => {
    signedIn(2 * 60_000);
    const fake = fakeApi({
      ...base,
      // The silent check: nobody continued it elsewhere, same end.
      "POST /v1/auth/refresh": (b: unknown) => ((b as { extend?: boolean } | undefined)?.extend
        ? { accessToken: "at3", sessionExpiresAt: iso(Date.now() + 3600_000), sessionEndsAt: iso(Date.now() + 11 * 3600_000) }
        : { accessToken: "at2", sessionExpiresAt: iso(JSON.parse(sessionStorage.getItem("vidhya.sessionTimes")!).expiresAt), sessionEndsAt: iso(Date.now() + 11 * 3600_000) }),
    });
    renderApp();
    const dialog = await screen.findByRole("alertdialog", { name: "Continue your session?" });
    expect(dialog).toHaveTextContent(/signed out in [12]:\d\d/);
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(fake.calls.filter((c) => c.path === "/v1/auth/refresh").map((c) => c.body)).toEqual([undefined, { extend: true }]);
    expect(sessionStorage.getItem("vidhya.session")).toBe("at3");
  });

  it("does not ask while more than five minutes are left", async () => {
    signedIn(30 * 60_000);
    const fake = fakeApi(base);
    renderApp();
    await screen.findByRole("navigation", { name: "Main menu" });
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(fake.calls.some((c) => c.path === "/v1/auth/refresh")).toBe(false);
  });

  it("when the session has ended, signs out and says why on the sign-in page", async () => {
    signedIn(60_000);
    fakeApi({
      ...base,
      "POST /v1/auth/refresh": new Response(JSON.stringify({ error: { code: "UNAUTHORIZED", message: "your session has ended; sign in again" } }), { status: 401 }),
      "POST /v1/auth/logout": new Response(null, { status: 204 }),
    });
    renderApp();
    expect(await screen.findByText(/Your session has ended/)).toBeInTheDocument();
    expect(screen.getByLabelText("Email")).toBeInTheDocument();
    expect(sessionStorage.getItem("vidhya.session")).toBeNull();
  });

  it("at the hard end there is no Continue, only the time it ends", async () => {
    signedIn(2 * 60_000, 2 * 60_000);
    fakeApi({ ...base, "POST /v1/auth/refresh": () => ({ accessToken: "at2", sessionExpiresAt: iso(JSON.parse(sessionStorage.getItem("vidhya.sessionTimes")!).expiresAt), sessionEndsAt: iso(JSON.parse(sessionStorage.getItem("vidhya.sessionTimes")!).endsAt) }) });
    renderApp();
    await screen.findByRole("alertdialog", { name: "Your session is ending" });
    expect(screen.queryByRole("button", { name: "Continue" })).toBeNull();
    expect(screen.getByRole("button", { name: "Sign out now" })).toBeInTheDocument();
  });
});
