// Sign-in, the two-factor step, forgotten password, and accepting an
// invitation (the emailed link /accept-invite?token=… or
// /reset-password?token=…; the token leaves the address bar at once).
import { useEffect, useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { CalendarCheck, IndianRupee, ShieldCheck, Users } from "lucide-react";
import { api, setKeepSignedIn } from "../api/client";
import { SIGNED_OUT_REASON } from "../components/SessionTimeout";
import { useSession } from "../session";
import { Button, ErrorNote } from "../components/ui";

interface LoginResponse { accessToken?: string; refreshInCookie?: boolean; mfaRequired?: boolean; mfaToken?: string; mfaSetupRequired?: boolean; recoveryCodesRemaining?: number }

function Frame({ title, sub, children }: { title: string; sub?: string; children: React.ReactNode }) {
  return (
    <main className="auth">
      <aside className="auth-art" aria-hidden>
        <div className="brand"><span className="brand-mark">V</span>Vidhya</div>
        <div>
          <h2>One calm place for the whole school day.</h2>
          <p>Attendance, marks, fees, timetables and every message to families, each person seeing only what their role allows.</p>
          <div className="auth-points">
            <div><CalendarCheck size={20} />Registers in a tap, parents told the same day</div>
            <div><IndianRupee size={20} />Receipts, dues and the day book, always balanced</div>
            <div><Users size={20} />Principals, teachers, parents and students, one login each</div>
            <div><ShieldCheck size={20} />Children's data masked, audited and kept only as long as the law allows</div>
          </div>
        </div>
        <p className="caption" style={{ color: "rgba(255,255,255,.6)" }}>Built for schools in Delhi</p>
      </aside>
      <div className="auth-panel">
        <div className="card">
          <h1>{title}</h1>
          {sub && <p className="caption" style={{ marginBottom: 18 }}>{sub}</p>}
          {children}
        </div>
      </div>
    </main>
  );
}

export function Login() {
  const s = useSession();
  const nav = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [mfaToken, setMfaToken] = useState<string | null>(null);
  const [code, setCode] = useState("");
  const [useRecovery, setUseRecovery] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [warn, setWarn] = useState<string | null>(null);
  const [keep, setKeep] = useState(false);
  // Why the last session ended (the hour ran out, or the hard end), once.
  const [ended] = useState<string | null>(() => {
    try {
      const r = sessionStorage.getItem(SIGNED_OUT_REASON);
      sessionStorage.removeItem(SIGNED_OUT_REASON);
      return r;
    } catch { return null; }
  });

  const finish = async (r: LoginResponse) => {
    if (r.mfaRequired && r.mfaToken) return setMfaToken(r.mfaToken);
    if (!r.accessToken) return;
    // The refresh token, if any, is in an httpOnly cookie; remember only the choice.
    setKeepSignedIn(keep && !!r.refreshInCookie);
    await s.signIn(r.accessToken);
    s.setMfaSetupRequired(!!r.mfaSetupRequired);
    if (typeof r.recoveryCodesRemaining === "number" && r.recoveryCodesRemaining <= 2) setWarn(`Only ${r.recoveryCodesRemaining} recovery codes left.`);
    nav(r.mfaSetupRequired ? "/account/account/two-factor" : "/", { replace: true });
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      if (!mfaToken) {
        // "Keep me signed in" asks for a refresh token, which the server sets
        // as an httpOnly cookie because the client sends X-Refresh-Transport.
        await finish(await api<LoginResponse>("POST", "/v1/auth/login", { body: { email, password, rememberDevice: keep } }));
      } else {
        await finish(await api<LoginResponse>("POST", "/v1/auth/mfa/verify", {
          body: useRecovery ? { mfaToken, recoveryCode: code.trim(), rememberDevice: keep } : { mfaToken, code: code.trim(), rememberDevice: keep },
        }));
      }
    } catch (x) {
      setErr(x);
    } finally {
      setBusy(false);
      setPassword("");
    }
  };

  if (mfaToken) {
    return (
      <Frame title="Two-factor sign-in" sub={useRecovery ? "Type one of your recovery codes. Each code works once." : "Open your authenticator app and type the 6-digit code."}>
        <form className="form" onSubmit={submit}>
          <label className="field"><span>{useRecovery ? "Recovery code" : "Code"}</span>
            <input autoFocus inputMode={useRecovery ? "text" : "numeric"} autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} required /></label>
          <ErrorNote error={err} />
          <div className="form-actions">
            <Button kind="link" onClick={() => { setUseRecovery(!useRecovery); setCode(""); }}>{useRecovery ? "Use the app code" : "Use a recovery code"}</Button>
            <Button kind="primary" type="submit" disabled={busy}>{busy ? "Checking…" : "Sign in"}</Button>
          </div>
        </form>
      </Frame>
    );
  }
  return (
    <Frame title="Sign in" sub="Use the email your school registered for you.">
      <form className="form" onSubmit={submit}>
        {ended && <div className="note info" role="status">{ended === "idle" ? "You were signed out because the session was not continued within the hour. Sign in again to go on." : "Your session has ended. Sign in again to go on."}</div>}
        <label className="field"><span>Email</span><input type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus /></label>
        <label className="field"><span>Password</span><input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required /></label>
        <label className="check"><span className="switch"><input type="checkbox" checked={keep} onChange={(e) => setKeep(e.target.checked)} /><span /></span>Keep me signed in on this device</label>
        <ErrorNote error={err} />
        {warn && <div className="note warn">{warn}</div>}
        <div className="form-actions" style={{ justifyContent: "space-between" }}><Link to="/forgot-password">Forgot password?</Link><Button kind="primary" type="submit" disabled={busy}>{busy ? "Signing in…" : "Sign in"}</Button></div>
      </form>
    </Frame>
  );
}

