import { useState } from "react";
import { api, fillPath, newIdempotencyKey } from "../api/client";
import { expand } from "../api/catalog";
import { cell } from "../components/DataView";
import { NeedIds } from "../components/OperationPanel";
import { SchemaForm } from "../components/SchemaForm";
import { Button, Card, Chip, Empty, ErrorNote, Modal, Spinner } from "../components/ui";
import { usePage } from "../pageContext";
import { useSession } from "../session";
import { useCan, useLoad } from "./hooks";

type Row = Record<string, unknown>;
const when = (v: unknown) => cell("at", v);

/** In-app notifications: absences, meetings, fee reminders, replies. */
export function Inbox() {
  const page = usePage();
  const [unread, setUnread] = useState(false);
  const inbox = useLoad<{ notifications?: Row[]; unread?: number }>("GET ~/me/notifications", unread ? { unread: "true" } : undefined);
  const [err, setErr] = useState<unknown>(null);
  const read = async (id?: string) => {
    try {
      const path = id ? fillPath(expand("~/me/notifications/{notification_id}/read"), { ...page.values, notification_id: id }) : fillPath(expand("~/me/notifications/read-all"), page.values);
      await api("POST", path);
      page.bump();
    } catch (e) { setErr(e); }
  };
  const rows = inbox.data?.notifications ?? [];
  return (
    <Card title={`Notifications${inbox.data?.unread ? ` · ${inbox.data.unread} unread` : ""}`} actions={<>
      <label className="check"><input type="checkbox" checked={unread} onChange={(e) => setUnread(e.target.checked)} /> Unread only</label>
      <Button onClick={() => read()} disabled={!inbox.data?.unread}>Mark all read</Button></>}>
      <ErrorNote error={inbox.error || err} />
      {inbox.loading && <Spinner />}
      {!inbox.loading && rows.length === 0 && <Empty>You are all caught up.</Empty>}
      {rows.map((n) => (
        <div key={String(n.id)} className="register-row" style={{ gridTemplateColumns: "1fr auto" }}>
          <div>
            <strong style={{ fontWeight: n.readAt ? 400 : 700 }}>{String(n.title ?? "")}</strong> {!n.readAt && <span className="chip bad">new</span>}
            <div>{String(n.body ?? "")}</div>
            <div className="caption">{when(n.createdAt)} · {String(n.kind ?? "").replace(/_/g, " ").toLowerCase()}</div>
          </div>
          {!n.readAt && <Button kind="link" onClick={() => read(String(n.id))}>Mark read</Button>}
        </div>
      ))}
    </Card>
  );
}

