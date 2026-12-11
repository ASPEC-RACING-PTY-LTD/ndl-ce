import { useEffect, useMemo, useState } from "react";
import { ErrorNotice } from "../components/ErrorNotice";
import { EmptyState, LoadingState } from "../components/EmptyState";
import { Field } from "../components/Field";
import { Link } from "../components/Link";
import { PageHeader } from "../components/PageHeader";
import { SelectField } from "../components/form/SelectField";
import { StatusBadge } from "../components/StatusBadge";
import { confirmAction } from "../confirm";
import { navigate } from "../router";
import { Dialog } from "../ui/Dialog";
import {
  errText,
  fmtRes,
  hostingApi,
  type CheckResult,
  type Credential,
  type Delivery,
  type Integration,
  type IntegrationSpec,
  type Meta,
  type Pool,
  type Template,
  type Webhook,
} from "./api";
import { EventList, SecretReveal, Section, num, useHostingGrants, useLoad } from "./common";
import { TaskTable } from "./OverviewPages";

const lines = (v: string) =>
  v
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter(Boolean);

type FormState = {
  name: string;
  description: string;
  contact: string;
  pool_ids: string[];
  template_ids: string[];
  permissions: string[];
  max_servers: string;
  max_vcpu: string;
  max_memory_mb: string;
  max_storage_gb: string;
  rate_limit_per_minute: string;
  allowed_ips: string;
  console_commands: string;
  require_resize_approval: boolean;
  on_capacity_shortage: "reject" | "queue";
};

function toForm(i?: Integration, meta?: Meta): FormState {
  const s = i?.spec;
  return {
    name: i?.name ?? "",
    description: s?.description ?? "",
    contact: s?.contact ?? "",
    pool_ids: s?.pool_ids ?? [],
    template_ids: s?.template_ids ?? [],
    permissions: s?.permissions ?? meta?.default_scopes ?? [],
    max_servers: s?.max_servers ? String(s.max_servers) : "",
    max_vcpu: s?.max_vcpu ? String(s.max_vcpu) : "",
    max_memory_mb: s?.max_memory_mb ? String(s.max_memory_mb) : "",
    max_storage_gb: s?.max_storage_gb ? String(s.max_storage_gb) : "",
    rate_limit_per_minute: s?.rate_limit_per_minute ? String(s.rate_limit_per_minute) : "",
    allowed_ips: (s?.allowed_ips ?? []).join("\n"),
    console_commands: (s?.console_commands ?? []).join(", "),
    require_resize_approval: s?.require_resize_approval ?? false,
    on_capacity_shortage: s?.on_capacity_shortage ?? "reject",
  };
}

function fromForm(f: FormState): Partial<IntegrationSpec> & { name: string } {
  return {
    name: f.name.trim(),
    description: f.description,
    contact: f.contact,
    pool_ids: f.pool_ids,
    template_ids: f.template_ids,
    permissions: f.permissions,
    workload_types: ["game_server"],
    max_servers: num(f.max_servers),
    max_vcpu: num(f.max_vcpu),
    max_memory_mb: num(f.max_memory_mb),
    max_storage_gb: num(f.max_storage_gb),
    rate_limit_per_minute: num(f.rate_limit_per_minute),
    allowed_ips: lines(f.allowed_ips),
    console_commands: lines(f.console_commands),
    require_resize_approval: f.require_resize_approval,
    on_capacity_shortage: f.on_capacity_shortage,
  };
}

function toggle(list: string[], v: string, on: boolean): string[] {
  return on ? [...new Set([...list, v])] : list.filter((x) => x !== v);
}

