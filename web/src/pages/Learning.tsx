// Learning: the syllabus of each standard and three kinds of video course.
//   For everyone  (GENERAL)  first aid, fire safety… open to every student;
//                            the admin's courses reach every school.
//   Syllabus      (SYLLABUS) a standard's NCERT/board lessons, no enrolment.
//   Premium       (PREMIUM)  the student asks to enrol; the class teacher or
//                            the principal approves; then the fee is paid
//                            (₹10 unless the principal sets another price)
//                            before they can watch.
// Finishing every lesson of any course issues a certificate (PDF).
// The server decides who sees and plays what; these screens only show it.
// A video plays from a link signed for this user and lesson (two hours),
// never a public file address.
import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Award, BookOpen, CheckCircle2, Clock, FileText, IndianRupee, Lock, Play, Plus, Trash2, Upload, Video } from "lucide-react";
import { api, download, fillPath, newIdempotencyKey, upload } from "../api/client";
import { expand } from "../api/catalog";
import { IdPicker } from "../components/IdPicker";
import { Button, Card, Chip, Empty, ErrorNote, Modal, Note, Segmented, useToast } from "../components/ui";
import { choiceLabel, ENUMS } from "../enums";
import { usePage } from "../pageContext";
import { useSession } from "../session";
import { useCan, useLoad } from "./hooks";

type Lesson = {
  id: string; courseId: string; title: string; description?: string; position: number; source: string; status: string;
  durationSeconds: number; mimeType?: string; sizeBytes?: number; canPlay: boolean; positionSeconds?: number; completedAt?: string;
};
type Course = {
  id: string; kind: string; gradeLevel?: number; subjectId?: string; title: string; description?: string; status: string; createdAt: string;
  platform: boolean; gradeName?: string; subjectName?: string; createdByName?: string; videos: number; readyVideos: number; totalSeconds: number;
  access: string; enrolment?: { id: string; status: string; reason?: string; decidedAt?: string; amountPaise?: number; paidAt?: string; receiptNo?: string }; progress?: { done: number; total: number };
  canEdit: boolean; lessons?: Lesson[]; pricePaise?: number; payOnline?: boolean; certificateId?: string;
};
type Enrolment = {
  id: string; courseId: string; studentId: string; status: string; note?: string; reason?: string; decidedAt?: string; createdAt: string; studentName: string; courseTitle: string; gradeName?: string; decidedByName?: string;
  amountPaise?: number; paidAt?: string; receiptNo?: string; paymentMode?: string; paymentDue?: boolean; payOnline?: boolean;
};
type Certificate = { id: string; courseId: string; serial: string; studentName: string; courseTitle: string; kindName: string; gradeName?: string; lessons: number; completedAt: string };
type Syllabus = { id: string; gradeLevel: number; academicYear: string; subjectId?: string; title: string; content?: string; fileName?: string; fileSize?: number; createdAt: string; gradeName: string; subjectName?: string; hasFile: boolean };
type PlayLink = { videoId: string; source: string; url: string; expiresAt?: string; mimeType?: string; positionSeconds: number };

export const KIND_NAME: Record<string, string> = { GENERAL: "For everyone", SYLLABUS: "Syllabus", PREMIUM: "Premium" };
const KIND_HINT: Record<string, string> = {
  GENERAL: "Safety, first aid and life skills, open to every student.",
  SYLLABUS: "Lessons for one standard's syllabus. No enrolment needed.",
  PREMIUM: "Students ask to enrol; the class teacher or principal approves.",
};
const ACCESS: Record<string, [string, string]> = {
  OPEN: ["Open", "good"], VIEW: ["Open", "good"], STAFF: ["Staff view", "info"], ENROL: ["Enrol to watch", "warn"],
  REQUESTED: ["Waiting for approval", "warn"], PAYMENT_DUE: ["Fee to pay", "warn"], APPROVED: ["Enrolled", "good"], REJECTED: ["Not approved", "bad"], REVOKED: ["Enrolment withdrawn", "bad"],
};
const GRADES = ENUMS["*.gradeLevel"];
const NO_SUBJECT = "-";
const gradeName = (g?: number | string) => (g === undefined || g === null || g === "" ? "" : choiceLabel("gradeLevel", String(g)));
export function duration(sec?: number): string {
  if (!sec) return "";
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
  return h ? `${h} h ${m} min` : m ? `${m} min${s && m < 10 ? ` ${s} s` : ""}` : `${s} s`;
}
/** Paise to rupees: 1000 → "₹10", 1050 → "₹10.50". */
export const rupees = (p?: number) => (p === undefined ? "" : `₹${(p / 100).toLocaleString("en-IN", { minimumFractionDigits: p % 100 ? 2 : 0, maximumFractionDigits: 2 })}`);
const size = (b?: number) => (!b ? "" : b > 1 << 20 ? `${(b / (1 << 20)).toFixed(1)} MB` : `${Math.ceil(b / 1024)} KB`);

/** Paths for a school's courses or the admin's courses for every school. */
function useLearningPaths(platform: boolean) {
  const page = usePage();
  const base = platform ? "/v1/learning" : "~/learning";
  const path = (p: string, ids: Record<string, string> = {}) => fillPath(expand(base + p), { ...page.values, ...ids });
  const key = (method: string, p: string) => `${method} ${base}${p}`;
  return { base, path, key };
}

function Progress({ value, label }: { value: number; label?: string }) {
  const pct = Math.max(0, Math.min(100, Math.round(value * 100)));
  return (
    <div className="progress" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={label ?? "Progress"}>
      <span style={{ width: `${pct}%` }} />
    </div>
  );
}

function AccessChip({ access }: { access: string }) {
  const [text, tone] = ACCESS[access] ?? [access, "info"];
  return <span className={`chip ${tone}`}>{text}</span>;
}

// ------------------------------------------------------------ catalogue ---

/** The course shelf: what this person may see, and for staff, what they may make. */
export function LearningView({ platform = false }: { platform?: boolean }) {
  const [open, setOpen] = useState<string | null>(null);
  if (open) return <CourseDetail id={open} platform={platform} onBack={() => setOpen(null)} />;
  return <Catalogue platform={platform} onOpen={setOpen} />;
}

