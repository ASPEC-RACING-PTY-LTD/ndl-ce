import { Fragment, useState } from "react";
import { getNodeMetrics, listEvents } from "../api/client";
import type { EventItem, MetricsResponse, TaskItem } from "../api/phase2";
import { ActivityDetail, fieldsFromRecord } from "../components/ActivityDetail";
import { CodeholdPendingBanner } from "../components/CodeholdPendingBanner";
import { ErrorState } from "../components/EmptyState";
import { MONITOR_RANGES, hostNow, hostTiles, type MonitorRange } from "../components/HostMonitor";
import { Icon } from "../components/Icon";
import { Link } from "../components/Link";
import { PageHeader } from "../components/PageHeader";
import { formatBytes, formatRelative, formatWhen } from "../format";
import { useScopes } from "../health/attention";
import { TONE_LABEL } from "../health/model";
import { eventHeadline, humanTaskMessage, taskIntentTitle } from "../humanize";
import { useQuery } from "../query";
import { Segmented } from "../ui/Segmented";
import { KpiTile } from "../ui/KpiTile";

type Activity =
  | { kind: "event"; id: string; when: string; event: EventItem }
  | { kind: "task"; id: string; when: string; task: TaskItem };

const DETAILS_KEY = "ndl.dashboard.host-details";

