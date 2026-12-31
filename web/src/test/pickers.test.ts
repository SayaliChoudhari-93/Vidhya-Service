import { describe, expect, it } from "vitest";
import { hasOp, operations, op } from "../api/catalog";
import { fieldParam, PICKERS, pickerFor, rowPicker, rowsOf } from "../pickers";
import { SECTIONS, ACCOUNT } from "../nav";
import { covered } from "../pages/PageView";

describe("ID pickers", () => {
  it("every picker lists from a real GET operation", () => {
    for (const [param, p] of Object.entries(PICKERS)) {
      for (const v of [p, ...Object.values(p.byRole ?? {})]) {
        expect(hasOp(v.list), `${param}: ${v.list}`).toBe(true);
        expect(op(v.list).method).toBe("GET");
      }
    }
  });

  it("every path ID in the API has a picker (or is the school)", () => {
    // A public route's IDs are minted by the server (a signed video link's
    // token), never chosen by a person.
    const names = new Set(operations.filter((o) => !o.public).flatMap((o) => o.params.filter((p) => p.in === "path").map((p) => p.name)));
    const missing = [...names].filter((n) => !PICKERS[n]);
    expect(missing).toEqual([]);
  });

  it("teachers pick from their own classes, parents from their children", () => {
    expect(pickerFor("class_id", "TEACHER")?.list).toBe("GET ~/me/classes");
    expect(pickerFor("class_id", "PRINCIPAL")?.list).toBe("GET ~/classes");
    expect(pickerFor("class_id", "PARENT")?.list).toBe("GET ~/me/children");
  });

  it("maps body fields to the ID they name", () => {
    expect(fieldParam("classId")).toBe("class_id");
    expect(fieldParam("studentUserId")).toBe("student_id");
    expect(fieldParam("feePlanId")).toBe("fee_plan_id");
    expect(fieldParam("teacherId")).toBe("teacher_id");
    // A year stored by name ("2026-27") picks the name; one stored by ID, the ID.
    expect(fieldParam("academicYear")).toBe("year_name");
    expect(fieldParam("academicYearId")).toBe("year_id");
    expect(fieldParam("fromAcademicYearId")).toBe("year_id");
    expect(fieldParam("name")).toBeUndefined();
  });

  it("finds rows inside wrapped list responses", () => {
    expect(rowsOf({ notifications: [{ id: "n1" }], unread: 1 }, PICKERS.notification_id)).toEqual([{ id: "n1" }]);
    expect(rowsOf({ payments: [{ id: "p1" }], total: 5 })).toEqual([{ id: "p1" }]);
    expect(rowsOf([{ id: "a" }])).toEqual([{ id: "a" }]);
    expect(rowPicker("GET ~/me/classes")?.param).toBe("class_id");
  });
});

describe("hand-built views", () => {
  it("cover only operations that are on their tab", () => {
    for (const s of SECTIONS) for (const p of s.pages) for (const t of [...p.tabs]) {
      if (!t.view) continue;
      const onTab = new Set(t.ops.map((k) => op(k).key));
      const dashExtras = new Set(["GET /v1/schools/{school_id}/complaints/summary"]);
      for (const k of covered(t.view)) if (!dashExtras.has(k)) expect(onTab.has(k) || ACCOUNT.tabs.some((a) => a.ops.some((x) => op(x).key === k)), `${p.id}/${t.id}: ${k}`).toBe(true);
    }
  });
});

describe("expand", () => {
  it("expands keys and bare paths", async () => {
    const { expand } = await import("../api/catalog");
    expect(expand("GET ~/students")).toBe("GET /v1/schools/{school_id}/students");
    expect(expand("~/attendance/bulk")).toBe("/v1/schools/{school_id}/attendance/bulk");
    expect(expand("GET /v1/schools")).toBe("GET /v1/schools");
  });
});
