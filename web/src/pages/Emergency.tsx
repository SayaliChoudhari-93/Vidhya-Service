// The emergency button. Anyone at the school but parents presses it; the
// principal, the student's class teacher and the people picked are alerted
// at once (in the app and by email). The audit log, read by the principal
// and the admin, records who pressed it.
import { useState } from "react";
import { Siren } from "lucide-react";
import { api, fillPath, newIdempotencyKey } from "../api/client";
import { expand } from "../api/catalog";
import { cell } from "../components/DataView";
import { Button, Card, Chip, Empty, ErrorNote } from "../components/ui";
import { usePage } from "../pageContext";
import { useSession } from "../session";
import { useCan, useLoad } from "./hooks";

type Person = { userId: string; name: string; role: string; reason?: string; acknowledgedAt?: string };
type Emergency = {
  id: string; kind: string; location: string; note?: string; status: string; raisedBy: string; raisedRole: string;
  raisedByName: string; createdAt: string; closeNote?: string; people: Person[]; alerted?: number;
};
export const EMERGENCY_KINDS: [string, string][] = [
  ["ACCIDENT", "Accident or injury"], ["MEDICAL", "Someone is unwell"], ["FIRE", "Fire or smoke"], ["SAFETY", "Threat or unsafe person"], ["OTHER", "Something else"],
];
const kindName = (k: string) => EMERGENCY_KINDS.find(([v]) => v === k)?.[1] ?? k;
const REASON: Record<string, string> = { PRINCIPAL: "principal", CLASS_TEACHER: "class teacher", CHOSEN: "picked" };

export function EmergencyView() {
  const can = useCan();
  const page = usePage();
  const list = useLoad<Emergency[]>("GET ~/emergencies", { status: "ACTIVE" });
  const past = useLoad<Emergency[]>("GET ~/emergencies", { status: "CLOSED" });
  const mayRaise = can("POST ~/emergencies");
  return (
    <div>
      {mayRaise && <RaiseEmergency onDone={() => page.bump()} />}
      <Card title="Active emergencies" icon={Siren}>
        <ErrorNote error={list.error} />
        {list.data && (list.data.length === 0 ? <Empty>No active emergency.</Empty> : list.data.map((e) => <EmergencyCard key={e.id} e={e} onChange={() => page.bump()} />))}
      </Card>
      <details className="card more-ops"><summary><strong>Closed</strong></summary>
        <ErrorNote error={past.error} />
        {past.data && (past.data.length === 0 ? <Empty>None.</Empty> : past.data.map((e) => <EmergencyCard key={e.id} e={e} onChange={() => page.bump()} />))}
      </details>
    </div>
  );
}

/** Search the school for people to alert (names and roles only). */
function PeoplePicker({ picked, onChange }: { picked: Person[]; onChange: (p: Person[]) => void }) {
  const page = usePage();
  const [q, setQ] = useState("");
  const [rows, setRows] = useState<Person[] | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const find = async () => {
    setErr(null);
    try { setRows(await api<Person[]>("GET", fillPath(expand("~/emergencies/people"), page.values), { query: { q } })); } catch (e) { setErr(e); setRows(null); }
  };
  return (
    <div className="field"><span>Also alert (optional: a teacher, a classmate, the nurse…)</span>
      {picked.length > 0 && <div className="chips">{picked.map((p) => (
        <span key={p.userId} className="chip">{p.name} <span className="caption">{p.role.toLowerCase()}</span> <Button kind="link" aria-label={`Remove ${p.name}`} onClick={() => onChange(picked.filter((x) => x.userId !== p.userId))}>×</Button></span>
      ))}</div>}
      <div style={{ display: "flex", gap: 8 }}>
        <input aria-label="Name of a person to alert" placeholder="Type at least 2 letters of a name" value={q} maxLength={60}
          onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (q.trim().length >= 2) void find(); } }} />
        <Button onClick={find} disabled={q.trim().length < 2}>Find</Button>
      </div>
      <ErrorNote error={err} />
      {rows && (rows.length === 0 ? <span className="caption">No one by that name.</span> : (
        <ul className="pick-list">{rows.filter((r) => !picked.some((p) => p.userId === r.userId)).map((r) => (
          <li key={r.userId}><Button kind="link" onClick={() => { if (picked.length < 20) onChange([...picked, r]); setRows(null); setQ(""); }}>{r.name}</Button> <span className="caption">{r.role.toLowerCase()}</span></li>
        ))}</ul>
      ))}
    </div>
  );
}

