import { useState } from "react";
import { ErrorNotice } from "../components/ErrorNotice";
import { EmptyState, LoadingState } from "../components/EmptyState";
import { Field } from "../components/Field";
import { Link } from "../components/Link";
import { PageHeader } from "../components/PageHeader";
import { SelectField } from "../components/form/SelectField";
import { confirmAction } from "../confirm";
import { formatBytes } from "../format";
import { navigate } from "../router";
import { Dialog } from "../ui/Dialog";
import {
  DEFAULT_STORAGE,
  cpuValue,
  errText,
  fmtCPU,
  fmtMB,
  fmtRes,
  gbToMB,
  hostingApi,
  mbToGB,
  type ManagedServer,
  type NodeUsage,
  type Pool,
  type PoolNode,
  type PoolSpec,
} from "./api";
import { EventList, Meter, ResMeters, Section, ServerStatus, num, useHostingGrants, useLoad } from "./common";
import { TaskTable } from "./OverviewPages";

const CPU_CLASS_LABEL: Record<string, string> = {
  shared: "Shared: a ceiling; neighbours can slow it",
  priority: "Priority: gets its CPU even when the node is busy",
  dedicated: "Dedicated: its own cores",
};

type NodeForm = {
  node_id: string;
  use: boolean;
  vcpu: string;
  memory_gb: string;
  /** GB per storage source id. */
  storage: Record<string, string>;
  status: PoolNode["status"];
};

type PoolForm = {
  name: string;
  description: string;
  nodes: NodeForm[];
  max_servers: string;
  backups_per_server: string;
  tcp_from: string;
  tcp_to: string;
  udp_from: string;
  udp_to: string;
  public_address: string;
  min_vcpu: string;
  max_vcpu: string;
  min_memory_gb: string;
  max_memory_gb: string;
  min_storage_gb: string;
  max_storage_gb: string;
  reserve_vcpu: string;
  reserve_memory_gb: string;
  reserve_storage_gb: string;
  placement: PoolSpec["placement"];
  preferred_nodes: string[];
  maintenance: boolean;
};

const s = (v: number | undefined) => (v ? String(v) : "");

function nodeStorage(n: PoolNode): Record<string, string> {
  const out: Record<string, string> = {};
  const list = n.storage?.length ? n.storage : n.storage_gb ? [{ source: DEFAULT_STORAGE, storage_gb: n.storage_gb }] : [];
  for (const st of list) out[st.source || DEFAULT_STORAGE] = s(st.storage_gb);
  return out;
}

function poolForm(p?: Pool): PoolForm {
  const sp = p?.spec;
  return {
    name: p?.name ?? "",
    description: sp?.description ?? "",
    nodes: (sp?.nodes ?? []).map((n) => ({
      node_id: n.node_id,
      use: true,
      vcpu: s(n.vcpu),
      memory_gb: mbToGB(n.memory_mb),
      storage: nodeStorage(n),
      status: n.status || "active",
    })),
    max_servers: s(sp?.max_servers),
    backups_per_server: s(sp?.backups_per_server),
    tcp_from: s(sp?.tcp_ports.from),
    tcp_to: s(sp?.tcp_ports.to),
    udp_from: s(sp?.udp_ports.from),
    udp_to: s(sp?.udp_ports.to),
    public_address: sp?.public_address ?? "",
    min_vcpu: s(sp?.min_vcpu),
    max_vcpu: s(sp?.max_vcpu),
    min_memory_gb: mbToGB(sp?.min_memory_mb),
    max_memory_gb: mbToGB(sp?.max_memory_mb),
    min_storage_gb: s(sp?.min_storage_gb),
    max_storage_gb: s(sp?.max_storage_gb),
    reserve_vcpu: s(sp?.reserve_vcpu),
    reserve_memory_gb: mbToGB(sp?.reserve_memory_mb),
    reserve_storage_gb: s(sp?.reserve_storage_gb),
    placement: sp?.placement ?? "balanced",
    preferred_nodes: sp?.preferred_nodes ?? [],
    maintenance: sp?.maintenance ?? false,
  };
}

