import { useEffect, useMemo, useRef, useState, type PointerEvent, type RefObject } from "react";

// TimeChart draws one or more time series on a shared time axis, with a
// labelled value scale, time ticks and a hover readout. It sizes itself to
// its container, so a chart fills whatever space the layout gives it.

export type TimePoint = { t: number; v: number };

export type TimeSeries = {
  id: string;
  label: string;
  points: TimePoint[];
  /** CSS colour; defaults to the chart palette in order. */
  color?: string;
};

type Props = {
  series: TimeSeries[];
  /** Formats a value for the scale and the readout. */
  format: (v: number) => string;
  /** Fixed scale bounds; the top is otherwise rounded up from the data. */
  min?: number;
  max?: number;
  height?: number;
  /** Accessible description of what the chart shows. */
  label: string;
  /** Fill under the first series. */
  area?: boolean;
  /** Values are bytes: scale steps fall on powers of 1024 (GiB, MiB). */
  binary?: boolean;
  /** Formats scale labels when they need fewer digits than the readout. */
  axisFormat?: (v: number) => string;
};

const PALETTE = ["var(--chart-1)", "var(--chart-2)", "var(--chart-3)", "var(--chart-4)"];
const PAD = { top: 8, right: 8, bottom: 20, left: 52 };

/** niceStep rounds a raw tick step to 1, 2, 2.5 or 5 times a power of ten. */
export function niceStep(raw: number): number {
  if (!(raw > 0) || !Number.isFinite(raw)) {
    return 1;
  }
  const pow = 10 ** Math.floor(Math.log10(raw));
  const f = raw / pow;
  const nice = f <= 1 ? 1 : f <= 2 ? 2 : f <= 2.5 ? 2.5 : f <= 5 ? 5 : 10;
  return nice * pow;
}

/** valueTicks returns evenly spaced scale values covering lo..hi. */
export function valueTicks(lo: number, hi: number, count = 4, binary = false): { ticks: number[]; top: number; bottom: number } {
  if (hi <= lo) {
    hi = lo + 1;
  }
  let step = niceStep((hi - lo) / count);
  if (binary) {
    const raw = (hi - lo) / count;
    const unit = 1024 ** Math.max(0, Math.floor(Math.log(Math.max(raw, 1)) / Math.log(1024)));
    step = niceStep(raw / unit) * unit;
  }
  const bottom = Math.floor(lo / step) * step;
  const top = Math.ceil(hi / step) * step;
  const ticks: number[] = [];
  for (let v = bottom; v <= top + step / 2; v += step) {
    ticks.push(Number(v.toPrecision(12)));
  }
  return { ticks, top, bottom };
}

const TIME_STEPS = [60e3, 2 * 60e3, 5 * 60e3, 10 * 60e3, 15 * 60e3, 30 * 60e3, 3600e3, 2 * 3600e3, 6 * 3600e3, 12 * 3600e3, 86400e3];

/** timeTicks picks round wall-clock times across t0..t1 for about `count` labels. */
export function timeTicks(t0: number, t1: number, count: number): number[] {
  const span = Math.max(t1 - t0, 1);
  const step = TIME_STEPS.find((s) => span / s <= count) ?? TIME_STEPS[TIME_STEPS.length - 1];
  const out: number[] = [];
  for (let t = Math.ceil(t0 / step) * step; t <= t1; t += step) {
    out.push(t);
  }
  return out;
}

function clock(t: number, withSeconds = false): string {
  const d = new Date(t);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return withSeconds ? `${hh}:${mm}:${String(d.getSeconds()).padStart(2, "0")}` : `${hh}:${mm}`;
}

function useWidth<T extends HTMLElement>(): [RefObject<T | null>, number] {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) {
      return;
    }
    setWidth(el.clientWidth);
    if (typeof ResizeObserver === "undefined") {
      return;
    }
    const ro = new ResizeObserver((entries) => {
      const w = Math.round(entries[0]?.contentRect.width ?? 0);
      setWidth((cur) => (cur === w ? cur : w));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, width];
}

