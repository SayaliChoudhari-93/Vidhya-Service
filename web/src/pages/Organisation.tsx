// The school at a glance: the organisation chart (principal, vice
// principals, departments with their heads and teachers, accountants and
// staff), the insights charts (students, boys and girls by standard and
// division, attendance today and over 30 days, staff) and the head of
// department's screen (their teachers, attendance and leave).
//
// Colours: boys, girls and other use the first three categorical slots
// (validated all-pairs for colour-vision deficiency); attendance uses the
// status palette, always with its label; single-series bars stay in the
// app's teal. Every chart has a legend or direct labels and a table view.
import { useState, type ReactNode } from "react";
import { BookOpen, Briefcase, Building2, CalendarCheck, Check, Crown, GraduationCap, Network, PieChart, UserCog, Users, X } from "lucide-react";
import { op } from "../api/catalog";
import { api, fillPath } from "../api/client";
import { IdPicker } from "../components/IdPicker";
import { ActionDialog } from "../components/OperationPanel";
import { HBarChart, LineChart } from "../components/Charts";
import { Button, Card, Chip, Empty, ErrorNote, Modal, Note, Segmented, Skeleton, Stat, useToast } from "../components/ui";
import { usePage } from "../pageContext";
import { useCan, useLoad, todayIST } from "./hooks";

type Row = Record<string, unknown>;
type Lite = { userId: string; name: string };
type Person = Lite & { designation?: string; expertise?: string[]; headOf?: string[]; customRoles?: string[]; classTeacherOf?: string[] };
type Dept = { subjectId: string; subject: string; code?: string; hod?: Lite & { isHod?: boolean }; teachers: (Lite & { isHod?: boolean; employeeNumber?: string })[] };
type Counts = { total: number; boys: number; girls: number; other: number };

const GENDER = [
  { key: "boys", label: "Boys", color: "#257de0" },
  { key: "girls", label: "Girls", color: "#f47230" },
  { key: "other", label: "Other or not recorded", color: "#00b894" },
] as const;
const STATUS = [
  { key: "present", label: "Present", color: "#0aac23" },
  { key: "late", label: "Late", color: "#fbb315" },
  { key: "halfDay", label: "Half day", color: "#f18a59" },
  { key: "absent", label: "Absent", color: "#dc3c3d" },
  { key: "leave", label: "On leave", color: "#8a7fd6" },
  { key: "notMarked", label: "Not marked", color: "#c9ced6" },
] as const;

const pct = (v: number, of: number) => (of ? Math.round((100 * v) / of) : 0);
const initials = (name: string) => name.split(/\s+/).filter(Boolean).slice(0, 2).map((w) => w[0]?.toUpperCase()).join("");

// ------------------------------------------------------------- charts ---

type Slice = { label: string; value: number; color: string };

/** A donut with its total in the middle and a legend that names every
 * slice with its count and share, so nothing depends on colour or hover. */
export function Donut({ slices, title, center, sub }: { slices: Slice[]; title: string; center: ReactNode; sub: string }) {
  const total = slices.reduce((a, s) => a + s.value, 0);
  const R = 62, r = 42, C = 80;
  let angle = -Math.PI / 2;
  const shown = slices.filter((s) => s.value > 0);
  const arcs = shown.map((s) => {
    const a = (s.value / Math.max(1, total)) * Math.PI * 2;
    const a0 = angle, a1 = angle + a;
    angle = a1;
    if (shown.length === 1) return { s, d: "" };
    const large = a > Math.PI ? 1 : 0;
    const p = (rad: number, rr: number) => `${C + rr * Math.cos(rad)} ${C + rr * Math.sin(rad)}`;
    return { s, d: `M ${p(a0, R)} A ${R} ${R} 0 ${large} 1 ${p(a1, R)} L ${p(a1, r)} A ${r} ${r} 0 ${large} 0 ${p(a0, r)} Z` };
  });
  const summary = slices.map((s) => `${s.label}: ${s.value} (${pct(s.value, total)}%)`).join("; ");
  return (
    <div className="donut">
      <svg viewBox="0 0 160 160" role="img" aria-label={`${title}. ${summary}`}>
        {total === 0 && <circle cx={C} cy={C} r={(R + r) / 2} fill="none" stroke="#e7eaee" strokeWidth={R - r} />}
        {shown.length === 1 && <circle cx={C} cy={C} r={(R + r) / 2} fill="none" stroke={shown[0].color} strokeWidth={R - r}><title>{`${shown[0].label}: ${shown[0].value}`}</title></circle>}
        {arcs.filter((a) => a.d).map(({ s, d }) => (
          <path key={s.label} d={d} fill={s.color} stroke="var(--surface, #fff)" strokeWidth={2}><title>{`${s.label}: ${s.value} (${pct(s.value, total)}%)`}</title></path>
        ))}
        <text x={C} y={C - 2} textAnchor="middle" className="donut-num">{center}</text>
        <text x={C} y={C + 16} textAnchor="middle" className="donut-sub">{sub}</text>
      </svg>
      <ul className="legend">
        {slices.map((s) => (
          <li key={s.label}><span className="sw" style={{ background: s.color }} aria-hidden /><span>{s.label}</span><b>{s.value.toLocaleString("en-IN")}</b><span className="muted">{pct(s.value, total)}%</span></li>
        ))}
      </ul>
    </div>
  );
}

