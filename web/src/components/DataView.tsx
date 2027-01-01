// Shows any API response: a list of rows as a table, an object as a
// label/value grid, nested lists as nested tables. Status fields become
// chips; money fields are shown in rupees; people show as a name with
// initials; internal IDs and bookkeeping timestamps are left out. Long
// lists get a quick filter and sortable columns.
import { orderEntries, orderKeys } from "../fieldOrder";
import { Fragment, useMemo, useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, Search } from "lucide-react";
import type { Row } from "../pickers";
import { useNames } from "../names";
import { Chip, Empty, humanize, initialsOf, rupees } from "./ui";
import { choiceLabel } from "../enums";

const NONE = new Map<string, string>();

const HIDE = new Set(["schoolId", "createdBy", "updatedBy", "passwordHash", "createdAt", "updatedAt", "deletedAt", "prevHash", "hash"]);
const MONEY = /amount|total|outstanding|fee$|fees$|collected|due$|paid$|balance/i;
const STATUS = /status$|^kind$|^role$|severity|^mode$|category|^type$|requestType|userType|priority/i;
const UUIDS = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g;
const isUuid = (v: unknown) => typeof v === "string" && /^[0-9a-f]{8}-[0-9a-f-]{27}$/.test(v);

export function cell(k: string, v: unknown, names: Map<string, string> = NONE): ReactNode {
  if (v === null || v === undefined || v === "") return <span className="muted">—</span>;
  if (typeof v === "boolean") return v ? "Yes" : "No";
  // A standard reads as Nursery, LKG, UKG or Class 4, not as -3 or 4.
  if (typeof v === "number" && /^gradeLevel$/.test(k)) return choiceLabel("gradeLevel", String(v));
  if (typeof v === "number") return <span className="num">{MONEY.test(k) ? rupees(v) : v.toLocaleString("en-IN")}</span>;
  if (typeof v === "string") {
    if (STATUS.test(k) && /^[A-Z_]+$/.test(v)) return <Chip value={v} />;
    if (/^\d{4}-\d{2}-\d{2}(T00:00:00Z?)?$/.test(v)) return new Date(v.slice(0, 10) + "T00:00:00").toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric" });
    if (/^\d{4}-\d{2}-\d{2}T/.test(v)) return new Date(v).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" });
    // An ID is never shown: its name, or a dash (the ID only on hover).
    if (isUuid(v)) return names.get(v) ?? <span className="muted" title={v}>—</span>;
    if (/^[A-Z][A-Z_]{2,}$/.test(v) && !/^(LKG|UKG)$/.test(v)) return humanize(v.toLowerCase());
    // Details text (an audit entry's record of what happened) names people, not IDs.
    if (/details|metadata|changes/i.test(k)) return v.replace(UUIDS, (id) => names.get(id) ?? "—");
    return v;
  }
  if (Array.isArray(v)) {
    if (v.every((x) => typeof x !== "object")) return v.map((x) => <span key={String(x)} className="tag" title={names.has(String(x)) ? String(x) : undefined}>{names.get(String(x)) ?? (isUuid(x) ? "—" : String(x))}</span>);
    const named = v.filter((x) => x && typeof x === "object" && ("name" in x || "firstName" in x)) as Row[];
    // A division reads as its class and section ("6-A"), not just "6".
    const tag = (x: Row) => (x.section ? [x.name, x.section].filter(Boolean).join("-") : String(x.name ?? `${x.firstName} ${x.lastName ?? ""}`));
    if (named.length === v.length) return named.map((x, i) => <span key={i} className="tag">{tag(x)}</span>);
    return <span className="muted">{v.length} item{v.length === 1 ? "" : "s"}</span>;
  }
  return <span className="muted">…</span>;
}

// A row about a person gets one "Name" column (initials + full name).
const PERSON = "__person";
const hasPerson = (rows: Row[]) => rows.some((r) => r.firstName !== undefined && r.lastName !== undefined);

