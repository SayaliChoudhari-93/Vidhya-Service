// A form built from a request schema in the API spec: text, numbers,
// dates, yes/no, choices from enums, ID pickers for *Id fields, lists, and
// JSON for nested objects. Required fields are marked and checked.
import { useState, type FormEvent } from "react";
import { schemas, type Prop } from "../api/catalog";
import { fieldParam } from "../pickers";
import { enumFor } from "../enums";
import { IdPicker } from "./IdPicker";
import { Button, humanize } from "./ui";

export type Values = Record<string, unknown>;

const isDate = (k: string, p: Prop) => p.format === "date" || /(Date|On|Day|^date|^from|^to|Until|From|DueBy|Opens|Closes)$/.test(k) && p.type === "string" && !/At$/.test(k);
const isDateTime = (k: string, p: Prop) => p.format === "date-time" || (/At$/.test(k) && p.type === "string");
// A time of day ("08:00"): the API takes HH:MM in 24-hour form, which is
// exactly what a time input sends whatever the browser shows.
const isTime = (k: string, p: Prop) => p.type === "string" && /(^t|T)ime$/.test(k);
const isSecret = (k: string) => /password|secret|code$|token/i.test(k);
const isLong = (k: string) => /description|body|message|reason|note|details|remarks|text|agenda|resolution|address|outcome/i.test(k);

export function fieldsOf(schema?: string): [string, Prop][] {
  if (!schema) return [];
  const s = schemas[schema.replace("[]", "")];
  return s ? Object.entries(s.properties) : [];
}

function convert(p: Prop, raw: string): unknown {
  if (raw === "") return undefined;
  if (p.type === "integer") return parseInt(raw, 10);
  if (p.type === "number") return parseFloat(raw);
  if (p.type === "array" && p.items !== "object" && !p.ref) return raw.split(",").map((x) => x.trim()).filter(Boolean).map((x) => (p.items === "integer" ? parseInt(x, 10) : x));
  if (p.type === "object" || p.ref || p.type === "array") return JSON.parse(raw);
  return raw;
}

export function SchemaForm({ schema, initial, submitLabel, onSubmit, busy, hidden = [], onCancel }: {
  schema?: string; initial?: Values; submitLabel: string; onSubmit: (v: Values) => void; busy?: boolean; hidden?: string[]; onCancel?: () => void;
}) {
  const required = new Set(schemas[(schema ?? "").replace("[]", "")]?.required ?? []);
  const fields = fieldsOf(schema).filter(([k]) => !hidden.includes(k));
  const [raw, setRaw] = useState<Record<string, string>>(() => {
    const r: Record<string, string> = {};
    for (const [k, v] of Object.entries(initial ?? {})) {
      if (v === null || v === undefined) continue;
      // Dates from the API ("2026-07-10T00:00:00Z") fill a date box as "2026-07-10".
      r[k] = typeof v === "object" ? JSON.stringify(v) : typeof v === "string" && /^\d{4}-\d{2}-\d{2}T00:00:00Z?$/.test(v) ? v.slice(0, 10)
        : typeof v === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/.test(v) ? v.slice(0, 16) : String(v);
    }
    return r;
  });
  const [err, setErr] = useState<string | null>(null);
  const set = (k: string, v: string) => setRaw((c) => ({ ...c, [k]: v }));

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const out: Values = {};
    for (const [k, p] of fields) {
      const r = raw[k] ?? "";
      if (required.has(k) && r === "") return setErr(`${humanize(k)} is required`);
      try {
        const v = p.type === "boolean" ? r === "true" : convert(p, r);
        if (v !== undefined) out[k] = v;
      } catch {
        return setErr(`${humanize(k)} must be valid JSON`);
      }
    }
    setErr(null);
    onSubmit(out);
  };

  return (
    <form onSubmit={submit} className="form">
      {fields.length === 0 && <p className="muted">No details needed.</p>}
      {fields.map(([k, p]) => {
        const label = <>{humanize(k)}{required.has(k) && <span className="req" aria-hidden>*</span>}{required.has(k) && <span className="sr-only"> (required)</span>}</>;
        const param = fieldParam(k);
        if (param && p.type === "string") return <IdPicker key={k} param={param} label={humanize(k).replace(/ ID$/i, "")} value={raw[k]} onChange={(id) => set(k, id)} />;
        if (p.type === "boolean") return <label key={k} className="check"><span className="switch"><input type="checkbox" checked={raw[k] === "true"} onChange={(e) => set(k, String(e.target.checked))} /><span /></span> {humanize(k)}</label>;
        const choices = p.enum ?? (p.type === "string" ? enumFor(schema, k) : undefined);
        if (choices) return (
          <label key={k} className="field"><span>{label}</span>
            <select aria-label={humanize(k)} value={raw[k] ?? ""} onChange={(e) => set(k, e.target.value)}>
              <option value="">Choose…</option>{choices.map((x) => <option key={x} value={x}>{humanize(x.toLowerCase().replace(/_/g, " "))}</option>)}
            </select></label>
        );
        const complex = p.type === "object" || !!p.ref || (p.type === "array" && (p.items === "object" || !p.items));
        if (complex || isLong(k)) return (
          <label key={k} className="field wide"><span>{label}{complex && <span className="hint"> · JSON</span>}</span>
            <textarea rows={complex ? 5 : 3} value={raw[k] ?? ""} onChange={(e) => set(k, e.target.value)} placeholder={complex ? (p.type === "array" ? "[ { … } ]" : "{ … }") : p.description} /></label>
        );
        return (
          <label key={k} className="field"><span>{label}</span>
            <input
              type={isSecret(k) ? "password" : p.type === "integer" || p.type === "number" ? "number" : isTime(k, p) ? "time" : isDate(k, p) ? "date" : isDateTime(k, p) ? "datetime-local" : "text"}
              step={p.type === "number" ? "0.01" : undefined}
              autoComplete={isSecret(k) ? "new-password" : "off"}
              value={raw[k] ?? ""} onChange={(e) => set(k, e.target.value)}
              placeholder={p.type === "array" ? "comma, separated" : p.description} />
          </label>
        );
      })}
      {err && <div className="note bad field wide" role="alert">{err}</div>}
      <div className="form-actions">
        {onCancel && <Button kind="ghost" onClick={onCancel}>Cancel</Button>}
        <Button kind="primary" type="submit" disabled={busy}>{busy ? "Saving…" : submitLabel}</Button>
      </div>
    </form>
  );
}

/** datetime-local gives "2026-12-22T10:30"; the API wants RFC 3339. */
export function toApiTimes(v: Values): Values {
  const out: Values = {};
  for (const [k, x] of Object.entries(v)) out[k] = typeof x === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(x) ? new Date(x).toISOString() : x;
  return out;
}
