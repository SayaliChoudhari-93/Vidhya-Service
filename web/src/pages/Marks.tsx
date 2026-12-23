// Marks entry: choose division and exam, type marks for the whole class,
// save once. Grades come from the school's grading bands on the server.
import { useEffect, useMemo, useState } from "react";
import { api, fillPath, newIdempotencyKey } from "../api/client";
import { expand } from "../api/catalog";
import { NeedIds } from "../components/OperationPanel";
import { Button, Card, ErrorNote, Spinner } from "../components/ui";
import { usePage } from "../pageContext";
import { useLoad } from "./hooks";

type Row = Record<string, unknown>;

export function Marks() {
  const page = usePage();
  const classId = page.values.class_id;
  const examId = page.values.exam_id;
  const exam = useLoad<Row>("GET ~/exams/{exam_id}");
  const students = useLoad<Row[]>("GET ~/students", { classId, limit: 200 }, {});
  const results = useLoad<Row[]>("GET ~/exams/{exam_id}/results");
  const [vals, setVals] = useState<Record<string, { m: string; r: string }>>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [done, setDone] = useState<string | null>(null);
  const max = Number(exam.data?.maxMarks ?? 100);

  const list = useMemo(() => (students.data ?? []).filter((x) => x.classId === classId)
    .sort((a, b) => String(a.rollNumber ?? "").localeCompare(String(b.rollNumber ?? ""), undefined, { numeric: true })), [students.data, classId]);
  const byStudent = useMemo(() => new Map((results.data ?? []).map((r) => [String(r.studentId), r])), [results.data]);

  useEffect(() => {
    const v: Record<string, { m: string; r: string }> = {};
    for (const s of list) {
      const r = byStudent.get(String(s.userId));
      v[String(s.userId)] = { m: r ? String(r.marksObtained ?? "") : "", r: r ? String(r.remarks ?? "") : "" };
    }
    setVals(v);
  }, [list, byStudent]);
  useEffect(() => setDone(null), [classId, examId]);

  const bad = Object.entries(vals).filter(([, v]) => v.m !== "" && (isNaN(Number(v.m)) || Number(v.m) < 0 || Number(v.m) > max));
  const filled = Object.values(vals).filter((v) => v.m !== "").length;

  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      const rows = Object.entries(vals).filter(([, v]) => v.m !== "").map(([studentId, v]) => ({ studentId, marksObtained: Number(v.m), remarks: v.r || undefined }));
      await api("POST", fillPath(expand("~/exams/{exam_id}/results/bulk"), page.values), { body: { results: rows }, idempotencyKey: newIdempotencyKey() });
      setDone(`Saved marks for ${rows.length} students. Families see them only after the results are published.`);
      page.bump();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };

  return (
    <div>
      <div className="record-bar"><NeedIds names={["class_id", "exam_id"]} /></div>
      {!classId || !examId ? <p className="muted">Choose a division and an exam.</p> : students.loading || results.loading ? <Spinner /> : (
        <Card title={`${String(exam.data?.name ?? "Exam")} · out of ${max}`} actions={exam.data?.publishedAt ? <span className="chip good">published</span> : <span className="chip warn">not published</span>}>
          <ErrorNote error={students.error || results.error || exam.error} />
          <div className="table-wrap"><table>
            <thead><tr><th>Roll</th><th>Student</th><th>Marks</th><th>Grade</th><th>Remark</th></tr></thead>
            <tbody>{list.map((s) => {
              const id = String(s.userId);
              const v = vals[id] ?? { m: "", r: "" };
              const wrong = bad.some(([k]) => k === id);
              return (
                <tr key={id}>
                  <td>{String(s.rollNumber ?? "")}</td>
                  <td>{String(s.firstName)} {String(s.lastName)}</td>
                  <td><input className="marks-input" inputMode="decimal" aria-label={`Marks for ${s.firstName}`} aria-invalid={wrong} style={wrong ? { borderColor: "var(--saffron)" } : undefined}
                    value={v.m} onChange={(e) => setVals({ ...vals, [id]: { ...v, m: e.target.value } })} /></td>
                  <td>{String(byStudent.get(id)?.grade ?? "—")}</td>
                  <td><input className="marks-input" style={{ width: 220 }} aria-label={`Remark for ${s.firstName}`} value={v.r} onChange={(e) => setVals({ ...vals, [id]: { ...v, r: e.target.value } })} /></td>
                </tr>
              );
            })}</tbody>
          </table></div>
          {bad.length > 0 && <div className="note bad" role="alert">{bad.length} mark(s) are not between 0 and {max}.</div>}
          <div className="sticky-foot">
            <span className="caption">{filled} of {list.length} filled</span>
            <Button kind="primary" disabled={busy || bad.length > 0 || filled === 0} onClick={save}>{busy ? "Saving…" : "Save marks"}</Button>
          </div>
          {done && <div className="note good" role="status">{done}</div>}
          <ErrorNote error={err} />
        </Card>
      )}
    </div>
  );
}
