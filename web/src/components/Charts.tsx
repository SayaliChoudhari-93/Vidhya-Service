// Small, dependency-free SVG charts: one hue (teal), values printed on
// the marks so nothing depends on hover, a text summary for screen
// readers, and no gridline noise.
type Point = { label: string; value: number | null };

export function BarChart({ points, format = String, height = 180, title }: { points: Point[]; format?: (n: number) => string; height?: number; title: string }) {
  const W = 560, H = height, pad = { t: 22, b: 26, l: 8, r: 8 };
  const max = Math.max(1, ...points.map((p) => p.value ?? 0));
  const bw = (W - pad.l - pad.r) / Math.max(1, points.length);
  const summary = points.map((p) => `${p.label}: ${p.value === null ? "no data" : format(p.value)}`).join("; ");
  return (
    <svg className="chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`${title}. ${summary}`}>
      <line className="axis" x1={pad.l} x2={W - pad.r} y1={H - pad.b} y2={H - pad.b} />
      {points.map((p, i) => {
        const h = p.value ? ((H - pad.t - pad.b) * p.value) / max : 0;
        const x = pad.l + i * bw + bw * 0.22, w = bw * 0.56, y = H - pad.b - h;
        return (
          <g key={p.label}>
            <rect className="bar" x={x} y={y} width={w} height={Math.max(h, p.value ? 2 : 0)} rx={6}><title>{`${p.label}: ${p.value === null ? "no data" : format(p.value)}`}</title></rect>
            <text className="val" x={x + w / 2} y={y - 6} textAnchor="middle">{p.value === null ? "—" : format(p.value)}</text>
            <text x={x + w / 2} y={H - 8} textAnchor="middle">{p.label}</text>
          </g>
        );
      })}
    </svg>
  );
}

/** Horizontal bars, one row each: fits 15 standards (or any long list)
 *  where vertical bars would crowd their labels. A highlighted row is drawn
 *  in full teal and the others lighter. */
export function HBarChart({ points, format = String, title, max: fixedMax, highlight }: { points: Point[]; format?: (n: number) => string; title: string; max?: number; highlight?: string }) {
  const row = 30, W = 560, labelW = 86, valW = 52, top = 4;
  const H = top * 2 + points.length * row;
  const max = fixedMax ?? Math.max(1, ...points.map((p) => p.value ?? 0));
  const span = W - labelW - valW;
  const summary = points.map((p) => `${p.label}: ${p.value === null ? "no data" : format(p.value)}`).join("; ");
  return (
    <svg className="chart hbar" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`${title}. ${summary}`}>
      {points.map((p, i) => {
        const y = top + i * row, w = p.value ? (span * p.value) / max : 0;
        const dim = highlight !== undefined && p.label !== highlight;
        return (
          <g key={p.label} className={dim ? "dim" : undefined}>
            <text x={labelW - 10} y={y + row / 2 + 4} textAnchor="end" className={highlight === p.label ? "val" : undefined}>{p.label}</text>
            <rect className="track" x={labelW} y={y + 7} width={span} height={row - 14} rx={4} />
            {w > 0 && <rect className="bar" x={labelW} y={y + 7} width={Math.max(w, 4)} height={row - 14} rx={4}><title>{`${p.label}: ${format(p.value!)}`}</title></rect>}
            <text className="val" x={labelW + span + 8} y={y + row / 2 + 4}>{p.value === null ? "—" : format(p.value)}</text>
          </g>
        );
      })}
    </svg>
  );
}

/** joinGaps: draw the line straight across days with no value (Sundays,
 *  holidays) instead of breaking it; the dots show which days have data. */
