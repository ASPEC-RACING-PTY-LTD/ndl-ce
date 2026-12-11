import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { StatusBadge } from "../components/StatusBadge";
import { usePoll } from "../query";
import { hasGrant } from "../rbac";
import { useSession } from "../session";
import { errText, fmtCPU, fmtMB, type HostingEvent, type Res, type Task } from "./api";

/** useLoad runs a read, keeps its result and error, and can poll. */
export function useLoad<T>(fn: () => Promise<T>, deps: unknown[], pollMs = 0) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const reload = useCallback(async () => {
    try {
      setData(await fnRef.current());
      setError(null);
    } catch (err) {
      setError(errText(err, "Could not load"));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);
  useEffect(() => {
    void reload();
  }, [reload]);
  usePoll(reload, pollMs, pollMs > 0);
  return { data, error, reload, setError };
}

export function useHostingGrants() {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  return {
    manage: hasGrant(user, "hosting.manage"),
    credentials: hasGrant(user, "hosting.credentials"),
  };
}

/** Meter shows used of total with the numbers, never a bare bar. */
export function Meter({ label, used, total, unit, pending }: { label: string; used: number; total: number; unit: "vcpu" | "mb" | "gb"; pending?: number }) {
  const fmt = (v: number) => (unit === "mb" ? fmtMB(v) : unit === "gb" ? `${v} GB` : `${fmtCPU(v)} vCPU`);
  const ratio = total > 0 ? Math.min(1, used / total) : 0;
  const tone = ratio >= 0.95 ? "is-danger" : ratio >= 0.8 ? "is-warn" : "";
  return (
    <div className="hosting-meter">
      <div className="hosting-meter-head">
        <span>{label}</span>
        <span className="meta">
          {fmt(used)} of {fmt(total)}
          {pending ? ` (${fmt(pending)} provisioning)` : ""}
        </span>
      </div>
      <div
        className="capacity-track"
        role="meter"
        aria-label={`${label}: ${fmt(used)} of ${fmt(total)}`}
        aria-valuemin={0}
        aria-valuemax={total}
        aria-valuenow={used}
      >
        <span className={"capacity-fill " + tone} style={{ width: `${Math.round(ratio * 100)}%` }} />
      </div>
    </div>
  );
}

export function ResMeters({ used, total, pending }: { used: Res; total: Res; pending?: Res }) {
  return (
    <div className="hosting-meters">
      <Meter label="vCPU" used={used.vcpu} total={total.vcpu} unit="vcpu" pending={pending?.vcpu} />
      <Meter label="Memory" used={used.memory_mb} total={total.memory_mb} unit="mb" pending={pending?.memory_mb} />
      <Meter label="Storage" used={used.storage_gb} total={total.storage_gb} unit="gb" pending={pending?.storage_gb} />
    </div>
  );
}

const SERVER_TONE: Record<string, string> = {
  running: "running",
  stopped: "stopped",
  suspended: "warning",
  provisioning: "pending",
  installing: "pending",
  failed: "failed",
  destroying: "pending",
  destroyed: "stopped",
};

export function ServerStatus({ status }: { status: string }) {
  return <StatusBadge status={SERVER_TONE[status] ?? status} label={status.charAt(0).toUpperCase() + status.slice(1)} />;
}

const TASK_TONE: Record<string, string> = {
  queued: "pending",
  awaiting_approval: "pending",
  running: "running",
  succeeded: "ok",
  failed: "failed",
  rejected: "failed",
  cancelled: "stopped",
};

export const TASK_LABEL: Record<string, string> = {
  queued: "Queued",
  awaiting_approval: "Awaiting approval",
  running: "Running",
  succeeded: "Succeeded",
  failed: "Failed",
  rejected: "Rejected",
  cancelled: "Cancelled",
};

export function TaskStatus({ task }: { task: Task }) {
  return <StatusBadge status={TASK_TONE[task.status] ?? task.status} label={TASK_LABEL[task.status] ?? task.status} />;
}

export function taskWaiting(task: Task): string | null {
  const r = task.result as { waiting?: string; message?: string } | undefined;
  return r?.waiting ? `Waiting for ${r.waiting}${r.message ? `: ${r.message}` : ""}` : null;
}

export function EventList({ events, empty = "No activity yet." }: { events: HostingEvent[]; empty?: string }) {
  if (events.length === 0) {
    return <p className="meta">{empty}</p>;
  }
  return (
    <div className="table-wrap">
      <table aria-label="Activity">
        <thead>
          <tr>
            <th>When</th>
            <th>Event</th>
            <th>By</th>
            <th>Detail</th>
          </tr>
        </thead>
        <tbody>
          {events.map((e) => (
            <tr key={e.id}>
              <td className="cell-mono">{new Date(e.created_at).toLocaleString()}</td>
              <td>
                <code>{e.kind}</code>
              </td>
              <td>{actorLabel(e.actor)}</td>
              <td className="hosting-detail">{e.detail}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function actorLabel(actor: string): string {
  if (!actor) return "–";
  if (actor.startsWith("integration:")) return "Integration";
  if (actor.startsWith("user:")) return "Administrator";
  if (actor.startsWith("system")) return "NDL-CE";
  return actor;
}

/** SecretReveal shows a key or secret once, with copy. */
export function SecretReveal({ label, value, notice, onDismiss }: { label: string; value: string; notice: string; onDismiss: () => void }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="banner banner-warn hosting-secret" role="status">
      <p>
        <strong>{label}</strong> {notice}
      </p>
      <p>
        <code className="cell-mono hosting-secret-value">{value}</code>
      </p>
      <p className="btn-row">
        <button type="button" className="btn btn-secondary btn-sm" onClick={() => void navigator.clipboard?.writeText(value).then(() => setCopied(true))}>
          {copied ? "Copied" : "Copy"}
        </button>
        <button type="button" className="btn btn-ghost btn-sm" onClick={onDismiss}>
          I have stored it
        </button>
      </p>
    </div>
  );
}

export function Section({ title, actions, children }: { title: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="card hosting-card">
      <div className="card-header hosting-card-head">
        <h2>{title}</h2>
        {actions ? <div className="btn-row">{actions}</div> : null}
      </div>
      <div className="card-body">{children}</div>
    </section>
  );
}

export function num(v: string): number {
  const n = Number(v);
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 0;
}
