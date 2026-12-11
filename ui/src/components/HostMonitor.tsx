import type { ReactNode } from "react";
import type { IconName } from "./Icon";
import type { MetricSeries, MetricsResponse } from "../api/phase2";
import { formatBytes, formatPercent, honestStatus } from "../format";
import { TimeChart, toPoints, toRate, type TimePoint } from "./TimeChart";

export const MONITOR_RANGES = [
  { id: "15", label: "15m" },
  { id: "60", label: "1h" },
  { id: "360", label: "6h" },
  { id: "1440", label: "24h" },
  { id: "10080", label: "7d" },
] as const;

export type MonitorRange = (typeof MONITOR_RANGES)[number]["id"];

const SAMPLE_SECONDS = 15;

/**
 * perSecond turns per-sample byte counts (the agent records how much was
 * read or written since its previous sample) into bytes per second. Hourly
 * rollups average those samples, so they still cover one sample interval.
 */
export function perSecond(points: TimePoint[]): TimePoint[] {
  return points.map((p, i) => {
    const dt = i > 0 ? (p.t - points[i - 1].t) / 1000 : SAMPLE_SECONDS;
    const span = dt > 0 && dt <= 60 ? dt : SAMPLE_SECONDS;
    return { t: p.t, v: p.v / span };
  });
}

function find(m: MetricsResponse | null | undefined, name: string): MetricSeries | undefined {
  return m?.series.find((s) => s.name === name);
}

function usable(s?: MetricSeries): s is MetricSeries {
  return Boolean(s && s.status === "available" && s.points.length >= 2);
}

const rate = (v: number) => `${formatBytes(v)}/s`;
const ms = (v: number) => `${v < 10 ? v.toFixed(1) : Math.round(v)} ms`;

function last(points: TimePoint[]): number | undefined {
  return points.length ? points[points.length - 1].v : undefined;
}

function peak(points: TimePoint[]): number | undefined {
  return points.length ? Math.max(...points.map((p) => p.v)) : undefined;
}

function avg(points: TimePoint[]): number | undefined {
  return points.length ? points.reduce((n, p) => n + p.v, 0) / points.length : undefined;
}

function Empty({ status }: { status?: string }) {
  return (
    <p className="chart-empty" role="status">
      {status === "stale" ? "Stale" : status === "unavailable" ? "Unavailable" : "Collecting data"}
    </p>
  );
}

function sum(points: TimePoint[]): number {
  // Points are per-second rates; each covers the gap to the one before it.
  let total = 0;
  for (let i = 1; i < points.length; i++) {
    total += points[i].v * Math.max(0, (points[i].t - points[i - 1].t) / 1000);
  }
  return total;
}

/** hostNow reads the newest CPU and memory figures from a metrics response. */
export function hostNow(m: MetricsResponse | null | undefined, memoryFallback?: number) {
  const cpu = find(m, "cpu.busy_ratio");
  const mem = find(m, "memory.used_bytes");
  const cpuPts = usable(cpu) ? toPoints(cpu.points) : [];
  const memPts = usable(mem) ? toPoints(mem.points) : [];
  const memTotal = last(toPoints(find(m, "memory.total_bytes")?.points ?? [])) ?? memoryFallback;
  return { cpu: last(cpuPts), mem: last(memPts), memTotal };
}

export type HostTile = {
  id: "cpu" | "mem" | "net" | "disk";
  label: string;
  value: string;
  meta: string;
  chart: ReactNode;
  stats: [string, string][];
  icon: IconName;
  /** spark is the recent trend for the strip; bar a 0..1 meter instead. */
  spark?: number[];
  sparkMax?: number;
  bar?: number;
};

/**
 * hostTiles turns one metrics read into the dashboard's four activity tiles:
 * the figure shown in the strip, and the chart and extra figures that open
 * under it. Nothing is repeated between the two.
 */
