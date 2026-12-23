import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { App } from "../App";
import { SessionProvider } from "../session";
import { setToken } from "../api/client";
import { fakeApi, user } from "./fakeApi";

function renderAt(path: string) {
  return render(<MemoryRouter initialEntries={[path]}><SessionProvider><App /></SessionProvider></MemoryRouter>);
}
const S = "/v1/schools/s1";
const base = (role: string, extra: Record<string, unknown> = {}) => ({
  "GET /v1/auth/me": user(role),
  [`GET ${S}`]: { id: "s1", name: "Green Valley School" },
  [`GET ${S}/settings`]: { disabledModules: [] },
  [`GET ${S}/academic-years`]: [{ id: "y1", name: "2026-27", isCurrent: true }],
  [`GET ${S}/me/notifications/unread-count`]: { unread: 2 },
  [`GET ${S}/announcements`]: [],
  ...extra,
});

beforeEach(() => { sessionStorage.clear(); });
afterEach(() => { cleanup(); vi.restoreAllMocks(); setToken(null); });

describe("sign-in", () => {
  it("asks for the two-factor code when the account needs it, then signs in", async () => {
    const fake = fakeApi({
      "POST /v1/auth/login": { mfaRequired: true, mfaToken: "mt" },
      "POST /v1/auth/mfa/verify": (b: unknown) => ((b as { code?: string }).code === "123456" ? { accessToken: "at", user: user("TEACHER") } : new Response(JSON.stringify({ error: { message: "Wrong code" } }), { status: 401 })),
      ...base("TEACHER", { [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [] }),
    });
    renderAt("/");
    fireEvent.change(await screen.findByLabelText("Email"), { target: { value: "t@example.test" } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "pw" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    fireEvent.change(await screen.findByLabelText("Code"), { target: { value: "123456" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await screen.findByRole("navigation", { name: "Main menu" });
    expect(fake.calls.find((c) => c.path === "/v1/auth/login")?.body).toMatchObject({ rememberDevice: false });
    expect(sessionStorage.getItem("vidhya.session")).toBe("at");
  });

  it("shows the server's message and reference on a failed sign-in", async () => {
    fakeApi({ "POST /v1/auth/login": new Response(JSON.stringify({ error: { code: "UNAUTHORIZED", message: "Email or password is wrong" }, requestId: "req-9" }), { status: 401 }) });
    renderAt("/");
    fireEvent.change(await screen.findByLabelText("Email"), { target: { value: "x@example.test" } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "bad" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Email or password is wrong");
    expect(screen.getByRole("alert")).toHaveTextContent("req-9");
  });

  it("takes the invitation token out of the address bar", async () => {
    const fake = fakeApi({ "POST /v1/auth/password-reset/confirm": { message: "ok" } });
    window.history.replaceState(null, "", "/accept-invite?token=tok123");
    renderAt("/accept-invite");
    await screen.findByText("Welcome to Vidhya");
    expect(window.location.search).not.toContain("tok123");
    fireEvent.change(screen.getByLabelText("New password"), { target: { value: "longpassword1" } });
    fireEvent.change(screen.getByLabelText("Type it again"), { target: { value: "longpassword1" } });
    fireEvent.click(screen.getByRole("button", { name: "Set password" }));
    await screen.findByText("Your password is set.");
    expect(fake.calls[0].body).toEqual({ token: "tok123", newPassword: "longpassword1" });
  });
});

describe("menus follow the role", () => {
  const menu = async () => within(await screen.findByRole("navigation", { name: "Main menu" }));

  it("a teacher sees attendance and exams but never the complaint box or fees setup", async () => {
    setToken("t");
    fakeApi(base("TEACHER", { [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [] }));
    renderAt("/");
    const m = await menu();
    expect(m.getByRole("link", { name: "Attendance" })).toBeInTheDocument();
    expect(m.getByRole("link", { name: "Exams" })).toBeInTheDocument();
    expect(m.queryByRole("link", { name: "Complaint box" })).toBeNull();
    expect(m.queryByRole("link", { name: "Fee setup" })).toBeNull();
    expect(m.queryByRole("link", { name: "Custom roles and staff" })).toBeNull();
  });

  it("a parent gets the child switcher and the complaint box, no staff pages", async () => {
    setToken("t");
    fakeApi(base("PARENT", { [`GET ${S}/me/children`]: [{ studentUserId: "c1", firstName: "Riya", lastName: "Verma", className: "5-A", classId: "k1", fees: { outstanding: 1200, overdue: 0 }, attendancePercent: 92 }], [`GET ${S}/me/meetings`]: [], [`GET ${S}/me/activities`]: [] }));
    renderAt("/");
    const m = await menu();
    expect(m.getByRole("link", { name: "Complaint box" })).toBeInTheDocument();
    expect(m.queryByRole("link", { name: "Students" })).toBeNull();
    expect(m.queryByRole("link", { name: "Audit log" })).toBeNull();
    expect(await screen.findByLabelText("Child")).toHaveDisplayValue(/Riya Verma/);
    expect(await screen.findByText("₹1,200")).toBeInTheDocument();
  });

  it("a module the school switched off disappears", async () => {
    setToken("t");
    fakeApi(base("PRINCIPAL", { [`GET ${S}/settings`]: { disabledModules: ["FEES"] }, [`GET ${S}/analytics/dashboard`]: { studentCount: 10 }, [`GET ${S}/alerts`]: { counts: {} } }));
    renderAt("/");
    const m = await menu();
    await waitFor(() => expect(m.queryByRole("link", { name: "Collect" })).toBeNull());
    expect(m.getByRole("link", { name: "Attendance" })).toBeInTheDocument();
  });

  it("staff see only pages their custom role grants", async () => {
    setToken("t");
    fakeApi({ ...base("STAFF"), [`GET ${S}/me/permissions`]: [{ permission: "fees.collect" }, { permission: "fees.read" }] });
    renderAt("/");
    const m = await menu();
    expect(await m.findByRole("link", { name: "Collect" })).toBeInTheDocument();
    expect(m.queryByRole("link", { name: "Attendance" })).toBeNull();
    expect(m.queryByRole("link", { name: "Complaint box" })).toBeNull();
  });

  it("opening a page the role may not use explains why instead of calling the API", async () => {
    setToken("t");
    const fake = fakeApi(base("TEACHER", { [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [] }));
    renderAt("/safety/complaints/box");
    expect(await screen.findByText(/not available to you/)).toBeInTheDocument();
    expect(fake.calls.some((c) => c.path.includes("/complaints"))).toBe(false);
  });
});

describe("daily screens", () => {
  it("attendance register: everyone starts present, one save for the class", async () => {
    setToken("t");
    const fake = fakeApi(base("TEACHER", {
      [`GET ${S}/me/classes`]: [{ classId: "k1", name: "5", section: "A", isClassTeacher: true, subjects: [] }],
      [`GET ${S}/students`]: [{ userId: "a", firstName: "Aarav", lastName: "S", classId: "k1", rollNumber: "1" }, { userId: "b", firstName: "Riya", lastName: "V", classId: "k1", rollNumber: "2" }],
      [`GET ${S}/classes/k1/attendance`]: [],
      [`POST ${S}/attendance/bulk`]: [],
    }));
    renderAt("/attendance/attendance/register?class_id=k1&label=5-A");
    await screen.findByText("Aarav S");
    fireEvent.click(within(screen.getByRole("group", { name: "Attendance for Riya V" })).getByRole("button", { name: "Absent" }));
    expect(screen.getByText(/Present 1 · Absent 1/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Save register" }));
    await screen.findByText(/Saved for 2 students/);
    const post = fake.calls.find((c) => c.method === "POST")!;
    expect(post.body).toMatchObject({ classId: "k1", entries: [{ studentId: "a", status: "PRESENT" }, { studentId: "b", status: "ABSENT" }] });
  });

  it("marks entry refuses marks above the maximum before calling the API", async () => {
    setToken("t");
    const fake = fakeApi(base("TEACHER", {
      [`GET ${S}/me/classes`]: [{ classId: "k1", name: "5", section: "A" }],
      [`GET ${S}/exams/e1`]: { id: "e1", name: "Unit test 1", maxMarks: 50 },
      [`GET ${S}/students`]: [{ userId: "a", firstName: "Aarav", lastName: "S", classId: "k1" }],
      [`GET ${S}/exams/e1/results`]: [],
    }));
    renderAt("/exams/exams/marks?class_id=k1&exam_id=e1");
    fireEvent.change(await screen.findByLabelText("Marks for Aarav"), { target: { value: "70" } });
    expect(screen.getByRole("alert")).toHaveTextContent("not between 0 and 50");
    expect(screen.getByRole("button", { name: "Save marks" })).toBeDisabled();
    expect(fake.calls.some((c) => c.method === "POST")).toBe(false);
  });

  it("fee counter: tick a due, collect, get a receipt number", async () => {
    setToken("t");
    const fake = fakeApi(base("ACCOUNTANT", {
      [`GET ${S}/students/search`]: [{ studentUserId: "a", firstName: "Aarav", lastName: "S", className: "5-A", admissionNumber: "A1" }],
      [`GET ${S}/students/a/fees`]: [{ id: "f1", period: "Apr", amountDue: 2000, amountPaid: 0, outstanding: 2000, status: "DUE", dueDate: "2026-04-10T00:00:00Z" }],
      [`GET ${S}/students/a/payments`]: [],
      [`POST ${S}/students/a/payments`]: { id: "p1", receiptNo: "R-0001", amount: 2000 },
    }));
    renderAt("/fees/collect/counter");
    fireEvent.change(await screen.findByLabelText("Name or admission number"), { target: { value: "Aa" } });
    fireEvent.click(await screen.findByText("Aarav S"));
    fireEvent.click(await screen.findByLabelText("Pay Apr"));
    fireEvent.click(screen.getByRole("button", { name: /Collect ₹2,000/ }));
    expect(await screen.findByText("R-0001")).toBeInTheDocument();
    expect(fake.calls.find((c) => c.method === "POST")?.body).toMatchObject({ amount: 2000, mode: "CASH", studentFeeIds: ["f1"] });
  });

  it("complaint box: a student files in confidence without choosing whom it is about", async () => {
    setToken("t");
    const fake = fakeApi(base("STUDENT", {
      [`GET ${S}/me/timetable`]: [], [`GET ${S}/me/meetings`]: [], [`GET ${S}/me/activities`]: [], [`GET ${S}/me/complaints`]: [],
      [`POST ${S}/complaints`]: { id: "x", notice: "Only the principal will read this.", help: "Call 1098." },
    }));
    renderAt("/safety/complaints/box");
    expect(await screen.findByText(/Teachers cannot see it/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Category"), { target: { value: "BULLYING" } });
    fireEvent.change(screen.getByLabelText("Description"), { target: { value: "Someone keeps taking my lunch." } });
    fireEvent.click(screen.getByRole("button", { name: "Send in confidence" }));
    await screen.findByText(/Only the principal will read this/);
    expect(fake.calls.find((c) => c.method === "POST")?.body).toEqual({ category: "BULLYING", description: "Someone keeps taking my lunch.", aboutPrincipal: false, studentId: "u-student" });
  });

  it("generic tab: lists load, a row can be selected, writes open a form", async () => {
    setToken("t");
    fakeApi(base("PRINCIPAL", { [`GET ${S}/fee-items`]: [{ id: "fi1", name: "Tuition", amount: 1500 }] }));
    renderAt("/fees/fee-setup/items");
    expect(await screen.findByText("Tuition")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Select" }));
    expect(screen.getByRole("button", { name: "Selected" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "Define a fee item" }));
    const dialog = await screen.findByRole("dialog", { name: "Define a fee item" });
    expect(within(dialog).getByLabelText(/Name/)).toBeInTheDocument();
  });
});
