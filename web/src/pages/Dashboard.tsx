// "Today": what each role needs first thing (design: Principal dashboard,
// Parent phone). A greeting with the role's most-used pages, then the
// numbers, then what needs attention. Each block appears only if the role
// may call its API.
import { Link } from "react-router-dom";
import {
  AlertTriangle, CalendarClock, ClipboardCheck, FileText, GraduationCap, Handshake, IndianRupee, Megaphone, Plane, ShieldAlert,
  TrendingUp, Trophy, UserX, Users, UsersRound, MailWarning, ArrowRight,
} from "lucide-react";
import { BarChart, LineChart, Ring, monthLabel } from "../components/Charts";
import { Card, Chip, Empty, ErrorNote, Skeleton, Stat, initialsOf, rupees } from "../components/ui";
import { Table } from "../components/DataView";
import { useMenu } from "../components/Shell";
import { metaFor } from "../pageMeta";
import { useSession } from "../session";
import { useCan, useLoad } from "./hooks";

type Row = Record<string, unknown>;
const DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const n = (v: unknown) => (typeof v === "number" ? v : 0);

function Hero() {
  const s = useSession();
  const menu = useMenu();
  const h = new Date().getHours();
  const hello = h < 12 ? "Good morning" : h < 17 ? "Good afternoon" : "Good evening";
  const quick = menu.flatMap((sec) => sec.pages.map((p) => ({ sec, p }))).filter(({ p }) => p.id !== "home").slice(0, 5);
  return (
    <section className="hero">
      <h1>{hello}, {s.user?.firstName}</h1>
      <p>{new Date().toLocaleDateString("en-IN", { weekday: "long", day: "numeric", month: "long", year: "numeric" })}</p>
      <div className="quick">
        {quick.map(({ sec, p }) => { const I = metaFor(sec.id, p.id).icon; return <Link key={sec.id + p.id} to={`/${sec.id}/${p.id}`}><I size={16} aria-hidden />{p.label}</Link>; })}
      </div>
    </section>
  );
}

function SchoolStats() {
  const { data, error, loading } = useLoad<Row>("GET ~/analytics/dashboard");
  if (loading && !data) return <Card><Skeleton rows={3} /></Card>;
  if (error) return <ErrorNote error={error} />;
  if (!data) return null;
  const pct = typeof data.attendanceRate30d === "number" ? `${Math.round(data.attendanceRate30d as number)}%` : "—";
  return (
    <div className="stats">
      <Stat label="Students" value={String(data.studentCount ?? "—")} icon={Users} to="/people/students" />
      <Stat label="Teachers" value={String(data.teacherCount ?? "—")} icon={UsersRound} tone="info" />
      <Stat label="Divisions" value={String(data.classCount ?? "—")} icon={GraduationCap} tone="violet" />
      <Stat label="Attendance, last 30 days" value={pct} icon={ClipboardCheck} tone={n(data.attendanceRate30d) < 75 ? "bad" : "good"} />
      <Stat label="Fees collected, last 30 days" value={rupees(data.feesCollected30d)} icon={IndianRupee} tone="good" />
      <Stat label="Leave requests waiting" value={String(data.pendingLeaveCount ?? 0)} icon={Plane} tone={n(data.pendingLeaveCount) > 0 ? "bad" : undefined} />
      <Stat label="Upcoming meetings" value={String(data.upcomingMeetings ?? 0)} icon={Handshake} tone="info" />
    </div>
  );
}

function Alerts() {
  const { data, error } = useLoad<Row>("GET ~/alerts");
  if (error) return <ErrorNote error={error} />;
  if (!data) return null;
  const c = (data.counts ?? {}) as Row;
  const long = (data.longAbsences as Row[]) ?? [];
  const missing = (data.classesWithoutAttendance as Row[]) ?? [];
  const low = (data.lowAttendance as Row[]) ?? [];
  const items: [typeof UserX, string, number, string][] = [
    [ClipboardCheck, "Divisions with no attendance yet", n(c.classesWithoutAttendance), "/attendance/attendance/register"],
    [UserX, `Absent ${data.absenceAlertDays ?? 3}+ days in a row`, n(c.longAbsences), "/attendance/attendance/student"],
    [AlertTriangle, `Below ${data.attendanceMinPercent ?? 75}% attendance`, n(c.lowAttendance), "/attendance/attendance/monthly"],
    [FileText, "Exams waiting for marks", n(c.pendingResults), "/exams/exams/marks"],
    [MailWarning, "Emails that failed, 7 days", n(data.failedEmailsLast7Days), "/overview/platform/health"],
  ];
  const open = items.filter((i) => i[2] > 0).length;
  return (
    <Card title="Needs attention today" icon={AlertTriangle} actions={data.schoolDay === false ? <Chip value="HOLIDAY" /> : open === 0 ? <Chip value="RESOLVED" /> : undefined}>
      <div className="attn">
        {items.map(([I, label, count, to]) => (
          <Link key={label} to={to}>
            <span className={`dot-ic ${count ? "bad" : "good"}`}><I size={17} aria-hidden /></span>
            <span>{label}</span>
            <span className={`n ${count ? "bad" : ""}`}>{count}</span>
            <ArrowRight size={16} aria-hidden style={{ color: "var(--muted)" }} />
          </Link>
        ))}
      </div>
      {missing.length > 0 && <><h4>Attendance not marked</h4><Table rows={missing} /></>}
      {long.length > 0 && <><h4>Long absences</h4><Table rows={long} /></>}
      {low.length > 0 && <><h4>Low attendance</h4><Table rows={low} /></>}
    </Card>
  );
}