/** Columns grouped by label (one column per series), one y-axis, values
 * printed on the tallest column of each group only. */
export function GroupedColumns({ groups, series, title }: { groups: { label: string; values: number[] }[]; series: readonly { label: string; color: string }[]; title: string }) {
  // A fixed drawing width keeps text at its normal size; groups share it
  // evenly (bars capped at 26 wide), and a long list scrolls sideways.
  const H = 230, pad = { t: 24, b: 30, l: 8, r: 8 };
  const W = Math.max(860, 64 * groups.length);
  const gw = (W - pad.l - pad.r) / Math.max(1, groups.length);
  const bw = Math.min(26, (gw * 0.7) / series.length);
  const max = Math.max(1, ...groups.flatMap((g) => g.values));
  const summary = groups.map((g) => `${g.label}: ${g.values.map((v, i) => `${series[i].label} ${v}`).join(", ")}`).join("; ");
  return (
    <div>
      <ul className="legend inline">{series.map((s) => <li key={s.label}><span className="sw" style={{ background: s.color }} aria-hidden />{s.label}</li>)}</ul>
      <div className="chart-scroll">
        <svg className="chart" viewBox={`0 0 ${W} ${H}`} style={{ minWidth: W > 860 ? W * 0.9 : undefined }} role="img" aria-label={`${title}. ${summary}`}>
          <line className="axis" x1={pad.l} x2={W - pad.r} y1={H - pad.b} y2={H - pad.b} />
          {groups.map((g, gi) => {
            const cx = pad.l + gi * gw + gw / 2;
            const x0 = cx - (bw * series.length + 2 * (series.length - 1)) / 2;
            return (
              <g key={g.label}>
                {g.values.map((v, i) => {
                  const h = ((H - pad.t - pad.b) * v) / max;
                  const x = x0 + i * (bw + 2), y = H - pad.b - h;
                  return (
                    <g key={i}>
                      <rect x={x} y={y} width={bw} height={Math.max(h, v ? 2 : 0)} rx={4} fill={series[i].color}><title>{`${g.label} · ${series[i].label}: ${v}`}</title></rect>
                      {v > 0 && <text className="val" x={x + bw / 2} y={y - 6} textAnchor="middle">{v}</text>}
                    </g>
                  );
                })}
                <text x={cx} y={H - 10} textAnchor="middle">{g.label}</text>
              </g>
            );
          })}
        </svg>
      </div>
    </div>
  );
}

function TableView({ head, rows }: { head: string[]; rows: (string | number)[][] }) {
  return (
    <details className="table-view">
      <summary>Show as a table</summary>
      <div className="table-wrap"><table><thead><tr>{head.map((h) => <th key={h}>{h}</th>)}</tr></thead>
        <tbody>{rows.map((r, i) => <tr key={i}>{r.map((c, j) => <td key={j} className={typeof c === "number" ? "num" : undefined}>{typeof c === "number" ? c.toLocaleString("en-IN") : c}</td>)}</tr>)}</tbody></table></div>
    </details>
  );
}

// ----------------------------------------------------------- insights ---

type Insights = {
  academicYear?: string; date: string; students: Counts;
  byStandard: (Counts & { label: string })[]; byDivision: (Counts & { label: string })[];
  staff: Record<string, number>;
  attendanceToday: Record<string, number>; teacherAttendanceToday: Record<string, number>;
  attendanceTrend: DayRate[];
  attendanceByDivision: DivRate[];
  attendanceByStandard?: StdRate[];
  schoolDays?: number;
};
type DayRate = { date: string; marked: number; present: number; rate: number; note?: string };
type DivRate = { label: string; classId: string; standard?: string; marked: number; present?: number; rate: number };
type StdRate = { label: string; divisions: number; marked: number; present: number; rate: number };

