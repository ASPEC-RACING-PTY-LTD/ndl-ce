import { useEffect, useState } from "react";
import { ErrorNotice } from "../components/ErrorNotice";
import { EmptyState, LoadingState } from "../components/EmptyState";
import { Field } from "../components/Field";
import { Link } from "../components/Link";
import { PageHeader } from "../components/PageHeader";
import { SelectField } from "../components/form/SelectField";
import { confirmAction } from "../confirm";
import { SummaryCard } from "../ui/SummaryCard";
import { errText, fmtRes, hostingApi, type Settings, type Task } from "./api";
import { EventList, ResMeters, Section, TaskStatus, num, taskWaiting, useHostingGrants, useLoad } from "./common";

export function HostingOverviewPage() {
  const { data, error } = useLoad(() => hostingApi.overview(), [], 15000);
  if (error) {
    return (
      <section className="page page-wide">
        <PageHeader id="hosting-heading" title="Hosting" icon="cloud" />
        <ErrorNotice error={error} />
      </section>
    );
  }
  if (!data) {
    return <LoadingState />;
  }
  if (!data.enabled) {
    return (
      <section className="page page-wide">
        <PageHeader id="hosting-heading" title="Hosting" icon="cloud" />
        <EmptyState title="Hosting Provider Integration is off">
          Turn it on from <Link href="/settings/features">Add Features</Link>.
        </EmptyState>
      </section>
    );
  }
  const setupDone = (data.pools?.length ?? 0) > 0 && (data.integrations?.total ?? 0) > 0;
  return (
    <section className="page page-wide" aria-labelledby="hosting-heading">
      <PageHeader
        id="hosting-heading"
        title="Hosting"
        icon="cloud"
        kicker="Connect hosting platforms that provision servers from isolated resource pools through a scoped API."
      />
      {data.runtime && !data.runtime.ready ? (
        <p className="banner banner-error">Game servers cannot be provisioned right now: {data.runtime.reason}</p>
      ) : null}
      {data.runtime && !data.runtime.hosted_ops ? (
        <p className="banner banner-error">This host cannot enforce per-server disk limits, so managed servers cannot be created.</p>
      ) : null}
      {!setupDone ? <SetupSteps pools={data.pools?.length ?? 0} integrations={data.integrations?.total ?? 0} /> : null}
      <div className="summary-grid">
        <SummaryCard label="Integrations" value={`${data.integrations?.active ?? 0} active`} meta={`${data.integrations?.total ?? 0} in total`} />
        <SummaryCard
          label="Managed servers"
          value={data.servers?.total ?? 0}
          meta={Object.entries(data.servers?.by_status ?? {})
            .map(([k, v]) => `${v} ${k}`)
            .join(", ") || "None yet"}
        />
        <SummaryCard
          label="Awaiting approval"
          value={data.tasks?.awaiting_approval ?? 0}
          meta={<Link href="/hosting/tasks">Provisioning tasks</Link>}
          tone={(data.tasks?.awaiting_approval ?? 0) > 0 ? "warn" : undefined}
        />
        <SummaryCard
          label="Failing webhooks"
          value={data.webhooks?.failing ?? 0}
          meta={<Link href="/hosting/webhooks">Deliveries</Link>}
          tone={(data.webhooks?.failing ?? 0) > 0 ? "danger" : undefined}
        />
      </div>

      <Section title="Resource pools" actions={<Link className="btn btn-secondary btn-sm" href="/hosting/pools">Manage pools</Link>}>
        {(data.pools ?? []).length === 0 ? (
          <p className="meta">No pools yet.</p>
        ) : (
          <div className="hosting-pool-grid">
            {(data.pools ?? []).map((p) => (
              <article key={p.id} className="hosting-pool-card">
                <h3>
                  <Link href={`/hosting/pools/${p.id}`}>{p.name}</Link>
                  {p.spec.maintenance ? <span className="meta"> · maintenance</span> : null}
                </h3>
                <p className="meta">
                  {p.usage.servers} server(s) · remaining {fmtRes(p.usage.remaining)}
                </p>
                <ResMeters used={p.usage.committed} total={p.usage.allocatable} pending={p.usage.pending} />
              </article>
            ))}
          </div>
        )}
        {data.accounting_doc ? <p className="field-hint">{data.accounting_doc}</p> : null}
      </Section>

      <Section title="Nodes">
        <div className="table-wrap">
          <table aria-label="Node capacity">
            <thead>
              <tr>
                <th>Node</th>
                <th>Physical</th>
                <th>Host reserve</th>
                <th>Other workloads</th>
                <th>Allocated to pools</th>
                <th>Committed</th>
                <th>Unallocated</th>
                <th>Takes servers</th>
              </tr>
            </thead>
            <tbody>
              {(data.nodes ?? []).map((n) => (
                <tr key={n.node.id}>
                  <td>{n.node.name}</td>
                  <td>{n.node.known ? fmtRes(n.node.physical) : "Not reported"}</td>
                  <td>{fmtRes(n.host_reserve)}</td>
                  <td>{fmtRes(n.node.external)}</td>
                  <td>{fmtRes(n.pools_allocated)}</td>
                  <td>{fmtRes(n.committed)}</td>
                  <td>{fmtRes(n.unallocated)}</td>
                  <td>{n.node.game_capable ? "Yes" : <span className="meta">No: {n.node.reason}</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="field-hint">Memory never counts swap. Allocations are counted in full, whether or not a server uses them.</p>
      </Section>

      {(data.tasks?.failed_24h ?? []).length > 0 ? (
        <Section title="Failed tasks in the last 24 hours">
          <TaskTable tasks={data.tasks?.failed_24h ?? []} />
        </Section>
      ) : null}

      <Section title="Recent activity" actions={<Link className="btn btn-ghost btn-sm" href="/hosting/activity">All activity</Link>}>
        <EventList events={data.recent_events ?? []} />
      </Section>

      <Section title="Limitations">
        <ul>
          {(data.limitations ?? []).map((l) => (
            <li key={l}>{l}</li>
          ))}
        </ul>
        <p className="field-hint">
          Turning the feature off in Add Features blocks the integration API and pauses tasks and webhooks. Servers keep running and
          nothing is deleted.
        </p>
      </Section>
    </section>
  );
}

function SetupSteps({ pools, integrations }: { pools: number; integrations: number }) {
  const steps = [
    { done: true, label: "Turn on Hosting Provider Integration", href: "/settings/features" },
    { done: pools > 0, label: "Create a resource pool: allocate CPU, memory and storage on a node and choose its templates and ports", href: "/hosting/pools" },
    { done: integrations > 0, label: "Create an integration for the hosting platform and assign it the pool", href: "/hosting/integrations" },
    { done: false, label: "Create an API key for the integration and store it in the platform", href: "/hosting/credentials" },
    { done: false, label: "Add a webhook, run the connection test and export the documentation", href: "/hosting/integrations" },
  ];
  return (
    <Section title="Set up">
      <ol className="hosting-steps">
        {steps.map((s) => (
          <li key={s.label} className={s.done ? "is-done" : ""}>
            <Link href={s.href}>{s.label}</Link>
            {s.done ? <span className="meta"> · done</span> : null}
          </li>
        ))}
      </ol>
    </Section>
  );
}

export function TaskTable({ tasks, onChanged, withIntegration = true }: { tasks: Task[]; onChanged?: () => void; withIntegration?: boolean }) {
  const { manage } = useHostingGrants();
  const [error, setError] = useState<string | null>(null);
  const act = async (fn: () => Promise<unknown>) => {
    setError(null);
    try {
      await fn();
      onChanged?.();
    } catch (err) {
      setError(errText(err, "The task could not be changed"));
    }
  };
  if (tasks.length === 0) {
    return <p className="meta">No tasks.</p>;
  }
  return (
    <>
      {error ? <ErrorNotice error={error} /> : null}
      <div className="table-wrap">
        <table aria-label="Provisioning tasks">
          <thead>
            <tr>
              <th>Created</th>
              <th>Task</th>
              {withIntegration ? <th>Integration</th> : null}
              <th>Server</th>
              <th>Status</th>
              <th>Detail</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {tasks.map((t) => (
              <tr key={t.id}>
                <td className="cell-mono">{new Date(t.created_at).toLocaleString()}</td>
                <td>
                  <code>{t.kind}</code>
                </td>
                {withIntegration ? <td>{t.integration_name || t.integration_id || "–"}</td> : null}
                <td>{t.server_id ? <Link href={`/hosting/servers/${t.server_id}`}>{t.server_id}</Link> : "–"}</td>
                <td>
                  <TaskStatus task={t} />
                </td>
                <td className="hosting-detail">
                  {t.error ? `${t.error.code}: ${t.error.message}` : taskWaiting(t) ?? (t.kind === "resize" && t.request ? requestText(t.request) : "")}
                  {(t.result as { restart_required?: boolean } | undefined)?.restart_required ? " · restart required to apply everything" : ""}
                </td>
                <td>
                  {t.status === "awaiting_approval" && manage ? (
                    <span className="btn-row">
                      <button type="button" className="btn btn-primary btn-sm" onClick={() => void act(() => hostingApi.approveTask(t.id))}>
                        Approve
                      </button>
                      <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        onClick={() => {
                          const reason = window.prompt("Reason sent to the integration", "") ?? "";
                          void act(() => hostingApi.rejectTask(t.id, reason));
                        }}
                      >
                        Reject
                      </button>
                    </span>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

function requestText(req: Record<string, unknown>): string {
  const r = req as { vcpu?: number; memory_mb?: number; storage_gb?: number };
  if (r.vcpu || r.memory_mb || r.storage_gb) {
    return `to ${fmtRes({ vcpu: r.vcpu ?? 0, memory_mb: r.memory_mb ?? 0, storage_gb: r.storage_gb ?? 0 })}`;
  }
  return "";
}

export function HostingTasksPage() {
  const [status, setStatus] = useState("");
  const { data, error, reload } = useLoad(() => hostingApi.tasks({ status }), [status], 10000);
  return (
    <section className="page page-wide" aria-labelledby="hosting-tasks-heading">
      <PageHeader id="hosting-tasks-heading" title="Provisioning Tasks" icon="tasks" kicker="Every change an integration or administrator asks for runs as a persistent task." />
      <div className="toolbar">
        <SelectField id="task-status" label="Status" value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="">All</option>
          <option value="awaiting_approval">Awaiting approval</option>
          <option value="queued,running">Queued or running</option>
          <option value="failed,rejected">Failed or rejected</option>
          <option value="succeeded">Succeeded</option>
        </SelectField>
      </div>
      {error ? <ErrorNotice error={error} /> : null}
      {data ? <TaskTable tasks={data.items} onChanged={() => void reload()} /> : <LoadingState />}
    </section>
  );
}

export function HostingTemplatesPage() {
  const { data, error } = useLoad(() => Promise.all([hostingApi.templates(), hostingApi.pools(), hostingApi.integrations()]), []);
  const [q, setQ] = useState("");
  if (error) return <ErrorNotice error={error} />;
  if (!data) return <LoadingState />;
  const [templates, pools, integs] = data;
  const poolName = (id: string) => pools.items.find((p) => p.id === id)?.name ?? id;
  const integName = (id: string) => integs.items.find((i) => i.id === id)?.name ?? id;
  const shown = templates.items.filter((t) => !q || `${t.name} ${t.game ?? ""} ${t.id}`.toLowerCase().includes(q.toLowerCase()));
  return (
    <section className="page page-wide" aria-labelledby="hosting-templates-heading">
      <PageHeader
        id="hosting-templates-heading"
        title="Game Templates"
        icon="game"
        kicker="A template is offered to an integration when its pool lists it, and the integration either allows it or allows every template of the pool."
      />
      <div className="toolbar">
        <Field id="tmpl-q" label="Search" value={q} onChange={(e) => setQ(e.target.value)} />
      </div>
      <div className="table-wrap">
        <table aria-label="Game templates">
          <thead>
            <tr>
              <th>Template</th>
              <th>Defaults</th>
              <th>Settings integrations may change</th>
              <th>In pools</th>
              <th>Offered to</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((t) => (
              <tr key={t.id}>
                <td>
                  {t.name}
                  <div className="cell-sub cell-mono">{t.id}</div>
                </td>
                <td>{fmtRes(t.defaults)}</td>
                <td className="hosting-detail">{t.configuration.map((c) => c.key).join(", ") || "None"}</td>
                <td>{t.pool_ids.map(poolName).join(", ") || <span className="meta">None</span>}</td>
                <td>{t.integration_ids.map(integName).join(", ") || <span className="meta">None</span>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="field-hint">
        Integrations can only set a template's declared settings. Shell commands, images, privileged options, host paths and host
        networking are never exposed.
      </p>
    </section>
  );
}

export function HostingActivityPage() {
  const [integ, setInteg] = useState("");
  const integs = useLoad(() => hostingApi.integrations(), []);
  const { data, error } = useLoad(() => hostingApi.events({ integration_id: integ }), [integ], 15000);
  return (
    <section className="page page-wide" aria-labelledby="hosting-activity-heading">
      <PageHeader
        id="hosting-activity-heading"
        title="Activity and Audit Logs"
        icon="activity"
        kicker={
          <>
            Every hosting change is also written to the <Link href="/audit">audit log</Link> as hosting.* events.
          </>
        }
      />
      <div className="toolbar">
        <SelectField id="activity-integ" label="Integration" value={integ} onChange={(e) => setInteg(e.target.value)}>
          <option value="">All</option>
          {(integs.data?.items ?? []).map((i) => (
            <option key={i.id} value={i.id}>
              {i.name}
            </option>
          ))}
        </SelectField>
      </div>
      {error ? <ErrorNotice error={error} /> : null}
      {data ? <EventList events={data.items} /> : <LoadingState />}
    </section>
  );
}

export function HostingSettingsPage() {
  const { manage } = useHostingGrants();
  const { data, error, setError, reload } = useLoad(() => hostingApi.settings(), []);
  const [form, setForm] = useState<Record<string, string>>({});
  const [allowPrivate, setAllowPrivate] = useState(false);
  const [saved, setSaved] = useState(false);
  useEffect(() => {
    if (data) {
      setForm({
        host_reserve_vcpu: String(data.host_reserve_vcpu),
        host_reserve_memory_mb: String(data.host_reserve_memory_mb),
        host_reserve_storage_gb: String(data.host_reserve_storage_gb),
        public_address: data.public_address,
        task_timeout_minutes: String(data.task_timeout_minutes),
        alert_committed_percent: String(data.alert_committed_percent),
      });
      setAllowPrivate(data.webhook_allow_private);
    }
  }, [data]);
  const set = (k: string) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }));
  const save = async () => {
    if (allowPrivate && !data?.webhook_allow_private && !confirmAction("Allow webhooks to private and loopback addresses? Only do this for a platform on your own network.")) {
      return;
    }
    const body: Partial<Settings> = {
      host_reserve_vcpu: num(form.host_reserve_vcpu),
      host_reserve_memory_mb: num(form.host_reserve_memory_mb),
      host_reserve_storage_gb: num(form.host_reserve_storage_gb),
      public_address: form.public_address ?? "",
      task_timeout_minutes: num(form.task_timeout_minutes) || 45,
      alert_committed_percent: Math.min(100, num(form.alert_committed_percent)),
      webhook_allow_private: allowPrivate,
    };
    try {
      await hostingApi.putSettings(body);
      setSaved(true);
      await reload();
    } catch (err) {
      setError(errText(err, "Settings could not be saved"));
    }
  };
  return (
    <section className="page" aria-labelledby="hosting-settings-heading">
      <PageHeader id="hosting-settings-heading" title="Hosting Settings" icon="settings" />
      {error ? <ErrorNotice error={error} /> : null}
      {saved ? <p className="banner banner-ok">Saved.</p> : null}
      {!data ? (
        <LoadingState />
      ) : (
        <form
          className="form"
          onSubmit={(e) => {
            e.preventDefault();
            setSaved(false);
            void save();
          }}
        >
          <fieldset disabled={!manage}>
            <h2>Host reserve</h2>
            <p className="field-hint">Kept free on every node for the host itself. It is never allocated to a pool.</p>
            <div className="form-grid">
              <Field id="hr-cpu" label="vCPU" type="number" min={0} value={form.host_reserve_vcpu ?? ""} onChange={set("host_reserve_vcpu")} />
              <Field id="hr-mem" label="Memory" type="number" min={0} suffix="MB" value={form.host_reserve_memory_mb ?? ""} onChange={set("host_reserve_memory_mb")} />
              <Field id="hr-disk" label="Storage" type="number" min={0} suffix="GB" value={form.host_reserve_storage_gb ?? ""} onChange={set("host_reserve_storage_gb")} />
            </div>
            <Field
              id="pub-addr"
              label="Public address"
              value={form.public_address ?? ""}
              onChange={set("public_address")}
              hint="The host name or IP players connect to. A pool can set its own."
            />
            <Field
              id="task-timeout"
              label="Task timeout"
              type="number"
              min={1}
              max={360}
              suffix="minutes"
              value={form.task_timeout_minutes ?? ""}
              onChange={set("task_timeout_minutes")}
              hint="A task that runs longer fails and its changes are rolled back where possible."
            />
            <Field
              id="alert-pct"
              label="Capacity alert"
              type="number"
              min={0}
              max={100}
              suffix="% committed"
              value={form.alert_committed_percent ?? ""}
              onChange={set("alert_committed_percent")}
              hint="Notify and send pool.capacity_low when a pool's memory, CPU or storage passes this. 0 turns alerts off. Alerts never change what is sold."
            />
            <label className="check-row">
              <input type="checkbox" checked={allowPrivate} onChange={(e) => setAllowPrivate(e.target.checked)} /> Allow webhooks to private
              network addresses
            </label>
            <div className="btn-row">
              <button className="btn btn-primary" type="submit">
                Save
              </button>
            </div>
          </fieldset>
        </form>
      )}
    </section>
  );
}
