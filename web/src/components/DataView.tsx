// Shows any API response: a list of rows as a table, an object as a
// label/value grid, nested lists as nested tables. Status fields become
// chips; money fields are shown in rupees; long IDs are shortened.
import { Fragment, type ReactNode } from "react";
import type { Row } from "../pickers";
import { Chip, Empty, humanize, rupees } from "./ui";

const HIDE = new Set(["schoolId", "createdBy", "updatedBy", "passwordHash"]);
const MONEY = /amount|total|outstanding|fee$|fees$|collected|due$|paid$/i;
const STATUS = /status$|^kind$|^role$|severity|^mode$|category|^type$|requestType/i;

export function cell(k: string, v: unknown): ReactNode {
  if (v === null || v === undefined || v === "") return <span className="muted">—</span>;
  if (typeof v === "boolean") return v ? "Yes" : "No";
  if (typeof v === "number") return MONEY.test(k) ? rupees(v) : v.toLocaleString("en-IN");
  if (typeof v === "string") {
    if (STATUS.test(k) && /^[A-Z_]+$/.test(v)) return <Chip value={v} />;
    if (/^\d{4}-\d{2}-\d{2}T00:00:00Z?$/.test(v)) return v.slice(0, 10);
    if (/^\d{4}-\d{2}-\d{2}T/.test(v)) return new Date(v).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" });
    if (/^[0-9a-f]{8}-[0-9a-f-]{27}$/.test(v)) return <code title={v}>{v.slice(0, 8)}</code>;
    return v;
  }
  if (Array.isArray(v)) {
    if (v.every((x) => typeof x !== "object")) return v.join(", ");
    return <span className="muted">{v.length} item{v.length === 1 ? "" : "s"}</span>;
  }
  return <span className="muted">…</span>;
}

export function columns(rows: Row[]): string[] {
  const seen = new Map<string, number>();
  for (const r of rows.slice(0, 50)) for (const [k, v] of Object.entries(r)) {
    // Internal IDs mean nothing to a school user; rows are chosen with "Select".
    if (HIDE.has(k) || k === "id" || /Id$/.test(k) || (v !== null && typeof v === "object" && !Array.isArray(v))) continue;
    seen.set(k, (seen.get(k) ?? 0) + (v === null || v === "" || v === undefined ? 0 : 1));
  }
  const pref = ["firstName", "lastName", "name", "title", "subject", "admissionNumber", "rollNumber", "className", "date", "status"];
  return [...seen.entries()].filter(([, n]) => n > 0).map(([k]) => k)
    .sort((a, b) => (pref.indexOf(a) + 1 || 99) - (pref.indexOf(b) + 1 || 99)).slice(0, 9);
}

export function Table({ rows, actions, caption }: { rows: Row[]; actions?: (r: Row) => ReactNode; caption?: string }) {
  if (!rows.length) return <Empty>Nothing here yet.</Empty>;
  const cols = columns(rows);
  return (
    <div className="table-wrap">
      <table>
        {caption && <caption>{caption}</caption>}
        <thead><tr>{cols.map((c) => <th key={c} scope="col">{humanize(c)}</th>)}{actions && <th><span className="sr-only">Actions</span></th>}</tr></thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={String(r.id ?? r.userId ?? i)}>
              {cols.map((c) => <td key={c}>{cell(c, r[c])}</td>)}
              {actions && <td className="row-actions">{actions(r)}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function DataView({ data, actions }: { data: unknown; actions?: (r: Row) => ReactNode }) {
  if (data === undefined || data === null) return <Empty>No data.</Empty>;
  if (typeof data === "string") return <pre className="pre">{data}</pre>;
  if (Array.isArray(data)) {
    if (data.length && typeof data[0] !== "object") return <p>{data.join(", ")}</p>;
    return <Table rows={data as Row[]} actions={actions} />;
  }
  if (typeof data !== "object") return <p>{String(data)}</p>;
  const obj = data as Row;
  const flat = Object.entries(obj).filter(([k, v]) => !HIDE.has(k) && (v === null || typeof v !== "object" || (Array.isArray(v) && v.every((x) => typeof x !== "object"))));
  const nested = Object.entries(obj).filter(([k, v]) => !HIDE.has(k) && v !== null && typeof v === "object" && !(Array.isArray(v) && v.every((x) => typeof x !== "object")));
  return (
    <div>
      {flat.length > 0 && (
        <dl className="kv">{flat.map(([k, v]) => <Fragment key={k}><dt>{humanize(k)}</dt><dd>{cell(k, v)}</dd></Fragment>)}</dl>
      )}
      {nested.map(([k, v]) => (
        <div key={k} className="nested">
          <h4>{humanize(k)}</h4>
          <DataView data={v} actions={Array.isArray(v) ? actions : undefined} />
        </div>
      ))}
    </div>
  );
}
