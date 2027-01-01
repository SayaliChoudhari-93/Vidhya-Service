// A form built from a request schema in the API spec: text, numbers,
// dates, yes/no, choices from enums, ID pickers for *Id fields, lists, and
// JSON for nested objects. Required fields are marked and checked.
import { orderEntries } from "../fieldOrder";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { api, fillPath } from "../api/client";
import { op } from "../api/catalog";
import { usePage } from "../pageContext";
import type { Row } from "../pickers";
import { schemas, type Prop } from "../api/catalog";
import { fieldParam } from "../pickers";
import { choiceLabel, enumFor, FORMATS, SUGGEST } from "../enums";
import { IdMultiPicker, IdPicker } from "./IdPicker";
import { Button, humanize } from "./ui";

export type Values = Record<string, unknown>;

const isDate = (k: string, p: Prop) => p.format === "date" || /(Date|On|Day|Birth|^date|^from|^to|Until|From|DueBy|Opens|Closes)$/.test(k) && p.type === "string" && !/At$/.test(k);
const isDateTime = (k: string, p: Prop) => p.format === "date-time" || (/At$/.test(k) && p.type === "string");
// A time of day ("08:00"): the API takes HH:MM in 24-hour form, which is
// exactly what a time input sends whatever the browser shows.
const isTime = (k: string, p: Prop) => p.type === "string" && /(^t|T)ime$/.test(k);
// "code" is a secret only in the sign-in (MFA) forms: a subject or
// concession code is ordinary text the person should see.
const isSecret = (k: string, schema = "") => /password|secret|token/i.test(k) || (k === "code" && /^AuthMFA/.test(schema));
const isLong = (k: string) => /description|body|message|reason|note|details|remarks|text|agenda|resolution|address|outcome/i.test(k);
// Fields the server fills itself: asking for them only confuses.
// A division's grade level follows its standard (the server derives it).
const SERVER_SET = new Set(["OperationsLeaveRequestPayload.userType", "AcademicCreateClassRequest.gradeLevel",
  "AcademicUpdateClassRequest.gradeLevel", "AcademicCreateDivisionsRequest.gradeLevel"]);
const MODEL_READONLY = new Set(["id", "schoolId", "createdAt", "updatedAt"]);
const labelOf = (k: string) => humanize(k).replace(/ IDs?$/i, "").replace(/ User$/, "");

export function fieldsOf(schema?: string): [string, Prop][] {
  if (!schema) return [];
  const name = schema.replace("[]", "");
  const s = schemas[name];
  if (!s) return [];
  return orderEntries(Object.entries(s.properties).filter(([k]) => !SERVER_SET.has(`${name}.${k}`) && !(name.startsWith("Model") && MODEL_READONLY.has(k))));
}

const choicesFor = (schema: string | undefined, k: string, p: Prop, over?: Record<string, string[]>) =>
  over?.[k] ?? p.enum ?? (["string", "integer"].includes(p.type) ? enumFor(schema, k) : undefined);
const listChoices = (schema: string | undefined, k: string, p: Prop) =>
  p.type === "array" && !p.ref ? enumFor(schema, k) : undefined;
// A nested object or list of objects whose fields are all simple: shown as
// fields (and rows), not as JSON to type.
const flatRef = (p: Prop) => !!p.ref && fieldsOf(p.ref).length > 0 && fieldsOf(p.ref).every(([, q]) => !q.ref && q.type !== "object" && (q.type !== "array" || !!q.items));

function convert(p: Prop, raw: string): unknown {
  if (raw === "") return undefined;
  if (p.type === "integer") return parseInt(raw, 10);
  if (p.type === "number") return parseFloat(raw);
  if (p.type === "array" && p.items !== "object" && !p.ref) return raw.split(",").map((x) => x.trim()).filter(Boolean).map((x) => (p.items === "integer" ? parseInt(x, 10) : x));
  if (p.type === "object" || p.ref || p.type === "array") return JSON.parse(raw);
  return raw;
}

/** One object's raw field strings -> its API values. */
function toValues(fields: [string, Prop][], raw: Record<string, string>): Values {
  const out: Values = {};
  for (const [k, p] of fields) {
    const r = raw[k] ?? "";
    const v = p.type === "boolean" ? (r === "" ? undefined : r === "true") : convert(p, r);
    if (v !== undefined) out[k] = v;
  }
  return out;
}
const toRaw = (v: unknown): Record<string, string> => {
  const r: Record<string, string> = {};
  for (const [k, x] of Object.entries((v as Values) ?? {})) if (x !== null && x !== undefined) r[k] = Array.isArray(x) && x.every((y) => typeof y !== "object") ? x.join(",") : typeof x === "object" ? JSON.stringify(x) : String(x);
  return r;
};