export function DashboardPage() {
  const s = useScopes();
  const { scopes, servicesLoading, node, nodesLoaded, pools, poolsLoaded, workloadsQ, workloadsLoaded, tasksQ } = s;
  const [range, setRange] = useState<MonitorRange>("60");
  const [details, setDetails] = useState<boolean>(() => {
    try {
      return localStorage.getItem(DETAILS_KEY) === "1";
    } catch {
      return false;
    }
  });
  const minutes = Number(range);
  // One read feeds the summary and the charts, so both show the same figures.
  const metricsQ = useQuery(
    `node-metrics:${node?.id ?? ""}:${range}`,
    () => (node ? getNodeMetrics(node.id, { minutes }) : Promise.resolve(null)),
    minutes <= 60 ? 15000 : 60000,
  );
  const metrics: MetricsResponse | null = metricsQ.data ?? null;
  const eventsQ = useQuery("events", () => listEvents(), 10000);
  const networks = s.networksQ.data?.items ?? [];
  const wlItems = workloadsQ.data?.items ?? [];
  const allTasks: TaskItem[] = tasksQ.data ?? [];
  const tasksLoaded = !tasksQ.loading || tasksQ.data != null;
  const eventsLoaded = !eventsQ.loading || eventsQ.data != null;
  const error = s.nodesQ.error;
  const [open, setOpen] = useState<string | null>(null);

  const workloadCounts = {
    running: wlItems.filter((w) => w.status === "running").length,
    stopped: wlItems.filter((w) => w.status === "stopped").length,
    other: wlItems.filter((w) => w.status !== "running" && w.status !== "stopped").length,
  };
  const tiles = hostTiles(metrics, range, node?.memory_bytes, metricsQ.loading, 120);
  const usableBytes = pools.reduce((sum, p) => sum + (p.usable_bytes ?? 0), 0);
  const physicalUsedBytes = pools.reduce((sum, p) => {
    if (p.physical_used_bytes != null) {
      return sum + p.physical_used_bytes;
    }
    if (p.total_bytes == null || p.usable_bytes == null) {
      return sum;
    }
    return sum + Math.max(p.total_bytes - p.usable_bytes, 0);
  }, 0);
  const provisionedBytes = pools.reduce((sum, p) => sum + (p.provisioned_bytes ?? 0), 0);
  const troubled = scopes.filter((x) => x.tone === "bad" || x.tone === "warn").length;

  const [kindFilter, setKindFilter] = useState<"all" | "event" | "task">("all");
  const [windowFilter, setWindowFilter] = useState<"1" | "24" | "168">("24");
  const since = Date.now() - Number(windowFilter) * 3600_000;
  const activity: Activity[] = [
    ...(kindFilter === "task" ? [] : (eventsQ.data ?? []).slice(0, 40).map((e) => ({ kind: "event" as const, id: `e:${e.id}`, when: e.created_at, event: e }))),
    ...(kindFilter === "event" ? [] : allTasks.slice(0, 40).map((t) => ({ kind: "task" as const, id: `t:${t.id}`, when: t.updated_at || t.created_at || "", task: t }))),
  ]
    .filter((a) => Date.parse(a.when || "0") >= since)
    .sort((a, b) => Date.parse(b.when || "0") - Date.parse(a.when || "0"))
    .slice(0, 8);
  const host = hostNow(metrics, node?.memory_bytes);
  const memPct = host.mem != null && host.memTotal ? host.mem / host.memTotal : undefined;
  const memText = host.mem != null && host.memTotal ? `${formatBytes(host.mem)} / ${formatBytes(host.memTotal)} (${Math.round((memPct ?? 0) * 100)}%)` : undefined;
  const poolTotal = physicalUsedBytes + usableBytes;
  const poolPct = pools.length && poolTotal > 0 ? physicalUsedBytes / poolTotal : undefined;
  const healthCols = [scopes.slice(0, Math.ceil(scopes.length / 2)), scopes.slice(Math.ceil(scopes.length / 2))];

  function toggleDetails() {
    setDetails((v) => {
      try {
        localStorage.setItem(DETAILS_KEY, v ? "0" : "1");
      } catch {
        // Storage is unavailable; the choice lasts until reload.
      }
      return !v;
    });
  }

  return (
    <section className="page dash" aria-labelledby="dashboard-heading">
      <PageHeader id="dashboard-heading" title="Dashboard" kicker={node ? `${node.name} · ${node.host_os || "host OS not reported"}${node.cpu_model ? ` · ${node.cpu_model}` : ""}` : "Infrastructure overview and system health"} />
      {error ? <ErrorState>{error}</ErrorState> : null}
      <CodeholdPendingBanner />

      <section className={details ? "dash-host is-open" : "dash-host"} aria-label="Host summary">
        {node ? (
          <button
            type="button"
            className="btn btn-ghost btn-sm btn-icon dash-host-toggle"
            aria-expanded={details}
            aria-controls="dash-host-activity"
            aria-label={details ? "Hide host activity" : "Show host activity"}
            title={details ? "Hide host activity" : "Show host activity"}
            onClick={toggleDetails}
          >
            <Icon name="activity" size={14} />
            <span className={details ? "dash-host-chev is-open" : "dash-host-chev"}>
              <Icon name="chevron-down" size={14} />
            </span>
          </button>
        ) : null}
        <div className="dash-kpis">
          <KpiTile
            className="is-cpu"
            icon="activity"
            label="CPU"
            value={tiles[0].value}
            meta={node?.cpu_cores ? `${node.cpu_cores} cores · ${node.cpu_threads ?? "?"} threads` : "Host CPU"}
            spark={tiles[0].spark}
            sparkMax={tiles[0].sparkMax}
          />
          <KpiTile
            className="is-mem"
            icon="columns"
            label="Memory"
            value={host.mem != null ? `${formatBytes(host.mem)}${host.memTotal ? ` / ${formatBytes(host.memTotal)}` : ""}` : tiles[1].value}
            meta={memPct != null ? `${Math.round(memPct * 100)}% used` : "Host memory"}
            bar={memPct}
          />
          <KpiTile
            className="is-storage"
            icon="database"
            label="Storage"
            value={!poolsLoaded ? "Collecting" : pools.length ? `${formatBytes(usableBytes)} free` : "Not reported"}
            meta={!poolsLoaded ? "Loading storage" : pools.length ? `${formatBytes(physicalUsedBytes)} used · ${formatBytes(provisionedBytes)} provisioned` : "No pool yet"}
            bar={poolPct}
          />
          <KpiTile className="is-gpu" icon="monitor" label="GPU" value={node ? (node.gpu_present ? `${node.gpu_count} detected` : "None detected") : "—"} meta={`${networks.length} guest network${networks.length === 1 ? "" : "s"}`} />
        </div>
        {node && details ? (
          <section id="dash-host-activity" className="panel dash-card dash-activity-panel" aria-labelledby="dash-host-activity-h">
            <header className="card-head">
              <span className="card-icon is-violet" aria-hidden="true">
                <Icon name="activity" size={22} />
              </span>
              <div className="card-title">
                <h2 id="dash-host-activity-h">Host activity</h2>
                <p>Resource use over time</p>
              </div>
              <Segmented<MonitorRange> ariaLabel="Time range" value={range} onChange={setRange} options={MONITOR_RANGES.map((r) => ({ id: r.id, label: r.label }))} />
            </header>
            {metricsQ.error && !metrics ? <p className="banner banner-error">Metrics could not be read: {metricsQ.error}</p> : null}
            <div className="dash-charts">
              {tiles.map((t) => (
                <section key={t.id} className="dash-chart" aria-label={t.label}>
                  <div className="dash-chart-head">
                    <h3>{t.id === "cpu" ? "CPU utilisation" : t.id === "mem" ? "Memory usage" : t.id === "net" ? "Network throughput" : "Disk I/O"}</h3>
                    <span className="dash-chart-now">
                      {t.id === "cpu" ? t.value : t.id === "mem" ? (memText ?? t.value) : (
                        <>
                          {t.value} <span className="muted">{t.meta}</span>
                        </>
                      )}
                    </span>
                  </div>
                  {t.chart}
                  <dl className="monitor-stats dash-chart-stats">
                    {t.stats.map(([k, v]) => (
                      <div key={k}>
                        <dt>{k}</dt>
                        <dd>{v}</dd>
                      </div>
                    ))}
                  </dl>
                </section>
              ))}
            </div>
          </section>
        ) : null}
      </section>

      {!node && nodesLoaded ? (
        <div className="empty-panel">
          <p className="empty-title">No local node</p>
          <p>The local node has not reported inventory yet.</p>
        </div>
      ) : null}

      <div className="dash-cards">
        <section className="panel dash-card dash-health" aria-labelledby="dash-health">
          <header className="card-head">
            <span className="card-icon is-violet" aria-hidden="true">
              <Icon name="activity" size={22} />
            </span>
            <div className="card-title">
              <h2 id="dash-health">System health</h2>
              <p>Service status and operational summary</p>
            </div>
            <span className={troubled ? "card-badge is-warn" : "card-badge is-ok"}>
              {troubled ? `${troubled} need attention` : servicesLoading ? "Checking" : "✓ Healthy"}
            </span>
          </header>
          <div className="health-cols">
            {healthCols.map((col, i) => (
              <ul key={i} className="health-list">
                {col.map((x) => (
                  <li key={x.id}>
                    <Link href={x.href} className={`health-row is-${x.tone}`} title={`${TONE_LABEL[x.tone]}${x.detail ? ` · ${x.detail}` : ""}`}>
                      <span className="health-pip" aria-hidden="true" />
                      <span className="health-name">{x.label}</span>
                      <span className="health-value">{x.value}</span>
                      <span className="visually-hidden">{TONE_LABEL[x.tone]}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            ))}
          </div>
        </section>
        <section className="panel dash-card" aria-labelledby="dash-workloads">
          <header className="card-head">
            <span className="card-icon is-blue" aria-hidden="true">
              <Icon name="workloads" size={22} />
            </span>
            <div className="card-title">
              <h2 id="dash-workloads">Workloads</h2>
              <p>Compute and service instances</p>
            </div>
            <Link href="/workloads" className="card-go" aria-label="Open Workloads">
              →
            </Link>
          </header>
          <p className="card-figure">{workloadsLoaded ? `${workloadCounts.running} / ${wlItems.length}` : "Collecting"}</p>
          <p className="card-sub">Running</p>
          <span className="kpi-bar-track is-cyan">
            <span className="kpi-bar-fill" style={{ width: `${wlItems.length ? (workloadCounts.running / wlItems.length) * 100 : 0}%` }} />
          </span>
          {workloadsLoaded ? (
            <p className="card-chips">
              <span className="chip-dot is-ok">{workloadCounts.running} Running</span>
              <span className="chip-dot is-blue">{workloadCounts.stopped} Stopped</span>
              {workloadCounts.other ? <span className="chip-dot is-warn">{workloadCounts.other} Other</span> : null}
            </p>
          ) : null}
        </section>
        <section className="panel dash-card" aria-labelledby="dash-pools">
          <header className="card-head">
            <span className="card-icon is-green" aria-hidden="true">
              <Icon name="database" size={22} />
            </span>
            <div className="card-title">
              <h2 id="dash-pools">Storage pools</h2>
              <p>Pool usage and capacity</p>
            </div>
            <Link href="/storage" className="card-go" aria-label="Open Storage">
              →
            </Link>
          </header>
          <p className="card-figure">{!poolsLoaded ? "Collecting" : `${pools.length} pool${pools.length === 1 ? "" : "s"}`}</p>
          <p className="card-sub">{pools.length ? `${formatBytes(physicalUsedBytes)} used · ${formatBytes(usableBytes)} free` : "No pool yet"}</p>
          {poolPct != null ? (
            <div className="kpi-bar is-cyan">
              <span className="kpi-bar-track">
                <span className="kpi-bar-fill" style={{ width: `${(poolPct * 100).toFixed(1)}%` }} />
              </span>
              <span className="kpi-bar-label">{Math.round(poolPct * 100)}%</span>
            </div>
          ) : null}
        </section>
      </div>

      <section className="panel dash-card dash-activity" aria-labelledby="dash-activity">
        <header className="card-head">
          <span className="card-icon is-violet" aria-hidden="true">
            <Icon name="events" size={22} />
          </span>
          <div className="card-title is-inline">
            <h2 id="dash-activity">Recent activity</h2>
            <p>Events and tasks (most recent first)</p>
          </div>
          <select className="field-input dash-select" aria-label="Show" value={kindFilter} onChange={(e) => setKindFilter(e.target.value as "all" | "event" | "task")}>
            <option value="all">All activity</option>
            <option value="event">Events</option>
            <option value="task">Tasks</option>
          </select>
          <select className="field-input dash-select" aria-label="Period" value={windowFilter} onChange={(e) => setWindowFilter(e.target.value as "1" | "24" | "168")}>
            <option value="1">Last hour</option>
            <option value="24">Last 24h</option>
            <option value="168">Last 7 days</option>
          </select>
          <Link href="/audit" className="btn btn-ghost btn-sm" title="Open the Audit log">
            Audit log
          </Link>
        </header>
        {!eventsLoaded && !tasksLoaded ? (
          <p className="muted">Collecting</p>
        ) : activity.length === 0 ? (
          <p className="muted">No events or tasks in this period.</p>
        ) : (
          <div className="table-wrap">
            <table className="table activity-table">
              <thead>
                <tr>
                  <th scope="col">Time</th>
                  <th scope="col">Type</th>
                  <th scope="col">Details</th>
                  <th scope="col">Status</th>
                  <th scope="col">
                    <span className="visually-hidden">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {activity.map((a) => {
                  const title = a.kind === "event" ? eventHeadline(a.event.type, a.event.payload) : taskIntentTitle(a.task);
                  const msg = a.kind === "task" ? humanTaskMessage(a.task.message) : "";
                  const state = a.kind === "task" ? a.task.state : "recorded";
                  return (
                    <Fragment key={a.id}>
                      <tr className={open === a.id ? "is-open" : undefined}>
                        <td className="activity-time">
                          <time dateTime={a.when} title={`${formatWhen(a.when)} · ${formatRelative(a.when)}`}>
                            {clock(a.when)}
                          </time>
                        </td>
                        <td>
                          <span className="activity-type">
                            <Icon name={a.kind === "event" ? "events" : "settings"} size={15} />
                            {a.kind === "event" ? "Event" : "Task"}
                          </span>
                        </td>
                        <td className="activity-what">
                          {title}
                          {msg ? <span className="muted"> · {msg}</span> : null}
                        </td>
                        <td>
                          <span className={`activity-state is-${state}`}>
                            {state === "succeeded" ? "✓ Succeeded" : state === "failed" ? "✕ Failed" : state === "recorded" ? "✓ Recorded" : state.charAt(0).toUpperCase() + state.slice(1)}
                          </span>
                        </td>
                        <td className="activity-more">
                          <button type="button" className="btn btn-ghost btn-sm btn-icon" aria-expanded={open === a.id} aria-label={`Details for ${title}`} onClick={() => setOpen(open === a.id ? null : a.id)}>
                            <Icon name="more" size={15} />
                          </button>
                        </td>
                      </tr>
                      {open === a.id ? (
                        <tr className="activity-detail-row">
                          <td colSpan={5}>
                            {a.kind === "event" ? (
                              <ActivityDetail
                                title={title}
                                fields={fieldsFromRecord(a.event.payload, [
                                  { label: "event id", value: a.event.id },
                                  { label: "type", value: a.event.type },
                                  { label: "created", value: a.event.created_at },
                                  ...(a.event.node_id ? [{ label: "node id", value: a.event.node_id }] : []),
                                ])}
                                raw={a.event}
                                onClose={() => setOpen(null)}
                              />
                            ) : (
                              <ActivityDetail
                                title={title}
                                fields={fieldsFromRecord(a.task as unknown as Record<string, unknown>, [
                                  { label: "job id", value: a.task.id },
                                  { label: "stage", value: a.task.stage || "Not reported" },
                                  { label: "status", value: a.task.state },
                                  { label: "created", value: a.task.created_at || "Not reported" },
                                  { label: "updated", value: a.task.updated_at || "Not reported" },
                                  { label: "error", value: msg || a.task.message || "None" },
                                ])}
                                raw={a.task}
                                onClose={() => setOpen(null)}
                              />
                            )}
                          </td>
                        </tr>
                      ) : null}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </section>
  );
}

/** clock shows today's times as HH:MM:SS and older ones with their date. */
function clock(when: string): string {
  const d = new Date(when);
  if (Number.isNaN(d.getTime())) {
    return when || "—";
  }
  const time = d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
  return d.toDateString() === new Date().toDateString() ? time : `${d.toLocaleDateString(undefined, { day: "numeric", month: "short" })} ${time}`;
}
