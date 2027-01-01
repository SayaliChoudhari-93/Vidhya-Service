// Purpose-built screens for the school-wide views: the week timetable of a
// division (add, change and delete a period in place), the whole school's
// timetable for a day, the monthly attendance register, the exam date
// sheet and the trend charts. Every write still goes through the same
// ActionDialog (schema form, idempotency key, audit on the server).
import { useMemo, useState } from "react";
import { CalendarClock, CalendarDays, ClipboardCheck, Pencil, Plus, Trash2 } from "lucide-react";
import { op } from "../api/catalog";
import { ActionDialog, NeedIds } from "../components/OperationPanel";
import { Card, Empty, ErrorNote, Segmented, Skeleton } from "../components/ui";
import { useNames } from "../names";
import { usePage } from "../pageContext";
import { Trends } from "./Dashboard";
import { todayIST, useCan, useLoad } from "./hooks";

type Row = Record<string, unknown>;
const DAY_NAMES = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const WEEK = [1, 2, 3, 4, 5, 6]; // Monday..Saturday (0 = Sunday in the API)

/** A stable pastel per subject, so one subject has one colour all week. */
function useHue() {
  return useMemo(() => {
    const seen = new Map<string, number>();
    return (key: string) => { if (!seen.has(key)) seen.set(key, seen.size % 8); return `hue-${seen.get(key)}`; };
  }, []);
}

type Edit = { kind: "add"; day: number; period: number } | { kind: "edit" | "delete"; slot: Row } | null;