export function LineChart({ points, format = String, height = 180, title, min = 0, max: fixedMax, joinGaps }: { points: Point[]; format?: (n: number) => string; height?: number; title: string; min?: number; max?: number; joinGaps?: boolean }) {
  const W = 560, H = height, pad = { t: 24, b: 26, l: 18, r: 18 };
  const vals = points.map((p) => p.value).filter((v): v is number => v !== null);
  const max = fixedMax ?? Math.max(min + 1, ...vals);
  const step = (W - pad.l - pad.r) / Math.max(1, points.length - 1);
  const xy = (i: number, v: number) => [pad.l + i * step, H - pad.b - ((H - pad.t - pad.b) * (v - min)) / (max - min)];
  const pts = points.map((p, i) => (p.value === null ? null : xy(i, p.value)));
  let started = false;
  const line = pts.map((q, i) => {
    if (!q) return "";
    const cmd = joinGaps ? (started ? "L" : "M") : (i && pts[i - 1] ? "L" : "M");
    started = true;
    return `${cmd}${q[0]},${q[1]}`;
  }).join(" ");
  const real = pts.filter(Boolean) as number[][];
  const area = real.length > 1 ? `M${real[0][0]},${H - pad.b} ${real.map((q) => `L${q[0]},${q[1]}`).join(" ")} L${real[real.length - 1][0]},${H - pad.b} Z` : "";
  const summary = points.map((p) => `${p.label}: ${p.value === null ? "no data" : format(p.value)}`).join("; ");
  // Many points: print the value only on the first, the last, the lowest
  // and the highest (hover shows the rest), and every few x labels.
  const many = points.length > 12;
  const keyIdx = new Set<number>();
  if (many && vals.length) {
    const idx = points.map((p, i) => [p.value, i] as const).filter(([v]) => v !== null) as [number, number][];
    keyIdx.add(idx[0][1]); keyIdx.add(idx[idx.length - 1][1]);
    keyIdx.add(idx.reduce((a, b) => (b[0] < a[0] ? b : a))[1]); keyIdx.add(idx.reduce((a, b) => (b[0] > a[0] ? b : a))[1]);
  }
  const every = many ? Math.ceil(points.length / 8) : 1;
  return (
    <svg className="chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`${title}. ${summary}`}>
      <defs><linearGradient id="g-area" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stopColor="#0F766E" stopOpacity=".22" /><stop offset="1" stopColor="#0F766E" stopOpacity="0" /></linearGradient></defs>
      <line className="axis" x1={pad.l} x2={W - pad.r} y1={H - pad.b} y2={H - pad.b} />
      {area && <path className="area" d={area} />}
      <path className="line" d={line} />
      {points.map((p, i) => {
        const q = pts[i];
        return (
          <g key={p.label}>
            {q && <circle className="dot" cx={q[0]} cy={q[1]} r={many ? 3.5 : 4.5}><title>{`${p.label}: ${format(p.value!)}`}</title></circle>}
            {q && (!many || keyIdx.has(i)) && <text className="val" x={q[0]} y={q[1] - 10} textAnchor="middle">{format(p.value!)}</text>}
            {((i % every === 0 && points.length - 1 - i >= every / 2) || i === points.length - 1) && <text x={pad.l + i * step} y={H - 8} textAnchor="middle">{p.label}</text>}
          </g>
        );
      })}
    </svg>
  );
}

/** A ring for one percentage (attendance). */
export function Ring({ value, size = 64, label }: { value: number | null; size?: number; label: string }) {
  const r = size / 2 - 6, c = 2 * Math.PI * r, v = value === null ? 0 : Math.max(0, Math.min(100, value));
  const colour = value !== null && value < 75 ? "var(--saffron)" : "var(--teal)";
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} role="img" aria-label={`${label}: ${value === null ? "no data" : Math.round(v) + "%"}`}>
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--line-2)" strokeWidth={7} />
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke={colour} strokeWidth={7} strokeLinecap="round" strokeDasharray={`${(c * v) / 100} ${c}`} transform={`rotate(-90 ${size / 2} ${size / 2})`} />
      <text x="50%" y="50%" dominantBaseline="central" textAnchor="middle" style={{ font: "600 14px var(--head)", fill: "var(--ink)" }}>{value === null ? "—" : `${Math.round(v)}%`}</text>
    </svg>
  );
}

export const monthLabel = (m: string) => new Date(m + "-01T00:00:00").toLocaleDateString("en-IN", { month: "short" });