function poolBody(f: PoolForm): Partial<PoolSpec> & { name: string } {
  return {
    name: f.name.trim(),
    description: f.description,
    nodes: f.nodes
      .filter((n) => n.use)
      .map((n) => {
        const storage = Object.entries(n.storage)
          .map(([source, gb]) => ({ source, storage_gb: num(gb) }))
          .filter((st) => st.storage_gb > 0);
        return {
          node_id: n.node_id,
          vcpu: cpuValue(n.vcpu),
          memory_mb: gbToMB(n.memory_gb),
          storage_gb: storage.reduce((sum, st) => sum + st.storage_gb, 0),
          storage,
          status: n.status,
        };
      }),
    max_servers: num(f.max_servers),
    backups_per_server: num(f.backups_per_server),
    tcp_ports: { from: num(f.tcp_from), to: num(f.tcp_to) },
    udp_ports: { from: num(f.udp_from), to: num(f.udp_to) },
    public_address: f.public_address.trim(),
    min_vcpu: cpuValue(f.min_vcpu),
    max_vcpu: cpuValue(f.max_vcpu),
    min_memory_mb: gbToMB(f.min_memory_gb),
    max_memory_mb: gbToMB(f.max_memory_gb),
    min_storage_gb: num(f.min_storage_gb),
    max_storage_gb: num(f.max_storage_gb),
    reserve_vcpu: cpuValue(f.reserve_vcpu),
    reserve_memory_mb: gbToMB(f.reserve_memory_gb),
    reserve_storage_gb: num(f.reserve_storage_gb),
    placement: f.placement,
    preferred_nodes: f.placement === "preferred" ? f.preferred_nodes.filter((id) => f.nodes.some((n) => n.use && n.node_id === id)) : [],
    maintenance: f.maintenance,
  };
}

/** What this pool can still take on a node: what is unallocated plus what the pool holds there now. */
function freeFor(nu: NodeUsage, current: PoolNode | undefined) {
  const gb = (id: string) => {
    const su = nu.storage.find((x) => x.source.id === id);
    const mine = current ? (current.storage?.find((st) => (st.source || DEFAULT_STORAGE) === id)?.storage_gb ?? (id === DEFAULT_STORAGE && !current.storage?.length ? current.storage_gb : 0)) : 0;
    return (su?.unallocated_gb ?? 0) + mine;
  };
  return {
    vcpu: nu.unallocated.vcpu + (current?.vcpu ?? 0),
    memory_mb: nu.unallocated.memory_mb + (current?.memory_mb ?? 0),
    gb,
  };
}