export function TimeChart({ series, format, min, max, height = 160, label, area = true, binary = false, axisFormat }: Props) {
  const axis = axisFormat ?? format;
  const [ref, measured] = useWidth<HTMLDivElement>();
  const width = measured || 480;
  const [hover, setHover] = useState<number | null>(null);

  const drawn = useMemo(() => series.filter((s) => s.points.length >= 2), [series]);
  const all = drawn.flatMap((s) => s.points);
  const t0 = Math.min(...all.map((p) => p.t));
  const t1 = Math.max(...all.map((p) => p.t));
  const dataMax = Math.max(...all.map((p) => p.v));
  const dataMin = Math.min(...all.map((p) => p.v));
  const scale = valueTicks(min ?? Math.min(0, dataMin), max ?? (dataMax > 0 ? dataMax * 1.08 : 1), height < 120 ? 2 : 4, binary);
  const lo = min ?? scale.bottom;
  const hi = max ?? scale.top;
  // A fixed top (a memory limit) is drawn as its own labelled line.
  const fixedTop = max != null && !scale.ticks.includes(max);
  const plotW = Math.max(width - PAD.left - PAD.right, 10);
  const plotH = height - PAD.top - PAD.bottom;
  const x = (t: number) => PAD.left + ((t - t0) / Math.max(t1 - t0, 1)) * plotW;
  const y = (v: number) => PAD.top + plotH - ((Math.min(Math.max(v, lo), hi) - lo) / Math.max(hi - lo, 1e-12)) * plotH;
  const ticks = timeTicks(t0, t1, Math.max(2, Math.floor(plotW / 90)));

  if (drawn.length === 0) {
    return null;
  }

  function onMove(e: PointerEvent<SVGSVGElement>) {
    const box = e.currentTarget.getBoundingClientRect();
    const px = e.clientX - box.left;
    if (px < PAD.left || px > PAD.left + plotW) {
      setHover(null);
      return;
    }
    setHover(t0 + ((px - PAD.left) / plotW) * (t1 - t0));
  }

  const nearest = (pts: TimePoint[], t: number) => {
    let best = pts[0];
    for (const p of pts) {
      if (Math.abs(p.t - t) < Math.abs(best.t - t)) {
        best = p;
      }
    }
    return best;
  };
  const hoverAt = hover == null ? null : nearest(drawn[0].points, hover).t;
  const readout = hoverAt == null ? null : drawn.map((s, i) => ({ s, i, p: nearest(s.points, hoverAt) }));
  const tipLeft = hoverAt == null ? 0 : x(hoverAt);
  const tipFlip = tipLeft > PAD.left + plotW * 0.6;

  return (
    <div className="tchart" ref={ref}>
      <svg
        className="tchart-svg"
        width={width}
        height={height}
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={label}
        onPointerMove={onMove}
        onPointerLeave={() => setHover(null)}
      >
        <g className="tchart-grid">
          {scale.ticks
            .filter((v) => v >= lo && v <= hi && !(fixedTop && (hi - v) / Math.max(hi - lo, 1e-12) < 0.12))
            .map((v) => (
              <g key={v}>
                <line x1={PAD.left} x2={PAD.left + plotW} y1={y(v)} y2={y(v)} />
                <text x={PAD.left - 6} y={y(v)} dy="0.32em" textAnchor="end">
                  {axis(v)}
                </text>
              </g>
            ))}
          {fixedTop ? (
            <g className="tchart-limit">
              <line x1={PAD.left} x2={PAD.left + plotW} y1={y(hi)} y2={y(hi)} />
              <text x={PAD.left - 6} y={y(hi)} dy="0.32em" textAnchor="end">
                {axis(hi)}
              </text>
            </g>
          ) : null}
        </g>
        <g className="tchart-time">
          {ticks.map((t) => (
            <g key={t}>
              <line x1={x(t)} x2={x(t)} y1={PAD.top + plotH} y2={PAD.top + plotH + 3} />
              <text x={x(t)} y={height - 5} textAnchor="middle">
                {clock(t)}
              </text>
            </g>
          ))}
        </g>
        {drawn.map((s, i) => {
          const color = s.color ?? PALETTE[i % PALETTE.length];
          const d = s.points.map((p, j) => `${j ? "L" : "M"}${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join("");
          const base = y(Math.max(lo, 0));
          return (
            <g key={s.id} style={{ color }}>
              {area && i === 0 ? (
                <path
                  className="tchart-area"
                  d={`${d}L${x(s.points[s.points.length - 1].t).toFixed(1)},${base}L${x(s.points[0].t).toFixed(1)},${base}Z`}
                />
              ) : null}
              <path className="tchart-line" d={d} />
            </g>
          );
        })}
        {readout ? (
          <g className="tchart-hover">
            <line x1={tipLeft} x2={tipLeft} y1={PAD.top} y2={PAD.top + plotH} />
            {readout.map(({ s, i, p }) => (
              <circle key={s.id} cx={x(p.t)} cy={y(p.v)} r={3} style={{ color: s.color ?? PALETTE[i % PALETTE.length] }} />
            ))}
          </g>
        ) : null}
      </svg>
      {readout && hoverAt != null ? (
        <div
          className="tchart-tip"
          role="status"
          style={tipFlip ? { right: width - tipLeft + 10 } : { left: tipLeft + 10 }}
        >
          <span className="tchart-tip-time">{clock(hoverAt, true)}</span>
          {readout.map(({ s, i, p }) => (
            <span key={s.id} className="tchart-tip-row">
              <i style={{ background: s.color ?? PALETTE[i % PALETTE.length] }} />
              <span>{s.label}</span>
              <b>{format(p.v)}</b>
            </span>
          ))}
        </div>
      ) : null}
    </div>
  );
}

/** toPoints turns API samples into chart points, dropping unparsable times. */
export function toPoints(points: { time: string; value: number }[]): TimePoint[] {
  const out: TimePoint[] = [];
  for (const p of points) {
    const t = Date.parse(p.time);
    if (Number.isFinite(t) && Number.isFinite(p.value)) {
      out.push({ t, v: p.value });
    }
  }
  return out;
}

/**
 * toRate turns a cumulative counter into a per-second rate. A counter that
 * goes backwards (a reset) yields no point for that interval.
 */
export function toRate(points: TimePoint[]): TimePoint[] {
  const out: TimePoint[] = [];
  for (let i = 1; i < points.length; i++) {
    const dt = (points[i].t - points[i - 1].t) / 1000;
    const dv = points[i].v - points[i - 1].v;
    if (dt > 0 && dv >= 0) {
      out.push({ t: points[i].t, v: dv / dt });
    }
  }
  return out;
}