function IntegrationForm({
  initial,
  meta,
  pools,
  templates,
  submitLabel,
  onSubmit,
  onCancel,
}: {
  initial: FormState;
  meta: Meta;
  pools: Pool[];
  templates: Template[];
  submitLabel: string;
  onSubmit: (f: FormState) => Promise<void>;
  onCancel: () => void;
}) {
  const [f, setF] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const set = (k: keyof FormState) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }));
  const offered = useMemo(() => {
    const ids = new Set(pools.filter((p) => f.pool_ids.includes(p.id)).flatMap((p) => p.spec.template_ids));
    return templates.filter((t) => ids.has(t.id));
  }, [pools, templates, f.pool_ids]);
  return (
    <form
      className="form"
      onSubmit={(e) => {
        e.preventDefault();
        setBusy(true);
        setError(null);
        void onSubmit(f)
          .catch((err) => setError(errText(err, "Could not save")))
          .finally(() => setBusy(false));
      }}
    >
      {error ? <ErrorNotice error={error} /> : null}
      <Field id="int-name" label="Name" value={f.name} onChange={set("name")} required maxLength={80} />
      <Field id="int-desc" label="Description" value={f.description} onChange={set("description")} />
      <Field id="int-contact" label="Contact" value={f.contact} onChange={set("contact")} hint="Who runs the hosting platform, for your records." />

      <h3>Resource pools</h3>
      {pools.length === 0 ? <p className="meta">Create a pool first.</p> : null}
      {pools.map((p) => (
        <label key={p.id} className="check-row">
          <input type="checkbox" checked={f.pool_ids.includes(p.id)} onChange={(e) => setF((x) => ({ ...x, pool_ids: toggle(x.pool_ids, p.id, e.target.checked) }))} />{" "}
          {p.name} <span className="meta">· remaining {fmtRes(p.usage.remaining)}</span>
        </label>
      ))}

      <h3>Templates</h3>
      <p className="field-hint">Leave every box clear to offer all templates of the assigned pools.</p>
      {offered.length === 0 ? <p className="meta">The assigned pools offer no templates.</p> : null}
      {offered.map((t) => (
        <label key={t.id} className="check-row">
          <input type="checkbox" checked={f.template_ids.includes(t.id)} onChange={(e) => setF((x) => ({ ...x, template_ids: toggle(x.template_ids, t.id, e.target.checked) }))} />{" "}
          {t.name}
        </label>
      ))}

      <h3>Permissions</h3>
      <p className="field-hint">The most any key of this integration can do. Keys can be narrower.</p>
      <div className="hosting-scope-grid">
        {meta.scopes.map((s) => (
          <label key={s.id} className="check-row">
            <input type="checkbox" checked={f.permissions.includes(s.id)} onChange={(e) => setF((x) => ({ ...x, permissions: toggle(x.permissions, s.id, e.target.checked) }))} />{" "}
            {s.label} <code className="meta">{s.id}</code>
          </label>
        ))}
      </div>

      <h3>Limits</h3>
      <p className="field-hint">Empty means no limit beyond the pools.</p>
      <div className="form-grid">
        <Field id="int-maxs" label="Servers" type="number" min={0} value={f.max_servers} onChange={set("max_servers")} />
        <Field id="int-maxc" label="vCPU" type="number" min={0} value={f.max_vcpu} onChange={set("max_vcpu")} />
        <Field id="int-maxm" label="Memory" type="number" min={0} suffix="MB" value={f.max_memory_mb} onChange={set("max_memory_mb")} />
        <Field id="int-maxd" label="Storage" type="number" min={0} suffix="GB" value={f.max_storage_gb} onChange={set("max_storage_gb")} />
      </div>
      <SelectField id="int-short" label="When a pool is full" value={f.on_capacity_shortage} onChange={(e) => setF((x) => ({ ...x, on_capacity_shortage: e.target.value as "reject" | "queue" }))}>
        <option value="reject">Reject the create (capacity_unavailable)</option>
        <option value="queue">Queue it until capacity frees up</option>
      </SelectField>
      <label className="check-row">
        <input type="checkbox" checked={f.require_resize_approval} onChange={(e) => setF((x) => ({ ...x, require_resize_approval: e.target.checked }))} /> Resizes need an
        administrator's approval
      </label>

      <h3>Access</h3>
      <Field id="int-rate" label="Rate limit" type="number" min={0} max={10000} suffix="requests / minute" value={f.rate_limit_per_minute} onChange={set("rate_limit_per_minute")} hint="Empty uses 120." />
      <label className="field">
        <span className="field-label">Allowed IP addresses</span>
        <textarea className="field-input" rows={3} value={f.allowed_ips} onChange={set("allowed_ips")} placeholder="203.0.113.10&#10;198.51.100.0/24" />
        <span className="field-hint">One address or CIDR per line. Empty allows any address; keys are still required.</span>
      </label>
      <Field
        id="int-console"
        label="Console commands"
        value={f.console_commands}
        onChange={set("console_commands")}
        hint="First words the integration may send to a server's console, comma separated. Empty sends none."
      />
      <div className="btn-row">
        <button type="button" className="btn btn-ghost" onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className="btn btn-primary" disabled={busy}>
          {submitLabel}
        </button>
      </div>
    </form>
  );
}