/** Family concerns: a private thread between a family and the school about one child. */
export function Concerns() {
  const s = useSession();
  const page = usePage();
  const can = useCan();
  const [status, setStatus] = useState("");
  const list = useLoad<Row[]>("GET ~/family-concerns", status ? { status } : undefined);
  const id = page.values.family_concern_id;
  const thread = useLoad<Row>("GET ~/family-concerns/{family_concern_id}");
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState<unknown>(null);
  const [raise, setRaise] = useState(false);

  const post = async (path: string, body?: unknown) => {
    setErr(null);
    try { await api("POST", fillPath(expand(path), page.values), { body, idempotencyKey: newIdempotencyKey() }); setMsg(""); page.bump(); } catch (e) { setErr(e); }
  };
  const msgs = (thread.data?.messages as Row[]) ?? [];
  return (
    <div className="two-col">
      <Card title="Conversations" actions={can("POST ~/students/{student_id}/family-concerns") && <Button kind="primary" onClick={() => setRaise(true)}>Raise a concern</Button>}>
        <label className="field"><span>Status</span><select value={status} onChange={(e) => setStatus(e.target.value)}><option value="">All</option><option value="OPEN">Open</option><option value="CLOSED">Closed</option></select></label>
        <ErrorNote error={list.error} />
        <div className="list-pick" style={{ marginTop: 8 }}>
          {(list.data ?? []).length === 0 && <Empty>No conversations.</Empty>}
          {(list.data ?? []).map((c) => (
            <button key={String(c.id)} className={id === c.id ? "on" : ""} onClick={() => page.pick("family_concern_id", { id: String(c.id), label: String(c.subject) })}>
              <strong>{String(c.subject ?? "")}</strong> <Chip value={String(c.status ?? "")} />
              <div className="caption">{String(c.topic ?? "").toLowerCase()} · {when(c.updatedAt)}</div>
            </button>
          ))}
        </div>
      </Card>
      <Card title={thread.data ? `${String(thread.data.subject)} · ${String(thread.data.childFirstName ?? "")}` : "Conversation"} actions={thread.data?.status === "OPEN" && can("POST ~/family-concerns/{family_concern_id}/close") &&
        <Button onClick={() => post("~/family-concerns/{family_concern_id}/close")}>Close</Button>}>
        {!id ? <Empty>Choose a conversation.</Empty> : thread.loading ? <Spinner /> : (
          <>
            <div className="thread">
              {msgs.map((m) => (
                <div key={String(m.id)} className={`msg ${m.authorId === s.user?.id ? "mine" : ""}`}>
                  <div>{String(m.body ?? "")}</div>
                  <div className="caption">{String(m.authorRole ?? "").toLowerCase()} · {when(m.createdAt)}</div>
                </div>
              ))}
            </div>
            {thread.data?.status === "OPEN" && (
              <div className="form" style={{ marginTop: 12 }}>
                <label className="field wide"><span>Reply</span><textarea value={msg} onChange={(e) => setMsg(e.target.value)} rows={3} /></label>
                <div className="form-actions"><Button kind="primary" disabled={!msg.trim()} onClick={() => post("~/family-concerns/{family_concern_id}/messages", { message: msg.trim() })}>Send</Button></div>
              </div>
            )}
          </>
        )}
        <ErrorNote error={err || thread.error} />
      </Card>
      {raise && (
        <Modal title="Raise a concern" onClose={() => setRaise(false)}>
          <p className="caption">Only the family, the class teacher and the principal can read this conversation.</p>
          {s.user?.role !== "PARENT" && <NeedIds names={["student_id"]} />}
          {page.values.student_id && <SchemaForm schema="FamilyconcernRaiseRequest" submitLabel="Send" onSubmit={async (v) => { await post("~/students/{student_id}/family-concerns", v); setRaise(false); }} />}
          <ErrorNote error={err} />
        </Modal>
      )}
    </div>
  );
}

/** Complaint box. Anyone in the school files (students, parents, teachers,
 * accountants, staff), about anyone in it or about something that happened.
 * Only the filer, the principal, the trustees the admin named and the
 * platform admin read it; the person it is about never does. */
export function Complaints() {
  const can = useCan();
  const s = useSession();
  const filer = can("POST ~/complaints");
  const handler = can("GET ~/complaints");
  return (
    <div>
      {filer && <FileComplaint />}
      {filer && <MyComplaints />}
      {handler && <HandleComplaints />}
      {!filer && !handler && <Empty>The complaint box is not available to {s.user?.role.toLowerCase()}s.</Empty>}
    </div>
  );
}

type PersonRef = { userId: string; name: string; role: string };

/** Search the school for the person a complaint is about (name only, no
 * contact details; never the caller or the platform admin). */