const WEEKDAY = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTH = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
/** "2026-12-21" -> "Mon 21 Dec" (the date is a calendar day: no time zone). */
export function dayLabel(iso: string): string {
  const [y, m, d] = iso.split("-").map(Number);
  return `${WEEKDAY[new Date(Date.UTC(y, m - 1, d)).getUTCDay()]} ${d} ${MONTH[m - 1]}`;
}

/** The last 30 days: every day is in the table, so it matches the title;
 *  days without marks say why (Sunday, a holiday, not marked). */
export function AttendanceTrendCard({ days, schoolDays }: { days: DayRate[]; schoolDays?: number }) {
  const marked = schoolDays ?? days.filter((d) => d.marked > 0).length;
  return (
    <Card title="Attendance, last 30 days" icon={CalendarCheck}>
      {marked === 0 ? <Empty>No attendance marked in the last 30 days.</Empty> : (
        <>
          <p className="caption" style={{ marginTop: 0 }}>{marked} school {marked === 1 ? "day" : "days"} marked out of the last {days.length}. Sundays, holidays and unmarked days have no dot.</p>
          <LineChart title="Attendance, last 30 days" max={100} format={(v) => `${v}%`} joinGaps
            points={days.map((d) => ({ label: d.date.slice(8, 10) + "/" + d.date.slice(5, 7), value: d.marked ? Math.round(d.rate) : null }))} />
          <TableView head={["Date", "Marked", "Present", "Present %"]}
            rows={days.map((d) => d.marked ? [dayLabel(d.date), d.marked, d.present, Math.round(d.rate)] : [dayLabel(d.date), d.note ?? "Not marked", "", ""])} />
        </>
      )}
    </Card>
  );
}

/** Attendance by standard, Nursery to 12, as horizontal bars; a drop-down
 *  picks one division to see it next to the other divisions of its
 *  standard. */
export function AttendanceByStandardCard({ standards, divisions }: { standards: StdRate[]; divisions: DivRate[] }) {
  // One bar per standard (Nursery to 12) keeps the chart readable; the two
  // drop-downs below open one standard and then one of its divisions.
  const [std, setStd] = useState("");
  const [div, setDiv] = useState("");
  const inStd = divisions.filter((d) => d.standard === std);
  const stdRow = standards.find((s) => s.label === std);
  const chosen = inStd.find((d) => d.classId === div);
  const rateOf = (r: { rate: number; marked: number }) => (r.marked ? Math.round(r.rate) : null);
  const rank = chosen ? [...inStd].filter((d) => d.marked).sort((x, y) => y.rate - x.rate).findIndex((d) => d.classId === chosen.classId) + 1 : 0;
  return (
    <Card title="Attendance by standard, 30 days" icon={Building2}>
      {standards.length === 0 ? <Empty>No attendance marked yet.</Empty> : (
        <>
          <HBarChart title="Attendance by standard" max={100} format={(v) => `${v}%`} highlight={std || undefined}
            points={standards.map((s) => ({ label: s.label, value: rateOf(s) }))} />
          <TableView head={["Standard", "Divisions", "Marks", "Present", "Present %"]} rows={standards.map((s) => [s.label, s.divisions, s.marked, s.present, Math.round(s.rate)])} />
          <div className="att-pick">
            <h3>See one standard or division</h3>
            <div className="filters">
              <label className="field small"><span>Standard</span>
                <select aria-label="Standard" value={std} onChange={(e) => { setStd(e.target.value); setDiv(""); }}>
                  <option value="">Choose a standard</option>
                  {standards.map((s) => <option key={s.label} value={s.label}>{s.label}</option>)}
                </select>
              </label>
              <label className="field small"><span>Division</span>
                <select aria-label="Division" value={div} disabled={!std} onChange={(e) => setDiv(e.target.value)}>
                  <option value="">{std ? `All divisions of ${std}` : "Choose a standard first"}</option>
                  {inStd.map((d) => <option key={d.classId} value={d.classId}>{d.label}</option>)}
                </select>
              </label>
            </div>
            {stdRow && !chosen && (
              <>
                <div className="stats compact">
                  <Stat label={`${std}, present`} value={stdRow.marked ? `${Math.round(stdRow.rate)}%` : "—"} icon={CalendarCheck}
                    tone={stdRow.marked && stdRow.rate < 75 ? "bad" : "good"}>{stdRow.present.toLocaleString("en-IN")} of {stdRow.marked.toLocaleString("en-IN")} marks</Stat>
                  <Stat label="Divisions" value={String(inStd.length)} icon={Building2} tone="info">{inStd.map((d) => d.label).join(" · ")}</Stat>
                </div>
                <HBarChart title={`Attendance in ${std}`} max={100} format={(v) => `${v}%`} points={inStd.map((d) => ({ label: d.label, value: rateOf(d) }))} />
              </>
            )}
            {chosen && (
              <>
                <div className="stats compact">
                  <Stat label={`${chosen.label}, present`} value={chosen.marked ? `${Math.round(chosen.rate)}%` : "—"} icon={CalendarCheck}
                    tone={chosen.marked && chosen.rate < 75 ? "bad" : "good"}>{(chosen.present ?? 0).toLocaleString("en-IN")} of {chosen.marked.toLocaleString("en-IN")} marks</Stat>
                  <Stat label={`${std} overall`} value={stdRow?.marked ? `${Math.round(stdRow.rate)}%` : "—"} icon={Building2} tone="info">
                    {rank ? `${chosen.label} is ${rank === 1 ? "the best" : `number ${rank}`} of ${inStd.length} divisions` : "No marks yet"}</Stat>
                </div>
                <HBarChart title={`Attendance in ${std}`} max={100} format={(v) => `${v}%`} highlight={chosen.label}
                  points={inStd.map((d) => ({ label: d.label, value: rateOf(d) }))} />
              </>
            )}
            {!std && <p className="muted">Pick a standard to see its divisions, then a division to see that class on its own.</p>}
          </div>
        </>
      )}
    </Card>
  );
}

