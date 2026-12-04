import { useCallback, useState } from "react";
import { getPlatformBackup, listApprovals, listAutomationFlows, listNetworks, listNodes, listPools, listTasks, listWorkloads } from "../api/client";
import type { NodeSummary, TaskItem } from "../api/phase2";
import type { StoragePool } from "../api/phase3";
import { flowsOffByUpdate } from "../automation/updateDisabled";
import { formatBytes, honestStatus } from "../format";
import { humanTaskMessage, taskIntentTitle } from "../humanize";
import { useFeatureOn } from "../nav/NavDisclosure";
import { useQuery } from "../query";
import { hasGrant } from "../rbac";
import { useSession } from "../session";
import { useControlPlane, useHostScope, useServiceScopes, workloadScope, type ScopeHealth, type Tone } from "./model";

export const toneOf = (status?: string): Tone => {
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

/**
 * useScopes reads every health scope the dashboard reports: host, control
 * plane, node, workloads, storage pools, disaster recovery and services.
 * The header bell and the dashboard share it (and its query keys).
 */
export function useScopes() {
  const nodesQ = useQuery("nodes", () => listNodes(), 15000);
  const poolsQ = useQuery("pools", () => listPools(), 15000);
  const networksQ = useQuery("networks", () => listNetworks(), 30000);
  const workloadsQ = useQuery("workloads", () => listWorkloads(), 10000);
  const tasksQ = useQuery("tasks", () => listTasks(), 5000);
  const recoveryQ = useQuery("platform-backup", () => getPlatformBackup().catch(() => null), 60000);
  const control = useControlPlane(30000);
  const host = useHostScope();
  const { services, loading: servicesLoading } = useServiceScopes();

  const node: NodeSummary | null = nodesQ.data?.[0] ?? null;
  const pools: StoragePool[] = poolsQ.data?.items ?? [];
  const nodesLoaded = !nodesQ.loading || nodesQ.data != null;
  const poolsLoaded = !poolsQ.loading || poolsQ.data != null;
  const workloadsLoaded = workloadsQ.data != null;
  const usableBytes = pools.reduce((sum, p) => sum + (p.usable_bytes ?? 0), 0);
  const poolWarn = pools.find((p) => p.status === "warning" || (p.warning_text?.length ?? 0) > 0);
  const poolWarnText = poolWarn?.warning_text?.[0] ?? "";
  const recovery = recoveryQ.data?.health;
  const recoveryProblem = recoveryQ.data?.snapshot?.error || recoveryQ.data?.envelope?.error;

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
  return { scopes, servicesLoading, node, nodesQ, nodesLoaded, pools, poolsQ, poolsLoaded, poolWarnText, networksQ, workloadsQ, workloadsLoaded, tasksQ };
}

export type AttentionItem = {
  key: string;
  tone: "warn" | "bad";
  text: string;
  href?: string;
  linkLabel?: string;
  /** A failed task the item reports, so it can be opened. */
  task?: TaskItem;
};

/**
 * useAttention lists what needs a person's attention: scope problems,
 * setup steps, approvals, flows turned off by an update, storage warnings
 * and failed tasks. Each can be dismissed on its own or all at once; a
 * dismissal is remembered per browser and lapses when the item changes.
 */
export function useAttention() {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const s = useScopes();
  const mutate = hasGrant(user, "compute.create");
  const seesApprovals = hasGrant(user, "approvals.view");
  const approvalsQ = useQuery("approvals-pending", () => (seesApprovals ? listApprovals("pending") : Promise.resolve(null)), 60000);
  const pendingApprovals = approvalsQ.data?.pending ?? 0;
  const automationOn = useFeatureOn("automation");
  const seesFlows = automationOn && hasGrant(user, "policy.read");
  const flowsQ = useQuery("automation-flows-dash", () => (seesFlows ? listAutomationFlows() : Promise.resolve(null)), 120000);
  const flowsOff = flowsOffByUpdate(flowsQ.data?.items ?? []).length;
  const [dismissed, setDismissed] = useState<Set<string>>(() => loadDismissed());

  const networks = s.networksQ.data?.items ?? [];
  const wlItems = s.workloadsQ.data?.items ?? [];
  const setupLoaded = s.poolsLoaded && (!s.networksQ.loading || s.networksQ.data != null) && (!s.workloadsQ.loading || s.workloadsLoaded);
  const usable = s.pools.some((p) => p.status === "available" || p.status === "warning");
  const netReady = networks.some((n) => n.status === "available" || n.status === "warning");
  const tasks = (s.tasksQ.data ?? []).slice(0, 6);

  const all: AttentionItem[] = [];
  for (const sc of s.scopes) {
    if (sc.issue && (sc.tone === "bad" || sc.tone === "warn")) {
      all.push({ key: `scope:${sc.id}:${sc.issue}`, tone: sc.tone, text: sc.issue, href: sc.href, linkLabel: `Open ${sc.label}` });
    }
  }
  if (pendingApprovals > 0) {
    all.push({
      key: `approvals:${pendingApprovals}`,
      tone: "warn",
      text: `${pendingApprovals === 1 ? "1 automation flow is" : `${pendingApprovals} automation flows are`} waiting for approval.`,
      href: "/iam/approvals",
      linkLabel: "Review",
    });
  }
  if (flowsOff > 0) {
    all.push({
      key: `flows-off:${flowsOff}`,
      tone: "warn",
      text: `${flowsOff === 1 ? "1 automation flow was" : `${flowsOff} automation flows were`} turned off by the last update and need a review.`,
      href: "/automation",
      linkLabel: "Review",
    });
  }
  if (setupLoaded && !usable) {
    all.push({ key: "setup:storage", tone: "warn", text: "No usable storage pool yet. Create a Directory pool on the Storage page.", href: "/storage", linkLabel: "Open" });
  }
  if (setupLoaded && !netReady) {
    all.push({ key: "setup:network", tone: "warn", text: "No guest network yet. Create an isolated network on the Network page.", href: "/network", linkLabel: "Open" });
  }
  if (setupLoaded && usable && netReady && wlItems.length === 0 && mutate) {
    all.push({ key: "setup:workload", tone: "warn", text: "Storage and network are ready. Create a VM or system container on the Workloads page.", href: "/workloads", linkLabel: "Open" });
  }
  if (s.poolWarnText && !warningExpired(s.poolWarnText)) {
    all.push({ key: `pool:${s.poolWarnText}`, tone: "warn", text: s.poolWarnText, href: "/storage", linkLabel: "Storage" });
  }
  for (const t of tasks.filter((t) => t.state === "failed")) {
    all.push({ key: `task:${t.id}`, tone: "bad", text: `${taskIntentTitle(t)} failed: ${humanTaskMessage(t.message) || "no reason was reported."}`, href: "/tasks", linkLabel: "Tasks", task: t });
  }
  const items = all.filter((i) => !dismissed.has(i.key));

  const dismiss = useCallback((keys: string[]) => {
    setDismissed((prev) => {
      const next = new Set(prev);
      keys.forEach((k) => next.add(k));
      saveDismissed(next);
      return next;
    });
  }, []);

  return { items, dismiss, dismissAll: () => dismiss(items.map((i) => i.key)) };
}

// Storage warnings show for a day after they first appear.
const warnSeenKey = "ndl.dashboard.warning-seen:";
const warnDismissedKey = "ndl.dashboard.warning-dismissed:";
const warnShowFor = 24 * 60 * 60 * 1000;

function warningExpired(text: string): boolean {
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

const dismissedKey = "ndl.dashboard.attention-dismissed";
const dismissedMax = 200;

function loadDismissed(): Set<string> {
  try {
    const raw = JSON.parse(localStorage.getItem(dismissedKey) || "[]");
    return new Set(Array.isArray(raw) ? raw.filter((v): v is string => typeof v === "string") : []);
  } catch {
    return new Set();
  }
}

function saveDismissed(keys: Set<string>) {
  try {
    localStorage.setItem(dismissedKey, JSON.stringify([...keys].slice(-dismissedMax)));
  } catch {
    // Storage is unavailable; dismissals last until reload.
  }
}