function AboutPicker({ value, onChange }: { value: PersonRef | null; onChange: (p: PersonRef | null) => void }) {
  const page = usePage();
  const [q, setQ] = useState("");
  const [rows, setRows] = useState<PersonRef[] | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const find = async () => {
    setErr(null);
    try { setRows(await api<PersonRef[]>("GET", fillPath(expand("~/complaints/people"), page.values), { query: { q } })); } catch (e) { setErr(e); setRows(null); }
  };
  if (value) return (
    <div className="field"><span>About</span>
      <div><strong>{value.name}</strong> <span className="caption">({value.role.toLowerCase()})</span> <Button kind="link" onClick={() => onChange(null)}>Change</Button></div>
    </div>
  );
  return (
    <div className="field"><span>About whom (optional)</span>
      <div style={{ display: "flex", gap: 8 }}>
        <input aria-label="Name of the person" placeholder="Type at least 2 letters of a name" value={q} maxLength={60}
          onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (q.trim().length >= 2) void find(); } }} />
        <Button onClick={find} disabled={q.trim().length < 2}>Find</Button>
      </div>
      <ErrorNote error={err} />
      {rows && (rows.length === 0 ? <span className="caption">No one by that name.</span> : (
        <ul className="pick-list">{rows.map((r) => (
          <li key={r.userId}><Button kind="link" onClick={() => { onChange(r); setRows(null); setQ(""); }}>{r.name}</Button> <span className="caption">{r.role.toLowerCase()}</span></li>
        ))}</ul>
      ))}
    </div>
  );
}

function FileComplaint() {
  const page = usePage();
  const s = useSession();
  const can = useCan();
  const family = s.user?.role === "STUDENT" || s.user?.role === "PARENT";
  const [about, setAbout] = useState<PersonRef | null>(null);
  const [receipt, setReceipt] = useState<Row | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  return (
    <Card title="Tell us in confidence">
      <div className="note info">Your complaint is <strong>secret</strong>. Only you, the principal, the school's trustees and the platform administrator can read it. The person it is about never sees it. If a child is in danger right now, call <strong>1098</strong> (Childline) or <strong>112</strong>.</div>
      {receipt ? (
        <div className="note good" role="status">
          <strong>Received.</strong> {String(receipt.notice ?? "")} {String(receipt.help ?? "")}
          <div><Button kind="link" onClick={() => setReceipt(null)}>File another</Button></div>
        </div>
      ) : (
        <>
          {can("GET ~/complaints/people") && <AboutPicker value={about} onChange={setAbout} />}
          <SchemaForm schema="ComplaintFileRequest" submitLabel="Send in confidence" busy={busy} hidden={family ? ["studentId", "aboutUserId"] : ["aboutUserId"]}
            onSubmit={async (v) => {
              setBusy(true); setErr(null);
              const body: Row = { ...v, aboutUserId: about?.userId };
              if (family) body.studentId = page.values.student_id;
              if (!body.studentId) delete body.studentId;
              if (!body.aboutUserId) delete body.aboutUserId;
              try {
                setReceipt(await api<Row>("POST", fillPath(expand("~/complaints"), page.values), { body, idempotencyKey: newIdempotencyKey() }));
                setAbout(null); page.bump();
              } catch (e) { setErr(e); } finally { setBusy(false); }
            }} />
          {!family && <p className="caption">Name a student only if the complaint concerns one.</p>}
        </>
      )}
      {s.user?.role === "PARENT" && <p className="caption">About: {s.children.find((c) => c.studentUserId === s.childId)?.firstName ?? "your child"} (change in the top bar).</p>}
      <ErrorNote error={err} />
    </Card>
  );
}

