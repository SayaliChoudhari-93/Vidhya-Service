// Learning screens and the meeting Reschedule dialog, against a fake API.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { App } from "../App";
import { SessionProvider } from "../session";
import { setToken } from "../api/client";
import { fakeApi, user } from "./fakeApi";
import { istISO, istParts } from "../components/Reschedule";
import { duration } from "../pages/Learning";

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
const renderAt = (path: string) => render(<MemoryRouter initialEntries={[path]}><SessionProvider><App /></SessionProvider></MemoryRouter>);
const course = (id: string, kind: string, extra: Record<string, unknown> = {}) => ({
  id, kind, title: `${kind} course ${id}`, status: "PUBLISHED", createdAt: "2026-12-01T00:00:00Z", platform: false, videos: 2, readyVideos: 2, totalSeconds: 600,
  access: kind === "PREMIUM" ? "ENROL" : "OPEN", canEdit: false, ...extra,
});

beforeEach(() => { sessionStorage.clear(); setToken("t"); });
afterEach(() => { cleanup(); vi.restoreAllMocks(); setToken(null); });

describe("learning", () => {
  it("shows a student three shelves, and a premium course asks to enrol", async () => {
    const fake = fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [course("g1", "GENERAL", { platform: true }), course("s1c", "SYLLABUS", { gradeName: "Class 7", progress: { done: 1, total: 2 } }), course("p1", "PREMIUM")],
      [`GET ${S}/learning/courses/p1`]: { ...course("p1", "PREMIUM"), lessons: [{ id: "v1", courseId: "p1", title: "Intro", position: 1, source: "UPLOAD", status: "READY", durationSeconds: 300, canPlay: false }] },
      [`POST ${S}/learning/courses/p1/enrolments`]: { id: "e1", status: "REQUESTED" },
    }));
    renderAt("/learning/courses/courses");
    expect(await screen.findByRole("heading", { name: "For everyone" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "My syllabus" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Premium courses" })).toBeInTheDocument();
    expect(screen.getByText("All schools")).toBeInTheDocument();
    expect(screen.getByRole("progressbar", { name: "SYLLABUS course s1c progress" })).toHaveAttribute("aria-valuenow", "50");
    // A student makes nothing.
    expect(screen.queryByRole("button", { name: "New course" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Open PREMIUM course p1" }));
    // A locked lesson cannot be played and nothing asks for a play link.
    const intro = await screen.findByRole("button", { name: /Intro/ });
    expect(intro).toBeDisabled();
    expect(fake.calls.some((c) => c.path.endsWith("/play"))).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "Ask to enrol" }));
    fireEvent.change(await screen.findByLabelText("Note"), { target: { value: "I like coding" } });
    fireEvent.click(screen.getByRole("button", { name: "Send request" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST" && c.path.endsWith("/enrolments"))?.body).toEqual({ note: "I like coding" }));
  });

  it("plays an open lesson from its signed link and saves the place", async () => {
    const fake = fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [course("c1", "SYLLABUS")],
      [`GET ${S}/learning/courses/c1`]: { ...course("c1", "SYLLABUS"), lessons: [{ id: "v1", courseId: "c1", title: "Light", position: 1, source: "UPLOAD", status: "READY", durationSeconds: 300, canPlay: true }] },
      [`POST ${S}/learning/videos/v1/play`]: { videoId: "v1", source: "UPLOAD", url: "/vidhyaservice/v1/media/videos/signed-tok", positionSeconds: 0 },
      [`POST ${S}/learning/videos/v1/progress`]: { completedAt: "2026-12-31T10:00:00Z" },
    }));
    const { container } = renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "Open SYLLABUS course c1" }));
    await waitFor(() => expect(container.querySelector("video")).not.toBeNull());
    const v = container.querySelector("video")!;
    expect(v.getAttribute("src")).toBe("/vidhyaservice/v1/media/videos/signed-tok");
    expect(v.getAttribute("controlslist")).toBe("nodownload");
    Object.defineProperty(v, "currentTime", { value: 290, configurable: true });
    fireEvent.ended(v);
    await waitFor(() => expect(fake.calls.find((c) => c.path.endsWith("/progress"))?.body).toEqual({ positionSeconds: 290, completed: true }));
    // The play link was asked with the session token, never put in the address.
    expect(fake.calls.find((c) => c.path.endsWith("/play"))?.auth).toBe("Bearer t");
  });

  it("filters courses by standard, then by subject", async () => {
    const all = [
      course("m7", "SYLLABUS", { gradeLevel: 7, gradeName: "Class 7", subjectId: "math", subjectName: "Mathematics", title: "Class 7 Fractions" }),
      course("e7", "SYLLABUS", { gradeLevel: 7, gradeName: "Class 7", subjectId: "eng", subjectName: "English", title: "Class 7 Grammar" }),
      course("m10", "PREMIUM", { gradeLevel: 10, gradeName: "Class 10", subjectId: "math", subjectName: "Mathematics", title: "Board practice" }),
      course("g1", "GENERAL", { title: "Fire safety" }),
    ];
    const asked: string[] = [];
    fakeApi(base("PRINCIPAL", {
      [`GET ${S}/learning/courses`]: (_b: unknown, u: URL) => { asked.push(u.searchParams.get("gradeLevel") ?? ""); return u.searchParams.get("gradeLevel") === "7" ? all.filter((c) => (c as { gradeLevel?: number }).gradeLevel === 7) : all; },
    }));
    renderAt("/learning/courses/courses");
    await screen.findByText("Fire safety");
    const subj = screen.getByLabelText("Subject") as HTMLSelectElement;
    expect(Array.from(subj.options).map((o) => o.text)).toEqual(["All subjects", "English", "Mathematics", "No subject (safety, life skills)"]);
    fireEvent.change(subj, { target: { value: "math" } });
    expect(screen.getByText("Class 7 Fractions")).toBeInTheDocument();
    expect(screen.getByText("Board practice")).toBeInTheDocument();
    expect(screen.queryByText("Class 7 Grammar")).toBeNull();
    expect(screen.queryByText("Fire safety")).toBeNull();

    // A standard first: the subject list shrinks to that standard's subjects.
    fireEvent.change(screen.getByLabelText("Standard"), { target: { value: "7" } });
    await waitFor(() => expect(asked).toContain("7"));
    await waitFor(() => expect(screen.queryByText("Board practice")).toBeNull());
    expect(screen.getByText("Class 7 Fractions")).toBeInTheDocument();
    expect(Array.from((screen.getByLabelText("Subject") as HTMLSelectElement).options).map((o) => o.text)).toEqual(["All subjects", "English", "Mathematics"]);
    fireEvent.change(screen.getByLabelText("Subject"), { target: { value: "eng" } });
    expect(screen.getByText("Class 7 Grammar")).toBeInTheDocument();
    expect(screen.queryByText("Class 7 Fractions")).toBeNull();
  });

  it("gives a student the subject filter too", async () => {
    fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [course("m", "SYLLABUS", { subjectId: "math", subjectName: "Mathematics", title: "Fractions" }),
        course("s", "SYLLABUS", { subjectId: "sci", subjectName: "Science", title: "Heat and light" }), course("g", "GENERAL", { title: "Road safety" })],
    }));
    renderAt("/learning/courses/courses");
    await screen.findByText("Fractions");
    fireEvent.change(screen.getByLabelText("Subject"), { target: { value: "sci" } });
    expect(screen.getByText("Heat and light")).toBeInTheDocument();
    expect(screen.queryByText("Fractions")).toBeNull();
    // Shelves with nothing of that subject are hidden.
    expect(screen.queryByRole("heading", { name: "For everyone" })).toBeNull();
  });

  it("lets a teacher make a syllabus course for a standard", async () => {
    const fake = fakeApi(base("TEACHER", {
      [`GET ${S}/learning/courses`]: [],
      [`GET ${S}/subjects`]: [{ id: "sub1", name: "Science" }],
      [`POST ${S}/learning/courses`]: (b: unknown) => ({ ...course("n1", "SYLLABUS", { status: "DRAFT", canEdit: true, readyVideos: 0 }), ...(b as object) }),
      [`GET ${S}/learning/courses/n1`]: { ...course("n1", "SYLLABUS", { status: "DRAFT", canEdit: true, readyVideos: 0 }), lessons: [] },
    }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "New course" }));
    const dlg = await screen.findByRole("dialog");
    // A teacher is not offered the school-wide "For everyone" kind.
    expect(within(dlg).queryByText("For everyone")).toBeNull();
    fireEvent.change(within(dlg).getByLabelText("Standard"), { target: { value: "7" } });
    fireEvent.change(within(dlg).getByLabelText("Title"), { target: { value: "Class 7 Science" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Make course" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST" && c.path === `${S}/learning/courses`)?.body).toMatchObject({ kind: "SYLLABUS", gradeLevel: 7, title: "Class 7 Science" }));
    // Publishing needs a lesson first.
    expect(await screen.findByRole("button", { name: "Publish" })).toBeDisabled();
  });

  it("lets the principal approve a waiting enrolment", async () => {
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/learning/enrolments`]: [{ id: "e1", courseId: "p1", studentId: "st1", status: "REQUESTED", createdAt: "2026-12-30T00:00:00Z", studentName: "Riya Verma", courseTitle: "Robotics", gradeName: "Class 7" }],
      [`POST ${S}/learning/enrolments/e1/approve`]: { id: "e1", status: "APPROVED" },
    }));
    renderAt("/learning/courses/enrolments");
    expect(await screen.findByText("Riya Verma")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(fake.calls.some((c) => c.method === "POST" && c.path === `${S}/learning/enrolments/e1/approve`)).toBe(true));
  });

  it("tags premium courses with their price and free courses as free", async () => {
    fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [course("g1", "GENERAL"), course("p1", "PREMIUM", { pricePaise: 1000 }), course("p2", "PREMIUM", { pricePaise: 4950 })],
    }));
    renderAt("/learning/courses/courses");
    const p1 = await screen.findByRole("button", { name: "Open PREMIUM course p1" });
    expect(within(p1).getByText("₹10")).toBeInTheDocument();
    expect(within(screen.getByRole("button", { name: "Open PREMIUM course p2" })).getByText("₹49.50")).toBeInTheDocument();
    expect(within(screen.getByRole("button", { name: "Open GENERAL course g1" })).getByText("Free")).toBeInTheDocument();
  });

  it("only the principal sets a premium course's price, ₹10 by default", async () => {
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/learning/courses`]: [],
      [`POST ${S}/learning/courses`]: (b: unknown) => ({ ...course("n1", "PREMIUM", { status: "DRAFT", canEdit: true, readyVideos: 0 }), ...(b as object) }),
      [`GET ${S}/learning/courses/n1`]: { ...course("n1", "PREMIUM", { status: "DRAFT", canEdit: true, readyVideos: 0 }), lessons: [] },
    }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "New course" }));
    const dlg = await screen.findByRole("dialog");
    expect(within(dlg).queryByLabelText("Price in rupees")).toBeNull();
    fireEvent.click(within(dlg).getByRole("radio", { name: /Premium/ }));
    const price = within(dlg).getByLabelText("Price in rupees");
    expect(price).toHaveValue(10);
    fireEvent.change(price, { target: { value: "25" } });
    fireEvent.change(within(dlg).getByLabelText("Standard"), { target: { value: "8" } });
    fireEvent.change(within(dlg).getByLabelText("Title"), { target: { value: "Robotics" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Make course" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST" && c.path === `${S}/learning/courses`)?.body).toMatchObject({ kind: "PREMIUM", pricePaise: 2500 }));
  });

  it("a teacher sees the price but cannot change it", async () => {
    const fake = fakeApi(base("TEACHER", {
      [`GET ${S}/learning/courses`]: [],
      [`GET ${S}/subjects`]: [],
      [`POST ${S}/learning/courses`]: (b: unknown) => ({ ...course("n1", "PREMIUM", { status: "DRAFT", canEdit: true, readyVideos: 0 }), ...(b as object) }),
      [`GET ${S}/learning/courses/n1`]: { ...course("n1", "PREMIUM", { status: "DRAFT", canEdit: true, readyVideos: 0 }), lessons: [] },
    }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "New course" }));
    const dlg = await screen.findByRole("dialog");
    fireEvent.click(within(dlg).getByRole("radio", { name: /Premium/ }));
    expect(within(dlg).queryByLabelText("Price in rupees")).toBeNull();
    expect(within(dlg).getByText("(the principal sets it)")).toBeInTheDocument();
    fireEvent.change(within(dlg).getByLabelText("Standard"), { target: { value: "7" } });
    fireEvent.change(within(dlg).getByLabelText("Title"), { target: { value: "Coding club" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Make course" }));
    await waitFor(() => expect(fake.calls.some((c) => c.method === "POST" && c.path === `${S}/learning/courses`)).toBe(true));
    expect(fake.calls.find((c) => c.method === "POST" && c.path === `${S}/learning/courses`)?.body).not.toHaveProperty("pricePaise");
  });

  it("an approved student pays online when the school allows it, then watches", async () => {
    const due = { ...course("p1", "PREMIUM", { pricePaise: 1000, access: "PAYMENT_DUE", payOnline: true, enrolment: { id: "e1", status: "APPROVED", amountPaise: 1000 } }), lessons: [] };
    const fake = fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [due],
      [`GET ${S}/learning/courses/p1`]: due,
      [`POST ${S}/learning/enrolments/e1/pay`]: { id: "e1", status: "APPROVED", paidAt: "2026-12-31T00:00:00Z", receiptNo: "LC-20261231-ABC123" },
    }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "Open PREMIUM course p1" }));
    expect(await screen.findByText(/Approved\. Pay ₹10 to start watching/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Pay ₹10" }));
    const dlg = await screen.findByRole("dialog", { name: "Pay ₹10" });
    fireEvent.click(within(dlg).getByRole("button", { name: "Pay ₹10" }));
    await waitFor(() => expect(fake.calls.some((c) => c.method === "POST" && c.path === `${S}/learning/enrolments/e1/pay`)).toBe(true));
  });

  it("without a payment gateway the student is sent to the office, with no Pay button", async () => {
    const due = { ...course("p1", "PREMIUM", { access: "PAYMENT_DUE", enrolment: { id: "e1", status: "APPROVED", amountPaise: 1000 } }), lessons: [] };
    fakeApi(base("STUDENT", { [`GET ${S}/learning/courses`]: [due], [`GET ${S}/learning/courses/p1`]: due }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "Open PREMIUM course p1" }));
    expect(await screen.findByText(/Pay at the school office/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Pay / })).toBeNull();
  });

  it("the accountant records an office payment, with a reference unless cash", async () => {
    const fake = fakeApi(base("ACCOUNTANT", {
      [`GET ${S}/learning/enrolments`]: [{ id: "e1", courseId: "p1", studentId: "st1", status: "APPROVED", createdAt: "2026-12-30T00:00:00Z", studentName: "Riya Verma", courseTitle: "Robotics", amountPaise: 1000, paymentDue: true }],
      [`POST ${S}/learning/enrolments/e1/payment`]: { id: "e1", status: "APPROVED", receiptNo: "LC-1" },
    }));
    renderAt("/learning/courses/enrolments");
    expect(await screen.findByText("₹10 due")).toBeInTheDocument();
    // An accountant takes fees; approving is for the principal and class teacher.
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Record payment" }));
    const dlg = await screen.findByRole("dialog");
    expect(within(dlg).queryByLabelText("Reference")).toBeNull();
    fireEvent.change(within(dlg).getByLabelText("Paid by"), { target: { value: "UPI" } });
    fireEvent.change(within(dlg).getByLabelText("Reference"), { target: { value: "UPI-778812" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Record payment" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST" && c.path === `${S}/learning/enrolments/e1/payment`)?.body).toEqual({ mode: "UPI", reference: "UPI-778812" }));
  });

  it("a finished course offers its certificate", async () => {
    const done = { ...course("c1", "GENERAL", { certificateId: "cert1", progress: { done: 2, total: 2 } }), lessons: [] };
    fakeApi(base("STUDENT", { [`GET ${S}/learning/courses`]: [done], [`GET ${S}/learning/courses/c1`]: done }));
    renderAt("/learning/courses/courses");
    const card = await screen.findByRole("button", { name: "Open GENERAL course c1" });
    expect(within(card).getByText("Certificate")).toBeInTheDocument();
    fireEvent.click(card);
    expect(await screen.findByRole("button", { name: "Download certificate" })).toBeInTheDocument();
  });

  it("shows a student the syllabus of their standard without editing buttons", async () => {
    fakeApi(base("STUDENT", { [`GET ${S}/syllabi`]: [{ id: "sy1", gradeLevel: 7, academicYear: "2026-27", title: "Class 7 Mathematics", content: "Unit 1: Integers", createdAt: "", gradeName: "Class 7", hasFile: true, fileName: "maths.pdf" }] }));
    renderAt("/learning/syllabus/syllabus");
    expect(await screen.findByText("Class 7 Mathematics")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open PDF" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Publish a syllabus" })).toBeNull();
    expect(screen.queryByRole("button", { name: /Attach PDF|Replace PDF/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Read" }));
    expect(screen.getByText("Unit 1: Integers")).toBeInTheDocument();
  });

  it("formats lesson lengths", () => {
    expect(duration(45)).toBe("45 s");
    expect(duration(300)).toBe("5 min");
    expect(duration(3725)).toBe("1 h 2 min");
  });
});