// An ID column is kept only when its IDs have names (and the row does not
// already carry the name, e.g. studentId next to studentName).
const named = (k: string, rows: Row[], names: Map<string, string>) => {
  const base = k.replace(/Ids?$/, "");
  if (rows.some((r) => r[base + "Name"] !== undefined || r[base] !== undefined)) return false;
  const v = rows.find((r) => r[k] !== null && r[k] !== undefined)?.[k];
  return Array.isArray(v) ? v.length > 0 && v.every((x) => names.has(String(x))) : typeof v === "string" && names.has(v);
};

export function columns(rows: Row[], names: Map<string, string> = NONE): string[] {
  const seen = new Map<string, number>();
  const person = hasPerson(rows);
  for (const r of rows.slice(0, 50)) for (const [k, v] of Object.entries(r)) {
    // Internal IDs mean nothing to a school user; names come next to them.
    const idCol = k === "id" || /Ids?$/.test(k) || isUuid(v);
    if (HIDE.has(k) || (idCol && !named(k, rows, names)) || (v !== null && typeof v === "object" && !Array.isArray(v))) continue;
    if (person && (k === "firstName" || k === "lastName")) continue;
    seen.set(k, (seen.get(k) ?? 0) + (v === null || v === "" || v === undefined ? 0 : 1));
  }
  const pref = ["name", "title", "studentName", "subject", "subjectName", "className", "admissionNumber", "rollNumber", "date", "status"];
  const cols = orderKeys([...seen.entries()].filter(([, n]) => n > 0).map(([k]) => k)
    .sort((a, b) => (pref.indexOf(a) + 1 || 99) - (pref.indexOf(b) + 1 || 99))).slice(0, person ? 7 : 8);
  return person ? [PERSON, ...cols] : cols;
}

const colLabel = (c: string) => {
  if (c === PERSON) return "Name";
  if (/.Ids$/.test(c)) { const b = c.slice(0, -3); return humanize(b) + (/(s|x|ch|sh)$/.test(b) ? "es" : "s"); }
  // "classTeacherName" (the name the API sends for classTeacherId) reads "Class teacher".
  return humanize(c.replace(/(.)Id$/, "$1").replace(/^(?!first|last|file|display)(.+)Name$/, "$1"));
};
const plain = (r: Row, c: string, names: Map<string, string>): string => {
  if (c === PERSON) return `${r.firstName ?? ""} ${r.lastName ?? ""}`;
  const v = r[c];
  if (Array.isArray(v)) return v.map((x) => names.get(String(x)) ?? String(x)).join(" ");
  return typeof v === "object" ? JSON.stringify(v ?? "") : names.get(String(v ?? "")) ?? String(v ?? "");
};