/** Tick boxes for a list of fixed choices; the value is "A,B". */
function Ticks({ k, choices, value, onChange }: { k: string; choices: string[]; value: string; onChange: (v: string) => void }) {
  const on = new Set(value.split(",").filter(Boolean));
  return (
    <div className="ticks" role="group" aria-label={labelOf(k)}>
      {choices.map((c) => (
        <label key={c} className="tick"><input type="checkbox" checked={on.has(c)} onChange={(e) => {
          const n = new Set(on); if (e.target.checked) n.add(c); else n.delete(c);
          onChange(choices.filter((x) => n.has(x)).join(","));
        }} /> {choiceLabel(k, c)}</label>
      ))}
    </div>
  );
}

/** One field of a form: the right control for its name and type. */
function Field({ schema, k, p, value, onChange, required, form, over }: { schema?: string; k: string; p: Prop; value: string; onChange: (v: string) => void; required?: boolean; form?: Record<string, string>; over?: Record<string, string[]> }) {
  const label = <>{labelOf(k)}{required && <span className="req" aria-hidden>*</span>}{required && <span className="sr-only"> (required)</span>}</>;
  const param = fieldParam(k, schema);
  // A teacher for a subject: only the subject's experts are offered (the
  // server refuses anyone else).
  const expertsOf = k === "teacherId" && form && "subjectId" in form ? form.subjectId : undefined;
  if (param && p.type === "string" && expertsOf !== undefined) {
    if (!expertsOf) return <div className="field"><span>{labelOf(k)}</span><div className="muted">Choose the subject first</div></div>;
    return <IdPicker param={param} label={labelOf(k)} value={value} onChange={(id) => onChange(id)} query={{ subjectId: expertsOf }} />;
  }
  // Students for a class division (a meeting's invitees, attendance …):
  // only that division's students are offered, once it is chosen (the
  // server refuses anyone else).
  const studentsOf = param === "student_id" && form && "classId" in form ? form.classId : undefined;
  if (param && studentsOf !== undefined && (p.type === "string" || (p.type === "array" && p.items === "string"))) {
    if (!studentsOf) return <div className={p.type === "array" ? "field wide" : "field"}><span>{labelOf(k)}</span><div className="muted">Choose the class division first</div></div>;
    return p.type === "array"
      ? <IdMultiPicker param={param} label={labelOf(k)} value={value} onChange={onChange} query={{ classId: studentsOf }} />
      : <IdPicker param={param} label={labelOf(k)} value={value} onChange={(id) => onChange(id)} query={{ classId: studentsOf }} />;
  }
  // Moving a student: only the other divisions of the student's own
  // standard and year (the server refuses another standard: that is a
  // promotion).
  if (k === "toClassId" && form && "studentId" in form) return <SameStandardDivision studentId={form.studentId} value={value} onChange={onChange} />;
  if (param && p.type === "string") return <IdPicker param={param} label={labelOf(k)} value={value} onChange={(id) => onChange(id)} />;
  if (param && p.type === "array" && p.items === "string") return <IdMultiPicker param={param} label={labelOf(k)} value={value} onChange={onChange} />;
  if (p.type === "boolean") return <label className="check"><span className="switch"><input type="checkbox" checked={value === "true"} onChange={(e) => onChange(String(e.target.checked))} /><span /></span> {labelOf(k)}</label>;
  const choices = choicesFor(schema, k, p, over);
  if (choices) return (
    <label className="field"><span>{label}</span>
      <select aria-label={labelOf(k)} value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">Choose…</option>{choices.map((x) => <option key={x} value={x}>{choiceLabel(k, x)}</option>)}
      </select></label>
  );
  const ticks = listChoices(schema, k, p);
  if (ticks) return <div className="field wide"><span>{label}</span><Ticks k={k} choices={ticks} value={value} onChange={onChange} /></div>;
  if (p.ref && flatRef(p)) return p.type === "array"
    ? <RowsEditor k={k} item={p.ref} value={value} onChange={onChange} label={label} />
    : <NestedEditor k={k} item={p.ref} value={value} onChange={onChange} label={label} />;
  const complex = p.type === "object" || !!p.ref || (p.type === "array" && (p.items === "object" || !p.items));
  if (complex || isLong(k)) return (
    <label className="field wide"><span>{label}{complex && <span className="hint"> · JSON</span>}</span>
      <textarea rows={complex ? 5 : 3} value={value} onChange={(e) => onChange(e.target.value)} placeholder={complex ? (p.type === "array" ? "[ { … } ]" : "{ … }") : p.description} /></label>
  );
  const suggest = SUGGEST[k];
  const fmt = p.type === "string" ? FORMATS[k] : undefined;
  return (
    <label className="field"><span>{label}</span>
      <input
        type={isSecret(k, schema) ? "password" : p.type === "integer" || p.type === "number" ? "number" : isTime(k, p) ? "time" : isDate(k, p) ? "date" : isDateTime(k, p) ? "datetime-local" : "text"}
        step={p.type === "number" ? "0.01" : undefined}
        autoComplete={isSecret(k, schema) ? "new-password" : "off"}
        list={suggest ? `suggest-${k}` : undefined}
        pattern={fmt?.pattern} title={fmt?.title} inputMode={fmt?.numeric ? "numeric" : undefined}
        value={value} onChange={(e) => onChange(e.target.value)}
        placeholder={p.type === "array" ? "comma, separated" : p.description} />
      {suggest && <datalist id={`suggest-${k}`}>{suggest.map((x) => <option key={x} value={x} />)}</datalist>}
    </label>
  );
}