function Catalogue({ platform, onOpen }: { platform: boolean; onOpen: (id: string) => void }) {
  const s = useSession();
  const can = useCan();
  const { key, base } = useLearningPaths(platform);
  const learner = s.user?.role === "STUDENT" || s.user?.role === "PARENT";
  const [kind, setKind] = useState("");
  const [grade, setGrade] = useState("");
  const [subject, setSubject] = useState("");
  const list = useLoad<Course[]>(`GET ${base}/courses`, platform ? undefined : { kind: kind || undefined, gradeLevel: grade || undefined });
  const [making, setMaking] = useState(false);
  const mayMake = can(key("POST", "/courses"));
  const loaded = list.data ?? [];
  // The subject filter works on what the standard (and kind) filter
  // loaded, so it only offers subjects that have courses there.
  const subjects = [...new Map(loaded.filter((c) => c.subjectId).map((c) => [c.subjectId!, c.subjectName || "Subject"])).entries()]
    .sort((a, b) => a[1].localeCompare(b[1]));
  const general = loaded.some((c) => !c.subjectId);
  const shown = subject && (subject === NO_SUBJECT ? general : subjects.some(([id]) => id === subject)) ? subject : "";
  const rows = !shown ? loaded : loaded.filter((c) => (shown === NO_SUBJECT ? !c.subjectId : c.subjectId === shown));
  const subjectFilter = !platform && (subjects.length > 0 || general) && (
    <label className="field small"><span>Subject</span>
      <select aria-label="Subject" value={shown} onChange={(e) => setSubject(e.target.value)}>
        <option value="">All subjects</option>
        {subjects.map(([id, nm]) => <option key={id} value={id}>{nm}</option>)}
        {general && subjects.length > 0 && <option value={NO_SUBJECT}>No subject (safety, life skills)</option>}
      </select></label>
  );

  const shelves: [string, string, Course[]][] = learner
    ? [["GENERAL", "For everyone", rows.filter((c) => c.kind === "GENERAL")],
       ["SYLLABUS", s.user?.role === "PARENT" ? "Syllabus lessons" : "My syllabus", rows.filter((c) => c.kind === "SYLLABUS")],
       ["PREMIUM", "Premium courses", rows.filter((c) => c.kind === "PREMIUM")]]
    : [["", "", rows]];

  return (
    <div>
      {(mayMake || !learner) && !platform && (
        <div className="toolbar">
          <div className="filters">
            <label className="field small"><span>Kind</span>
              <select aria-label="Kind" value={kind} onChange={(e) => setKind(e.target.value)}>
                <option value="">All kinds</option>{Object.entries(KIND_NAME).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
              </select></label>
            <label className="field small"><span>Standard</span>
              <select aria-label="Standard" value={grade} onChange={(e) => setGrade(e.target.value)}>
                <option value="">All standards</option>{GRADES.map((g) => <option key={g} value={g}>{gradeName(g)}</option>)}
              </select></label>
            {subjectFilter}
          </div>
          <div className="grow" />
          {mayMake && <Button kind="primary" icon={Plus} onClick={() => setMaking(true)}>New course</Button>}
        </div>
      )}
      {learner && !mayMake && subjectFilter && <div className="toolbar"><div className="filters">{subjectFilter}</div></div>}
      {platform && mayMake && <div className="toolbar"><Note>Courses here are shown to every student of every school once published. Keep them general: safety, first aid, life skills.</Note><div className="grow" /><Button kind="primary" icon={Plus} onClick={() => setMaking(true)}>New course for every school</Button></div>}
      <ErrorNote error={list.error} />
      {list.loading && !list.data && <Card><div className="muted">Loading courses…</div></Card>}
      {list.data && shelves.filter(([, , cs]) => !shown || cs.length > 0).map(([k, title, cs]) => (
        <Card key={k || "all"} title={title || undefined} icon={title ? BookOpen : undefined}>
          {title && <p className="caption" style={{ marginTop: -6 }}>{KIND_HINT[k]}</p>}
          {cs.length === 0 ? <Empty icon={Video}>{learner ? "Nothing here yet." : "No course yet."}</Empty> : (
            <div className="course-grid">{cs.map((c) => <CourseCard key={c.id} c={c} onOpen={() => onOpen(c.id)} />)}</div>
          )}
        </Card>
      ))}
      {making && <CourseForm platform={platform} onClose={() => setMaking(false)} onSaved={(c) => { setMaking(false); onOpen(c.id); }} />}
    </div>
  );
}

function CourseCard({ c, onOpen }: { c: Course; onOpen: () => void }) {
  const done = c.progress ? c.progress.done / Math.max(1, c.progress.total) : 0;
  return (
    <button type="button" className={`course-card kind-${c.kind.toLowerCase()}`} onClick={onOpen} aria-label={`Open ${c.title}`}>
      <span className="course-art" aria-hidden><Video size={26} /></span>
      <span className="course-body">
        <span className="course-tags">
          <span className="chip">{KIND_NAME[c.kind] ?? c.kind}</span>
          {c.gradeName && <span className="chip">{c.gradeName}</span>}
          {c.platform && <span className="chip info">All schools</span>}
          {c.kind === "PREMIUM" ? <span className="chip warn price-tag">{rupees(c.pricePaise ?? 1000)}</span> : <span className="chip good">Free</span>}
          {c.certificateId && <span className="chip good">Certificate</span>}
          {c.status !== "PUBLISHED" && <Chip value={c.status} />}
        </span>
        <strong className="course-title">{c.title}</strong>
        <span className="caption">{[c.subjectName, `${c.readyVideos} lesson${c.readyVideos === 1 ? "" : "s"}`, duration(c.totalSeconds)].filter(Boolean).join(" · ")}</span>
        <span className="course-foot">
          <AccessChip access={c.access} />
          {c.progress && c.progress.total > 0 && <span className="course-prog"><Progress value={done} label={`${c.title} progress`} /><span className="caption">{c.progress.done}/{c.progress.total}</span></span>}
        </span>
      </span>
    </button>
  );
}

/** Make or change a course. A teacher makes syllabus or premium courses
 * for their own division's standard; the server checks it. */
function CourseForm({ platform, course, onClose, onSaved }: { platform: boolean; course?: Course; onClose: () => void; onSaved: (c: Course) => void }) {
  const s = useSession();
  const { path } = useLearningPaths(platform);
  const toast = useToast();
  const principal = s.user?.role === "PRINCIPAL";
  const kinds = platform ? ["GENERAL"] : principal ? ["GENERAL", "SYLLABUS", "PREMIUM"] : ["SYLLABUS", "PREMIUM"];
  const [kind, setKind] = useState(course?.kind ?? kinds[0]);
  const [grade, setGrade] = useState(course?.gradeLevel !== undefined ? String(course.gradeLevel) : "");
  const [subject, setSubject] = useState(course?.subjectId ?? "");
  const [title, setTitle] = useState(course?.title ?? "");
  const [desc, setDesc] = useState(course?.description ?? "");
  // Only the principal sets a premium course's price (₹10 by default).
  const [price, setPrice] = useState(String(((course?.pricePaise ?? 1000) / 100)));
  const mayPrice = principal && !platform && (course ? course.kind : kind) === "PREMIUM";
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(null);
    try {
      const body: Record<string, unknown> = { title: title.trim(), description: desc.trim() };
      if (!platform && kind !== "GENERAL") body.subjectId = subject || undefined;
      if (mayPrice) body.pricePaise = Math.round(Number(price) * 100);
      const c = course
        ? await api<Course>("PUT", path("/courses/{course_id}", { course_id: course.id }), { body })
        : await api<Course>("POST", path("/courses"), { body: { ...body, kind, gradeLevel: kind === "GENERAL" ? undefined : Number(grade) }, idempotencyKey: newIdempotencyKey() });
      toast(course ? "Course saved." : "Course made. Add its lessons next.");
      onSaved(c);
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title={course ? "Change course" : platform ? "New course for every school" : "New course"} onClose={onClose} side>
      <form className="form" onSubmit={save}>
        {!course && kinds.length > 1 && (
          <div className="field wide"><span>Kind of course</span>
            <div className="ticks" role="radiogroup" aria-label="Kind of course">
              {kinds.map((k) => <label key={k} className="tick"><input type="radio" name="kind" checked={kind === k} onChange={() => setKind(k)} /> <b>{KIND_NAME[k]}</b> <span className="caption">{KIND_HINT[k]}</span></label>)}
            </div></div>
        )}
        {!course && kind !== "GENERAL" && (
          <label className="field"><span>Standard<span className="req">*</span></span>
            <select aria-label="Standard" value={grade} onChange={(e) => setGrade(e.target.value)} required>
              <option value="">Choose…</option>{GRADES.map((g) => <option key={g} value={g}>{gradeName(g)}</option>)}
            </select></label>
        )}
        {!platform && kind !== "GENERAL" && <IdPicker param="subject_id" label="Subject (optional)" value={subject} onChange={(id) => setSubject(id)} />}
        <label className="field wide"><span>Title<span className="req">*</span></span><input aria-label="Title" value={title} onChange={(e) => setTitle(e.target.value)} minLength={3} maxLength={200} required placeholder={kind === "GENERAL" ? "Fire safety at school" : "Class 10 Science: Light"} /></label>
        {mayPrice && (
          <label className="field"><span>Price in rupees<span className="req">*</span></span>
            <input aria-label="Price in rupees" type="number" min={0} max={100000} step="0.5" inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} required />
            <span className="caption">Students pay this once approved. ₹10 unless you change it.</span></label>
        )}
        {!principal && !platform && (course ? course.kind : kind) === "PREMIUM" && <div className="field"><span>Price</span><div>{rupees(course?.pricePaise ?? 1000)} <span className="caption">(the principal sets it)</span></div></div>}
        <label className="field wide"><span>What students will learn</span><textarea aria-label="Description" rows={4} value={desc} maxLength={4000} onChange={(e) => setDesc(e.target.value)} /></label>
        {!course && <div className="field wide"><Note>The course starts as a draft that only staff see. Add lessons, then publish it.</Note></div>}
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>{busy ? "Saving…" : course ? "Save" : "Make course"}</Button></div>
      </form>
    </Modal>
  );
}