export function InsightsView() {
  const { data, error, loading } = useLoad<Insights>("GET ~/analytics/insights");
  const [by, setBy] = useState<"standard" | "division">("standard");
  if (error) return <ErrorNote error={error} />;
  if (loading && !data) return <Card><Skeleton rows={8} /></Card>;
  if (!data) return <Empty icon={PieChart}>No numbers yet.</Empty>;
  const st = data.students, staff = data.staff ?? {};
  const groups = (by === "standard" ? data.byStandard : data.byDivision) ?? [];
  const at = data.attendanceToday ?? {}, tat = data.teacherAttendanceToday ?? {};
  const statusSlices = (c: Record<string, number>, keys: readonly string[]) => STATUS.filter((s) => keys.includes(s.key)).map((s) => ({ label: s.label, value: c[s.key] ?? 0, color: s.color }));
  const markedToday = (at.present ?? 0) + (at.late ?? 0) + (at.halfDay ?? 0) + (at.absent ?? 0) + (at.leave ?? 0);
  const presentToday = (at.present ?? 0) + (at.late ?? 0);
  const staffTotal = (staff.teachers ?? 0) + (staff.principals ?? 0) + (staff.accountants ?? 0) + (staff.staff ?? 0);
  return (
    <div>
      <div className="stats">
        <Stat label="Students" value={st.total.toLocaleString("en-IN")} icon={GraduationCap}>{st.boys} boys · {st.girls} girls{st.other ? ` · ${st.other} other` : ""}</Stat>
        <Stat label="Present today" value={markedToday ? `${pct(presentToday, markedToday)}%` : "—"} icon={CalendarCheck} tone={markedToday && pct(presentToday, markedToday) < 75 ? "bad" : "good"}>{presentToday} of {markedToday} marked · {at.absent ?? 0} absent · {at.leave ?? 0} on leave{at.notMarked ? ` · ${at.notMarked} not marked` : ""}</Stat>
        <Stat label="Teachers" value={String(staff.teachers ?? 0)} icon={BookOpen} tone="info">{staff.vicePrincipals ?? 0} vice principal{staff.vicePrincipals === 1 ? "" : "s"} · {staff.hods ?? 0} HOD{staff.hods === 1 ? "" : "s"}</Stat>
        <Stat label="All staff" value={String(staffTotal)} icon={Users} tone="violet">{staff.divisions ?? 0} divisions</Stat>
      </div>

      <div className="grid charts-grid">
        <Card title="Boys and girls" icon={PieChart}>
          <Donut title="Boys and girls" center={st.total.toLocaleString("en-IN")} sub="students" slices={GENDER.map((g) => ({ label: g.label, value: st[g.key], color: g.color }))} />
        </Card>
        <Card title="Student attendance today" icon={CalendarCheck}>
          <Donut title="Student attendance today" center={markedToday ? `${pct(presentToday, markedToday)}%` : "—"} sub="present" slices={statusSlices(at, ["present", "late", "halfDay", "leave", "absent", "notMarked"])} />
        </Card>
        <Card title="Teachers today" icon={UserCog}>
          <Donut title="Teacher attendance today" center={String((tat.present ?? 0) + (tat.late ?? 0))} sub="in school" slices={statusSlices(tat, ["present", "late", "halfDay", "leave", "absent", "notMarked"])} />
        </Card>
      </div>

      <Card title={by === "standard" ? "Students by standard" : "Students by division"} icon={Building2}
        actions={<Segmented label="Group by" value={by} onChange={setBy} options={[["standard", "Standard"], ["division", "Division"]]} />}>
        {groups.length === 0 ? <Empty>No divisions this year yet.</Empty> : (
          <>
            <GroupedColumns title="Students by group" series={GENDER} groups={groups.map((g) => ({ label: g.label, values: [g.boys, g.girls, g.other] }))} />
            <TableView head={[by === "standard" ? "Standard" : "Division", "Boys", "Girls", "Other", "Total"]} rows={groups.map((g) => [g.label, g.boys, g.girls, g.other, g.total])} />
          </>
        )}
      </Card>

      <div className="grid" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(380px, 1fr))", marginTop: 16 }}>
        <AttendanceTrendCard days={data.attendanceTrend ?? []} schoolDays={data.schoolDays} />
        <AttendanceByStandardCard standards={data.attendanceByStandard ?? []} divisions={data.attendanceByDivision ?? []} />
      </div>
      <p className="caption" style={{ marginTop: 12 }}>Numbers only: no chart names a child. {data.academicYear ? `Academic year ${data.academicYear}. ` : ""}As of {data.date}.</p>
    </div>
  );
}

