// Every API operation has a place in the UI, and no role is shown a menu
// item the backend refuses. Mirrors the backend rule TEST-04 (never leave
// a route out of the sweeps).
import { describe, expect, it } from "vitest";
import { allowed, expand, op, operations, ROLES, type Role } from "../api/catalog";
import { ACCOUNT, menuFor, NOT_CALLED, PUBLIC_OPS, SECTIONS, tabVisible } from "../nav";

const placed = new Set<string>();
for (const s of SECTIONS) for (const p of s.pages) for (const t of p.tabs) for (const k of t.ops) placed.add(expand(k));
for (const t of ACCOUNT.tabs) for (const k of t.ops) placed.add(expand(k));
for (const k of PUBLIC_OPS) placed.add(k);

describe("UI coverage of the API", () => {
  it("every key in the navigation is a real API operation", () => {
    for (const s of SECTIONS) for (const p of s.pages) for (const t of p.tabs) for (const k of t.ops) expect(() => op(k), k).not.toThrow();
  });

  it("every API operation is on a page, or listed with a reason", () => {
    const missing = operations.map((o) => o.key).filter((k) => !placed.has(k) && !NOT_CALLED[k]);
    expect(missing).toEqual([]);
    expect(operations.length).toBe(290);
  });

  it("every role reaches every operation it may call", () => {
    const perms = [...new Set(operations.map((o) => o.staffPermission).filter(Boolean))] as string[];
    const gaps: string[] = [];
    for (const role of ROLES) {
      const w = { role, permissions: role === "STAFF" ? perms : [], disabledModules: [] };
      const reach = new Set<string>();
      for (const s of menuFor(w)) for (const p of s.pages) for (const t of p.tabs) for (const k of t.ops) reach.add(expand(k));
      for (const t of ACCOUNT.tabs) if (tabVisible(t, w)) for (const k of t.ops) reach.add(expand(k));
      for (const o of operations) {
        if (o.public || NOT_CALLED[o.key]) continue;
        if (allowed(o, role, w.permissions) && !reach.has(o.key)) gaps.push(`${role}: ${o.key}`);
      }
    }
    expect(gaps).toEqual([]);
  });

  it("a role never sees a page whose operations it may not call", () => {
    for (const role of ROLES) {
      for (const s of menuFor({ role, permissions: [], disabledModules: [] })) {
        for (const p of s.pages) for (const t of p.tabs) {
          expect(t.ops.some((k) => allowed(op(k), role as Role, [])), `${role} ${p.id}/${t.id}`).toBe(true);
        }
      }
    }
  });

  it("a module the school switched off disappears from the menu", () => {
    const on = menuFor({ role: "PRINCIPAL", permissions: [], disabledModules: [] }).flatMap((s) => s.pages.map((p) => p.id));
    const off = menuFor({ role: "PRINCIPAL", permissions: [], disabledModules: ["FEES", "EXAMS"] }).flatMap((s) => s.pages.map((p) => p.id));
    expect(on).toContain("collect");
    expect(off).not.toContain("collect");
    expect(off).not.toContain("exams");
  });

  it("STAFF sees only what their custom-role permissions allow", () => {
    const none = menuFor({ role: "STAFF", permissions: [], disabledModules: [] }).flatMap((s) => s.pages.map((p) => p.id));
    const fees = menuFor({ role: "STAFF", permissions: ["fees.collect", "fees.read"], disabledModules: [] }).flatMap((s) => s.pages.map((p) => p.id));
    expect(none).not.toContain("collect");
    expect(fees).toContain("collect");
    // Every staff member may file a complaint; only "complaints.handle" reads the school's.
    expect(none).toContain("complaints");
    expect(allowed(op("GET ~/complaints"), "STAFF", [])).toBe(false);
    expect(allowed(op("GET ~/complaints"), "STAFF", ["complaints.handle"])).toBe(true);
  });

  it("everyone in a school may file a complaint; only the principal, admin and trustees handle them", () => {
    for (const role of ["TEACHER", "ACCOUNTANT", "STUDENT", "PARENT", "PRINCIPAL", "ADMIN"] as Role[]) {
      expect(menuFor({ role, permissions: [], disabledModules: [] }).flatMap((s) => s.pages.map((p) => p.id)), role).toContain("complaints");
    }
    for (const role of ["TEACHER", "ACCOUNTANT", "STUDENT", "PARENT"] as Role[]) {
      expect(allowed(op("GET ~/complaints"), role, []), role).toBe(false);
      expect(allowed(op("POST ~/complaints"), role, []), role).toBe(true);
    }
    for (const role of ["PRINCIPAL", "ADMIN"] as Role[]) expect(allowed(op("POST ~/complaints"), role, []), role).toBe(false);
  });

  it("a role permission the school switched off hides its pages and tabs", () => {
    const blocked = ["POST ~/exams/{exam_id}/results", "POST ~/exams/{exam_id}/results/bulk", "PUT ~/exams/{exam_id}/results/{result_id}", "DELETE ~/exams/{exam_id}/results/{result_id}"].map(expand);
    const w = { role: "TEACHER" as Role, permissions: [], disabledModules: [] };
    expect(allowed(op("POST ~/exams/{exam_id}/results/bulk"), "TEACHER", [], blocked)).toBe(false);
    expect(allowed(op("GET ~/exams/{exam_id}/results"), "TEACHER", [], blocked)).toBe(true);
    // A whole tab goes when every operation on it is switched off.
    const all = ["GET ~/departments", "GET ~/departments/{subject_id}/teacher-attendance", "POST ~/departments/{subject_id}/teacher-attendance", "GET ~/departments/{subject_id}/leave-requests", "POST ~/departments/{subject_id}/leave-requests/{leave_id}/review"].map(expand);
    const pages = (b?: string[]) => menuFor({ ...w, blocked: b }).flatMap((s) => s.pages.flatMap((p) => p.tabs.map((t) => p.id + "/" + t.id)));
    expect(pages().some((x) => x.includes("department"))).toBe(true);
    expect(pages(all).some((x) => x.includes("department"))).toBe(false);
  });

  it("only the principal and the platform admin see role permissions", () => {
    for (const role of ROLES) {
      const ids = menuFor({ role, permissions: [], disabledModules: [] }).flatMap((s) => s.pages.map((p) => p.id));
      expect(ids.includes("role-permissions"), role).toBe(role === "PRINCIPAL" || role === "ADMIN");
    }
  });
});
