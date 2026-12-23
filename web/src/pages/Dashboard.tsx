// "Today": what each role needs first thing (design: Principal dashboard,
// Parent phone). Each block appears only if the role may call its API.
import { Link } from "react-router-dom";
import { Card, ErrorNote, Spinner, Stat, rupees, Chip } from "../components/ui";
import { Table } from "../components/DataView";
import { useSession } from "../session";
import { useCan, useLoad } from "./hooks";

type Row = Record<string, unknown>;
const DAYS = ["", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];

function SchoolStats() {
  const { data, error, loading } = useLoad<Row>("GET ~/analytics/dashboard");
  if (loading) return <Spinner />;
  if (error) return <ErrorNote error={error} />;
  if (!data) return null;
  const pct = typeof data.attendanceRate30d === "number" ? `${Math.round(data.attendanceRate30d as number)}%` : "—";
  return (
    <div className="stats">
      <Stat label="Students" value={String(data.studentCount ?? "—")} />
      <Stat label="Teachers" value={String(data.teacherCount ?? "—")} />
      <Stat label="Divisions" value={String(data.classCount ?? "—")} />
      <Stat label="Attendance, last 30 days" value={pct} tone={(data.attendanceRate30d as number) < 75 ? "bad" : "good"} />
      <Stat label="Fees collected, last 30 days" value={rupees(data.feesCollected30d)} tone="good" />
      <Stat label="Leave requests waiting" value={String(data.pendingLeaveCount ?? 0)} tone={(data.pendingLeaveCount as number) > 0 ? "bad" : undefined} />
      <Stat label="Upcoming meetings" value={String(data.upcomingMeetings ?? 0)} />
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
  return (
    <Card title="Needs attention today" actions={data.schoolDay === false ? <Chip value="HOLIDAY" /> : undefined}>
      <div className="stats">
        <Stat label="Divisions with no attendance yet" value={String(c.classesWithoutAttendance ?? 0)} tone={(c.classesWithoutAttendance as number) ? "bad" : "good"} />
        <Stat label={`Absent ${data.absenceAlertDays ?? 3}+ days in a row`} value={String(c.longAbsences ?? 0)} tone={(c.longAbsences as number) ? "bad" : "good"} />
        <Stat label={`Below ${data.attendanceMinPercent ?? 75}% attendance`} value={String(c.lowAttendance ?? 0)} tone={(c.lowAttendance as number) ? "bad" : "good"} />
        <Stat label="Exams waiting for marks" value={String(c.pendingResults ?? 0)} />
        <Stat label="Emails that failed, 7 days" value={String(data.failedEmailsLast7Days ?? 0)} tone={(data.failedEmailsLast7Days as number) ? "bad" : undefined} />
      </div>
      {missing.length > 0 && <><h4>Attendance not marked</h4><Table rows={missing} /></>}
      {long.length > 0 && <><h4>Long absences</h4><Table rows={long} /></>}
      {low.length > 0 && <><h4>Low attendance</h4><Table rows={low} /></>}
    </Card>
  );
}

function ComplaintSummary() {
  const { data } = useLoad<Row>("GET ~/complaints/summary");
  if (!data) return null;
  return (
    <Card title="Complaint box" actions={<Link to="/safety/complaints/box">Open</Link>}>
      <div className="stats">
        <Stat label="New in 24 hours" value={String(data.newLast24Hours ?? 0)} tone={(data.newLast24Hours as number) ? "bad" : undefined} />
        <Stat label="Pending" value={String(data.pending ?? 0)} tone={(data.pending as number) ? "bad" : "good"} />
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
    <div className="grid">
      {data.map((c) => {
        const fees = (c.fees ?? {}) as Row;
        const pct = typeof c.attendancePercent === "number" ? Math.round(c.attendancePercent as number) : null;
        return (
          <Card key={String(c.studentUserId)} title={`${c.firstName} ${c.lastName}`} actions={<span className="caption">{String(c.className ?? "")}</span>}>
            <div className="stats" style={{ gridTemplateColumns: "1fr 1fr" }}>
              <Stat label={`Attendance (${c.daysPresent ?? 0} of ${c.daysMarked ?? 0} days)`} value={pct === null ? "—" : `${pct}%`} tone={pct !== null && pct < 75 ? "bad" : "good"} />
              <Stat label={fees.nextDueDate ? `Next due ${String(fees.nextDueDate).slice(0, 10)}` : "Fees outstanding"} value={rupees(fees.outstanding ?? 0)} tone={(fees.overdue as number) > 0 ? "bad" : undefined} />
            </div>
            {(fees.overdue as number) > 0 && <div className="note bad">{rupees(fees.overdue)} is overdue.</div>}
            <div className="toolbar">
              <Link className="btn" to="/people/student/attendance" onClick={() => s.setChildId(String(c.studentUserId))}>Attendance</Link>
              <Link className="btn" to="/people/student/marks" onClick={() => s.setChildId(String(c.studentUserId))}>Report card</Link>
              <Link className="btn" to="/people/student/fees" onClick={() => s.setChildId(String(c.studentUserId))}>Fees</Link>
            </div>
          </Card>
        );
      })}
    </div>
  );
}

function TodayTimetable() {
  const { data } = useLoad<Row[]>("GET ~/me/timetable");
  if (!data) return null;
  const dow = ((new Date().getDay() + 6) % 7) + 1;
  const today = data.filter((x) => x.dayOfWeek === dow).sort((a, b) => Number(a.periodNumber) - Number(b.periodNumber));
  return (
    <Card title={`Today · ${DAYS[dow]}`} actions={<Link to="/academics/timetable/mine">Whole week</Link>}>
      {today.length === 0 ? <p className="muted">No periods today.</p> : <Table rows={today.map((x) => ({ period: x.periodNumber, startTime: x.startTime, endTime: x.endTime, subjectName: x.subjectName, className: x.className }))} />}
    </Card>
  );
}

function MyClasses() {
  const { data } = useLoad<Row[]>("GET ~/me/classes");
  if (!data) return null;
  return (
    <Card title="My classes" actions={<Link to="/attendance/attendance/register">Mark attendance</Link>}>
      <Table rows={data.map((c) => ({ name: `${c.name}-${c.section}`, isClassTeacher: c.isClassTeacher, subjects: ((c.subjects as Row[]) ?? []).map((x) => x.name) }))} />
    </Card>
  );
}

function Upcoming({ k, title, link }: { k: string; title: string; link: string }) {
  const { data } = useLoad<Row[]>(k);
  if (!data) return null;
  return <Card title={title} actions={<Link to={link}>See all</Link>}><Table rows={(data ?? []).slice(0, 5)} /></Card>;
}

export function Dashboard() {
  const s = useSession();
  const can = useCan();
  if (!s.schoolId) return <div className="note info">Choose a school in the top bar.</div>;
  return (
    <div>
      {can("GET ~/analytics/dashboard") && <SchoolStats />}
      {can("GET ~/alerts") && <Alerts />}
      {can("GET ~/complaints/summary") && <ComplaintSummary />}
      {s.user?.role === "PARENT" && <Children />}
      <div className="grid">
        {can("GET ~/me/timetable") && <TodayTimetable />}
        {can("GET ~/me/classes") && s.user?.role === "TEACHER" && <MyClasses />}
        {can("GET ~/me/meetings") && <Upcoming k="GET ~/me/meetings" title="Meetings" link="/communication/meetings/mine" />}
        {can("GET ~/me/activities") && <Upcoming k="GET ~/me/activities" title="Activities" link="/communication/activities/mine" />}
        {can("GET ~/announcements") && <Upcoming k="GET ~/announcements" title="Announcements" link="/communication/announcements/announcements" />}
      </div>
    </div>
  );
}