function MyComplaints() {
  const page = usePage();
  const mine = useLoad<Row[]>("GET ~/me/complaints");
  const [open, setOpen] = useState<string | null>(null);
  const one = useLoad<Row>("GET ~/complaints/{complaint_id}", undefined, { complaint_id: open ?? undefined });
  const [note, setNote] = useState("");
  const [err, setErr] = useState<unknown>(null);
  const meetings = (one.data?.meetings as Row[] | undefined) ?? [];
  return (
    <Card title="What I have filed">
      <ErrorNote error={mine.error} />
      {mine.data && <ComplaintList rows={mine.data} onOpen={(id) => { setOpen(id); setNote(""); setErr(null); }} />}
      {open && (
        <Modal title="My complaint" onClose={() => setOpen(null)}>
          {one.loading ? <Spinner /> : one.data && (
            <>
              <dl className="kv">
                <dt>Filed</dt><dd>{when(one.data.filedAt)}</dd>
                <dt>Status</dt><dd><Chip value={String(one.data.status ?? "")} /></dd>
                {one.data.outcomeNote ? <><dt>From the school</dt><dd>{String(one.data.outcomeNote)}</dd></> : null}
                {one.data.filerNote ? <><dt>My closing note</dt><dd>{String(one.data.filerNote)}</dd></> : null}
              </dl>
              {meetings.length > 0 && <><h4>Meetings I am invited to</h4><MeetingList rows={meetings} /></>}
              {one.data.status !== "RESOLVED" && (
                <div style={{ marginTop: 12 }}>
                  <h4>Close this complaint</h4>
                  <p className="caption">Close it if the matter is settled or you no longer want it pursued. The principal is told. You cannot reopen it; file a new one if it starts again.</p>
                  <label className="field"><span>Note for the principal (optional)</span><textarea rows={2} maxLength={2000} value={note} onChange={(e) => setNote(e.target.value)} /></label>
                  <Button kind="primary" onClick={async () => {
                    setErr(null);
                    try { await api("POST", fillPath(expand("~/me/complaints/{complaint_id}/resolve"), { ...page.values, complaint_id: open }), { body: { note: note.trim() || undefined } }); page.bump(); setOpen(null); } catch (e) { setErr(e); }
                  }}>Mark resolved</Button>
                </div>
              )}
              <ErrorNote error={err} />
            </>
          )}
        </Modal>
      )}
    </Card>
  );
}

function MeetingList({ rows, onCancel }: { rows: Row[]; onCancel?: (id: string) => void }) {
  return (
    <ul className="plain-list">{rows.map((m) => (
      <li key={String(m.id)} style={{ marginBottom: 8 }}>
        <strong>{when(m.startsAt)}</strong> · {String(m.location ?? "")} <Chip value={String(m.status ?? "")} />
        {Array.isArray(m.people) && <div className="caption">With: {(m.people as Row[]).map((p) => `${String(p.name)} (${String(p.role).toLowerCase()})`).join(", ")}</div>}
        {m.note ? <div className="caption">{String(m.note)}</div> : null}
        {m.cancelReason ? <div className="caption">Cancelled: {String(m.cancelReason)}</div> : null}
        {onCancel && m.status === "SCHEDULED" && <Button kind="link" onClick={() => onCancel(String(m.id))}>Cancel meeting</Button>}
      </li>
    ))}</ul>
  );
}

