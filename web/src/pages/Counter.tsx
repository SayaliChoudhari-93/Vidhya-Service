// Fee counter: find the student, tick the dues being paid, take the money,
// print the receipt. The server refuses overpayment and locked years.
import { useEffect, useState } from "react";
import { api, download, fillPath, newIdempotencyKey } from "../api/client";
import { expand } from "../api/catalog";
import { Table } from "../components/DataView";
import { Button, Card, ErrorNote, Spinner, rupees, Chip } from "../components/ui";
import { usePage } from "../pageContext";
import { todayIST, useLoad } from "./hooks";

type Row = Record<string, unknown>;
const MODES = ["CASH", "UPI", "CARD", "CHEQUE", "NETBANKING", "DD"];

export function Counter() {
  const page = usePage();
  const [q, setQ] = useState("");
  const search = useLoad<Row[]>("GET ~/students/search", q.trim().length >= 2 ? { q: q.trim() } : undefined, q.trim().length >= 2 ? {} : { school_id: undefined });
  const sid = page.values.student_id;
  const fees = useLoad<Row[]>("GET ~/students/{student_id}/fees");
  const [tick, setTick] = useState<Record<string, boolean>>({});
  const [amount, setAmount] = useState("");
  const [mode, setMode] = useState("CASH");
  const [ref, setRef] = useState("");
  const [paidOn, setPaidOn] = useState(todayIST());
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [receipt, setReceipt] = useState<Row | null>(null);

  const open = (fees.data ?? []).filter((f) => Number(f.outstanding ?? 0) > 0);
  const chosen = open.filter((f) => tick[String(f.id)]);
  const total = chosen.reduce((a, f) => a + Number(f.outstanding ?? 0), 0);
  useEffect(() => { setAmount(total ? String(total) : ""); }, [total]);
  useEffect(() => { setTick({}); setReceipt(null); }, [sid]);

  const collect = async () => {
    setBusy(true);
    setErr(null);
    try {
      const r = await api<Row>("POST", fillPath(expand("~/students/{student_id}/payments"), page.values), {
        body: { amount: Number(amount), mode, reference: ref || undefined, paidOn, note: note || undefined, studentFeeIds: chosen.map((f) => f.id) },
        idempotencyKey: newIdempotencyKey(),
      });
      setReceipt(r);
      setRef(""); setNote("");
      page.bump();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };

  return (
    <div className="two-col">
      <Card title="Find the student">
        <label className="field"><span>Name or admission number</span><input type="search" value={q} onChange={(e) => setQ(e.target.value)} autoFocus /></label>
        <div className="list-pick" style={{ marginTop: 8 }}>
          {(search.data ?? []).map((r) => (
            <button key={String(r.studentUserId)} className={sid === r.studentUserId ? "on" : ""} onClick={() => page.pick("student_id", { id: String(r.studentUserId), label: `${r.firstName} ${r.lastName}` })}>
              <strong>{String(r.firstName)} {String(r.lastName)}</strong><div className="caption">{String(r.className ?? "")} · {String(r.admissionNumber ?? "")}</div>
            </button>
          ))}
        </div>
      </Card>
      <div>
        {!sid ? <p className="muted">Search for a student to see what they owe.</p> : fees.loading ? <Spinner /> : (
          <>
            <Card title={`Dues · ${page.picked.student_id?.label ?? ""}`}>
              <ErrorNote error={fees.error} />
              {open.length === 0 ? <div className="note good">Nothing is due.</div> : (
                <div className="table-wrap"><table>
                  <thead><tr><th><span className="sr-only">Pay</span></th><th>Period</th><th>Due date</th><th>Due</th><th>Paid</th><th>Late fee</th><th>Outstanding</th><th>Status</th></tr></thead>
                  <tbody>{open.map((f) => (
                    <tr key={String(f.id)}>
                      <td><input type="checkbox" aria-label={`Pay ${f.period}`} checked={!!tick[String(f.id)]} onChange={(e) => setTick({ ...tick, [String(f.id)]: e.target.checked })} /></td>
                      <td>{String(f.period ?? "")}</td><td>{String(f.dueDate ?? "").slice(0, 10)}</td><td>{rupees(f.amountDue)}</td><td>{rupees(f.amountPaid)}</td>
                      <td>{rupees(f.lateFeeAmount)}</td><td><strong>{rupees(f.outstanding)}</strong></td><td><Chip value={String(f.status ?? "")} /></td>
                    </tr>))}</tbody>
                </table></div>
              )}
            </Card>
            <Card title="Take payment">
              <div className="form">
                <label className="field"><span>Amount (₹) *</span><input type="number" step="0.01" min="1" value={amount} onChange={(e) => setAmount(e.target.value)} /></label>
                <label className="field"><span>Mode</span><select value={mode} onChange={(e) => setMode(e.target.value)}>{MODES.map((m) => <option key={m}>{m}</option>)}</select></label>
                {mode !== "CASH" && <label className="field"><span>Reference (UTR / cheque no.) *</span><input value={ref} onChange={(e) => setRef(e.target.value)} /></label>}
                <label className="field"><span>Paid on</span><input type="date" value={paidOn} max={todayIST()} onChange={(e) => setPaidOn(e.target.value)} /></label>
                <label className="field wide"><span>Note</span><input value={note} onChange={(e) => setNote(e.target.value)} /></label>
                <div className="form-actions">
                  <span className="caption">{chosen.length ? `${chosen.length} due(s) ticked · ${rupees(total)}` : "No due ticked: the payment goes to the oldest dues first."}</span>
                  <Button kind="primary" disabled={busy || !(Number(amount) > 0) || (mode !== "CASH" && !ref)} onClick={collect}>{busy ? "Saving…" : `Collect ${amount ? rupees(Number(amount)) : ""}`}</Button>
                </div>
              </div>
              <ErrorNote error={err} />
              {receipt && (
                <div className="note good" role="status">
                  Receipt <strong>{String(receipt.receiptNo)}</strong> for {rupees(receipt.amount)}.{" "}
                  <Button kind="link" onClick={() => void download(fillPath(expand("~/payments/{payment_id}/receipt.pdf"), { ...page.values, payment_id: String(receipt.id) }), `receipt-${receipt.receiptNo}.pdf`)}>Download receipt PDF</Button>
                </div>
              )}
            </Card>
            <Card title="Payments so far"><PaymentsOf /></Card>
          </>
        )}
      </div>
    </div>
  );
}

function PaymentsOf() {
  const p = useLoad<Row[]>("GET ~/students/{student_id}/payments");
  if (p.loading) return <Spinner />;
  return <><ErrorNote error={p.error} /><Table rows={p.data ?? []} /></>;
}