function RaiseEmergency({ onDone }: { onDone: () => void }) {
  const page = usePage();
  const s = useSession();
  const [kind, setKind] = useState("ACCIDENT");
  const [location, setLocation] = useState("");
  const [note, setNote] = useState("");
  const [people, setPeople] = useState<Person[]>([]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [sent, setSent] = useState<Emergency | null>(null);
  const send = async () => {
    setBusy(true); setErr(null);
    try {
      const body = { kind, location: location.trim(), note: note.trim() || undefined, people: people.map((p) => p.userId) };
      setSent(await api<Emergency>("POST", fillPath(expand("~/emergencies"), page.values), { body, idempotencyKey: newIdempotencyKey() }));
      setLocation(""); setNote(""); setPeople([]); onDone();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  return (
    <Card title="Press for help" icon={Siren} className="emergency-card">
      <div className="note bad">For an accident, an injury, a fire or a threat. The principal{s.user?.role === "STUDENT" ? ", your class teacher" : ""} and anyone you add are alerted at once. If someone is in danger, also call <strong>112</strong> (ambulance 108, fire 101).</div>
      {sent ? (
        <div className="note good" role="status"><strong>Help is on the way.</strong> {sent.alerted ?? sent.people.length} people were alerted. Follow it below.
          <div><Button kind="link" onClick={() => setSent(null)}>Done</Button></div></div>
      ) : (
        <form onSubmit={(e) => { e.preventDefault(); void send(); }}>
          <label className="field"><span>What happened</span>
            <select value={kind} onChange={(e) => setKind(e.target.value)}>{EMERGENCY_KINDS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select>
          </label>
          <label className="field"><span>Where (required)</span>
            <input required minLength={2} maxLength={200} value={location} placeholder="e.g. Science lab, 2nd floor" onChange={(e) => setLocation(e.target.value)} />
          </label>
          <label className="field"><span>Details (optional)</span>
            <textarea maxLength={400} rows={2} value={note} onChange={(e) => setNote(e.target.value)} />
          </label>
          <PeoplePicker picked={people} onChange={setPeople} />
          <Button kind="danger" className="solid big" icon={Siren} type="submit" disabled={busy || location.trim().length < 2}>{busy ? "Alerting…" : "Send emergency alert"}</Button>
        </form>
      )}
      <ErrorNote error={err} />
    </Card>
  );
}

function EmergencyCard({ e, onChange }: { e: Emergency; onChange: () => void }) {
  const page = usePage();
  const s = useSession();
  const can = useCan();
  const [err, setErr] = useState<unknown>(null);
  const [more, setMore] = useState<Person[]>([]);
  const [closing, setClosing] = useState(false);
  const [closeNote, setCloseNote] = useState("");
  const me = s.user?.id;
  const mine = e.people.find((p) => p.userId === me);
  const manage = e.raisedBy === me || s.user?.role === "PRINCIPAL";
  const open = e.status !== "CLOSED";
  const call = async (path: string, body?: unknown) => {
    setErr(null);
    try { await api("POST", fillPath(expand(path), { ...page.values, emergency_id: e.id }), { body: body ?? {} }); onChange(); } catch (x) { setErr(x); }
  };
  return (
    <div className={`emergency-item${open ? " live" : ""}`}>
      <div className="emergency-head">
        <strong>{kindName(e.kind)}</strong> at <strong>{e.location}</strong> <Chip value={e.status} />
        <div className="caption">{cell("at", e.createdAt)} · pressed by {e.raisedByName} ({e.raisedRole.toLowerCase()})</div>
      </div>
      {e.note && <p>{e.note}</p>}
      <div className="caption">Alerted: {e.people.map((p) => `${p.name} (${REASON[p.reason ?? ""] ?? p.role.toLowerCase()}${p.acknowledgedAt ? ", responding" : ""})`).join(", ") || "—"}</div>
      {e.closeNote && <p className="caption">Closed: {e.closeNote}</p>}
      {open && (
        <div className="row-actions" style={{ marginTop: 8, flexWrap: "wrap" }}>
          {can("POST ~/emergencies/{emergency_id}/acknowledge") && (mine || s.user?.role === "PRINCIPAL") && !mine?.acknowledgedAt &&
            <Button kind="primary" onClick={() => void call("~/emergencies/{emergency_id}/acknowledge")}>I am responding</Button>}
          {manage && can("POST ~/emergencies/{emergency_id}/close") && !closing && <Button onClick={() => setClosing(true)}>Close</Button>}
        </div>
      )}
      {open && manage && can("POST ~/emergencies/{emergency_id}/people") && (
        <div style={{ marginTop: 8 }}>
          <PeoplePicker picked={more} onChange={setMore} />
          {more.length > 0 && <Button onClick={() => void call("~/emergencies/{emergency_id}/people", { people: more.map((p) => p.userId) }).then(() => setMore([]))}>Alert {more.length} more</Button>}
        </div>
      )}
      {closing && (
        <div style={{ marginTop: 8 }}>
          <label className="field"><span>How it ended (optional)</span><input maxLength={400} value={closeNote} onChange={(x) => setCloseNote(x.target.value)} /></label>
          <Button kind="primary" onClick={() => void call("~/emergencies/{emergency_id}/close", { note: closeNote.trim() || undefined })}>Close emergency</Button> <Button kind="link" onClick={() => setClosing(false)}>Cancel</Button>
        </div>
      )}
      <ErrorNote error={err} />
    </div>
  );
}