/** The principal (or a trustee) sets up a meeting from a complaint. */
function ScheduleMeeting({ complaintId, onDone }: { complaintId: string; onDone: () => void }) {
  const page = usePage();
  const [when_, setWhen] = useState("");
  const [minutes, setMinutes] = useState(30);
  const [location, setLocation] = useState("");
  const [note, setNote] = useState("");
  const [people, setPeople] = useState<PersonRef[]>([]);
  const [q, setQ] = useState("");
  const [found, setFound] = useState<PersonRef[] | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const find = async () => {
    setErr(null);
    try { setFound(await api<PersonRef[]>("GET", fillPath(expand("~/complaints/invitees"), page.values), { query: { q } })); } catch (e) { setErr(e); }
  };
  const save = async () => {
    setBusy(true); setErr(null);
    try {
      const start = new Date(when_);
      const body = { startsAt: start.toISOString(), endsAt: new Date(start.getTime() + minutes * 60000).toISOString(), location: location.trim(), note: note.trim() || undefined, people: people.map((p) => p.userId) };
      await api("POST", fillPath(expand("~/complaints/{complaint_id}/meetings"), { ...page.values, complaint_id: complaintId }), { body, idempotencyKey: newIdempotencyKey() });
      setWhen(""); setLocation(""); setNote(""); setPeople([]); onDone();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  return (
    <details className="card more-ops" style={{ marginTop: 12 }}>
      <summary><strong>Set up a meeting</strong><span className="caption"> · with the people concerned</span></summary>
      <p className="caption">Each person is told when and where, as a confidential matter. They are never told what the complaint says or who filed it.</p>
      <label className="field"><span>When</span><input type="datetime-local" value={when_} onChange={(e) => setWhen(e.target.value)} /></label>
      <label className="field"><span>How long</span>
        <select value={minutes} onChange={(e) => setMinutes(Number(e.target.value))}>{[15, 30, 45, 60, 90, 120].map((m) => <option key={m} value={m}>{m} minutes</option>)}</select>
      </label>
      <label className="field"><span>Where</span><input maxLength={200} value={location} placeholder="e.g. Principal's office" onChange={(e) => setLocation(e.target.value)} /></label>
      <label className="field"><span>Note for the people invited (optional; no details of the complaint)</span><input maxLength={400} value={note} onChange={(e) => setNote(e.target.value)} /></label>
      <div className="field"><span>Who</span>
        {people.length > 0 && <div className="chips">{people.map((p) => <span key={p.userId} className="chip">{p.name} <span className="caption">{p.role.toLowerCase()}</span> <Button kind="link" aria-label={`Remove ${p.name}`} onClick={() => setPeople(people.filter((x) => x.userId !== p.userId))}>×</Button></span>)}</div>}
        <div style={{ display: "flex", gap: 8 }}>
          <input aria-label="Name of a person to invite" placeholder="Type at least 2 letters of a name" value={q} maxLength={60} onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (q.trim().length >= 2) void find(); } }} />
          <Button onClick={find} disabled={q.trim().length < 2}>Find</Button>
        </div>
        {found && (found.length === 0 ? <span className="caption">No one by that name.</span> : (
          <ul className="pick-list">{found.filter((r) => !people.some((p) => p.userId === r.userId)).map((r) => (
            <li key={r.userId}><Button kind="link" onClick={() => { if (people.length < 20) setPeople([...people, r]); setFound(null); setQ(""); }}>{r.name}</Button> <span className="caption">{r.role.toLowerCase()}</span></li>
          ))}</ul>
        ))}
      </div>
      <Button kind="primary" onClick={save} disabled={busy || !when_ || location.trim().length < 2 || people.length === 0}>{busy ? "Sending…" : "Send invitations"}</Button>
      <ErrorNote error={err} />
    </details>
  );
}

function ComplaintList({ rows, onOpen }: { rows: Row[]; onOpen?: (id: string) => void }) {
  if (!rows.length) return <Empty>None.</Empty>;
  return (
    <div className="table-wrap"><table>
      <thead><tr><th>Filed</th><th>Category</th><th>Student</th><th>About</th><th>Status</th><th>Outcome</th>{onOpen && <th />}</tr></thead>
      <tbody>{rows.map((c) => (
        <tr key={String(c.id)}>
          <td>{when(c.filedAt)}</td><td>{String(c.category ?? "").replace(/_/g, " ").toLowerCase()}{c.mandatoryReport ? <> <span className="chip bad">POCSO: report to police</span></> : null}{c.aboutPrincipal ? <> <span className="chip warn">about principal</span></> : null}</td>
          <td>{String(c.studentName ?? "")}</td><td>{c.aboutName ? <>{String(c.aboutName)} <span className="caption">{String(c.aboutRole ?? "").toLowerCase()}</span></> : ""}</td><td><Chip value={String(c.status ?? "")} /></td><td>{String(c.outcomeNote ?? "")}</td>
          {onOpen && <td className="row-actions"><Button kind="link" onClick={() => onOpen(String(c.id))}>Open</Button></td>}
        </tr>))}</tbody>
    </table></div>
  );
}

