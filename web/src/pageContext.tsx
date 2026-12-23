// What a page knows: IDs chosen so far (a class, an exam, a student…) and
// a counter that makes the page's lists reload after a change.
import { createContext, useContext, useMemo, useState, type ReactNode } from "react";
import { useSession } from "./session";

export interface Picked { id: string; label: string }
interface PageState {
  picked: Record<string, Picked>;
  pick: (param: string, p: Picked | null) => void;
  version: number;
  bump: () => void;
  /** Values for {param} in paths: the school, the parent's child, the
   * signed-in student, the parent themself, then what was picked. */
  values: Record<string, string | undefined>;
}

const Ctx = createContext<PageState | null>(null);

export function usePage(): PageState {
  const c = useContext(Ctx);
  if (!c) throw new Error("usePage outside PageProvider");
  return c;
}

export function PageProvider({ children, initial }: { children: ReactNode; initial?: Record<string, Picked> }) {
  const s = useSession();
  const [picked, setPicked] = useState<Record<string, Picked>>(initial ?? {});
  const [version, setVersion] = useState(0);
  const value = useMemo<PageState>(() => {
    const fixed: Record<string, string | undefined> = { school_id: s.schoolId ?? undefined };
    if (s.user?.role === "PARENT") {
      fixed.parent_id = s.user.id;
      if (s.childId) fixed.student_id = s.childId;
    }
    if (s.user?.role === "STUDENT") fixed.student_id = s.user.id;
    if (s.yearId) fixed.year_id = s.yearId;
    const vals: Record<string, string | undefined> = { ...fixed };
    for (const [k, v] of Object.entries(picked)) if (!(k in fixed) || k === "year_id") vals[k] = v.id;
    return {
      picked, version, values: vals,
      bump: () => setVersion((v) => v + 1),
      pick: (param, p) => setPicked((cur) => {
        const next = { ...cur };
        if (p) next[param] = p; else delete next[param];
        return next;
      }),
    };
  }, [picked, version, s.schoolId, s.user, s.childId, s.yearId]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

/** Parameters the signed-in user never chooses (they are fixed for them). */
export function fixedFor(role: string | undefined): string[] {
  if (role === "PARENT") return ["school_id", "parent_id", "student_id"];
  if (role === "STUDENT") return ["school_id", "student_id"];
  return ["school_id"];
}