// --------------------------------------------------------------- course ---

function CourseDetail({ id, platform, onBack }: { id: string; platform: boolean; onBack: () => void }) {
  const can = useCan();
  const toast = useToast();
  const s = useSession();
  const { path, base } = useLearningPaths(platform);
  const one = useLoad<Course>(`GET ${base}/courses/{course_id}`, undefined, { course_id: id });
  const [playing, setPlaying] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const [adding, setAdding] = useState(false);
  const [enrolling, setEnrolling] = useState(false);
  const [paying, setPaying] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const c = one.data;
  const lessons = c?.lessons ?? [];
  useEffect(() => {
    if (!playing && lessons.length) {
      const next = lessons.find((l) => l.canPlay && !l.completedAt) ?? lessons.find((l) => l.canPlay);
      if (next) setPlaying(next.id);
    }
  }, [lessons, playing]);

  const setStatus = async (status: string) => {
    setErr(null);
    try { await api("PUT", path("/courses/{course_id}", { course_id: id }), { body: { status } }); toast(status === "PUBLISHED" ? "Published: students can see it now." : status === "ARCHIVED" ? "Archived." : "Moved back to draft."); one.reload(); }
    catch (x) { setErr(x); }
  };
  if (one.error) return <div><Button kind="link" onClick={onBack}>← All courses</Button><ErrorNote error={one.error} /></div>;
  if (!c) return <Card><div className="muted">Loading…</div></Card>;
  const mayEnrol = !platform && can("POST ~/learning/courses/{course_id}/enrolments") && ["ENROL", "REJECTED", "REVOKED"].includes(c.access);
  const current = lessons.find((l) => l.id === playing);
  const isStudent = s.user?.role === "STUDENT";

  return (
    <div>
      <Button kind="link" onClick={onBack}>← All courses</Button>
      <Card title={c.title} icon={BookOpen} actions={c.canEdit ? (
        <span className="split">
          <Button size="sm" onClick={() => setEditing(true)}>Change</Button>
          {c.status !== "PUBLISHED" && <Button size="sm" kind="primary" disabled={c.readyVideos === 0} title={c.readyVideos === 0 ? "Upload at least one lesson first" : undefined} onClick={() => setStatus("PUBLISHED")}>Publish</Button>}
          {c.status === "PUBLISHED" && <Button size="sm" onClick={() => setStatus("DRAFT")}>Unpublish</Button>}
          {c.status !== "ARCHIVED" && <Button size="sm" kind="ghost" onClick={() => setStatus("ARCHIVED")}>Archive</Button>}
        </span>) : undefined}>
        <div className="course-tags">
          <span className="chip">{KIND_NAME[c.kind]}</span>
          {c.gradeName && <span className="chip">{c.gradeName}</span>}
          {c.subjectName && <span className="chip">{c.subjectName}</span>}
          {c.platform && <span className="chip info">All schools</span>}
          {c.kind === "PREMIUM" ? <span className="chip warn price-tag">{rupees(c.pricePaise ?? 1000)}</span> : <span className="chip good">Free</span>}
          <Chip value={c.status} />
          <AccessChip access={c.access} />
        </div>
        {c.description && <p className="pre">{c.description}</p>}
        <p className="caption">{[`${c.readyVideos} lesson${c.readyVideos === 1 ? "" : "s"}`, duration(c.totalSeconds), c.createdByName && `by ${c.createdByName}`].filter(Boolean).join(" · ")}</p>
        {c.progress && c.progress.total > 0 && <div style={{ maxWidth: 360 }}><Progress value={c.progress.done / c.progress.total} /><span className="caption">{c.progress.done} of {c.progress.total} lessons done</span></div>}
        {c.access === "ENROL" && <Note tone="warn">This is a premium course ({rupees(c.pricePaise ?? 1000)}). Ask to enrol; your class teacher or the principal decides, then the fee is paid. {s.user?.role === "PARENT" ? "Your child asks from their own account." : ""}</Note>}
        {c.access === "PAYMENT_DUE" && <Note tone="warn">Approved. Pay {rupees(c.enrolment?.amountPaise ?? c.pricePaise)} to start watching. {c.payOnline ? "" : "Pay at the school office; the lessons open once it is recorded."}</Note>}
        {c.access === "REQUESTED" && <Note>Your request is waiting for the class teacher or the principal.</Note>}
        {c.access === "REJECTED" && <Note tone="bad">Not approved{c.enrolment?.reason ? `: ${c.enrolment.reason}` : "."} You may ask again.</Note>}
        {c.access === "REVOKED" && <Note tone="bad">Enrolment withdrawn{c.enrolment?.reason ? `: ${c.enrolment.reason}` : "."}</Note>}
        {c.access === "APPROVED" && <Note tone="good">You are enrolled. Every lesson is open to you.</Note>}
        {c.canEdit && c.status === "DRAFT" && <Note>Draft: only staff see this course. Publish it when its lessons are ready.</Note>}
        {c.access === "APPROVED" && c.enrolment?.receiptNo && <p className="caption">Paid {rupees(c.enrolment.amountPaise)} · receipt {c.enrolment.receiptNo}</p>}
        {mayEnrol && <Button kind="primary" onClick={() => setEnrolling(true)}>{c.access === "ENROL" ? "Ask to enrol" : "Ask again"}</Button>}
        {c.access === "PAYMENT_DUE" && c.payOnline && c.enrolment && can("POST ~/learning/enrolments/{enrolment_id}/pay") && <Button kind="primary" icon={IndianRupee} onClick={() => setPaying(true)}>Pay {rupees(c.enrolment.amountPaise ?? c.pricePaise)}</Button>}
        {c.certificateId && (
          <Note tone="good"><Award size={16} aria-hidden /> Course complete. <CertificateButton id={c.certificateId} name={c.title} onError={setErr} /></Note>
        )}
        <ErrorNote error={err} />
      </Card>

      <div className="course-layout">
        <Card title={current ? current.title : "Lesson"} icon={Play}>
          {current ? <Player key={current.id} lesson={current} platform={platform} report={isStudent} onProgress={() => one.reload()} /> : <Empty icon={Video}>{lessons.length ? "Choose a lesson." : "No lessons yet."}</Empty>}
          {current?.description && <p className="pre caption">{current.description}</p>}
        </Card>
        <Card title="Lessons" icon={Video} actions={c.canEdit ? <Button size="sm" icon={Plus} onClick={() => setAdding(true)}>Add lesson</Button> : undefined}>
          {lessons.length === 0 ? <Empty>No lessons yet.</Empty> : (
            <ol className="lesson-list">
              {lessons.map((l) => <LessonRow key={l.id} l={l} active={l.id === playing} course={c} platform={platform} onPlay={() => setPlaying(l.id)} onChange={() => one.reload()} />)}
            </ol>
          )}
        </Card>
      </div>
      {editing && <CourseForm platform={platform} course={c} onClose={() => setEditing(false)} onSaved={() => { setEditing(false); one.reload(); }} />}
      {adding && <LessonForm platform={platform} course={c} onClose={() => setAdding(false)} onSaved={() => { setAdding(false); one.reload(); }} />}
      {enrolling && <EnrolForm course={c} onClose={() => setEnrolling(false)} onDone={() => { setEnrolling(false); one.reload(); }} />}
      {paying && c.enrolment && <PayForm enrolmentId={c.enrolment.id} title={c.title} amount={c.enrolment.amountPaise ?? c.pricePaise ?? 0}
        onClose={() => setPaying(false)} onDone={() => { setPaying(false); toast("Paid. Every lesson is open now."); one.reload(); }} />}
    </div>
  );
}