export function ForgotPassword() {
  const [email, setEmail] = useState("");
  const [done, setDone] = useState<string | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    try {
      const r = await api<{ message?: string }>("POST", "/v1/auth/password-reset/request", { body: { email } });
      setDone(r?.message ?? "If that email is registered, a reset link is on its way.");
    } catch (x) { setErr(x); }
  };
  return (
    <Frame title="Reset your password" sub="We will email you a link. It works once and expires soon.">
      {done ? <div className="note good" role="status">{done}</div> : (
        <form className="form" onSubmit={submit}>
          <label className="field"><span>Email</span><input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus /></label>
          <ErrorNote error={err} />
          <div className="form-actions"><Link to="/login">Back to sign in</Link><Button kind="primary" type="submit">Send link</Button></div>
        </form>
      )}
    </Frame>
  );
}

/** Reads ?token=, then removes it from the address bar and history so it
 * is not kept in the browser history or sent as a referrer. */
export function takeToken(): string {
  const u = new URL(window.location.href);
  const t = u.searchParams.get("token") ?? "";
  if (t) {
    u.searchParams.delete("token");
    window.history.replaceState(null, "", u.pathname + u.search);
  }
  return t;
}

export function SetPassword({ invite }: { invite?: boolean }) {
  const [token] = useState(takeToken);
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [done, setDone] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [local, setLocal] = useState<string | null>(null);
  useEffect(() => { if (!token) setLocal("This link is missing its token. Open the link from your email again."); }, [token]);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (pw !== pw2) return setLocal("The two passwords do not match.");
    if (pw.length < 8) return setLocal("Use at least 8 characters.");
    setLocal(null);
    try {
      await api("POST", "/v1/auth/password-reset/confirm", { body: { token, newPassword: pw } });
      setDone(true);
    } catch (x) { setErr(x); }
  };
  return (
    <Frame title={invite ? "Welcome to Vidhya" : "Choose a new password"} sub={invite ? "Choose a password to finish setting up your account." : undefined}>
      {done ? (
        <div><div className="note good" role="status">Your password is set.</div><Link to="/login" className="btn primary" style={{ display: "inline-flex", alignItems: "center" }}>Sign in</Link></div>
      ) : (
        <form className="form" onSubmit={submit}>
          <label className="field"><span>New password</span><input type="password" autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} required /></label>
          <label className="field"><span>Type it again</span><input type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} required /></label>
          {local && <div className="note bad" role="alert">{local}</div>}
          <ErrorNote error={err} />
          <div className="form-actions"><Button kind="primary" type="submit" disabled={!token}>Set password</Button></div>
        </form>
      )}
    </Frame>
  );
}
