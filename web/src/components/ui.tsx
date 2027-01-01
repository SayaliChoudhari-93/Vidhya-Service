import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { AlertTriangle, CircleCheck, Info, Inbox, Lock, X, type LucideIcon } from "lucide-react";
import { ApiError } from "../api/client";

// Status words always come with a colour, never colour alone (design board
// "Type layers and colours"): teal = good, saffron = due/absent, amber =
// pending, blue = info, grey = draft/inactive.
const GOOD = ["PRESENT", "PAID", "ACTIVE", "APPROVED", "PUBLISHED", "RESOLVED", "COMPLETED", "GRANTED", "SENT", "ACCEPTED", "SUCCESS", "CLOSED", "VERIFIED", "true"];
const BAD = ["ABSENT", "DUE", "OVERDUE", "REJECTED", "CANCELLED", "FAILED", "REVERSED", "WITHDRAWN", "DECLINED", "OPEN", "DEAD", "HIGH", "CRITICAL"];
const WARN = ["LATE", "PENDING", "PARTIAL", "IN_PROGRESS", "DRAFT_PENDING", "INVITED", "SCHEDULED", "REPORTED", "MEDIUM", "UNPAID"];
const INFO = ["HALF_DAY", "LEAVE", "WAIVED", "UPCOMING", "LOW", "NEW"];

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

type Kind = "primary" | "secondary" | "danger" | "link" | "ghost";
export function Button({ children, kind = "secondary", icon: Icon, size, className, ...rest }:
  { children?: ReactNode; kind?: Kind; icon?: LucideIcon; size?: "sm" } & React.ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button type="button" className={`btn ${kind}${size ? " " + size : ""}${className ? " " + className : ""}`} {...rest}>
      {Icon && <Icon size={size ? 15 : 17} aria-hidden />}{children}
    </button>
  );
}

// API messages name fields as in the API ("endsAt"); people read words.
const plainWords = (m: string) => m.replace(/\b([a-z]+)((?:[A-Z][a-z]*)+)\b/g, (_w, a: string, b: string) => `${a} ${b.replace(/([A-Z])/g, " $1").trim().toLowerCase()}`);

export function ErrorNote({ error }: { error: unknown }) {
  if (!error) return null;
  const e = error as ApiError;
  const forbidden = e.status === 403;
  // A mistake the person can fix (400, 409, 422) says so; only a fault of
  // ours (5xx, no answer) carries the reference support needs.
  const fixable = e.status === 400 || e.status === 409 || e.status === 422;
  const head = forbidden ? "Not allowed" : e.status === 404 ? "Not found" : fixable ? "Please check" : "Something went wrong";
  const fault = !forbidden && !fixable && e.status !== 404;
  return (
    <div className={`note ${forbidden ? "info" : fixable ? "warn" : "bad"}`} role="alert">
      {forbidden ? <Lock size={18} aria-hidden /> : <AlertTriangle size={18} aria-hidden />}
      <div>
        <strong>{head}:</strong> {plainWords(e.message || String(error))}
        {fault && e.requestId && <div className="caption">Reference for support: <code>{e.requestId}</code></div>}
      </div>
    </div>
  );
}

export function Note({ tone = "info", children }: { tone?: "info" | "good" | "warn" | "bad"; children: ReactNode }) {
  const I = tone === "good" ? CircleCheck : tone === "info" ? Info : AlertTriangle;
  return <div className={`note ${tone}`} role={tone === "bad" ? "alert" : "status"}><I size={18} aria-hidden /><div>{children}</div></div>;
}

export function Spinner({ label = "Loading" }: { label?: string }) {
  return <div className="spinner" role="status" aria-live="polite">{label}…</div>;
}

/** Grey placeholder lines while a list loads: the layout does not jump. */
export function Skeleton({ rows = 4 }: { rows?: number }) {
  return (
    <div className="skeleton" role="status" aria-label="Loading">
      {Array.from({ length: rows }, (_, i) => <i key={i} style={{ width: `${92 - ((i * 17) % 35)}%` }} />)}
    </div>
  );
}

export function Empty({ children, icon: Icon = Inbox, action }: { children: ReactNode; icon?: LucideIcon; action?: ReactNode }) {
  return (
    <div className="empty">
      <div className="empty-art"><Icon size={24} aria-hidden /></div>
      <div>{children}</div>
      {action}
    </div>
  );
}