function LessonRow({ l, active, course, platform, onPlay, onChange }: { l: Lesson; active: boolean; course: Course; platform: boolean; onPlay: () => void; onChange: () => void }) {
  const { path } = useLearningPaths(platform);
  const toast = useToast();
  const [editing, setEditing] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const remove = async () => {
    if (!window.confirm(`Delete the lesson "${l.title}" and its video? Students' progress on it is removed too.`)) return;
    try { await api("DELETE", path("/videos/{video_id}", { video_id: l.id })); toast("Lesson deleted."); onChange(); } catch (x) { setErr(x); }
  };
  return (
    <li className={`lesson ${active ? "active" : ""}`}>
      <button type="button" className="lesson-main" onClick={onPlay} disabled={!l.canPlay || l.status !== "READY"} aria-current={active ? "true" : undefined}>
        <span className="lesson-ic" aria-hidden>{l.completedAt ? <CheckCircle2 size={18} /> : !l.canPlay ? <Lock size={16} /> : <Play size={16} />}</span>
        <span className="lesson-text">
          <span>{l.position}. {l.title}</span>
          <span className="caption">
            {l.status !== "READY" ? "Video not uploaded yet" : [l.source === "YOUTUBE" ? "YouTube" : "", duration(l.durationSeconds), l.completedAt ? "Done" : l.positionSeconds ? `Stopped at ${duration(l.positionSeconds)}` : ""].filter(Boolean).join(" · ")}
          </span>
        </span>
      </button>
      {course.canEdit && (
        <span className="lesson-actions">
          {l.source !== "YOUTUBE" && <UploadButton platform={platform} lesson={l} onDone={onChange} />}
          <Button size="sm" kind="link" onClick={() => setEditing(true)}>Change</Button>
          <Button size="sm" kind="link" icon={Trash2} aria-label={`Delete ${l.title}`} onClick={remove} />
        </span>
      )}
      <ErrorNote error={err} />
      {editing && <LessonForm platform={platform} course={course} lesson={l} onClose={() => setEditing(false)} onSaved={() => { setEditing(false); onChange(); }} />}
    </li>
  );
}

/** Read a video file's length in the browser, so the lesson shows it. */
function videoLength(file: File): Promise<number> {
  return new Promise((resolve) => {
    const v = document.createElement("video");
    const url = URL.createObjectURL(file);
    v.preload = "metadata";
    v.onloadedmetadata = () => { resolve(Number.isFinite(v.duration) ? Math.round(v.duration) : 0); URL.revokeObjectURL(url); };
    v.onerror = () => { resolve(0); URL.revokeObjectURL(url); };
    v.src = url;
  });
}

function UploadButton({ platform, lesson, onDone }: { platform: boolean; lesson: Lesson; onDone: () => void }) {
  const { path } = useLearningPaths(platform);
  const toast = useToast();
  const input = useRef<HTMLInputElement>(null);
  const [p, setP] = useState<number | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const abort = useRef<AbortController | null>(null);
  const send = async (file: File) => {
    setErr(null); setP(0);
    abort.current = new AbortController();
    try {
      const secs = await videoLength(file);
      await upload(path("/videos/{video_id}/file", { video_id: lesson.id }), file, setP, abort.current.signal);
      if (secs > 0) await api("PUT", path("/videos/{video_id}", { video_id: lesson.id }), { body: { durationSeconds: secs } });
      toast("Video uploaded.");
      onDone();
    } catch (x) { setErr(x); } finally { setP(null); }
  };
  return (
    <span className="upload">
      <input ref={input} type="file" accept="video/mp4,video/webm" hidden aria-label={`Video file for ${lesson.title}`} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) void send(f); }} />
      {p === null
        ? <Button size="sm" kind={lesson.status === "READY" ? "link" : "primary"} icon={Upload} onClick={() => input.current?.click()}>{lesson.status === "READY" ? "Replace video" : "Upload video"}</Button>
        : <span className="upload-prog"><Progress value={p} label="Upload progress" /><span className="caption">{Math.round(p * 100)}%</span><Button size="sm" kind="link" onClick={() => abort.current?.abort()}>Stop</Button></span>}
      <ErrorNote error={err} />
    </span>
  );
}

