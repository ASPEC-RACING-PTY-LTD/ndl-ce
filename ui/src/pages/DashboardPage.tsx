import { Fragment, useState } from "react";
import { getNodeMetrics, listEvents } from "../api/client";
import type { EventItem, MetricsResponse, TaskItem } from "../api/phase2";
import { ActivityDetail, fieldsFromRecord } from "../components/ActivityDetail";
import { CodeholdPendingBanner } from "../components/CodeholdPendingBanner";
import { ErrorState } from "../components/EmptyState";
import { MONITOR_RANGES, hostNow, hostTiles, type MonitorRange } from "../components/HostMonitor";
import { Icon } from "../components/Icon";
import { Link } from "../components/Link";
import { formatBytes, formatRelative, formatWhen } from "../format";
import { useScopes } from "../health/attention";
import { TONE_LABEL } from "../health/model";
import { eventHeadline, humanTaskMessage, taskIntentTitle } from "../humanize";
import { useQuery } from "../query";
import { Segmented } from "../ui/Segmented";


type Activity =
  | { kind: "event"; id: string; when: string; event: EventItem }
  | { kind: "task"; id: string; when: string; task: TaskItem };

function Rack() {
  return (
    <svg className="ov-rack" viewBox="0 0 188 170" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id="ov-top" x2="1" y2="1">
          <stop stopColor="#e9e0ff" /><stop offset="1" stopColor="#8b67fa" />
        </linearGradient>
        <linearGradient id="ov-face">
          <stop stopColor="#7950d8"/><stop offset="1" stopColor="#48247f"/>
        </linearGradient>
      </defs>
      {[0,1,2].map(i => <path key={i} d="M2 112 94 67 186 112 94 157Z" transform={`translate(0 ${i*7})`} stroke="#b699ff" opacity={0.4-i*.1} />)}
      {[2,1,0].map(i => (
        <g key={i} transform={`translate(0 ${i*28})`}>
          <path d="M28 38 94 6 160 38 94 71Z" fill="url(#ov-top)" stroke="#d5c2ff"/>
          <path d="M28 38 94 71V92L28 59Z" fill="url(#ov-face)" stroke="#bb9cff"/>
          <path d="M94 71 160 38V59L94 92Z" fill="#372163" stroke="#a782fa"/>
          <path d="M37 53 65 67" stroke="#312052" strokeWidth="5" strokeLinecap="round"/>
          <path d="M37 53 55 62" stroke="#64f8d3" strokeWidth="2.8" strokeLinecap="round"/>
          <circle cx="82" cy="75" r="2.6" fill="#d8ccff"/>
          {[0,1,2,3,4,5].map(k=><path key={k} d={`M${118+k*5} ${65-k*2.5}v8`} stroke="#9372ea" strokeWidth="2.4"/>)}
        </g>
      ))}
      <path d="m71 38 23-11 23 11-23 11Z" stroke="#6847bf" strokeWidth="3"/>
    </svg>
  );
}

function Trend({ points, id }: {points?: number[]; id: string}) {
  if (!points || points.length < 2) return null;
  const peak = Math.max(0.00001, ...points);
  const line = points.map((v, i) => `${i * 300 / (points.length-1)},${61-55*v/peak}`).join(" ");
  return <svg className="ov-trend" viewBox="0 0 300 64" preserveAspectRatio="none" aria-hidden="true">
    <defs><linearGradient id={`ov-${id}`} x2="0" y2="1"><stop stopColor="currentColor" stopOpacity=".4" /><stop offset="1" stopColor="currentColor" stopOpacity=".02" /></linearGradient></defs>
    <polygon points={`0,64 ${line} 300,64`} fill={`url(#ov-${id})`} />
    <polyline points={line} fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
  </svg>;
}

