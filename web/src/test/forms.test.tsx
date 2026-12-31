// Forms give choices, not blanks: fixed values are drop-downs, lists are
// tick boxes, lists of records are rows, and codes are visible text.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { App } from "../App";
import { SessionProvider } from "../session";
import { setToken } from "../api/client";
import { fakeApi, user } from "./fakeApi";

const S = "/v1/schools/s1";
const base = (extra: Record<string, unknown> = {}) => ({
  "GET /v1/auth/me": user("PRINCIPAL"),
  [`GET ${S}`]: { id: "s1", name: "Green Valley School" },
  [`GET ${S}/settings`]: { disabledModules: [] },
  [`GET ${S}/academic-years`]: [{ id: "y0", name: "2025-26", isCurrent: false }, { id: "y1", name: "2026-27", isCurrent: true }],
  [`GET ${S}/me/notifications/unread-count`]: { unread: 0 },
  [`GET ${S}/announcements`]: [],
  [`GET ${S}/classes`]: [{ id: "c1", name: "5", section: "A" }, { id: "c2", name: "5", section: "B" }],
  [`GET ${S}/subjects`]: [{ id: "m", name: "Mathematics" }],
  [`GET ${S}/teachers`]: [],
  [`GET ${S}/fee-items`]: [{ id: "fi1", name: "Tuition", amount: 1500 }],
  [`GET ${S}/fee-plans`]: [],
  ...extra,
});
const open = async (path: string, button: string) => {
  render(<MemoryRouter initialEntries={[path]}><SessionProvider><App /></SessionProvider></MemoryRouter>);
  fireEvent.click(await screen.findByRole("button", { name: button }));
  return screen.findByRole("dialog", { name: button });
};

beforeEach(() => { sessionStorage.clear(); setToken("t"); });
afterEach(() => { cleanup(); vi.restoreAllMocks(); setToken(null); });