// ---------------------------------------------------------- org chart ---

function Node({ p, tone, sub, small }: { p: Lite; tone?: "lead" | "vp" | "hod" | "staff" | "acc"; sub?: ReactNode; small?: boolean }) {
  return (
    <div className={`org-node ${tone ?? ""} ${small ? "small" : ""}`} title={p.name}>
      <span className="avatar sm" aria-hidden>{initials(p.name)}</span>
      <div><b>{p.name}</b>{sub && <div className="caption">{sub}</div>}</div>
    </div>
  );
}

function Branch({ title, icon: Icon, count, children, tone }: { title: string; icon: typeof Users; count: number; children: ReactNode; tone?: string }) {
  return (
    <div className={`org-branch ${tone ?? ""}`}>
      <div className="org-branch-head"><Icon size={16} aria-hidden /><b>{title}</b><span className="count">{count}</span></div>
      <div className="org-branch-body">{count === 0 ? <span className="muted">None yet</span> : children}</div>
    </div>
  );
}

type Chart = {
  school: string; academicYear?: string; principals: Person[]; vicePrincipals: Person[]; teachers?: Person[]; departments?: Dept[];
  accountants: Person[]; staff: Person[]; totals: Record<string, number>;
  divisions?: { classId: string; name: string; classTeacher?: Lite; subjects: { subject: string; teacher?: Lite }[]; students: Counts }[];
};

