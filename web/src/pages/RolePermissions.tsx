// Role permissions: what teachers, accountants, parents, students and the
// principal may do at this school. Every permission starts at its default;
// the principal switches those of teachers, accountants, parents and
// students, and the platform admin also the principal's. The server is the
// judge (it refuses anything the caller may not change); this screen only
// shows the switches and saves the ones changed.
import { useMemo, useState } from "react";
import { RotateCcw, ShieldCheck } from "lucide-react";
import { api, fillPath } from "../api/client";
import { expand } from "../api/catalog";
import { Button, Card, Chip, ErrorNote, Note, Segmented, Skeleton, useToast } from "../components/ui";
import { usePage } from "../pageContext";
import { useSession } from "../session";
import { useLoad } from "./hooks";

type Cap = { key: string; group: string; label: string; description: string; defaultOn: boolean; on: boolean; changed: boolean };
type RoleView = { role: string; configurable: boolean; capabilities: Cap[] };

const ROLE_LABEL: Record<string, string> = { TEACHER: "Teachers", ACCOUNTANT: "Accountants", PARENT: "Parents", STUDENT: "Students", PRINCIPAL: "Principal" };

export function RolePermissionsView() {
  const page = usePage();
  const s = useSession();
  const toast = useToast();
  const list = useLoad<RoleView[]>("GET ~/role-permissions");
  const [role, setRole] = useState("TEACHER");
  const [draft, setDraft] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const view = list.data?.find((r) => r.role === role);
  const groups = useMemo(() => {
    const g = new Map<string, Cap[]>();
    for (const c of view?.capabilities ?? []) g.set(c.group, [...(g.get(c.group) ?? []), c]);
    return [...g.entries()];
  }, [view]);
  const pending = Object.keys(draft).length;
  const offCount = (r: RoleView) => r.capabilities.filter((c) => !c.on).length;

  const pick = (r: string) => { setRole(r); setDraft({}); setErr(null); };
  const flip = (c: Cap, on: boolean) => setDraft((d) => {
    const n = { ...d };
    if (on === c.on) delete n[c.key]; else n[c.key] = on;
    return n;
  });
  const path = (suffix: string) => fillPath(expand(`~/role-permissions/{role}${suffix}`), { ...page.values, role });
  const save = async () => {
    setBusy(true); setErr(null);
    try {
      await api("PUT", path(""), { body: { permissions: draft } });
      toast(`${ROLE_LABEL[role]}: ${pending} permission${pending === 1 ? "" : "s"} saved.`);
      setDraft({}); page.bump();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  const reset = async () => {
    if (!window.confirm(`Put every permission of ${ROLE_LABEL[role].toLowerCase()} back to its default?`)) return;
    setBusy(true); setErr(null);
    try {
      await api("POST", path("/reset"));
      toast(`${ROLE_LABEL[role]}: back to the defaults.`);
      setDraft({}); page.bump();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };

  if (list.loading && !list.data) return <Card><Skeleton rows={6} /></Card>;
  return (
    <div>
      <Note tone="info">
        Every role starts with its default permissions. Switch one off and the app hides it and the server refuses it, for this school only.
        A switch never gives a role more than it has by default: the rules about whose records they see (their own divisions, their own child) always apply.
        Signing in, notifications, privacy and data requests, the complaint box and child-protection reports can never be switched off.
      </Note>
      <ErrorNote error={list.error} />
      {list.data && (
        <Card title="Role permissions" icon={ShieldCheck}
          actions={<Segmented label="Role" value={role} onChange={pick}
            options={list.data.map((r) => [r.role, `${ROLE_LABEL[r.role] ?? r.role}${offCount(r) ? ` · ${offCount(r)} off` : ""}`] as [string, string])} />}>
          {view && !view.configurable && (
            <Note tone="warn">{s.user?.role === "PRINCIPAL" ? "Only the platform administrator sets the principal's permissions. You can see them here." : "You cannot change this role."}</Note>
          )}
          {groups.map(([group, caps]) => (
            <section key={group} className="perm-group">
              <h4>{group}</h4>
              <ul className="perm-list">
                {caps.map((c) => {
                  const on = draft[c.key] ?? c.on;
                  const differs = on !== c.defaultOn;
                  return (
                    <li key={c.key} className={differs ? "perm changed" : "perm"}>
                      <label className="check">
                        <span className="switch"><input type="checkbox" checked={on} disabled={!view?.configurable || busy}
                          aria-describedby={`d-${c.key}`} onChange={(e) => flip(c, e.target.checked)} /><span /></span>
                        <span><strong>{c.label}</strong>{differs && <> <Chip value={on ? "ON" : "OFF"} /></>}{c.key in draft && <span className="caption"> · not saved</span>}
                          <span id={`d-${c.key}`} className="caption perm-desc">{c.description} Default: {c.defaultOn ? "on" : "off"}.</span></span>
                      </label>
                    </li>
                  );
                })}
              </ul>
            </section>
          ))}
          <ErrorNote error={err} />
          {view?.configurable && (
            <div className="form-actions" style={{ justifyContent: "space-between" }}>
              <Button icon={RotateCcw} onClick={reset} disabled={busy}>Reset to defaults</Button>
              <div style={{ display: "flex", gap: 8 }}>
                {pending > 0 && <Button onClick={() => setDraft({})} disabled={busy}>Discard</Button>}
                <Button kind="primary" onClick={save} disabled={busy || pending === 0}>{busy ? "Saving…" : pending ? `Save ${pending} change${pending === 1 ? "" : "s"}` : "No changes"}</Button>
              </div>
            </div>
          )}
        </Card>
      )}
    </div>
  );
}