/** Attendance % and fees by month (GET ~/analytics/trends). */
export function Trends({ months = 6 }: { months?: number }) {
  const { data, error, loading } = useLoad<Row[]>("GET ~/analytics/trends", { months });
  if (error) return <ErrorNote error={error} />;
  if (loading && !data) return <Card><Skeleton rows={6} /></Card>;
  if (!Array.isArray(data)) return null;
  const att = data.map((r) => ({ label: monthLabel(String(r.month)), value: typeof r.attendancePercent === "number" ? Math.round(r.attendancePercent as number) : null }));
  const fees = data.map((r) => ({ label: monthLabel(String(r.month)), value: n(r.feesCollected) }));
  const k = (v: number) => (v >= 100000 ? `₹${(v / 100000).toFixed(1)}L` : v >= 1000 ? `₹${Math.round(v / 1000)}k` : `₹${v}`);
  return (
    <div className="grid" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(380px, 1fr))" }}>
      <Card title="Attendance by month" icon={TrendingUp}><LineChart title="Attendance by month" points={att} format={(v) => `${v}%`} max={100} /></Card>
      <Card title="Fees collected by month" icon={IndianRupee}><BarChart title="Fees collected by month" points={fees} format={k} /></Card>
    </div>
  );
}

function ComplaintSummary() {
  const { data } = useLoad<Row>("GET ~/complaints/summary");
  if (!data) return null;
  return (
    <Card title="Complaint box" icon={ShieldAlert} actions={<Link className="btn link sm" to="/safety/complaints/box">Open <ArrowRight size={14} aria-hidden /></Link>}>
      <div className="stats" style={{ gridTemplateColumns: "repeat(3, 1fr)", marginBottom: 0 }}>
        <Stat label="New in 24 hours" value={String(data.newLast24Hours ?? 0)} tone={n(data.newLast24Hours) ? "bad" : undefined} />
        <Stat label="Pending" value={String(data.pending ?? 0)} tone={n(data.pending) ? "bad" : "good"} />
        <Stat label="Resolved" value={String(data.resolved ?? 0)} tone="good" />
      </div>
    </Card>
  );
}

function Children() {
  const s = useSession();
  const { data } = useLoad<Row[]>("GET ~/me/children");
  if (!data) return null;
  return (
    <div className="grid" style={{ marginBottom: 16 }}>
      {data.map((c) => {
        const fees = (c.fees ?? {}) as Row;
        const pct = typeof c.attendancePercent === "number" ? (c.attendancePercent as number) : null;
        const pick = () => s.setChildId(String(c.studentUserId));
        return (
          <section key={String(c.studentUserId)} className="card">
            <div className="profile-card" style={{ marginBottom: 14 }}>
              <span className="avatar lg" aria-hidden>{initialsOf(c.firstName, c.lastName)}</span>
              <div style={{ flex: 1 }}><h3>{String(c.firstName)} {String(c.lastName)}</h3><span className="caption">{String(c.className ?? "")}</span></div>
              <Ring value={pct} label="Attendance" />
            </div>
            <div className="kv" style={{ marginBottom: 12 }}>
              <dt>Attendance</dt><dd>{String(c.daysPresent ?? 0)} of {String(c.daysMarked ?? 0)} days</dd>
              <dt>{fees.nextDueDate ? `Next due ${String(fees.nextDueDate).slice(0, 10)}` : "Fees outstanding"}</dt><dd><strong>{rupees(fees.outstanding ?? 0)}</strong></dd>
            </div>
            {n(fees.overdue) > 0 && <div className="note bad">{rupees(fees.overdue)} is overdue.</div>}
            <div className="split" style={{ flexWrap: "wrap" }}>
              <Link className="btn sm" to="/people/student/attendance" onClick={pick}>Attendance</Link>
              <Link className="btn sm" to="/people/student/marks" onClick={pick}>Report card</Link>
              <Link className="btn sm" to="/people/student/fees" onClick={pick}>Fees</Link>
            </div>
          </section>
        );
      })}
    </div>
  );
}