export function ClassTimetable() {
  const page = usePage();
  const can = useCan();
  const names = useNames();
  const tt = useLoad<Row[]>("GET ~/classes/{class_id}/timetable");
  const hue = useHue();
  const [edit, setEdit] = useState<Edit>(null);
  const rows = tt.data ?? [];
  const maxPeriod = Math.max(6, ...rows.map((r) => Number(r.periodNumber)));
  const periods = Array.from({ length: maxPeriod }, (_, i) => i + 1);
  const days = rows.some((r) => Number(r.dayOfWeek) === 0) ? [...WEEK, 0] : WEEK;
  const mayAdd = can("POST ~/timetable"), mayEdit = can("PUT ~/timetable/{slot_id}"), mayDelete = can("DELETE ~/timetable/{slot_id}");
  const subject = (r: Row) => String(r.subjectName ?? names.get(String(r.subjectId)) ?? "Subject");
  return (
    <div>
      <div className="record-bar">
        <NeedIds names={["class_id"]} />
        {mayAdd && page.values.class_id && <span className="caption">Click an empty cell to add a period; hover a period to change it.</span>}
      </div>
      {!page.values.class_id ? <Empty icon={CalendarClock}>Choose a division to see its week.</Empty> : (
        <Card title={`Week · ${page.picked.class_id?.label ?? ""}`} icon={CalendarClock}>
          <ErrorNote error={tt.error} />
          {tt.loading && !tt.data ? <Skeleton rows={6} /> : (
            <div className="week" style={{ gridTemplateColumns: `48px repeat(${days.length}, minmax(120px, 1fr))` }} role="table" aria-label="Week timetable">
              <div role="columnheader" />
              {days.map((d) => <div key={d} className="wh" role="columnheader">{DAY_NAMES[d].slice(0, 3)}</div>)}
              {periods.map((p) => [
                <div key={`p${p}`} className="pn" role="rowheader">P{p}</div>,
                ...days.map((d) => {
                  const slot = rows.find((r) => Number(r.periodNumber) === p && Number(r.dayOfWeek) === d);
                  if (!slot) return mayAdd
                    ? <button key={`${p}-${d}`} className="slot empty-slot" aria-label={`Add a period on ${DAY_NAMES[d]}, period ${p}`} onClick={() => setEdit({ kind: "add", day: d, period: p })}><Plus size={16} aria-hidden /></button>
                    : <div key={`${p}-${d}`} className="slot empty-slot" style={{ cursor: "default" }} aria-label="Free" />;
                  return (
                    <div key={`${p}-${d}`} className={`slot ${hue(String(slot.subjectId))}`} role="cell">
                      <b>{subject(slot)}</b>
                      <span className="t">{String(slot.startTime ?? "")}{slot.endTime ? `–${slot.endTime}` : ""}</span>
                      {slot.teacherName ? <div className="t">{String(slot.teacherName)}</div> : null}
                      {(mayEdit || mayDelete) && (
                        <div className="slot-actions">
                          {mayEdit && <button aria-label={`Change ${subject(slot)}, ${DAY_NAMES[d]} period ${p}`} onClick={() => setEdit({ kind: "edit", slot })}><Pencil size={14} aria-hidden /></button>}
                          {mayDelete && <button aria-label={`Delete ${subject(slot)}, ${DAY_NAMES[d]} period ${p}`} onClick={() => setEdit({ kind: "delete", slot })}><Trash2 size={14} aria-hidden /></button>}
                        </div>
                      )}
                    </div>
                  );
                }),
              ])}
            </div>
          )}
        </Card>
      )}
      {edit?.kind === "add" && <ActionDialog o={op("POST ~/timetable")} label="Add a period" subtitle={`${page.picked.class_id?.label ?? ""} · ${DAY_NAMES[edit.day]}, period ${edit.period}`}
        initial={{ classId: page.values.class_id, dayOfWeek: edit.day, periodNumber: edit.period }} onClose={() => setEdit(null)} />}
      {edit?.kind === "edit" && <ActionDialog o={op("PUT ~/timetable/{slot_id}")} label="Change this period" subtitle={`${subject(edit.slot)} · ${DAY_NAMES[Number(edit.slot.dayOfWeek)]}, period ${edit.slot.periodNumber}`}
        values={{ slot_id: String(edit.slot.id) }} initial={edit.slot} onClose={() => setEdit(null)} />}
      {edit?.kind === "delete" && <ActionDialog o={op("DELETE ~/timetable/{slot_id}")} label="Delete this period" subtitle={`${subject(edit.slot)} · ${DAY_NAMES[Number(edit.slot.dayOfWeek)]}, period ${edit.slot.periodNumber}`}
        values={{ slot_id: String(edit.slot.id) }} onClose={() => setEdit(null)} />}
    </div>
  );
}

/** Every division's periods for one day: divisions down, periods across. */
export function SchoolTimetable() {
  const today = new Date().getDay();
  const [day, setDay] = useState(String(today === 0 ? 1 : today));
  const tt = useLoad<Row[]>("GET ~/timetable", { dayOfWeek: day });
  const hue = useHue();
  const rows = tt.data ?? [];
  const classes = [...new Set(rows.map((r) => String(r.className)))].sort((a, b) => a.localeCompare(b, "en-IN", { numeric: true }));
  const periods = Array.from({ length: Math.max(6, ...rows.map((r) => Number(r.periodNumber))) }, (_, i) => i + 1);
  return (
    <div>
      <div className="toolbar"><Segmented label="Day" value={day} onChange={setDay} options={[...WEEK, 0].map((d) => [String(d), DAY_NAMES[d].slice(0, 3)] as [string, string])} /></div>
      <Card title={`${DAY_NAMES[Number(day)]} · whole school`} icon={CalendarDays}>
        <ErrorNote error={tt.error} />
        {tt.loading && !tt.data ? <Skeleton rows={5} /> : classes.length === 0 ? <Empty icon={CalendarDays}>No periods on {DAY_NAMES[Number(day)]}.</Empty> : (
          <div className="week" style={{ gridTemplateColumns: `72px repeat(${periods.length}, minmax(110px, 1fr))` }} role="table" aria-label="School timetable">
            <div role="columnheader" />
            {periods.map((p) => <div key={p} className="wh" role="columnheader">P{p}</div>)}
            {classes.map((c) => [
              <div key={c} className="pn" role="rowheader" style={{ color: "var(--ink)" }}>{c}</div>,
              ...periods.map((p) => {
                const s = rows.find((r) => String(r.className) === c && Number(r.periodNumber) === p);
                return s ? (
                  <div key={c + p} className={`slot ${hue(String(s.subjectId))}`} role="cell"><b>{String(s.subjectName)}</b>{s.teacherName ? <span className="t">{String(s.teacherName)}</span> : null}</div>
                ) : <div key={c + p} className="slot empty-slot" style={{ cursor: "default", minHeight: 52 }} role="cell" aria-label="Free" />;
              }),
            ])}
          </div>
        )}
      </Card>
    </div>
  );
}

