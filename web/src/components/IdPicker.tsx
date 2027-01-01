// A drop-down of real records for an ID (class, exam, student…), filled
// from the list operation in PICKERS. Falls back to typing the ID when the
// caller may not list them.
import { createContext, useContext, useEffect, useState } from "react";
import { api, fillPath } from "../api/client";
import { allowed, op } from "../api/catalog";
import { pickerFor, rowsOf, type Row } from "../pickers";
import { usePage } from "../pageContext";
import { useSession } from "../session";
import { humanize } from "./ui";

/** Every row of a list: page by page (200 a page) when the list pages,
 * so a school of 450 students offers all of them, up to 5,000. */
async function loadAll(o: NonNullable<ReturnType<typeof op>>, path: string, query: Record<string, string> | undefined, p: NonNullable<ReturnType<typeof pickerFor>>): Promise<Row[]> {
  const pages = o.params.some((x) => x.name === "limit");
  const paged = pages && o.params.some((x) => x.name === "offset");
  const out: Row[] = [];
  for (let offset = 0; offset < 5000; offset += 200) {
    const d = await api(o.method, path, { query: { ...(pages ? { limit: 200 } : {}), ...(paged && offset ? { offset } : {}), ...(query ?? {}) } });
    const rows = rowsOf(d, p);
    out.push(...rows);
    if (!paged || rows.length < 200) break;
  }
  return p.keep ? out.filter(p.keep) : out;
}

/** A tab may fill a record from another list (see Tab.pickers in nav.ts). */
export const PickerOverrides = createContext<Record<string, string>>({});

export function IdPicker({ param, value, onChange, label, autoSingle, query, filter, emptyText }: { param: string; value?: string; onChange: (id: string, label: string) => void; label?: string; autoSingle?: boolean; query?: Record<string, string>;
  /** Offer only the rows this keeps (e.g. divisions of one standard). */
  filter?: (r: Row) => boolean; emptyText?: string }) {
  const s = useSession();
  const page = usePage();
  const over = useContext(PickerOverrides);
  const p = pickerFor(over[param] ?? param, s.user?.role);
  const [allRows, setRows] = useState<Row[] | null>(null);
  const rows = allRows && filter ? allRows.filter(filter) : allRows;
  const [failed, setFailed] = useState(false);
  const listOp = p ? op(p.list) : undefined;
  const can = !!listOp && !!s.user && allowed(listOp, s.user.role, s.permissions, s.blocked);
  const missing = p?.needs?.filter((n) => !page.values[n]) ?? [];
  const deps = (p?.needs ?? []).map((n) => page.values[n]).join("|") + "|" + JSON.stringify(query ?? {});

  useEffect(() => {
    if (!p || !can || missing.length) return;
    let live = true;
    setRows(null);
    loadAll(listOp!, fillPath(listOp!.path, page.values), query, p)
      .then((rows) => live && setRows(rows))
      .catch(() => live && setFailed(true));
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [param, can, deps, page.version, s.schoolId]);

  // A page whose record has only one choice (a teacher's one division)
  // picks it, so the person lands on their work, not on a drop-down.
  useEffect(() => {
    if (autoSingle && !value && rows?.length === 1 && p) onChange(p.id(rows[0]), p.label(rows[0]));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rows, autoSingle]);

  // An academic year starts at the current one, the year most work is in.
  useEffect(() => {
    if (!/^year_(id|name)$/.test(param) || value || !rows || !p) return;
    const cur = rows.find((r) => r.isCurrent === true);
    if (cur) onChange(p.id(cur), p.label(cur));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rows]);

  const name = label ?? humanize(param.replace(/_id$/, ""));
  if (!p || !can || failed) {
    return (
      <label className="field"><span>{name} ID</span>
        <input aria-label={`${name} ID`} value={value ?? ""} onChange={(e) => onChange(e.target.value.trim(), e.target.value.trim())} placeholder="Paste the ID" />
      </label>
    );
  }
  if (missing.length) return <div className="field"><span>{name}</span><div className="muted">Choose {missing.map((m) => humanize(m.replace(/_id$/, ""))).join(", ")} first</div></div>;
  return (
    <label className="field"><span>{name}</span>
      <select aria-label={name} value={value ?? ""} onChange={(e) => {
        const r = rows?.find((x) => p.id(x) === e.target.value);
        onChange(e.target.value, r ? p.label(r) : e.target.value);
      }}>
        <option value="">{!rows ? "Loading…" : rows.length ? `Choose ${name.toLowerCase()}…` : emptyText ? emptyText : query?.subjectId ? "No teacher is an expert in this subject yet" : `No ${name.toLowerCase()} yet`}</option>
        {rows?.map((r) => <option key={p.id(r)} value={p.id(r)}>{p.label(r) || p.id(r)}</option>)}
      </select>
    </label>
  );
}

/** Several records at once (divisions of a fee plan, students of a
 * meeting): tick boxes over the same list; the value is "id1,id2". */
export function IdMultiPicker({ param, value, onChange, label, query }: { param: string; value?: string; onChange: (ids: string) => void; label?: string; query?: Record<string, string> }) {
  const s = useSession();
  const page = usePage();
  const p = pickerFor(param, s.user?.role);
  const [rows, setRows] = useState<Row[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [filter, setFilter] = useState("");
  const listOp = p ? op(p.list) : undefined;
  const can = !!listOp && !!s.user && allowed(listOp, s.user.role, s.permissions, s.blocked);
  const missing = p?.needs?.filter((n) => !page.values[n]) ?? [];
  const q = JSON.stringify(query ?? {});
  useEffect(() => {
    if (!p || !can || missing.length) return;
    let live = true;
    setRows(null);
    loadAll(listOp!, fillPath(listOp!.path, page.values), query, p)
      .then((rows) => live && setRows(rows))
      .catch(() => live && setFailed(true));
    return () => { live = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [param, can, s.schoolId, q]);
  const name = label ?? humanize(param.replace(/_id$/, ""));
  const on = new Set((value ?? "").split(",").filter(Boolean));
  if (!p || !can || failed) return (
    <label className="field wide"><span>{name}</span>
      <input aria-label={name} value={value ?? ""} onChange={(e) => onChange(e.target.value)} placeholder="IDs, comma separated" /></label>
  );
  const shown = (rows ?? []).filter((r) => !filter || p.label(r).toLowerCase().includes(filter.toLowerCase()));
  const toggle = (id: string, yes: boolean) => { const n = new Set(on); if (yes) n.add(id); else n.delete(id); onChange([...n].join(",")); };
  return (
    <div className="field wide"><span>{name}{on.size > 0 && <span className="hint"> · {on.size} chosen</span>}</span>
      {!rows ? <div className="muted">Loading…</div> : rows.length === 0 ? <div className="muted">No {name.toLowerCase()} yet</div> : (
        <>
          {rows.length > 8 && <input aria-label={`Search ${name.toLowerCase()}`} placeholder="Type to filter…" value={filter} onChange={(e) => setFilter(e.target.value)} />}
          <div className="ticks" role="group" aria-label={name}>
            {rows.length > 1 && <label className="tick"><input type="checkbox" checked={rows.every((r) => on.has(p.id(r)))} onChange={(e) => onChange(e.target.checked ? rows.map(p.id).join(",") : "")} /> <b>All</b></label>}
            {shown.map((r) => <label key={p.id(r)} className="tick"><input type="checkbox" checked={on.has(p.id(r))} onChange={(e) => toggle(p.id(r), e.target.checked)} /> {p.label(r) || p.id(r)}</label>)}
          </div>
        </>
      )}
    </div>
  );
}
