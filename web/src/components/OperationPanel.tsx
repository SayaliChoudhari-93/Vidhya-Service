// One API operation on screen.
//   GET  -> loads when its IDs are known and shows the result. Required
//           filters are filled from context (the academic year in the top
//           bar, this month) so a list never opens on an error. Rows of a
//           list get a "Select" button that sets the ID for the next step,
//           and a "⋯" menu with the writes that act on that row (edit,
//           delete, approve…), so the toolbar keeps only "create" actions.
//   CSV/PDF -> a Download button (the token never goes into a URL).
//   POST/PUT/DELETE -> a drawer with a form built from the request schema;
//           DELETE asks for confirmation. A save shows a toast and lists
//           reload; a result worth reading (codes, links) stays on screen.
import { RescheduleButton } from "./Reschedule";
import { choiceLabel, OP_CHOICES, queryChoices } from "../enums";
import { orderKeys } from "../fieldOrder";
import { useEffect, useRef, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { Check, ChevronDown, Download, Info, MoreHorizontal, Pencil, Plus, Trash2, Zap } from "lucide-react";
import { api, download, fillPath, newIdempotencyKey } from "../api/client";
import { op as getOp, schemas, type Operation } from "../api/catalog";
import { fixedFor, usePage } from "../pageContext";
import { fieldParam, rowPicker, rowsOf, type Row } from "../pickers";
import { useSession } from "../session";
import { DataView } from "./DataView";
import { IdPicker } from "./IdPicker";
import { SchemaForm, toApiTimes, type Values } from "./SchemaForm";
import { Button, Card, ErrorNote, Modal, Note, Skeleton, humanize, useToast } from "./ui";

export const shortKey = (o: Operation) => o.key.replace("/v1/schools/{school_id}", "~");
const pathParams = (o: Operation) => o.params.filter((p) => p.in === "path").map((p) => p.name);
const queryParams = (o: Operation) => {
  const ps = o.params.filter((p) => p.in === "query" && !["limit", "offset"].includes(p.name));
  const by = new Map(ps.map((p) => [p.name, p]));
  return orderKeys(ps.map((p) => p.name)).map((n) => by.get(n)!);
};
const thisMonth = () => new Date(Date.now() + 5.5 * 3600_000).toISOString().slice(0, 7);

/** Query values a list can start with, from what the page already knows. */
function defaultQuery(o: Operation, values: Record<string, string | undefined>): Record<string, string> {
  const q: Record<string, string> = {};
  for (const p of queryParams(o)) {
    if (p.name === "academicYearId" && values.year_id) q[p.name] = values.year_id;
    if (p.name === "month") q[p.name] = thisMonth();
    if (p.name === "months") q[p.name] = "6";
  }
  return q;
}

const sentence = (m = "") => (m ? m.charAt(0).toUpperCase() + m.slice(1) + (/[.!?]$/.test(m) ? "" : ".") : "");

/** "List fee items" -> "Fee items": the panel is the list, not the verb. */
export const panelTitle = (s: string) => s.replace(/^(List|Get|Show|View) (all |the |a |an )?/i, "").replace(/^./, (c) => c.toUpperCase());

function useMissing(o: Operation, extra?: Record<string, string>) {
  const page = usePage();
  return pathParams(o).filter((n) => !(extra?.[n] ?? page.values[n]));
}

/** Pickers for the path IDs an operation still needs. */
export function NeedIds({ names }: { names: string[] }) {
  const page = usePage();
  return (
    <div className="pickers">
      {names.map((n) => (
        <IdPicker key={n} param={n} autoSingle value={page.picked[n]?.id} onChange={(id, label) => page.pick(n, id ? { id, label } : null)} />
      ))}
    </div>
  );
}

function RowMenu({ ops, param, row, id }: { ops: Operation[]; param: string; row: Row; id: string }) {
  const [open, setOpen] = useState(false);
  const [run, setRun] = useState<Operation | null>(null);
  const [pos, setPos] = useState<CSSProperties>({});
  const ref = useRef<HTMLDivElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  // The menu floats over the page (position: fixed, placed from its button),
  // so a table's scroll box can never cut it off. It opens upward when
  // there is more room above, and follows the button when anything scrolls.
  const place = () => {
    if (!ref.current) return;
    const r = ref.current.getBoundingClientRect();
    const need = Math.min(ops.length * 44 + 16, window.innerHeight * 0.7);
    const below = window.innerHeight - r.bottom;
    const right = Math.max(8, window.innerWidth - r.right);
    setPos(below >= need || below >= r.top
      ? { position: "fixed", top: r.bottom + 4, right, maxHeight: Math.max(160, below - 12) }
      : { position: "fixed", bottom: window.innerHeight - r.top + 4, right, maxHeight: Math.max(160, r.top - 12) });
  };
  useEffect(() => {
    if (!open) return;
    const h = (e: MouseEvent) => {
      const t = e.target as Node;
      if (!ref.current?.contains(t) && !menuRef.current?.contains(t)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", h);
    document.addEventListener("keydown", esc);
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, true);
    return () => { document.removeEventListener("mousedown", h); document.removeEventListener("keydown", esc); window.removeEventListener("resize", place); window.removeEventListener("scroll", place, true); };
  }, [open]); // eslint-disable-line react-hooks/exhaustive-deps
  const toggle = () => {
    if (!open) place();
    setOpen(!open);
  };
  const label = String(row.name ?? row.title ?? (row.firstName ? `${row.firstName} ${row.lastName ?? ""}` : ""));
  return (
    <div className="dots" ref={ref}>
      <Button kind="ghost" size="sm" icon={MoreHorizontal} aria-label={`Actions${label ? " for " + label : ""}`} aria-haspopup="menu" aria-expanded={open} onClick={toggle} />
      {/* Drawn on the page body, so no table box or transformed parent can
          clip or shift it. */}
      {open && createPortal(
        <div className="dots-menu" role="menu" style={pos} ref={menuRef}>
          {ops.map((o) => {
            const I = o.method === "DELETE" ? Trash2 : o.method === "PUT" || o.method === "PATCH" ? Pencil : Zap;
            return <button key={o.key} role="menuitem" className={o.method === "DELETE" ? "danger" : ""} onClick={() => { setOpen(false); setRun(o); }}><I size={16} aria-hidden />{o.summary}</button>;
          })}
        </div>,
        document.body,
      )}
      {run && <ActionDialog o={run} values={{ [param]: id }} initial={run.method === "PUT" || run.method === "PATCH" ? row : undefined} subtitle={label || undefined} onClose={() => setRun(null)} />}
    </div>
  );
}

export function GetPanel({ o, compact, rowOps = [] }: { o: Operation; compact?: boolean; rowOps?: Operation[] }) {
  const page = usePage();
  const missing = useMissing(o);
  const [query, setQuery] = useState<Record<string, string>>(() => defaultQuery(o, page.values));
  const [data, setData] = useState<unknown>(undefined);
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [offset, setOffset] = useState(0);
  const paged = o.params.some((p) => p.name === "offset");
  const needQuery = o.params.filter((p) => p.in === "query" && (p.required || p.name === "q") && !query[p.name]).map((p) => p.name);
  const ready = missing.length === 0 && needQuery.length === 0;
  const key = pathParams(o).map((n) => page.values[n]).join("|") + JSON.stringify(query) + offset + page.version;
  // The year in the top bar may arrive after the panel: fill it in then.
  useEffect(() => {
    const d = defaultQuery(o, page.values);
    if (Object.keys(d).some((k) => !query[k])) setQuery((q) => ({ ...d, ...Object.fromEntries(Object.entries(q).filter(([, v]) => v)) }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page.values.year_id]);

  useEffect(() => {
    if (!ready || o.binary) return;
    let live = true;
    setBusy(true);
    setErr(null);
    api(o.method, fillPath(o.path, page.values), { query: { ...query, ...(paged ? { limit: 50, offset } : {}) } })
      .then((d) => live && setData(d))
      .catch((e) => live && (setErr(e), setData(undefined)))
      .finally(() => live && setBusy(false));
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, ready]);

  const rp = rowPicker(shortKey(o));
  const param = rp?.param;
  const picker = rp?.picker;
  const rows = picker ? rowsOf(data, picker) : [];
  const selectable = !!picker && rows.length > 0;
  const myRowOps = param ? rowOps.filter((w) => pathParams(w).includes(param)) : [];
  // A meeting's time is changed with its own dialog, shown on the row.
  const canReschedule = param === "meeting_id" && myRowOps.some((w) => shortKey(w) === "PUT ~/meetings/{meeting_id}");
  const actions = selectable ? (r: Row) => {
    const id = picker!.id(r);
    const on = page.picked[param!]?.id === id;
    return (
      <span className="split">
        <Button kind={on ? "primary" : "link"} size="sm" icon={on ? Check : undefined} aria-pressed={on} onClick={() => page.pick(param!, on ? null : { id, label: picker!.label(r) })}>{on ? "Selected" : "Select"}</Button>
        {canReschedule && <RescheduleButton row={r} id={id} />}
        {myRowOps.length > 0 && <RowMenu ops={myRowOps} param={param!} row={r} id={id} />}
      </span>
    );
  } : undefined;

  if (o.binary) {
    const ext = o.binary.includes("pdf") ? "pdf" : "csv";
    return (
      <Card title={o.summary} icon={Download}>
        {missing.length ? <NeedIds names={missing} /> : (
          <Button icon={Download} onClick={() => download(fillPath(o.path, page.values), `${o.summary.replace(/\W+/g, "-").toLowerCase()}.${ext}`).catch(setErr)}>
            Download {ext.toUpperCase()}
          </Button>
        )}
        <ErrorNote error={err} />
      </Card>
    );
  }
  return (
    <Card title={panelTitle(o.summary)} actions={!compact && o.description ? <details className="help"><summary><Info size={14} aria-hidden />About</summary><p>{o.description}</p></details> : undefined}>
      {missing.length > 0 && <NeedIds names={missing} />}
      {queryParams(o).length > 0 && (
        <div className="filters">
          {queryParams(o).map((p) => fieldParam(p.name) ? (
            <IdPicker key={p.name} param={fieldParam(p.name)!} label={humanize(p.name).replace(/ ID$/i, "")} value={query[p.name]}
              onChange={(id) => { setOffset(0); setQuery((q) => ({ ...q, [p.name]: id })); }} />
          ) : (
            queryChoices(p.name, p.description) ? (
              <label key={p.name} className="field small"><span>{humanize(p.name)}</span>
                <select aria-label={humanize(p.name)} value={query[p.name] ?? ""} onChange={(e) => { setOffset(0); setQuery((q) => ({ ...q, [p.name]: e.target.value })); }}>
                  <option value="">All</option>{queryChoices(p.name, p.description)!.map((c) => <option key={c} value={c}>{choiceLabel(p.name, c)}</option>)}
                </select></label>
            ) : (
            <label key={p.name} className="field small"><span>{humanize(p.name)}</span>
              <input type={p.name === "month" ? "month" : /(date|^from$|^to$|asOf)/i.test(p.name) ? "date" : p.name === "months" ? "number" : "text"}
                value={query[p.name] ?? ""} placeholder={p.description}
                onChange={(e) => { setOffset(0); setQuery((q) => ({ ...q, [p.name]: e.target.value })); }} /></label>
            )
          ))}
        </div>
      )}
      {missing.length === 0 && needQuery.length > 0 && <p className="muted">Type {needQuery.map(humanize).join(", ").toLowerCase()} to search.</p>}
      {ready && busy && data === undefined && <Skeleton />}
      {(err as { status?: number } | null)?.status === 404
        // A record that does not exist yet (no privacy notice, fees not yet
        // approved) is a state to explain, not an error to report.
        ? <Note tone="info"><strong>Nothing here yet.</strong> {sentence((err as Error).message)}</Note>
        : <ErrorNote error={err} />}
      {ready && data !== undefined && !err && <div style={{ opacity: busy ? 0.55 : 1, transition: "opacity .15s" }}><DataView data={data} actions={actions} selected={param ? (r) => page.picked[param]?.id === picker!.id(r) : undefined} /></div>}
      {paged && ready && (Array.isArray(data) && (data.length >= 50 || offset > 0)) && (
        <div className="pager">
          <span className="count">Rows {offset + 1}–{offset + (Array.isArray(data) ? data.length : 0)}</span>
          <Button size="sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 50))}>Previous</Button>
          <Button size="sm" disabled={!Array.isArray(data) || data.length < 50} onClick={() => setOffset(offset + 50)}>Next</Button>
        </div>
      )}
    </Card>
  );
}

const VERB: Record<string, string> = { POST: "Save", PUT: "Save changes", PATCH: "Save changes", DELETE: "Delete" };
// A result is shown (not just "Saved.") only when it holds something the
// person must see or copy: a code, a link, a one-time password, or a bulk
// summary. An ordinary saved record (with its createdAt) just closes.
const KEEP = /^(token|password|link|url|secret|otp|summary|created|skipped|errors|count)$|(Token|Password|Link|Url|Secret|Code|Codes)$|^recovery|^invite/;
const worthShowing = (r: unknown) => Array.isArray(r) ? r.length > 0 && typeof r[0] !== "object" : !!r && typeof r === "object" && Object.keys(r as object).some((k) => KEEP.test(k));

/** The drawer that runs one write. `values` sets path IDs (a row's ID). */
export function ActionDialog({ o, label, initial, values, subtitle, onClose, onDone }: {
  o: Operation; label?: string; initial?: Values; values?: Record<string, string>; subtitle?: string; onClose: () => void; onDone?: (r: unknown) => void;
}) {
  const page = usePage();
  const s = useSession();
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [result, setResult] = useState<unknown>(undefined);
  const [query, setQuery] = useState<Record<string, string>>(() => defaultQuery(o, page.values));
  const missing = useMissing(o, values);
  // Some requests are always about the person asking: leave is their own,
  // and a data-rights request is about their own data (only a parent may
  // name a child). Those fields are filled in, never asked.
  // A parent's leave request is for the selected child (set below).
  const selfField = o.key.endsWith("/leave-requests") && o.method === "POST" ? (s.user?.role === "STUDENT" || s.user?.role === "TEACHER" ? "userId" : null)
    : o.key.endsWith("/data-requests") && o.method === "POST" && s.user?.role !== "PARENT" ? "subjectUserId" : null;
  const hide = fixedFor(s.user?.role).map((p) => p.replace(/_id$/, "") + "Id")
    .concat(s.user?.role === "PARENT" || s.user?.role === "STUDENT" ? ["studentUserId", "subjectUserId"] : [])
    .concat(selfField ? [selfField] : [])
    .concat(s.user?.role === "PARENT" && o.key.endsWith("/leave-requests") ? ["userId"] : [])
    // Aadhaar, category and RTE quota are recorded by the school office only.
    .concat(s.user?.role === "PARENT" && o.key.endsWith("/sensitive-profile") ? ["aadhaar", "category", "rteQuota"] : [])
    // A transfer certificate is a student's: staff leave without one.
    .concat(o.key.endsWith("/users/{user_id}/exit") ? ["tcNumber"] : []);
  const title = label ?? o.summary;

  // A parent or student never picks the child: it is the selected child
  // or themself. The server checks it again.
  const withFixedIds = (b: Values): Values => {
    if (selfField && s.user) b = { ...b, [selfField]: s.user.id };
    const sid = page.values.student_id;
    if ((s.user?.role === "PARENT" || s.user?.role === "STUDENT") && sid) {
      const fields = schemas[(o.body ?? "").replace("[]", "")]?.properties ?? {};
      for (const f of ["studentId", "studentUserId", "userId", "subjectUserId"]) if (f in fields && b[f] === undefined) b = { ...b, [f]: sid };
    }
    return b;
  };
  const run = async (body?: Values) => {
    setBusy(true);
    setErr(null);
    try {
      const r = await api(o.method, fillPath(o.path, { ...page.values, ...values }), {
        query, body: o.body ? toApiTimes(withFixedIds(body ?? {})) : undefined,
        idempotencyKey: o.method === "POST" ? newIdempotencyKey() : undefined,
      });
      page.bump();
      onDone?.(r);
      toast(o.method === "DELETE" ? "Deleted." : "Saved.");
      if (worthShowing(r)) setResult(r); else onClose();
    } catch (e) {
      setErr(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal title={title} subtitle={subtitle ?? (o.description ? o.description.split(/(?<=\.)\s/)[0] : undefined)} onClose={onClose} side={o.method !== "DELETE"}>
      {missing.length > 0 && <NeedIds names={missing} />}
      {result !== undefined ? (
        <div><Note tone="good">Done. Keep anything below that you need: it may not be shown again.</Note><DataView data={result} /><div className="form-actions"><Button kind="primary" onClick={onClose}>Close</Button></div></div>
      ) : (
        <>
          {queryParams(o).length > 0 && (
            <div className="form" style={{ marginBottom: 14 }}>
              {queryParams(o).map((p) => fieldParam(p.name) ? (
                <IdPicker key={p.name} param={fieldParam(p.name)!} label={humanize(p.name).replace(/ ID$/i, "")} value={query[p.name]}
                  onChange={(id) => setQuery((q) => ({ ...q, [p.name]: id }))} />
              ) : (
                queryChoices(p.name, p.description) ? (
                  <label key={p.name} className="field"><span>{humanize(p.name)}{p.required && <span className="req">*</span>}</span>
                    <select aria-label={humanize(p.name)} value={query[p.name] ?? ""} onChange={(e) => setQuery((q) => ({ ...q, [p.name]: e.target.value }))}>
                      <option value="">{p.required ? "Choose…" : "Any"}</option>{queryChoices(p.name, p.description)!.map((c) => <option key={c} value={c}>{choiceLabel(p.name, c)}</option>)}
                    </select></label>
                ) : (
                <label key={p.name} className="field"><span>{humanize(p.name)}{p.required && <span className="req">*</span>}</span>
                  <input type={/(date|asOf)/i.test(p.name) ? "date" : "text"} value={query[p.name] ?? ""} placeholder={p.description} onChange={(e) => setQuery((q) => ({ ...q, [p.name]: e.target.value }))} /></label>
                )
              ))}
            </div>
          )}
          {missing.length > 0 ? null : o.body ? (
            <SchemaForm schema={o.body} initial={initial} submitLabel={VERB[o.method] ?? "Save"} busy={busy} onSubmit={run} hidden={hide} onCancel={onClose} choices={OP_CHOICES[shortKey(o)]} />
          ) : (
            <div className="form-actions" style={{ justifyContent: "space-between" }}>
              <p style={{ margin: 0 }}>{o.method === "DELETE" ? "This cannot be undone. Continue?" : "Ready when you are."}</p>
              <span className="split">
                <Button kind="ghost" onClick={onClose}>Cancel</Button>
                <Button kind={o.method === "DELETE" ? "danger" : "primary"} className={o.method === "DELETE" ? "solid" : undefined} disabled={busy} onClick={() => run()}>{busy ? "Working…" : o.method === "DELETE" ? "Yes, delete" : "Confirm"}</Button>
              </span>
            </div>
          )}
        </>
      )}
      <ErrorNote error={err} />
    </Modal>
  );
}

export function ActionButton({ o, label, initial, onDone, primary }: { o: Operation; label?: string; initial?: Values; onDone?: (r: unknown) => void; primary?: boolean }) {
  const [open, setOpen] = useState(false);
  const title = label ?? o.summary;
  const icon = o.method === "DELETE" ? Trash2 : primary ? Plus : o.method === "PUT" ? Pencil : undefined;
  return (
    <>
      <Button kind={o.method === "DELETE" ? "danger" : primary ? "primary" : "secondary"} icon={icon} onClick={() => setOpen(true)}>{title}</Button>
      {open && <ActionDialog o={o} label={label} initial={initial} onClose={() => setOpen(false)} onDone={onDone} />}
    </>
  );
}

function MoreActions({ ops }: { ops: Operation[] }) {
  const [open, setOpen] = useState(false);
  const [run, setRun] = useState<Operation | null>(null);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const h = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", h);
    return () => document.removeEventListener("mousedown", h);
  }, [open]);
  return (
    <div className="dots" ref={ref}>
      <Button aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>More actions <ChevronDown size={15} aria-hidden /></Button>
      {open && (
        <div className="dots-menu" role="menu" style={{ left: 0, right: "auto", minWidth: 280 }}>
          {ops.map((o) => <button key={o.key} role="menuitem" className={o.method === "DELETE" ? "danger" : ""} onClick={() => { setOpen(false); setRun(o); }}>{o.method === "DELETE" ? <Trash2 size={16} aria-hidden /> : <Zap size={16} aria-hidden />}{o.summary}</button>)}
        </div>
      )}
      {run && <ActionDialog o={run} onClose={() => setRun(null)} />}
    </div>
  );
}

/** A generic tab: the reads it may make as panels, the writes as buttons
 *  (create first), or in the "⋯" menu of the row they act on. */
export function OperationsTab({ keys }: { keys: string[] }) {
  const s = useSession();
  const ops = keys.map(getOp).filter((o) => s.user && (o.public || (o.roles.includes(s.user.role) && (s.user.role !== "STAFF" || !o.staffPermission || s.permissions.includes(o.staffPermission)))));
  const reads = ops.filter((o) => o.method === "GET");
  const writes = ops.filter((o) => o.method !== "GET");
  // Writes whose last path ID is the ID of a list shown on this tab.
  const listed = new Set(reads.map((o) => rowPicker(shortKey(o))?.param).filter(Boolean) as string[]);
  const onRow = (w: Operation) => { const ps = pathParams(w).filter((p) => p !== "school_id"); return ps.length > 0 && listed.has(ps[ps.length - 1]); };
  const rowOps = writes.filter(onRow);
  const bar = writes.filter((w) => !onRow(w));
  const primary = bar.find((w) => w.method === "POST" && pathParams(w).every((p) => p === "school_id")) ?? bar.find((w) => w.method === "POST");
  const rest = bar.filter((w) => w !== primary);
  const inline = rest.slice(0, primary ? 2 : 3);
  const more = rest.slice(inline.length);
  return (
    <div className="ops">
      {bar.length > 0 && (
        <div className="toolbar">
          {primary && <ActionButton o={primary} primary />}
          {inline.map((o) => <ActionButton key={o.key} o={o} />)}
          {more.length > 0 && <MoreActions ops={more} />}
        </div>
      )}
      {reads.map((o) => <GetPanel key={o.key} o={o} rowOps={rowOps} />)}
      {reads.length === 0 && rowOps.length > 0 && <div className="toolbar">{rowOps.map((o) => <ActionButton key={o.key} o={o} />)}</div>}
    </div>
  );
}
