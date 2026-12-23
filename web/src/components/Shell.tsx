// The frame from the "Main navigation map" board.
//   Top bar  — who and where: school (switcher for ADMIN), academic year,
//              student search (staff), child switcher (parents),
//              notifications bell, help, profile menu.
//   Side menu — sections and pages for the role, minus switched-off
//              modules and (STAFF) pages their custom role does not grant.
//   Bottom tabs (phones) — four most used pages plus "More".
import { useEffect, useMemo, useRef, useState } from "react";
import { Link, NavLink, useLocation, useNavigate } from "react-router-dom";
import { api } from "../api/client";
import { allowed, op } from "../api/catalog";
import { menuFor, type Section } from "../nav";
import { useSession } from "../session";

type Row = Record<string, unknown>;
const ROLE_NAME: Record<string, string> = { ADMIN: "Platform admin", PRINCIPAL: "Principal", TEACHER: "Teacher", ACCOUNTANT: "Accountant", STAFF: "Staff", PARENT: "Parent", STUDENT: "Student" };

function useClickAway(open: boolean, close: () => void) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const h = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && close();
    const k = (e: KeyboardEvent) => e.key === "Escape" && close();
    document.addEventListener("mousedown", h);
    document.addEventListener("keydown", k);
    return () => { document.removeEventListener("mousedown", h); document.removeEventListener("keydown", k); };
  }, [open, close]);
  return ref;
}

export function useMenu(): Section[] {
  const s = useSession();
  return useMemo(() => (s.user ? menuFor({ role: s.user.role, permissions: s.permissions, disabledModules: s.disabledModules }) : []), [s.user, s.permissions, s.disabledModules]);
}

function useCan(key: string): boolean {
  const s = useSession();
  return !!s.user && !!s.schoolId && allowed(op(key), s.user.role, s.permissions);
}

function SchoolSwitcher() {
  const s = useSession();
  const [schools, setSchools] = useState<Row[]>([]);
  const [name, setName] = useState<string>("");
  useEffect(() => {
    if (s.user?.role === "ADMIN") api<Row[]>("GET", "/v1/schools").then(setSchools).catch(() => setSchools([]));
    else if (s.schoolId) api<Row>("GET", `/v1/schools/${encodeURIComponent(s.schoolId)}`).then((x) => setName(String(x.name ?? ""))).catch(() => undefined);
  }, [s.user, s.schoolId]);
  if (s.user?.role !== "ADMIN") return <span className="hide-sm" style={{ fontWeight: 600 }}>{name}</span>;
  return (
    <select aria-label="School" value={s.schoolId ?? ""} onChange={(e) => s.setSchoolId(e.target.value)}>
      <option value="">Choose a school…</option>
      {schools.map((x) => <option key={String(x.id)} value={String(x.id)}>{String(x.name)}</option>)}
    </select>
  );
}

function YearSwitcher() {
  const s = useSession();
  const [years, setYears] = useState<Row[]>([]);
  const ok = useCan("GET ~/academic-years");
  useEffect(() => {
    if (!ok || !s.schoolId) return;
    api<Row[]>("GET", `/v1/schools/${encodeURIComponent(s.schoolId)}/academic-years`).then((y) => {
      setYears(y);
      const cur = y.find((x) => x.isCurrent) ?? y[0];
      if (cur && !s.yearId) s.setYearId(String(cur.id));
    }).catch(() => setYears([]));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ok, s.schoolId]);
  if (!years.length) return null;
  return (
    <select className="hide-sm" aria-label="Academic year" value={s.yearId ?? ""} onChange={(e) => s.setYearId(e.target.value)}>
      {years.map((y) => <option key={String(y.id)} value={String(y.id)}>{String(y.name)}{y.isCurrent ? " (current)" : ""}</option>)}
    </select>
  );
}

