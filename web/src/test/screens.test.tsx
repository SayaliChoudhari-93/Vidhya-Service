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
    expect(fake.calls.find((c) => c.path === "/v1/auth/password-reset/confirm")?.body).toEqual({ token: "tok123", newPassword: "longpassword1" });
  });
});

describe("menus follow the role", () => {
  const menu = async () => within(await screen.findByRole("navigation", { name: "Main menu" }));

  it("a teacher sees attendance, exams and the complaint box, never fees setup or role permissions", async () => {
    setToken("t");
    fakeApi(base("TEACHER", { [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [] }));
    renderAt("/");
    const m = await menu();
    expect(m.getByRole("link", { name: "Attendance" })).toBeInTheDocument();
    expect(m.getByRole("link", { name: "Exams" })).toBeInTheDocument();
    expect(m.getByRole("link", { name: "Complaint box" })).toBeInTheDocument();
    expect(m.queryByRole("link", { name: "Fee setup" })).toBeNull();
    expect(m.queryByRole("link", { name: "Custom roles and staff" })).toBeNull();
    expect(m.queryByRole("link", { name: "Role permissions" })).toBeNull();
  });

  it("a permission the school switched off for teachers takes its page away", async () => {
    setToken("t");
    const blockedRoutes = ["GET ~/departments", "GET ~/departments/{subject_id}/teacher-attendance", "POST ~/departments/{subject_id}/teacher-attendance",
      "GET ~/departments/{subject_id}/leave-requests", "POST ~/departments/{subject_id}/leave-requests/{leave_id}/review"].map((k) => k.replace("~", "/v1/schools/{school_id}"));
    fakeApi(base("TEACHER", { [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [], [`GET ${S}/me/role-permissions`]: { role: "TEACHER", off: [{ key: "teacher.departments.head" }], blockedRoutes } }));
    renderAt("/");
    const m = await menu();
    expect(m.getByRole("link", { name: "Attendance" })).toBeInTheDocument();
    await waitFor(() => expect(m.queryByRole("link", { name: "Departments" })).toBeNull());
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
    expect(m.getByRole("link", { name: "Complaint box" })).toBeInTheDocument(); // to file one
    expect(m.queryByRole("link", { name: "Role permissions" })).toBeNull();
  });

  it("opening a page the role may not use explains why instead of calling the API", async () => {
    setToken("t");
    const fake = fakeApi(base("TEACHER", { [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [] }));
    renderAt("/administration/role-permissions/roles");
    expect(await screen.findByText(/not available to you/)).toBeInTheDocument();
    expect(fake.calls.some((c) => c.path.includes("/role-permissions") && !c.path.includes("/me/"))).toBe(false);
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

  it("marks cannot be entered or published before the exam date", async () => {
    setToken("t");
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/exams/e1`]: { id: "e1", name: "Mid term", maxMarks: 100, examDate: "2099-01-22T00:00:00Z", marksStage: "DRAFT" },
      [`GET ${S}/students`]: [{ userId: "a", firstName: "Aarav", lastName: "S", classId: "k1" }],
      [`GET ${S}/exams/e1/results`]: [],
    }));
    renderAt("/exams/exams/marks?class_id=k1&exam_id=e1");
    expect(await screen.findByText(/on 22 January 2099 and has not taken place yet/)).toBeInTheDocument();
    expect(screen.getByLabelText("Marks for Aarav")).toBeDisabled();
    expect(screen.getByRole("button", { name: "Save marks" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Publish results" })).toBeDisabled();
    expect(fake.calls.some((c) => c.method === "POST")).toBe(false);
  });

  it("the principal publishes saved results after a confirmation", async () => {
    setToken("t");
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/exams/e1`]: { id: "e1", name: "Mid term", maxMarks: 100, examDate: "2026-10-05T00:00:00Z", marksStage: "DRAFT" },
      [`GET ${S}/students`]: [{ userId: "a", firstName: "Aarav", lastName: "S", classId: "k1" }],
      [`GET ${S}/exams/e1/results`]: [{ id: "r1", studentId: "a", marksObtained: 81, grade: "A" }],
      [`POST ${S}/exams/e1/publish`]: { id: "e1", publishedAt: "2026-10-10T00:00:00Z" },
    }));
    renderAt("/exams/exams/marks?class_id=k1&exam_id=e1");
    fireEvent.click(await screen.findByRole("button", { name: "Publish results" }));
    expect(screen.getByText(/Publish the results of 1 student/)).toBeInTheDocument();
    expect(fake.calls.some((c) => c.method === "POST")).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Yes, publish" }));
    await screen.findByText(/Results published/);
    expect(fake.calls.some((c) => c.method === "POST" && c.path.endsWith("/exams/e1/publish"))).toBe(true);
  });

  it("a teacher enters marks but does not see Publish", async () => {
    setToken("t");
    fakeApi(base("TEACHER", {
      [`GET ${S}/me/classes`]: [{ classId: "k1", name: "5", section: "A" }],
      [`GET ${S}/exams/e1`]: { id: "e1", name: "Mid term", maxMarks: 100, examDate: "2026-10-05T00:00:00Z", marksStage: "DRAFT" },
      [`GET ${S}/students`]: [{ userId: "a", firstName: "Aarav", lastName: "S", classId: "k1" }],
      [`GET ${S}/exams/e1/results`]: [{ id: "r1", studentId: "a", marksObtained: 81, grade: "A" }],
    }));
    renderAt("/exams/exams/marks?class_id=k1&exam_id=e1");
    expect(await screen.findByLabelText("Marks for Aarav")).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Publish results" })).toBeNull();
    expect(screen.getByText(/The principal publishes the results/)).toBeInTheDocument();
  });

  it("published results: a correction needs a reason; hide and finalise are offered", async () => {
    setToken("t");
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/exams/e1`]: { id: "e1", name: "Mid term", maxMarks: 100, examDate: "2026-10-05T00:00:00Z", marksStage: "CORRECTION", publishedAt: "2026-10-10T00:00:00Z", correctionUntil: "2026-10-20T00:00:00Z" },
      [`GET ${S}/students`]: [{ userId: "a", firstName: "Aarav", lastName: "S", classId: "k1" }],
      [`GET ${S}/exams/e1/results`]: [{ id: "r1", studentId: "a", marksObtained: 81, grade: "A" }],
      [`POST ${S}/exams/e1/results/bulk`]: [{ id: "r1" }],
    }));
    renderAt("/exams/exams/marks?class_id=k1&exam_id=e1");
    await screen.findByRole("button", { name: "Hide results" });
    expect(screen.getByRole("button", { name: "Finalise marks" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Publish results" })).toBeNull();
    fireEvent.change(screen.getByLabelText("Marks for Aarav"), { target: { value: "84" } });
    expect(screen.getByRole("button", { name: "Save marks" })).toBeDisabled();
    fireEvent.change(screen.getByLabelText("Reason for the correction"), { target: { value: "re-check" } });
    fireEvent.click(screen.getByRole("button", { name: "Save marks" }));
    await screen.findByText(/Families see the corrected marks now/);
    expect(fake.calls.find((c) => c.method === "POST")?.body).toMatchObject({ reason: "re-check", results: [{ studentId: "a", marksObtained: 84 }] });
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
    expect(await screen.findByText(/The person it is about never sees it/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Category"), { target: { value: "BULLYING" } });
    fireEvent.change(screen.getByLabelText(/^Description/), { target: { value: "Someone keeps taking my lunch." } });
    fireEvent.click(screen.getByRole("button", { name: "Send in confidence" }));
    await screen.findByText(/Only the principal will read this/);
    expect(fake.calls.find((c) => c.method === "POST")?.body).toEqual({ category: "BULLYING", description: "Someone keeps taking my lunch.", aboutPrincipal: false, studentId: "u-student" });
  });

  it("complaint box: a teacher finds the person the complaint is about by name", async () => {
    setToken("t");
    const fake = fakeApi(base("TEACHER", {
      [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [], [`GET ${S}/me/complaints`]: [],
      [`GET ${S}/complaints/people`]: (_b: unknown, u: URL) => (u.searchParams.get("q") === "Ra" ? [{ userId: "t9", name: "Ravi Kumar", role: "TEACHER" }] : []),
      [`POST ${S}/complaints`]: { id: "x", notice: "Only the principal will read this.", help: "" },
    }));
    renderAt("/safety/complaints/box");
    fireEvent.change(await screen.findByLabelText("Name of the person"), { target: { value: "Ra" } });
    fireEvent.click(screen.getByRole("button", { name: "Find" }));
    fireEvent.click(await screen.findByRole("button", { name: "Ravi Kumar" }));
    fireEvent.change(screen.getByLabelText("Category"), { target: { value: "MISCONDUCT" } });
    fireEvent.change(screen.getByLabelText(/^Description/), { target: { value: "Shouted at a colleague in the staff room." } });
    fireEvent.click(screen.getByRole("button", { name: "Send in confidence" }));
    await screen.findByText(/Only the principal will read this/);
    const body = fake.calls.find((c) => c.method === "POST")?.body as Record<string, unknown>;
    expect(body).toMatchObject({ category: "MISCONDUCT", aboutUserId: "t9" });
    expect(body.studentId).toBeUndefined();
  });

  it("role permissions: the principal switches one off and saves only that", async () => {
    setToken("t");
    const caps = [
      { key: "teacher.marks.enter", group: "Exams", label: "Enter marks", description: "Enter marks.", defaultOn: true, on: true, changed: false },
      { key: "teacher.fees.view", group: "Students", label: "See students' fees", description: "Fees.", defaultOn: true, on: true, changed: false },
    ];
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/analytics/dashboard`]: {}, [`GET ${S}/alerts`]: { counts: {} },
      [`GET ${S}/role-permissions`]: [{ role: "TEACHER", configurable: true, capabilities: caps }, { role: "PRINCIPAL", configurable: false, capabilities: [] }],
      [`PUT ${S}/role-permissions/TEACHER`]: { role: "TEACHER", configurable: true, capabilities: caps },
    }));
    renderAt("/administration/role-permissions/roles");
    const fees = await screen.findByRole("checkbox", { name: /See students' fees/ });
    expect(screen.getByRole("button", { name: "No changes" })).toBeDisabled();
    fireEvent.click(fees);
    fireEvent.click(screen.getByRole("button", { name: "Save 1 change" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "PUT")?.body).toEqual({ permissions: { "teacher.fees.view": false } }));
    fireEvent.click(screen.getByRole("button", { name: "Principal" }));
    expect(await screen.findByText(/Only the platform administrator sets the principal's permissions/)).toBeInTheDocument();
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

describe("UI v2 interactions", () => {
  it("'keep me signed in' asks for a refresh token as a cookie and remembers only the choice", async () => {
    const fake = fakeApi({
      "POST /v1/auth/login": { accessToken: "at", refreshInCookie: true, user: user("TEACHER") },
      ...base("TEACHER", { [`GET ${S}/me/classes`]: [], [`GET ${S}/me/timetable`]: [] }),
    });
    localStorage.clear();
    renderAt("/");
    fireEvent.change(await screen.findByLabelText("Email"), { target: { value: "t@example.test" } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "pw" } });
    fireEvent.click(screen.getByLabelText("Keep me signed in on this device"));
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await screen.findByRole("navigation", { name: "Main menu" });
    expect(fake.calls.find((c) => c.path === "/v1/auth/login")?.body).toMatchObject({ rememberDevice: true });
    expect(localStorage.getItem("vidhya.keep")).toBe("1");
    expect(JSON.stringify({ ...localStorage })).not.toContain("at\"");
    localStorage.clear();
  });

  it("row actions: edit opens a drawer filled from the row, and the toolbar keeps only create", async () => {
    setToken("t");
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/fee-items`]: [{ id: "fi1", name: "Tuition", amount: 1500 }],
      [`PUT ${S}/fee-items/fi1`]: { id: "fi1", name: "Tuition fee", amount: 1500 },
    }));
    renderAt("/fees/fee-setup/items");
    expect(await screen.findByText("Tuition")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Update a fee item" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Actions for Tuition" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Update a fee item" }));
    const dialog = await screen.findByRole("dialog", { name: "Update a fee item" });
    const name = within(dialog).getByLabelText(/Name/) as HTMLInputElement;
    expect(name.value).toBe("Tuition");
    fireEvent.change(name, { target: { value: "Tuition fee" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(await screen.findByText("Saved.")).toBeInTheDocument();
    expect(fake.calls.find((c) => c.method === "PUT")).toMatchObject({ path: `${S}/fee-items/fi1`, body: { name: "Tuition fee" } });
  });

  it("the school charts count students on leave beside present and absent", async () => {
    setToken("t");
    fakeApi(base("PRINCIPAL", { [`GET ${S}/analytics/insights`]: {
      students: { total: 100, boys: 50, girls: 50, other: 0 }, staff: { teachers: 5, divisions: 3 },
      attendanceToday: { present: 80, late: 2, halfDay: 0, absent: 8, leave: 6, notMarked: 4 },
      teacherAttendanceToday: { present: 5 }, byStandard: [], byDivision: [], attendanceTrend: [], attendanceByStandard: [], attendanceByDivision: [],
    } }));
    renderAt("/overview/school/insights");
    const chart = await screen.findByRole("img", { name: /^Student attendance today/ });
    expect(chart.getAttribute("aria-label")).toMatch(/On leave: 6/);
    expect(chart.getAttribute("aria-label")).toMatch(/Absent: 8/);
    expect(chart.getAttribute("aria-label")).toMatch(/Present: 80/);
    // Leave is a mark: 82 of 96 marked (present + late), with the absent and leave counts named.
    expect(screen.getByText(/82 of 96 marked · 8 absent · 6 on leave · 4 not marked/)).toBeInTheDocument();
  });

  it("the accounts Role filter lists the built-in roles, not custom roles", async () => {
    setToken("t");
    const asked: string[] = [];
    fakeApi(base("PRINCIPAL", { [`GET ${S}/users`]: (_b: unknown, u: URL) => { asked.push(u.searchParams.get("role") ?? ""); return [{ id: "u1", firstName: "Kavita", lastName: "Pawar", role: "TEACHER" }]; } }));
    renderAt("/administration/users/users");
    expect(await screen.findByText("Kavita Pawar")).toBeInTheDocument();
    const role = screen.getByRole("combobox", { name: "Role" }) as HTMLSelectElement;
    const options = Array.from(role.options).map((o) => o.value);
    expect(options).toEqual(expect.arrayContaining(["", "TEACHER", "STUDENT", "PARENT", "ACCOUNTANT", "PRINCIPAL", "STAFF"]));
    fireEvent.change(role, { target: { value: "STUDENT" } });
    await waitFor(() => expect(asked).toContain("STUDENT"));
  });

  it("a row's menu floats over the page, outside the table's scroll box, so every option shows", async () => {
    setToken("t");
    fakeApi(base("PRINCIPAL", { [`GET ${S}/fee-items`]: [{ id: "fi1", name: "Tuition", amount: 1500 }] }));
    renderAt("/fees/fee-setup/items");
    expect(await screen.findByText("Tuition")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Actions for Tuition" }));
    const menu = screen.getByRole("menu");
    expect(menu.parentElement).toBe(document.body);
    expect(menu.closest(".table-wrap")).toBeNull();
    expect(menu.style.position).toBe("fixed");
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("a list that needs the academic year gets it from the top bar", async () => {
    setToken("t");
    const fake = fakeApi(base("PRINCIPAL", { [`GET ${S}/fee-plans`]: [], [`GET ${S}/fee-plans/unbilled-divisions`]: [], [`GET ${S}/classes`]: [] }));
    renderAt("/fees/fee-setup/plans");
    await waitFor(() => expect(fake.calls.some((c) => c.path.startsWith(`${S}/fee-plans`) && c.method === "GET")).toBe(true));
    await waitFor(() => expect(screen.getAllByLabelText("Academic Year")[0]).toHaveValue("y1"));
  });

  it("timetable: the week grid shows periods by day, and an empty cell opens 'Add a period' for that slot", async () => {
    setToken("t");
    fakeApi(base("PRINCIPAL", {
      [`GET ${S}/classes`]: [{ id: "c1", name: "5", section: "A" }],
      [`GET ${S}/classes/c1/timetable`]: [{ id: "t1", classId: "c1", dayOfWeek: 1, periodNumber: 1, subjectId: "m", subjectName: "Mathematics", startTime: "08:00", endTime: "08:40" }],
      [`GET ${S}/subjects`]: [], [`GET ${S}/teachers`]: [],
    }));
    renderAt("/academics/timetable/class?class_id=c1&label=5-A");
    expect(await screen.findByText("Mathematics")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Change Mathematics, Monday period 1" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add a period on Tuesday, period 1" }));
    const dialog = await screen.findByRole("dialog", { name: "Add a period" });
    expect(within(dialog).getByText(/Tuesday, period 1/)).toBeInTheDocument();
    // Start and end are time pickers, which always send HH:MM (24-hour):
    // a free-text box let "8:00" through and the API refused it.
    expect(within(dialog).getByLabelText(/Start Time/i)).toHaveAttribute("type", "time");
    expect(within(dialog).getByLabelText(/End Time/i)).toHaveAttribute("type", "time");
  });

  it("monthly register: a cell per day with P/A and each student's percentage", async () => {
    setToken("t");
    fakeApi(base("PRINCIPAL", {
      [`GET ${S}/classes`]: [{ id: "c1", name: "5", section: "A" }],
      [`GET ${S}/classes/c1/attendance-register`]: { classId: "c1", month: "2026-12", daysInMonth: 31, markedDays: [1, 2],
        students: [{ studentId: "s1", name: "Riya Verma", rollNumber: "1", days: { "1": "PRESENT", "2": "ABSENT" }, present: 1, absent: 1, late: 0, halfDay: 0 }] },
    }));
    renderAt("/attendance/attendance/monthly?class_id=c1&label=5-A");
    expect(await screen.findByText("Riya Verma")).toBeInTheDocument();
    expect(screen.getByTitle("1: present")).toHaveTextContent("P");
    expect(screen.getByTitle("2: absent")).toHaveTextContent("A");
    expect(screen.getByText("50%")).toBeInTheDocument();
  });

  it("exam calendar groups exams by date", async () => {
    setToken("t");
    const d = new Date(Date.now() + 10 * 86400_000).toISOString().slice(0, 10);
    fakeApi(base("PRINCIPAL", { [`GET ${S}/exams`]: [{ id: "e1", name: "Unit test 1", className: "5-A", subjectName: "Mathematics", examDate: `${d}T00:00:00Z`, maxMarks: 50, examType: "UNIT_TEST" }] }));
    renderAt("/exams/exams/calendar");
    expect(await screen.findByText("Mathematics")).toBeInTheDocument();
    expect(screen.getByText("Unit test 1 · 5-A")).toBeInTheDocument();
  });

  it("Ctrl+K opens the palette and jumps to a page", async () => {
    setToken("t");
    fakeApi(base("PRINCIPAL", { [`GET ${S}/analytics/dashboard`]: {}, [`GET ${S}/fee-items`]: [] }));
    renderAt("/");
    await screen.findByRole("navigation", { name: "Main menu" });
    fireEvent.keyDown(document, { key: "k", ctrlKey: true });
    const input = await screen.findByLabelText("Go to a page or student");
    fireEvent.change(input, { target: { value: "fee setup items" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(await screen.findByRole("heading", { name: "Fee setup" })).toBeInTheDocument();
  });
});