describe("forms offer choices", () => {
  it("exam type is a drop-down with readable names, not a blank to type", async () => {
    fakeApi(base({ [`GET ${S}/exams`]: [] }));
    const d = await open("/exams/exams/exams", "Schedule an exam");
    const type = within(d).getByLabelText("Exam Type");
    expect(type.tagName).toBe("SELECT");
    expect(within(type).getByRole("option", { name: "Mid term" })).toHaveValue("MID_TERM");
  });

  it("a fee plan picks divisions and standards with tick boxes and sends lists", async () => {
    const fake = fakeApi(base({ [`GET ${S}/fees/unbilled-divisions`]: [], [`POST ${S}/fee-plans`]: { id: "p1" } }));
    const d = await open("/fees/fee-setup/plans", "Create a fee plan");
    const divisions = await within(d).findByRole("group", { name: "Class" });
    fireEvent.click(within(divisions).getByLabelText("5-B"));
    fireEvent.click(within(within(d).getByRole("group", { name: "Grade Levels" })).getByLabelText("UKG"));
    fireEvent.change(within(d).getByLabelText("Fee Item"), { target: { value: "fi1" } });
    fireEvent.change(within(d).getByLabelText("Frequency"), { target: { value: "MONTHLY" } });
    fireEvent.change(within(d).getByLabelText(/Amount/), { target: { value: "1200" } });
    // The academic year starts at the current one.
    await waitFor(() => expect(within(d).getByLabelText("Academic Year")).toHaveValue("y1"));
    fireEvent.click(within(d).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(fake.calls.some((c) => c.method === "POST")).toBe(true));
    expect(fake.calls.find((c) => c.method === "POST")?.body).toMatchObject({ classIds: ["c2"], gradeLevels: [-1], academicYearId: "y1", frequency: "MONTHLY" });
  });

  it("a subject's code is visible text, not a hidden password box", async () => {
    fakeApi(base());
    const d = await open("/academics/classes/subjects", "Create a subject");
    expect(within(d).getByLabelText("Code")).toHaveAttribute("type", "text");
  });

  it("creating divisions takes rows (section and class teacher), not JSON, in the 4-A format", async () => {
    const fake = fakeApi(base({ [`GET ${S}/grades`]: [], [`POST ${S}/classes/divisions`]: { created: [] } }));
    const d = await open("/academics/classes/divisions", "Create several divisions of one standard");
    expect(within(d).queryByText(/JSON/)).toBeNull();
    // The standard and the division letter are choices, not free text: a
    // name like "4th standerd" cannot be typed, and the grade level
    // follows the standard.
    const std = within(d).getByLabelText("Name");
    expect(std.tagName).toBe("SELECT");
    expect(within(std).getByRole("option", { name: "Class 6" })).toHaveValue("6");
    expect(within(std).getByRole("option", { name: "Nursery" })).toHaveValue("Nursery");
    expect(within(std).queryByRole("option", { name: /standerd/i })).toBeNull();
    expect(within(d).queryByLabelText("Grade Level")).toBeNull();
    const sec = within(d).getByLabelText("Section");
    expect(sec.tagName).toBe("SELECT");
    expect(within(sec).queryByRole("option", { name: "4th standerd-A" })).toBeNull();
    fireEvent.change(sec, { target: { value: "A" } });
    fireEvent.click(within(d).getByRole("button", { name: "Add another" }));
    fireEvent.change(within(d).getAllByLabelText("Section")[1], { target: { value: "B" } });
    fireEvent.change(std, { target: { value: "6" } });
    // The year goes by name, as classes store it, and starts at the current one.
    await waitFor(() => expect(within(d).getByLabelText("Academic Year")).toHaveValue("2026-27"));
    fireEvent.click(within(d).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(fake.calls.some((c) => c.method === "POST")).toBe(true));
    const body = fake.calls.find((c) => c.method === "POST")?.body as Record<string, unknown>;
    expect(body).toMatchObject({ name: "6", academicYear: "2026-27", divisions: [{ section: "A" }, { section: "B" }] });
    expect(body.gradeLevel).toBeUndefined();
  });

  it("a picker offers every student of a big school, page by page, and moving offers only the same standard", async () => {
    const many = (n: number, from: number) => Array.from({ length: n }, (_, i) => ({ userId: `st${from + i}`, firstName: "Stu", lastName: `Dent ${from + i}`, admissionNumber: `GV-${from + i}`, classId: "c4a" }));
    fakeApi(base({
      [`GET ${S}/students`]: (_: unknown, u: URL) => (u.searchParams.get("offset") === "200" ? many(5, 200) : many(200, 0)),
      [`GET ${S}/students/st204`]: { userId: "st204", classId: "c4a" },
      [`GET ${S}/classes`]: [
        { id: "c4a", name: "4", section: "A", gradeLevel: 4, academicYear: "2026-27" }, { id: "c4b", name: "4", section: "B", gradeLevel: 4, academicYear: "2026-27" },
        { id: "c5a", name: "5", section: "A", gradeLevel: 5, academicYear: "2026-27" }, { id: "c4x", name: "4", section: "C", gradeLevel: 4, academicYear: "2025-26" },
      ],
    }));
    const d = await open("/people/students/directory", "Move students between divisions");
    const stu = within(d).getByLabelText("Student");
    await waitFor(() => expect(within(stu).getAllByRole("option")).toHaveLength(206));
    fireEvent.change(stu, { target: { value: "st204" } });
    const to = await within(d).findByLabelText("To division");
    await waitFor(() => expect(within(to).getAllByRole("option").map((o) => o.textContent)).toEqual(["Choose to division…", "4-B"]));
  });

  it("a roll number and an admission number are checked before sending", async () => {
    fakeApi(base({ [`GET ${S}/students`]: [], [`GET ${S}/classes`]: [] }));
    const d = await open("/people/students/directory", "Create a student");
    const roll = within(d).getByLabelText("Roll Number") as HTMLInputElement;
    expect(roll.pattern).toBe("0*[1-9][0-9]{0,2}");
    expect(roll.inputMode).toBe("numeric");
    expect((within(d).getByLabelText(/Admission Number/) as HTMLInputElement).pattern).toContain("A-Za-z0-9");
    expect(within(d).getByLabelText("Gender").tagName).toBe("SELECT");
  });

  it("days of the week read Monday to Sunday and send the server's numbers (0 = Sunday)", async () => {
    fakeApi(base({ [`GET ${S}/classes/c1/timetable`]: [] }));
    render(<MemoryRouter initialEntries={["/academics/timetable/class?class_id=c1&label=5-A"]}><SessionProvider><App /></SessionProvider></MemoryRouter>);
    fireEvent.click(await screen.findByRole("button", { name: "Add a period on Tuesday, period 1" }));
    const d = await screen.findByRole("dialog", { name: "Add a period" });
    const day = within(d).getByLabelText("Day Of Week");
    expect(day).toHaveValue("2");
    expect(within(day).getByRole("option", { name: "Tuesday" })).toHaveValue("2");
    expect(within(day).getByRole("option", { name: "Sunday" })).toHaveValue("0");
    expect(within(day).queryByRole("option", { name: "7" })).toBeNull();
  });

  it("a record that does not exist yet is explained, not shown as an error", async () => {
    fakeApi(base({ [`GET ${S}/privacy-notice`]: new Response(JSON.stringify({ error: { code: "NOT_FOUND", message: "the school has not published a privacy notice yet" }, requestId: "r1" }), { status: 404 }) }));
    render(<MemoryRouter initialEntries={["/safety/data-protection/privacy"]}><SessionProvider><App /></SessionProvider></MemoryRouter>);
    expect((await screen.findAllByText("Nothing here yet.")).length).toBeGreaterThan(0);
    expect(screen.queryByText(/Reference for support/)).toBeNull();
  });
});
