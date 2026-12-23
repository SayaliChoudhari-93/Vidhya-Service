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
    expect(operations.length).toBe(258);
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
    expect(none).not.toContain("complaints");
    expect(menuFor({ role: "STAFF", permissions: ["complaints.handle"], disabledModules: [] }).flatMap((s) => s.pages.map((p) => p.id))).toContain("complaints");
  });

  it("the complaint box is never shown to teachers, accountants or the platform admin", () => {
    for (const role of ["TEACHER", "ACCOUNTANT", "ADMIN"] as Role[]) {
      expect(menuFor({ role, permissions: [], disabledModules: [] }).flatMap((s) => s.pages.map((p) => p.id)), role).not.toContain("complaints");
    }
  });
});