/** A nested object, e.g. an activity's audience, as its own fields. */
function NestedEditor({ item, value, onChange, label }: { k: string; item: string; value: string; onChange: (v: string) => void; label: ReactNode }) {
  const fields = fieldsOf(item);
  const raw = toRaw(value ? JSON.parse(value) : {});
  const set = (f: string, v: string) => { const n = { ...raw, [f]: v }; const out = toValues(fields, n); onChange(Object.keys(out).length ? JSON.stringify(out) : ""); };
  return (
    <fieldset className="field wide sub"><legend>{label}</legend>
      <div className="form">{fields.map(([f, q]) => <Field key={f} schema={item} k={f} p={q} value={raw[f] ?? ""} onChange={(v) => set(f, v)} />)}</div>
    </fieldset>
  );
}

/** The divisions a student may move to: same standard and year, not the
 * one they are in. */
function SameStandardDivision({ studentId, value, onChange }: { studentId: string; value: string; onChange: (v: string) => void }) {
  const page = usePage();
  const [cur, setCur] = useState<Row | null>(null);
  useEffect(() => {
    setCur(null);
    if (!studentId) return;
    let live = true;
    const get = op("GET ~/students/{student_id}");
    const list = op("GET ~/classes");
    if (!get || !list) return;
    api<Row>(get.method, fillPath(get.path, { ...page.values, student_id: studentId }))
      .then(async (st) => {
        const rows = await api<Row[]>(list.method, fillPath(list.path, page.values), { query: { limit: 200 } });
        const c = (Array.isArray(rows) ? rows : []).find((r) => r.id === st.classId);
        if (live) setCur(c ?? { id: "" });
      })
      .catch(() => live && setCur({ id: "" }));
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [studentId, page.values.school_id]);
  if (!studentId) return <div className="field"><span>To division</span><div className="muted">Choose the student first</div></div>;
  if (!cur) return <div className="field"><span>To division</span><div className="muted">Loading…</div></div>;
  const same = (r: Row) => r.id !== cur.id && r.gradeLevel === cur.gradeLevel && r.academicYear === cur.academicYear;
  return <IdPicker param="class_id" label="To division" value={value} onChange={(id) => onChange(id)} filter={cur.id ? same : () => false}
    emptyText={cur.id ? `No other division of ${String(cur.name)} in ${String(cur.academicYear)}` : "The student has no division yet"} />;
}

/** A list of objects (divisions, moves, notice texts) as rows to add. */
function RowsEditor({ item, value, onChange, label }: { k: string; item: string; value: string; onChange: (v: string) => void; label: ReactNode }) {
  const fields = fieldsOf(item);
  const [rows, setRows] = useState<Record<string, string>[]>(() => {
    try { const r = value ? (JSON.parse(value) as unknown[]).map(toRaw) : []; return r.length ? r : [{}]; } catch { return [{}]; }
  });
  const save = (rs: Record<string, string>[]) => {
    setRows(rs);
    const out = rs.map((r) => toValues(fields, r)).filter((o) => Object.keys(o).length);
    onChange(out.length ? JSON.stringify(out) : "");
  };
  return (
    <fieldset className="field wide sub"><legend>{label}</legend>
      {rows.map((r, i) => (
        <div key={i} className="row-edit">
          <div className="form">{fields.map(([f, q]) => <Field key={f} schema={item} k={f} p={q} value={r[f] ?? ""}
            onChange={(v) => save(rows.map((x, j) => (j === i ? { ...x, [f]: v, ...(f === "studentId" && x.studentId !== v ? { toClassId: "" } : {}) } : x)))}
            form={fields.some(([g]) => g === "studentId") && fields.some(([g]) => g === "toClassId") ? { studentId: r.studentId ?? "" } : undefined} />)}</div>
          {rows.length > 1 && <Button kind="ghost" onClick={() => save(rows.filter((_, j) => j !== i))} aria-label={`Remove row ${i + 1}`}>Remove</Button>}
        </div>
      ))}
      <div><Button kind="secondary" onClick={() => setRows([...rows, {}])}>Add another</Button></div>
    </fieldset>
  );
}

export function SchemaForm({ schema, initial, submitLabel, onSubmit, busy, hidden = [], onCancel, choices }: {
  schema?: string; initial?: Values; submitLabel: string; onSubmit: (v: Values) => void; busy?: boolean; hidden?: string[]; onCancel?: () => void;
  /** Choices for this operation's fields, over the form's own. */
  choices?: Record<string, string[]>;
}) {
  const required = new Set(schemas[(schema ?? "").replace("[]", "")]?.required ?? []);
  const fields = fieldsOf(schema).filter(([k]) => !hidden.includes(k));
  const [raw, setRaw] = useState<Record<string, string>>(() => {
    const r: Record<string, string> = {};
    for (const [k, v] of Object.entries(initial ?? {})) {
      if (v === null || v === undefined) continue;
      // Dates from the API ("2026-07-10T00:00:00Z") fill a date box as "2026-07-10".
      r[k] = Array.isArray(v) && v.every((y) => typeof y !== "object") ? v.join(",") : typeof v === "object" ? JSON.stringify(v) : typeof v === "string" && /^\d{4}-\d{2}-\d{2}T00:00:00Z?$/.test(v) ? v.slice(0, 10)
        : typeof v === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/.test(v) ? v.slice(0, 16) : String(v);
    }
    return r;
  });
  const [err, setErr] = useState<string | null>(null);
  // A new class division clears the students ticked for the old one.
  const set = (k: string, v: string) => setRaw((c) => {
    const n = { ...c, [k]: v };
    if (k === "classId" && c.classId !== v) for (const [f] of fields) if (f !== "classId" && fieldParam(f) === "student_id") n[f] = "";
    return n;
  });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const out: Values = {};
    for (const [k, p] of fields) {
      const r = raw[k] ?? "";
      if (required.has(k) && r === "" && p.type !== "boolean") return setErr(`${labelOf(k)} is required`);
      try {
        const v = p.type === "boolean" ? r === "true" : convert(p, r);
        if (v !== undefined) out[k] = v;
      } catch {
        return setErr(`${labelOf(k)} must be valid JSON`);
      }
    }
    setErr(null);
    onSubmit(out);
  };

  return (
    <form onSubmit={submit} className="form">
      {fields.length === 0 && <p className="muted">No details needed.</p>}
      {fields.map(([k, p]) => <Field key={k} schema={schema} k={k} p={p} value={raw[k] ?? ""} onChange={(v) => set(k, v)} required={required.has(k)}
        form={formContext(fields, raw)} over={choices} />)}
      {err && <div className="note bad field wide" role="alert">{err}</div>}
      <div className="form-actions">
        {onCancel && <Button kind="ghost" onClick={onCancel}>Cancel</Button>}
        <Button kind="primary" type="submit" disabled={busy}>{busy ? "Saving…" : submitLabel}</Button>
      </div>
    </form>
  );
}

/** The other values a field depends on: the subject (for its experts) and
 * the class division (for its students). */
function formContext(fields: [string, Prop][], raw: Record<string, string>): Record<string, string> | undefined {
  const has = (f: string) => fields.some(([k]) => k === f);
  const out: Record<string, string> = {};
  if (has("subjectId")) out.subjectId = raw.subjectId ?? "";
  if (has("classId")) out.classId = raw.classId ?? "";
  return Object.keys(out).length ? out : undefined;
}

/** datetime-local gives "2026-12-22T10:30"; the API wants RFC 3339. */
export function toApiTimes(v: Values): Values {
  const out: Values = {};
  for (const [k, x] of Object.entries(v)) out[k] = typeof x === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(x) ? new Date(x).toISOString() : x;
  return out;
}
