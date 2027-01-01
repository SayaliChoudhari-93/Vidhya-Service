// Marks entry: choose division and exam, type marks for the whole class,
// save once. Grades come from the school's grading bands on the server.
// Marks go in only from the exam's date (the server refuses earlier ones).
// The principal publishes the results here, hides them again inside the
// 10-day re-check window, or finalises them.
import { useEffect, useMemo, useState } from "react";
import { api, fillPath, newIdempotencyKey } from "../api/client";
import { expand } from "../api/catalog";
import { NeedIds } from "../components/OperationPanel";
import { Button, Card, ErrorNote, Note, Spinner, useToast } from "../components/ui";
import { usePage } from "../pageContext";
import { useCan, useLoad } from "./hooks";

/** Today in India, YYYY-MM-DD (exam dates are days in India). */
export function todayInIndia(now = Date.now()): string {
  return new Date(now + 330 * 60000).toISOString().slice(0, 10);
}

function longDate(d: string): string {
  return new Date(d + "T00:00:00Z").toLocaleDateString("en-IN", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
}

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
  const [reason, setReason] = useState("");
  const [asking, setAsking] = useState<"publish" | "unpublish" | "finalise" | null>(null);
  const can = useCan();
  const toast = useToast();
  const max = Number(exam.data?.maxMarks ?? 100);
  const examDate = String(exam.data?.examDate ?? "").slice(0, 10);
  const notYet = examDate !== "" && examDate > todayInIndia();
  const stage = String(exam.data?.marksStage ?? "DRAFT");
  const published = !!exam.data?.publishedAt;
  const final = stage === "FINAL";
  const saved = (results.data ?? []).length;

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
  useEffect(() => { setDone(null); setAsking(null); setReason(""); }, [classId, examId]);

  const bad = Object.entries(vals).filter(([, v]) => v.m !== "" && (isNaN(Number(v.m)) || Number(v.m) < 0 || Number(v.m) > max));
  const filled = Object.values(vals).filter((v) => v.m !== "").length;

  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      const rows = Object.entries(vals).filter(([, v]) => v.m !== "").map(([studentId, v]) => ({ studentId, marksObtained: Number(v.m), remarks: v.r || undefined }));
      await api("POST", fillPath(expand("~/exams/{exam_id}/results/bulk"), page.values), { body: { results: rows, reason: reason.trim() || undefined }, idempotencyKey: newIdempotencyKey() });
      setDone(published ? `Saved marks for ${rows.length} students. Families see the corrected marks now.` : `Saved marks for ${rows.length} students. Families see them only after the results are published.`);
      page.bump();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };

  const act = async (what: "publish" | "unpublish" | "finalise") => {
    setBusy(true);
    setErr(null);
    try {
      await api("POST", fillPath(expand(`~/exams/{exam_id}/${what}`), page.values), { idempotencyKey: newIdempotencyKey() });
      toast(what === "publish" ? "Results published. Students and parents can see them now." : what === "unpublish" ? "Results hidden again." : "Marks are final now.");
      setAsking(null);
      page.bump();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  const mayPublish = can("POST ~/exams/{exam_id}/publish");
  const chip = final ? <span className="chip good">final</span> : published ? <span className="chip good">published</span> : <span className="chip warn">not published</span>;
  const until = exam.data?.correctionUntil ? longDate(String(exam.data.correctionUntil).slice(0, 10)) : "";

  return (
    <div>
      <div className="record-bar"><NeedIds names={["class_id", "exam_id"]} /></div>
      {!classId || !examId ? <p className="muted">Choose a division and an exam.</p> : students.loading || results.loading ? <Spinner /> : (
        <Card title={`${String(exam.data?.name ?? "Exam")} · out of ${max}`} actions={chip}>
          <ErrorNote error={students.error || results.error || exam.error} />
          {notYet && <Note tone="warn">This exam is on {longDate(examDate)} and has not taken place yet. Marks can be entered only from that day.</Note>}
          {final && <Note tone="info">The marks of this exam are final. No one can change them.</Note>}
          {!final && published && <Note tone="info">Results are published. Until {until} a mark can still be corrected (for example after a re-check); give the reason below.</Note>}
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
                  <td><input className="marks-input" inputMode="decimal" aria-label={`Marks for ${s.firstName}`} aria-invalid={wrong} disabled={notYet || final} style={wrong ? { borderColor: "var(--saffron)" } : undefined}
                    value={v.m} onChange={(e) => setVals({ ...vals, [id]: { ...v, m: e.target.value } })} /></td>
                  <td>{String(byStudent.get(id)?.grade ?? "—")}</td>
                  <td><input className="marks-input" style={{ width: 220 }} disabled={notYet || final} aria-label={`Remark for ${s.firstName}`} value={v.r} onChange={(e) => setVals({ ...vals, [id]: { ...v, r: e.target.value } })} /></td>
                </tr>
              );
            })}</tbody>
          </table></div>
          {bad.length > 0 && <div className="note bad" role="alert">{bad.length} mark(s) are not between 0 and {max}.</div>}
          {!final && published && (
            <label className="field"><span>Reason for the correction</span>
              <input aria-label="Reason for the correction" maxLength={400} value={reason} placeholder="For example: re-check, totalling error" onChange={(e) => setReason(e.target.value)} /></label>
          )}
          <div className="sticky-foot">
            <span className="caption">{filled} of {list.length} filled</span>
            {!final && <Button kind="primary" disabled={busy || notYet || bad.length > 0 || filled === 0 || (published && !reason.trim())} onClick={save}>{busy ? "Saving…" : "Save marks"}</Button>}
            {mayPublish && !published && !final && (
              <Button kind="primary" disabled={busy || notYet || saved === 0} title={saved === 0 ? "Save the marks first" : undefined} onClick={() => setAsking("publish")}>Publish results</Button>
            )}
            {mayPublish && published && !final && <>
              <Button disabled={busy} onClick={() => setAsking("unpublish")}>Hide results</Button>
              <Button disabled={busy} onClick={() => setAsking("finalise")}>Finalise marks</Button>
            </>}
          </div>
          {asking && (
            <Note tone="warn">
              {asking === "publish" ? `Publish the results of ${saved} student(s)? Students and parents will see the marks and grades. For 10 days a mark can still be corrected, with a reason; then the marks become final.`
                : asking === "unpublish" ? "Hide the results from students and parents again? The 10-day window keeps running."
                : "Finalise the marks now? After this no one, the principal included, can change them or hide the results."}
              <div className="row-actions" style={{ marginTop: 8, display: "flex", gap: 8 }}>
                <Button kind="primary" disabled={busy} onClick={() => act(asking)}>{asking === "publish" ? "Yes, publish" : asking === "unpublish" ? "Yes, hide" : "Yes, finalise"}</Button>
                <Button disabled={busy} onClick={() => setAsking(null)}>Cancel</Button>
              </div>
            </Note>
          )}
          {!mayPublish && !published && saved > 0 && <p className="caption">The principal publishes the results when every mark is in.</p>}
          {done && <div className="note good" role="status">{done}</div>}
          <ErrorNote error={err} />
        </Card>
      )}
    </div>
  );
}
