import { Fragment, useState } from "react";
import { getNodeMetrics, listEvents } from "../api/client";
import type { EventItem, MetricsResponse, TaskItem } from "../api/phase2";
import { ActivityDetail, fieldsFromRecord } from "../components/ActivityDetail";
import { CodeholdPendingBanner } from "../components/CodeholdPendingBanner";
import { ErrorState } from "../components/EmptyState";
import { HostMonitor, hostNow, type MonitorRange } from "../components/HostMonitor";
import { Icon } from "../components/Icon";
import { Link } from "../components/Link";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import { formatBytes, formatPercent, formatRelative, formatWhen } from "../format";
import { useScopes } from "../health/attention";
import { TONE_LABEL } from "../health/model";
import { eventHeadline, humanTaskMessage, taskIntentTitle } from "../humanize";
import { useQuery } from "../query";
import { SummaryCard } from "../ui/SummaryCard";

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
  const now = hostNow(metrics, node?.memory_bytes);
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
        kicker={node ? `${node.name} · ${node.host_os || "host OS not reported"}${node.cpu_model ? ` · ${node.cpu_model}` : ""}` : "Appliance health and capacity"}
      />
      {error ? <ErrorState>{error}</ErrorState> : null}
      <CodeholdPendingBanner />

      <section className="dash-host" aria-label="Host summary">
        <div className="summary-grid dash-kpis">
          <SummaryCard
            label="CPU"
            value={now.cpu != null ? formatPercent(now.cpu) : metricsQ.loading ? "Collecting" : "Not reported"}
            meta={node?.cpu_cores ? `${node.cpu_cores} cores · ${node.cpu_threads ?? "?"} threads` : "Host CPU"}
          />
          <SummaryCard
            label="Memory"
            value={now.mem != null ? formatBytes(now.mem) : node ? formatBytes(node.memory_bytes) : "Not reported"}
            meta={now.memTotal ? `of ${formatBytes(now.memTotal)}${now.mem != null ? ` · ${formatPercent(now.mem / now.memTotal)}` : ""}` : "Host memory"}
          />
          <SummaryCard
            label="Storage free"
            value={!poolsLoaded ? "Collecting" : pools.length ? formatBytes(usableBytes) : "Not reported"}
            meta={!poolsLoaded ? "Loading storage" : pools.length ? `${formatBytes(physicalUsedBytes)} used · ${formatBytes(provisionedBytes)} provisioned` : "No pool yet"}
          />
          <SummaryCard
            label="Workloads"
            value={workloadsLoaded ? `${workloadCounts.running} running` : "Collecting"}
            meta={workloadsLoaded ? `${workloadCounts.stopped} stopped${workloadCounts.other ? ` · ${workloadCounts.other} other` : ""}` : "Loading workload counts"}
          />
          <SummaryCard
            label="Tasks"
            value={!tasksLoaded ? "Collecting" : `${recentTasks.filter((t) => t.state === "running").length} running`}
            meta={!tasksLoaded ? "Loading tasks" : failedTasks.length ? `${failedTasks.length} failed recently` : "No recent failures"}
            tone={tasksLoaded && failedTasks.length ? "danger" : undefined}
          />
          <SummaryCard label="GPU" value={node ? (node.gpu_present ? `${node.gpu_count} detected` : "None detected") : "—"} meta={`${networks.length} guest network${networks.length === 1 ? "" : "s"}`} />
        </div>
        {node ? (
          <button type="button" className="dash-host-toggle" aria-expanded={details} aria-controls="dash-host-details" onClick={toggleDetails}>
            <Icon name="activity" size={14} />
            <span>{details ? "Hide host activity" : "Show host activity"}</span>
            <span className="dash-host-hint muted">CPU, memory, network and disk over time</span>
            <span className={details ? "dash-host-chev is-open" : "dash-host-chev"}>
              <Icon name="chevron-down" size={14} />
            </span>
          </button>
        ) : null}
        {node && details ? (
          <div id="dash-host-details">
            <HostMonitor
              metrics={metrics}
              error={metricsQ.error}
              range={range}
              onRange={setRange}
              memoryTotal={node.memory_bytes}
              info={{ cores: node.cpu_cores, threads: node.cpu_threads, model: node.cpu_model }}
            />
          </div>
        ) : null}
      </section>

      {!node && nodesLoaded ? (
        <div className="empty-panel">
          <p className="empty-title">No local node</p>
          <p>The local node has not reported inventory yet.</p>
        </div>
      ) : null}

      <section className="section" aria-labelledby="dash-health">
        <div className="section-head">
          <h2 id="dash-health">Health</h2>
          <span className={troubled ? "dash-health-sum is-warn" : "dash-health-sum"}>
            {troubled ? `${troubled} of ${scopes.length} scopes need attention` : servicesLoading ? "Checking every scope" : `All ${scopes.length} scopes healthy`}
          </span>
        </div>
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

      <section className="section dash-activity" aria-labelledby="dash-activity">
        <div className="section-head">
          <h2 id="dash-activity">Recent activity</h2>
          <span className="toolbar-group">
            <Link href="/events">Events</Link>
            <Link href="/tasks">Tasks</Link>
          </span>
        </div>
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