function LessonForm({ platform, course, lesson, onClose, onSaved }: { platform: boolean; course: Course; lesson?: Lesson; onClose: () => void; onSaved: () => void }) {
  const { path } = useLearningPaths(platform);
  const toast = useToast();
  const [title, setTitle] = useState(lesson?.title ?? "");
  const [desc, setDesc] = useState(lesson?.description ?? "");
  const [pos, setPos] = useState(lesson ? String(lesson.position) : "");
  const [how, setHow] = useState<"UPLOAD" | "YOUTUBE">("UPLOAD");
  const [yt, setYt] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [p, setP] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const premium = course.kind === "PREMIUM";
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(null);
    try {
      const body: Record<string, unknown> = { title: title.trim(), description: desc.trim(), position: pos ? Number(pos) : undefined };
      if (lesson) {
        await api("PUT", path("/videos/{video_id}", { video_id: lesson.id }), { body });
      } else {
        if (how === "YOUTUBE") body.youtubeUrl = yt.trim();
        const made = await api<Lesson>("POST", path("/courses/{course_id}/videos", { course_id: course.id }), { body, idempotencyKey: newIdempotencyKey() });
        if (how === "UPLOAD" && file) {
          setP(0);
          const secs = await videoLength(file);
          await upload(path("/videos/{video_id}/file", { video_id: made.id }), file, setP);
          if (secs > 0) await api("PUT", path("/videos/{video_id}", { video_id: made.id }), { body: { durationSeconds: secs } });
        }
      }
      toast(lesson ? "Lesson saved." : "Lesson added.");
      onSaved();
    } catch (x) { setErr(x); } finally { setBusy(false); setP(null); }
  };
  return (
    <Modal title={lesson ? "Change lesson" : "Add a lesson"} subtitle={course.title} onClose={onClose} side>
      <form className="form" onSubmit={save}>
        <label className="field wide"><span>Lesson title<span className="req">*</span></span><input aria-label="Lesson title" value={title} onChange={(e) => setTitle(e.target.value)} minLength={3} maxLength={200} required /></label>
        <label className="field"><span>Order in the course</span><input aria-label="Order" type="number" min={1} value={pos} onChange={(e) => setPos(e.target.value)} placeholder="At the end" /></label>
        <label className="field wide"><span>About this lesson</span><textarea aria-label="About this lesson" rows={3} value={desc} maxLength={4000} onChange={(e) => setDesc(e.target.value)} /></label>
        {!lesson && (
          <>
            <div className="field wide"><span>The video</span>
              <Segmented label="Where the video comes from" value={how} onChange={setHow} options={premium ? [["UPLOAD", "Upload a file"]] : [["UPLOAD", "Upload a file"], ["YOUTUBE", "YouTube link"]]} />
            </div>
            {how === "UPLOAD" ? (
              <label className="field wide"><span>Video file (MP4 or WebM)</span>
                <input type="file" accept="video/mp4,video/webm" aria-label="Video file" onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
                {file && <span className="caption">{file.name} · {size(file.size)}</span>}
              </label>
            ) : (
              <label className="field wide"><span>YouTube link<span className="req">*</span></span><input aria-label="YouTube link" type="url" value={yt} onChange={(e) => setYt(e.target.value)} placeholder="https://www.youtube.com/watch?v=…" required /></label>
            )}
            {premium && <div className="field wide"><Note>Premium lessons are uploaded, not linked: anyone with a YouTube link could watch without enrolling.</Note></div>}
            {how === "UPLOAD" && !file && <div className="field wide"><Note>You can add the lesson now and upload its video later.</Note></div>}
          </>
        )}
        {p !== null && <div className="field wide"><Progress value={p} label="Upload progress" /><span className="caption">Uploading… {Math.round(p * 100)}%. Keep this page open.</span></div>}
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose} disabled={busy}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>{busy ? "Saving…" : lesson ? "Save" : "Add lesson"}</Button></div>
      </form>
    </Modal>
  );
}

/** Plays one lesson: an uploaded video from its signed link, or a YouTube
 * lesson in the privacy-enhanced player. A student's place is saved. */
function Player({ lesson, platform, report, onProgress }: { lesson: Lesson; platform: boolean; report: boolean; onProgress: () => void }) {
  const { path } = useLearningPaths(platform);
  const [link, setLink] = useState<PlayLink | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const video = useRef<HTMLVideoElement>(null);
  const last = useRef(0);
  const done = useRef(!!lesson.completedAt);
  const get = async () => {
    setErr(null);
    try { setLink(await api<PlayLink>("POST", path("/videos/{video_id}/play", { video_id: lesson.id }), { body: {} })); } catch (x) { setErr(x); }
  };
  useEffect(() => { void get(); /* eslint-disable-next-line react-hooks/exhaustive-deps */ }, [lesson.id]);

  const save = async (completed = false) => {
    if (!report || !video.current) return;
    const at = Math.floor(video.current.currentTime);
    if (!completed && Math.abs(at - last.current) < 10) return;
    last.current = at;
    try {
      const r = await api<{ completedAt?: string }>("POST", path("/videos/{video_id}/progress", { video_id: lesson.id }), { body: { positionSeconds: at, completed: completed || undefined } });
      if (r?.completedAt && !done.current) { done.current = true; onProgress(); }
    } catch { /* saving the place is best effort */ }
  };
  useEffect(() => () => { void save(); /* eslint-disable-next-line react-hooks/exhaustive-deps */ }, []);

  if (err) return <ErrorNote error={err} />;
  if (!link) return <div className="player-box muted">Loading the video…</div>;
  if (link.source === "YOUTUBE") {
    return (
      <div className="player-box">
        <iframe src={link.url} title={lesson.title} allow="accelerometer; encrypted-media; gyroscope; picture-in-picture; fullscreen" referrerPolicy="strict-origin-when-cross-origin" allowFullScreen />
      </div>
    );
  }
  return (
    <div className="player-box">
      <video ref={video} src={link.url} controls controlsList="nodownload" disablePictureInPicture={false} playsInline preload="metadata"
        onContextMenu={(e) => e.preventDefault()}
        onLoadedMetadata={(e) => { if (link.positionSeconds && link.positionSeconds < e.currentTarget.duration - 5) e.currentTarget.currentTime = link.positionSeconds; }}
        onTimeUpdate={() => void save()} onPause={() => void save()} onEnded={() => void save(true)}
        onError={() => { if (link.expiresAt && Date.parse(link.expiresAt) < Date.now() + 60_000) void get(); }} />
      {report && <p className="caption"><Clock size={12} aria-hidden /> Your place is saved as you watch. A lesson counts as done at 90%.</p>}
    </div>
  );
}

