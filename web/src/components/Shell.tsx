// The frame from the "Main navigation map" board.
//   Top bar  — who and where: school (switcher for ADMIN), academic year,
//              student search (staff), the command palette (Ctrl+K),
//              child switcher (parents), notifications, help, profile.
//   Side menu — sections and pages for the role, minus switched-off
//              modules and (STAFF) pages their custom role does not grant.
//              Groups fold away; the whole menu folds to an icon rail.
//   Bottom tabs (phones) — four most used pages plus "More".
import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link, NavLink, useLocation, useNavigate } from "react-router-dom";
import {
  Bell, ChevronDown, CornerDownLeft, HelpCircle, KeyRound, LogOut, Menu, PanelLeftClose, PanelLeftOpen, Search, ShieldCheck, UserRound,
  FileClock, ScrollText, School, MonitorX, Siren,
} from "lucide-react";
import { api } from "../api/client";
import { allowed, op } from "../api/catalog";
import { ACCOUNT, menuFor, type Section } from "../nav";
import { metaFor } from "../pageMeta";
import { useSession } from "../session";
import { initialsOf } from "./ui";

type Row = Record<string, unknown>;
export const ROLE_NAME: Record<string, string> = { ADMIN: "Platform admin", PRINCIPAL: "Principal", TEACHER: "Teacher", ACCOUNTANT: "Accountant", STAFF: "Staff", PARENT: "Parent", STUDENT: "Student" };
// A user's own layout choice (menu folded, groups shut). Not data, so it
// may live in localStorage (RULES UI-03/05 are about tokens and responses).
const PREF = "vidhya.ui";
const readPref = (): { rail?: boolean; shut?: string[] } => { try { return JSON.parse(localStorage.getItem(PREF) ?? "{}"); } catch { return {}; } };
const writePref = (p: { rail?: boolean; shut?: string[] }) => { try { localStorage.setItem(PREF, JSON.stringify({ ...readPref(), ...p })); } catch { /* private mode */ } };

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
  return useMemo(() => (s.user ? menuFor({ role: s.user.role, permissions: s.permissions, disabledModules: s.disabledModules, blocked: s.blocked }) : []), [s.user, s.permissions, s.disabledModules, s.blocked]);
}

function useCan(key: string): boolean {
  const s = useSession();
  return !!s.user && !!s.schoolId && allowed(op(key), s.user.role, s.permissions, s.blocked);
}

function SchoolSwitcher() {
  const s = useSession();
  const [schools, setSchools] = useState<Row[]>([]);
  const [name, setName] = useState<string>("");
  useEffect(() => {
    if (s.user?.role === "ADMIN") api<Row[]>("GET", "/v1/schools").then(setSchools).catch(() => setSchools([]));
    else if (s.schoolId) api<Row>("GET", `/v1/schools/${encodeURIComponent(s.schoolId)}`).then((x) => setName(String(x.name ?? ""))).catch(() => undefined);
  }, [s.user, s.schoolId]);
  if (s.user?.role !== "ADMIN") return name ? <span className="school-name hide-sm" title={name}>{name}</span> : null;
  return (
    <select className="top-select" aria-label="School" value={s.schoolId ?? ""} onChange={(e) => s.setSchoolId(e.target.value)}>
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
    <select className="top-select hide-sm" aria-label="Academic year" value={s.yearId ?? ""} onChange={(e) => s.setYearId(e.target.value)}>
      {years.map((y) => <option key={String(y.id)} value={String(y.id)}>{String(y.name)}{y.isCurrent ? " · current" : ""}</option>)}
    </select>
  );
}

const studentLink = (r: Row) => `/people/student/overview?student_id=${encodeURIComponent(String(r.studentUserId))}&label=${encodeURIComponent(`${r.firstName} ${r.lastName}`)}`;

function useStudentSearch(q: string) {
  const s = useSession();
  const ok = useCan("GET ~/students/search");
  const [rows, setRows] = useState<Row[] | null>(null);
  useEffect(() => {
    if (!ok || q.trim().length < 2) { setRows(null); return; }
    let live = true;
    const t = setTimeout(() => {
      api<Row[]>("GET", `/v1/schools/${encodeURIComponent(s.schoolId!)}/students/search`, { query: { q: q.trim() } })
        .then((r) => live && setRows(r)).catch(() => live && setRows([]));
    }, 220);
    return () => { live = false; clearTimeout(t); };
  }, [q, ok, s.schoolId]);
  return { ok, rows };
}