export function HostingIntegrationsPage() {
  const { manage } = useHostingGrants();
  const { data, error, reload } = useLoad(() => Promise.all([hostingApi.integrations(), hostingApi.meta(), hostingApi.pools(), hostingApi.templates()]), []);
  const [open, setOpen] = useState(false);
  if (error) return <ErrorNotice error={error} />;
  if (!data) return <LoadingState />;
  const [integs, meta, pools, templates] = data;
  return (
    <section className="page page-wide" aria-labelledby="hosting-int-heading">
      <PageHeader
        id="hosting-int-heading"
        title="Integrations"
        icon="cloud"
        kicker="Each hosting platform gets its own integration, keys, pools and limits. Integrations never see each other's servers."
        actions={
          manage ? (
            <button type="button" className="btn btn-primary" onClick={() => setOpen(true)}>
              New integration
            </button>
          ) : null
        }
      />
      {integs.items.length === 0 ? (
        <EmptyState title="No integrations">Create one for each hosting platform that will provision servers.</EmptyState>
      ) : (
        <div className="table-wrap">
          <table aria-label="Integrations">
            <thead>
              <tr>
                <th>Name</th>
                <th>Status</th>
                <th>Pools</th>
                <th>Servers</th>
                <th>Committed</th>
                <th>Keys</th>
              </tr>
            </thead>
            <tbody>
              {integs.items.map((i) => (
                <tr key={i.id} className="is-clickable" onClick={() => navigate(`/hosting/integrations/${i.id}`)}>
                  <td>
                    <Link href={`/hosting/integrations/${i.id}`}>{i.name}</Link>
                    {i.spec.description ? <div className="cell-sub">{i.spec.description}</div> : null}
                  </td>
                  <td>
                    <StatusBadge status={i.status === "active" ? "ok" : "stopped"} label={i.status === "active" ? "Active" : "Disabled"} />
                  </td>
                  <td>{i.spec.pool_ids.map((id) => pools.items.find((p) => p.id === id)?.name ?? id).join(", ") || "None"}</td>
                  <td>
                    {i.usage.servers}
                    {i.spec.max_servers ? ` of ${i.spec.max_servers}` : ""}
                  </td>
                  <td>{fmtRes(i.usage.committed)}</td>
                  <td>{i.active_keys}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Dialog open={open} wide title="New integration" onClose={() => setOpen(false)}>
        <IntegrationForm
          initial={toForm(undefined, meta)}
          meta={meta}
          pools={pools.items}
          templates={templates.items}
          submitLabel="Create integration"
          onCancel={() => setOpen(false)}
          onSubmit={async (f) => {
            const created = await hostingApi.createIntegration(fromForm(f));
            setOpen(false);
            await reload();
            navigate(`/hosting/integrations/${created.id}`);
          }}
        />
      </Dialog>
    </section>
  );
}

export function HostingIntegrationPage({ id }: { id: string }) {
  const { manage } = useHostingGrants();
  const { data, error, setError, reload } = useLoad(
    () => Promise.all([hostingApi.integration(id), hostingApi.meta(), hostingApi.pools(), hostingApi.templates(), hostingApi.tasks({ integration_id: id })]),
    [id],
    20000,
  );
  const [edit, setEdit] = useState(false);
  const [test, setTest] = useState<{ ok: boolean; checks: CheckResult[]; note: string } | null>(null);
  if (!data) return error ? <ErrorNotice error={error} /> : <LoadingState />;
  const [integ, meta, pools, templates, tasks] = data;
  const toggleStatus = async () => {
    const next = integ.status === "active" ? "disabled" : "active";
    if (next === "disabled" && !confirmAction(`Deactivate ${integ.name}? Its keys stop working. Its servers keep running and are not changed.`)) return;
    try {
      await hostingApi.setIntegrationStatus(id, next);
      await reload();
    } catch (err) {
      setError(errText(err, "Could not change the status"));
    }
  };
  const remove = async () => {
    if (!confirmAction(`Delete ${integ.name}? Only an integration without servers can be deleted.`)) return;
    try {
      await hostingApi.deleteIntegration(id);
      navigate("/hosting/integrations");
    } catch (err) {
      setError(errText(err, "Could not delete"));
    }
  };
  return (
    <section className="page page-wide" aria-labelledby="hosting-int1-heading">
      <PageHeader
        id="hosting-int1-heading"
        title={integ.name}
        icon="cloud"
        kicker={
          <>
            <Link href="/hosting/integrations">Integrations</Link> · <StatusBadge status={integ.status === "active" ? "ok" : "stopped"} label={integ.status === "active" ? "Active" : "Disabled"} />
          </>
        }
        actions={
          <span className="btn-row">
            <button type="button" className="btn btn-secondary" onClick={() => void hostingApi.testIntegration(id).then(setTest).catch((err) => setError(errText(err, "The test failed to run")))}>
              Test connection
            </button>
            <Link className="btn btn-secondary" href={`/hosting/docs?integration=${id}`}>
              Documentation
            </Link>
            {manage ? (
              <>
                <button type="button" className="btn btn-secondary" onClick={() => setEdit(true)}>
                  Edit
                </button>
                <button type="button" className="btn btn-ghost" onClick={() => void toggleStatus()}>
                  {integ.status === "active" ? "Deactivate" : "Activate"}
                </button>
                {integ.usage.servers === 0 ? (
                  <button type="button" className="btn btn-ghost btn-danger-text" onClick={() => void remove()}>
                    Delete
                  </button>
                ) : null}
              </>
            ) : null}
          </span>
        }
      />
      {error ? <ErrorNotice error={error} /> : null}
      {test ? (
        <div className={`banner ${test.ok ? "banner-ok" : "banner-warn"}`} role="status">
          <p>
            <strong>{test.ok ? "Ready." : "Not ready yet."}</strong> {test.note}
          </p>
          <ul className="hosting-checks">
            {test.checks.map((c) => (
              <li key={c.name}>
                {c.ok ? "✓" : "✗"} {c.name}: <span className="meta">{c.detail}</span>
              </li>
            ))}
          </ul>
          <button type="button" className="btn btn-ghost btn-sm" onClick={() => setTest(null)}>
            Close
          </button>
        </div>
      ) : null}
      <Section title="Configuration">
        <dl className="definition-list">
          <dt>Integration ID</dt>
          <dd className="cell-mono">{integ.id}</dd>
          <dt>Pools</dt>
          <dd>{integ.spec.pool_ids.map((pid) => pools.items.find((p) => p.id === pid)?.name ?? pid).join(", ") || "None"}</dd>
          <dt>Templates</dt>
          <dd>{integ.spec.template_ids.length ? integ.spec.template_ids.map((t) => templates.items.find((x) => x.id === t)?.name ?? t).join(", ") : "Every template of its pools"}</dd>
          <dt>Workload types</dt>
          <dd>{integ.spec.workload_types.join(", ")}</dd>
          <dt>Limits</dt>
          <dd>
            {integ.spec.max_servers || "Unlimited"} servers ·{" "}
            {integ.spec.max_vcpu || integ.spec.max_memory_mb || integ.spec.max_storage_gb
              ? fmtRes({ vcpu: integ.spec.max_vcpu, memory_mb: integ.spec.max_memory_mb, storage_gb: integ.spec.max_storage_gb }).replace(/\b0 (vCPU|MB|GB)/g, "unlimited $1")
              : "no resource quota beyond the pools"}
          </dd>
          <dt>Using</dt>
          <dd>
            {integ.usage.servers} server(s), {fmtRes(integ.usage.committed)}
          </dd>
          <dt>Permissions</dt>
          <dd>{integ.spec.permissions.join(", ") || "None"}</dd>
          <dt>Pool full</dt>
          <dd>{integ.spec.on_capacity_shortage === "queue" ? "Queue creates until capacity frees up" : "Reject creates"}</dd>
          <dt>Resize approval</dt>
          <dd>{integ.spec.require_resize_approval ? "Required" : "Not required"}</dd>
          <dt>Rate limit</dt>
          <dd>{integ.spec.rate_limit_per_minute || 120} requests a minute</dd>
          <dt>Allowed IPs</dt>
          <dd>{integ.spec.allowed_ips.join(", ") || "Any"}</dd>
          <dt>Console commands</dt>
          <dd>{integ.spec.console_commands.join(", ") || "None"}</dd>
        </dl>
      </Section>
      <CredentialsSection integration={integ} meta={meta} onChanged={() => void reload()} />
      <WebhooksSection integration={integ} meta={meta} onChanged={() => void reload()} />
      <Section title="Tasks" actions={<Link className="btn btn-ghost btn-sm" href="/hosting/tasks">All tasks</Link>}>
        <TaskTable tasks={tasks.items.slice(0, 25)} withIntegration={false} onChanged={() => void reload()} />
      </Section>
      <Section title="Activity">
        <EventList events={integ.events ?? []} />
      </Section>
      <Dialog open={edit} wide title={`Edit ${integ.name}`} onClose={() => setEdit(false)}>
        <IntegrationForm
          initial={toForm(integ, meta)}
          meta={meta}
          pools={pools.items}
          templates={templates.items}
          submitLabel="Save"
          onCancel={() => setEdit(false)}
          onSubmit={async (f) => {
            await hostingApi.updateIntegration(id, fromForm(f));
            setEdit(false);
            await reload();
          }}
        />
      </Dialog>
    </section>
  );
}

function CredentialsSection({ integration, meta, onChanged }: { integration: Integration; meta: Meta; onChanged: () => void }) {
  const { credentials: canKeys } = useHostingGrants();
  const [open, setOpen] = useState(false);
  const [reveal, setReveal] = useState<{ label: string; value: string; notice: string } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const creds = integration.credentials ?? [];
  const rotate = async (c: Credential) => {
    const grace = window.prompt(`Keep the old key working for how many minutes while the platform switches? (0 stops it now)`, "60");
    if (grace === null) return;
    try {
      const out = await hostingApi.rotateCredential(c.id, { grace_minutes: num(grace), expires_in_days: 0 });
      setReveal({ label: `New key for ${c.name}:`, value: out.key, notice: out.notice });
      onChanged();
    } catch (err) {
      setError(errText(err, "Could not rotate"));
    }
  };
  const revoke = async (c: Credential) => {
    if (!confirmAction(`Revoke ${c.name}? The platform loses access with this key at once. Servers are not affected.`)) return;
    try {
      await hostingApi.revokeCredential(c.id);
      onChanged();
    } catch (err) {
      setError(errText(err, "Could not revoke"));
    }
  };
  return (
    <Section
      title="API keys"
      actions={
        canKeys ? (
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => setOpen(true)}>
            New key
          </button>
        ) : null
      }
    >
      {error ? <ErrorNotice error={error} /> : null}
      {reveal ? <SecretReveal label={reveal.label} value={reveal.value} notice={reveal.notice} onDismiss={() => setReveal(null)} /> : null}
      <CredentialTable creds={creds} onRotate={canKeys ? rotate : undefined} onRevoke={canKeys ? revoke : undefined} />
      <p className="field-hint">Only a hash of each key is stored. A lost key cannot be shown again; rotate it instead.</p>
      <Dialog open={open} title="New API key" onClose={() => setOpen(false)}>
        <KeyForm
          integration={integration}
          meta={meta}
          onCancel={() => setOpen(false)}
          onCreated={(key, notice, name) => {
            setOpen(false);
            setReveal({ label: `Key ${name}:`, value: key, notice });
            onChanged();
          }}
        />
      </Dialog>
    </Section>
  );
}

function CredentialTable({ creds, onRotate, onRevoke, showIntegration }: { creds: (Credential & { integration?: string })[]; onRotate?: (c: Credential) => void; onRevoke?: (c: Credential) => void; showIntegration?: boolean }) {
  if (creds.length === 0) return <p className="meta">No keys yet.</p>;
  return (
    <div className="table-wrap">
      <table aria-label="API keys">
        <thead>
          <tr>
            <th>Name</th>
            {showIntegration ? <th>Integration</th> : null}
            <th>Key</th>
            <th>Scopes</th>
            <th>State</th>
            <th>Expires</th>
            <th>Last used</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {creds.map((c) => (
            <tr key={c.id}>
              <td>{c.name}</td>
              {showIntegration ? <td>{c.integration}</td> : null}
              <td className="cell-mono">{c.key}</td>
              <td className="hosting-detail">{c.scopes.join(", ")}</td>
              <td>
                <StatusBadge status={c.state === "active" ? "ok" : "stopped"} label={c.state} />
              </td>
              <td>{c.expires_at ? new Date(c.expires_at).toLocaleString() : "Never"}</td>
              <td>{c.last_used_at ? `${new Date(c.last_used_at).toLocaleString()} from ${c.last_used_ip}` : "Never"}</td>
              <td>
                {c.state === "active" && (onRotate || onRevoke) ? (
                  <span className="btn-row">
                    {onRotate ? (
                      <button type="button" className="btn btn-ghost btn-sm" onClick={() => onRotate(c)}>
                        Rotate
                      </button>
                    ) : null}
                    {onRevoke ? (
                      <button type="button" className="btn btn-ghost btn-sm btn-danger-text" onClick={() => onRevoke(c)}>
                        Revoke
                      </button>
                    ) : null}
                  </span>
                ) : null}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function KeyForm({ integration, meta, onCancel, onCreated }: { integration: Integration; meta: Meta; onCancel: () => void; onCreated: (key: string, notice: string, name: string) => void }) {
  const [name, setName] = useState("Production");
  const [days, setDays] = useState("365");
  const [scopes, setScopes] = useState<string[]>(integration.spec.permissions);
  const [error, setError] = useState<string | null>(null);
  const allowed = meta.scopes.filter((s) => integration.spec.permissions.includes(s.id));
  return (
    <form
      className="form"
      onSubmit={(e) => {
        e.preventDefault();
        void hostingApi
          .createCredential(integration.id, { name, scopes, expires_in_days: num(days) })
          .then((out) => onCreated(out.key, out.notice, name))
          .catch((err) => setError(errText(err, "Could not create the key")));
      }}
    >
      {error ? <ErrorNotice error={error} /> : null}
      <Field id="key-name" label="Name" value={name} onChange={(e) => setName(e.target.value)} required maxLength={80} />
      <Field id="key-days" label="Expires after" type="number" min={0} max={3650} suffix="days" value={days} onChange={(e) => setDays(e.target.value)} hint="0 never expires." />
      <h3>Scopes</h3>
      {allowed.map((s) => (
        <label key={s.id} className="check-row">
          <input type="checkbox" checked={scopes.includes(s.id)} onChange={(e) => setScopes((x) => toggle(x, s.id, e.target.checked))} /> {s.label}
        </label>
      ))}
      <div className="btn-row">
        <button type="button" className="btn btn-ghost" onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className="btn btn-primary" disabled={scopes.length === 0}>
          Create key
        </button>
      </div>
    </form>
  );
}

function WebhooksSection({ integration, meta, onChanged }: { integration: Integration; meta: Meta; onChanged: () => void }) {
  const { manage } = useHostingGrants();
  const [open, setOpen] = useState(false);
  const [reveal, setReveal] = useState<{ label: string; value: string; notice: string } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<string | null>(null);
  const hooks = integration.webhooks ?? [];
  const act = async (fn: () => Promise<unknown>) => {
    setError(null);
    try {
      await fn();
      onChanged();
    } catch (err) {
      setError(errText(err, "The webhook could not be changed"));
    }
  };
  return (
    <Section
      title="Webhooks"
      actions={
        manage ? (
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => setOpen(true)}>
            Add webhook
          </button>
        ) : null
      }
    >
      {error ? <ErrorNotice error={error} /> : null}
      {result ? <p className="banner">{result}</p> : null}
      {reveal ? <SecretReveal label={reveal.label} value={reveal.value} notice={reveal.notice} onDismiss={() => setReveal(null)} /> : null}
      {hooks.length === 0 ? <p className="meta">No webhooks.</p> : null}
      {hooks.map((h: Webhook) => (
        <div key={h.id} className="hosting-hook">
          <div>
            <code>{h.url}</code> <StatusBadge status={h.active ? "ok" : "stopped"} label={h.active ? "Active" : "Paused"} />
            <div className="cell-sub">{h.events.length ? h.events.join(", ") : "Every event"}</div>
          </div>
          {manage ? (
            <span className="btn-row">
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                onClick={() =>
                  void hostingApi
                    .testWebhook(h.id)
                    .then((d) => setResult(d.status === "delivered" ? `Test delivered (HTTP ${d.last_status}).` : `Test failed: ${d.last_error || `HTTP ${d.last_status}`}`))
                    .catch((err) => setError(errText(err, "The test could not be sent")))
                }
              >
                Send test
              </button>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => void act(() => hostingApi.updateWebhook(h.id, { active: !h.active }))}>
                {h.active ? "Pause" : "Resume"}
              </button>
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                onClick={() => {
                  if (!confirmAction("Rotate the signing secret? Deliveries are signed with the new secret at once.")) return;
                  void hostingApi
                    .updateWebhook(h.id, { rotate_secret: true })
                    .then((out) => {
                      setReveal({ label: "New signing secret:", value: out.secret ?? "", notice: out.notice ?? "" });
                      onChanged();
                    })
                    .catch((err) => setError(errText(err, "Could not rotate")));
                }}
              >
                Rotate secret
              </button>
              <button
                type="button"
                className="btn btn-ghost btn-sm btn-danger-text"
                onClick={() => {
                  if (confirmAction(`Delete the webhook to ${h.url}?`)) void act(() => hostingApi.deleteWebhook(h.id));
                }}
              >
                Delete
              </button>
            </span>
          ) : null}
        </div>
      ))}
      <Dialog open={open} title="Add webhook" onClose={() => setOpen(false)}>
        <WebhookForm
          meta={meta}
          onCancel={() => setOpen(false)}
          onSubmit={async (url, events) => {
            const out = await hostingApi.createWebhook(integration.id, { url, events });
            setOpen(false);
            setReveal({ label: "Signing secret:", value: out.secret, notice: out.notice });
            onChanged();
          }}
        />
      </Dialog>
    </Section>
  );
}

function WebhookForm({ meta, onCancel, onSubmit }: { meta: Meta; onCancel: () => void; onSubmit: (url: string, events: string[]) => Promise<void> }) {
  const [url, setUrl] = useState("https://");
  const [events, setEvents] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  return (
    <form
      className="form"
      onSubmit={(e) => {
        e.preventDefault();
        void onSubmit(url, events).catch((err) => setError(errText(err, "Could not add the webhook")));
      }}
    >
      {error ? <ErrorNotice error={error} /> : null}
      <Field id="hook-url" label="URL" type="url" value={url} onChange={(e) => setUrl(e.target.value)} required hint="HTTPS on a public address. Redirects are not followed." />
      <h3>Events</h3>
      <p className="field-hint">Leave every box clear to receive every event.</p>
      <div className="hosting-scope-grid">
        {meta.events.map((ev) => (
          <label key={ev} className="check-row">
            <input type="checkbox" checked={events.includes(ev)} onChange={(e) => setEvents((x) => toggle(x, ev, e.target.checked))} /> <code>{ev}</code>
          </label>
        ))}
      </div>
      <div className="btn-row">
        <button type="button" className="btn btn-ghost" onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className="btn btn-primary">
          Add webhook
        </button>
      </div>
    </form>
  );
}

export function HostingCredentialsPage() {
  const { data, error } = useLoad(async () => {
    const integs = await hostingApi.integrations();
    const all = await Promise.all(integs.items.map(async (i) => (await hostingApi.credentials(i.id)).items.map((c) => ({ ...c, integration: i.name, integration_id: i.id }))));
    return { integs: integs.items, creds: all.flat() };
  }, []);
  return (
    <section className="page page-wide" aria-labelledby="hosting-cred-heading">
      <PageHeader
        id="hosting-cred-heading"
        title="API Credentials"
        icon="key"
        kicker="Keys that hosting platforms use to call the integration API. Create, rotate and revoke them on each integration."
      />
      {error ? <ErrorNotice error={error} /> : null}
      {!data ? (
        <LoadingState />
      ) : (
        <>
          <CredentialTable creds={data.creds} showIntegration />
          <p className="field-hint">
            Manage keys on an integration's page:{" "}
            {data.integs.map((i, n) => (
              <span key={i.id}>
                {n ? ", " : ""}
                <Link href={`/hosting/integrations/${i.id}`}>{i.name}</Link>
              </span>
            ))}
            .
          </p>
        </>
      )}
    </section>
  );
}

export function HostingWebhooksPage() {
  const { manage } = useHostingGrants();
  const { data, error, setError, reload } = useLoad(
    async () => {
      const integs = await hostingApi.integrations();
      const hooks = await Promise.all(integs.items.map(async (i) => (await hostingApi.webhooks(i.id)).items.map((h) => ({ ...h, integration: i.name }))));
      const deliveries = await hostingApi.deliveries();
      return { integs: integs.items, hooks: hooks.flat(), deliveries: deliveries.items };
    },
    [],
    15000,
  );
  const name = (id: string) => data?.integs.find((i) => i.id === id)?.name ?? id;
  return (
    <section className="page page-wide" aria-labelledby="hosting-hooks-heading">
      <PageHeader
        id="hosting-hooks-heading"
        title="Webhooks"
        icon="events"
        kicker="Signed event deliveries to hosting platforms. Failed deliveries are retried with backoff for up to 15 attempts."
      />
      {error ? <ErrorNotice error={error} /> : null}
      {!data ? (
        <LoadingState />
      ) : (
        <>
          <Section title="Endpoints">
            {data.hooks.length === 0 ? (
              <p className="meta">No webhooks. Add them on an integration's page.</p>
            ) : (
              <ul className="hosting-list">
                {data.hooks.map((h) => (
                  <li key={h.id}>
                    <Link href={`/hosting/integrations/${h.integration_id}`}>{h.integration}</Link>: <code>{h.url}</code> ·{" "}
                    {h.active ? "active" : "paused"} · {h.events.length ? h.events.join(", ") : "every event"}
                  </li>
                ))}
              </ul>
            )}
          </Section>
          <Section title="Recent deliveries">
            <DeliveryTable
              deliveries={data.deliveries}
              name={name}
              onRetry={
                manage
                  ? (d) =>
                      void hostingApi
                        .retryDelivery(d.id)
                        .then(() => reload())
                        .catch((err) => setError(errText(err, "Could not retry")))
                  : undefined
              }
            />
          </Section>
        </>
      )}
    </section>
  );
}

function DeliveryTable({ deliveries, name, onRetry }: { deliveries: Delivery[]; name: (id: string) => string; onRetry?: (d: Delivery) => void }) {
  if (deliveries.length === 0) return <p className="meta">No deliveries yet.</p>;
  return (
    <div className="table-wrap">
      <table aria-label="Webhook deliveries">
        <thead>
          <tr>
            <th>Created</th>
            <th>Integration</th>
            <th>Event</th>
            <th>Status</th>
            <th>Attempts</th>
            <th>Last result</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {deliveries.map((d) => (
            <tr key={d.id}>
              <td className="cell-mono">{new Date(d.created_at).toLocaleString()}</td>
              <td>{name(d.integration_id)}</td>
              <td>
                <code>{d.event}</code>
                <div className="cell-sub cell-mono">{d.event_id}</div>
              </td>
              <td>
                <StatusBadge status={d.status === "delivered" ? "ok" : d.status === "failed" ? "failed" : "pending"} label={d.status} />
              </td>
              <td>{d.attempts}</td>
              <td className="hosting-detail">
                {d.last_status ? `HTTP ${d.last_status}` : ""} {d.last_error}
                {d.status === "pending" && d.attempts > 0 ? ` · next try ${new Date(d.next_attempt_at).toLocaleTimeString()}` : ""}
              </td>
              <td>
                {onRetry && d.status !== "delivered" ? (
                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => onRetry(d)}>
                    Retry now
                  </button>
                ) : null}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function HostingDocsPage() {
  const integs = useLoad(() => hostingApi.integrations(), []);
  const initial = typeof window !== "undefined" ? new URLSearchParams(window.location.search).get("integration") ?? "" : "";
  const [sel, setSel] = useState(initial);
  useEffect(() => {
    if (!sel && integs.data?.items.length) setSel(integs.data.items[0].id);
  }, [integs.data, sel]);
  const docs = useLoad(() => (sel ? hostingApi.docs(sel) : Promise.resolve(null)), [sel]);
  const downloadSpec = () => {
    if (!docs.data) return;
    const blob = new Blob([JSON.stringify(docs.data.openapi, null, 2)], { type: "application/json" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = "openapi.json";
    a.click();
    URL.revokeObjectURL(a.href);
  };
  return (
    <section className="page page-wide" aria-labelledby="hosting-docs-heading">
      <PageHeader
        id="hosting-docs-heading"
        title="Integration Documentation"
        icon="files"
        kicker="Documentation for one integration: authentication, endpoints, errors, webhooks and limits. Exports never contain keys or secrets."
      />
      {integs.error ? <ErrorNotice error={integs.error} /> : null}
      {integs.data && integs.data.items.length === 0 ? (
        <EmptyState title="No integrations">Create an integration to get its documentation.</EmptyState>
      ) : (
        <>
          <div className="toolbar">
            <SelectField id="docs-integ" label="Integration" value={sel} onChange={(e) => setSel(e.target.value)}>
              {(integs.data?.items ?? []).map((i) => (
                <option key={i.id} value={i.id}>
                  {i.name}
                </option>
              ))}
            </SelectField>
            {sel ? (
              <span className="btn-row">
                <a className="btn btn-primary" href={hostingApi.docsExportURL(sel)} download>
                  Download package (.zip)
                </a>
                <button type="button" className="btn btn-secondary" onClick={downloadSpec} disabled={!docs.data}>
                  Download OpenAPI
                </button>
              </span>
            ) : null}
          </div>
          {docs.error ? <ErrorNotice error={docs.error} /> : null}
          {docs.data ? <pre className="code-block hosting-doc">{docs.data.markdown}</pre> : sel ? <LoadingState /> : null}
        </>
      )}
    </section>
  );
}