describe("rescheduling a meeting", () => {
  it("converts between UTC and IST", () => {
    expect(istParts("2026-12-22T04:30:00Z")).toEqual({ date: "2026-12-22", time: "10:00" });
    expect(istISO("2026-12-22", "10:00")).toBe("2026-12-22T10:00:00+05:30");
  });

  it("offers Reschedule on a scheduled meeting and sends the new time and reason", async () => {
    const row = { id: "m1", title: "PTM 7-A", classId: "k1", status: "SCHEDULED", mode: "IN_PERSON", location: "Room 7", slotMinutes: 15,
      startsAt: "2027-01-10T04:30:00Z", endsAt: "2027-01-10T06:30:00Z" };
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/meetings`]: [row, { ...row, id: "m2", title: "Old PTM", status: "CANCELLED" }],
      [`PUT ${S}/meetings/m1`]: (b: unknown) => ({ ...row, ...(b as object) }),
      [`GET ${S}/classes`]: [{ id: "k1", name: "7", section: "A" }],
    }));
    renderAt("/communication/meetings/meetings");
    const btn = await screen.findByRole("button", { name: "Reschedule PTM 7-A" });
    // A cancelled meeting has no Reschedule button.
    expect(screen.queryByRole("button", { name: "Reschedule Old PTM" })).toBeNull();
    fireEvent.click(btn);
    const dlg = await screen.findByRole("dialog");
    expect(within(dlg).getByLabelText("New date")).toHaveValue("2027-01-10");
    expect(within(dlg).getByLabelText("Start time")).toHaveValue("10:00");
    expect(within(dlg).getByLabelText("End time")).toHaveValue("12:00");
    // Start comes before end in the form.
    const labels = within(dlg).getAllByText(/time \(IST\)/).map((n) => n.textContent);
    expect(labels).toEqual(["Start time (IST)", "End time (IST)"]);
    const save = within(dlg).getByRole("button", { name: "Reschedule and tell families" });
    expect(save).toBeDisabled(); // nothing changed yet
    fireEvent.change(within(dlg).getByLabelText("End time"), { target: { value: "09:00" } });
    expect(within(dlg).getByText("The end time must be after the start time.")).toBeInTheDocument();
    expect(save).toBeDisabled();
    fireEvent.change(within(dlg).getByLabelText("New date"), { target: { value: "2027-01-12" } });
    fireEvent.change(within(dlg).getByLabelText("End time"), { target: { value: "13:00" } });
    fireEvent.change(within(dlg).getByLabelText("Reason"), { target: { value: "Exam duty on the 10th" } });
    fireEvent.click(save);
    await waitFor(() => expect(fake.calls.find((c) => c.method === "PUT")?.body).toEqual({
      startsAt: "2027-01-12T10:00:00+05:30", endsAt: "2027-01-12T13:00:00+05:30", slotMinutes: 15, mode: "IN_PERSON", location: "Room 7", reason: "Exam duty on the 10th",
    }));
  });
});