function StudentSearch() {
  const nav = useNavigate();
  const [q, setQ] = useState("");
  const { ok, rows } = useStudentSearch(q);
  const [open, setOpen] = useState(false);
  const ref = useClickAway(open, () => setOpen(false));
  useEffect(() => setOpen(rows !== null), [rows]);
  if (!ok) return null;
  return (
    <div className="search" ref={ref}>
      <Search size={17} className="lead" aria-hidden />
      <input type="search" aria-label="Find a student" placeholder="Find a student by name or admission no." value={q} onChange={(e) => setQ(e.target.value)} />
      {open && rows && (
        <div className="search-results" role="listbox">
          {rows.length === 0 && <div className="empty" style={{ padding: 14 }}>No student found.</div>}
          {rows.map((r) => (
            <button key={String(r.studentUserId)} role="option" onClick={() => { setOpen(false); setQ(""); nav(studentLink(r)); }}>
              <span className="avatar soft" style={{ width: 30, height: 30, fontSize: 11, borderRadius: 9 }}>{initialsOf(r.firstName, r.lastName)}</span>
              <span><strong>{String(r.firstName)} {String(r.lastName)}</strong><br /><span className="caption">{String(r.className ?? "")} · {String(r.admissionNumber ?? "")}</span></span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** Ctrl+K / ⌘K: jump to any page or tab the role can open, or a student. */
function CommandPalette({ onClose }: { onClose: () => void }) {
  const menu = useMenu();
  const nav = useNavigate();
  const [q, setQ] = useState("");
  const [i, setI] = useState(0);
  const { rows } = useStudentSearch(q);
  const items = useMemo(() => {
    const all: { label: string; where: string; to: string; Icon: typeof Search }[] = [];
    for (const sec of menu) for (const p of sec.pages) {
      const m = metaFor(sec.id, p.id);
      all.push({ label: p.label, where: sec.label, to: `/${sec.id}/${p.id}`, Icon: m.icon });
      if (p.tabs.length > 1) for (const t of p.tabs) all.push({ label: `${p.label} › ${t.label}`, where: sec.label, to: `/${sec.id}/${p.id}/${t.id}`, Icon: m.icon });
    }
    for (const t of ACCOUNT.tabs) all.push({ label: t.label, where: "My account", to: `/account/account/${t.id}`, Icon: UserRound });
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    const pages = all.filter((x) => words.every((w) => `${x.label} ${x.where}`.toLowerCase().includes(w))).slice(0, 12);
    const kids = (rows ?? []).slice(0, 6).map((r) => ({ label: `${r.firstName} ${r.lastName}`, where: `${r.className ?? ""} · ${r.admissionNumber ?? ""}`, to: studentLink(r), Icon: UserRound }));
    return [...kids, ...pages];
  }, [menu, q, rows]);
  useEffect(() => setI(0), [q]);
  const go = (to: string) => { onClose(); nav(to); };
  return (
    <div className="modal-back" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal palette" role="dialog" aria-modal="true" aria-label="Go to">
        <div className="p-input">
          <Search size={18} aria-hidden style={{ color: "var(--muted)" }} />
          <input autoFocus aria-label="Go to a page or student" placeholder="Go to a page, tab or student…" value={q} onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") onClose();
              if (e.key === "ArrowDown") { e.preventDefault(); setI((x) => Math.min(items.length - 1, x + 1)); }
              if (e.key === "ArrowUp") { e.preventDefault(); setI((x) => Math.max(0, x - 1)); }
              if (e.key === "Enter" && items[i]) go(items[i].to);
            }} />
          <span className="kbd">Esc</span>
        </div>
        <ul role="listbox" aria-label="Results">
          {items.length === 0 && <li className="empty" style={{ padding: 18 }}>Nothing matches “{q}”.</li>}
          {items.map((x, n) => (
            <li key={x.to + n}>
              <button role="option" aria-selected={n === i} onMouseEnter={() => setI(n)} onClick={() => go(x.to)}>
                <x.Icon size={17} aria-hidden /> {x.label} <span className="where">{x.where}</span>
              </button>
            </li>
          ))}
        </ul>
        <div className="p-foot"><span><span className="kbd">↑</span> <span className="kbd">↓</span> to move</span><span><span className="kbd"><CornerDownLeft size={10} /></span> to open</span></div>
      </div>
    </div>
  );
}

function ChildSwitcher() {
  const s = useSession();
  if (s.user?.role !== "PARENT" || s.children.length === 0) return null;
  return (
    <select className="top-select" aria-label="Child" value={s.childId ?? ""} onChange={(e) => s.setChildId(e.target.value)}>
      {s.children.map((c) => <option key={c.studentUserId} value={c.studentUserId}>{c.firstName} {c.lastName}{c.className ? ` · ${c.className}` : ""}</option>)}
    </select>
  );
}

function BellLink() {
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
    <Link to="/communication/notifications/inbox" className="icon" aria-label={`Notifications, ${n} unread`}>
      <Bell size={20} aria-hidden />{n > 0 && <span className="badge">{n > 99 ? "99+" : n}</span>}
    </Link>
  );
}

/** The emergency button: always one click away, in red, for everyone who
 * may press it (students and everyone working at the school). */
function EmergencyButton() {
  const ok = useCan("POST ~/emergencies");
  if (!ok) return null;
  return (
    <Link to="/safety/emergency" className="emergency-btn" aria-label="Emergency: press for help">
      <Siren size={18} aria-hidden /><span className="hide-sm">Emergency</span>
    </Link>
  );
}

/** A red band on every page while an emergency the user was alerted about
 * (or, for the principal, any in the school) is still open. */
function EmergencyBanner() {
  const s = useSession();
  const loc = useLocation();
  const ok = useCan("GET ~/emergencies");
  const [rows, setRows] = useState<Row[]>([]);
  useEffect(() => {
    if (!ok || !s.schoolId) { setRows([]); return; }
    let live = true;
    const load = () => api<Row[]>("GET", `/v1/schools/${encodeURIComponent(s.schoolId!)}/emergencies`, { query: { status: "ACTIVE" } })
      .then((r) => live && setRows(Array.isArray(r) ? r : [])).catch(() => undefined);
    void load();
    const t = setInterval(load, 30_000);
    return () => { live = false; clearInterval(t); };
  }, [ok, s.schoolId, loc.pathname]);
  if (!rows.length || loc.pathname.startsWith("/safety/emergency")) return null;
  const e = rows[0];
  return (
    <Link to="/safety/emergency" className="emergency-banner" role="alert">
      <Siren size={18} aria-hidden />
      <span><strong>Emergency:</strong> {String(e.kind ?? "").toLowerCase()} at {String(e.location ?? "")}, pressed by {String(e.raisedByName ?? "")}{rows.length > 1 ? ` (+${rows.length - 1} more)` : ""}. Open</span>
    </Link>
  );
}

function ProfileMenu() {
  const s = useSession();
  const [open, setOpen] = useState(false);
  const ref = useClickAway(open, () => setOpen(false));
  const u = s.user!;
  const links: [string, string, typeof UserRound][] = [
    ["profile", "My profile and password", UserRound], ["two-factor", "Two-factor sign-in", KeyRound], ["changes", "Change my details", FileClock],
    ["permissions", "My permissions", ShieldCheck], ["leave", "My leave requests", FileClock], ["data", "My data requests", ScrollText],
    ["privacy", "Privacy notice", ShieldCheck], ["school", "My school", School],
  ];
  return (
    <div ref={ref}>
      <button className="avatar" aria-haspopup="menu" aria-expanded={open} aria-label="Profile menu" onClick={() => setOpen(!open)}>{initialsOf(u.firstName, u.lastName)}</button>
      {open && (
        <div className="menu-pop" role="menu">
          <div className="who">
            <span className="avatar lg" aria-hidden>{initialsOf(u.firstName, u.lastName)}</span>
            <div><strong>{u.firstName} {u.lastName}</strong><div className="caption">{u.email}</div><span className="role-pill">{ROLE_NAME[u.role] ?? u.role}</span></div>
          </div>
          <hr />
          {links.filter(([id]) => id !== "permissions" || u.role === "STAFF").map(([id, label, I]) => (
            <Link key={id} role="menuitem" to={`/account/account/${id}`} onClick={() => setOpen(false)}><I size={17} aria-hidden />{label}</Link>
          ))}
          <hr />
          <button className="item" role="menuitem" onClick={() => void s.signOut(false)}><LogOut size={17} aria-hidden />Sign out</button>
          <button className="item danger" role="menuitem" onClick={() => void s.signOut(true)}><MonitorX size={17} aria-hidden />Sign out on every device</button>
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
      <button className="icon" aria-label="Help" onClick={() => setOpen(!open)}><HelpCircle size={20} aria-hidden /></button>
      {open && (
        <div className="menu-pop" role="dialog" aria-label="Help" style={{ padding: 16 }}>
          <strong>Need help?</strong>
          <p className="caption">Press <span className="kbd">Ctrl</span> <span className="kbd">K</span> anywhere to jump to a page, a tab or a student.</p>
          <p className="caption">When something goes wrong, the message shows a <em>reference for support</em>. Send that reference to your school office or the platform team; it lets them find exactly what happened without asking for your password.</p>
          <p className="caption">Statuses always come with a word and a colour: <span className="chip good">present</span> <span className="chip bad">absent</span> <span className="chip warn">pending</span></p>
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
  const [rail, setRail] = useState(() => !!readPref().rail);
  const [shut, setShut] = useState<string[]>(() => readPref().shut ?? []);
  const [palette, setPalette] = useState(false);
  useEffect(() => setSideOpen(false), [loc.pathname]);
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") { e.preventDefault(); setPalette((p) => !p); }
    };
    document.addEventListener("keydown", k);
    return () => document.removeEventListener("keydown", k);
  }, []);
  const toggleGroup = (id: string) => setShut((cur) => { const next = cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]; writePref({ shut: next }); return next; });
  const first = menu.flatMap((sec) => sec.pages.map((p) => ({ sec, p }))).slice(0, 4);
  const SHORT: Record<string, string> = { "my-classes": "Classes", "my-children": "Children", "fee-setup": "Fee setup", daybook: "Day book", "family-concerns": "Concerns", "data-protection": "Privacy", "child-protection": "Safety", "custom-roles": "Roles", home: "Home" };
  return (
    <div className={`app${rail ? " collapsed" : ""}`}>
      <header className="topbar">
        <Link to="/" className="brand" aria-label="Vidhya home"><span className="brand-mark" aria-hidden>V</span><span className="hide-sm">Vidhya</span></Link>
        <SchoolSwitcher />
        <YearSwitcher />
        <div className="grow" />
        <StudentSearch />
        <button className="cmd-btn" onClick={() => setPalette(true)} aria-label="Go to (Ctrl+K)"><Search size={16} aria-hidden />Go to <span className="kbd">Ctrl K</span></button>
        <EmergencyButton />
        <ChildSwitcher />
        <BellLink />
        <Help />
        <ProfileMenu />
      </header>
      <nav className={`side ${sideOpen ? "open" : ""}`} aria-label="Main menu">
        {s.user?.role === "ADMIN" && !s.schoolId && <div className="note info" style={{ margin: 6 }}>Choose a school in the top bar to see its pages.</div>}
        {menu.map((sec) => {
          const closed = shut.includes(sec.id) && !sec.pages.some((p) => loc.pathname.startsWith(`/${sec.id}/${p.id}`));
          return (
            <div key={sec.id} className={`side-group${closed ? " shut" : ""}`}>
              <button aria-expanded={!closed} onClick={() => toggleGroup(sec.id)} title={sec.label}>
                <span>{sec.label}</span><ChevronDown size={14} aria-hidden />
              </button>
              <div className="side-links">
                {sec.pages.map((p) => {
                  const I = metaFor(sec.id, p.id).icon;
                  return (
                    <NavLink key={p.id} to={`/${sec.id}/${p.id}`} title={rail ? p.label : undefined} aria-label={rail ? p.label : undefined}
                      className={({ isActive }) => (isActive || (sec.id === "overview" && p.id === "home" && loc.pathname === "/") ? "active" : "")}>
                      <I size={18} aria-hidden /><span className="lbl">{p.label}</span>
                    </NavLink>
                  );
                })}
              </div>
            </div>
          );
        })}
        <div className="side-foot hide-sm">
          <button className="collapse-btn" onClick={() => { setRail(!rail); writePref({ rail: !rail }); }} aria-label={rail ? "Expand menu" : "Collapse menu"}>
            {rail ? <PanelLeftOpen size={18} aria-hidden /> : <PanelLeftClose size={18} aria-hidden />}<span className="lbl">Collapse menu</span>
          </button>
        </div>
      </nav>
      <main className="main" id="main" key={loc.pathname}><EmergencyBanner />{children}</main>
      <nav className="bottom-tabs" aria-label="Quick menu">
        {first.map(({ sec, p }) => {
          const I = metaFor(sec.id, p.id).icon;
          return <NavLink key={p.id} to={`/${sec.id}/${p.id}`}><I size={20} aria-hidden />{SHORT[p.id] ?? p.label.split(" ")[0]}</NavLink>;
        })}
        <button onClick={() => setSideOpen(!sideOpen)} aria-expanded={sideOpen}><Menu size={20} aria-hidden />More</button>
      </nav>
      {palette && createPortal(<CommandPalette onClose={() => setPalette(false)} />, document.body)}
    </div>
  );
}
