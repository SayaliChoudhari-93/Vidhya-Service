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
  access: kind === "PREMIUM_PRO" ? "ENROL" : "OPEN", canEdit: false, ...extra,
});

beforeEach(() => { sessionStorage.clear(); setToken("t"); });
afterEach(() => { cleanup(); vi.restoreAllMocks(); setToken(null); });

describe("learning", () => {
  it("shows a student four shelves, and a Premium Pro course enrols outside the school", async () => {
    const pro = course("p1", "PREMIUM_PRO", { platform: true, pricePaise: 10000 });
    const fake = fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [course("g1", "GENERAL", { platform: true }), course("s1c", "SYLLABUS", { gradeName: "Class 7", progress: { done: 1, total: 2 } }),
        course("pm", "PREMIUM", { platform: true }), pro],
      [`GET ${S}/learning/courses/p1`]: { ...pro, lessons: [{ id: "v1", courseId: "p1", title: "Intro", position: 1, source: "UPLOAD", status: "READY", durationSeconds: 300, canPlay: false }] },
      "POST /v1/learning/pro/courses/p1/enrolments": { id: "e1", status: "AWAITING_PAYMENT" },
    }));
    renderAt("/learning/courses/courses");
    expect(await screen.findByRole("heading", { name: "For everyone" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "My syllabus" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Premium courses" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Premium Pro" })).toBeInTheDocument();
    expect(screen.getByText("All schools")).toBeInTheDocument();
    expect(screen.getByRole("progressbar", { name: "SYLLABUS course s1c progress" })).toHaveAttribute("aria-valuenow", "50");
    // A student makes nothing.
    expect(screen.queryByRole("button", { name: "New course" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Open PREMIUM_PRO course p1" }));
    // A locked lesson cannot be played and nothing asks for a play link.
    const intro = await screen.findByRole("button", { name: /Intro/ });
    expect(intro).toBeDisabled();
    expect(fake.calls.some((c) => c.path.endsWith("/play"))).toBe(false);
    expect(screen.getByText(/Your school is not involved/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Enrol for ₹100" }));
    // The enrolment goes to the platform route: no school in the path.
    await waitFor(() => expect(fake.calls.some((c) => c.method === "POST" && c.path === "/v1/learning/pro/courses/p1/enrolments")).toBe(true));
    expect(fake.calls.some((c) => c.method === "POST" && c.path.startsWith(S))).toBe(false);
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
    fireEvent.change(subj, { target: { value: "mathematics" } });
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
    fireEvent.change(screen.getByLabelText("Subject"), { target: { value: "english" } });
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
    fireEvent.change(screen.getByLabelText("Subject"), { target: { value: "science" } });
    expect(screen.getByText("Heat and light")).toBeInTheDocument();
    expect(screen.queryByText("Fractions")).toBeNull();
    // Shelves with nothing of that subject are hidden.
    expect(screen.queryByRole("heading", { name: "For everyone" })).toBeNull();
  });

  it("tags a course with several standards and lists it under each", async () => {
    fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [
        course("p", "PREMIUM_PRO", { gradeLevel: 5, gradeLevels: [5, 6, 7], gradeName: "Class 5 to 7", title: "Robotics" }),
        course("s7", "SYLLABUS", { gradeLevel: 7, gradeLevels: [7], gradeName: "Class 7", title: "Class 7 Science" })],
    }));
    renderAt("/learning/courses/courses");
    await screen.findByText("Robotics");
    const std = screen.getByLabelText("Standard") as HTMLSelectElement;
    expect(Array.from(std.options).map((o) => o.text)).toEqual(["All my standards", "Class 5", "Class 6", "Class 7"]);
    fireEvent.change(std, { target: { value: "6" } });
    expect(screen.getByText("Robotics")).toBeInTheDocument();
    expect(screen.queryByText("Class 7 Science")).toBeNull();
    fireEvent.change(std, { target: { value: "7" } });
    expect(screen.getByText("Robotics")).toBeInTheDocument();
    expect(screen.getByText("Class 7 Science")).toBeInTheDocument();
  });

  it("lets the admin tick several standards for a platform course", async () => {
    const fake = fakeApi(base("ADMIN", {
      "GET /v1/learning/courses": [],
      "POST /v1/learning/courses": (b: unknown) => ({ ...course("n2", "PREMIUM_PRO", { platform: true, status: "DRAFT", canEdit: true, readyVideos: 0 }), ...(b as object) }),
      "GET /v1/learning/courses/n2": { ...course("n2", "PREMIUM_PRO", { platform: true, status: "DRAFT", canEdit: true, readyVideos: 0 }), lessons: [] },
    }));
    renderAt("/learning/all-schools/courses");
    fireEvent.click(await screen.findByRole("button", { name: "New course" }));
    const dlg = await screen.findByRole("dialog");
    fireEvent.click(within(dlg).getByLabelText("Premium Pro", { exact: false }));
    fireEvent.click(within(dlg).getByLabelText("Class 7"));
    fireEvent.click(within(dlg).getByLabelText("Class 5"));
    fireEvent.click(within(dlg).getByLabelText("Class 6"));
    expect(within(dlg).getByText("Students of Class 5 and every higher standard see it.")).toBeInTheDocument();
    fireEvent.change(within(dlg).getByLabelText("Title"), { target: { value: "Robotics" } });
    fireEvent.change(within(dlg).getByLabelText("Fee in rupees"), { target: { value: "100" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Make course" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST" && c.path === "/v1/learning/courses")?.body).toMatchObject({ kind: "PREMIUM_PRO", gradeLevels: [5, 6, 7], pricePaise: 10000 }));
  });

  it("lets a student filter by standard (own and below), then subject, across every kind", async () => {
    fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [
        course("e5", "SYLLABUS", { gradeLevel: 5, gradeName: "Class 5", subjectId: "eng", subjectName: "English", title: "Class 5 Reading" }),
        course("p8", "PREMIUM", { gradeLevel: 8, gradeName: "Class 8", subjectName: "English", title: "Class 8 Poems" }),
        course("s8", "SYLLABUS", { gradeLevel: 8, gradeName: "Class 8", subjectId: "eng", subjectName: "English", title: "Class 8 Grammar" }),
        course("m8", "SYLLABUS", { gradeLevel: 8, gradeName: "Class 8", subjectId: "math", subjectName: "Mathematics", title: "Class 8 Algebra" }),
        course("g", "GENERAL", { title: "Road safety" })],
    }));
    renderAt("/learning/courses/courses");
    await screen.findByText("Class 8 Poems");
    const std = screen.getByLabelText("Standard") as HTMLSelectElement;
    // Only the standards they have courses of, never a higher one.
    expect(Array.from(std.options).map((o) => o.text)).toEqual(["All my standards", "Class 5", "Class 8"]);
    fireEvent.change(std, { target: { value: "8" } });
    fireEvent.change(screen.getByLabelText("Subject"), { target: { value: "english" } });
    // The school's English and the platform's English sit together.
    expect(screen.getByText("Class 8 Poems")).toBeInTheDocument();
    expect(screen.getByText("Class 8 Grammar")).toBeInTheDocument();
    expect(screen.queryByText("Class 8 Algebra")).toBeNull();
    expect(screen.queryByText("Class 5 Reading")).toBeNull();
    expect(screen.queryByText("Road safety")).toBeNull();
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
    fireEvent.click(within(dlg).getByLabelText("Class 7"));
    fireEvent.change(within(dlg).getByLabelText("Title"), { target: { value: "Class 7 Science" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Make course" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST" && c.path === `${S}/learning/courses`)?.body).toMatchObject({ kind: "SYLLABUS", gradeLevels: [7], title: "Class 7 Science" }));
    // Publishing needs a lesson first.
    expect(await screen.findByRole("button", { name: "Publish" })).toBeDisabled();
  });

  it("shows the school's former paid courses as history only", async () => {
    fakeApi(base("PRINCIPAL", {
      [`GET ${S}/learning/enrolments`]: [{ id: "e1", courseId: "p1", studentId: "st1", status: "APPROVED", createdAt: "2026-12-30T00:00:00Z", studentName: "Riya Verma", courseTitle: "Robotics", gradeName: "Class 7", amountPaise: 1000, paidAt: "2026-12-30T00:00:00Z", receiptNo: "LC-1" }],
    }));
    renderAt("/learning/courses/enrolments");
    expect(await screen.findByText("Riya Verma")).toBeInTheDocument();
    expect(screen.getByText("LC-1")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Approve|Refuse|Withdraw|Record payment/ })).toBeNull();
  });

  it("tags Premium Pro with its fee, Premium with the package and the rest as free", async () => {
    fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [course("g1", "GENERAL"), course("pm", "PREMIUM"), course("p1", "PREMIUM_PRO", { pricePaise: 10000 }), course("p2", "PREMIUM_PRO", { pricePaise: 4950 })],
    }));
    renderAt("/learning/courses/courses");
    const p1 = await screen.findByRole("button", { name: "Open PREMIUM_PRO course p1" });
    expect(within(p1).getByText("₹100")).toBeInTheDocument();
    expect(within(screen.getByRole("button", { name: "Open PREMIUM_PRO course p2" })).getByText("₹49.50")).toBeInTheDocument();
    expect(within(screen.getByRole("button", { name: "Open PREMIUM course pm" })).getByText("With the Premium package")).toBeInTheDocument();
    expect(within(screen.getByRole("button", { name: "Open GENERAL course g1" })).getByText("Free")).toBeInTheDocument();
  });

  it("the principal makes only free courses, sees the package, and never Premium Pro", async () => {
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/learning/courses`]: [],
      [`GET ${S}/premium-package`]: { schoolId: "s1", until: "2027-03-31", active: true },
      [`POST ${S}/learning/courses`]: (b: unknown) => ({ ...course("n1", "GENERAL", { status: "DRAFT", canEdit: true, readyVideos: 0 }), ...(b as object) }),
      [`GET ${S}/learning/courses/n1`]: { ...course("n1", "GENERAL", { status: "DRAFT", canEdit: true, readyVideos: 0 }), lessons: [] },
    }));
    renderAt("/learning/courses/courses");
    expect(await screen.findByText(/Premium package: every student watches/)).toBeInTheDocument();
    // No Premium Pro anywhere for the school: not a kind, not a tab.
    const kinds = Array.from((screen.getByLabelText("Kind") as HTMLSelectElement).options).map((o) => o.text);
    expect(kinds).toEqual(["All kinds", "For everyone", "Syllabus", "Premium"]);
    expect(screen.queryByText(/Premium Pro/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "New course" }));
    const dlg = await screen.findByRole("dialog");
    expect(within(dlg).getAllByRole("radio").map((r) => r.closest("label")?.querySelector("b")?.textContent)).toEqual(["For everyone", "Syllabus"]);
    expect(within(dlg).queryByLabelText(/Price|Fee/)).toBeNull();
    fireEvent.change(within(dlg).getByLabelText("Title"), { target: { value: "Road safety" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Make course" }));
    await waitFor(() => expect(fake.calls.some((c) => c.method === "POST" && c.path === `${S}/learning/courses`)).toBe(true));
    expect(fake.calls.find((c) => c.method === "POST" && c.path === `${S}/learning/courses`)?.body).not.toHaveProperty("pricePaise");
  });

  it("a teacher makes only syllabus courses", async () => {
    fakeApi(base("TEACHER", { [`GET ${S}/learning/courses`]: [], [`GET ${S}/subjects`]: [] }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "New course" }));
    const dlg = await screen.findByRole("dialog");
    expect(within(dlg).queryByRole("radio")).toBeNull();
    expect(within(dlg).queryByText("Premium")).toBeNull();
    expect(within(dlg).queryByLabelText(/Price|Fee/)).toBeNull();
    expect(screen.queryByText(/Premium Pro/)).toBeNull();
  });

  it("the admin makes a Premium Pro course with a fee, for every standard", async () => {
    const fake = fakeApi(base("ADMIN", {
      "GET /v1/learning/courses": [],
      "POST /v1/learning/courses": (b: unknown) => ({ ...course("n1", "PREMIUM_PRO", { platform: true, status: "DRAFT", canEdit: true, readyVideos: 0 }), ...(b as object) }),
      "GET /v1/learning/courses/n1": { ...course("n1", "PREMIUM_PRO", { platform: true, status: "DRAFT", canEdit: true, readyVideos: 0 }), lessons: [] },
    }));
    renderAt("/learning/all-schools/courses");
    fireEvent.click(await screen.findByRole("button", { name: "New course" }));
    const dlg = await screen.findByRole("dialog");
    expect(within(dlg).queryByLabelText("Fee in rupees")).toBeNull();
    fireEvent.click(within(dlg).getByRole("radio", { name: /Premium Pro/ }));
    fireEvent.change(within(dlg).getByLabelText("Fee in rupees"), { target: { value: "100" } });
    fireEvent.change(within(dlg).getByLabelText("Title"), { target: { value: "AI and robotics" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Make course" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST" && c.path === "/v1/learning/courses")?.body).toEqual({ kind: "PREMIUM_PRO", title: "AI and robotics", description: "", pricePaise: 10000, gradeLevels: [] }));
  });

  it("an enrolled student pays by UPI with the reference, then waits for Vidhya", async () => {
    const payment = { amountPaise: 10000, amount: "₹100.00", upiId: "vidhya@okbank", payee: "Vidhya Learning", link: "upi://pay?pa=vidhya@okbank&am=100.00&cu=INR", ready: true };
    const due = { ...course("p1", "PREMIUM_PRO", { pricePaise: 10000, access: "AWAITING_PAYMENT", enrolment: { id: "e1", status: "AWAITING_PAYMENT", amountPaise: 10000 }, payment }), lessons: [] };
    const fake = fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [due],
      [`GET ${S}/learning/courses/p1`]: due,
      "POST /v1/learning/pro/enrolments/e1/payment": { id: "e1", status: "PAYMENT_SUBMITTED" },
    }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "Open PREMIUM_PRO course p1" }));
    expect(await screen.findByText("vidhya@okbank")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "open a UPI app" })).toHaveAttribute("href", payment.link);
    // No test payment outside the demo gateway.
    expect(screen.queryByRole("button", { name: "make a test payment" })).toBeNull();
    fireEvent.change(screen.getByLabelText("UPI transaction reference"), { target: { value: "4123 5678 9012" } });
    fireEvent.click(screen.getByRole("button", { name: "I have paid" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST" && c.path === "/v1/learning/pro/enrolments/e1/payment")?.body).toEqual({ reference: "4123 5678 9012" }));
    expect(fake.calls.some((c) => c.method === "POST" && c.path.startsWith(S))).toBe(false);
  });

  it("the demo gateway offers a test payment, and no payee means not set up", async () => {
    const demo = { ...course("p1", "PREMIUM_PRO", { pricePaise: 10000, access: "AWAITING_PAYMENT", enrolment: { id: "e1", status: "AWAITING_PAYMENT" }, payment: { amountPaise: 10000, amount: "₹100.00", demo: true, ready: true } }), lessons: [] };
    const fake = fakeApi(base("STUDENT", { [`GET ${S}/learning/courses`]: [demo], [`GET ${S}/learning/courses/p1`]: demo, "POST /v1/learning/pro/enrolments/e1/payment": {} }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "Open PREMIUM_PRO course p1" }));
    fireEvent.click(await screen.findByRole("button", { name: "make a test payment" }));
    await waitFor(() => expect(fake.calls.find((c) => c.path === "/v1/learning/pro/enrolments/e1/payment")?.body).toEqual({}));
    cleanup();
    const off = { ...demo, payment: { amountPaise: 10000, amount: "₹100.00", ready: false } };
    fakeApi(base("STUDENT", { [`GET ${S}/learning/courses`]: [off], [`GET ${S}/learning/courses/p1`]: off }));
    renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "Open PREMIUM_PRO course p1" }));
    expect(await screen.findByText(/not set up yet/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "I have paid" })).toBeNull();
  });

  it("an approved Premium Pro lesson plays and saves through the platform routes", async () => {
    const ok = { ...course("p1", "PREMIUM_PRO", { access: "APPROVED" }), lessons: [{ id: "v1", courseId: "p1", title: "Sensors", position: 1, source: "UPLOAD", status: "READY", durationSeconds: 300, canPlay: true }] };
    const fake = fakeApi(base("STUDENT", {
      [`GET ${S}/learning/courses`]: [ok], [`GET ${S}/learning/courses/p1`]: ok,
      "POST /v1/learning/pro/videos/v1/play": { videoId: "v1", source: "UPLOAD", url: "/vidhyaservice/v1/media/videos/tok", positionSeconds: 0 },
      "POST /v1/learning/pro/videos/v1/progress": {},
    }));
    const { container } = renderAt("/learning/courses/courses");
    fireEvent.click(await screen.findByRole("button", { name: "Open PREMIUM_PRO course p1" }));
    await waitFor(() => expect(container.querySelector("video")).not.toBeNull());
    const v = container.querySelector("video")!;
    Object.defineProperty(v, "currentTime", { value: 290, configurable: true });
    fireEvent.ended(v);
    await waitFor(() => expect(fake.calls.some((c) => c.path === "/v1/learning/pro/videos/v1/progress")).toBe(true));
    expect(fake.calls.some((c) => c.path === `${S}/learning/videos/v1/play`)).toBe(false);
  });

  it("a parent pays for their child's Premium Pro course", async () => {
    const fake = fakeApi(base("PARENT", {
      "GET /v1/learning/pro/my-enrolments": [
        { id: "e1", courseId: "p1", studentId: "st1", schoolId: "s1", status: "AWAITING_PAYMENT", amountPaise: 10000, amount: "₹100.00", createdAt: "2026-12-30T00:00:00Z", updatedAt: "", studentName: "Riya Verma", courseTitle: "AI and robotics",
          payment: { amountPaise: 10000, amount: "₹100.00", upiId: "vidhya@okbank", ready: true } },
        { id: "e2", courseId: "p2", studentId: "st1", schoolId: "s1", status: "REJECTED", reason: "Payment not received.", amountPaise: 5000, amount: "₹50.00", createdAt: "2026-12-30T00:00:00Z", updatedAt: "", studentName: "Riya Verma", courseTitle: "Chess" },
      ],
      "POST /v1/learning/pro/enrolments/e1/payment": {},
    }));
    renderAt("/learning/courses/premium-pro");
    expect(await screen.findByText("AI and robotics")).toBeInTheDocument();
    expect(screen.getByText("Reason: Payment not received.")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("UPI transaction reference"), { target: { value: "412356789012" } });
    fireEvent.click(screen.getByRole("button", { name: "I have paid" }));
    await waitFor(() => expect(fake.calls.find((c) => c.path === "/v1/learning/pro/enrolments/e1/payment")?.body).toEqual({ reference: "412356789012" }));
  });

  it("the admin approves a checked payment and must give a reason to refuse", async () => {
    const row = { id: "e1", courseId: "p1", studentId: "st1", schoolId: "s1", status: "PAYMENT_SUBMITTED", amountPaise: 10000, amount: "₹100.00", paymentMode: "UPI", paymentRef: "412356789012",
      createdAt: "2026-12-30T00:00:00Z", updatedAt: "", studentName: "Riya Verma", schoolName: "Green Valley School", courseTitle: "AI and robotics" };
    const fake = fakeApi(base("ADMIN", {
      "GET /v1/learning/pro-enrolments": [row],
      "POST /v1/learning/pro-enrolments/e1/approve": {},
      "POST /v1/learning/pro-enrolments/e1/reject": {},
    }));
    renderAt("/learning/all-schools/premium-pro");
    expect(await screen.findByText("412356789012")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Refuse" }));
    let dlg = await screen.findByRole("dialog");
    expect(within(dlg).getByLabelText("Reason")).toBeRequired();
    fireEvent.change(within(dlg).getByLabelText("Reason"), { target: { value: "Payment not received." } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Refuse" }));
    await waitFor(() => expect(fake.calls.find((c) => c.path === "/v1/learning/pro-enrolments/e1/reject")?.body).toEqual({ reason: "Payment not received." }));
    fireEvent.click(await screen.findByRole("button", { name: "Approve" }));
    dlg = await screen.findByRole("dialog");
    expect(within(dlg).getByText(/reached the company's account/)).toBeInTheDocument();
    fireEvent.click(within(dlg).getByRole("button", { name: "Yes, approve" }));
    await waitFor(() => expect(fake.calls.some((c) => c.path === "/v1/learning/pro-enrolments/e1/approve")).toBe(true));
  });

  it("the admin switches a school's Premium package on until a day", async () => {
    const fake = fakeApi(base("ADMIN", {
      "GET /v1/learning/premium-packages": [{ schoolId: "s2", schoolName: "Hill View", active: false }],
      "PUT /v1/schools/s2/premium-package": {},
    }));
    renderAt("/learning/all-schools/packages");
    fireEvent.click(await screen.findByRole("button", { name: "Switch on" }));
    const dlg = await screen.findByRole("dialog");
    fireEvent.change(within(dlg).getByLabelText("Last day included"), { target: { value: "2027-12-31" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "PUT")).toMatchObject({ path: "/v1/schools/s2/premium-package", body: { until: "2027-12-31" } }));
  });

  it("the principal sees the school's prices and orders a plan", async () => {
    const plans = [
      { years: 1, pricePaise: 1000000, price: "", listPricePaise: 2000000, listPrice: "", discounted: true },
      { years: 2, pricePaise: 4000000, price: "", listPricePaise: 4000000, listPrice: "", discounted: false },
      { years: 3, pricePaise: 5000000, price: "", listPricePaise: 5000000, listPrice: "", discounted: false },
    ];
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/premium-package`]: { schoolId: "s1", active: false, plans, ownPrices: true },
      [`GET ${S}/premium-package/orders`]: [],
      [`POST ${S}/premium-package/orders`]: { id: "o1", status: "AWAITING_PAYMENT" },
    }));
    renderAt("/learning/courses/premium-package");
    expect(await screen.findByText("Choose a plan")).toBeInTheDocument();
    expect(screen.getByText("₹10,000")).toBeInTheDocument();
    expect(screen.getByText("₹20,000").tagName).toBe("S");
    expect(screen.getByText(/special price for your school/)).toBeInTheDocument();
    expect(screen.getByText("₹20,000 a year")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Order 3 years" }));
    const dlg = await screen.findByRole("dialog");
    fireEvent.click(within(dlg).getByRole("button", { name: "Place order" }));
    await waitFor(() => expect(fake.calls.find((c) => c.method === "POST")).toMatchObject({ path: `${S}/premium-package/orders`, body: { years: 3 } }));
  });

  it("the principal pays an open order with the UPI reference, or cancels it", async () => {
    const payment = { amountPaise: 2000000, amount: "", upiId: "vidhya@okbank", payee: "Vidhya Learning", ready: true };
    const open = { id: "o1", schoolId: "s1", years: 1, amountPaise: 2000000, listPricePaise: 2000000, status: "AWAITING_PAYMENT", createdAt: "2027-01-02T00:00:00Z", updatedAt: "", payment };
    const fake = fakeApi(base("PRINCIPAL", {
      [`GET ${S}/premium-package`]: { schoolId: "s1", active: false, plans: [], openOrder: open },
      [`GET ${S}/premium-package/orders`]: [open],
      [`POST ${S}/premium-package/orders/o1/payment`]: { ...open, status: "PAYMENT_SUBMITTED" },
      [`POST ${S}/premium-package/orders/o1/cancel`]: { ...open, status: "CANCELLED" },
    }));
    renderAt("/learning/courses/premium-package");
    expect(await screen.findByText("Your order: 1 year, ₹20,000")).toBeInTheDocument();
    expect(screen.queryByText("Choose a plan")).toBeNull();
    fireEvent.change(screen.getByLabelText("UPI transaction reference"), { target: { value: "412345678901" } });
    fireEvent.click(screen.getByRole("button", { name: "I have paid" }));
    await waitFor(() => expect(fake.calls.find((c) => c.path === `${S}/premium-package/orders/o1/payment`)?.body).toEqual({ reference: "412345678901" }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel this order" }));
    await waitFor(() => expect(fake.calls.some((c) => c.path === `${S}/premium-package/orders/o1/cancel`)).toBe(true));
  });

  it("the admin gives a school its own prices, with a reason", async () => {
    const plans = [1, 2, 3].map((y) => ({ years: y, pricePaise: [2000000, 4000000, 5000000][y - 1], price: "", listPricePaise: [2000000, 4000000, 5000000][y - 1], listPrice: "", discounted: false }));
    const fake = fakeApi(base("ADMIN", {
      "GET /v1/learning/premium-packages": [{ schoolId: "s2", schoolName: "Hill View", active: false, plans }],
      "GET /v1/learning/premium-package-prices": { plans },
      "PUT /v1/schools/s2/premium-package/prices": {},
      "PUT /v1/learning/premium-package-prices": { plans },
    }));
    renderAt("/learning/all-schools/packages");
    fireEvent.click(await screen.findByRole("button", { name: "Prices" }));
    let dlg = await screen.findByRole("dialog");
    fireEvent.change(within(dlg).getByLabelText("Price for 1 year"), { target: { value: "12000" } });
    expect(within(dlg).getByLabelText("Reason")).toBeRequired();
    fireEvent.change(within(dlg).getByLabelText("Reason"), { target: { value: "Government school" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(fake.calls.find((c) => c.path === "/v1/schools/s2/premium-package/prices")?.body).toEqual({ price1yPaise: 1200000, reason: "Government school" }));
    // The price list for every school.
    fireEvent.click(await screen.findByRole("button", { name: "Change prices" }));
    dlg = await screen.findByRole("dialog");
    fireEvent.change(within(dlg).getByLabelText("Price for 3 years"), { target: { value: "45000" } });
    fireEvent.click(within(dlg).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(fake.calls.find((c) => c.path === "/v1/learning/premium-package-prices" && c.method === "PUT")?.body).toEqual({ price1yPaise: 2000000, price2yPaise: 4000000, price3yPaise: 4500000 }));
  });

  it("the admin approves a school's paid order", async () => {
    const row = { id: "o1", schoolId: "s2", years: 2, amountPaise: 3000000, listPricePaise: 4000000, status: "PAYMENT_SUBMITTED", paymentMode: "UPI", paymentRef: "412345678901",
      createdAt: "2027-01-02T00:00:00Z", updatedAt: "", schoolName: "Hill View", orderedByName: "Anita" };
    const fake = fakeApi(base("ADMIN", {
      "GET /v1/learning/premium-package-orders": [row],
      "POST /v1/learning/premium-package-orders/o1/approve": { ...row, status: "APPROVED", endsOn: "2029-01-01" },
    }));
    renderAt("/learning/all-schools/package-orders");
    expect(await screen.findByText("412345678901")).toBeInTheDocument();
    expect(screen.getByText("list ₹40,000")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));
    const dlg = await screen.findByRole("dialog");
    fireEvent.click(within(dlg).getByRole("button", { name: "Yes, approve" }));
    await waitFor(() => expect(fake.calls.some((c) => c.path === "/v1/learning/premium-package-orders/o1/approve")).toBe(true));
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

  it("shows a student a syllabus without editing buttons", async () => {
    fakeApi(base("STUDENT", { [`GET ${S}/syllabi`]: [{ id: "sy1", gradeLevel: 7, academicYear: "2026-27", title: "Class 7 Mathematics", content: "Unit 1: Integers", createdAt: "", gradeName: "Class 7", hasFile: true, fileName: "maths.pdf" }] }));
    renderAt("/learning/syllabus/syllabus");
    expect(await screen.findByText("Class 7 Mathematics")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open PDF" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Publish a syllabus" })).toBeNull();
    expect(screen.queryByRole("button", { name: /Attach PDF|Replace PDF/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Read" }));
    expect(screen.getByText("Unit 1: Integers")).toBeInTheDocument();
  });

  it("opens every standard's syllabus to a student, filtered by standard and subject", async () => {
    const sy = (id: string, g: number, subj: string, title: string) => ({ id, gradeLevel: g, academicYear: "2026-27", title, content: "", createdAt: "", gradeName: `Class ${g}`, subjectName: subj, hasFile: false });
    const all = [sy("a", 5, "English", "Class 5 English"), sy("b", 9, "English", "Class 9 English"), sy("c", 9, "Science", "Class 9 Science")];
    fakeApi(base("STUDENT", { [`GET ${S}/syllabi`]: (_b: unknown, u: URL) => { const g = u.searchParams.get("gradeLevel"); return g ? all.filter((x) => x.gradeLevel === Number(g)) : all; } }));
    renderAt("/learning/syllabus/syllabus");
    // A Class 5 student also reads Class 9's syllabus: it is open.
    expect(await screen.findByText("Class 9 Science")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Standard"), { target: { value: "9" } });
    await waitFor(() => expect(screen.queryByText("Class 5 English")).toBeNull());
    fireEvent.change(screen.getByLabelText("Subject"), { target: { value: "English" } });
    expect(screen.getByText("Class 9 English")).toBeInTheDocument();
    expect(screen.queryByText("Class 9 Science")).toBeNull();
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
