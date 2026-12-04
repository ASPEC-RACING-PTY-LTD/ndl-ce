import type { ReactNode } from "react";
import type { MetricSeries, MetricsResponse } from "../api/phase2";
import { formatBytes, formatPercent, honestStatus } from "../format";
import { Segmented } from "../ui/Segmented";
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

function Panel({ title, now, stats, children }: { title: string; now: string; stats?: [string, string][]; children: ReactNode }) {
  return (
    <section className="monitor-panel" aria-label={title}>
      <div className="monitor-head">
        <h3>{title}</h3>
        <p className="monitor-value">{now}</p>
      </div>
      {children}
      {stats && stats.length ? (
        <dl className="monitor-stats">
          {stats.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      ) : null}
    </section>
  );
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

export type HostInfo = { cores?: number; threads?: number; model?: string };

/**
 * HostMonitor charts the host's CPU, memory, network and disk activity over
 * a chosen window. The caller reads the metrics once, so the figures here
 * match the summary above them.
 */
export function HostMonitor({
  metrics: m,
  error,
  range,
  onRange,
  memoryTotal,
  info,
}: {
  metrics: MetricsResponse | null | undefined;
  error?: string | null;
  range: MonitorRange;
  onRange: (r: MonitorRange) => void;
  memoryTotal?: number;
  info?: HostInfo;
}) {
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
  const fmtPct = (v?: number) => (v == null ? "—" : formatPercent(v));
  const fmtB = (v?: number) => (v == null ? "—" : formatBytes(v));
  const fmtR = (v?: number) => (v == null ? "—" : rate(v));
  const fmtMs = (v?: number) => (v == null ? "—" : ms(v));
  const memLast = last(memPts);

  return (
    <div className="host-monitor">
      <div className="monitor-bar">
        <span className="muted">
          {m && overall !== "available" ? `${honestStatus(overall)} · ` : ""}
          Over the last {label}
        </span>
        <Segmented<MonitorRange> ariaLabel="Time range" value={range} onChange={onRange} options={MONITOR_RANGES.map((r) => ({ id: r.id, label: r.label }))} />
      </div>
      {error && !m ? <p className="banner banner-error">Metrics could not be read: {error}</p> : null}
      <div className="monitor-grid">
        <Panel
          title="CPU"
          now={fmtPct(last(cpuPts))}
          stats={[
            ["Average", fmtPct(avg(cpuPts))],
            ["Peak", fmtPct(peak(cpuPts))],
            ["Cores", info?.cores ? `${info.cores} · ${info.threads ?? "?"} threads` : "—"],
            ...(info?.model ? ([["Model", info.model]] as [string, string][]) : []),
          ]}
        >
          {notReady || cpuPts.length < 2 ? <Empty status={overall} /> : <TimeChart label={`CPU busy over ${label}`} series={[{ id: "cpu", label: "Busy", points: cpuPts }]} format={(v) => formatPercent(v)} axisFormat={(v) => `${Math.round(v * 100)}%`} min={0} max={1} />}
        </Panel>
        <Panel
          title="Memory"
          now={memLast != null ? `${formatBytes(memLast)}${memTotal ? ` / ${formatBytes(memTotal)}` : ""}` : "—"}
          stats={[
            ["In use", memLast != null && memTotal ? formatPercent(memLast / memTotal) : "—"],
            ["Average", fmtB(avg(memPts))],
            ["Peak", fmtB(peak(memPts))],
            ["Free", memLast != null && memTotal ? formatBytes(Math.max(memTotal - memLast, 0)) : "—"],
          ]}
        >
          {notReady || memPts.length < 2 ? (
            <Empty status={overall} />
          ) : (
            <TimeChart label={`Memory used over ${label}`} series={[{ id: "mem", label: "Used", points: memPts, color: "var(--chart-2)" }]} format={(v) => formatBytes(v)} min={0} max={memTotal} binary />
          )}
        </Panel>
        <Panel
          title="Network"
          now={rxPts.length ? `↓ ${rate(last(rxPts) ?? 0)}  ↑ ${rate(last(txPts) ?? 0)}` : "—"}
          stats={[
            ["Peak in", fmtR(peak(rxPts))],
            ["Peak out", fmtR(peak(txPts))],
            ["Received", rxPts.length ? formatBytes(sum(rxPts)) : "—"],
            ["Sent", txPts.length ? formatBytes(sum(txPts)) : "—"],
          ]}
        >
          {notReady || rxPts.length < 2 ? (
            <Empty status={overall} />
          ) : (
            <TimeChart
              label={`Network throughput over ${label}`}
              area={false}
              series={[
                { id: "rx", label: "Received", points: rxPts, color: "var(--chart-1)" },
                { id: "tx", label: "Sent", points: txPts, color: "var(--chart-3)" },
              ]}
              format={rate}
              min={0}
              binary
            />
          )}
          {rxPts.length >= 2 ? <Legend items={[["Received", "var(--chart-1)"], ["Sent", "var(--chart-3)"]]} /> : null}
        </Panel>
        <Panel
          title="Disk I/O"
          now={rdPts.length ? `R ${rate(last(rdPts) ?? 0)}  W ${rate(last(wrPts) ?? 0)}` : "—"}
          stats={[
            ["Peak read", fmtR(peak(rdPts))],
            ["Peak write", fmtR(peak(wrPts))],
            ["Read latency", fmtMs(last(rlPts))],
            ["Write latency", fmtMs(last(wlPts))],
          ]}
        >
          {notReady || rdPts.length < 2 ? (
            <Empty status={overall} />
          ) : (
            <TimeChart
              label={`Disk throughput over ${label}`}
              area={false}
              series={[
                { id: "rd", label: "Read", points: rdPts, color: "var(--chart-2)" },
                { id: "wr", label: "Write", points: wrPts, color: "var(--chart-4)" },
              ]}
              format={rate}
              min={0}
              binary
            />
          )}
          {rdPts.length >= 2 ? <Legend items={[["Read", "var(--chart-2)"], ["Write", "var(--chart-4)"]]} /> : null}
        </Panel>
      </div>
    </div>
  );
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