function EnrolForm({ course, onClose, onDone }: { course: Course; onClose: () => void; onDone: () => void }) {
  const page = usePage();
  const toast = useToast();
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const send = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(null);
    try {
      await api("POST", fillPath(expand("~/learning/courses/{course_id}/enrolments"), { ...page.values, course_id: course.id }), { body: { note: note.trim() || undefined }, idempotencyKey: newIdempotencyKey() });
      toast("Request sent to your class teacher and the principal.");
      onDone();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title="Ask to enrol" subtitle={course.title} onClose={onClose}>
      <form className="form" onSubmit={send}>
        <label className="field wide"><span>Why you would like to join (optional)</span><textarea aria-label="Note" rows={3} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} /></label>
        <div className="field wide"><Note>Your class teacher and the principal are told. You can watch once one of them approves.</Note></div>
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>{busy ? "Sending…" : "Send request"}</Button></div>
      </form>
    </Modal>
  );
}

/** Download one completion certificate (PDF). */
function CertificateButton({ id, name, onError }: { id: string; name: string; onError: (e: unknown) => void }) {
  const page = usePage();
  const file = `certificate-${name.replace(/[^A-Za-z0-9]+/g, "-").replace(/^-|-$/g, "").toLowerCase() || "course"}.pdf`;
  return <Button size="sm" kind="link" icon={Award} onClick={() => void download(fillPath(expand("~/learning/certificates/{certificate_id}/pdf"), { ...page.values, certificate_id: id }), file).catch(onError)}>Download certificate</Button>;
}

/** The student or a parent pays an approved premium course online (only
 * when the school has a payment gateway; otherwise at the office). */
function PayForm({ enrolmentId, title, amount, onClose, onDone }: { enrolmentId: string; title: string; amount: number; onClose: () => void; onDone: () => void }) {
  const page = usePage();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const pay = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(null);
    try {
      await api("POST", fillPath(expand("~/learning/enrolments/{enrolment_id}/pay"), { ...page.values, enrolment_id: enrolmentId }), { body: {}, idempotencyKey: newIdempotencyKey() });
      onDone();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title={`Pay ${rupees(amount)}`} subtitle={title} onClose={onClose}>
      <form className="form" onSubmit={pay}>
        <div className="field wide"><Note>You pay once. The lessons open as soon as the payment goes through, and a receipt number is shown here.</Note></div>
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>{busy ? "Paying…" : `Pay ${rupees(amount)}`}</Button></div>
      </form>
    </Modal>
  );
}

/** The principal or the accountant records a fee paid at the office. */
function RecordPaymentForm({ e, onClose, onDone }: { e: Enrolment; onClose: () => void; onDone: () => void }) {
  const page = usePage();
  const [mode, setMode] = useState("CASH");
  const [ref, setRef] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const send = async (ev: FormEvent) => {
    ev.preventDefault();
    setBusy(true); setErr(null);
    try {
      await api("POST", fillPath(expand("~/learning/enrolments/{enrolment_id}/payment"), { ...page.values, enrolment_id: e.id }), { body: { mode, reference: ref.trim() || undefined }, idempotencyKey: newIdempotencyKey() });
      onDone();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title={`Record ${rupees(e.amountPaise)} paid`} subtitle={`${e.studentName} · ${e.courseTitle}`} onClose={onClose}>
      <form className="form" onSubmit={send}>
        <label className="field"><span>Paid by<span className="req">*</span></span>
          <select aria-label="Paid by" value={mode} onChange={(x) => setMode(x.target.value)}>
            {ENUMS["LearningRecordPaymentRequest.mode"].map((m) => <option key={m} value={m}>{choiceLabel("mode", m)}</option>)}
          </select></label>
        {mode !== "CASH" && <label className="field"><span>Reference<span className="req">*</span></span><input aria-label="Reference" value={ref} maxLength={100} onChange={(x) => setRef(x.target.value)} required placeholder="UPI or cheque number" /></label>}
        <div className="field wide"><Note>A receipt number is made, the student and parents are told, and the lessons open.</Note></div>
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>{busy ? "Saving…" : "Record payment"}</Button></div>
      </form>
    </Modal>
  );
}

// ---------------------------------------------------------- enrolments ---

const ENROL_FILTERS: [string, string][] = [["REQUESTED", "Waiting"], ["PAYMENT_DUE", "Fee to pay"], ["PAID", "Paid"], ["APPROVED", "Approved"], ["REJECTED", "Not approved"], ["REVOKED", "Withdrawn"], ["", "All"]];

export function EnrolmentsView() {
  const can = useCan();
  const page = usePage();
  const toast = useToast();
  const s = useSession();
  const [status, setStatus] = useState(s.user?.role === "ACCOUNTANT" ? "PAYMENT_DUE" : "REQUESTED");
  const list = useLoad<Enrolment[]>("GET ~/learning/enrolments", { status: status || undefined });
  const [deciding, setDeciding] = useState<{ e: Enrolment; action: "approve" | "reject" | "revoke" } | null>(null);
  const mayDecide = can("POST ~/learning/enrolments/{enrolment_id}/approve");
  const mayRecord = can("POST ~/learning/enrolments/{enrolment_id}/payment");
  const [recording, setRecording] = useState<Enrolment | null>(null);
  const quickApprove = async (e: Enrolment) => {
    try { await api("POST", fillPath(expand("~/learning/enrolments/{enrolment_id}/approve"), { ...page.values, enrolment_id: e.id }), { body: {} }); toast(`Approved: ${e.studentName} pays the fee, then watches ${e.courseTitle}.`); list.reload(); }
    catch (x) { toast(x instanceof Error ? x.message : "Could not approve."); }
  };
  return (
    <Card title="Premium course enrolments" icon={BookOpen}>
      <Segmented label="Show" value={status} onChange={setStatus} options={ENROL_FILTERS} />
      <ErrorNote error={list.error} />
      {list.data && (list.data.length === 0 ? <Empty>{status === "REQUESTED" ? "No request is waiting." : status === "PAYMENT_DUE" ? "No fee is waiting to be paid." : "None."}</Empty> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Student</th><th>Course</th><th>Standard</th><th>Asked on</th><th>Status</th><th>Fee</th>{(mayDecide || mayRecord) && <th><span className="sr-only">Actions</span></th>}</tr></thead>
          <tbody>{list.data.map((e) => (
            <tr key={e.id}>
              <td>{e.studentName}{e.note && <div className="caption">“{e.note}”</div>}</td>
              <td>{e.courseTitle}</td>
              <td>{e.gradeName}</td>
              <td>{e.createdAt.slice(0, 10)}</td>
              <td><Chip value={e.status} />{e.reason && <div className="caption">{e.reason}</div>}{e.decidedByName && <div className="caption">by {e.decidedByName}</div>}</td>
              <td>{e.paidAt ? <>{rupees(e.amountPaise)} paid<div className="caption">{e.receiptNo}</div></> : e.paymentDue ? <span className="chip warn">{rupees(e.amountPaise)} due</span> : e.status === "REQUESTED" ? <span className="caption">After approval</span> : ""}</td>
              {(mayDecide || mayRecord) && <td className="row-actions">
                {mayRecord && e.paymentDue && <Button size="sm" kind="primary" icon={IndianRupee} onClick={() => setRecording(e)}>Record payment</Button>}
                {mayDecide && e.status === "REQUESTED" && <><Button size="sm" kind="primary" onClick={() => void quickApprove(e)}>Approve</Button><Button size="sm" onClick={() => setDeciding({ e, action: "reject" })}>Refuse</Button></>}
                {mayDecide && e.status === "APPROVED" && <Button size="sm" kind="ghost" onClick={() => setDeciding({ e, action: "revoke" })}>Withdraw</Button>}
              </td>}
            </tr>
          ))}</tbody>
        </table></div>
      ))}
      {deciding && <DecideForm {...deciding} onClose={() => setDeciding(null)} onDone={() => { setDeciding(null); list.reload(); }} />}
      {recording && <RecordPaymentForm e={recording} onClose={() => setRecording(null)} onDone={() => { toast(`Payment recorded: ${recording.studentName} can watch ${recording.courseTitle}.`); setRecording(null); list.reload(); }} />}
    </Card>
  );
}

