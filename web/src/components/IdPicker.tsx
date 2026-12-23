// A drop-down of real records for an ID (class, exam, student…), filled
// from the list operation in PICKERS. Falls back to typing the ID when the
// caller may not list them.
import { useEffect, useState } from "react";
import { api, fillPath } from "../api/client";
import { allowed, op } from "../api/catalog";
import { pickerFor, rowsOf, type Row } from "../pickers";
import { usePage } from "../pageContext";
import { useSession } from "../session";
import { humanize } from "./ui";

export function IdPicker({ param, value, onChange, label, autoSingle }: { param: string; value?: string; onChange: (id: string, label: string) => void; label?: string; autoSingle?: boolean }) {
  const s = useSession();
  const page = usePage();
  const p = pickerFor(param, s.user?.role);
  const [rows, setRows] = useState<Row[] | null>(null);
  const [failed, setFailed] = useState(false);
  const listOp = p ? op(p.list) : undefined;
  const can = !!listOp && !!s.user && allowed(listOp, s.user.role, s.permissions);
  const missing = p?.needs?.filter((n) => !page.values[n]) ?? [];
  const deps = (p?.needs ?? []).map((n) => page.values[n]).join("|");

  useEffect(() => {
    if (!p || !can || missing.length) return;
    let live = true;
    setRows(null);
    api(listOp!.method, fillPath(listOp!.path, page.values), { query: listOp!.params.some((x) => x.name === "limit") ? { limit: 200 } : undefined })
      .then((d) => live && setRows(rowsOf(d, p)))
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
        <option value="">{rows ? `Choose ${name.toLowerCase()}…` : "Loading…"}</option>
        {rows?.map((r) => <option key={p.id(r)} value={p.id(r)}>{p.label(r) || p.id(r)}</option>)}
      </select>
    </label>
  );
}
