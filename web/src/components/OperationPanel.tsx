// One API operation on screen.
//   GET  -> loads when its IDs are known and shows the result; rows of a
//           list get a "Select" button that sets the ID for the next step.
//   CSV/PDF -> a Download button (the token never goes into a URL).
//   POST/PUT/DELETE -> a button that opens a form built from the request
//           schema; DELETE asks for confirmation. Lists reload afterwards.
import { useEffect, useState } from "react";
import { api, download, fillPath, newIdempotencyKey } from "../api/client";
import { op as getOp, schemas, type Operation } from "../api/catalog";
import { fixedFor, usePage } from "../pageContext";
import { fieldParam, rowPicker, rowsOf, type Row } from "../pickers";
import { useSession } from "../session";
import { DataView } from "./DataView";
import { IdPicker } from "./IdPicker";
import { SchemaForm, toApiTimes, type Values } from "./SchemaForm";
import { Button, Card, ErrorNote, Modal, Spinner, humanize } from "./ui";

export const shortKey = (o: Operation) => o.key.replace("/v1/schools/{school_id}", "~");
const pathParams = (o: Operation) => o.params.filter((p) => p.in === "path").map((p) => p.name);
const queryParams = (o: Operation) => o.params.filter((p) => p.in === "query" && !["limit", "offset"].includes(p.name));

function useMissing(o: Operation) {
  const page = usePage();
  return pathParams(o).filter((n) => !page.values[n]);
}

/** Pickers for the path IDs an operation still needs. */
export function NeedIds({ names }: { names: string[] }) {
  const page = usePage();
  return (
    <div className="pickers">
      {names.map((n) => (
        <IdPicker key={n} param={n} value={page.picked[n]?.id} onChange={(id, label) => page.pick(n, id ? { id, label } : null)} />
      ))}
    </div>
  );
}

export function GetPanel({ o, compact }: { o: Operation; compact?: boolean }) {
  const page = usePage();
  const missing = useMissing(o);
  const [query, setQuery] = useState<Record<string, string>>({});
  const [data, setData] = useState<unknown>(undefined);
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [offset, setOffset] = useState(0);
  const paged = o.params.some((p) => p.name === "offset");
  const needQuery = o.params.filter((p) => p.in === "query" && (p.required || p.name === "q") && !query[p.name]).map((p) => p.name);
  const ready = missing.length === 0 && needQuery.length === 0;
  const key = pathParams(o).map((n) => page.values[n]).join("|") + JSON.stringify(query) + offset + page.version;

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
  const actions = selectable ? (r: Row) => {
    const id = picker!.id(r);
    const on = page.picked[param!]?.id === id;
    return <Button kind={on ? "primary" : "link"} aria-pressed={on} onClick={() => page.pick(param!, on ? null : { id, label: picker!.label(r) })}>{on ? "Selected" : "Select"}</Button>;
  } : undefined;

  if (o.binary) {
    const ext = o.binary.includes("pdf") ? "pdf" : "csv";
    return (
      <Card title={o.summary}>
        {missing.length ? <NeedIds names={missing} /> : (
          <Button onClick={() => download(fillPath(o.path, page.values), `${o.summary.replace(/\W+/g, "-").toLowerCase()}.${ext}`).catch(setErr)}>
            Download {ext.toUpperCase()}
          </Button>
        )}
        <ErrorNote error={err} />
      </Card>
    );
  }
  return (
    <Card title={o.summary} actions={!compact && o.description ? <details className="help"><summary>About</summary><p>{o.description}</p></details> : undefined}>
      {missing.length > 0 && <NeedIds names={missing} />}
      {queryParams(o).length > 0 && (
        <div className="filters">
          {queryParams(o).map((p) => fieldParam(p.name) ? (
            <IdPicker key={p.name} param={fieldParam(p.name)!} label={humanize(p.name).replace(/ ID$/i, "")} value={query[p.name]}
              onChange={(id) => { setOffset(0); setQuery((q) => ({ ...q, [p.name]: id })); }} />
          ) : (
            <label key={p.name} className="field small"><span>{humanize(p.name)}</span>
              <input type={/(date|^from$|^to$|asOf)/i.test(p.name) ? "date" : "text"}
                value={query[p.name] ?? ""} placeholder={p.description}
                onChange={(e) => { setOffset(0); setQuery((q) => ({ ...q, [p.name]: e.target.value })); }} /></label>
          ))}
        </div>
      )}
      {missing.length === 0 && needQuery.length > 0 && <p className="muted">Type {needQuery.map(humanize).join(", ").toLowerCase()} to search.</p>}
      {ready && busy && <Spinner />}
      <ErrorNote error={err} />
      {ready && !busy && !err && <DataView data={data} actions={actions} />}
      {paged && ready && (
        <div className="pager">
          <Button disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 50))}>Previous</Button>
          <Button disabled={!Array.isArray(data) || data.length < 50} onClick={() => setOffset(offset + 50)}>Next</Button>
        </div>
      )}
    </Card>
  );
}

