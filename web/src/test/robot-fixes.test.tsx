// Bugs the robot found by clicking every tab as every role, each pinned by
// a test: a saved form closes, leave is the asker's own, parents see only
// the fields they may change, reasons and statuses are choices, and an
// error says what to fix in words.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { App } from "../App";
import { SessionProvider } from "../session";
import { setToken } from "../api/client";
import { ErrorNote } from "../components/ui";
import { OP_CHOICES } from "../enums";
import { fieldParam, PICKERS } from "../pickers";
import { fakeApi, user } from "./fakeApi";

const S = "/v1/schools/s1";
const base = (role: string, extra: Record<string, unknown> = {}) => ({
  "GET /v1/auth/me": user(role),
  [`GET ${S}`]: { id: "s1", name: "Green Valley School" },
  [`GET ${S}/settings`]: { disabledModules: [] },
  [`GET ${S}/academic-years`]: [{ id: "y1", name: "2026-27", isCurrent: true }],
  [`GET ${S}/me/notifications/unread-count`]: { unread: 0 },
  [`GET ${S}/announcements`]: [],
  ...extra,
});
const open = async (path: string, button: string) => {
  render(<MemoryRouter initialEntries={[path]}><SessionProvider><App /></SessionProvider></MemoryRouter>);
  fireEvent.click(await screen.findByRole("button", { name: button }));
  return screen.findByRole("dialog", { name: button });
};

beforeEach(() => { sessionStorage.clear(); setToken("t"); });
afterEach(() => { cleanup(); vi.restoreAllMocks(); setToken(null); });

describe("robot findings", () => {
  it("a teacher's leave is their own: no person to pick, and the saved form closes", async () => {
    const fake = fakeApi(base("TEACHER", {
      [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [], [`GET ${S}/me/leave-requests`]: [],
      [`POST ${S}/leave-requests`]: { id: "l1", userId: "u-teacher", status: "PENDING", createdAt: "2027-01-01T10:00:00Z" },
    }));
    const d = await open("/communication/leave/mine", "Request leave");
    expect(within(d).queryByLabelText("User")).toBeNull();
    fireEvent.change(within(d).getByLabelText(/^From Date/), { target: { value: "2027-01-05" } });
    fireEvent.change(within(d).getByLabelText(/^To Date/), { target: { value: "2027-01-06" } });
    fireEvent.click(within(d).getByRole("button", { name: "Save" }));
    // A saved record (with its createdAt) is not a result to show: the drawer closes.
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Request leave" })).toBeNull());
    expect(fake.calls.find((c) => c.method === "POST")?.body).toMatchObject({ userId: "u-teacher", fromDate: "2027-01-05" });
  });

  it("leave filed by the office is for a student or a teacher, never anyone else", () => {
    expect(fieldParam("userId", "OperationsLeaveRequestPayload")).toBe("leave_user_id");
    const keep = PICKERS.leave_user_id.keep!;
    expect(["STUDENT", "TEACHER", "PRINCIPAL", "PARENT", "ACCOUNTANT"].filter((role) => keep({ role }))).toEqual(["STUDENT", "TEACHER"]);
  });

  it("only staff run an activity, and only a principal or teacher is the child-protection officer", () => {
    expect(fieldParam("userId", "ActivityInChargeRequest")).toBe("in_charge_id");
    expect(fieldParam("childProtectionOfficerId")).toBe("officer_id");
    const roles = ["PRINCIPAL", "TEACHER", "STAFF", "STUDENT", "PARENT", "ACCOUNTANT"];
    expect(roles.filter((role) => PICKERS.in_charge_id.keep!({ role }))).toEqual(["PRINCIPAL", "TEACHER", "STAFF"]);
    expect(roles.filter((role) => PICKERS.officer_id.keep!({ role }))).toEqual(["PRINCIPAL", "TEACHER"]);
    expect(PICKERS.officer_id.keep!({ role: "TEACHER", isActive: false })).toBe(false);
  });

  it("a custom role's permissions are ticked from the catalogue, not typed", () => {
    expect(fieldParam("permissions", "StaffRoleRequest")).toBe("permission_key");
    expect(PICKERS.permission_key.list).toBe("GET ~/custom-roles/permissions");
  });

  it("a parent's invited meetings come from their own list", () => {
    expect(PICKERS.meeting_id.byRole?.PARENT?.list).toBe("GET ~/me/meetings");
    expect(PICKERS.meeting_id.byRole?.STUDENT?.list).toBe("GET ~/me/meetings");
  });

  it("a student and a staff member leave for different reasons, offered as choices", () => {
    expect(OP_CHOICES["POST ~/students/{student_id}/exit"].reason).toContain("TC_ISSUED");
    expect(OP_CHOICES["POST ~/users/{user_id}/exit"].reason).toContain("RESIGNED");
    expect(OP_CHOICES["POST ~/data-requests/{request_id}/status"].status).not.toContain("OPEN");
  });

  it("a mistake to fix reads as one, in words, without a support reference", () => {
    render(<ErrorNote error={Object.assign(new Error("endsAt must be after startsAt"), { status: 400, requestId: "req-1" })} />);
    const a = screen.getByRole("alert");
    expect(a).toHaveTextContent("Please check: ends at must be after starts at");
    expect(a).not.toHaveTextContent("req-1");
    cleanup();
    render(<ErrorNote error={Object.assign(new Error("an unexpected error occurred"), { status: 500, requestId: "req-2" })} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Something went wrong");
    expect(screen.getByRole("alert")).toHaveTextContent("req-2");
  });
});

describe("the staff leavers' form", () => {
  it("offers only staff, not students or parents", async () => {
    const { SECTIONS } = await import("../nav");
    const leavers = SECTIONS.flatMap((sec) => sec.pages).flatMap((pg) => pg.tabs ?? []).find((t) => t.id === "leavers");
    expect(leavers?.pickers?.user_id).toBe("staff_member_id");
    const keep = PICKERS.staff_member_id.keep!;
    expect(["PRINCIPAL", "TEACHER", "ACCOUNTANT", "STAFF", "STUDENT", "PARENT"].filter((role) => keep({ role }))).toEqual(["PRINCIPAL", "TEACHER", "ACCOUNTANT", "STAFF"]);
  });
});

describe("the users list's role filter", () => {
  it("is a built-in role from a fixed list, not a custom role", async () => {
    const { queryChoices } = await import("../enums");
    expect(fieldParam("role")).toBeUndefined();
    expect(queryChoices("role", "")).toEqual(expect.arrayContaining(["PRINCIPAL", "TEACHER", "PARENT", "STUDENT"]));
    expect(fieldParam("customRoleId")).toBe("role_id");
  });
});
