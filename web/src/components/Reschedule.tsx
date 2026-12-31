// Reschedule a parent-teacher meeting: a new date, start and end time,
// slot length, mode and place, and a reason the families are told. The
// server moves every family's slot, asks them to confirm again and writes
// the old and new time to the audit log.
import { useState, type FormEvent } from "react";
import { CalendarClock } from "lucide-react";
import { api, fillPath } from "../api/client";
import { expand } from "../api/catalog";
import { usePage } from "../pageContext";
import type { Row } from "../pickers";
import { Button, ErrorNote, Modal, Note, useToast } from "./ui";

const IST = 5.5 * 3600_000;
/** "2026-12-22T04:30:00Z" -> { date: "2026-12-22", time: "10:00" } in IST. */
export function istParts(iso: unknown): { date: string; time: string } {
  const t = Date.parse(String(iso ?? ""));
  if (Number.isNaN(t)) return { date: "", time: "" };
  const s = new Date(t + IST).toISOString();
  return { date: s.slice(0, 10), time: s.slice(11, 16) };
}
/** An IST date and time as RFC 3339. */
export const istISO = (date: string, time: string) => `${date}T${time}:00+05:30`;

export function RescheduleButton({ row, id, onDone }: { row: Row; id: string; onDone?: () => void }) {
  const [open, setOpen] = useState(false);
  if (String(row.status ?? "SCHEDULED") !== "SCHEDULED") return null;
  return (
    <>
      <Button kind="link" size="sm" icon={CalendarClock} onClick={() => setOpen(true)} aria-label={`Reschedule ${String(row.title ?? "meeting")}`}>Reschedule</Button>
      {open && <RescheduleDialog row={row} id={id} onClose={() => setOpen(false)} onDone={onDone} />}
    </>
  );
}

export function RescheduleDialog({ row, id, onClose, onDone }: { row: Row; id: string; onClose: () => void; onDone?: () => void }) {
  const page = usePage();
  const toast = useToast();
  const s0 = istParts(row.startsAt), e0 = istParts(row.endsAt);
  const [date, setDate] = useState(s0.date);
  const [start, setStart] = useState(s0.time);
  const [end, setEnd] = useState(e0.time);
  const [slot, setSlot] = useState(String(row.slotMinutes ?? 15));
  const [mode, setMode] = useState(String(row.mode ?? "IN_PERSON"));
  const [location, setLocation] = useState(String(row.location ?? ""));
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const today = istParts(new Date().toISOString()).date;
  const problem = !date || !start || !end ? "Choose the date, the start time and the end time."
    : end <= start ? "The end time must be after the start time."
    : date < today ? "Choose today or a later date."
    : !(slot !== "" && Number(slot) >= 0 && Number(slot) <= 120) ? "Each family's slot is 0 to 120 minutes (0: everyone at the same time)."
    : mode !== "PHONE" && !location.trim() ? (mode === "ONLINE" ? "Give the meeting link." : "Give the place.") : "";
  const same = date === s0.date && start === s0.time && end === e0.time && slot === String(row.slotMinutes ?? 15) && mode === String(row.mode ?? "") && location === String(row.location ?? "");

  const save = async (ev: FormEvent) => {
    ev.preventDefault();
    if (problem) return setErr(new Error(problem));
    setBusy(true); setErr(null);
    try {
      await api("PUT", fillPath(expand("~/meetings/{meeting_id}"), { ...page.values, meeting_id: id }), {
        body: { startsAt: istISO(date, start), endsAt: istISO(date, end), slotMinutes: Number(slot), mode, location: location.trim(), reason: reason.trim() || undefined },
      });
      page.bump();
      toast("Meeting rescheduled. Families have been told.");
      onDone?.();
      onClose();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };

  return (
    <Modal title="Reschedule meeting" subtitle={String(row.title ?? "")} onClose={onClose} side>
      <form className="form" onSubmit={save}>
        <div className="field wide"><Note>Now: {s0.date} · {s0.time} to {e0.time} IST{row.location ? ` · ${String(row.location)}` : ""}</Note></div>
        <label className="field"><span>New date</span><input type="date" aria-label="New date" min={today} value={date} onChange={(e) => setDate(e.target.value)} required /></label>
        <label className="field"><span>Mode</span>
          <select aria-label="Mode" value={mode} onChange={(e) => setMode(e.target.value)}>
            <option value="IN_PERSON">In person</option><option value="ONLINE">Online</option><option value="PHONE">Phone call</option>
          </select></label>
        <label className="field"><span>Start time (IST)</span><input type="time" aria-label="Start time" value={start} onChange={(e) => setStart(e.target.value)} required /></label>
        <label className="field"><span>End time (IST)</span><input type="time" aria-label="End time" value={end} onChange={(e) => setEnd(e.target.value)} required /></label>
        <label className="field"><span>Slot for each family (minutes, 0: all together)</span><input type="number" min={0} max={120} aria-label="Slot minutes" value={slot} onChange={(e) => setSlot(e.target.value)} /></label>
        <label className="field"><span>{mode === "ONLINE" ? "Meeting link" : mode === "PHONE" ? "Note for the call (optional)" : "Place"}</span>
          <input aria-label="Place" value={location} onChange={(e) => setLocation(e.target.value)} maxLength={300} /></label>
        <label className="field wide"><span>Reason (told to the families)</span>
          <textarea rows={3} aria-label="Reason" value={reason} maxLength={500} placeholder="For example: the class teacher is on exam duty that day." onChange={(e) => setReason(e.target.value)} /></label>
        <div className="field wide"><Note tone="warn">Every invited family gets the new time and their new slot, and is asked to confirm again. Earlier answers are cleared. The change is kept in the audit log.</Note></div>
        {(err || (problem && !same)) && <div className="field wide">{err ? <ErrorNote error={err} /> : <Note tone="bad">{problem}</Note>}</div>}
        <div className="form-actions">
          <Button kind="ghost" onClick={onClose}>Cancel</Button>
          <Button kind="primary" type="submit" disabled={busy || !!problem || same}>{busy ? "Saving…" : "Reschedule and tell families"}</Button>
        </div>
      </form>
    </Modal>
  );
}
