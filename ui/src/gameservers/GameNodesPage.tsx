import { useCallback, useEffect, useState } from "react";
import { ApiError } from "../api/client";
import { EmptyState, LoadingState } from "../components/EmptyState";
import { ErrorNotice } from "../components/ErrorNotice";
import { Field } from "../components/Field";
import { Link } from "../components/Link";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import { hasGrant } from "../rbac";
import { useSession } from "../session";
import { listGameNodes, setupGameNode, updateGameNode, type GameNode } from "./api";

const gb = (mb: number) => (mb ? `${Math.round((mb / 1024) * 10) / 10} GB` : "0 GB");
const cpu = (v: number) => String(Math.round(v * 1000) / 1000);

function runtimeLabel(n: GameNode): { status: string; label: string } {
  if (!n.online) return { status: "stopped", label: "Offline" };
  if (n.runtime_error) return { status: "failed", label: "Unreachable" };
  if (n.runtime.installing) return { status: "pending", label: "Installing Docker" };
  if (n.runtime.ready) return { status: "running", label: "Ready" };
  if (n.runtime.error) return { status: "failed", label: "Setup failed" };
  return { status: "warning", label: "Not set up" };
}

function NodeCard({ node, admin, onChanged }: { node: GameNode; admin: boolean; onChanged: () => void }) {
  const [form, setForm] = useState({
    max_vcpu: node.settings.max_vcpu ? cpu(node.settings.max_vcpu) : "",
    max_memory_gb: node.settings.max_memory_mb ? String(Math.round((node.settings.max_memory_mb / 1024) * 1000) / 1000) : "",
    max_storage_gb: node.settings.max_storage_gb ? String(node.settings.max_storage_gb) : "",
    public_address: node.settings.public_address ?? "",
    dedicated_vcpu: node.settings.dedicated_vcpu ? String(node.settings.dedicated_vcpu) : "",
  });
  const [error, setError] = useState<string | null>(null);
  const [note, setNote] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const state = runtimeLabel(node);
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }));
  const n = (v: string) => {
    const x = Number(v.trim());
    return Number.isFinite(x) && x > 0 ? x : 0;
  };
  const save = async () => {
    setBusy(true);
    setError(null);
    setNote(null);
    try {
      await updateGameNode(node.id, {
        max_vcpu: Math.round(n(form.max_vcpu) * 10) / 10,
        max_memory_mb: Math.round(n(form.max_memory_gb) * 1024),
        max_storage_gb: Math.floor(n(form.max_storage_gb)),
        public_address: form.public_address.trim(),
        dedicated_vcpu: Math.floor(n(form.dedicated_vcpu)),
      });
      setNote("Saved.");
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not save");
    } finally {
      setBusy(false);
    }
  };
  const setup = async () => {
    setBusy(true);
    setError(null);
    try {
      const out = await setupGameNode(node.id);
      setNote(out.note);
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Setup could not start");
    } finally {
      setBusy(false);
    }
  };
  return (
    <article className="card gs-node-card" aria-label={`Node ${node.name}`}>
      <header className="gs-node-head">
        <h2>
          {node.name} <span className="meta">· {node.role === "control" ? "control node" : "secondary"}</span>
        </h2>
        <StatusBadge status={state.status} label={state.label} />
      </header>
      {error ? <ErrorNotice error={error} /> : null}
      {note ? <p className="banner banner-ok">{note}</p> : null}
      <dl className="definition-list">
        <dt>Hardware</dt>
        <dd>
          {node.hardware.vcpu ? `${cpu(node.hardware.vcpu)} threads, ${gb(node.hardware.memory_mb)} RAM` : "Not reported"}
          {node.architecture ? ` · ${node.architecture}` : ""}
        </dd>
        <dt>Game servers</dt>
        <dd>
          {node.servers} · {cpu(node.committed.vcpu)} vCPU, {gb(node.committed.memory_mb)} RAM, {node.committed.storage_gb} GB disk allocated
        </dd>
        <dt>Players connect to</dt>
        <dd>{node.address || (node.role === "control" ? "This server's address" : "Not known: set a public address below")}</dd>
        {!node.runtime.ready && (node.runtime.reason || node.runtime_error || node.runtime.error) ? (
          <>
            <dt>Why not ready</dt>
            <dd>{node.runtime_error || node.runtime.error || node.runtime.reason}</dd>
          </>
        ) : null}
      </dl>
      {node.self_heal_note ? <p className="field-hint">{node.self_heal_note}</p> : null}
      {node.role === "secondary" && node.online && !node.runtime.ready && !node.runtime.installing && !node.runtime_error ? (
        admin ? (
          <div className="btn-row">
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void setup()}>
              Set up game servers
            </button>
            <span className="field-hint">Installs Docker (Debian's docker.io package) on this node and starts it.</span>
          </div>
        ) : (
          <p className="field-hint">An administrator can set up game servers on this node.</p>
        )
      ) : null}
      {node.runtime.log && (node.runtime.installing || node.runtime.error) ? (
        <details>
          <summary>Setup log</summary>
          <pre className="gs-node-log">{node.runtime.log}</pre>
        </details>
      ) : null}
      <form
        className="form"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <fieldset disabled={!admin || busy}>
          <legend>Caps for game servers on this node</legend>
          <p className="field-hint">Empty is no cap beyond the node itself. Creates that would go past a cap are refused; hosting pools on the node fit inside them.</p>
          <div className="form-grid">
            <Field id={`gn-cpu-${node.id}`} label="vCPU" type="number" min={0} step={0.1} value={form.max_vcpu} onChange={set("max_vcpu")} />
            <Field id={`gn-mem-${node.id}`} label="Memory" type="number" min={0} step={0.5} suffix="GB" value={form.max_memory_gb} onChange={set("max_memory_gb")} />
            <Field id={`gn-disk-${node.id}`} label="Storage" type="number" min={0} suffix="GB" value={form.max_storage_gb} onChange={set("max_storage_gb")} />
          </div>
          <Field
            id={`gn-ded-${node.id}`}
            label="Dedicated vCPU"
            type="number"
            min={0}
            step={1}
            value={form.dedicated_vcpu}
            onChange={set("dedicated_vcpu")}
            hint={
              (node.dedicated_cpus?.length
                ? `CPUs ${node.dedicated_cpus.join(", ")} are dedicated; servers hold ${node.dedicated_held ?? 0}. `
                : "") +
              "Cores set aside for dedicated servers, rounded up to whole cores. Nothing else on the node (containers, VMs, services) can use them, so take only what you sell."
            }
          />
          <Field
            id={`gn-addr-${node.id}`}
            label="Public address"
            value={form.public_address}
            onChange={set("public_address")}
            hint="The host name or IP players use for servers on this node."
          />
          <div className="btn-row">
            <button type="submit" className="btn">
              Save
            </button>
          </div>
        </fieldset>
      </form>
    </article>
  );
}