export function DashboardPage() {
  const s = useScopes();
  const { scopes, servicesLoading, node, nodesLoaded, pools, poolsLoaded, workloadsQ, workloadsLoaded, tasksQ } = s;
  const [range, setRange] = useState<MonitorRange>("60");
  const [selected, select] = useState(0);
  const [showAll, setShowAll] = useState(false);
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
  const tiles = hostTiles(metrics, range, node?.memory_bytes, metricsQ.loading, 136);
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
  const checking = !scopes.length || !node || !workloadsLoaded || servicesLoading || scopes.some(x => x.tone === "unknown");
  const health = troubled ? "Needs attention" : checking ? "Checking" : "All systems normal";
  const current = tiles[selected] ?? tiles[0];
  const labels = ["Processor", "Memory", "Network", "Disk I/O"];
  const poolTotal = physicalUsedBytes + usableBytes;
  const totalsKnown = pools.every(p => p.usable_bytes != null && (p.physical_used_bytes != null || p.total_bytes != null));
  const visible = showAll ? wlItems : wlItems.slice(0, 8);

  return (
    <section className="page ndl-overview" aria-labelledby="dashboard-heading">
      <header className="ov-header">
        <div><h1 id="dashboard-heading">Dashboard</h1>
          <span>{node ? [node.name, node.host_os, node.cpu_model].filter(Boolean).join("  ·  ") : "Infrastructure overview"}</span>
        </div>
        {node && <Link className="ov-node" href="/node"><Icon name="node" size={18} /> {node.name} <Icon name="expand" size={15} /></Link>}
      </header>
      {error ? <ErrorState>{error}</ErrorState> : null}
      <CodeholdPendingBanner />
      {!node && nodesLoaded && <p>No local node has reported inventory yet.</p>}
      <div className="ov-section-title">
        <h2>System</h2>
        <Segmented<MonitorRange> ariaLabel="Time range" value={range} onChange={setRange} options={MONITOR_RANGES.map((r) => ({ id: r.id, label: r.label }))} />
      </div>
      <div className="ov-system">
        <button className="ov-health" type="button" aria-pressed={selected === -1} onClick={() => select(-1)}>
          <span className="ov-label"><Icon name="shield" size={20} /> Health</span>
          <strong>{health}</strong>
          <small><i className={troubled || checking ? "ov-dot warn" : "ov-dot"}/>{scopes.filter(x => x.tone === "ok").length} of {scopes.length} checks passing</small>
          <Rack />
        </button>
        {tiles.map((t,i) => (
          <button key={t.id} type="button" className={`ov-metric ov-${t.id}`} onClick={() => select(i)} aria-pressed={selected === i}>
            <span className="ov-label"><Icon name={i === 0 ? "cpu" : t.icon} size={20} /> {labels[i]}{t.id === "disk" && <span className="visually-hidden"> write speed</span>}</span>
            <strong>{i === 1 ? (memPct != null ? `${Math.round(memPct * 100)}%` : "–") : t.value.replace(/^W /, "↑ ")}</strong>
            <small>{i === 0 && node?.cpu_cores ? `${node.cpu_cores} cores · ${node.cpu_threads ?? "?"} threads` :
              i === 1 && host.mem != null && host.memTotal ? `${formatBytes(host.mem)} of ${formatBytes(host.memTotal)}` : t.meta.replace(/^R /, "↓ ")}</small>
            {i === 1 && memPct != null ? <span className="ov-segments" aria-hidden="true">
              {Array.from({length: 36}, (_,n) => <i key={n} className={n < Math.round(memPct*36) ? "lit" : ""}/>)}
            </span> : <Trend points={t.spark} id={t.id}/>}
          </button>
        ))}
      </div>
      <div className="ov-content">
      <div className="ov-inventory">
        <section aria-labelledby="dash-pools">
          <div className="ov-section-title">
            <h2 id="dash-pools">Storage pools</h2>
            <Link href="/storage" className="ov-link">Manage storage →</Link>
          </div>
          <div className="ov-pools">
            {!poolsLoaded ? <p>Collecting</p> : !pools.length ? <p>No storage pools configured.</p> : pools.map(p => {
              const used = p.physical_used_bytes ?? (p.total_bytes != null && p.usable_bytes != null ? Math.max(0, p.total_bytes - p.usable_bytes) : undefined);
              const total = p.total_bytes ?? (used != null && p.usable_bytes != null ? used+p.usable_bytes : undefined);
              const percent = used != null && total ? Math.min(100, Math.round(100*used/total)) : null;
              const warn = p.status !== "available" || !!p.warning_text?.length;
              return <Link key={p.id} className="ov-pool" href="/storage" title={p.warning_text?.join(" · ") || p.status}>
                <span className="ov-pool-name"><Icon name="storage" size={24}/><b>{p.name}</b><small>{p.backend_type}</small></span>
                <span className="ov-capacity"><b>{used != null ? formatBytes(used) : "–"}</b> / {total ? formatBytes(total) : "–"}</span>
                <span className="ov-track"><i style={{width: `${percent ?? 0}%`}}/></span>
                <small><i className={warn ? "ov-dot warn" : "ov-dot"}/>{warn ? (p.warning_text?.length ? "Warning" : p.status) : "Healthy"}<span>{percent != null ? `${percent}% used` : "Usage unknown"}</span></small>
              </Link>;
            })}
          </div>
          {poolsLoaded && totalsKnown && pools.length > 0 && <div className="ov-note">{formatBytes(usableBytes)} free of {formatBytes(poolTotal)}{pools.every(p => p.provisioned_bytes != null) && ` · ${formatBytes(provisionedBytes)} provisioned`}</div>}
        </section>
        <section aria-labelledby="dash-workloads">
          <div className="ov-section-title">
            <h2 id="dash-workloads">Workloads</h2>
            {workloadsLoaded && <span className="ov-count">{workloadCounts.running} running · {workloadCounts.stopped} stopped{workloadCounts.other ? ` · ${workloadCounts.other} other` : ""}</span>}
            <Link href="/workloads" className="ov-link">Manage workloads →</Link>
          </div>
          <div className="ov-workloads">
            {!workloadsLoaded ? <p>Collecting</p> : !wlItems.length ? <p>No workloads yet.</p> : visible.map(w => (
              <Link className="ov-workload" key={w.id} href={`/workloads/${encodeURIComponent(w.id)}`}>
                <span className={w.kind === "vm" ? "ov-device vm" : "ov-device"}><Icon name={w.kind === "vm" ? "monitor" : "box"} size={24}/></span>
                <span><b>{w.name}</b><small>{[w.kind === "vm" ? "Virtual machine" : "Container", w.cpus && `${w.cpus} vCPU`, w.memory_bytes && formatBytes(w.memory_bytes)].filter(Boolean).join("  ·  ")}</small></span>
                <span className="ov-state"><i className={`ov-dot ${w.status === "running" ? "" : w.status === "stopped" ? "off" : "warn"}`}/>{w.status}</span>
              </Link>
            ))}
          </div>
          {wlItems.length > 8 && <button className="ov-link" aria-expanded={showAll} type="button" onClick={()=>setShowAll(!showAll)}>{showAll ? "Show fewer" : `Show all ${wlItems.length} workloads`}</button>}
        </section>
      </div>
      <aside className="ov-side" aria-label="System details">
        <section className="ov-inspect">
          {selected === -1 ? (
            <>
              <h2>System health</h2>
              {scopes.map(x => <Link className="ov-check" href={x.href} key={x.id} title={x.detail}><i className={`ov-dot ${x.tone === "ok" ? "" : "warn"}`}/>{x.label}<span>{x.value}</span><span className="visually-hidden">{TONE_LABEL[x.tone]}</span></Link>)}
              <small>{networks.length} guest networks · GPU · {node ? (node.gpu_present ? `${node.gpu_count} detected` : "None detected") : "Not reported"}</small>
            </>
          ) : (
            <>
              <div className="ov-section-title"><h2>{labels[selected]} activity</h2><Link href="/node" className="ov-link">View node →</Link></div>
              {metricsQ.error && !metrics && <p role="alert">{metricsQ.error}</p>}
              {current.chart}
              <dl>{current.stats.map(([k,v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>
            </>
          )}
        </section>
        <section className="ov-recent" aria-labelledby="dash-activity">
          <div className="ov-section-title"><h2 id="dash-activity">Recent activity</h2><Link href="/audit" className="ov-link">Audit log →</Link></div>
          <div className="ov-filters">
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
          </div>
        {!eventsLoaded && !tasksLoaded ? (
          <p className="muted">Collecting</p>
        ) : activity.length === 0 ? (
          <p className="muted">No events or tasks in this period.</p>
        ) : (
          <div className="ov-feed" tabIndex={0} aria-label="Activity history" role="region">
                {activity.map((a) => {
                  const title = a.kind === "event" ? eventHeadline(a.event.type, a.event.payload) : taskIntentTitle(a.task);
                  const msg = a.kind === "task" ? humanTaskMessage(a.task.message) : "";
                  const state = a.kind === "task" ? a.task.state : "recorded";
                  return (
                    <Fragment key={a.id}>
                      <button type="button" className="ov-log" aria-expanded={open === a.id} aria-label={`Details for ${title}`} onClick={() => setOpen(open === a.id ? null : a.id)}>
                        <span className={`ov-bullet ${state}`}><Icon name={a.kind === "event" ? "events" : "settings"} size={17} /></span>
                        <span><b>{title}</b><small>{a.kind === "task" ? `Task · ${state}` : "Event"}{msg && ` · ${msg}`}</small></span>
                        <time dateTime={a.when} title={formatWhen(a.when)}>{formatRelative(a.when)}</time>
                      </button>
                      {open === a.id ? (
                        <div className="ov-detail">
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
                        </div>
                      ) : null}
                    </Fragment>
                  );
                })}
          </div>
        )}

      </section>
      </aside>
      </div>
    </section>
  );
}