export function OrgChartView() {
  const { data, error, loading } = useLoad<Chart>("GET ~/org-chart");
  const [view, setView] = useState<"tree" | "divisions">("tree");
  if (error) return <ErrorNote error={error} />;
  if (loading && !data) return <Card><Skeleton rows={8} /></Card>;
  if (!data) return <Empty icon={Network}>Nothing to show yet.</Empty>;
  const t = data.totals ?? {};
  const depts = data.departments ?? [];
  const unplaced = (data.teachers ?? []).filter((x) => !(x.expertise?.length));
  return (
    <div>
      <div className="stats">
        <Stat label="Teachers" value={String(t.teachers ?? 0)} icon={BookOpen}>{t.hods ?? 0} heads of department</Stat>
        <Stat label="Vice principals" value={String(t.vicePrincipals ?? 0)} icon={Crown} tone="violet" />
        <Stat label="Accountants and staff" value={String((t.accountants ?? 0) + (t.staff ?? 0))} icon={Briefcase} tone="info" />
        <Stat label="Students" value={String(t.students ?? 0)} icon={GraduationCap}>{t.divisions ?? 0} divisions</Stat>
      </div>
      <Card title={`${data.school}${data.academicYear ? ` · ${data.academicYear}` : ""}`} icon={Network}
        actions={data.divisions ? <Segmented label="View" value={view} onChange={setView} options={[["tree", "Organisation"], ["divisions", "Class-wise"]]} /> : undefined}>
        {view === "tree" ? (
          <div className="org" role="tree" aria-label="Organisation chart">
            <div className="org-level">{data.principals.length ? data.principals.map((p) => <Node key={p.userId} p={p} tone="lead" sub="Principal" />) : <span className="muted">No principal set</span>}</div>
            {data.vicePrincipals.length > 0 && <><div className="org-link" aria-hidden /><div className="org-level">{data.vicePrincipals.map((p) => <Node key={p.userId} p={p} tone="vp" sub="Vice principal" />)}</div></>}
            <div className="org-link" aria-hidden />
            <div className="org-branches">
              {data.teachers && (
                <Branch title="Teachers by department" icon={BookOpen} count={data.teachers.length} tone="wide">
                  <div className="org-depts">
                    {depts.map((d) => (
                      <div key={d.subjectId} className="org-dept">
                        <div className="org-dept-head">{d.subject}</div>
                        {d.hod ? <Node p={d.hod} tone="hod" sub={`HOD ${d.subject}`} small /> : <div className="org-vacant">No head yet</div>}
                        <div className="org-dept-list">
                          {d.teachers.length === 0 && !d.hod ? <span className="muted">No expert teacher</span> : d.teachers.map((x) => <Node key={x.userId} p={x} small />)}
                        </div>
                      </div>
                    ))}
                    {unplaced.length > 0 && (
                      <div className="org-dept"><div className="org-dept-head">No subject set</div>
                        <div className="org-dept-list">{unplaced.map((x) => <Node key={x.userId} p={x} small sub="Set expertise" />)}</div></div>
                    )}
                  </div>
                </Branch>
              )}
              <Branch title="Accountants" icon={Briefcase} count={data.accountants.length} tone="acc">
                {data.accountants.map((p) => <Node key={p.userId} p={p} tone="acc" small />)}
              </Branch>
              <Branch title="Staff" icon={UserCog} count={data.staff.length} tone="staff">
                {data.staff.map((p) => <Node key={p.userId} p={p} tone="staff" small sub={p.customRoles?.join(", ") || "No role in force"} />)}
              </Branch>
            </div>
          </div>
        ) : (
          <div className="org-classes">
            {(data.divisions ?? []).map((d) => (
              <div key={d.classId} className="org-class">
                <div className="split"><b>{d.name}</b><span className="caption">{d.students.total} students · {d.students.boys} B / {d.students.girls} G</span></div>
                <div className="caption" style={{ margin: "4px 0 8px" }}>Class teacher: {d.classTeacher?.name ?? "not set"}</div>
                <div className="tags">{d.subjects.map((s) => <span key={s.subject} className="tag" title={s.teacher?.name ?? "No teacher"}>{s.subject}: {s.teacher?.name ?? "—"}</span>)}</div>
              </div>
            ))}
            {(data.divisions ?? []).length === 0 && <Empty>No divisions this year yet.</Empty>}
          </div>
        )}
      </Card>
      {data.teachers && data.teachers.length > 0 && (
        <TableView head={["Name", "Designation", "Subjects (expertise)", "Class teacher of"]} rows={data.teachers.map((x) => [x.name, x.designation ?? "", (x.expertise ?? []).join(", "), (x.classTeacherOf ?? []).join(", ")])} />
      )}
    </div>
  );
}

// -------------------------------------------------------- departments ---

