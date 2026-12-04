import { useState } from "react";
import {
  getNodeMetrics,
  listEvents,
  listNetworks,
  listNodes,
  listPools,
  listTasks,
  listWorkloads,
} from "../api/client";
import type { EventItem, MetricsResponse, NodeSummary, TaskItem } from "../api/phase2";
import type { Network } from "../api/phase4";
import type { StoragePool } from "../api/phase3";
import { ActivityDetail, fieldsFromRecord } from "../components/ActivityDetail";
import { ErrorState } from "../components/EmptyState";
import { ErrorNotice } from "../components/ErrorNotice";
import { Icon } from "../components/Icon";
import { Link } from "../components/Link";
import { lastPoint } from "../components/MetricChart";
import { HostMonitor } from "../components/HostMonitor";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import { formatBytes, formatPercent, formatWhen, honestStatus } from "../format";
import { eventHeadline, humanTaskMessage, taskIntentTitle } from "../humanize";
import { SummaryCard } from "../ui/SummaryCard";
import { TONE_LABEL, useControlPlane, useHostScope, useServiceScopes, workloadScope, type ScopeHealth, type Tone } from "../health/model";
import { CodeholdPendingBanner } from "../components/CodeholdPendingBanner";
import { useSession } from "../session";
import { useQuery } from "../query";
import { getPlatformBackup, listApprovals, listAutomationFlows } from "../api/client";
import { flowsOffByUpdate } from "../automation/updateDisabled";
import { useFeatureOn } from "../nav/NavDisclosure";
import { hasGrant } from "../rbac";