const CODE: Record<string, string> = { PRESENT: "P", ABSENT: "A", LATE: "L", HALF_DAY: "H", LEAVE: "Lv" };

/** A division's month: one row per student, one cell per day. */
export function MonthlyRegister() {
  const page = usePage();
  const [month, setMonth] = useState(todayIST().slice(0, 7));
  const reg = useLoad<Row>("GET ~/classes/{class_id}/attendance-register", { month });
  const data = reg.data;
  const days = Number(data?.daysInMonth ?? 0);
  const marked = new Set(((data?.markedDays as number[]) ?? []).map(Number));
  const students = (data?.students as Row[]) ?? [];
  const weekday = (d: number) => new Date(`${month}-${String(d).padStart(2, "0")}T00:00:00`).getDay();
  return (
    <div>
      <div className="record-bar">
        <NeedIds names={["class_id"]} />
        <label className="field small"><span>Month</span><input type="month" value={month} onChange={(e) => e.target.value && setMonth(e.target.value)} /></label>
        <div className="legend" style={{ marginLeft: "auto" }}>
          {Object.entries(CODE).map(([k, v]) => <span key={k}><span className={`d ${v}`} style={{ display: "inline-grid", placeItems: "center", fontWeight: 700 }}>{v}</span>{k.replace("_", " ").toLowerCase()}</span>)}
        </div>
      </div>
      {!page.values.class_id ? <Empty icon={ClipboardCheck}>Choose a division to see its month.</Empty> : (
        <Card title={`${page.picked.class_id?.label ?? ""} · ${new Date(month + "-01T00:00:00").toLocaleDateString("en-IN", { month: "long", year: "numeric" })}`} icon={ClipboardCheck}
          actions={data ? <span className="caption">{marked.size} day{marked.size === 1 ? "" : "s"} marked</span> : undefined}>
          <ErrorNote error={reg.error} />
          {reg.loading && !data ? <Skeleton rows={6} /> : students.length === 0 ? <Empty>No students in this division.</Empty> : (
            <div style={{ overflowX: "auto" }}>
              <table className="reg-grid">
                <thead><tr>
                  <th scope="col" style={{ textAlign: "left" }}>Student</th>
                  {Array.from({ length: days }, (_, i) => i + 1).map((d) => <th key={d} scope="col" style={{ color: weekday(d) === 0 ? "var(--saffron)" : undefined }}>{d}</th>)}
                  <th scope="col">P</th><th scope="col">A</th><th scope="col" title="On approved leave">Lv</th><th scope="col">%</th>
                </tr></thead>
                <tbody>
                  {students.map((s) => {
                    const map = (s.days ?? {}) as Record<string, string>;
                    const attended = Number(s.present ?? 0) + Number(s.late ?? 0) + Number(s.halfDay ?? 0);
                    const total = attended + Number(s.absent ?? 0) + Number(s.leave ?? 0);
                    const pct = total ? Math.round((attended * 100) / total) : null;
                    return (
                      <tr key={String(s.studentId)}>
                        <td className="name">{s.rollNumber ? <span className="muted">{String(s.rollNumber)}. </span> : null}{String(s.name)}</td>
                        {Array.from({ length: days }, (_, i) => i + 1).map((d) => {
                          const st = map[String(d)];
                          return <td key={d}><span className={`d ${st ? CODE[st] ?? "" : marked.has(d) ? "" : "off"}`} title={st ? `${d}: ${st.replace("_", " ").toLowerCase()}` : undefined}>{st ? CODE[st] ?? "?" : marked.has(d) ? "·" : ""}</span></td>;
                        })}
                        <td className="tot">{String(s.present ?? 0)}</td>
                        <td className="tot" style={{ color: Number(s.absent) ? "var(--saffron)" : undefined }}>{String(s.absent ?? 0)}</td>
                        <td className="tot">{String(s.leave ?? 0)}</td>
                        <td className="tot" style={{ color: pct !== null && pct < 75 ? "var(--saffron)" : "var(--teal-dark)" }}>{pct === null ? "—" : `${pct}%`}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      )}
    </div>
  );
}

/** Every exam in a date range, grouped by day: the date sheet. */
export function ExamCalendar() {
  const today = todayIST();
  const [range, setRange] = useState<"upcoming" | "past" | "all">("upcoming");
  const plus = (days: number) => new Date(Date.now() + days * 86400_000).toISOString().slice(0, 10);
  const q = range === "upcoming" ? { from: today, to: plus(180), limit: 200 } : range === "past" ? { from: plus(-365), to: today, limit: 200 } : { limit: 200 };
  const ex = useLoad<Row[]>("GET ~/exams", q);
  const byDay = useMemo(() => {
    const m = new Map<string, Row[]>();
    for (const e of ex.data ?? []) { const d = String(e.examDate).slice(0, 10); m.set(d, [...(m.get(d) ?? []), e]); }
    const keys = [...m.keys()].sort();
    return (range === "past" ? keys.reverse() : keys).map((k) => [k, m.get(k)!] as const);
  }, [ex.data, range]);
  return (
    <div>
      <div className="toolbar"><Segmented label="Which exams" value={range} onChange={setRange} options={[["upcoming", "Upcoming"], ["past", "Past year"], ["all", "All"]]} /></div>
      <ErrorNote error={ex.error} />
      {ex.loading && !ex.data ? <Card><Skeleton rows={5} /></Card> : byDay.length === 0 ? <Card><Empty icon={CalendarDays}>No exams {range === "upcoming" ? "coming up" : "in this range"}.</Empty></Card> : (
        <div className="datesheet">
          {byDay.map(([d, list]) => {
            const dt = new Date(d + "T00:00:00");
            return (
              <div key={d} className="ds-day">
                <div className="ds-date"><div className="m">{dt.toLocaleDateString("en-IN", { month: "short" })}</div><div className="d">{dt.getDate()}</div><div className="w">{dt.toLocaleDateString("en-IN", { weekday: "short" })}</div></div>
                <div className="ds-items">
                  {list.map((e) => (
                    <div key={String(e.id)} className="ds-item">
                      <strong>{String(e.subjectName || e.name)}</strong>
                      <div className="caption">{String(e.name)} · {String(e.className)}</div>
                      <div className="split" style={{ marginTop: 6 }}>
                        <span className="tag">{String(e.examType ?? "").replace(/_/g, " ").toLowerCase()}</span>
                        <span className="tag">max {String(e.maxMarks)}</span>
                        {e.publishedAt ? <span className="chip good">published</span> : d < today ? <span className="chip warn">results pending</span> : null}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function TrendsView() {
  const [months, setMonths] = useState("6");
  return (
    <div>
      <div className="toolbar"><Segmented label="Months" value={months} onChange={setMonths} options={[["3", "3 months"], ["6", "6 months"], ["12", "12 months"]]} /></div>
      <Trends months={Number(months)} />
    </div>
  );
}