function DecideForm({ e, action, onClose, onDone }: { e: Enrolment; action: "approve" | "reject" | "revoke"; onClose: () => void; onDone: () => void }) {
  const page = usePage();
  const toast = useToast();
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const send = async (ev: FormEvent) => {
    ev.preventDefault();
    setBusy(true); setErr(null);
    try {
      await api("POST", fillPath(expand(`~/learning/enrolments/{enrolment_id}/${action}`), { ...page.values, enrolment_id: e.id }), { body: { reason: reason.trim() || undefined } });
      toast(action === "revoke" ? "Enrolment withdrawn; playback stops now." : "Request refused.");
      onDone();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title={action === "revoke" ? "Withdraw enrolment" : "Refuse request"} subtitle={`${e.studentName} · ${e.courseTitle}`} onClose={onClose}>
      <form className="form" onSubmit={send}>
        <label className="field wide"><span>Reason (shown to the student)</span><textarea aria-label="Reason" rows={3} maxLength={500} value={reason} onChange={(x) => setReason(x.target.value)} /></label>
        {action === "revoke" && <div className="field wide"><Note tone="warn">The student stops being able to watch at once, even a video already open.</Note></div>}
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="danger" type="submit" disabled={busy}>{action === "revoke" ? "Withdraw" : "Refuse"}</Button></div>
      </form>
    </Modal>
  );
}

// ------------------------------------------------------------ progress ---

/** One student's courses and how far they are (for them, their parents
 * and their teachers). */
export function LearningProgressView() {
  const list = useLoad<Course[]>("GET ~/students/{student_id}/learning");
  const certs = useLoad<Certificate[]>("GET ~/students/{student_id}/certificates");
  const [err, setErr] = useState<unknown>(null);
  if (!list.ready) return <Card><Empty>Choose a student.</Empty></Card>;
  const rows = list.data ?? [];
  const started = rows.filter((c) => c.progress && c.progress.done > 0);
  return (
    <Card title="Learning progress" icon={BookOpen}>
      <ErrorNote error={list.error} />
      {list.data && (rows.length === 0 ? <Empty>No course for this student yet.</Empty> : (
        <>
          <p className="caption">{started.length} of {rows.length} courses started.</p>
          <div className="table-wrap"><table>
            <thead><tr><th>Course</th><th>Kind</th><th>Access</th><th>Lessons done</th></tr></thead>
            <tbody>{rows.map((c) => (
              <tr key={c.id}>
                <td>{c.title}<div className="caption">{[c.gradeName, c.subjectName].filter(Boolean).join(" · ")}</div></td>
                <td>{KIND_NAME[c.kind]}</td>
                <td><AccessChip access={c.access} /></td>
                <td style={{ minWidth: 180 }}>{c.progress && c.progress.total > 0 ? <><Progress value={c.progress.done / c.progress.total} label={`${c.title} progress`} /><span className="caption">{c.progress.done} of {c.progress.total}</span></> : <span className="caption">No lessons yet</span>}</td>
              </tr>
            ))}</tbody>
          </table></div>
        </>
      ))}
      <h3 className="section-title"><Award size={16} aria-hidden /> Certificates</h3>
      <ErrorNote error={certs.error ?? err} />
      {certs.data && (certs.data.length === 0 ? <p className="caption">No course finished yet. A certificate is issued when every lesson of a course is watched to the end.</p> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Course</th><th>Completed on</th><th>Certificate no.</th><th><span className="sr-only">Download</span></th></tr></thead>
          <tbody>{certs.data.map((x) => (
            <tr key={x.id}>
              <td>{x.courseTitle}<div className="caption">{[x.kindName, x.gradeName, `${x.lessons} lesson${x.lessons === 1 ? "" : "s"}`].filter(Boolean).join(" · ")}</div></td>
              <td>{new Date(x.completedAt).toLocaleDateString("en-IN", { day: "numeric", month: "long", year: "numeric", timeZone: "Asia/Kolkata" })}</td>
              <td><code>{x.serial}</code></td>
              <td><CertificateButton id={x.id} name={x.courseTitle} onError={setErr} /></td>
            </tr>
          ))}</tbody>
        </table></div>
      ))}
    </Card>
  );
}

// ------------------------------------------------------------ syllabus ---

/** The syllabus of each standard: the principal publishes it; teachers read
 * every standard, a student their own, a parent their children's. */
export function SyllabusView() {
  const can = useCan();
  const s = useSession();
  const [grade, setGrade] = useState("");
  const list = useLoad<Syllabus[]>("GET ~/syllabi", { gradeLevel: grade || undefined });
  const [editing, setEditing] = useState<Syllabus | "new" | null>(null);
  const mayWrite = can("POST ~/syllabi");
  const staff = !["STUDENT", "PARENT"].includes(s.user?.role ?? "");
  const groups = useMemo(() => {
    const m = new Map<string, Syllabus[]>();
    for (const x of list.data ?? []) m.set(x.gradeName, [...(m.get(x.gradeName) ?? []), x]);
    return [...m.entries()];
  }, [list.data]);
  return (
    <div>
      <div className="toolbar">
        {staff && <label className="field small"><span>Standard</span>
          <select aria-label="Standard" value={grade} onChange={(e) => setGrade(e.target.value)}>
            <option value="">All standards</option>{GRADES.map((g) => <option key={g} value={g}>{gradeName(g)}</option>)}
          </select></label>}
        <div className="grow" />
        {mayWrite && <Button kind="primary" icon={Plus} onClick={() => setEditing("new")}>Publish a syllabus</Button>}
      </div>
      <ErrorNote error={list.error} />
      {list.data && groups.length === 0 && <Card><Empty icon={FileText}>{mayWrite ? "No syllabus yet. Publish one for each standard." : "No syllabus has been published yet."}</Empty></Card>}
      {groups.map(([g, xs]) => (
        <Card key={g} title={g} icon={FileText}>
          {xs.map((x) => <SyllabusItem key={x.id} x={x} mayWrite={mayWrite} onEdit={() => setEditing(x)} onChange={() => list.reload()} />)}
        </Card>
      ))}
      {editing && <SyllabusForm syllabus={editing === "new" ? undefined : editing} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); list.reload(); }} />}
    </div>
  );
}