export function hostTiles(m: MetricsResponse | null | undefined, range: MonitorRange, memoryTotal?: number, loading?: boolean, height = 160): HostTile[] {
  const overall = m?.status;
  const cpu = find(m, "cpu.busy_ratio");
  const mem = find(m, "memory.used_bytes");
  const memTotal = last(toPoints(find(m, "memory.total_bytes")?.points ?? [])) ?? memoryTotal;
  const rx = find(m, "net.rx_bytes");
  const tx = find(m, "net.tx_bytes");
  const rd = find(m, "io.read_bytes");
  const wr = find(m, "io.write_bytes");
  const rdLat = find(m, "disk.read_latency_ms");
  const wrLat = find(m, "disk.write_latency_ms");

  const cpuPts = usable(cpu) ? toPoints(cpu.points) : [];
  const memPts = usable(mem) ? toPoints(mem.points) : [];
  const rxPts = usable(rx) ? toRate(toPoints(rx.points)) : [];
  const txPts = usable(tx) ? toRate(toPoints(tx.points)) : [];
  const rdPts = usable(rd) ? perSecond(toPoints(rd.points)) : [];
  const wrPts = usable(wr) ? perSecond(toPoints(wr.points)) : [];
  const rlPts = usable(rdLat) ? toPoints(rdLat.points) : [];
  const wlPts = usable(wrLat) ? toPoints(wrLat.points) : [];
  const label = MONITOR_RANGES.find((r) => r.id === range)?.label ?? "";
  const notReady = !m || overall === "stale" || overall === "unavailable";
  const none = loading && !m ? "Collecting" : m && overall !== "available" ? honestStatus(overall) : "Not reported";
  const fmtPct = (v?: number) => (v == null ? "–" : formatPercent(v));
  const fmtB = (v?: number) => (v == null ? "–" : formatBytes(v));
  const fmtR = (v?: number) => (v == null ? "–" : rate(v));
  const fmtMs = (v?: number) => (v == null ? "–" : ms(v));
  const cpuNow = last(cpuPts);
  const memNow = last(memPts);

  return [
    {
      id: "cpu",
      label: "CPU",
      icon: "activity",
      spark: cpuPts.slice(-60).map((p) => p.v),
      sparkMax: 0.1,
      value: cpuNow != null ? formatPercent(cpuNow) : none,
      meta: "",
      stats: [
        ["Average", fmtPct(avg(cpuPts))],
        ["Peak", fmtPct(peak(cpuPts))],
      ],
      chart:
        notReady || cpuPts.length < 2 ? (
          <Empty status={overall} />
        ) : (
          <TimeChart height={height} label={`CPU busy over ${label}`} series={[{ id: "cpu", label: "Busy", points: cpuPts, color: "var(--viz-cyan)" }]} format={(v) => formatPercent(v)} axisFormat={(v) => `${Math.round(v * 100)}%`} min={0} max={1} />
        ),
    },
    {
      id: "mem",
      label: "Memory",
      icon: "columns",
      bar: memNow != null && memTotal ? memNow / memTotal : undefined,
      value: memNow != null ? formatBytes(memNow) : memoryTotal ? formatBytes(memoryTotal) : none,
      meta: memTotal ? `of ${formatBytes(memTotal)}` : "Host memory",
      stats: [
        ["Average", fmtB(avg(memPts))],
        ["Peak", fmtB(peak(memPts))],
        ["Free", memNow != null && memTotal ? formatBytes(Math.max(memTotal - memNow, 0)) : "–"],
      ],
      chart:
        notReady || memPts.length < 2 ? (
          <Empty status={overall} />
        ) : (
          <TimeChart height={height} label={`Memory used over ${label}`} series={[{ id: "mem", label: "Used", points: memPts, color: "var(--viz-violet)" }]} format={(v) => formatBytes(v)} min={0} max={memTotal} binary />
        ),
    },
    {
      id: "net",
      label: "Network",
      icon: "network",
      spark: rxPts.slice(-60).map((p, i) => p.v + (txPts.slice(-60)[i]?.v ?? 0)),
      value: rxPts.length ? `↓ ${rate(last(rxPts) ?? 0)}` : none,
      meta: txPts.length ? `↑ ${rate(last(txPts) ?? 0)} sent` : "Received and sent",
      stats: [
        ["Peak in", fmtR(peak(rxPts))],
        ["Peak out", fmtR(peak(txPts))],
        ["Received", rxPts.length ? formatBytes(sum(rxPts)) : "–"],
        ["Sent", txPts.length ? formatBytes(sum(txPts)) : "–"],
      ],
      chart:
        notReady || rxPts.length < 2 ? (
          <Empty status={overall} />
        ) : (
          <>
            <TimeChart
              height={height}
              label={`Network throughput over ${label}`}
              area={false}
              series={[
                { id: "rx", label: "Received", points: rxPts, color: "var(--viz-cyan)" },
                { id: "tx", label: "Sent", points: txPts, color: "var(--viz-violet)" },
              ]}
              format={rate}
              min={0}
              binary
            />
            <Legend items={[["Received", "var(--viz-cyan)"], ["Sent", "var(--viz-violet)"]]} />
          </>
        ),
    },
    {
      id: "disk",
      label: "Disk I/O",
      icon: "storage",
      spark: wrPts.slice(-60).map((p, i) => p.v + (rdPts.slice(-60)[i]?.v ?? 0)),
      value: wrPts.length ? `W ${rate(last(wrPts) ?? 0)}` : none,
      meta: rdPts.length ? `R ${rate(last(rdPts) ?? 0)} read` : "Read and write",
      stats: [
        ["Peak read", fmtR(peak(rdPts))],
        ["Peak write", fmtR(peak(wrPts))],
        ["Read latency", fmtMs(last(rlPts))],
        ["Write latency", fmtMs(last(wlPts))],
      ],
      chart:
        notReady || rdPts.length < 2 ? (
          <Empty status={overall} />
        ) : (
          <>
            <TimeChart
              height={height}
              label={`Disk throughput over ${label}`}
              area={false}
              series={[
                { id: "rd", label: "Read", points: rdPts, color: "var(--viz-cyan)" },
                { id: "wr", label: "Write", points: wrPts, color: "var(--viz-violet)" },
              ]}
              format={rate}
              min={0}
              binary
            />
            <Legend items={[["Read", "var(--viz-cyan)"], ["Write", "var(--viz-violet)"]]} />
          </>
        ),
    },
  ];
}

function Legend({ items }: { items: [string, string][] }) {
  return (
    <div className="chart-legend">
      {items.map(([label, color]) => (
        <span key={label}>
          <i style={{ background: color }} />
          {label}
        </span>
      ))}
    </div>
  );
}
