// Attendance register (design: "Teacher attendance on a phone"): one tap
// per child, everyone starts as present, one save for the class.
import { useEffect, useMemo, useState } from "react";
import { api, fillPath, newIdempotencyKey } from "../api/client";
import { expand } from "../api/catalog";
import { NeedIds } from "../components/OperationPanel";
import { Button, Card, ErrorNote, Spinner } from "../components/ui";
import { usePage } from "../pageContext";
import { todayIST, useLoad } from "./hooks";

type Row = Record<string, unknown>;
// LEAVE: leave the class teacher approved. Approving it fills those days in
// already; an Absent saved for a child on approved leave is kept as Leave.
const STATUSES = ["PRESENT", "ABSENT", "LATE", "HALF_DAY", "LEAVE"] as const;
const WORD: Record<string, string> = { PRESENT: "Present", ABSENT: "Absent", LATE: "Late", HALF_DAY: "Half day", LEAVE: "Leave" };

export function Register() {
  const page = usePage();
  const classId = page.values.class_id;
  const [date, setDate] = useState(todayIST());
  const students = useLoad<Row[]>("GET ~/students", { classId, limit: 200 }, {});
  const existing = useLoad<Row[]>("GET ~/classes/{class_id}/attendance", { date });
  const [marks, setMarks] = useState<Record<string, string>>({});
  const [remarks, setRemarks] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [saved, setSaved] = useState<string | null>(null);

  const list = useMemo(() => (students.data ?? []).filter((x) => x.classId === classId && x.isActive !== false)
    .sort((a, b) => String(a.rollNumber ?? "").localeCompare(String(b.rollNumber ?? ""), undefined, { numeric: true })), [students.data, classId]);

  useEffect(() => {
    const m: Record<string, string> = {};
    for (const s of list) m[String(s.userId)] = "PRESENT";
    for (const a of existing.data ?? []) if (!a.subjectId) m[String(a.studentId)] = String(a.status);
    setMarks(m);
  }, [list, existing.data]);
  useEffect(() => setSaved(null), [classId, date]);

  const counts = STATUSES.map((st) => [st, Object.values(marks).filter((v) => v === st).length] as const);
  const already = (existing.data ?? []).length > 0;

  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      await api("POST", fillPath(expand("~/attendance/bulk"), page.values), {
        body: { classId, date, entries: list.map((s) => ({ studentId: s.userId, status: marks[String(s.userId)], remarks: remarks[String(s.userId)] || undefined })) },
        idempotencyKey: newIdempotencyKey(),
      });
      setSaved(`Saved for ${list.length} students. Parents of absent children are told today (not for children on approved leave).`);
      page.bump();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };

  return (
    <div>
      <div className="record-bar">
        <NeedIds names={["class_id"]} />
        <label className="field small"><span>Date</span><input type="date" value={date} max={todayIST()} onChange={(e) => setDate(e.target.value)} /></label>
      </div>
      {!classId ? <p className="muted">Choose a division to open its register.</p> : students.loading ? <Spinner /> : (
        <Card title={`Register · ${page.picked.class_id?.label ?? ""} · ${date}`} actions={
          <><span className="caption">{already ? "Already marked; saving updates it." : "Not marked yet."}</span>
            <Button onClick={() => setMarks(Object.fromEntries(list.map((s) => [String(s.userId), "PRESENT"])))}>Everyone present</Button></>}>
          <ErrorNote error={students.error || existing.error} />
          {list.length === 0 && <p className="muted">No students in this division.</p>}
          {list.map((s) => {
            const id = String(s.userId);
            return (
              <div className="register-row" key={id}>
                <span className="caption">{String(s.rollNumber ?? "")}</span>
                <div>
                  <strong>{String(s.firstName)} {String(s.lastName)}</strong>
                  {marks[id] !== "PRESENT" && (
                    <input className="marks-input" style={{ width: "100%", marginTop: 6 }} aria-label={`Remark for ${s.firstName}`} placeholder="Remark (optional)" value={remarks[id] ?? ""} onChange={(e) => setRemarks({ ...remarks, [id]: e.target.value })} />
                  )}
                </div>
                <div className="seg" role="group" aria-label={`Attendance for ${s.firstName} ${s.lastName}`}>
                  {STATUSES.map((st) => <button key={st} className={st} aria-pressed={marks[id] === st} onClick={() => setMarks({ ...marks, [id]: st })}>{WORD[st]}</button>)}
                </div>
              </div>
            );
          })}
          <div className="sticky-foot">
            <span className="caption">{counts.map(([st, n]) => `${WORD[st]} ${n}`).join(" · ")}</span>
            <Button kind="primary" disabled={busy || list.length === 0} onClick={save}>{busy ? "Saving…" : "Save register"}</Button>
          </div>
          {saved && <div className="note good" role="status">{saved}</div>}
          <ErrorNote error={err} />
        </Card>
      )}
    </div>
  );
}