const VERB: Record<string, string> = { POST: "Save", PUT: "Save changes", PATCH: "Save changes", DELETE: "Delete" };

export function ActionButton({ o, label, initial, onDone }: { o: Operation; label?: string; initial?: Values; onDone?: (r: unknown) => void }) {
  const page = usePage();
  const s = useSession();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [result, setResult] = useState<unknown>(undefined);
  const [query, setQuery] = useState<Record<string, string>>({});
  const missing = useMissing(o);
  const hide = fixedFor(s.user?.role).map((p) => p.replace(/_id$/, "") + "Id")
    .concat(s.user?.role === "PARENT" || s.user?.role === "STUDENT" ? ["studentUserId", "subjectUserId"] : []);

  const run = async (body?: Values) => {
    setBusy(true);
    setErr(null);
    try {
      const r = await api(o.method, fillPath(o.path, page.values), {
        query, body: o.body ? toApiTimes(withFixedIds(body ?? {})) : undefined,
        idempotencyKey: o.method === "POST" ? newIdempotencyKey() : undefined,
      });
      setResult(r ?? { done: true });
      page.bump();
      onDone?.(r);
    } catch (e) {
      setErr(e);
    } finally {
      setBusy(false);
    }
  };

  // A parent or student never picks the child: it is the selected child
  // or themself. The server checks it again.
  const withFixedIds = (b: Values): Values => {
    const sid = page.values.student_id;
    if ((s.user?.role === "PARENT" || s.user?.role === "STUDENT") && sid) {
      const fields = schemas[(o.body ?? "").replace("[]", "")]?.properties ?? {};
      for (const f of ["studentId", "studentUserId", "userId", "subjectUserId"]) if (f in fields && b[f] === undefined) b = { ...b, [f]: sid };
    }
    return b;
  };
  const title = label ?? o.summary;
  return (
    <>
      <Button kind={o.method === "DELETE" ? "danger" : "secondary"} onClick={() => { setOpen(true); setResult(undefined); setErr(null); }}>{title}</Button>
      {open && (
        <Modal title={title} onClose={() => setOpen(false)}>
          {o.description && <p className="caption">{o.description}</p>}
          {missing.length > 0 && <NeedIds names={missing} />}
          {queryParams(o).map((p) => (
            <label key={p.name} className="field"><span>{humanize(p.name)}{p.required ? " *" : ""}</span>
              <input value={query[p.name] ?? ""} placeholder={p.description} onChange={(e) => setQuery((q) => ({ ...q, [p.name]: e.target.value }))} /></label>
          ))}
          {result !== undefined ? (
            <div><div className="note good" role="status">Done.</div><DataView data={result} /><div className="form-actions"><Button kind="primary" onClick={() => setOpen(false)}>Close</Button></div></div>
          ) : missing.length > 0 ? null : o.body ? (
            <SchemaForm schema={o.body} initial={initial} submitLabel={VERB[o.method] ?? "Save"} busy={busy} onSubmit={run} hidden={hide} />
          ) : (
            <div className="form-actions">
              {o.method === "DELETE" && <p>This cannot be undone. Continue?</p>}
              <Button kind={o.method === "DELETE" ? "danger" : "primary"} disabled={busy} onClick={() => run()}>{busy ? "Working…" : o.method === "DELETE" ? "Yes, delete" : "Confirm"}</Button>
            </div>
          )}
          <ErrorNote error={err} />
        </Modal>
      )}
    </>
  );
}

/** A generic tab: the reads it may make as panels, the writes as buttons. */
export function OperationsTab({ keys }: { keys: string[] }) {
  const s = useSession();
  const ops = keys.map(getOp).filter((o) => s.user && (o.public || (o.roles.includes(s.user.role) && (s.user.role !== "STAFF" || !o.staffPermission || s.permissions.includes(o.staffPermission)))));
  const reads = ops.filter((o) => o.method === "GET");
  const writes = ops.filter((o) => o.method !== "GET");
  return (
    <div className="ops">
      {writes.length > 0 && <div className="toolbar">{writes.map((o) => <ActionButton key={o.key} o={o} />)}</div>}
      {reads.map((o) => <GetPanel key={o.key} o={o} />)}
    </div>
  );
}
