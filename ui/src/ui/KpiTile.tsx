import type { ReactNode } from "react";
import { Icon, type IconName } from "../components/Icon";

/** Sparkline draws a small trend line; it is decoration, the figure beside it carries the value. */
export function Sparkline({ values, max }: { values: number[]; max?: number }) {
  if (values.length < 2) {
    return null;
  }
  const w = 120;
  const h = 32;
  const top = Math.max(max ?? 0, ...values) || 1;
  const step = w / (values.length - 1);
  const pts = values.map((v, i) => `${(i * step).toFixed(1)},${(h - 2 - (Math.max(v, 0) / top) * (h - 4)).toFixed(1)}`);
  return (
    <svg className="kpi-spark" viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" aria-hidden="true">
      <path className="kpi-spark-fill" d={`M0,${h} L${pts.join(" L")} L${w},${h} Z`} />
      <path className="kpi-spark-line" d={`M${pts.join(" L")}`} />
    </svg>
  );
}

/** KpiTile is one figure in a summary strip: icon, label, value, a line of context and an optional trend or meter. */
export function KpiTile({
  icon,
  label,
  value,
  meta,
  spark,
  sparkMax,
  bar,
  tone,
  className,
  children,
}: {
  icon: IconName;
  label: string;
  value: ReactNode;
  meta?: ReactNode;
  spark?: number[];
  sparkMax?: number;
  /** bar is a 0..1 fill with its label shown at the end. */
  bar?: number;
  tone?: "warn" | "danger";
  className?: string;
  children?: ReactNode;
}) {
  const pct = bar == null ? null : Math.min(Math.max(bar, 0), 1);
  return (
    <article className={"summary-card kpi-tile" + (tone ? ` is-${tone}` : "") + (className ? ` ${className}` : "")}>
      <div className="kpi-head">
        <span className="kpi-icon" aria-hidden="true">
          <Icon name={icon} size={22} />
        </span>
        <span className="label">{label}</span>
      </div>
      <div className="kpi-body">
        <div className="kpi-figures">
          <span className="value">{value}</span>
          {meta && pct == null ? <span className="meta">{meta}</span> : null}
        </div>
        {spark && spark.length > 1 && pct == null ? <Sparkline values={spark} max={sparkMax} /> : null}
      </div>
      {pct != null ? (
        <div className="kpi-meter">
          <div className="kpi-meter-row">
            {meta ? <span className="meta">{meta}</span> : <span />}
            <span className="kpi-bar-label">{Math.round(pct * 100)}%</span>
          </div>
          <span className="kpi-bar-track">
            <span className={"kpi-bar-fill" + (pct >= 0.9 ? " is-bad" : pct >= 0.8 ? " is-warn" : "")} style={{ width: `${(pct * 100).toFixed(1)}%` }} />
          </span>
        </div>
      ) : null}
      {children}
    </article>
  );
}
