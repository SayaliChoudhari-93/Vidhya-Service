// Learning: the syllabus of each standard and four kinds of video course.
//   For everyone  (GENERAL)     first aid, fire safety… open to every student
//                               and staff member; the admin's reach every school.
//   Syllabus      (SYLLABUS)    a standard's lessons, made by the school, free.
//   Premium       (PREMIUM)     from the platform: free for every student of a
//                               school while it has the Premium package.
//   Premium Pro   (PREMIUM_PRO) from the platform, paid by the family to the
//                               company: the student enrols, the student or a
//                               parent pays by UPI and gives the reference, the
//                               platform admin approves, then it plays. The
//                               school's staff never see any of it.
// Finishing every lesson of any course issues a certificate (PDF).
// The server decides who sees and plays what; these screens only show it.
// A video plays from a link signed for this user and lesson (two hours),
// never a public file address.
import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Award, BookOpen, CheckCircle2, Clock, Copy, FileText, IndianRupee, Lock, Play, Plus, Sparkles, Trash2, Upload, Video } from "lucide-react";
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
/** How to pay a Premium Pro fee: the company's UPI ID and a upi:// link. */
type ProPayment = { amountPaise: number; amount: string; upiId?: string; payee?: string; link?: string; demo?: boolean; ready: boolean };
type Course = {
  id: string; kind: string; gradeLevel?: number; gradeLevels?: number[]; subjectId?: string; title: string; description?: string; status: string; createdAt: string;
  platform: boolean; gradeName?: string; subjectName?: string; createdByName?: string; videos: number; readyVideos: number; totalSeconds: number;
  access: string; enrolment?: { id: string; status: string; reason?: string; decidedAt?: string; amountPaise?: number; paymentRef?: string; paymentSubmittedAt?: string };
  progress?: { done: number; total: number }; canEdit: boolean; lessons?: Lesson[]; pricePaise?: number; payment?: ProPayment; certificateId?: string;
};
/** A former school paid-course enrolment (history only). */
type Enrolment = {
  id: string; courseId: string; studentId: string; status: string; note?: string; reason?: string; decidedAt?: string; createdAt: string; studentName: string; courseTitle: string; gradeName?: string; decidedByName?: string;
  amountPaise?: number; paidAt?: string; receiptNo?: string; paymentMode?: string;
};
/** A Premium Pro enrolment, as the student, a parent or the admin sees it. */
type ProEnrolment = {
  id: string; courseId: string; studentId: string; schoolId: string; status: string; note?: string; reason?: string; amountPaise: number; amount: string;
  paymentMode?: string; paymentRef?: string; paymentSubmittedAt?: string; decidedAt?: string; decidedByName?: string; createdAt: string; updatedAt: string;
  studentName: string; schoolName?: string; gradeName?: string; courseTitle: string; payment?: ProPayment;
};
/** A plan of the Premium package at the school's price (listPricePaise: the
 * price list's, to show a concession). */
type Plan = { years: number; pricePaise: number; price: string; listPricePaise: number; listPrice: string; discounted: boolean };
/** A school's order for the Premium package. */
type PackageOrder = {
  id: string; schoolId: string; years: number; amountPaise: number; listPricePaise: number; status: string; note?: string; reason?: string;
  paymentMode?: string; paymentRef?: string; paymentSubmittedAt?: string; decidedAt?: string; createdAt: string; updatedAt: string;
  schoolName?: string; orderedByName?: string; decidedByName?: string; startsOn?: string; endsOn?: string; payment?: ProPayment;
};
type Package = {
  schoolId: string; schoolName?: string; until?: string; active: boolean; note?: string; updatedAt?: string;
  plans?: Plan[]; ownPrices?: boolean; priceReason?: string; openOrder?: PackageOrder;
};
type Certificate = { id: string; courseId: string; serial: string; studentName: string; courseTitle: string; kindName: string; gradeName?: string; lessons: number; completedAt: string };
type Syllabus = { id: string; gradeLevel: number; academicYear: string; subjectId?: string; title: string; content?: string; fileName?: string; fileSize?: number; createdAt: string; gradeName: string; subjectName?: string; hasFile: boolean };
type PlayLink = { videoId: string; source: string; url: string; expiresAt?: string; mimeType?: string; positionSeconds: number };

