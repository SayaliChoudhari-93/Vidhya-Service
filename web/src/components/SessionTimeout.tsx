// Ends an unattended session on time, and asks before it does.
//
// A session lasts an hour (the server decides; see AUTH_SESSION_IDLE_TIMEOUT).
// Five minutes before the end this asks "Continue your session?". Only
// "Continue" extends it, by another hour, never past the session's hard end
// (AUTH_SESSION_MAX_LIFETIME after sign-in). Nobody answering means the
// person is away: at the end the app signs out, and the server has already
// stopped accepting that session. Before asking, and before signing out,
// one silent refresh picks up a session another tab already continued.
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Clock } from "lucide-react";
import { lastRefreshFailure, onSessionTimes, refreshSession, sessionTimes, type SessionTimes } from "../api/client";
import { useSession } from "../session";
import { Button } from "./ui";

/** How long before the end the question appears. */
export const WARN_MS = 5 * 60 * 1000;
/** Why the last session ended, for the sign-in page (this tab only). */
export const SIGNED_OUT_REASON = "vidhya.signedOutReason";

const mmss = (ms: number) => {
  const s = Math.max(0, Math.ceil(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
};
const clock = (t: number) => new Date(t).toLocaleTimeString("en-IN", { hour: "numeric", minute: "2-digit" });

export function SessionTimeout() {
  const s = useSession();
  const [times, setTimes] = useState<SessionTimes | null>(sessionTimes());
  const [now, setNow] = useState(Date.now());
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const synced = useRef(0); // the expiresAt we last re-checked with the server

  useEffect(() => onSessionTimes(setTimes), []);

  // Wake at the warning time, then every second while the question is up.
  useEffect(() => {
    if (!times) return;
    const left = times.expiresAt - Date.now();
    const wait = left > WARN_MS ? left - WARN_MS : 1000;
    const id = window.setTimeout(() => setNow(Date.now()), Math.min(wait, 2 ** 31 - 1));
    return () => window.clearTimeout(id);
  }, [times, now]);

  useEffect(() => {
    if (!times) return;
    const left = times.expiresAt - now;
    if (left > WARN_MS) {
      setAsking(false);
      return;
    }
    // Another tab may have continued the session: check once per deadline.
    if (synced.current !== times.expiresAt) {
      synced.current = times.expiresAt;
      void refreshSession().then((tok) => {
        if (tok) return setNow(Date.now());
        // A dropped connection is not a reason to sign out: ask again soon.
        if (lastRefreshFailure() === "network") { synced.current = 0; window.setTimeout(() => setNow(Date.now()), 10_000); return; }
        end("ended");
      });
      return;
    }
    if (left <= 0) {
      end(times.expiresAt >= times.endsAt - 1000 ? "ended" : "idle");
      return;
    }
    setAsking(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [times, now]);

  const end = (reason: "idle" | "ended") => {
    setAsking(false);
    try { sessionStorage.setItem(SIGNED_OUT_REASON, reason); } catch { /* private mode */ }
    void s.signOut(false);
  };

  const keepGoing = async () => {
    setBusy(true);
    const tok = await refreshSession(true);
    setBusy(false);
    if (!tok && lastRefreshFailure() === "network") return; // keep asking; the person can try again
    if (!tok) end("ended");
    else setAsking(false);
  };

  if (!asking || !times) return null;
  const left = times.expiresAt - now;
  const canContinue = times.expiresAt < times.endsAt - 1000;
  return createPortal(
    <div className="modal-back">
      <div className="modal" role="alertdialog" aria-modal="true" aria-labelledby="session-title" aria-describedby="session-text" style={{ width: "min(460px, 100%)" }}>
        <div className="modal-head">
          <div><h2 id="session-title"><Clock size={20} aria-hidden style={{ verticalAlign: "-3px", marginRight: 8 }} />{canContinue ? "Continue your session?" : "Your session is ending"}</h2></div>
        </div>
        <div className="modal-body">
          <p id="session-text">
            {canContinue
              ? <>For your security you will be signed out in <strong aria-live="polite">{mmss(left)}</strong>. Choose Continue if you are still working.</>
              : <>This session has reached the longest a session may last. You will be signed out in <strong aria-live="polite">{mmss(left)}</strong> (at {clock(times.expiresAt)}); sign in again to go on.</>}
          </p>
          <div className="form-actions">
            <Button onClick={() => end("idle")}>Sign out now</Button>
            {canContinue && <Button kind="primary" onClick={() => void keepGoing()} disabled={busy} autoFocus>{busy ? "Continuing…" : "Continue"}</Button>}
          </div>
        </div>
      </div>
    </div>,
    document.body,
  );
}