function TodayTimetable() {
  const { data } = useLoad<Row[]>("GET ~/me/timetable");
  if (!data) return null;
  const dow = new Date().getDay();
  const today = data.filter((x) => x.dayOfWeek === dow).sort((a, b) => Number(a.periodNumber) - Number(b.periodNumber));
  return (
    <Card title={`Today · ${DAYS[dow]}`} icon={CalendarClock} actions={<Link className="btn link sm" to="/academics/timetable/mine">Whole week</Link>}>
      {today.length === 0 ? <Empty icon={CalendarClock}>No periods today.</Empty> : (
        <div className="attn">
          {today.map((x) => (
            <div key={String(x.id ?? x.periodNumber)} className="row">
              <span className="dot-ic good" style={{ fontWeight: 700 }}>P{String(x.periodNumber)}</span>
              <span><strong>{String(x.subjectName ?? "")}</strong><br /><span className="caption">{String(x.className ?? "")}</span></span>
              <span className="n" style={{ fontSize: 13, fontWeight: 500, color: "var(--muted)" }}>{String(x.startTime ?? "")}{x.endTime ? `–${x.endTime}` : ""}</span>
            </div>
          ))}
        </div>
      )}
    </Card>
  );
}

function MyClasses() {
  const { data } = useLoad<Row[]>("GET ~/me/classes");
  if (!data) return null;
  return (
    <Card title="My classes" icon={GraduationCap} actions={<Link className="btn link sm" to="/attendance/attendance/register">Mark attendance</Link>}>
      <Table rows={data.map((c) => ({ name: `${c.name}-${c.section}`, isClassTeacher: c.isClassTeacher, subjects: ((c.subjects as Row[]) ?? []).map((x) => x.name) }))} />
    </Card>
  );
}

function Upcoming({ k, title, link, icon }: { k: string; title: string; link: string; icon: typeof Users }) {
  const { data } = useLoad<Row[]>(k);
  if (!data) return null;
  return (
    <Card title={title} icon={icon} actions={<Link className="btn link sm" to={link}>See all</Link>}>
      {data.length === 0 ? <Empty icon={icon}>Nothing yet.</Empty> : (
        <div className="feed">
          {data.slice(0, 5).map((r, i) => {
            const when = String(r.startsAt ?? r.publishedAt ?? r.eventDate ?? r.date ?? r.createdAt ?? "");
            return (
              <div key={String(r.id ?? i)} className="feed-item">
                <strong>{String(r.title ?? r.name ?? "")}</strong>
                {r.body || r.description || r.agenda ? <p>{String(r.body ?? r.description ?? r.agenda)}</p> : null}
                {when && <span className="caption">{new Date(when).toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric" })}</span>}
              </div>
            );
          })}
        </div>
      )}
    </Card>
  );
}

export function Dashboard() {
  const s = useSession();
  const can = useCan();
  if (!s.schoolId) return <div className="note info">Choose a school in the top bar.</div>;
  const staffView = can("GET ~/analytics/dashboard");
  return (
    <div>
      <Hero />
      {staffView && <SchoolStats />}
      {s.user?.role === "PARENT" && <Children />}
      {(can("GET ~/alerts") || can("GET ~/complaints/summary")) && (
        <div className="grid-2">
          <div>{can("GET ~/alerts") && <Alerts />}</div>
          <div>{can("GET ~/complaints/summary") && <ComplaintSummary />}</div>
        </div>
      )}
      {can("GET ~/analytics/trends") && <Trends />}
      <div className="grid">
        {can("GET ~/me/timetable") && <TodayTimetable />}
        {can("GET ~/me/classes") && s.user?.role === "TEACHER" && <MyClasses />}
        {can("GET ~/me/meetings") && <Upcoming k="GET ~/me/meetings" title="Meetings" icon={Handshake} link="/communication/meetings/mine" />}
        {can("GET ~/me/activities") && <Upcoming k="GET ~/me/activities" title="Activities" icon={Trophy} link="/communication/activities/mine" />}
        {can("GET ~/announcements") && <Upcoming k="GET ~/announcements" title="Announcements" icon={Megaphone} link="/communication/announcements/announcements" />}
      </div>
    </div>
  );
}
