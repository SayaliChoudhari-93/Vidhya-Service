// A school's names, loaded once: the classes, subjects, staff, students,
// fee items… the signed-in user may list. Tables use it to show a name
// where an API row only carries an ID ("classIds": [...] -> "5-A, 5-B").
// Only lists the role may call are fetched (the server decides the rest),
// and nothing is stored outside memory (RULES UI-05).
import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { api, fillPath } from "./api/client";
import { allowed, op } from "./api/catalog";
import { useSession } from "./session";

type Row = Record<string, unknown>;
const s = (v: unknown) => (v === undefined || v === null ? "" : String(v));
const person = (r: Row) => [s(r.firstName), s(r.lastName)].filter(Boolean).join(" ");

const SOURCES: [string, (r: Row) => [string, string] | null][] = [
  ["GET ~/classes", (r) => [s(r.id), [s(r.name), s(r.section)].filter(Boolean).join("-")]],
  ["GET ~/subjects", (r) => [s(r.id), s(r.name)]],
  ["GET ~/teachers", (r) => [s(r.userId ?? r.id), person(r)]],
  ["GET ~/students", (r) => [s(r.userId), person(r)]],
  ["GET ~/fee-items", (r) => [s(r.id), s(r.name)]],
  ["GET ~/fee-plans", (r) => [s(r.id), s(r.name)]],
  ["GET ~/concession-types", (r) => [s(r.id), s(r.name)]],
  ["GET ~/academic-years", (r) => [s(r.id), s(r.name)]],
  ["GET ~/custom-roles", (r) => [s(r.id), s(r.name)]],
  ["GET ~/users", (r) => [s(r.id), person(r)]],
  ["GET ~/grades", (r) => [s(r.id), s(r.name)]],
];

const Ctx = createContext<Map<string, string>>(new Map());
export const useNames = () => useContext(Ctx);

export function NamesProvider({ children }: { children: ReactNode }) {
  const sess = useSession();
  const [book, setBook] = useState<Map<string, string>>(new Map());
  useEffect(() => {
    setBook(new Map());
    if (!sess.user || !sess.schoolId) return;
    let live = true;
    const next = new Map<string, string>();
    const jobs = SOURCES.filter(([k]) => allowed(op(k), sess.user!.role, sess.permissions, sess.blocked)).map(([k, f]) => {
      const o = op(k);
      return api<unknown>(o.method, fillPath(o.path, { school_id: sess.schoolId! }), { query: o.params.some((p) => p.name === "limit") ? { limit: 500 } : undefined })
        .then((d) => {
          const rows = Array.isArray(d) ? (d as Row[]) : [];
          for (const r of rows) { const e = f(r); if (e && e[0] && e[1]) next.set(e[0], e[1]); }
        }).catch(() => undefined);
    });
    void Promise.all(jobs).then(() => live && setBook(next));
    return () => { live = false; };
  }, [sess.user, sess.schoolId, sess.permissions]);
  return <Ctx.Provider value={book}>{children}</Ctx.Provider>;
}
