import type { MetricSeries } from "../api/phase2";
import { formatMetricValue } from "../format";
import { metricLabel } from "../labels";
import { TimeChart, toPoints, toRate } from "./TimeChart";

type MetricChartProps = {
  series: MetricSeries;
  /** Top of the value scale, e.g. a memory limit. Ratios always use 0..100%. */
  max?: number;
  height?: number;
  /** Plot a cumulative counter as a per-second rate. */
  rate?: boolean;
};

export function canDrawSeries(series: MetricSeries): boolean {
  return series.status === "available" && series.points.length >= 2;
}

export function lastPoint(series?: MetricSeries): number | undefined {
  if (!series || !canDrawSeries(series)) {
    return undefined;
  }
  return series.points[series.points.length - 1]?.value;
}

export function MetricChart({ series, max, height = 140, rate = false }: MetricChartProps) {
  if (!canDrawSeries(series)) {
    const label =
      series.status === "stale"
        ? "Stale"
        : series.status === "unavailable"
          ? "Unavailable"
          : "Collecting data";
    return (
      <p className="chart-empty" role="status">
        {label}
      </p>
    );
  }

  const ratio = series.unit === "ratio" || series.name.includes("ratio");
  const raw = toPoints(series.points);
  const points = rate ? toRate(raw) : raw;
  const format = (v: number) => (rate ? `${formatMetricValue(series.name, v, series.unit)}/s` : formatMetricValue(series.name, v, series.unit));
  const latest = series.points[series.points.length - 1].value;
  const chartLabel = `${metricLabel(series.name)}, ${formatMetricValue(series.name, latest, series.unit)}`;

  const bytes = series.unit === "bytes" || series.name.includes("bytes");
  return (
    <TimeChart
      label={chartLabel}
      height={height}
      min={0}
      max={ratio ? 1 : max}
      binary={bytes}
      axisFormat={ratio ? (v) => `${Math.round(v * 100)}%` : undefined}
      format={format}
      series={[{ id: series.name, label: metricLabel(series.name), points }]}
    />
  );
}
