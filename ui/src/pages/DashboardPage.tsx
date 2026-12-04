import { Fragment, useState } from "react";
import { getNodeMetrics, listEvents } from "../api/client";
import type { EventItem, MetricsResponse, TaskItem } from "../api/phase2";
import { ActivityDetail, fieldsFromRecord } from "../components/ActivityDetail";
import { CodeholdPendingBanner } from "../components/CodeholdPendingBanner";
import { ErrorState } from "../components/EmptyState";
import { MONITOR_RANGES, hostTiles, type MonitorRange } from "../components/HostMonitor";
import { Icon } from "../components/Icon";
import { Link } from "../components/Link";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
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
  const tiles = hostTiles(metrics, range, node?.memory_bytes, metricsQ.loading);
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
  const recentTasks = allTasks.slice(0, 6);
  const failedTasks = recentTasks.filter((t) => t.state === "failed");
  const troubled = scopes.filter((x) => x.tone === "bad" || x.tone === "warn").length;

  const activity: Activity[] = [
    ...(eventsQ.data ?? []).slice(0, 8).map((e) => ({ kind: "event" as const, id: `e:${e.id}`, when: e.created_at, event: e })),
    ...allTasks.slice(0, 8).map((t) => ({ kind: "task" as const, id: `t:${t.id}`, when: t.updated_at || t.created_at || "", task: t })),
  ]
    .sort((a, b) => Date.parse(b.when || "0") - Date.parse(a.when || "0"))
    .slice(0, 10);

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
      <PageHeader
        id="dashboard-heading"
        title="Dashboard"
        actions={details ? <Segmented<MonitorRange> ariaLabel="Time range" value={range} onChange={setRange} options={MONITOR_RANGES.map((r) => ({ id: r.id, label: r.label }))} /> : undefined}
        kicker={node ? `${node.name} · ${node.host_os || "host OS not reported"}${node.cpu_model ? ` · ${node.cpu_model}` : ""}` : "Appliance health and capacity"}
      />
      {error ? <ErrorState>{error}</ErrorState> : null}
      <CodeholdPendingBanner />

      <section className={details ? "dash-host is-open" : "dash-host"} aria-label="Host summary">
        <div className="dash-host-tools">
          {node ? (
            <button
              type="button"
              className="btn btn-ghost btn-sm btn-icon dash-host-toggle"
              aria-expanded={details}
              aria-label={details ? "Hide host charts" : "Show host charts"}
              title={details ? "Hide host charts" : "Show host charts"}
              onClick={toggleDetails}
            >
              <Icon name="activity" size={14} />
              <span className={details ? "dash-host-chev is-open" : "dash-host-chev"}>
                <Icon name="chevron-down" size={14} />
              </span>
            </button>
          ) : null}
        </div>
        <div className="summary-grid dash-kpis">
          {tiles.map((t) => (
            <KpiTile
              key={t.id}
              className={"dash-tile is-" + t.id}
              icon={t.icon}
              label={t.label}
              value={t.value}
              meta={t.id === "cpu" ? (node?.cpu_cores ? `${node.cpu_cores} cores · ${node.cpu_threads ?? "?"} threads` : "Host CPU") : t.meta}
              spark={details ? undefined : t.spark}
              sparkMax={t.sparkMax}
              bar={t.bar}
            >
              {details ? (
                <div className="dash-tile-chart">
                  {t.chart}
                  <dl className="monitor-stats">
                    {t.stats.map(([k, v]) => (
                      <div key={k}>
                        <dt>{k}</dt>
                        <dd>{v}</dd>
                      </div>
                    ))}
                  </dl>
                </div>
              ) : null}
            </KpiTile>
          ))}
          <KpiTile
            icon="database"
            label="Storage"
            value={!poolsLoaded ? "Collecting" : pools.length ? `${formatBytes(usableBytes)} free` : "Not reported"}
            meta={!poolsLoaded ? "Loading storage" : pools.length ? `${formatBytes(physicalUsedBytes)} used · ${formatBytes(provisionedBytes)} provisioned` : "No pool yet"}
            bar={pools.length && physicalUsedBytes + usableBytes > 0 ? physicalUsedBytes / (physicalUsedBytes + usableBytes) : undefined}
          />
          <KpiTile icon="monitor" label="GPU" value={node ? (node.gpu_present ? `${node.gpu_count} detected` : "None detected") : "—"} meta={`${networks.length} guest network${networks.length === 1 ? "" : "s"}`} />
        </div>
        {details && metricsQ.error && !metrics ? <p className="banner banner-error">Metrics could not be read: {metricsQ.error}</p> : null}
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
          <span className="card-icon" aria-hidden="true">
            <Icon name="activity" size={16} />
          </span>
          <div className="card-title">
            <h2 id="dash-health">System health</h2>
            <p>Every service and its state</p>
          </div>
          <span className={troubled ? "card-badge is-warn" : "card-badge is-ok"}>
            {troubled ? `${troubled} of ${scopes.length} need attention` : servicesLoading ? "Checking" : "Healthy"}
          </span>
        </header>
        <div className="scope-grid">
          {scopes.map((x) => (
            <Link key={x.id} href={x.href} className={`scope-row is-${x.tone}`} title={TONE_LABEL[x.tone]}>
              <span className="health-pip" aria-hidden="true" />
              <span className="scope-label">{x.label}</span>
              <span className="scope-value">{x.value}</span>
              <span className="scope-detail">{x.detail}</span>
              <span className="visually-hidden">{TONE_LABEL[x.tone]}</span>
            </Link>
          ))}
        </div>
      </section>

        <section className="panel dash-card" aria-labelledby="dash-workloads">
          <header className="card-head">
            <span className="card-icon" aria-hidden="true">
              <Icon name="workloads" size={16} />
            </span>
            <div className="card-title">
              <h2 id="dash-workloads">Workloads</h2>
              <p>Containers, VMs and game servers</p>
            </div>
            <Link href="/workloads" className="card-go" aria-label="Open Workloads">
              <Icon name="expand" size={14} />
            </Link>
          </header>
          <p className="card-figure">
            {workloadsLoaded ? (
              <>
                {workloadCounts.running}
                <span className="muted"> / {wlItems.length}</span>
              </>
            ) : (
              "Collecting"
            )}
          </p>
          <p className="muted card-sub">Running</p>
          <span className="kpi-bar-track">
            <span className="kpi-bar-fill" style={{ width: `${wlItems.length ? (workloadCounts.running / wlItems.length) * 100 : 0}%` }} />
          </span>
          {workloadsLoaded ? (
            <p className="card-chips">
              <span className="chip-dot is-ok">{workloadCounts.running} running</span>
              <span className="chip-dot">{workloadCounts.stopped} stopped</span>
              {workloadCounts.other ? <span className="chip-dot is-warn">{workloadCounts.other} other</span> : null}
            </p>
          ) : null}
        </section>
        <section className="panel dash-card" aria-labelledby="dash-tasks">
          <header className="card-head">
            <span className="card-icon" aria-hidden="true">
              <Icon name="tasks" size={16} />
            </span>
            <div className="card-title">
              <h2 id="dash-tasks">Tasks</h2>
              <p>Jobs the appliance is running</p>
            </div>
            <Link href="/tasks" className="card-go" aria-label="Open tasks">
              <Icon name="expand" size={14} />
            </Link>
          </header>
          <p className="card-figure">{!tasksLoaded ? "Collecting" : `${recentTasks.filter((t) => t.state === "running").length} running`}</p>
          <p className={tasksLoaded && failedTasks.length ? "card-sub is-bad" : "muted card-sub"}>
            {!tasksLoaded ? "Loading tasks" : failedTasks.length ? `${failedTasks.length} failed recently` : "No recent failures"}
          </p>
        </section>
      </div>

      <section className="panel dash-card dash-activity" aria-labelledby="dash-activity">
        <header className="card-head">
          <span className="card-icon" aria-hidden="true">
            <Icon name="events" size={16} />
          </span>
          <div className="card-title">
            <h2 id="dash-activity">Recent activity</h2>
            <p>Events and tasks, newest first</p>
          </div>
          <span className="toolbar-group">
            <Link href="/audit">Audit log</Link>
            <Link href="/tasks">Tasks</Link>
          </span>
        </header>
        {!eventsLoaded && !tasksLoaded ? (
          <p className="muted">Collecting</p>
        ) : activity.length === 0 ? (
          <p className="muted">No events or tasks yet.</p>
        ) : (
          <div className="table-wrap">
            <table className="table activity-table">
              <thead>
                <tr>
                  <th scope="col">Type</th>
                  <th scope="col">What</th>
                  <th scope="col" className="num">
                    When
                  </th>
                </tr>
              </thead>
              <tbody>
                {activity.map((a) => {
                  const title = a.kind === "event" ? eventHeadline(a.event.type, a.event.payload) : taskIntentTitle(a.task);
                  const msg = a.kind === "task" ? humanTaskMessage(a.task.message) : "";
                  return (
                    <Fragment key={a.id}>
                      <tr className={open === a.id ? "is-open" : undefined}>
                        <td>{a.kind === "event" ? <span className="kind-tag">Event</span> : <StatusBadge status={a.task.state} />}</td>
                        <td>
                          <button type="button" className="linkish activity-what" aria-expanded={open === a.id} onClick={() => setOpen(open === a.id ? null : a.id)}>
                            {title}
                            {msg ? <span className="muted"> · {msg}</span> : null}
                          </button>
                        </td>
                        <td className="num muted">
                          <time dateTime={a.when} title={formatWhen(a.when)}>{formatRelative(a.when)}</time>
                        </td>
                      </tr>
                      {open === a.id ? (
                        <tr className="activity-detail-row">
                          <td colSpan={3}>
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