/** A dialog; `side` slides it in from the right (forms), else centred. */
export function Modal({ title, subtitle, onClose, children, side, wide }: { title: string; subtitle?: ReactNode; onClose: () => void; children: ReactNode; side?: boolean; wide?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    document.addEventListener("keydown", k);
    ref.current?.querySelector<HTMLElement>(".modal-body input:not([type=hidden]),.modal-body select,.modal-body textarea,.modal-body button")?.focus();
    return () => document.removeEventListener("keydown", k);
  }, [onClose]);
  // Rendered on <body>: a dialog opened from a table row must not inherit
  // the row's styles, nor be trapped by the page's entry animation.
  return createPortal(
    <div className={`modal-back${side ? " drawer-back" : ""}`} onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className={`modal${side ? " drawer" : ""}`} style={wide ? { width: "min(900px, 100%)" } : undefined} role="dialog" aria-modal="true" aria-label={title} ref={ref}>
        <div className="modal-head">
          <div><h2>{title}</h2>{subtitle && <div className="caption" style={{ marginTop: 4 }}>{subtitle}</div>}</div>
          <button className="icon" aria-label="Close" onClick={onClose}><X size={20} aria-hidden /></button>
        </div>
        <div className="modal-body">{children}</div>
      </div>
    </div>,
    document.body,
  );
}

export function Card({ title, actions, children, icon: Icon, className }: { title?: ReactNode; actions?: ReactNode; children: ReactNode; icon?: LucideIcon; className?: string }) {
  return (
    <section className={`card${className ? " " + className : ""}`}>
      {(title || actions) && <div className="card-head">{title && <h3>{Icon && <Icon size={18} aria-hidden style={{ color: "var(--teal)" }} />}{title}</h3>}<div className="actions">{actions}</div></div>}
      {children}
    </section>
  );
}

export function Stat({ label, value, tone, icon: Icon, children, to }: { label: string; value: ReactNode; tone?: "good" | "bad" | "info" | "violet"; icon?: LucideIcon; children?: ReactNode; to?: string }) {
  const body = (
    <>
      <div className="stat-top"><div className="stat-value">{value}</div>{Icon && <div className="stat-icon"><Icon size={18} aria-hidden /></div>}</div>
      <div className="stat-label">{label}</div>
      {children}
    </>
  );
  return to ? <a href={to} className={`stat ${tone ?? ""}`}>{body}</a> : <div className={`stat ${tone ?? ""}`}>{body}</div>;
}

export function Segmented<T extends string>({ value, options, onChange, label }: { value: T; options: [T, string][]; onChange: (v: T) => void; label: string }) {
  return (
    <div className="segmented" role="group" aria-label={label}>
      {options.map(([v, l]) => <button key={v} type="button" aria-pressed={v === value} onClick={() => onChange(v)}>{l}</button>)}
    </div>
  );
}

// ---- Toasts: a short confirmation after a save, instead of a dialog. ----
interface Toast { id: number; text: string; tone: "good" | "bad" }
const ToastCtx = createContext<(text: string, tone?: "good" | "bad") => void>(() => undefined);
export const useToast = () => useContext(ToastCtx);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [list, setList] = useState<Toast[]>([]);
  const push = useCallback((text: string, tone: "good" | "bad" = "good") => {
    const id = Date.now() + Math.random();
    setList((l) => [...l.slice(-3), { id, text, tone }]);
    setTimeout(() => setList((l) => l.filter((t) => t.id !== id)), 3800);
  }, []);
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="toasts" aria-live="polite">
        {list.map((t) => (
          <div key={t.id} className={`toast ${t.tone}`} role="status">
            {t.tone === "good" ? <CircleCheck size={18} aria-hidden /> : <AlertTriangle size={18} aria-hidden />}{t.text}
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}

export const rupees = (n: unknown) =>
  typeof n === "number" ? "₹" + n.toLocaleString("en-IN", { maximumFractionDigits: 2 }) : "—";

export function humanize(k: string): string {
  return k.replace(/([a-z])([A-Z])/g, "$1 $2").replace(/_/g, " ").replace(/\bId\b/, "ID").replace(/^./, (c) => c.toUpperCase());
}

export const initialsOf = (first?: unknown, last?: unknown) => `${String(first ?? "").charAt(0)}${String(last ?? "").charAt(0)}`.toUpperCase() || "?";