export function Table({ rows, actions, caption, selected, onRow }: { rows: Row[]; actions?: (r: Row) => ReactNode; caption?: string; selected?: (r: Row) => boolean; onRow?: (r: Row) => void }) {
  const [q, setQ] = useState("");
  const [sort, setSort] = useState<{ c: string; dir: 1 | -1 } | null>(null);
  const names = useNames();
  const cols = useMemo(() => columns(rows, names), [rows, names]);
  const shown = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    let out = words.length ? rows.filter((r) => { const t = cols.map((c) => plain(r, c, names)).join(" ").toLowerCase(); return words.every((w) => t.includes(w)); }) : rows;
    if (sort) out = [...out].sort((a, b) => {
      const x = typeof a[sort.c] === "number" ? a[sort.c] : plain(a, sort.c, names), y = typeof b[sort.c] === "number" ? b[sort.c] : plain(b, sort.c, names);
      if (typeof x === "number" && typeof y === "number") return (x - y) * sort.dir;
      return String(x ?? "").localeCompare(String(y ?? ""), "en-IN", { numeric: true }) * sort.dir;
    });
    return out;
  }, [rows, q, sort, cols, names]);
  if (!rows.length) return <Empty>Nothing here yet.</Empty>;
  const flip = (c: string) => setSort((s) => (s?.c === c ? (s.dir === 1 ? { c, dir: -1 } : null) : { c, dir: 1 }));
  return (
    <div>
      {rows.length > 6 && (
        <div className="table-tools">
          <div className="quick-find"><Search size={15} aria-hidden /><input type="search" aria-label="Filter rows" placeholder="Filter…" value={q} onChange={(e) => setQ(e.target.value)} /></div>
          <div className="grow" />
          <span className="count">{shown.length === rows.length ? `${rows.length} rows` : `${shown.length} of ${rows.length}`}</span>
        </div>
      )}
      <div className="table-wrap">
        <table>
          {caption && <caption className="sr-only">{caption}</caption>}
          <thead><tr>{cols.map((c) => {
            const label = colLabel(c);
            const I = sort?.c === c ? (sort.dir === 1 ? ArrowUp : ArrowDown) : ArrowUpDown;
            return (
              <th key={c} scope="col" aria-sort={sort?.c === c ? (sort.dir === 1 ? "ascending" : "descending") : undefined}>
                <button className="sort" onClick={() => flip(c)}>{label}<I size={12} aria-hidden style={{ opacity: sort?.c === c ? 1 : 0.35 }} /></button>
              </th>
            );
          })}{actions && <th><span className="sr-only">Actions</span></th>}</tr></thead>
          <tbody>
            {shown.map((r, i) => (
              <tr key={String(r.id ?? r.userId ?? r.studentUserId ?? i)} className={`${selected?.(r) ? "on" : ""}${onRow ? " clickable" : ""}`} onClick={onRow ? () => onRow(r) : undefined}>
                {cols.map((c) => c === PERSON ? (
                  <td key={c}><span className="person"><span className="avatar soft" aria-hidden>{initialsOf(r.firstName, r.lastName)}</span><span className="cell-main">{String(r.firstName ?? "")} {String(r.lastName ?? "")}</span></span></td>
                ) : <td key={c} className={c === cols[0] ? "cell-main" : undefined}>{cell(c, r[c], names)}</td>)}
                {actions && <td className="row-actions" onClick={(e) => e.stopPropagation()}>{actions(r)}</td>}
              </tr>
            ))}
          </tbody>
        </table>
        {shown.length === 0 && <Empty icon={Search}>No row matches “{q}”.</Empty>}
      </div>
    </div>
  );
}

export function DataView({ data, actions, selected }: { data: unknown; actions?: (r: Row) => ReactNode; selected?: (r: Row) => boolean }) {
  const names = useNames();
  if (data === undefined || data === null) return <Empty>No data.</Empty>;
  if (typeof data === "string") return <pre className="pre">{data}</pre>;
  if (Array.isArray(data)) {
    if (data.length && typeof data[0] !== "object") return <p>{data.map((x) => <span key={String(x)} className="tag">{String(x)}</span>)}</p>;
    return <Table rows={data as Row[]} actions={actions} selected={selected} />;
  }
  if (typeof data !== "object") return <p>{String(data)}</p>;
  const obj = data as Row;
  // An ID is shown only by its name; an ID whose name the API sent beside it is left out.
  const keep = ([k, v]: [string, unknown]) => !HIDE.has(k) && !(k === "id" || (isUuid(v) && !names.has(String(v))) || (/Id$/.test(k) && obj[k.replace(/Id$/, "Name")] !== undefined));
  const simple = (v: unknown) => v === null || typeof v !== "object" || (Array.isArray(v) && v.every((x) => typeof x !== "object"));
  const flat = orderEntries(Object.entries(obj).filter(keep).filter(([, v]) => simple(v)));
  const nested = Object.entries(obj).filter(keep).filter(([, v]) => !simple(v));
  return (
    <div>
      {flat.length > 0 && (
        <dl className="kv">{flat.map(([k, v]) => <Fragment key={k}><dt>{colLabel(k)}</dt><dd>{cell(k, v, names)}</dd></Fragment>)}</dl>
      )}
      {nested.map(([k, v]) => (
        <div key={k} className="nested">
          <h4>{humanize(k)}</h4>
          <DataView data={v} actions={Array.isArray(v) ? actions : undefined} selected={selected} />
        </div>
      ))}
    </div>
  );
}
