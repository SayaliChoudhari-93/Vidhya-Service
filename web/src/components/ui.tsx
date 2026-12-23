import { useEffect, useRef, type ReactNode } from "react";
import { ApiError } from "../api/client";

// Status words always come with a colour, never colour alone (design board
// "Type layers and colours"): teal = good, saffron = due/absent, amber =
// pending, blue = info, grey = draft/inactive.
const GOOD = ["PRESENT", "PAID", "ACTIVE", "APPROVED", "PUBLISHED", "RESOLVED", "COMPLETED", "GRANTED", "SENT", "ACCEPTED", "SUCCESS", "CLOSED", "true"];
const BAD = ["ABSENT", "DUE", "OVERDUE", "REJECTED", "CANCELLED", "FAILED", "REVERSED", "WITHDRAWN", "DECLINED", "OPEN", "DEAD"];
const WARN = ["LATE", "PENDING", "PARTIAL", "IN_PROGRESS", "DRAFT_PENDING", "INVITED", "SCHEDULED", "REPORTED"];
const INFO = ["HALF_DAY", "WAIVED", "UPCOMING"];

export function chipClass(v: string): string {
  const u = v.toUpperCase();
  if (GOOD.includes(u)) return "chip good";
  if (BAD.includes(u)) return "chip bad";
  if (WARN.includes(u)) return "chip warn";
  if (INFO.includes(u)) return "chip info";
  return "chip";
}

export function Chip({ value }: { value: string }) {
  return <span className={chipClass(value)}>{value.replace(/_/g, " ").toLowerCase()}</span>;
}

export function Button({ children, kind = "secondary", ...rest }: { children: ReactNode; kind?: "primary" | "secondary" | "danger" | "link" } & React.ButtonHTMLAttributes<HTMLButtonElement>) {
  return <button type="button" className={`btn ${kind}`} {...rest}>{children}</button>;
}

export function ErrorNote({ error }: { error: unknown }) {
  if (!error) return null;
  const e = error as ApiError;
  const forbidden = e.status === 403;
  return (
    <div className={`note ${forbidden ? "info" : "bad"}`} role="alert">
      <strong>{forbidden ? "Not allowed" : e.status === 404 ? "Not found" : "Something went wrong"}:</strong> {e.message || String(error)}
      {e.requestId && <div className="caption">Reference for support: <code>{e.requestId}</code></div>}
    </div>
  );
}

export function Spinner({ label = "Loading" }: { label?: string }) {
  return <div className="spinner" role="status" aria-live="polite">{label}…</div>;
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="empty">{children}</div>;
}

export function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    document.addEventListener("keydown", k);
    ref.current?.querySelector<HTMLElement>("input,select,textarea,button")?.focus();
    return () => document.removeEventListener("keydown", k);
  }, [onClose]);
  return (
    <div className="modal-back" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal" role="dialog" aria-modal="true" aria-label={title} ref={ref}>
        <div className="modal-head"><h2>{title}</h2><button className="icon" aria-label="Close" onClick={onClose}>×</button></div>
        {children}
      </div>
    </div>
  );
}

export function Card({ title, actions, children }: { title?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="card">
      {(title || actions) && <div className="card-head">{title && <h3>{title}</h3>}<div className="actions">{actions}</div></div>}
      {children}
    </section>
  );
}

export function Stat({ label, value, tone }: { label: string; value: ReactNode; tone?: "good" | "bad" }) {
  return <div className={`stat ${tone ?? ""}`}><div className="stat-value">{value}</div><div className="stat-label">{label}</div></div>;
}

export const rupees = (n: unknown) =>
  typeof n === "number" ? "₹" + n.toLocaleString("en-IN", { maximumFractionDigits: 2 }) : "—";

export function humanize(k: string): string {
  return k.replace(/([a-z])([A-Z])/g, "$1 $2").replace(/_/g, " ").replace(/\bId\b/, "ID").replace(/^./, (c) => c.toUpperCase());
}