export function GameNodesPage() {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const admin = hasGrant(user ?? { roles: [] }, "gameserver.admin");
  const [nodes, setNodes] = useState<GameNode[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const load = useCallback(async (fresh = false) => {
    try {
      const out = await listGameNodes(fresh);
      setNodes(out.items ?? []);
      setError(null);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not load nodes");
    }
  }, []);
  useEffect(() => {
    void load(true);
  }, [load]);
  // While Docker installs on a node, check again every few seconds.
  const installing = (nodes ?? []).some((n) => n.runtime.installing);
  useEffect(() => {
    if (!installing) return;
    const t = window.setInterval(() => void load(true), 5000);
    return () => window.clearInterval(t);
  }, [installing, load]);
  return (
    <section className="page gs-page" aria-labelledby="gs-nodes-title">
      <PageHeader
        id="gs-nodes-title"
        title="Game server nodes"
        kicker={
          <>
            <Link href="/game-servers">Game Servers</Link> · The control node manages every game server; secondary nodes run them and keep them running
            while the control node is offline.
          </>
        }
      />
      {error ? <ErrorNotice error={error} /> : null}
      {!nodes ? (
        <LoadingState label="Loading nodes" />
      ) : nodes.length === 0 ? (
        <EmptyState title="No nodes">Join a node to the cluster to run game servers on it.</EmptyState>
      ) : (
        <div className="gs-node-grid">
          {nodes.map((n) => (
            <NodeCard key={n.id} node={n} admin={admin} onChanged={() => void load(true)} />
          ))}
        </div>
      )}
    </section>
  );
}