function SyllabusItem({ x, mayWrite, onEdit, onChange }: { x: Syllabus; mayWrite: boolean; onEdit: () => void; onChange: () => void }) {
  const page = usePage();
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [p, setP] = useState<number | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const filePath = fillPath(expand("~/syllabi/{syllabus_id}/file"), { ...page.values, syllabus_id: x.id });
  const openPdf = async () => {
    setErr(null);
    // A new tab, opened before the download so pop-up blockers allow it.
    const w = window.open("", "_blank");
    try {
      const res = await api<Response>("GET", filePath, { raw: true });
      const url = URL.createObjectURL(await res.blob());
      if (w) w.location.href = url; else window.location.href = url;
      setTimeout(() => URL.revokeObjectURL(url), 60_000);
    } catch (e) { w?.close(); setErr(e); }
  };
  const remove = async () => {
    if (!window.confirm(`Remove "${x.title}" (${x.gradeName})? Students and parents will no longer see it.`)) return;
    try { await api("DELETE", fillPath(expand("~/syllabi/{syllabus_id}"), { ...page.values, syllabus_id: x.id })); toast("Syllabus removed."); onChange(); } catch (e) { setErr(e); }
  };
  const sendPdf = async (f: File) => {
    setErr(null); setP(0);
    try { await upload(filePath, f, setP); toast("PDF attached."); onChange(); } catch (e) { setErr(e); } finally { setP(null); }
  };
  return (
    <div className="syllabus">
      <div className="syllabus-head">
        <div>
          <strong>{x.title}</strong>
          <div className="caption">{[x.subjectName, x.academicYear, x.hasFile && x.fileName ? `PDF: ${x.fileName}${x.fileSize ? ` (${size(x.fileSize)})` : ""}` : ""].filter(Boolean).join(" · ")}</div>
        </div>
        <span className="split">
          {x.content && <Button size="sm" kind="link" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide" : "Read"}</Button>}
          {x.hasFile && <Button size="sm" kind="link" icon={FileText} onClick={() => void openPdf()}>Open PDF</Button>}
          {x.hasFile && <Button size="sm" kind="link" onClick={() => void download(filePath, x.fileName || "syllabus.pdf").catch(setErr)}>Download</Button>}
          {mayWrite && <>
            <input ref={input} type="file" accept="application/pdf" hidden aria-label={`PDF for ${x.title}`} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) void sendPdf(f); }} />
            <Button size="sm" kind="link" icon={Upload} onClick={() => input.current?.click()}>{x.hasFile ? "Replace PDF" : "Attach PDF"}</Button>
            <Button size="sm" kind="link" onClick={onEdit}>Change</Button>
            <Button size="sm" kind="link" icon={Trash2} aria-label={`Remove ${x.title}`} onClick={() => void remove()} />
          </>}
        </span>
      </div>
      {p !== null && <Progress value={p} label="Upload progress" />}
      {open && x.content && <div className="pre syllabus-text">{x.content}</div>}
      <ErrorNote error={err} />
    </div>
  );
}

function SyllabusForm({ syllabus, onClose, onSaved }: { syllabus?: Syllabus; onClose: () => void; onSaved: () => void }) {
  const page = usePage();
  const toast = useToast();
  const [grade, setGrade] = useState(syllabus ? String(syllabus.gradeLevel) : "");
  const [year, setYear] = useState(syllabus?.academicYear ?? "");
  const [subject, setSubject] = useState(syllabus?.subjectId ?? "");
  const [title, setTitle] = useState(syllabus?.title ?? "");
  const [content, setContent] = useState(syllabus?.content ?? "");
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(null);
    try {
      const body = { gradeLevel: Number(grade), academicYear: year, subjectId: subject || undefined, title: title.trim(), content: content.trim() };
      const x = syllabus
        ? await api<Syllabus>("PUT", fillPath(expand("~/syllabi/{syllabus_id}"), { ...page.values, syllabus_id: syllabus.id }), { body })
        : await api<Syllabus>("POST", fillPath(expand("~/syllabi"), page.values), { body, idempotencyKey: newIdempotencyKey() });
      if (file) await upload(fillPath(expand("~/syllabi/{syllabus_id}/file"), { ...page.values, syllabus_id: x.id }), file);
      toast("Syllabus saved.");
      onSaved();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title={syllabus ? "Change syllabus" : "Publish a syllabus"} onClose={onClose} side>
      <form className="form" onSubmit={save}>
        <label className="field"><span>Standard<span className="req">*</span></span>
          <select aria-label="Standard" value={grade} onChange={(e) => setGrade(e.target.value)} required>
            <option value="">Choose…</option>{GRADES.map((g) => <option key={g} value={g}>{gradeName(g)}</option>)}
          </select></label>
        <IdPicker param="year_name" label="Academic year" value={year} onChange={(v) => setYear(v)} />
        <IdPicker param="subject_id" label="Subject (optional: leave empty for the whole standard)" value={subject} onChange={(v) => setSubject(v)} />
        <label className="field wide"><span>Title<span className="req">*</span></span><input aria-label="Title" value={title} minLength={3} maxLength={200} required onChange={(e) => setTitle(e.target.value)} placeholder="Class 7 Mathematics (NCERT)" /></label>
        <label className="field wide"><span>Units and topics</span><textarea aria-label="Units and topics" rows={8} maxLength={20000} value={content} onChange={(e) => setContent(e.target.value)} placeholder={"Unit 1: Integers\nUnit 2: Fractions and decimals\n…"} /></label>
        <label className="field wide"><span>{syllabus?.hasFile ? "Replace the PDF (optional)" : "PDF (optional, up to 20 MB)"}</span><input type="file" accept="application/pdf" aria-label="PDF" onChange={(e) => setFile(e.target.files?.[0] ?? null)} /></label>
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="primary" type="submit" disabled={busy || !year}>{busy ? "Saving…" : "Save"}</Button></div>
      </form>
    </Modal>
  );
}

/** For the admin: courses shown to every school. */
export function PlatformLearningView() {
  return <LearningView platform />;
}