export function DashboardPage() {
  const session = useSession();
  const mutate = hasGrant(session.status === "ready" ? session.user : null, "compute.create");
  const seesApprovals = hasGrant(session.status === "ready" ? session.user : null, "approvals.view");
  const approvalsQ = useQuery("approvals-pending", () => (seesApprovals ? listApprovals("pending") : Promise.resolve(null)), 60000);
  const pendingApprovals = approvalsQ.data?.pending ?? 0;
  const automationOn = useFeatureOn("automation");
  const seesFlows = automationOn && hasGrant(session.status === "ready" ? session.user : null, "policy.read");
  const flowsQ = useQuery("automation-flows-dash", () => (seesFlows ? listAutomationFlows() : Promise.resolve(null)), 120000);
  const flowsOff = flowsOffByUpdate(flowsQ.data?.items ?? []).length;
  const nodesQ = useQuery("nodes", () => listNodes(), 15000);
  const node: NodeSummary | null = nodesQ.data?.[0] ?? null;
  const metricsQ = useQuery(`node-metrics:${node?.id ?? ""}:60`, () => (node ? getNodeMetrics(node.id, { minutes: 60 }) : Promise.resolve(null)), 15000);
  const metrics: MetricsResponse | null = metricsQ.data ?? null;
  const eventsQ = useQuery("events", () => listEvents(), 10000);
  const tasksQ = useQuery("tasks", () => listTasks(), 5000);
  const poolsQ = useQuery("pools", () => listPools(), 15000);
  const networksQ = useQuery("networks", () => listNetworks(), 30000);
  const workloadsQ = useQuery("workloads", () => listWorkloads(), 10000);
  const control = useControlPlane(30000);
  const host = useHostScope();
  const { services, loading: servicesLoading } = useServiceScopes();
  const recoveryQ = useQuery("platform-backup", () => getPlatformBackup().catch(() => null), 60000);
  const recovery = recoveryQ.data?.health;
  const recoveryProblem = recoveryQ.data?.snapshot?.error || recoveryQ.data?.envelope?.error;
  const events: EventItem[] = (eventsQ.data ?? []).slice(0, 6);
  const tasks: TaskItem[] = (tasksQ.data ?? []).slice(0, 6);
  const pools: StoragePool[] = poolsQ.data?.items ?? [];
  const networks: Network[] = networksQ.data?.items ?? [];
  const wlItems = workloadsQ.data?.items ?? [];
  const nodesLoaded = !nodesQ.loading || nodesQ.data != null;
  const poolsLoaded = !poolsQ.loading || poolsQ.data != null;
  const tasksLoaded = !tasksQ.loading || tasksQ.data != null;
  const eventsLoaded = !eventsQ.loading || eventsQ.data != null;
  const workloadsLoaded = workloadsQ.data != null;
  const setupLoaded = poolsLoaded && (!networksQ.loading || networksQ.data != null) && (!workloadsQ.loading || workloadsLoaded);
  const error = nodesQ.error;
  const usable = pools.some((p) => p.status === "available" || p.status === "warning");
  const netReady = networks.some((n) => n.status === "available" || n.status === "warning");
  const needStorage = setupLoaded && !usable;
  const needNetwork = setupLoaded && !netReady;
  const needWorkload = setupLoaded && usable && netReady && wlItems.length === 0;
  const workloadCounts = {
    running: wlItems.filter((w) => w.status === "running").length,
    stopped: wlItems.filter((w) => w.status === "stopped").length,
    other: wlItems.filter((w) => w.status !== "running" && w.status !== "stopped").length,
  };
  const loaded = setupLoaded && tasksLoaded;
  const [openEvent, setOpenEvent] = useState<string | null>(null);
  const [openTask, setOpenTask] = useState<string | null>(null);

  const cpuSeries = metrics?.series.find((s) => s.name === "cpu.busy_ratio");
  const memSeries = metrics?.series.find((s) => s.name === "memory.used_bytes");
  const cpuNow = lastPoint(cpuSeries);
  const memNow = lastPoint(memSeries);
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
  const attention = [
    needStorage ? { href: "/storage", text: "No usable storage pool yet. Create a Directory pool on the Storage page." } : null,
    needNetwork ? { href: "/network", text: "No guest network yet. Create an isolated network on the Network page." } : null,
    needWorkload && mutate
      ? { href: "/workloads", text: "Storage and network are ready. Create a VM or system container on the Workloads page." }
      : null,
  ].filter((item): item is { href: string; text: string } => Boolean(item));
  const failedTasks = tasks.filter((t) => t.state === "failed");
  const poolWarn = pools.find((p) => p.status === "warning" || (p.warning_text?.length ?? 0) > 0);
  const poolWarnText = poolWarn?.warning_text?.[0] ?? "";
  const [warnHidden, setWarnHidden] = useState(() => warningHidden(poolWarnText));
  const [dismissed, setDismissed] = useState<Set<string>>(() => loadDismissed());
  const attentionKey = (item: { href: string; text: string }) => `setup:${item.text}`;
  const taskKey = (task: TaskItem) => `task:${task.id}`;
  const poolKey = `pool:${poolWarnText}`;
  const visibleAttention = attention.filter((item) => !dismissed.has(attentionKey(item)));
  const visibleFailed = failedTasks.filter((task) => !dismissed.has(taskKey(task)));
  const showPoolWarn = poolWarnText !== "" && !warnHidden && !warningHidden(poolWarnText) && !dismissed.has(poolKey);
  const attentionCount = visibleAttention.length + visibleFailed.length + (showPoolWarn ? 1 : 0) + (pendingApprovals > 0 ? 1 : 0) + (flowsOff > 0 ? 1 : 0);
  function dismiss(keys: string[]) {
    setDismissed((prev) => {
      const next = new Set(prev);
      keys.forEach((k) => next.add(k));
      saveDismissed(next);
      return next;
    });
  }
  function dismissAll() {
    if (showPoolWarn) {
      dismissWarning(poolWarnText);
      setWarnHidden(true);
    }
    dismiss([...visibleAttention.map(attentionKey), ...visibleFailed.map(taskKey)]);
  }

  const scopes: ScopeHealth[] = [
    ...(host ? [host] : []),
    control,
    {
      id: "node",
      label: "Node",
      href: "/node",
      tone: !node ? (nodesLoaded ? "warn" : "unknown") : node.stale ? "warn" : toneOf(node.status),
      value: node ? honestStatus(node.status) : nodesLoaded ? "Not enrolled" : "Loading",
      detail: node ? `${node.name}${node.stale ? " · stale" : ""}` : "No local node",
      issue: node && (node.stale || toneOf(node.status) === "bad") ? `Node ${node.name} is ${node.stale ? "stale" : honestStatus(node.status).toLowerCase()}.` : undefined,
    },
    ...(workloadsLoaded || workloadsQ.error ? [workloadScope(workloadsQ.data?.items, workloadsQ.error)] : []),
    {
      id: "storage",
      label: "Storage pools",
      href: "/storage",
      tone: !poolsLoaded ? "unknown" : pools.length === 0 ? "warn" : pools.some((p) => toneOf(p.status) === "bad") ? "bad" : poolWarn ? "warn" : "ok",
      value: !poolsLoaded ? "Loading" : `${pools.length} pool${pools.length === 1 ? "" : "s"}`,
      detail: poolWarnText || (pools.length ? `${formatBytes(usableBytes)} free` : "No pool yet"),
    },
    ...(recoveryQ.data
      ? [
          {
            id: "recovery",
            label: "Disaster recovery",
            href: "/backups",
            tone: (recoveryProblem ? "bad" : !recovery?.checked_at ? "unknown" : (recovery.missing ?? 0) + (recovery.stale ?? 0) > 0 ? "warn" : "ok") as Tone,
            value: recovery?.checked_at ? `${recovery.recoverable ?? 0}/${recovery.total ?? 0} recoverable` : "Not checked",
            detail: recoveryProblem || (recovery?.checked_at ? `${recovery.stale ?? 0} stale · ${recovery.missing ?? 0} missing` : "Checked after each platform backup"),
            issue: recoveryProblem
              ? `Platform backup: ${recoveryProblem}`
              : (recovery?.missing ?? 0) + (recovery?.stale ?? 0) > 0
                ? `Disaster recovery: ${recovery?.missing ?? 0} missing and ${recovery?.stale ?? 0} stale.`
                : undefined,
          },
        ]
      : []),
    ...services,
  ];
  const scopeIssues = scopes.filter((s) => s.issue && (s.tone === "bad" || s.tone === "warn"));
  const troubled = scopes.filter((s) => s.tone === "bad" || s.tone === "warn").length;
  const totalAttention = attentionCount + scopeIssues.length;

  return (
    <section className="page dash" aria-labelledby="dashboard-heading">
      <PageHeader
        id="dashboard-heading"
        title="Dashboard"
        kicker={node ? `${node.name} · ${node.host_os || "host OS not reported"}${node.cpu_model ? ` · ${node.cpu_model}` : ""}` : "Appliance health and capacity"}
      />
      {error ? <ErrorState>{error}</ErrorState> : null}
      <CodeholdPendingBanner />

      <section className="section" aria-labelledby="dash-health">
        <div className="section-head">
          <h2 id="dash-health">Health</h2>
          <span className={troubled ? "dash-health-sum is-warn" : "dash-health-sum"}>
            {troubled ? `${troubled} of ${scopes.length} scopes need attention` : servicesLoading ? "Checking every scope" : `All ${scopes.length} scopes healthy`}
          </span>
        </div>
        <div className="scope-grid">
          {scopes.map((s) => (
            <Link key={s.id} href={s.href} className={`scope-row is-${s.tone}`} title={TONE_LABEL[s.tone]}>
              <span className="health-pip" aria-hidden="true" />
              <span className="scope-label">{s.label}</span>
              <span className="scope-value">{s.value}</span>
              <span className="scope-detail">{s.detail}</span>
              <span className="visually-hidden">{TONE_LABEL[s.tone]}</span>
            </Link>
          ))}
        </div>
      </section>

      <section className="section" aria-labelledby="dash-attention">
        <div className="section-head">
          <h2 id="dash-attention">
            Attention{totalAttention ? <span className="count-tag">{totalAttention}</span> : null}
          </h2>
          {attentionCount > 0 ? (
            <button className="btn btn-ghost btn-sm" type="button" onClick={dismissAll}>
              Dismiss notices
            </button>
          ) : null}
        </div>
        {totalAttention > 0 ? (
          <div className="stack stack-sm">
            {scopeIssues.map((s) => (
              <p key={`scope:${s.id}`} className={s.tone === "bad" ? "banner banner-error" : "banner banner-warn"} role="status">
                <span>{s.issue}</span> <Link href={s.href}>Open {s.label}</Link>
              </p>
            ))}
            {pendingApprovals > 0 ? (
              <p className="banner banner-warn" role="status">
                {pendingApprovals === 1 ? "1 automation flow is" : `${pendingApprovals} automation flows are`} waiting for approval.{" "}
                <Link href="/iam/approvals">Review</Link>
              </p>
            ) : null}
            {flowsOff > 0 ? (
              <p className="banner banner-warn" role="status">
                {flowsOff === 1 ? "1 automation flow was" : `${flowsOff} automation flows were`} turned off by the last update and need a review.{" "}
                <Link href="/automation">Review</Link>
              </p>
            ) : null}
            {visibleAttention.map((item) => (
              <p key={item.href} className="banner banner-warn" role="status">
                <span>
                  {item.text} <Link href={item.href}>Open</Link>
                </span>
                <button className="btn btn-ghost btn-sm" type="button" onClick={() => dismiss([attentionKey(item)])}>
                  Dismiss
                </button>
              </p>
            ))}
            {showPoolWarn ? (
              <p className="banner banner-warn" role="status">
                <span>
                  {poolWarnText} <Link href="/storage">Storage</Link>
                </span>
                <button
                  className="btn btn-ghost btn-sm"
                  type="button"
                  onClick={() => {
                    dismissWarning(poolWarnText);
                    setWarnHidden(true);
                  }}
                >
                  Dismiss
                </button>
              </p>
            ) : null}
            {visibleFailed.map((task) => (
              <ErrorNotice
                key={task.id}
                title={`${taskIntentTitle(task)} failed`}
                error={humanTaskMessage(task.message) || "No reason was reported."}
                action={
                  <>
                    <button type="button" className="linkish" onClick={() => setOpenTask(task.id)}>
                      View task
                    </button>{" "}
                    <button className="btn btn-ghost btn-sm" type="button" onClick={() => dismiss([taskKey(task)])}>
                      Dismiss
                    </button>
                  </>
                }
              />
            ))}
          </div>
        ) : !loaded || servicesLoading ? (
          <p className="muted">Checking</p>
        ) : (
          <p className="attention-ok">
            <Icon name="success" size={14} />
            Nothing requires attention.
          </p>
        )}
      </section>

      <div className="summary-grid dash-kpis">
        <SummaryCard label="CPU" value={cpuNow != null ? formatPercent(cpuNow) : "Collecting"} meta={node?.cpu_cores ? `${node.cpu_cores} cores · ${node.cpu_threads ?? "?"} threads` : "Host CPU"} />
        <SummaryCard
          label="Memory"
          value={memNow != null ? formatBytes(memNow) : node ? formatBytes(node.memory_bytes) : "Not reported"}
          meta={node?.memory_bytes ? `of ${formatBytes(node.memory_bytes)}${memNow != null ? ` · ${formatPercent(memNow / node.memory_bytes)}` : ""}` : "Host memory"}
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
          value={!tasksLoaded ? "Collecting" : `${tasks.filter((t) => t.state === "running").length} running`}
          meta={!tasksLoaded ? "Loading tasks" : failedTasks.length ? `${failedTasks.length} failed recently` : "No recent failures"}
          tone={tasksLoaded && failedTasks.length ? "danger" : undefined}
        />
        <SummaryCard label="GPU" value={node ? (node.gpu_present ? `${node.gpu_count} detected` : "None detected") : "—"} meta={`${networks.length} guest network${networks.length === 1 ? "" : "s"}`} />
      </div>

      {node ? <HostMonitor nodeId={node.id} memoryTotal={node.memory_bytes} /> : null}

      {!node && nodesLoaded ? (
        <div className="empty-panel">
          <p className="empty-title">No local node</p>
          <p>The local node has not reported inventory yet.</p>
        </div>
      ) : null}

      <div className="split-grid">
        <section className="section">
          <div className="section-head">
            <h2>Recent events</h2>
            <Link href="/events">All events</Link>
          </div>
          {!eventsLoaded ? (
            <p className="muted">Collecting</p>
          ) : events.length === 0 ? (
            <p className="muted">No events yet.</p>
          ) : (
            <ul className="activity-list">
              {events.map((e) => (
                <li key={e.id} className={openEvent === e.id ? "is-open" : undefined}>
                  <button type="button" className="activity-toggle" onClick={() => setOpenEvent(openEvent === e.id ? null : e.id)}>
                    <Icon name="events" size={14} />
                    <span>{eventHeadline(e.type, e.payload)}</span>
                    <time className="muted" dateTime={e.created_at}>
                      {formatWhen(e.created_at)}
                    </time>
                  </button>
                  {openEvent === e.id ? (
                    <ActivityDetail
                      title={eventHeadline(e.type, e.payload)}
                      fields={fieldsFromRecord(e.payload, [
                        { label: "event id", value: e.id },
                        { label: "type", value: e.type },
                        { label: "created", value: e.created_at },
                        ...(e.node_id ? [{ label: "node id", value: e.node_id }] : []),
                      ])}
                      raw={e}
                      onClose={() => setOpenEvent(null)}
                    />
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </section>
        <section className="section">
          <div className="section-head">
            <h2>Recent tasks</h2>
            <Link href="/tasks">All tasks</Link>
          </div>
          {!tasksLoaded ? (
            <p className="muted">Collecting</p>
          ) : tasks.length === 0 ? (
            <p className="muted">No tasks yet.</p>
          ) : (
            <ul className="activity-list">
              {tasks.map((t) => (
                <li key={t.id} className={openTask === t.id ? "is-open" : undefined}>
                  <button type="button" className="activity-toggle" onClick={() => setOpenTask(openTask === t.id ? null : t.id)}>
                    <StatusBadge status={t.state} />
                    <span>
                      {taskIntentTitle(t)}
                      {humanTaskMessage(t.message) ? ` ${humanTaskMessage(t.message)}` : ""}
                    </span>
                    <time className="muted" dateTime={t.updated_at}>
                      {formatWhen(t.updated_at)}
                    </time>
                  </button>
                  {openTask === t.id ? (
                    <ActivityDetail
                      title={taskIntentTitle(t)}
                      fields={fieldsFromRecord(t as unknown as Record<string, unknown>, [
                        { label: "job id", value: t.id },
                        { label: "stage", value: t.stage || "Not reported" },
                        { label: "status", value: t.state },
                        { label: "created", value: t.created_at || "Not reported" },
                        { label: "updated", value: t.updated_at || "Not reported" },
                        { label: "error", value: humanTaskMessage(t.message) || t.message || "None" },
                      ])}
                      raw={t}
                      onClose={() => setOpenTask(null)}
                    />
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </section>
  );
}

const toneOf = (status?: string): Tone => {
  switch (status) {
    case "available":
    case "running":
    case "ok":
    case "healthy":
      return "ok";
    case "warning":
    case "stale":
    case "degraded":
      return "warn";
    case "failed":
    case "unavailable":
    case "error":
    case "critical":
      return "bad";
    default:
      return "unknown";
  }
};

// Dashboard storage warnings show for a day after they first appear, and
// Dismiss hides them for good. Both are remembered per browser.
const warnSeenKey = "ndl.dashboard.warning-seen:";
const warnDismissedKey = "ndl.dashboard.warning-dismissed:";
const warnShowFor = 24 * 60 * 60 * 1000;

function warningHidden(text: string): boolean {
  if (!text) {
    return true;
  }
  try {
    if (localStorage.getItem(warnDismissedKey + text)) {
      return true;
    }
    const seen = Number(localStorage.getItem(warnSeenKey + text));
    if (!seen) {
      localStorage.setItem(warnSeenKey + text, String(Date.now()));
      return false;
    }
    return Date.now() - seen > warnShowFor;
  } catch {
    return false;
  }
}

function dismissWarning(text: string) {
  try {
    localStorage.setItem(warnDismissedKey + text, "1");
  } catch {
    // Storage is unavailable; the warning stays hidden until reload.
  }
}

// Dismissed Attention items (setup hints, failed tasks) are remembered per
// browser. Only the newest entries are kept so the list stays small.
const attentionDismissedKey = "ndl.dashboard.attention-dismissed";
const attentionDismissedMax = 200;

function loadDismissed(): Set<string> {
  try {
    const raw = JSON.parse(localStorage.getItem(attentionDismissedKey) || "[]");
    return new Set(Array.isArray(raw) ? raw.filter((v): v is string => typeof v === "string") : []);
  } catch {
    return new Set();
  }
}

function saveDismissed(keys: Set<string>) {
  try {
    localStorage.setItem(attentionDismissedKey, JSON.stringify([...keys].slice(-attentionDismissedMax)));
  } catch {
    // Storage is unavailable; dismissals last until reload.
  }
}