export const KIND_NAME: Record<string, string> = { GENERAL: "For everyone", SYLLABUS: "Syllabus", PREMIUM: "Premium", PREMIUM_PRO: "Premium Pro" };
const KIND_HINT: Record<string, string> = {
  GENERAL: "Safety, first aid and life skills, open to every student and staff member.",
  SYLLABUS: "Lessons for one standard's syllabus. Free, no enrolment needed.",
  PREMIUM: "From Vidhya: free for every student while the school has the Premium package.",
  PREMIUM_PRO: "Paid courses from Vidhya: enrol, pay the fee, and watch once Vidhya approves.",
};
const PRO = "PREMIUM_PRO";
const ACCESS: Record<string, [string, string]> = {
  OPEN: ["Open", "good"], STAFF: ["Staff view", "info"], VIEW: ["Your child enrols", "info"], ENROL: ["Enrol to watch", "warn"],
  AWAITING_PAYMENT: ["Fee to pay", "warn"], PAYMENT_SUBMITTED: ["Waiting for approval", "warn"], APPROVED: ["Enrolled", "good"],
  REJECTED: ["Not approved", "bad"], REVOKED: ["Enrolment withdrawn", "bad"],
};
const PRO_STATUS: Record<string, [string, string]> = {
  AWAITING_PAYMENT: ["Fee to pay", "warn"], PAYMENT_SUBMITTED: ["Paid, waiting for approval", "warn"], APPROVED: ["Approved", "good"],
  REJECTED: ["Not approved", "bad"], REVOKED: ["Withdrawn", "bad"],
};
const ORDER_STATUS: Record<string, [string, string]> = {
  AWAITING_PAYMENT: ["To pay", "warn"], PAYMENT_SUBMITTED: ["Paid, waiting for approval", "warn"], APPROVED: ["Approved", "good"],
  REJECTED: ["Not approved", "bad"], CANCELLED: ["Cancelled", ""],
};
const yearsLabel = (n: number) => (n === 1 ? "1 year" : `${n} years`);
/** A UPI transaction reference (UTR): 6 to 40 letters, digits or dashes. */
const REF_PATTERN = "[A-Za-z0-9\\- ]{6,48}";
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
const day = (iso?: string) => (iso ? new Date(iso.length === 10 ? iso + "T00:00:00+05:30" : iso).toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric", timeZone: "Asia/Kolkata" }) : "");
/** Premium Pro routes carry no school: the school never sees them. */
const proPath = (p: string, ids: Record<string, string>) => fillPath("/v1/learning/pro" + p, ids);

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
function ProStatus({ status }: { status: string }) {
  const [text, tone] = PRO_STATUS[status] ?? [status, "info"];
  return <span className={`chip ${tone}`}>{text}</span>;
}
function PriceTag({ c }: { c: Course }) {
  if (c.kind === PRO) return <span className="chip warn price-tag">{rupees(c.pricePaise)}</span>;
  if (c.kind === "PREMIUM") return <span className="chip info">With the Premium package</span>;
  return <span className="chip good">Free</span>;
}

// ------------------------------------------------------------ catalogue ---

/** The course shelf: what this person may see, and for staff, what they may make. */
export function LearningView({ platform = false }: { platform?: boolean }) {
  const [open, setOpen] = useState<string | null>(null);
  if (open) return <CourseDetail id={open} platform={platform} onBack={() => setOpen(null)} />;
  return <Catalogue platform={platform} onOpen={setOpen} />;
}

/** The school's Premium package, for its principal (and the admin). */
function PackageNote() {
  const can = useCan();
  const pkg = useLoad<Package>("GET ~/premium-package");
  if (!can("GET ~/premium-package") || !pkg.data) return null;
  const p = pkg.data;
  return p.active
    ? <Note tone="good">Premium package: every student watches Vidhya's premium courses free until {day(p.until)}.</Note>
    : <Note>No Premium package{p.until ? ` (it ended on ${day(p.until)})` : ""}. With it, every student watches Vidhya's premium courses free: order it under the Premium package tab.</Note>;
}

function Catalogue({ platform, onOpen }: { platform: boolean; onOpen: (id: string) => void }) {
  const s = useSession();
  const can = useCan();
  const { key, base } = useLearningPaths(platform);
  const role = s.user?.role;
  const learner = role === "STUDENT" || role === "PARENT";
  const [kind, setKind] = useState("");
  const [grade, setGrade] = useState("");
  const [subject, setSubject] = useState("");
  // Staff filter on the server; a student or parent loads what they may
  // see (their own standard and every one below it) and filters here, so
  // the Standard list offers only the standards they have courses of.
  const list = useLoad<Course[]>(`GET ${base}/courses`, platform || learner ? undefined : { kind: kind || undefined, gradeLevel: grade || undefined });
  const [making, setMaking] = useState(false);
  const mayMake = can(key("POST", "/courses"));
  const all = list.data ?? [];
  // A course for several standards counts under each of them. The list
  // stops at the highest standard a course starts at, which is never above
  // the learner's own (the server shows nothing that starts higher).
  const top = Math.max(-Infinity, ...all.map((c) => c.gradeLevel).filter((g): g is number => g != null));
  const tagsOf = (c: Course) => c.gradeLevels ?? (c.gradeLevel != null ? [c.gradeLevel] : []);
  const learnerGrades = [...new Set(all.flatMap(tagsOf))].filter((g) => g <= top).sort((a, b) => a - b);
  const gradeShown = learner && grade && !learnerGrades.includes(Number(grade)) ? "" : grade;
  const loaded = learner && gradeShown ? all.filter((c) => tagsOf(c).includes(Number(gradeShown))) : all;
  // The subject filter works by subject name, so a school's English and
  // the platform's English courses sit together; it offers only subjects
  // that have courses in what the standard (and kind) filter left.
  const subjectKey = (c: Course) => (c.subjectName || "").trim().toLowerCase();
  const subjects = [...new Map(loaded.filter(subjectKey).map((c) => [subjectKey(c), c.subjectName!.trim()])).entries()]
    .sort((a, b) => a[1].localeCompare(b[1]));
  const general = loaded.some((c) => !subjectKey(c));
  const shown = subject && (subject === NO_SUBJECT ? general : subjects.some(([id]) => id === subject)) ? subject : "";
  const rows = !shown ? loaded : loaded.filter((c) => (shown === NO_SUBJECT ? !subjectKey(c) : subjectKey(c) === shown));
  const subjectFilter = (subjects.length > 0 || general) && (
    <label className="field small"><span>Subject</span>
      <select aria-label="Subject" value={shown} onChange={(e) => setSubject(e.target.value)}>
        <option value="">All subjects</option>
        {subjects.map(([id, nm]) => <option key={id} value={id}>{nm}</option>)}
        {general && subjects.length > 0 && <option value={NO_SUBJECT}>No subject (safety, life skills)</option>}
      </select></label>
  );
  const learnerGradeFilter = learner && learnerGrades.length > 0 && (
    <label className="field small"><span>Standard</span>
      <select aria-label="Standard" value={gradeShown} onChange={(e) => setGrade(e.target.value)}>
        <option value="">All my standards</option>{learnerGrades.map((g) => <option key={g} value={g}>{gradeName(g)}</option>)}
      </select></label>
  );
  // The school's staff never see Premium Pro (the admin does).
  const kinds = Object.entries(KIND_NAME).filter(([k]) => k !== PRO || learner || role === "ADMIN");
  const premium = rows.filter((c) => c.kind === "PREMIUM");
  const shelves: [string, string, Course[]][] = learner
    ? [["GENERAL", "For everyone", rows.filter((c) => c.kind === "GENERAL")],
       ["SYLLABUS", role === "PARENT" ? "Syllabus lessons" : "My syllabus", rows.filter((c) => c.kind === "SYLLABUS")],
       ...(premium.length ? [["PREMIUM", "Premium courses", premium] as [string, string, Course[]]] : []),
       [PRO, "Premium Pro", rows.filter((c) => c.kind === PRO)]]
    : platform
      ? [["GENERAL", "For everyone (every school)", rows.filter((c) => c.kind === "GENERAL")],
         ["PREMIUM", "Premium (schools with the package)", rows.filter((c) => c.kind === "PREMIUM")],
         [PRO, "Premium Pro (paid by the family)", rows.filter((c) => c.kind === PRO)]]
      : [["", "", rows]];

  return (
    <div>
      {(mayMake || !learner) && !platform && (
        <div className="toolbar">
          <div className="filters">
            <label className="field small"><span>Kind</span>
              <select aria-label="Kind" value={kind} onChange={(e) => setKind(e.target.value)}>
                <option value="">All kinds</option>{kinds.map(([k, v]) => <option key={k} value={k}>{v}</option>)}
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
      {!platform && !learner && <PackageNote />}
      {learner && !mayMake && (learnerGradeFilter || subjectFilter) && <div className="toolbar"><div className="filters">{learnerGradeFilter}{subjectFilter}</div></div>}
      {platform && subjectFilter && <div className="toolbar"><div className="filters">{subjectFilter}</div></div>}
      {platform && mayMake && <div className="toolbar"><Note>Published courses here reach every school: For everyone, to all; Premium, to schools with the Premium package; Premium Pro, to students who pay for it.</Note><div className="grow" /><Button kind="primary" icon={Plus} onClick={() => setMaking(true)}>New course</Button></div>}
      <ErrorNote error={list.error} />
      {list.loading && !list.data && <Card><div className="muted">Loading courses…</div></Card>}
      {list.data && shelves.filter(([, , cs]) => !shown || cs.length > 0).map(([k, title, cs]) => (
        <Card key={k || "all"} title={title || undefined} icon={title ? (k === PRO ? Sparkles : BookOpen) : undefined}>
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
    <button type="button" className={`course-card kind-${c.kind.toLowerCase().replace("_", "-")}`} onClick={onOpen} aria-label={`Open ${c.title}`}>
      <span className="course-art" aria-hidden>{c.kind === PRO ? <Sparkles size={26} /> : <Video size={26} />}</span>
      <span className="course-body">
        <span className="course-tags">
          <span className="chip">{KIND_NAME[c.kind] ?? c.kind}</span>
          {c.gradeName && <span className="chip">{c.gradeName}</span>}
          {c.platform && c.kind === "GENERAL" && <span className="chip info">All schools</span>}
          <PriceTag c={c} />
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

/** Make or change a course. A school makes free GENERAL and SYLLABUS
 * courses (a teacher, syllabus ones for their own division's standard);
 * the platform admin makes GENERAL, PREMIUM and PREMIUM_PRO ones, and
 * sets a Premium Pro course's fee. The server checks it all. */
/** Subjects offered for a platform course; any other name may be typed. */
const PLATFORM_SUBJECTS = ["English", "Hindi", "Marathi", "Mathematics", "Science", "Physics", "Chemistry", "Biology", "Social studies", "History", "Geography", "Computer science", "General knowledge", "Art", "Music"];

function CourseForm({ platform, course, onClose, onSaved }: { platform: boolean; course?: Course; onClose: () => void; onSaved: (c: Course) => void }) {
  const s = useSession();
  const { path } = useLearningPaths(platform);
  const toast = useToast();
  const principal = s.user?.role === "PRINCIPAL";
  const kinds = platform ? ["GENERAL", "PREMIUM", PRO] : principal ? ["GENERAL", "SYLLABUS"] : ["SYLLABUS"];
  const [kind, setKind] = useState(course?.kind ?? kinds[0]);
  const [grades, setGrades] = useState<number[]>(course?.gradeLevels ?? (course?.gradeLevel !== undefined ? [course.gradeLevel] : []));
  const [subject, setSubject] = useState(course?.subjectId ?? "");
  const [subjectName, setSubjectName] = useState(platform ? course?.subjectName ?? "" : "");
  const [title, setTitle] = useState(course?.title ?? "");
  const [desc, setDesc] = useState(course?.description ?? "");
  const [price, setPrice] = useState(course?.pricePaise ? String(course.pricePaise / 100) : "");
  const k = course ? course.kind : kind;
  const mayPrice = platform && k === PRO;
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(null);
    try {
      const body: Record<string, unknown> = { title: title.trim(), description: desc.trim() };
      if (!platform && k === "SYLLABUS") body.subjectId = subject || undefined;
      if (platform && (subjectName.trim() || course?.subjectName)) body.subjectName = subjectName.trim();
      if (mayPrice) body.pricePaise = Math.round(Number(price) * 100);
      if (course && k !== "GENERAL") body.gradeLevels = grades;
      const c = course
        ? await api<Course>("PUT", path("/courses/{course_id}", { course_id: course.id }), { body })
        : await api<Course>("POST", path("/courses"), { body: { ...body, kind, gradeLevels: kind === "GENERAL" ? undefined : grades }, idempotencyKey: newIdempotencyKey() });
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
              {kinds.map((x) => <label key={x} className="tick"><input type="radio" name="kind" checked={kind === x} onChange={() => setKind(x)} /> <b>{KIND_NAME[x]}</b> <span className="caption">{KIND_HINT[x]}</span></label>)}
            </div></div>
        )}
        {k !== "GENERAL" && (
          <div className="field wide"><span>Standards{k === "SYLLABUS" && <span className="req">*</span>}</span>
            <div className="ticks" role="group" aria-label="Standards">
              {GRADES.map((g) => <label key={g} className="tick"><input type="checkbox" aria-label={gradeName(g)} checked={grades.includes(Number(g))}
                onChange={(e) => setGrades((xs) => e.target.checked ? [...xs, Number(g)].sort((a, b) => a - b) : xs.filter((x) => x !== Number(g)))} /> {gradeName(g)}</label>)}
            </div>
            <span className="caption">{grades.length === 0
              ? (k === "SYLLABUS" ? "Tick one or more standards." : "None ticked: every standard sees it.")
              : `Students of ${gradeName(Math.min(...grades))} and every higher standard see it.`}</span></div>
        )}
        {!platform && k === "SYLLABUS" && <IdPicker param="subject_id" label="Subject (optional)" value={subject} onChange={(id) => setSubject(id)} />}
        {platform && (
          <label className="field"><span>Subject (optional)</span>
            <input aria-label="Subject" list="platform-subjects" value={subjectName} onChange={(e) => setSubjectName(e.target.value)} maxLength={60} placeholder="English" />
            <datalist id="platform-subjects">{PLATFORM_SUBJECTS.map((x) => <option key={x} value={x} />)}</datalist>
            <span className="caption">Students filter by subject; this matches a school's subject of the same name.</span></label>
        )}
        <label className="field wide"><span>Title<span className="req">*</span></span><input aria-label="Title" value={title} onChange={(e) => setTitle(e.target.value)} minLength={3} maxLength={200} required placeholder={k === "GENERAL" ? "Fire safety at school" : k === PRO ? "AI and robotics" : "Class 10 Science: Light"} /></label>
        {mayPrice && (
          <label className="field"><span>Fee in rupees<span className="req">*</span></span>
            <input aria-label="Fee in rupees" type="number" min={1} max={100000} step="1" inputMode="numeric" value={price} onChange={(e) => setPrice(e.target.value)} required />
            <span className="caption">The family pays this to Vidhya. A change applies to new enrolments only.</span></label>
        )}
        <label className="field wide"><span>What students will learn</span><textarea aria-label="Description" rows={4} value={desc} maxLength={4000} onChange={(e) => setDesc(e.target.value)} /></label>
        {!course && <div className="field wide"><Note>The course starts as a draft that only {platform ? "you see" : "staff see"}. Add lessons, then publish it.</Note></div>}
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
  const enrol = async () => {
    setErr(null);
    try {
      await api("POST", proPath("/courses/{course_id}/enrolments", { course_id: id }), { body: {}, idempotencyKey: newIdempotencyKey() });
      toast("Enrolled. Pay the fee next.");
      one.reload();
    } catch (x) { setErr(x); }
  };
  if (one.error) return <div><Button kind="link" onClick={onBack}>← All courses</Button><ErrorNote error={one.error} /></div>;
  if (!c) return <Card><div className="muted">Loading…</div></Card>;
  const pro = c.kind === PRO;
  const mayEnrol = !platform && pro && can("POST /v1/learning/pro/courses/{course_id}/enrolments") && ["ENROL", "REJECTED", "REVOKED"].includes(c.access);
  const current = lessons.find((l) => l.id === playing);
  const isStudent = s.user?.role === "STUDENT";

  return (
    <div>
      <Button kind="link" onClick={onBack}>← All courses</Button>
      <Card title={c.title} icon={pro ? Sparkles : BookOpen} actions={c.canEdit ? (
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
          {c.platform && c.kind === "GENERAL" && <span className="chip info">All schools</span>}
          <PriceTag c={c} />
          <Chip value={c.status} />
          <AccessChip access={c.access} />
        </div>
        {c.description && <p className="pre">{c.description}</p>}
        <p className="caption">{[`${c.readyVideos} lesson${c.readyVideos === 1 ? "" : "s"}`, duration(c.totalSeconds), c.createdByName && `by ${c.createdByName}`].filter(Boolean).join(" · ")}</p>
        {c.progress && c.progress.total > 0 && <div style={{ maxWidth: 360 }}><Progress value={c.progress.done / c.progress.total} /><span className="caption">{c.progress.done} of {c.progress.total} lessons done</span></div>}
        {c.access === "ENROL" && <Note tone="warn">A Premium Pro course from Vidhya: {rupees(c.pricePaise)}. Enrol, pay the fee by UPI, and the lessons open once Vidhya confirms the payment. Your school is not involved.</Note>}
        {c.access === "VIEW" && <Note>A Premium Pro course from Vidhya ({rupees(c.pricePaise)}). Your child enrols from their own account; you can then pay for them under Learning → Courses and videos → Premium Pro.</Note>}
        {c.access === "PAYMENT_SUBMITTED" && <Note>Paid{c.enrolment?.paymentRef ? ` (reference ${c.enrolment.paymentRef})` : ""}. Vidhya checks the payment and approves; the lessons open then, and you are told.</Note>}
        {c.access === "REJECTED" && <Note tone="bad">Not approved{c.enrolment?.reason ? `: ${c.enrolment.reason}` : "."} You may enrol again.</Note>}
        {c.access === "REVOKED" && <Note tone="bad">Enrolment withdrawn{c.enrolment?.reason ? `: ${c.enrolment.reason}` : "."}</Note>}
        {c.access === "APPROVED" && <Note tone="good">You are enrolled. Every lesson is open to you.</Note>}
        {c.canEdit && c.status === "DRAFT" && <Note>Draft: only {c.platform ? "the platform admin sees" : "staff see"} this course. Publish it when its lessons are ready.</Note>}
        {mayEnrol && <Button kind="primary" icon={IndianRupee} onClick={() => void enrol()}>{c.access === "ENROL" ? `Enrol for ${rupees(c.pricePaise)}` : "Enrol again"}</Button>}
        {c.access === "AWAITING_PAYMENT" && c.enrolment && c.payment && (
          <PaymentBox enrolmentId={c.enrolment.id} payment={c.payment} title={c.title} onDone={() => one.reload()} />
        )}
        {c.certificateId && (
          <Note tone="good"><Award size={16} aria-hidden /> Course complete. <CertificateButton id={c.certificateId} name={c.title} onError={setErr} /></Note>
        )}
        <ErrorNote error={err} />
      </Card>

      <div className="course-layout">
        <Card title={current ? current.title : "Lesson"} icon={Play}>
          {current ? <Player key={current.id} lesson={current} platform={platform} pro={pro && !platform} report={isStudent} onProgress={() => one.reload()} /> : <Empty icon={Video}>{lessons.length ? "Choose a lesson." : "No lessons yet."}</Empty>}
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
    </div>
  );
}

/** Pay a Premium Pro fee: the amount, the company's UPI ID (and a link that
 * opens a UPI app), then the UPI transaction reference. Vidhya checks it
 * and approves. With the demo gateway a test payment needs no reference. */
function PaymentBox({ enrolmentId, payUrl, payment, title, what = "course", onDone }: { enrolmentId?: string; payUrl?: string; payment: ProPayment; title: string; what?: "course" | "package"; onDone: () => void }) {
  const toast = useToast();
  const [ref, setRef] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const send = async (reference: string) => {
    setBusy(true); setErr(null);
    try {
      const url = payUrl ?? proPath("/enrolments/{enrolment_id}/payment", { enrolment_id: enrolmentId ?? "" });
      await api("POST", url, { body: { reference: reference || undefined }, idempotencyKey: newIdempotencyKey() });
      toast(what === "package" ? "Thank you. Vidhya checks the payment and switches the package on." : "Thank you. Vidhya checks the payment and opens the course.");
      onDone();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  const submit = (e: FormEvent) => { e.preventDefault(); void send(ref.trim()); };
  const copy = () => { if (payment.upiId) void navigator.clipboard?.writeText(payment.upiId).then(() => toast("UPI ID copied.")); };
  if (!payment.ready) return <Note tone="warn">Payments for {what === "package" ? "the Premium package" : "Premium Pro courses"} are not set up yet. Please try again later.</Note>;
  return (
    <div className="pay-box" aria-label={`Pay for ${title}`}>
      <h3 className="section-title"><IndianRupee size={16} aria-hidden /> Pay {rupees(payment.amountPaise)} to Vidhya</h3>
      {payment.upiId && (
        <ol className="steps">
          <li>Pay <b>{rupees(payment.amountPaise)}</b> by UPI to <code>{payment.upiId}</code>{payment.payee ? <> ({payment.payee})</> : null}{" "}
            <Button size="sm" kind="link" icon={Copy} onClick={copy} aria-label="Copy the UPI ID">Copy</Button>
            {payment.link && <> or <a href={payment.link} className="btn link sm">open a UPI app</a></>}</li>
          <li>Type the 12-digit UPI transaction reference (UTR) from your UPI app below.</li>
          <li>Vidhya checks the payment and {what === "package" ? "switches the package on for every student" : "opens the course"}. You are told in the app.</li>
        </ol>
      )}
      {payment.upiId && (
        <form className="form" onSubmit={submit}>
          <label className="field"><span>UPI transaction reference<span className="req">*</span></span>
            <input aria-label="UPI transaction reference" value={ref} onChange={(e) => setRef(e.target.value)} required pattern={REF_PATTERN} inputMode="numeric" autoComplete="off" maxLength={48} placeholder="412345678901" /></label>
          <div className="form-actions"><Button kind="primary" type="submit" disabled={busy}>{busy ? "Sending…" : "I have paid"}</Button></div>
        </form>
      )}
      {payment.demo && (
        <p className="caption">Test server: <Button size="sm" kind="link" disabled={busy} onClick={() => void send("")}>make a test payment</Button> (no money moves; Vidhya still approves).</p>
      )}
      <ErrorNote error={err} />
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
  const premium = course.kind === "PREMIUM" || course.kind === PRO;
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
            {premium && <div className="field wide"><Note>Premium lessons are uploaded, not linked: anyone with a YouTube link could watch without access.</Note></div>}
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
 * lesson in the privacy-enhanced player. A student's place is saved. A
 * Premium Pro lesson plays through its own routes, outside the school. */
function Player({ lesson, platform, pro, report, onProgress }: { lesson: Lesson; platform: boolean; pro: boolean; report: boolean; onProgress: () => void }) {
  const { path } = useLearningPaths(platform);
  const at = (p: string) => (pro ? proPath(p, { video_id: lesson.id }) : path(p, { video_id: lesson.id }));
  const [link, setLink] = useState<PlayLink | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const video = useRef<HTMLVideoElement>(null);
  const last = useRef(0);
  const done = useRef(!!lesson.completedAt);
  const get = async () => {
    setErr(null);
    try { setLink(await api<PlayLink>("POST", at("/videos/{video_id}/play"), { body: {} })); } catch (x) { setErr(x); }
  };
  useEffect(() => { void get(); /* eslint-disable-next-line react-hooks/exhaustive-deps */ }, [lesson.id]);

  const save = async (completed = false) => {
    if (!report || !video.current) return;
    const pos = Math.floor(video.current.currentTime);
    if (!completed && Math.abs(pos - last.current) < 10) return;
    last.current = pos;
    try {
      const r = await api<{ completedAt?: string }>("POST", at("/videos/{video_id}/progress"), { body: { positionSeconds: pos, completed: completed || undefined } });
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
      {report && <p className="caption"><Clock size={12} aria-hidden /> Your place is saved as you watch. A lesson counts as done at 95%.</p>}
    </div>
  );
}

/** Download one completion certificate (PDF). */
function CertificateButton({ id, name, onError }: { id: string; name: string; onError: (e: unknown) => void }) {
  const page = usePage();
  const file = `certificate-${name.replace(/[^A-Za-z0-9]+/g, "-").replace(/^-|-$/g, "").toLowerCase() || "course"}.pdf`;
  return <Button size="sm" kind="link" icon={Award} onClick={() => void download(fillPath(expand("~/learning/certificates/{certificate_id}/pdf"), { ...page.values, certificate_id: id }), file).catch(onError)}>Download certificate</Button>;
}

// ---------------------------------------------------- Premium Pro: family ---

/** The student's own Premium Pro enrolments, or a parent's children's:
 * what is due, paid and approved. A parent pays here for their child. */
export function ProMineView() {
  const s = useSession();
  const list = useLoad<ProEnrolment[]>("GET /v1/learning/pro/my-enrolments");
  const parent = s.user?.role === "PARENT";
  return (
    <Card title="Premium Pro" icon={Sparkles}>
      <p className="caption" style={{ marginTop: -6 }}>Paid courses from Vidhya. You pay Vidhya directly; the school does not see these enrolments or payments.</p>
      <ErrorNote error={list.error} />
      {list.data && (list.data.length === 0
        ? <Empty icon={Sparkles}>{parent ? "Your children have not enrolled in a Premium Pro course." : "No Premium Pro course yet. Find them under Courses."}</Empty>
        : list.data.map((e) => (
          <div key={e.id} className="pro-enrolment">
            <div className="syllabus-head">
              <div>
                <strong>{e.courseTitle}</strong>
                <div className="caption">{[parent ? e.studentName : "", e.gradeName, rupees(e.amountPaise), `enrolled ${day(e.createdAt)}`].filter(Boolean).join(" · ")}</div>
              </div>
              <ProStatus status={e.status} />
            </div>
            {e.status === "PAYMENT_SUBMITTED" && <p className="caption">Paid {day(e.paymentSubmittedAt)}{e.paymentRef ? `, reference ${e.paymentRef}` : ""}. Vidhya checks it and opens the course.</p>}
            {(e.status === "REJECTED" || e.status === "REVOKED") && e.reason && <p className="caption">Reason: {e.reason}</p>}
            {e.status === "AWAITING_PAYMENT" && e.payment && <PaymentBox enrolmentId={e.id} payment={e.payment} title={e.courseTitle} onDone={() => list.reload()} />}
          </div>
        )))}
    </Card>
  );
}

// ----------------------------------------------------- Premium Pro: admin ---

const PRO_FILTERS: [string, string][] = [["PAYMENT_SUBMITTED", "To check"], ["AWAITING_PAYMENT", "Not paid yet"], ["APPROVED", "Approved"], ["REJECTED", "Not approved"], ["REVOKED", "Withdrawn"], ["", "All"]];

/** The platform admin checks each payment reference against the company's
 * account and approves, refuses or withdraws. The school never sees this. */
export function ProAdminView() {
  const can = useCan();
  const toast = useToast();
  const [status, setStatus] = useState("PAYMENT_SUBMITTED");
  const list = useLoad<ProEnrolment[]>("GET /v1/learning/pro-enrolments", { status: status || undefined });
  const [deciding, setDeciding] = useState<{ e: ProEnrolment; action: "approve" | "reject" | "revoke" } | null>(null);
  const mayDecide = can("POST /v1/learning/pro-enrolments/{enrolment_id}/approve");
  return (
    <Card title="Premium Pro enrolments" icon={Sparkles}>
      <Segmented label="Show" value={status} onChange={setStatus} options={PRO_FILTERS} />
      <ErrorNote error={list.error} />
      {list.data && (list.data.length === 0 ? <Empty>{status === "PAYMENT_SUBMITTED" ? "No payment is waiting to be checked." : "None."}</Empty> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Student</th><th>School</th><th>Course</th><th>Fee</th><th>Payment</th><th>Status</th>{mayDecide && <th><span className="sr-only">Actions</span></th>}</tr></thead>
          <tbody>{list.data.map((e) => (
            <tr key={e.id}>
              <td>{e.studentName}{e.gradeName && <div className="caption">{e.gradeName}</div>}</td>
              <td>{e.schoolName}</td>
              <td>{e.courseTitle}</td>
              <td>{rupees(e.amountPaise)}</td>
              <td>{e.paymentRef ? <><code>{e.paymentRef}</code><div className="caption">{[e.paymentMode === "DEMO" ? "Test payment" : e.paymentMode, day(e.paymentSubmittedAt)].filter(Boolean).join(" · ")}</div></> : <span className="caption">Not paid yet</span>}</td>
              <td><ProStatus status={e.status} />{e.reason && <div className="caption">{e.reason}</div>}{e.decidedByName && <div className="caption">by {e.decidedByName}</div>}</td>
              {mayDecide && <td className="row-actions">
                {e.status === "PAYMENT_SUBMITTED" && <Button size="sm" kind="primary" onClick={() => setDeciding({ e, action: "approve" })}>Approve</Button>}
                {(e.status === "PAYMENT_SUBMITTED" || e.status === "AWAITING_PAYMENT") && <Button size="sm" onClick={() => setDeciding({ e, action: "reject" })}>Refuse</Button>}
                {e.status === "APPROVED" && <Button size="sm" kind="ghost" onClick={() => setDeciding({ e, action: "revoke" })}>Withdraw</Button>}
              </td>}
            </tr>
          ))}</tbody>
        </table></div>
      ))}
      {deciding && <ProDecideForm {...deciding} onClose={() => setDeciding(null)} onDone={(msg) => { toast(msg); setDeciding(null); list.reload(); }} />}
    </Card>
  );
}

function ProDecideForm({ e, action, onClose, onDone }: { e: ProEnrolment; action: "approve" | "reject" | "revoke"; onClose: () => void; onDone: (msg: string) => void }) {
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const send = async (ev: FormEvent) => {
    ev.preventDefault();
    setBusy(true); setErr(null);
    try {
      await api("POST", fillPath(`/v1/learning/pro-enrolments/{enrolment_id}/${action}`, { enrolment_id: e.id }), { body: { reason: reason.trim() || undefined } });
      onDone(action === "approve" ? `Approved: ${e.studentName} can watch ${e.courseTitle} now.` : action === "revoke" ? "Enrolment withdrawn; playback stops now." : "Enrolment refused.");
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  const title = action === "approve" ? "Approve enrolment" : action === "revoke" ? "Withdraw enrolment" : "Refuse enrolment";
  return (
    <Modal title={title} subtitle={`${e.studentName} · ${e.courseTitle} · ${rupees(e.amountPaise)}`} onClose={onClose}>
      <form className="form" onSubmit={send}>
        {action === "approve"
          ? <div className="field wide"><Note tone="warn">First check that {rupees(e.amountPaise)} with reference <code>{e.paymentRef}</code> reached the company's account. The course opens at once.</Note></div>
          : <label className="field wide"><span>Reason (shown to the student and parents)<span className="req">*</span></span><textarea aria-label="Reason" rows={3} maxLength={400} required value={reason} onChange={(x) => setReason(x.target.value)} placeholder={action === "reject" ? "Payment not received." : "Refunded."} /></label>}
        {action === "revoke" && <div className="field wide"><Note tone="warn">The student stops being able to watch at once, even a video already open.</Note></div>}
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind={action === "approve" ? "primary" : "danger"} type="submit" disabled={busy}>{action === "approve" ? "Yes, approve" : action === "revoke" ? "Withdraw" : "Refuse"}</Button></div>
      </form>
    </Modal>
  );
}

/** Each school's Premium package: the admin sets the price list for every
 * school, gives a school its own prices (a concession, with a reason only
 * the admin sees), and switches a package on until a day or off by hand.
 * Orders the schools place are approved under Package orders. */
export function PremiumPackagesView() {
  const list = useLoad<Package[]>("GET /v1/learning/premium-packages");
  const [editing, setEditing] = useState<Package | null>(null);
  const [pricing, setPricing] = useState<Package | null>(null);
  const toast = useToast();
  const done = (msg: string) => { toast(msg); setEditing(null); setPricing(null); list.reload(); };
  return (
    <>
      <PriceListCard onSaved={() => list.reload()} />
      <Card title="Premium package by school" icon={Sparkles}>
        <p className="caption" style={{ marginTop: -6 }}>While a school has the package, all its students (and staff) watch the Premium courses free. It ends by itself after its last day. A school without its own prices pays the price list.</p>
        <ErrorNote error={list.error} />
        {list.data && (list.data.length === 0 ? <Empty>No school yet.</Empty> : (
          <div className="table-wrap"><table>
            <thead><tr><th>School</th><th>Package</th><th>Price: 1 / 2 / 3 years</th><th>Note</th><th><span className="sr-only">Actions</span></th></tr></thead>
            <tbody>{list.data.map((p) => (
              <tr key={p.schoolId}>
                <td>{p.schoolName}</td>
                <td>{p.active ? <span className="chip good">On until {day(p.until)}</span> : <span className="chip">{p.until ? `Ended ${day(p.until)}` : "Off"}</span>}</td>
                <td>{(p.plans ?? []).map((x) => rupees(x.pricePaise)).join(" / ")}
                  {p.ownPrices && <div className="caption"><span className="chip info">Own prices</span> {p.priceReason}</div>}</td>
                <td className="caption">{p.note}</td>
                <td className="row-actions">
                  <Button size="sm" onClick={() => setPricing(p)}>Prices</Button>
                  <Button size="sm" kind="ghost" onClick={() => setEditing(p)}>{p.active ? "Change" : "Switch on"}</Button>
                </td>
              </tr>
            ))}</tbody>
          </table></div>
        ))}
        {editing && <PackageForm p={editing} onClose={() => setEditing(null)} onDone={done} />}
        {pricing && <SchoolPriceForm p={pricing} onClose={() => setPricing(null)} onDone={done} />}
      </Card>
    </>
  );
}

const toPaise = (rupee: string) => Math.round(Number(rupee) * 100);
const toRupee = (paise?: number) => (paise === undefined ? "" : String(paise / 100));

/** The price list: what every school pays for 1, 2 and 3 years unless it
 * has its own prices. The admin only. */
function PriceListCard({ onSaved }: { onSaved: () => void }) {
  const toast = useToast();
  const list = useLoad<{ plans: Plan[] }>("GET /v1/learning/premium-package-prices");
  const [edit, setEdit] = useState(false);
  const [v, setV] = useState<string[]>(["", "", ""]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const open = () => { setV((list.data?.plans ?? []).map((x) => toRupee(x.pricePaise))); setEdit(true); };
  const save = async (e: FormEvent) => {
    e.preventDefault(); setBusy(true); setErr(null);
    try {
      await api("PUT", "/v1/learning/premium-package-prices", { body: { price1yPaise: toPaise(v[0]), price2yPaise: toPaise(v[1]), price3yPaise: toPaise(v[2]) } });
      toast("Price list saved. Orders already placed keep their amount."); setEdit(false); list.reload(); onSaved();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Card title="Price list" icon={IndianRupee} actions={list.data ? <Button size="sm" onClick={open}>Change prices</Button> : undefined}>
      <ErrorNote error={list.error} />
      {list.data && (
        <div className="plan-grid">{list.data.plans.map((x) => (
          <div key={x.years} className="plan"><div className="caption">{yearsLabel(x.years)}</div><strong>{rupees(x.pricePaise)}</strong></div>
        ))}</div>
      )}
      {edit && (
        <Modal title="Premium package price list" subtitle="For every school without its own prices" onClose={() => setEdit(false)}>
          <form className="form" onSubmit={save}>
            {[0, 1, 2].map((i) => (
              <label key={i} className="field"><span>{yearsLabel(i + 1)} (₹)<span className="req">*</span></span>
                <input aria-label={`Price for ${yearsLabel(i + 1)}`} type="number" min={1} step="1" required value={v[i]} onChange={(e) => setV(v.map((x, j) => (j === i ? e.target.value : x)))} /></label>
            ))}
            {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
            <div className="form-actions"><Button kind="ghost" onClick={() => setEdit(false)}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>Save</Button></div>
          </form>
        </Modal>
      )}
    </Card>
  );
}

/** A school's own prices (a concession): an empty price is the price
 * list's; all empty removes them. The reason is the admin's alone. */
function SchoolPriceForm({ p, onClose, onDone }: { p: Package; onClose: () => void; onDone: (msg: string) => void }) {
  const plans = p.plans ?? [];
  const [v, setV] = useState<string[]>(plans.map((x) => (p.ownPrices && x.pricePaise !== x.listPricePaise ? toRupee(x.pricePaise) : "")));
  const [reason, setReason] = useState(p.priceReason ?? "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const put = async (clear: boolean) => {
    setBusy(true); setErr(null);
    const price = (i: number) => (clear || v[i].trim() === "" ? undefined : toPaise(v[i]));
    try {
      await api("PUT", fillPath(expand("~/premium-package/prices"), { school_id: p.schoolId }), {
        body: { price1yPaise: price(0), price2yPaise: price(1), price3yPaise: price(2), reason: clear ? undefined : reason.trim() || undefined } });
      onDone(clear || v.every((x) => x.trim() === "") ? `${p.schoolName} pays the price list again.` : `Own prices saved for ${p.schoolName}.`);
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  const any = v.some((x) => x.trim() !== "");
  return (
    <Modal title="Prices for this school" subtitle={p.schoolName} onClose={onClose}>
      <form className="form" onSubmit={(e) => { e.preventDefault(); void put(false); }}>
        <div className="field wide"><Note>Leave a price empty to keep the price list's. The principal sees the price and the list price, not the reason. Orders already placed keep their amount.</Note></div>
        {plans.map((x, i) => (
          <label key={x.years} className="field"><span>{yearsLabel(x.years)} (₹, list {rupees(x.listPricePaise)})</span>
            <input aria-label={`Price for ${yearsLabel(x.years)}`} type="number" min={1} step="1" value={v[i]} placeholder={toRupee(x.listPricePaise)} onChange={(e) => setV(v.map((y, j) => (j === i ? e.target.value : y)))} /></label>
        ))}
        <label className="field wide"><span>Reason{any && <span className="req">*</span>}</span>
          <input aria-label="Reason" value={reason} maxLength={400} required={any} onChange={(e) => setReason(e.target.value)} placeholder="Government school" /></label>
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions">
          {p.ownPrices && <Button kind="danger" disabled={busy} onClick={() => void put(true)}>Use the price list</Button>}
          <Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>Save</Button>
        </div>
      </form>
    </Modal>
  );
}

const ORDER_FILTERS: [string, string][] = [["PAYMENT_SUBMITTED", "To check"], ["AWAITING_PAYMENT", "Not paid yet"], ["APPROVED", "Approved"], ["REJECTED", "Not approved"], ["CANCELLED", "Cancelled"], ["", "All"]];

/** The schools' orders for the Premium package: the admin checks each
 * payment reference and approves (the package is extended) or refuses. */
export function PackageOrdersView() {
  const toast = useToast();
  const [status, setStatus] = useState("PAYMENT_SUBMITTED");
  const list = useLoad<PackageOrder[]>("GET /v1/learning/premium-package-orders", { status: status || undefined });
  const [deciding, setDeciding] = useState<{ o: PackageOrder; action: "approve" | "reject" } | null>(null);
  return (
    <Card title="Premium package orders" icon={Sparkles}>
      <Segmented label="Show" value={status} onChange={setStatus} options={ORDER_FILTERS} />
      <ErrorNote error={list.error} />
      {list.data && (list.data.length === 0 ? <Empty>{status === "PAYMENT_SUBMITTED" ? "No payment is waiting to be checked." : "None."}</Empty> : (
        <div className="table-wrap"><table>
          <thead><tr><th>School</th><th>Plan</th><th>Amount</th><th>Payment</th><th>Status</th><th><span className="sr-only">Actions</span></th></tr></thead>
          <tbody>{list.data.map((o) => (
            <tr key={o.id}>
              <td>{o.schoolName}{o.orderedByName && <div className="caption">by {o.orderedByName}, {day(o.createdAt)}</div>}</td>
              <td>{yearsLabel(o.years)}{o.note && <div className="caption">{o.note}</div>}</td>
              <td>{rupees(o.amountPaise)}{o.amountPaise < o.listPricePaise && <div className="caption">list {rupees(o.listPricePaise)}</div>}</td>
              <td>{o.paymentRef ? <><code>{o.paymentRef}</code><div className="caption">{[o.paymentMode === "DEMO" ? "Test payment" : o.paymentMode, day(o.paymentSubmittedAt)].filter(Boolean).join(" · ")}</div></> : <span className="caption">Not paid yet</span>}</td>
              <td><OrderStatus status={o.status} />{o.endsOn && <div className="caption">until {day(o.endsOn)}</div>}{o.reason && <div className="caption">{o.reason}</div>}{o.decidedByName && <div className="caption">by {o.decidedByName}</div>}</td>
              <td className="row-actions">
                {o.status === "PAYMENT_SUBMITTED" && <Button size="sm" kind="primary" onClick={() => setDeciding({ o, action: "approve" })}>Approve</Button>}
                {(o.status === "PAYMENT_SUBMITTED" || o.status === "AWAITING_PAYMENT") && <Button size="sm" onClick={() => setDeciding({ o, action: "reject" })}>Refuse</Button>}
              </td>
            </tr>
          ))}</tbody>
        </table></div>
      ))}
      {deciding && <OrderDecideForm {...deciding} onClose={() => setDeciding(null)} onDone={(msg) => { toast(msg); setDeciding(null); list.reload(); }} />}
    </Card>
  );
}

function OrderStatus({ status }: { status: string }) {
  const [label, tone] = ORDER_STATUS[status] ?? [status, ""];
  return <span className={`chip ${tone}`}>{label}</span>;
}

function OrderDecideForm({ o, action, onClose, onDone }: { o: PackageOrder; action: "approve" | "reject"; onClose: () => void; onDone: (msg: string) => void }) {
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const send = async (ev: FormEvent) => {
    ev.preventDefault(); setBusy(true); setErr(null);
    try {
      const r = await api<PackageOrder>("POST", fillPath(`/v1/learning/premium-package-orders/{order_id}/${action}`, { order_id: o.id }), { body: { reason: reason.trim() || undefined } });
      onDone(action === "approve" ? `Approved: ${o.schoolName} has the Premium package until ${day(r?.endsOn)}.` : "Order refused.");
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title={action === "approve" ? "Approve order" : "Refuse order"} subtitle={`${o.schoolName} · ${yearsLabel(o.years)} · ${rupees(o.amountPaise)}`} onClose={onClose}>
      <form className="form" onSubmit={send}>
        {action === "approve"
          ? <div className="field wide"><Note tone="warn">First check that {rupees(o.amountPaise)} with reference <code>{o.paymentRef}</code> reached the company's account. The package runs {yearsLabel(o.years)} from today, or after its current end.</Note></div>
          : <label className="field wide"><span>Reason (shown to the principal)<span className="req">*</span></span><textarea aria-label="Reason" rows={3} maxLength={400} required value={reason} onChange={(x) => setReason(x.target.value)} placeholder="Payment not received." /></label>}
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind={action === "approve" ? "primary" : "danger"} type="submit" disabled={busy}>{action === "approve" ? "Yes, approve" : "Refuse"}</Button></div>
      </form>
    </Modal>
  );
}

// ----------------------------------------- the principal buys the package ---

/** The principal orders the Premium package for 1, 2 or 3 years at the
 * school's price, pays Vidhya by UPI with the reference, and Vidhya
 * approves. Every student then watches the premium courses until the last
 * day; after it the package ends by itself. */
export function PackageBuyView() {
  const toast = useToast();
  const pkg = useLoad<Package>("GET ~/premium-package");
  const orders = useLoad<PackageOrder[]>("GET ~/premium-package/orders");
  const [plan, setPlan] = useState<Plan | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const reload = () => { pkg.reload(); orders.reload(); };
  const p = pkg.data;
  const sid = p?.schoolId;
  const open = p?.openOrder;
  const cancel = async (o: PackageOrder) => {
    setBusy(true); setErr(null);
    try {
      await api("POST", fillPath(expand("~/premium-package/orders/{order_id}/cancel"), { school_id: sid, order_id: o.id }));
      toast("Order cancelled."); reload();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <>
      <Card title="Premium package" icon={Sparkles}>
        <ErrorNote error={pkg.error ?? err} />
        {p && (p.active
          ? <Note tone="good">Every student watches Vidhya's premium courses free until {day(p.until)}. You can order more years now; they start after that day.</Note>
          : <Note>{p.until ? `The package ended on ${day(p.until)}. ` : ""}With the Premium package every student of the school watches Vidhya's premium courses free.</Note>)}
        {p && open && (
          <div className="pro-enrolment">
            <div className="syllabus-head">
              <div><strong>Your order: {yearsLabel(open.years)}, {rupees(open.amountPaise)}</strong>
                <div className="caption">{[open.orderedByName && `by ${open.orderedByName}`, day(open.createdAt)].filter(Boolean).join(", ")}</div></div>
              <OrderStatus status={open.status} />
            </div>
            {open.status === "PAYMENT_SUBMITTED" && <p className="caption">Paid {day(open.paymentSubmittedAt)}, reference {open.paymentRef}. Vidhya checks it and switches the package on.</p>}
            {open.status === "AWAITING_PAYMENT" && open.payment && (
              <PaymentBox what="package" payUrl={fillPath(expand("~/premium-package/orders/{order_id}/payment"), { school_id: sid, order_id: open.id })} payment={open.payment} title="the Premium package" onDone={reload} />
            )}
            {open.status === "AWAITING_PAYMENT" && <div className="form-actions"><Button kind="ghost" disabled={busy} onClick={() => void cancel(open)}>Cancel this order</Button></div>}
          </div>
        )}
        {p && !open && (
          <>
            <h3 className="section-title">Choose a plan</h3>
            <div className="plan-grid">{(p.plans ?? []).map((x) => (
              <div key={x.years} className={`plan${x.discounted ? " discounted" : ""}`}>
                <div className="caption">{yearsLabel(x.years)}</div>
                <strong>{rupees(x.pricePaise)}</strong>
                {x.discounted && <div className="caption"><s>{rupees(x.listPricePaise)}</s> special price for your school</div>}
                {x.years > 1 && <div className="caption">{`${rupees(Math.round(x.pricePaise / x.years))} a year`}</div>}
                <Button kind="primary" size="sm" onClick={() => setPlan(x)}>Order {yearsLabel(x.years)}</Button>
              </div>
            ))}</div>
          </>
        )}
      </Card>
      <Card title="Orders" icon={FileText}>
        <ErrorNote error={orders.error} />
        {orders.data && (orders.data.length === 0 ? <Empty>No order yet.</Empty> : (
          <div className="table-wrap"><table>
            <thead><tr><th>Ordered</th><th>Plan</th><th>Amount</th><th>Payment</th><th>Status</th></tr></thead>
            <tbody>{orders.data.map((o) => (
              <tr key={o.id}>
                <td>{day(o.createdAt)}{o.orderedByName && <div className="caption">by {o.orderedByName}</div>}</td>
                <td>{yearsLabel(o.years)}</td>
                <td>{rupees(o.amountPaise)}</td>
                <td>{o.paymentRef ? <code>{o.paymentRef}</code> : <span className="caption">Not paid</span>}</td>
                <td><OrderStatus status={o.status} />{o.endsOn && <div className="caption">{day(o.startsOn)} to {day(o.endsOn)}</div>}{o.reason && <div className="caption">Reason: {o.reason}</div>}</td>
              </tr>
            ))}</tbody>
          </table></div>
        ))}
      </Card>
      {plan && sid && <OrderForm schoolId={sid} plan={plan} onClose={() => setPlan(null)} onDone={() => { setPlan(null); toast("Order placed. Pay now to switch the package on."); reload(); }} />}
    </>
  );
}

function OrderForm({ schoolId, plan, onClose, onDone }: { schoolId: string; plan: Plan; onClose: () => void; onDone: () => void }) {
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const send = async (e: FormEvent) => {
    e.preventDefault(); setBusy(true); setErr(null);
    try {
      await api("POST", fillPath(expand("~/premium-package/orders"), { school_id: schoolId }), { body: { years: plan.years, note: note.trim() || undefined }, idempotencyKey: newIdempotencyKey() });
      onDone();
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title={`Order ${yearsLabel(plan.years)} of Premium`} subtitle={`${rupees(plan.pricePaise)} to pay to Vidhya`} onClose={onClose}>
      <form className="form" onSubmit={send}>
        <div className="field wide"><Note>After ordering you pay {rupees(plan.pricePaise)} by UPI and give the reference. Vidhya checks it and switches the package on for every student.</Note></div>
        <label className="field wide"><span>Note for Vidhya (optional)</span><input aria-label="Note" value={note} maxLength={400} onChange={(e) => setNote(e.target.value)} /></label>
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions"><Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>Place order</Button></div>
      </form>
    </Modal>
  );
}

function PackageForm({ p, onClose, onDone }: { p: Package; onClose: () => void; onDone: (msg: string) => void }) {
  const [until, setUntil] = useState(p.active ? p.until ?? "" : "");
  const [note, setNote] = useState(p.note ?? "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const today = new Date(Date.now() + 5.5 * 3600_000).toISOString().slice(0, 10);
  const put = async (u: string | null) => {
    setBusy(true); setErr(null);
    try {
      await api("PUT", fillPath(expand("~/premium-package"), { school_id: p.schoolId }), { body: { until: u, note: note.trim() || undefined } });
      onDone(u ? `Premium package on for ${p.schoolName} until ${day(u)}.` : `Premium package switched off for ${p.schoolName}.`);
    } catch (x) { setErr(x); } finally { setBusy(false); }
  };
  return (
    <Modal title="Premium package" subtitle={p.schoolName} onClose={onClose}>
      <form className="form" onSubmit={(e) => { e.preventDefault(); void put(until); }}>
        <label className="field"><span>Last day included<span className="req">*</span></span><input aria-label="Last day included" type="date" min={today} value={until} onChange={(e) => setUntil(e.target.value)} required /></label>
        <label className="field wide"><span>Note (for example, the invoice)</span><input aria-label="Note" value={note} maxLength={400} onChange={(e) => setNote(e.target.value)} /></label>
        {err ? <div className="field wide"><ErrorNote error={err} /></div> : null}
        <div className="form-actions">
          {p.active && <Button kind="danger" disabled={busy} onClick={() => void put(null)}>Switch off now</Button>}
          <Button kind="ghost" onClick={onClose}>Cancel</Button><Button kind="primary" type="submit" disabled={busy}>Save</Button>
        </div>
      </form>
    </Modal>
  );
}

// ---------------------------------------------------------- enrolments ---

/** The school's former paid courses (schools no longer charge for courses):
 * their enrolments and fees, kept as history. */
export function EnrolmentsView() {
  const list = useLoad<Enrolment[]>("GET ~/learning/enrolments");
  return (
    <Card title="Former paid courses" icon={BookOpen}>
      <p className="caption" style={{ marginTop: -6 }}>The school's courses are free now. These are the enrolments and fees of its earlier paid courses, kept as a record.</p>
      <ErrorNote error={list.error} />
      {list.data && (list.data.length === 0 ? <Empty>None.</Empty> : (
        <div className="table-wrap"><table>
          <thead><tr><th>Student</th><th>Course</th><th>Standard</th><th>Asked on</th><th>Status</th><th>Fee</th></tr></thead>
          <tbody>{list.data.map((e) => (
            <tr key={e.id}>
              <td>{e.studentName}</td>
              <td>{e.courseTitle}</td>
              <td>{e.gradeName}</td>
              <td>{e.createdAt.slice(0, 10)}</td>
              <td><Chip value={e.status} />{e.reason && <div className="caption">{e.reason}</div>}</td>
              <td>{e.paidAt ? <>{rupees(e.amountPaise)} paid<div className="caption">{e.receiptNo}</div></> : ""}</td>
            </tr>
          ))}</tbody>
        </table></div>
      ))}
    </Card>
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
  const [grade, setGrade] = useState("");
  const list = useLoad<Syllabus[]>("GET ~/syllabi", { gradeLevel: grade || undefined });
  const [editing, setEditing] = useState<Syllabus | "new" | null>(null);
  const mayWrite = can("POST ~/syllabi");
  // The syllabus is open to the whole school, every standard: everyone
  // filters by standard, then by subject.
  const [subject, setSubject] = useState("");
  const subjects = [...new Set((list.data ?? []).map((x) => x.subjectName).filter((n): n is string => !!n))].sort();
  const shownSubject = subjects.includes(subject) ? subject : "";
  const rows = (list.data ?? []).filter((x) => !shownSubject || x.subjectName === shownSubject);
  const groups = useMemo(() => {
    const m = new Map<string, Syllabus[]>();
    for (const x of rows) m.set(x.gradeName, [...(m.get(x.gradeName) ?? []), x]);
    return [...m.entries()];
  }, [rows]);
  return (
    <div>
      <div className="toolbar">
        <label className="field small"><span>Standard</span>
          <select aria-label="Standard" value={grade} onChange={(e) => setGrade(e.target.value)}>
            <option value="">All standards</option>{GRADES.map((g) => <option key={g} value={g}>{gradeName(g)}</option>)}
          </select></label>
        {subjects.length > 0 && <label className="field small"><span>Subject</span>
          <select aria-label="Subject" value={shownSubject} onChange={(e) => setSubject(e.target.value)}>
            <option value="">All subjects</option>{subjects.map((n) => <option key={n} value={n}>{n}</option>)}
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