function HandleComplaints() {
  const page = usePage();
  const can = useCan();
  const sum = useLoad<Row>("GET ~/complaints/summary");
  const list = useLoad<Row[]>("GET ~/complaints");
  const [open, setOpen] = useState<string | null>(null);
  const one = useLoad<Row>("GET ~/complaints/{complaint_id}", undefined, { complaint_id: open ?? undefined });
  const [err, setErr] = useState<unknown>(null);
  return (
    <Card title="Complaints to handle">
      {sum.data && (
        <div className="stats">
          {(["newLast24Hours", "open", "inProgress", "resolved", "total"] as const).map((k) => (
            <div className="stat" key={k}><div className="stat-value">{String(sum.data?.[k] ?? 0)}</div><div className="stat-label">{({ newLast24Hours: "New in 24 hours", open: "Open", inProgress: "In progress", resolved: "Resolved", total: "Total" })[k]}</div></div>
          ))}
        </div>
      )}
      {sum.data?.oldestPendingSince ? <div className="note warn">Oldest pending since {when(sum.data.oldestPendingSince)}.</div> : null}
      <ErrorNote error={list.error || sum.error} />
      {list.data && <ComplaintList rows={list.data} onOpen={setOpen} />}
      {open && (
        <Modal title="Complaint" onClose={() => setOpen(null)}>
          {one.loading ? <Spinner /> : one.data && (
            <>
              <dl className="kv">
                <dt>Filed</dt><dd>{when(one.data.filedAt)} by {String(one.data.filedByName ?? "")} ({String(one.data.filerRole ?? "").toLowerCase()})</dd>
                <dt>Student</dt><dd>{String(one.data.studentName ?? "—")}</dd>
                {one.data.aboutName ? <><dt>About</dt><dd>{String(one.data.aboutName)} ({String(one.data.aboutRole ?? "").toLowerCase()})</dd></> : null}
                <dt>Category</dt><dd>{String(one.data.category ?? "").replace(/_/g, " ").toLowerCase()}</dd>
                <dt>Status</dt><dd><Chip value={String(one.data.status ?? "")} /></dd>
              </dl>
              {one.data.mandatoryReport ? <div className="note bad">Sexual abuse: the law (POCSO section 19) requires a report to the police or Special Juvenile Police Unit. Record it under Child protection.</div> : null}
              <h4>What happened</h4><p style={{ whiteSpace: "pre-wrap" }}>{String(one.data.description ?? "")}</p>
              {one.data.resolvedByFiler ? <div className="note good">Closed by the person who filed it{one.data.filerNote ? <>: “{String(one.data.filerNote)}”</> : "."}</div> : null}
              {Array.isArray(one.data.meetings) && (one.data.meetings as Row[]).length > 0 && (
                <><h4>Meetings</h4><MeetingList rows={one.data.meetings as Row[]} onCancel={can("POST ~/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel") ? async (mid) => {
                  setErr(null);
                  try { await api("POST", fillPath(expand("~/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel"), { ...page.values, complaint_id: open, complaint_meeting_id: mid }), { body: {} }); one.reload(); } catch (e) { setErr(e); }
                } : undefined} /></>
              )}
              {one.data.status !== "RESOLVED" && can("POST ~/complaints/{complaint_id}/meetings") && <ScheduleMeeting complaintId={open} onDone={() => { one.reload(); page.bump(); }} />}
              {can("POST ~/complaints/{complaint_id}/status") ? <SchemaForm schema="ComplaintUpdateRequest" submitLabel="Update" initial={{ status: one.data.status, note: one.data.outcomeNote ?? "" }} onSubmit={async (v) => {
                setErr(null);
                try { await api("POST", fillPath(expand("~/complaints/{complaint_id}/status"), { ...page.values, complaint_id: open }), { body: v }); page.bump(); setOpen(null); } catch (e) { setErr(e); }
              }} /> : <p className="caption">The principal or a trustee acts on complaints; the platform administrator reads them.</p>}
              <ErrorNote error={err} />
            </>
          )}
        </Modal>
      )}
    </Card>
  );
}