export function DepartmentsView() {
  const can = useCan();
  const { data, error, loading, reload } = useLoad<Dept[]>("GET ~/departments");
  const [open, setOpen] = useState<string | null>(null);
  const [appoint, setAppoint] = useState<Dept | null>(null);
  if (error) return <ErrorNote error={error} />;
  if (loading && !data) return <Card><Skeleton rows={6} /></Card>;
  const deps = data ?? [];
  if (deps.length === 0) return <Empty icon={BookOpen}>{can("PUT ~/subjects/{subject_id}/hod") ? "Add subjects first; then appoint a head for each." : "You are not the head of a department."}</Empty>;
  const current = deps.find((d) => d.subjectId === open) ?? (deps.length === 1 ? deps[0] : null);
  return (
    <div>
      <div className="dept-grid">
        {deps.map((d) => (
          <button key={d.subjectId} className={`dept-card ${current?.subjectId === d.subjectId ? "active" : ""}`} onClick={() => setOpen(d.subjectId)} aria-pressed={current?.subjectId === d.subjectId}>
            <div className="split"><b>{d.subject}</b><span className="count">{d.teachers.length} teacher{d.teachers.length === 1 ? "" : "s"}</span></div>
            <div className="caption">{d.hod ? <>Head: <b>{d.hod.name}</b></> : <>No head · <span className="muted">the principal handles it</span></>}</div>
          </button>
        ))}
      </div>
      {current && (
        <Card title={`${current.subject} department`} icon={BookOpen}
          actions={can("PUT ~/subjects/{subject_id}/hod") ? <button className="btn sm" onClick={() => setAppoint(current)}><Crown size={14} aria-hidden /> {current.hod ? "Change head" : "Appoint head"}</button> : undefined}>
          {!current.hod && <div style={{ marginBottom: 12 }}><Note>{current.subject} has no head of department. The principal marks these teachers' attendance and approves their leave. Appointing a head is optional.</Note></div>}
          <Department d={current} />
        </Card>
      )}
      {appoint && <HeadDialog d={appoint} onClose={() => setAppoint(null)} onDone={reload} />}
    </div>
  );
}

// Appoint, change or remove a department's head. The picker lists only the
// subject's experts; the server checks it again.
function HeadDialog({ d, onClose, onDone }: { d: Dept; onClose: () => void; onDone: () => void }) {
  const page = usePage();
  const toast = useToast();
  const [teacher, setTeacher] = useState(d.hod?.userId ?? "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const save = async (teacherId: string) => {
    setBusy(true); setErr(null);
    try {
      await api("PUT", fillPath(op("PUT ~/subjects/{subject_id}/hod").path, { ...page.values, subject_id: d.subjectId }), { body: { teacherId } });
      toast(teacherId ? "Head appointed." : "Head removed. The principal handles this department.");
      onDone(); onClose();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  return (
    <Modal title={`Head of ${d.subject}`} subtitle="Optional. Without a head, the principal marks attendance and approves leave." onClose={onClose} side>
      <div className="form">
        <IdPicker param="teacher_id" label="Teacher (experts in this subject)" value={teacher} query={{ subjectId: d.subjectId }} onChange={(id) => setTeacher(id)} />
      </div>
      <ErrorNote error={err} />
      <div className="form-actions" style={{ justifyContent: "space-between" }}>
        {d.hod ? <Button kind="danger" disabled={busy} onClick={() => save("")}>Remove head</Button> : <span />}
        <span className="split">
          <Button kind="ghost" onClick={onClose}>Cancel</Button>
          <Button kind="primary" disabled={busy || !teacher || teacher === d.hod?.userId} onClick={() => save(teacher)}>{busy ? "Saving…" : "Save"}</Button>
        </span>
      </div>
    </Modal>
  );
}

function Department({ d }: { d: Dept }) {
  const [tab, setTab] = useState<"teachers" | "attendance" | "leave">("teachers");
  return (
    <div>
      <Segmented label="Department view" value={tab} onChange={setTab} options={[["teachers", "Teachers"], ["attendance", "Attendance"], ["leave", "Leave"]]} />
      <div style={{ marginTop: 14 }}>
        {tab === "teachers" && (
          d.teachers.length === 0 ? <Empty>No teacher is an expert in {d.subject} yet. Set it on the teacher's subjects.</Empty> : (
            <div className="org-dept-list wide">{d.teachers.map((x) => <Node key={x.userId} p={x} tone={x.isHod ? "hod" : undefined} sub={x.isHod ? `HOD ${d.subject}` : x.employeeNumber} />)}</div>
          )
        )}
        {tab === "attendance" && <DeptAttendance d={d} />}
        {tab === "leave" && <DeptLeave d={d} />}
      </div>
    </div>
  );
}

function DeptAttendance({ d }: { d: Dept }) {
  const can = useCan();
  const day = todayIST();
  const { data, error, reload } = useLoad<Row[]>("GET ~/departments/{subject_id}/teacher-attendance", { from: day, to: day }, { subject_id: d.subjectId });
  const [mark, setMark] = useState<{ teacher: Lite; status?: string } | null>(null);
  const byTeacher = new Map((data ?? []).map((r) => [String(r.teacherUserId), String(r.status)]));
  const mayMark = can("POST ~/departments/{subject_id}/teacher-attendance");
  return (
    <div>
      <ErrorNote error={error} />
      <p className="caption">Today, {day}. Your own attendance is marked by the principal.</p>
      <div className="table-wrap"><table>
        <thead><tr><th>Teacher</th><th>Today</th>{mayMark && <th />}</tr></thead>
        <tbody>
          {d.teachers.map((x) => (
            <tr key={x.userId}>
              <td>{x.name}{x.isHod && <span className="tag">HOD</span>}</td>
              <td>{byTeacher.has(x.userId) ? <Chip value={byTeacher.get(x.userId)!} /> : <span className="muted">Not marked</span>}</td>
              {mayMark && <td><div className="act-row">{x.isHod ? <span className="caption">Marked by the principal</span> : ["PRESENT", "LATE", "ABSENT", "LEAVE"].map((st) => (
                <button key={st} className="btn sm" onClick={() => setMark({ teacher: x, status: st })}>{st[0] + st.slice(1).toLowerCase()}</button>
              ))}</div></td>}
            </tr>
          ))}
        </tbody>
      </table></div>
      {mark && (
        <ActionDialog o={op("POST ~/departments/{subject_id}/teacher-attendance")} label={`Mark ${mark.teacher.name}`} values={{ subject_id: d.subjectId }}
          initial={{ teacherUserId: mark.teacher.userId, date: day, status: mark.status }} onClose={() => setMark(null)} onDone={reload} />
      )}
    </div>
  );
}

function DeptLeave({ d }: { d: Dept }) {
  const can = useCan();
  const [status, setStatus] = useState<"PENDING" | "APPROVED" | "REJECTED">("PENDING");
  const { data, error, reload } = useLoad<Row[]>("GET ~/departments/{subject_id}/leave-requests", { status }, { subject_id: d.subjectId });
  const [review, setReview] = useState<{ leave: Row; status: string } | null>(null);
  const mayReview = can("POST ~/departments/{subject_id}/leave-requests/{leave_id}/review");
  const hodId = d.hod?.userId;
  const rows = data ?? [];
  return (
    <div>
      <Segmented label="Leave status" value={status} onChange={setStatus} options={[["PENDING", "Waiting"], ["APPROVED", "Approved"], ["REJECTED", "Rejected"]]} />
      <ErrorNote error={error} />
      {rows.length === 0 ? <Empty>No {status.toLowerCase()} leave in {d.subject}.</Empty> : (
        <div className="table-wrap" style={{ marginTop: 12 }}><table>
          <thead><tr><th>Teacher</th><th>From</th><th>To</th><th>Reason</th><th>Status</th>{mayReview && status === "PENDING" && <th />}</tr></thead>
          <tbody>{rows.map((r) => (
            <tr key={String(r.id)}>
              <td>{String(r.userName ?? r.name ?? "")}</td><td>{String(r.fromDate).slice(0, 10)}</td><td>{String(r.toDate).slice(0, 10)}</td>
              <td>{String(r.reason ?? "")}</td><td><Chip value={String(r.status)} /></td>
              {mayReview && status === "PENDING" && <td><div className="act-row">{r.userId === hodId ? <span className="caption">Goes to the principal</span> : <>
                <button className="btn sm primary" onClick={() => setReview({ leave: r, status: "APPROVED" })}><Check size={14} aria-hidden /> Approve</button>
                <button className="btn sm" onClick={() => setReview({ leave: r, status: "REJECTED" })}><X size={14} aria-hidden /> Reject</button></>}</div></td>}
            </tr>
          ))}</tbody>
        </table></div>
      )}
      {review && (
        <ActionDialog o={op("POST ~/departments/{subject_id}/leave-requests/{leave_id}/review")} label={review.status === "APPROVED" ? "Approve leave" : "Reject leave"}
          values={{ subject_id: d.subjectId, leave_id: String(review.leave.id) }} initial={{ status: review.status }} onClose={() => setReview(null)} onDone={reload} />
      )}
    </div>
  );
}
