// The school's attendance charts: the "last 30 days" table lists all 30
// days (so it matches its title), and attendance is shown by standard with
// a drop-down for one division instead of 45 crowded bars.
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { SECTIONS } from "../nav";
import { ENUMS } from "../enums";
import catalog from "../api/catalog.gen.json";
import { AttendanceByStandardCard, AttendanceTrendCard, dayLabel } from "../pages/Organisation";

afterEach(cleanup);

const days = Array.from({ length: 30 }, (_, i) => {
  const d = new Date(Date.UTC(2026, 11, 2 + i)).toISOString().slice(0, 10);
  const sun = new Date(d).getUTCDay() === 0;
  return sun ? { date: d, marked: 0, present: 0, rate: 0, note: "Sunday" }
    : d === "2026-12-25" ? { date: d, marked: 0, present: 0, rate: 0, note: "Holiday: Christmas" }
    : { date: d, marked: 440, present: 420, rate: 95.5 };
});

describe("attendance, last 30 days", () => {
  it("lists every day, saying why a day has no marks", () => {
    render(<AttendanceTrendCard days={days} schoolDays={25} />);
    const rows = screen.getAllByRole("row");
    expect(rows).toHaveLength(31); // header + 30 days
    expect(screen.getByText(/25 school days marked out of the last 30/)).toBeTruthy();
    expect(screen.getByText("Holiday: Christmas")).toBeTruthy();
    expect(screen.getAllByText("Sunday").length).toBeGreaterThanOrEqual(4);
    expect(screen.getByText("Fri 25 Dec")).toBeTruthy();
  });

  it("says so when nothing was marked", () => {
    render(<AttendanceTrendCard days={days.map((d) => ({ ...d, marked: 0 }))} schoolDays={0} />);
    expect(screen.getByText("No attendance marked in the last 30 days.")).toBeTruthy();
  });

  it("reads dates as people do", () => {
    expect(dayLabel("2026-12-21")).toBe("Mon 21 Dec");
    expect(dayLabel("2027-01-01")).toBe("Fri 1 Jan");
  });
});

describe("attendance by standard", () => {
  const standards = [
    { label: "Nursery", divisions: 3, marked: 900, present: 850, rate: 94.4 },
    { label: "Class 6", divisions: 3, marked: 900, present: 870, rate: 96.7 },
  ];
  const divisions = [
    { label: "Nursery-A", classId: "n-a", standard: "Nursery", marked: 300, present: 280, rate: 93.3 },
    { label: "6-A", classId: "6-a", standard: "Class 6", marked: 300, present: 290, rate: 96.7 },
    { label: "6-B", classId: "6-b", standard: "Class 6", marked: 300, present: 280, rate: 93.3 },
  ];

  it("shows one bar per standard, and a division only when picked", () => {
    const { container } = render(<AttendanceByStandardCard standards={standards} divisions={divisions} />);
    const chart = screen.getByRole("img", { name: /Attendance by standard/ });
    expect(chart.getAttribute("aria-label")).toContain("Nursery: 94%");
    expect(chart.getAttribute("aria-label")).toContain("Class 6: 97%");
    expect(chart.getAttribute("aria-label")).not.toContain("6-B");
    expect(container.querySelectorAll("svg.chart")).toHaveLength(1);

    const division = screen.getByLabelText("Division") as HTMLSelectElement;
    expect(division.disabled).toBe(true); // a standard comes first

    // A standard: its figure and its divisions, nothing of other standards.
    fireEvent.change(screen.getByLabelText("Standard"), { target: { value: "Class 6" } });
    expect(division.disabled).toBe(false);
    expect(Array.from(division.options).map((o) => o.text)).toEqual(["All divisions of Class 6", "6-A", "6-B"]);
    expect(screen.getByText("870 of 900 marks")).toBeTruthy();
    const std = screen.getByRole("img", { name: /Attendance in Class 6/ });
    expect(std.getAttribute("aria-label")).toContain("6-A: 97%");
    expect(std.getAttribute("aria-label")).not.toContain("Nursery");

    // Then one division of it.
    fireEvent.change(division, { target: { value: "6-b" } });
    expect(screen.getByText("280 of 300 marks")).toBeTruthy();
    expect(screen.getByText(/6-B is number 2 of 2 divisions/)).toBeTruthy();
    const mine = screen.getByRole("img", { name: /Attendance in Class 6/ });
    expect(mine.getAttribute("aria-label")).toContain("6-B: 93%");

    // Changing the standard clears the division.
    fireEvent.change(screen.getByLabelText("Standard"), { target: { value: "Nursery" } });
    expect(division.value).toBe("");
    expect(Array.from(division.options).map((o) => o.text)).toEqual(["All divisions of Nursery", "Nursery-A"]);
  });
});

describe("student leave in the web app", () => {
  it("the class teacher has a tab for their students' leave, and the register has Leave", () => {
    const leave = SECTIONS.flatMap((x) => x.pages).find((p) => p.id === "leave");
    const tab = leave?.tabs.find((t) => t.id === "class");
    expect(tab?.ops).toEqual(["GET ~/me/class-leave-requests", "POST ~/me/class-leave-requests/{leave_id}/review"]);
    expect(ENUMS["AttendanceBulkEntry.status"]).toContain("LEAVE");
  });
});

describe("every attendance form offers the same statuses", () => {
  it("one-student mark, whole-class register and teacher attendance all include LEAVE", () => {
    const all = ["PRESENT", "ABSENT", "LATE", "HALF_DAY", "LEAVE"];
    const mark = (catalog as { schemas: Record<string, { properties?: Record<string, { enum?: string[] }> }> }).schemas.AttendanceMarkRequest.properties?.status?.enum;
    expect(mark).toEqual(all);
    expect(ENUMS["AttendanceBulkEntry.status"]).toEqual(all);
    expect(ENUMS["OperationsTeacherAttendanceRequest.status"]).toEqual(all);
  });
});