function StudentSearch() {
  const s = useSession();
  const nav = useNavigate();
  const [q, setQ] = useState("");
  const [rows, setRows] = useState<Row[] | null>(null);
  const ok = useCan("GET ~/students/search");
  const ref = useClickAway(rows !== null, () => setRows(null));
  useEffect(() => {
    if (!ok || q.trim().length < 2) { setRows(null); return; }
    const t = setTimeout(() => {
      api<Row[]>("GET", `/v1/schools/${encodeURIComponent(s.schoolId!)}/students/search`, { query: { q: q.trim() } }).then(setRows).catch(() => setRows([]));
    }, 250);
    return () => clearTimeout(t);
  }, [q, ok, s.schoolId]);
  if (!ok) return null;
  return (
    <div className="search" ref={ref}>
      <input type="search" aria-label="Find a student" placeholder="Find a student by name or admission no." value={q} onChange={(e) => setQ(e.target.value)} />
      {rows && (
        <div className="search-results" role="listbox">
          {rows.length === 0 && <div className="empty">No student found.</div>}
          {rows.map((r) => (
            <button key={String(r.studentUserId)} role="option" onClick={() => { setRows(null); setQ(""); nav(`/people/student/overview?student_id=${encodeURIComponent(String(r.studentUserId))}&label=${encodeURIComponent(`${r.firstName} ${r.lastName}`)}`); }}>
              <strong>{String(r.firstName)} {String(r.lastName)}</strong> <span className="muted">· {String(r.className ?? "")} · {String(r.admissionNumber ?? "")}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function ChildSwitcher() {
  const s = useSession();
  if (s.user?.role !== "PARENT" || s.children.length === 0) return null;
  return (
    <select aria-label="Child" value={s.childId ?? ""} onChange={(e) => s.setChildId(e.target.value)}>
      {s.children.map((c) => <option key={c.studentUserId} value={c.studentUserId}>{c.firstName} {c.lastName}{c.className ? ` · ${c.className}` : ""}</option>)}
    </select>
  );
}

function Bell() {
  const s = useSession();
  const loc = useLocation();
  const [n, setN] = useState(0);
  const ok = useCan("GET ~/me/notifications/unread-count");
  useEffect(() => {
    if (!ok) return;
    let live = true;
    const load = () => api<{ unread?: number }>("GET", `/v1/schools/${encodeURIComponent(s.schoolId!)}/me/notifications/unread-count`).then((r) => live && setN(r?.unread ?? 0)).catch(() => undefined);
    void load();
    const t = setInterval(load, 60_000);
    return () => { live = false; clearInterval(t); };
  }, [ok, s.schoolId, loc.pathname]);
  if (!ok) return null;
  return (
    <Link to="/communication/notifications/inbox" className="icon" aria-label={`Notifications, ${n} unread`} style={{ display: "grid", placeItems: "center", textDecoration: "none" }}>
      🔔{n > 0 && <span className="badge">{n > 99 ? "99+" : n}</span>}
    </Link>
  );
}

function ProfileMenu() {
  const s = useSession();
  const [open, setOpen] = useState(false);
  const ref = useClickAway(open, () => setOpen(false));
  const u = s.user!;
  const initials = (u.firstName?.[0] ?? "") + (u.lastName?.[0] ?? "");
  const links: [string, string][] = [
    ["profile", "My profile and password"], ["two-factor", "Two-factor sign-in"], ["permissions", "My permissions"],
    ["leave", "My leave requests"], ["data", "My data requests"], ["privacy", "Privacy notice"], ["school", "My school"],
  ];
  return (
    <div ref={ref}>
      <button className="icon" aria-haspopup="menu" aria-expanded={open} aria-label="Profile menu" onClick={() => setOpen(!open)}
        style={{ background: "var(--teal)", width: 40, height: 40, minWidth: 40, minHeight: 40, borderRadius: 20, font: "700 14px var(--body)" }}>{initials || "?"}</button>
      {open && (
        <div className="menu-pop" role="menu">
          <div className="who"><strong>{u.firstName} {u.lastName}</strong><div className="caption">{ROLE_NAME[u.role] ?? u.role} · {u.email}</div></div>
          {links.filter(([id]) => id !== "permissions" || u.role === "STAFF").map(([id, label]) => (
            <Link key={id} role="menuitem" to={`/account/account/${id}`} onClick={() => setOpen(false)}>{label}</Link>
          ))}
          <button className="item" role="menuitem" onClick={() => void s.signOut(false)}>Sign out</button>
          <button className="item" role="menuitem" onClick={() => void s.signOut(true)}>Sign out on every device</button>
        </div>
      )}
    </div>
  );
}

function Help() {
  const [open, setOpen] = useState(false);
  const ref = useClickAway(open, () => setOpen(false));
  return (
    <div ref={ref} className="hide-sm">
      <button className="icon" aria-label="Help" onClick={() => setOpen(!open)}>?</button>
      {open && (
        <div className="menu-pop" role="dialog" aria-label="Help">
          <div className="who"><strong>Need help?</strong></div>
          <p className="caption" style={{ padding: "0 12px" }}>When something goes wrong, the message shows a <em>reference for support</em>. Send that reference to your school office or the platform team; it lets them find exactly what happened without asking for your password.</p>
          <p className="caption" style={{ padding: "0 12px" }}>Statuses always come with a word and a colour: <span className="chip good">present</span> <span className="chip bad">absent</span> <span className="chip warn">pending</span>.</p>
        </div>
      )}
    </div>
  );
}

export function Shell({ children }: { children: React.ReactNode }) {
  const s = useSession();
  const menu = useMenu();
  const loc = useLocation();
  const [sideOpen, setSideOpen] = useState(false);
  useEffect(() => setSideOpen(false), [loc.pathname]);
  const first = menu.flatMap((sec) => sec.pages.map((p) => ({ sec, p }))).slice(0, 4);
  const SHORT: Record<string, string> = { "my-classes": "Classes", "my-children": "Children", "fee-setup": "Fee setup", daybook: "Day book", "family-concerns": "Concerns", "data-protection": "Privacy", "child-protection": "Safety", "custom-roles": "Roles" };
  const ICON: Record<string, string> = { homework: "📒", calendar: "📅", "my-children": "👪", "family-concerns": "💬", complaints: "🛡", leave: "🏖", activities: "🏅", daybook: "📒", classes: "🏫",  home: "🏠", attendance: "✅", exams: "📝", collect: "₹", notifications: "🔔", students: "👥", "my-classes": "📚", timetable: "🗓", meetings: "🤝", platform: "🏫", announcements: "📣" };
  return (
    <div className="app">
      <header className="topbar">
        <Link to="/" className="brand" style={{ textDecoration: "none" }}>Vidhya</Link>
        <SchoolSwitcher />
        <YearSwitcher />
        <div className="grow" />
        <StudentSearch />
        <ChildSwitcher />
        <Bell />
        <Help />
        <ProfileMenu />
      </header>
      <nav className={`side ${sideOpen ? "open" : ""}`} aria-label="Main menu">
        {s.user?.role === "ADMIN" && !s.schoolId && <div className="note info">Choose a school in the top bar to see its pages.</div>}
        {menu.map((sec) => (
          <div key={sec.id}>
            <h5>{sec.label}</h5>
            {sec.pages.map((p) => <NavLink key={p.id} to={`/${sec.id}/${p.id}`}>{p.label}</NavLink>)}
          </div>
        ))}
      </nav>
      <main className="main" id="main">{children}</main>
      <nav className="bottom-tabs" aria-label="Quick menu">
        {first.map(({ sec, p }) => (
          <NavLink key={p.id} to={`/${sec.id}/${p.id}`}><span aria-hidden>{ICON[p.id] ?? "•"}</span>{SHORT[p.id] ?? p.label.split(" ")[0]}</NavLink>
        ))}
        <button onClick={() => setSideOpen(!sideOpen)} aria-expanded={sideOpen}><span aria-hidden>☰</span>More</button>
      </nav>
    </div>
  );
}