function PoolEditor({ initial, nodes, existing, submitLabel, onSubmit, onCancel }: { initial: PoolForm; nodes: NodeUsage[]; existing?: Pool; submitLabel: string; onSubmit: (f: PoolForm) => Promise<void>; onCancel: () => void }) {
  // Every node is listed; nodes the pool does not use yet start unticked.
  const [f, setF] = useState<PoolForm>(() => ({
    ...initial,
    nodes: [
      ...initial.nodes,
      ...nodes
        .filter((n) => !initial.nodes.some((x) => x.node_id === n.node.id))
        .map((n) => ({ node_id: n.node.id, use: false, vcpu: "", memory_gb: "", storage: {}, status: "active" as const })),
    ],
  }));
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const set = (k: keyof PoolForm) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }));
  const setNode = (i: number, patch: Partial<NodeForm>) => setF((x) => ({ ...x, nodes: x.nodes.map((n, j) => (j === i ? { ...n, ...patch } : n)) }));
  return (
    <form
      className="form"
      onSubmit={(e) => {
        e.preventDefault();
        setBusy(true);
        setError(null);
        void onSubmit(f)
          .catch((err) => setError(errText(err, "The pool could not be saved")))
          .finally(() => setBusy(false));
      }}
    >
      {error ? <ErrorNotice error={error} /> : null}
      <Field id="pool-name" label="Name" value={f.name} onChange={set("name")} required maxLength={80} />

      <h3>Nodes</h3>
      <p className="field-hint">
        Tick a node and enter how much of it the pool may use. vCPU can be a fraction (0.5 is half of one core). Free memory is what the node is not
        using right now, after the host reserve and other pools.
      </p>
      {f.nodes.map((n, i) => {
        const nu = nodes.find((x) => x.node.id === n.node_id);
        const capable = Boolean(nu?.node.game_capable);
        const free = nu ? freeFor(nu, existing?.spec.nodes.find((x) => x.node_id === n.node_id)) : null;
        const sources = nu?.node.storage ?? [];
        return (
          <fieldset key={n.node_id} className={`hosting-node-alloc${n.use ? " is-on" : ""}`} disabled={!capable && !n.use}>
            <legend>
              <label className="check-row">
                <input
                  type="checkbox"
                  checked={n.use}
                  disabled={!capable && !n.use}
                  onChange={(e) => setNode(i, { use: e.target.checked })}
                  aria-label={`Use ${nu?.node.name ?? n.node_id}`}
                />{" "}
                {nu?.node.name ?? n.node_id}
              </label>
            </legend>
            {!capable ? (
              <p className="field-hint">Cannot run managed game servers: {nu?.node.reason ?? "the node is not reporting"}.</p>
            ) : free ? (
              <p className="field-hint">
                Free for this pool: {fmtCPU(Math.max(free.vcpu, 0))} vCPU, {fmtMB(Math.max(free.memory_mb, 0))} RAM.
                {nu && nu.node.workload_limits.memory_mb > 0
                  ? ` Other workloads are using ${fmtMB(nu.node.external.memory_mb)} now (allowed up to ${fmtMB(nu.node.workload_limits.memory_mb)}).`
                  : ""}
              </p>
            ) : null}
            {n.use ? (
              <>
                <div className="form-grid">
                  <Field id={`pn-cpu-${i}`} label="vCPU" type="number" min={0} step={0.1} value={n.vcpu} onChange={(e) => setNode(i, { vcpu: e.target.value })} />
                  <Field id={`pn-mem-${i}`} label="Memory" type="number" min={0} step={0.5} suffix="GB" value={n.memory_gb} onChange={(e) => setNode(i, { memory_gb: e.target.value })} />
                </div>
                <div className="form-grid">
                  {sources.map((st) => (
                    <Field
                      key={st.id}
                      id={`pn-st-${i}-${st.id}`}
                      label={`Storage: ${st.kind === "game_data" ? "local disk" : st.name}`}
                      type="number"
                      min={0}
                      suffix="GB"
                      disabled={!st.usable}
                      value={n.storage[st.id] ?? ""}
                      onChange={(e) => setNode(i, { storage: { ...n.storage, [st.id]: e.target.value } })}
                      hint={st.usable ? `${free ? Math.max(free.gb(st.id), 0) : 0} GB free${st.kind === "zfs" ? " (ZFS pool)" : ""}` : st.reason}
                    />
                  ))}
                </div>
              </>
            ) : null}
          </fieldset>
        );
      })}

      <details className="hosting-more">
        <summary>More options</summary>
        <Field id="pool-desc" label="Description" value={f.description} onChange={set("description")} />
        <div className="form-grid">
          <Field id="pool-maxs" label="Max servers" type="number" min={0} value={f.max_servers} onChange={set("max_servers")} hint="Empty is no limit." />
          <Field id="pool-bk" label="Backups per server" type="number" min={0} max={100} value={f.backups_per_server} onChange={set("backups_per_server")} hint="Empty allows none." />
        </div>
        <h3>Per-server limits</h3>
        <div className="form-grid">
          <Field id="pool-mincpu" label="Min vCPU" type="number" min={0} step={0.1} value={f.min_vcpu} onChange={set("min_vcpu")} />
          <Field id="pool-maxcpu" label="Max vCPU" type="number" min={0} step={0.1} value={f.max_vcpu} onChange={set("max_vcpu")} />
          <Field id="pool-minmem" label="Min memory" type="number" min={0} step={0.5} suffix="GB" value={f.min_memory_gb} onChange={set("min_memory_gb")} />
          <Field id="pool-maxmem" label="Max memory" type="number" min={0} step={0.5} suffix="GB" value={f.max_memory_gb} onChange={set("max_memory_gb")} />
          <Field id="pool-mindisk" label="Min storage" type="number" min={0} suffix="GB" value={f.min_storage_gb} onChange={set("min_storage_gb")} />
          <Field id="pool-maxdisk" label="Max storage" type="number" min={0} suffix="GB" value={f.max_storage_gb} onChange={set("max_storage_gb")} />
        </div>
        <h3>Pool reserve</h3>
        <p className="field-hint">Held back from the pool so it is never sold completely full.</p>
        <div className="form-grid">
          <Field id="pool-rcpu" label="vCPU" type="number" min={0} step={0.1} value={f.reserve_vcpu} onChange={set("reserve_vcpu")} />
          <Field id="pool-rmem" label="Memory" type="number" min={0} step={0.5} suffix="GB" value={f.reserve_memory_gb} onChange={set("reserve_memory_gb")} />
          <Field id="pool-rdisk" label="Storage" type="number" min={0} suffix="GB" value={f.reserve_storage_gb} onChange={set("reserve_storage_gb")} />
        </div>
        <h3>Network</h3>
        <Field id="pool-addr" label="Public address" value={f.public_address} onChange={set("public_address")} hint="Empty uses the address in Hosting settings." />
        <div className="form-grid">
          <Field id="pool-tcpf" label="TCP ports from" type="number" min={1024} max={65535} value={f.tcp_from} onChange={set("tcp_from")} />
          <Field id="pool-tcpt" label="TCP ports to" type="number" min={1024} max={65535} value={f.tcp_to} onChange={set("tcp_to")} />
          <Field id="pool-udpf" label="UDP ports from" type="number" min={1024} max={65535} value={f.udp_from} onChange={set("udp_from")} />
          <Field id="pool-udpt" label="UDP ports to" type="number" min={1024} max={65535} value={f.udp_to} onChange={set("udp_to")} />
        </div>
        <p className="field-hint">Empty ranges use any free port. Ports are never reused while a server holds them and are kept across restarts.</p>
        <h3>Placement</h3>
        <SelectField id="pool-place" label="Strategy" value={f.placement} onChange={(e) => setF((x) => ({ ...x, placement: e.target.value as PoolSpec["placement"] }))}>
          <option value="balanced">Balanced: the node with the most room</option>
          <option value="pack">Pack: fill one node before the next</option>
          <option value="preferred">Preferred: the chosen nodes first</option>
        </SelectField>
        {f.placement === "preferred"
          ? f.nodes
              .filter((n) => n.use)
              .map((n) => (
                <label key={n.node_id} className="check-row">
                  <input
                    type="checkbox"
                    checked={f.preferred_nodes.includes(n.node_id)}
                    onChange={(e) => setF((x) => ({ ...x, preferred_nodes: e.target.checked ? [...x.preferred_nodes, n.node_id] : x.preferred_nodes.filter((p) => p !== n.node_id) }))}
                  />{" "}
                  {nodes.find((x) => x.node.id === n.node_id)?.node.name ?? n.node_id}
                </label>
              ))
          : null}
        <p className="field-hint">A server's disk goes on the first storage in the order above with room, unless the provider asks for one.</p>
        {f.nodes
          .filter((n) => n.use)
          .map((n) => {
            const i = f.nodes.indexOf(n);
            return (
              <SelectField key={n.node_id} id={`pn-status-${i}`} label={`Status of ${nodes.find((x) => x.node.id === n.node_id)?.node.name ?? n.node_id}`} value={n.status} onChange={(e) => setNode(i, { status: e.target.value as PoolNode["status"] })}>
                <option value="active">Active</option>
                <option value="draining">Draining: no new servers</option>
                <option value="maintenance">Maintenance: no new servers</option>
              </SelectField>
            );
          })}
        <label className="check-row">
          <input type="checkbox" checked={f.maintenance} onChange={(e) => setF((x) => ({ ...x, maintenance: e.target.checked }))} /> Maintenance: take no new servers (existing
          servers keep running)
        </label>
      </details>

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

export function HostingPoolsPage() {
  const { manage } = useHostingGrants();
  const { data, error, reload } = useLoad(() => Promise.all([hostingApi.pools(), hostingApi.nodes()]), [], 20000);
  const [open, setOpen] = useState(false);
  if (error) return <ErrorNotice error={error} />;
  if (!data) return <LoadingState />;
  const [pools, nodes] = data;
  return (
    <section className="page page-wide" aria-labelledby="hosting-pools-heading">
      <PageHeader
        id="hosting-pools-heading"
        title="Resource Pools"
        icon="storage"
        kicker="Pools hold capacity on nodes for integrations to sell. A pool's capacity is reserved for it and never counted twice."
        actions={
          manage ? (
            <button type="button" className="btn btn-primary" onClick={() => setOpen(true)}>
              New pool
            </button>
          ) : null
        }
      />
      {pools.items.length === 0 ? (
        <EmptyState title="No pools">Create a pool to give integrations capacity to provision from.</EmptyState>
      ) : (
        <div className="hosting-pool-grid">
          {pools.items.map((p) => (
            <article key={p.id} className="hosting-pool-card is-clickable" onClick={() => navigate(`/hosting/pools/${p.id}`)}>
              <h3>
                <Link href={`/hosting/pools/${p.id}`}>{p.name}</Link>
                {p.spec.maintenance ? <span className="meta"> · maintenance</span> : null}
              </h3>
              <p className="meta">
                {p.usage.servers} server(s){p.spec.max_servers ? ` of ${p.spec.max_servers}` : ""} · {p.spec.placement}
              </p>
              <ResMeters used={p.usage.committed} total={p.usage.allocatable} pending={p.usage.pending} />
              <p className="field-hint">Remaining {fmtRes(p.usage.remaining)}</p>
            </article>
          ))}
        </div>
      )}
      <Dialog open={open} wide title="New resource pool" onClose={() => setOpen(false)}>
        <PoolEditor
          initial={poolForm()}
          nodes={nodes.items}
          submitLabel="Create pool"
          onCancel={() => setOpen(false)}
          onSubmit={async (f) => {
            const p = await hostingApi.createPool(poolBody(f));
            setOpen(false);
            await reload();
            navigate(`/hosting/pools/${p.id}`);
          }}
        />
      </Dialog>
    </section>
  );
}

export function HostingPoolPage({ id }: { id: string }) {
  const { manage } = useHostingGrants();
  const { data, error, setError, reload } = useLoad(() => Promise.all([hostingApi.pool(id), hostingApi.nodes(), hostingApi.servers({ pool_id: id })]), [id], 20000);
  const [edit, setEdit] = useState(false);
  if (!data) return error ? <ErrorNotice error={error} /> : <LoadingState />;
  const [pool, nodes, servers] = data;
  const u = pool.usage;
  return (
    <section className="page page-wide" aria-labelledby="hosting-pool-heading">
      <PageHeader
        id="hosting-pool-heading"
        title={pool.name}
        icon="storage"
        kicker={
          <>
            <Link href="/hosting/pools">Resource Pools</Link>
            {pool.spec.maintenance ? " · in maintenance" : ""}
          </>
        }
        actions={
          manage ? (
            <span className="btn-row">
              <button type="button" className="btn btn-secondary" onClick={() => setEdit(true)}>
                Edit
              </button>
              {u.servers === 0 ? (
                <button
                  type="button"
                  className="btn btn-ghost btn-danger-text"
                  onClick={() => {
                    if (!confirmAction(`Delete pool ${pool.name}? Only a pool with no servers that no integration uses can be deleted.`)) return;
                    void hostingApi
                      .deletePool(id)
                      .then(() => navigate("/hosting/pools"))
                      .catch((err) => setError(errText(err, "Could not delete")));
                  }}
                >
                  Delete
                </button>
              ) : null}
            </span>
          ) : null
        }
      />
      {error ? <ErrorNotice error={error} /> : null}
      <Section title="Capacity">
        <ResMeters used={u.committed} total={u.allocatable} pending={u.pending} />
        <dl className="definition-list">
          <dt>Allocated on nodes</dt>
          <dd>{fmtRes(u.allocated)}</dd>
          <dt>Pool reserve</dt>
          <dd>{fmtRes(u.reserve)}</dd>
          <dt>Allocatable</dt>
          <dd>{fmtRes(u.allocatable)}</dd>
          <dt>Committed</dt>
          <dd>
            {fmtRes(u.committed)} across {u.servers} server(s)
          </dd>
          <dt>Being provisioned</dt>
          <dd>{fmtRes(u.pending)}</dd>
          <dt>Remaining</dt>
          <dd>{fmtRes(u.remaining)}</dd>
        </dl>
        <p className="field-hint">Committed counts every server's full allocation, whether it is running, stopped or suspended.</p>
      </Section>
      <Section title="Nodes">
        <div className="table-wrap">
          <table aria-label="Pool nodes">
            <thead>
              <tr>
                <th>Node</th>
                <th>Status</th>
                <th>Allocated</th>
                <th>Committed</th>
                <th>Storage</th>
                <th>Servers</th>
                <th>Takes servers</th>
              </tr>
            </thead>
            <tbody>
              {pool.nodes.map((n) => (
                <tr key={n.node_id}>
                  <td>{n.name}</td>
                  <td>{n.status}</td>
                  <td>{fmtRes(n.allocated)}</td>
                  <td>
                    <Meter label="Memory" used={n.committed.memory_mb} total={n.allocated.memory_mb} unit="mb" />
                  </td>
                  <td>
                    {(n.storage ?? []).map((st) => (
                      <div key={st.source}>
                        {st.kind === "game_data" ? "Local disk" : st.name}: {st.committed_gb} of {st.allocated_gb} GB
                      </div>
                    ))}
                  </td>
                  <td>{n.servers}</td>
                  <td>{n.eligible && n.status === "active" ? "Yes" : <span className="meta">No{n.reason ? `: ${n.reason}` : n.status !== "active" ? `: ${n.status}` : ""}</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="field-hint">
          Removing a node or lowering an allocation below what servers hold is refused, so no server is ever stranded. Draining stops new
          servers on a node; moving existing servers to another node is not supported.
        </p>
      </Section>
      <Section title="Settings">
        <dl className="definition-list">
          <dt>Ports</dt>
          <dd>
            TCP {pool.spec.tcp_ports.from ? `${pool.spec.tcp_ports.from}-${pool.spec.tcp_ports.to}` : "any free port"}, UDP{" "}
            {pool.spec.udp_ports.from ? `${pool.spec.udp_ports.from}-${pool.spec.udp_ports.to}` : "any free port"}
          </dd>
          <dt>Public address</dt>
          <dd>{pool.spec.public_address || "From Hosting settings"}</dd>
          <dt>Per server</dt>
          <dd>
            {fmtCPU(pool.spec.min_vcpu || 0.1)}-{pool.spec.max_vcpu ? fmtCPU(pool.spec.max_vcpu) : "any"} vCPU, {fmtMB(pool.spec.min_memory_mb || 128)}-{pool.spec.max_memory_mb ? fmtMB(pool.spec.max_memory_mb) : "any"},{" "}
            {pool.spec.min_storage_gb || 1}-{pool.spec.max_storage_gb || "any"} GB
          </dd>
          <dt>Backups</dt>
          <dd>{pool.spec.backups_per_server || "None"} per server</dd>
          <dt>Placement</dt>
          <dd>{pool.spec.placement}</dd>
        </dl>
      </Section>
      <Section title="Servers">
        <ServerTable servers={servers.items} />
      </Section>
      <Dialog open={edit} wide title={`Edit ${pool.name}`} onClose={() => setEdit(false)}>
        <PoolEditor
          initial={poolForm(pool)}
          nodes={nodes.items}
          existing={pool}
          submitLabel="Save"
          onCancel={() => setEdit(false)}
          onSubmit={async (f) => {
            await hostingApi.updatePool(id, poolBody(f));
            setEdit(false);
            await reload();
          }}
        />
      </Dialog>
    </section>
  );
}

function ServerTable({ servers }: { servers: ManagedServer[] }) {
  if (servers.length === 0) return <p className="meta">No managed servers.</p>;
  return (
    <div className="table-wrap">
      <table aria-label="Managed servers">
        <thead>
          <tr>
            <th>Server</th>
            <th>External ID</th>
            <th>Integration</th>
            <th>Status</th>
            <th>Resources</th>
            <th>Connection</th>
          </tr>
        </thead>
        <tbody>
          {servers.map((v) => (
            <tr key={v.id} className="is-clickable" onClick={() => navigate(`/hosting/servers/${v.id}`)}>
              <td>
                <Link href={`/hosting/servers/${v.id}`}>{v.name || v.id}</Link>
                <div className="cell-sub">{v.template_id}</div>
              </td>
              <td className="cell-mono">{v.external_service_id}</td>
              <td>{v.integration_name || v.integration_id}</td>
              <td>
                <ServerStatus status={v.status} />
                {v.restart_pending ? <div className="cell-sub">Restart to apply a resize</div> : null}
              </td>
              <td>
                {fmtRes(v.resources)}
                {v.cpu_class && v.cpu_class !== "shared" ? <div className="cell-sub">{CPU_CLASS_LABEL[v.cpu_class]}</div> : null}
              </td>
              <td className="cell-mono">
                {v.connection?.address && v.connection.ports[0] ? `${v.connection.address}:${v.connection.ports[0].port}` : v.connection?.ports.map((p) => `${p.port}/${p.protocol}`).join(", ")}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function HostingServersPage() {
  const [integ, setInteg] = useState("");
  const [pool, setPool] = useState("");
  const [released, setReleased] = useState(false);
  const filters = useLoad(() => Promise.all([hostingApi.integrations(), hostingApi.pools()]), []);
  const { data, error } = useLoad(() => hostingApi.servers({ integration_id: integ, pool_id: pool, released }), [integ, pool, released], 15000);
  const names = new Map((filters.data?.[0].items ?? []).map((i) => [i.id, i.name]));
  return (
    <section className="page page-wide" aria-labelledby="hosting-servers-heading">
      <PageHeader
        id="hosting-servers-heading"
        title="Managed Servers"
        icon="game"
        kicker="Servers created by integrations. They are ordinary game servers, but their resources, ports and removal belong to the integration."
      />
      <div className="toolbar">
        <SelectField id="srv-integ" label="Integration" value={integ} onChange={(e) => setInteg(e.target.value)}>
          <option value="">All</option>
          {(filters.data?.[0].items ?? []).map((i) => (
            <option key={i.id} value={i.id}>
              {i.name}
            </option>
          ))}
        </SelectField>
        <SelectField id="srv-pool" label="Pool" value={pool} onChange={(e) => setPool(e.target.value)}>
          <option value="">All</option>
          {(filters.data?.[1].items ?? []).map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </SelectField>
        <label className="check-row">
          <input type="checkbox" checked={released} onChange={(e) => setReleased(e.target.checked)} /> Include destroyed
        </label>
      </div>
      {error ? <ErrorNotice error={error} /> : null}
      {data ? <ServerTable servers={data.items.map((v) => ({ ...v, integration_name: names.get(v.integration_id) }))} /> : <LoadingState />}
    </section>
  );
}

export function HostingServerPage({ id }: { id: string }) {
  const { manage } = useHostingGrants();
  const { data, error, setError, reload } = useLoad(() => hostingApi.server(id), [id], 10000);
  const [resize, setResize] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  if (!data) return error ? <ErrorNotice error={error} /> : <LoadingState />;
  const v = data;
  const live = !v.released_at;
  const act = async (action: string) => {
    const warn: Record<string, string> = {
      stop: "Stop the server? Players are disconnected.",
      restart: "Restart the server? Players are disconnected.",
      suspend: "Suspend the server? It stops and the integration cannot start it until it is resumed. Its capacity, ports and data are kept.",
      reinstall: "Reinstall the server? Its game files are reinstalled from the template; a rollback backup is taken first.",
      destroy: `Destroy ${v.name || v.external_service_id}? Its data and backups are deleted and its capacity is released. This cannot be undone.`,
    };
    if (warn[action] && !confirmAction(warn[action])) return;
    try {
      const out = await hostingApi.serverAction(id, action);
      setNotice(`Queued ${action} (task ${out.task.id}).`);
      await reload();
    } catch (err) {
      setError(errText(err, `Could not ${action}`));
    }
  };
  const u = v.usage;
  return (
    <section className="page page-wide" aria-labelledby="hosting-server-heading">
      <PageHeader
        id="hosting-server-heading"
        title={v.name || v.external_service_id}
        icon="game"
        kicker={
          <>
            <Link href="/hosting/servers">Managed Servers</Link> · <ServerStatus status={v.status} />
          </>
        }
        actions={
          manage && live ? (
            <span className="btn-row">
              {v.status === "suspended" ? (
                <button type="button" className="btn btn-secondary" onClick={() => void act("resume")}>
                  Resume
                </button>
              ) : (
                <>
                  <button type="button" className="btn btn-secondary" onClick={() => void act("start")}>
                    Start
                  </button>
                  <button type="button" className="btn btn-secondary" onClick={() => void act("stop")}>
                    Stop
                  </button>
                  <button type="button" className="btn btn-secondary" onClick={() => void act("restart")}>
                    Restart
                  </button>
                  <button type="button" className="btn btn-ghost" onClick={() => void act("suspend")}>
                    Suspend
                  </button>
                </>
              )}
              <button type="button" className="btn btn-secondary" onClick={() => setResize(true)}>
                Resize
              </button>
              <button type="button" className="btn btn-ghost" onClick={() => void act("reinstall")}>
                Reinstall
              </button>
              <button type="button" className="btn btn-ghost btn-danger-text" onClick={() => void act("destroy")}>
                Destroy
              </button>
            </span>
          ) : null
        }
      />
      {error ? <ErrorNotice error={error} /> : null}
      {notice ? <p className="banner">{notice}</p> : null}
      {v.restart_pending ? <p className="banner banner-warn">A resize is saved but needs a restart to apply in full. Nothing restarts on its own.</p> : null}
      {v.error ? <p className="banner banner-error">{v.error}</p> : null}
      <Section title="Details">
        <dl className="definition-list">
          <dt>External service ID</dt>
          <dd className="cell-mono">{v.external_service_id}</dd>
          <dt>Integration</dt>
          <dd>
            <Link href={`/hosting/integrations/${v.integration_id}`}>{v.integration_name || v.integration_id}</Link>
          </dd>
          <dt>Pool</dt>
          <dd>
            <Link href={`/hosting/pools/${v.pool_id}`}>{v.pool_name || v.pool_id}</Link>
          </dd>
          <dt>Template</dt>
          <dd>{v.template_id}</dd>
          <dt>Allocated</dt>
          <dd>{fmtRes(v.resources)}</dd>
          <dt>CPU</dt>
          <dd>
            {CPU_CLASS_LABEL[v.cpu_class ?? "shared"]}
            {v.cores?.length ? ` (CPUs ${v.cores.join(", ")})` : ""}
          </dd>
          <dt>Connection</dt>
          <dd className="cell-mono">
            {v.connection?.ports.length ? v.connection.ports.map((p) => `${v.connection?.address || "<host>"}:${p.port}/${p.protocol} (${p.name})`).join(", ") : "No ports yet"}
          </dd>
          <dt>Game server</dt>
          <dd>{v.game_server_id ? <Link href={`/game-servers/${v.game_server_id}`}>{v.game_status ?? "open"}</Link> : "Not created yet"}</dd>
          {v.released_at ? (
            <>
              <dt>Destroyed</dt>
              <dd>{new Date(v.released_at).toLocaleString()}</dd>
            </>
          ) : null}
        </dl>
      </Section>
      {live ? (
        <Section title="Measured usage">
          {u?.cpu ? <Meter label="CPU" used={Math.round(u.cpu.percent) / 100} total={u.cpu.limit_vcpu} unit="vcpu" /> : null}
          {u?.memory ? (
            <Meter label="Memory" used={Math.round(u.memory.used_bytes / 1048576)} total={Math.round((u.memory.limit_bytes || v.resources.memory_mb * 1048576) / 1048576)} unit="mb" />
          ) : null}
          {u?.disk ? (
            <p className="meta">
              Disk {formatBytes(u.disk.used_bytes)} used of {formatBytes(u.disk.limit_bytes)}
            </p>
          ) : null}
          {u?.note ? <p className="field-hint">{u.note}</p> : null}
          <p className="field-hint">Measured now. Usage never changes what the integration is entitled to.</p>
        </Section>
      ) : null}
      {Object.keys(v.configuration ?? {}).length ? (
        <Section title="Configuration">
          <dl className="definition-list">
            {Object.entries(v.configuration ?? {}).map(([k, val]) => (
              <span key={k}>
                <dt className="cell-mono">{k}</dt>
                <dd>{val}</dd>
              </span>
            ))}
          </dl>
        </Section>
      ) : null}
      <Section title="Backups">
        {(v.backups ?? []).length === 0 ? (
          <p className="meta">No backups.</p>
        ) : (
          <ul className="hosting-list">
            {(v.backups ?? []).map((b) => (
              <li key={b.id}>
                {b.name} · {formatBytes(b.bytes)} · {new Date(b.created_at).toLocaleString()}
                {b.rollback ? <span className="meta"> · rollback point, not counted in the allowance</span> : null}
              </li>
            ))}
          </ul>
        )}
      </Section>
      <Section title="Tasks">
        <TaskTable tasks={v.tasks ?? []} withIntegration={false} onChanged={() => void reload()} />
      </Section>
      <Section title="Activity">
        <EventList events={v.events ?? []} />
      </Section>
      <Dialog open={resize} title="Resize" onClose={() => setResize(false)}>
        <ResizeForm
          server={v}
          onCancel={() => setResize(false)}
          onDone={(msg) => {
            setResize(false);
            setNotice(msg);
            void reload();
          }}
        />
      </Dialog>
    </section>
  );
}

function ResizeForm({ server, onCancel, onDone }: { server: ManagedServer; onCancel: () => void; onDone: (msg: string) => void }) {
  const [cpu, setCpu] = useState(fmtCPU(server.resources.vcpu));
  const [mem, setMem] = useState(mbToGB(server.resources.memory_mb));
  const [disk, setDisk] = useState(String(server.resources.storage_gb));
  const [error, setError] = useState<string | null>(null);
  return (
    <form
      className="form"
      onSubmit={(e) => {
        e.preventDefault();
        void hostingApi
          .resizeServer(server.id, { vcpu: cpuValue(cpu), memory_mb: gbToMB(mem), storage_gb: num(disk) })
          .then((out) => onDone(`Resize queued (task ${out.task.id}).`))
          .catch((err) => setError(errText(err, "The resize was refused")));
      }}
    >
      {error ? <ErrorNotice error={error} /> : null}
      <p className="field-hint">
        Now {fmtRes(server.resources)}. CPU and memory change live where possible; memory is never lowered below what the server uses, and
        a disk only shrinks while the server is stopped. If something needs a restart the task says so; nothing restarts on its own.
      </p>
      <div className="form-grid">
        <Field id="rz-cpu" label="vCPU" type="number" min={0.1} step={0.1} value={cpu} onChange={(e) => setCpu(e.target.value)} />
        <Field id="rz-mem" label="Memory" type="number" min={0.125} step={0.5} suffix="GB" value={mem} onChange={(e) => setMem(e.target.value)} />
        <Field id="rz-disk" label="Storage" type="number" min={1} suffix="GB" value={disk} onChange={(e) => setDisk(e.target.value)} />
      </div>
      <div className="btn-row">
        <button type="button" className="btn btn-ghost" onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className="btn btn-primary">
          Resize
        </button>
      </div>
    </form>
  );
}

