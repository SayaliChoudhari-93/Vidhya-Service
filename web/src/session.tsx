// Who is signed in, which school, which child (parents), which custom-role
// permissions (STAFF), which role permissions and which modules the school
// switched off.
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { api, onSessionExpired, refreshSession, restoreToken, setKeepSignedIn, setToken } from "./api/client";
import { SessionTimeout } from "./components/SessionTimeout";
import type { Role } from "./api/catalog";

export interface User { id: string; email: string; firstName: string; lastName: string; role: Role; schoolId?: string; mfaEnabled: boolean }
export interface Child { studentUserId: string; firstName: string; lastName: string; className?: string; classId?: string }
export interface Session {
  user: User | null;
  ready: boolean;
  schoolId: string | null; // the school being worked in (ADMIN may switch)
  setSchoolId: (id: string) => void;
  permissions: string[]; // STAFF custom-role permissions
  blocked: string[]; // operations the school switched off for this role
  disabledModules: string[];
  children: Child[];
  childId: string | null; // parent: the child every page is about
  setChildId: (id: string) => void;
  yearId: string | null;
  setYearId: (id: string) => void;
  signIn: (accessToken: string) => Promise<void>;
  signOut: (everywhere?: boolean) => Promise<void>;
  reload: () => Promise<void>;
  mfaSetupRequired: boolean;
  setMfaSetupRequired: (v: boolean) => void;
}

const Ctx = createContext<Session | null>(null);

export function useSession(): Session {
  const s = useContext(Ctx);
  if (!s) throw new Error("useSession outside SessionProvider");
  return s;
}

export function SessionProvider({ children: kids }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [ready, setReady] = useState(false);
  const [schoolId, setSchoolIdState] = useState<string | null>(null);
  const [permissions, setPermissions] = useState<string[]>([]);
  const [disabledModules, setDisabled] = useState<string[]>([]);
  const [blocked, setBlocked] = useState<string[]>([]);
  const [children, setChildren] = useState<Child[]>([]);
  const [childId, setChildIdState] = useState<string | null>(null);
  const [yearId, setYearId] = useState<string | null>(null);
  const [mfaSetupRequired, setMfaSetupRequired] = useState(false);

  const loadSchool = useCallback(async (u: User, sid: string | null) => {
    setPermissions([]);
    setDisabled([]);
    setBlocked([]);
    setChildren([]);
    if (!sid) return;
    const base = `/v1/schools/${encodeURIComponent(sid)}`;
    if (u.role === "STAFF") {
      const p = await api<{ permission: string }[]>("GET", base + "/me/permissions").catch(() => []);
      setPermissions(p.map((x) => x.permission));
    }
    if (u.role !== "STAFF" && u.role !== "ADMIN") {
      const rp = await api<{ blockedRoutes?: string[] }>("GET", base + "/me/role-permissions").catch(() => ({ blockedRoutes: [] }));
      setBlocked(rp.blockedRoutes || []);
    }
    if (u.role !== "STAFF") {
      const st = await api<{ disabledModules?: string[] }>("GET", base + "/settings").catch(() => ({ disabledModules: [] }));
      setDisabled(st.disabledModules || []);
    }
    if (u.role === "PARENT") {
      const c = await api<Child[]>("GET", base + "/me/children").catch(() => []);
      setChildren(c);
      setChildIdState((cur) => (cur && c.some((x) => x.studentUserId === cur) ? cur : c[0]?.studentUserId ?? null));
    }
  }, []);

  const load = useCallback(async () => {
    // A new tab or a reopened browser: a live session refreshes silently
    // from its cookie (it keeps the session's end).
    if (!restoreToken() && !(await refreshSession())) {
      setUser(null);
      setReady(true);
      return;
    }
    try {
      const u = await api<User>("GET", "/v1/auth/me");
      setUser(u);
      const sid = u.role === "ADMIN" ? sessionStorage.getItem("vidhya.school") : u.schoolId ?? null;
      setSchoolIdState(sid);
      await loadSchool(u, sid);
    } catch {
      setToken(null);
      setUser(null);
    } finally {
      setReady(true);
    }
  }, [loadSchool]);

  useEffect(() => {
    onSessionExpired(() => {
      setToken(null);
      setUser(null);
    });
    void load();
  }, [load]);

  const value = useMemo<Session>(() => ({
    user, ready, schoolId, permissions, blocked, disabledModules, children, childId, yearId, mfaSetupRequired,
    setMfaSetupRequired,
    setYearId,
    setChildId: setChildIdState,
    setSchoolId: (id: string) => {
      sessionStorage.setItem("vidhya.school", id);
      setSchoolIdState(id);
      if (user) void loadSchool(user, id);
    },
    signIn: async (t: string) => {
      setToken(t);
      await load();
    },
    signOut: async (everywhere = true) => {
      // The session lives in an httpOnly cookie only the server can clear:
      // end this device's session, or every session of the user.
      await api("POST", "/v1/auth/logout", everywhere ? {} : { query: { device: true } }).catch(() => undefined);
      setKeepSignedIn(false);
      setToken(null);
      sessionStorage.removeItem("vidhya.school");
      setUser(null);
    },
    reload: load,
  }), [user, ready, schoolId, permissions, blocked, disabledModules, children, childId, yearId, mfaSetupRequired, load, loadSchool]);

  return <Ctx.Provider value={value}>{kids}{user && <SessionTimeout />}</Ctx.Provider>;
}
