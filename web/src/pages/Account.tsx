import { useState } from "react";
import { api } from "../api/client";
import { DataView } from "../components/DataView";
import { Button, Card, ErrorNote, Spinner } from "../components/ui";
import { useSession } from "../session";
import { useLoad } from "./hooks";

type Row = Record<string, unknown>;

export function Profile() {
  const s = useSession();
  const me = useLoad<Row>("GET /v1/auth/me");
  const [cur, setCur] = useState("");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [msg, setMsg] = useState<string | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const change = async () => {
    setErr(null); setMsg(null);
    if (pw !== pw2) return setMsg("The two new passwords do not match.");
    try {
      await api("POST", "/v1/auth/password/change", { body: { currentPassword: cur, newPassword: pw } });
      setCur(""); setPw(""); setPw2("");
      setMsg("Password changed. Other devices are signed out.");
    } catch (e) { setErr(e); }
  };
  return (
    <div className="grid">
      <Card title="My profile">{me.loading ? <Spinner /> : <DataView data={me.data} />}
        <p className="caption">To correct your name, email or phone, ask the school office, or file a correction request under "My data requests".</p></Card>
      <Card title="Change password">
        <form className="form" style={{ gridTemplateColumns: "1fr" }} onSubmit={(e) => { e.preventDefault(); void change(); }}>
          <label className="field"><span>Current password</span><input type="password" autoComplete="current-password" value={cur} onChange={(e) => setCur(e.target.value)} required /></label>
          <label className="field"><span>New password</span><input type="password" autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} required /></label>
          <label className="field"><span>New password again</span><input type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} required /></label>
          <div className="form-actions"><Button kind="primary" type="submit">Change password</Button></div>
        </form>
        {msg && <div className="note info" role="status">{msg}</div>}
        <ErrorNote error={err} />
      </Card>
      <Card title="Sign out">
        <p className="caption">Signing out everywhere ends every session on every device, including this one.</p>
        <div className="toolbar"><Button onClick={() => void s.signOut(false)}>Sign out here</Button><Button kind="danger" onClick={() => void s.signOut(true)}>Sign out everywhere</Button></div>
      </Card>
    </div>
  );
}

export function TwoFactor() {
  const s = useSession();
  const status = useLoad<Row>("GET /v1/auth/mfa/status");
  const [setup, setSetup] = useState<Row | null>(null);
  const [code, setCode] = useState("");
  const [pw, setPw] = useState("");
  const [codes, setCodes] = useState<string[] | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const run = async (fn: () => Promise<void>) => { setErr(null); try { await fn(); status.reload(); } catch (e) { setErr(e); } };
  const st = status.data;
  return (
    <div className="grid">
      <Card title="Two-factor sign-in">
        {s.mfaSetupRequired && <div className="note warn">Your role must use two-factor sign-in. Set it up to continue.</div>}
        {status.loading ? <Spinner /> : st && (
          <dl className="kv">
            <dt>Status</dt><dd>{st.enabled ? <span className="chip good">on</span> : <span className="chip bad">off</span>}</dd>
            <dt>Required for you</dt><dd>{st.required ? "Yes" : "No"}</dd>
            {st.enabled ? <><dt>Recovery codes left</dt><dd>{String(st.recoveryCodesRemaining ?? 0)}</dd></> : null}
          </dl>
        )}
        {st?.message ? <p className="caption">{String(st.message)}</p> : null}
      </Card>
      {st && !st.enabled && (
        <Card title="Turn it on">
          {!setup ? <Button kind="primary" onClick={() => run(async () => setSetup(await api<Row>("POST", "/v1/auth/mfa/setup")))}>Start setup</Button> : (
            <>
              <ol className="caption">
                <li>Open an authenticator app (Google Authenticator, Microsoft Authenticator, Authy).</li>
                <li>Add an account by typing this key:</li>
              </ol>
              <p><code style={{ fontSize: 16, letterSpacing: 2 }}>{String(setup.secret ?? "")}</code></p>
              <details className="help"><summary>Setup link for apps that accept one</summary><p><code style={{ wordBreak: "break-all" }}>{String(setup.provisioningUri ?? "")}</code></p></details>
              <div className="form" style={{ gridTemplateColumns: "1fr auto" }}>
                <label className="field"><span>6-digit code from the app</span><input inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} /></label>
                <div className="form-actions"><Button kind="primary" disabled={code.trim().length < 6} onClick={() => run(async () => {
                  const r = await api<Row>("POST", "/v1/auth/mfa/enable", { body: { code: code.trim() } });
                  if (r?.accessToken) await s.signIn(String(r.accessToken));
                  setCodes((r?.recoveryCodes as string[]) ?? null); setSetup(null); setCode(""); s.setMfaSetupRequired(false);
                })}>Turn on</Button></div>
              </div>
            </>
          )}
        </Card>
      )}
      {codes && (
        <Card title="Your recovery codes">
          <div className="note warn">Write these down or print them now. Each works once if you lose your phone. They will not be shown again.</div>
          <pre className="pre" style={{ fontSize: 16 }}>{codes.join("\n")}</pre>
          <Button onClick={() => window.print()}>Print</Button>
        </Card>
      )}
      {st?.enabled ? (
        <Card title="Manage">
          <div className="form">
            <label className="field"><span>Password</span><input type="password" autoComplete="current-password" value={pw} onChange={(e) => setPw(e.target.value)} /></label>
            <label className="field"><span>Code from the app</span><input inputMode="numeric" value={code} onChange={(e) => setCode(e.target.value)} /></label>
            <div className="form-actions">
              <Button disabled={!pw || !code} onClick={() => run(async () => { const r = await api<Row>("POST", "/v1/auth/mfa/recovery-codes", { body: { password: pw, code: code.trim() } }); setCodes((r?.recoveryCodes as string[]) ?? []); setPw(""); setCode(""); })}>New recovery codes</Button>
              {!st.required && <Button kind="danger" disabled={!pw || !code} onClick={() => run(async () => { await api("POST", "/v1/auth/mfa/disable", { body: { password: pw, code: code.trim() } }); setPw(""); setCode(""); })}>Turn off</Button>}
            </div>
          </div>
        </Card>
      ) : null}
      <ErrorNote error={err} />
    </div>
  );
}
