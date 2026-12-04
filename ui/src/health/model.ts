import { getCodehold, getCfInventory, getDocker, getHealth, getHostDisk, getProxies, listUptimeMonitors, listWorkloads } from "../api/client";
import type { Workload } from "../api/phase5";
import { listGameServers } from "../gameservers/api";
import { useFeatureFlags } from "../nav/NavDisclosure";
import { useQuery } from "../query";
import { hasGrant } from "../rbac";
import { useSession } from "../session";

// One place decides what "healthy" means for each scope the interface
// reports on, so the header, the dashboard and the feature summaries never
// disagree. Scopes are kept apart: the host, the control plane, workloads
// and each optional service. A scope with an open problem is never shown
// as all clear, and a workload stopped on purpose is not a problem.

export type Tone = "ok" | "warn" | "bad" | "idle" | "unknown";

export type ScopeHealth = {
  id: string;
  label: string;
  href: string;
  tone: Tone;
  /** Short reading, e.g. "21/23 running". */
  value: string;
  /** What the reading means or what is wrong. */
  detail: string;
  /** Set when the scope needs someone to look at it. */
  issue?: string;
};

const nothing = () => Promise.resolve(null);

/** worst returns the most severe tone; unknown ranks below any real reading. */
export function worst(tones: Tone[]): Tone {
  const rank: Record<Tone, number> = { bad: 4, warn: 3, unknown: 2, ok: 1, idle: 0 };
  return tones.reduce<Tone>((w, t) => (rank[t] > rank[w] ? t : w), "idle");
}

export type WorkloadTally = {
  running: number;
  /** Stopped and meant to be stopped. */
  resting: number;
  /** Meant to run but not running, or reporting an error. */
  problems: Workload[];
  /** Starting, stopping or otherwise moving between states. */
  moving: number;
  total: number;
};

const MOVING = new Set(["starting", "stopping", "creating", "provisioning", "pending", "restarting", "migrating", "cloning", "importing"]);
const BROKEN = new Set(["error", "failed", "unavailable", "crashed", "dead", "unhealthy", "degraded"]);

/** tallyWorkloads splits workloads by whether their state is what was asked for. */
export function tallyWorkloads(items: Workload[]): WorkloadTally {
  const out: WorkloadTally = { running: 0, resting: 0, problems: [], moving: 0, total: items.length };
  for (const w of items) {
    const want = w.desired_power || "";
    const healthBad = BROKEN.has(w.health?.status ?? "");
    if (BROKEN.has(w.status) || healthBad) {
      out.problems.push(w);
    } else if (w.status === "running") {
      out.running++;
    } else if (MOVING.has(w.status)) {
      out.moving++;
    } else if (w.status === "stopped") {
      if (want === "running") {
        out.problems.push(w);
      } else {
        out.resting++;
      }
    } else {
      out.moving++;
    }
  }
  return out;
}

export function workloadScope(items: Workload[] | undefined, error: string | null): ScopeHealth {
  if (!items) {
    return { id: "workloads", label: "Workloads", href: "/workloads", tone: error ? "warn" : "unknown", value: error ? "Unavailable" : "Loading", detail: error ?? "Reading workloads" };
  }
  const t = tallyWorkloads(items);
  const parts = [`${t.resting} stopped`];
  if (t.moving) {
    parts.push(`${t.moving} changing`);
  }
  const problem = t.problems.length;
  return {
    id: "workloads",
    label: "Workloads",
    href: "/workloads",
    tone: problem ? "bad" : t.total === 0 ? "idle" : "ok",
    value: `${t.running}/${t.total} running`,
    detail: problem ? `${problem} not in the state asked for` : parts.join(" · "),
    issue: problem
      ? `${problem === 1 ? `${t.problems[0].name} is` : `${problem} workloads are`} not in the state asked for (${t.problems
          .slice(0, 3)
          .map((w) => `${w.name}: ${w.status}`)
          .join(", ")}${problem > 3 ? ", …" : ""}).`
      : undefined,
  };
}

/** useControlPlane polls the control plane's own health endpoint. */
export function useControlPlane(intervalMs = 15000): ScopeHealth {
  const q = useQuery("health", () => getHealth(), intervalMs);
  if (!q.data) {
    return {
      id: "control",
      label: "Control plane",
      href: "/settings/updates",
      tone: q.error ? "bad" : "unknown",
      value: q.error ? "Unreachable" : "Checking",
      detail: q.error ?? "Contacting ndl-control",
      issue: q.error ? "The control plane is not answering." : undefined,
    };
  }
  const ok = q.data.status === "ok";
  return {
    id: "control",
    label: "Control plane",
    href: "/settings/updates",
    tone: ok ? "ok" : "warn",
    value: ok ? "Available" : q.data.status,
    detail: ok ? "ndl-control is answering" : "ndl-control is starting",
    issue: ok ? undefined : `The control plane reports "${q.data.status}".`,
  };
}

export function useWorkloadScope(intervalMs = 10000): ScopeHealth {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const can = hasGrant(user, "compute.read");
  const q = useQuery(can ? "workloads" : "workloads:none", () => (can ? listWorkloads() : Promise.resolve(null)), intervalMs);
  if (!can) {
    return { id: "workloads", label: "Workloads", href: "/workloads", tone: "idle", value: "", detail: "" };
  }
  return workloadScope(q.data?.items, q.error);
}

/** useHostScope reports the host's own disk; the node's state is on the Node page. */
export function useHostScope(): ScopeHealth | null {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const disk = hasGrant(user, "storage.read");
  const q = useQuery(`dash-disk:${disk}`, disk ? () => getHostDisk() : nothing, 60000);
  if (!disk) {
    return null;
  }
  const status = q.data?.status;
  if (!status || typeof status !== "object") {
    return { id: "host", label: "Host", href: "/storage/manage", tone: "unknown", value: q.error ? "Unavailable" : "Checking", detail: q.error ?? "Reading host disk" };
  }
  const fs = status.filesystems ?? [];
  const full = fs.reduce((m, f) => (f.used_percent > (m?.used_percent ?? -1) ? f : m), fs[0]);
  const level = status.level;
  const tone: Tone = level === "ok" ? "ok" : level === "warning" ? "warn" : "bad";
  const pct = full ? `${Math.round(full.used_percent)}%` : "Not reported";
  return {
    id: "host",
    label: "Host",
    href: "/storage/manage",
    tone,
    value: `Disk ${pct}`,
    detail: level === "ok" ? "Host filesystems have room" : `Host disk space is ${level}`,
    issue: level === "ok" ? undefined : `Host disk space is ${level} (${pct} used).`,
  };
}

/**
 * useServiceScopes reads each optional feature that is on, from the
 * server's cached summaries, so it stays cheap to poll from every page.
 */
export function useServiceScopes(): { services: ScopeHealth[]; loading: boolean } {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const featureEnabled = useFeatureFlags();
  const on = (id: string, grant: string) => Boolean(featureEnabled[id]) && hasGrant(user, grant);
  const docker = on("docker", "compute.read");
  const cloudflare = on("cloudflare", "cloudflare.read");
  const caddy = on("caddy", "network.read");
  const nginx = on("nginx", "network.read");
  const games = on("gameservers", "gameserver.read");
  const runners = on("codehold", "compute.read");

  const dockerQ = useQuery(`dash-docker:${docker}`, docker ? () => getDocker() : nothing, 30000);
  const uptimeQ = useQuery(`dash-uptime:${docker}`, docker ? () => listUptimeMonitors() : nothing, 30000);
  const cfQ = useQuery(`dash-cf:${cloudflare}`, cloudflare ? () => getCfInventory() : nothing, 60000);
  const caddyQ = useQuery(`dash-caddy:${caddy}`, caddy ? () => getProxies("caddy") : nothing, 60000);
  const nginxQ = useQuery(`dash-nginx:${nginx}`, nginx ? () => getProxies("nginx") : nothing, 60000);
  const gamesQ = useQuery(`dash-games:${games}`, games ? () => listGameServers() : nothing, 30000);
  const chQ = useQuery(`dash-codehold:${runners}`, runners ? () => getCodehold() : nothing, 30000);

  const out: ScopeHealth[] = [];
  const pending = (id: string, label: string, href: string, error: string | null): ScopeHealth => ({
    id,
    label,
    href,
    tone: error ? "warn" : "unknown",
    value: error ? "Unavailable" : "Loading",
    detail: error ?? "Reading summary",
    issue: error ? `${label} summary could not be read: ${error}` : undefined,
  });

  if (docker) {
    const s = dockerQ.data?.summary;
    if (!s) {
      out.push(pending("docker", "Docker", "/docker", dockerQ.error));
    } else {
      const down = s.daemons_down;
      const bad = s.critical + down;
      const warn = s.degraded;
      out.push({
        id: "docker",
        label: "Docker",
        href: "/docker",
        tone: bad ? "bad" : warn ? "warn" : "ok",
        value: `${s.running}/${s.containers} running`,
        detail: bad || warn ? [s.critical && `${s.critical} critical`, warn && `${warn} degraded`, down && `${down} daemon${down === 1 ? "" : "s"} down`].filter(Boolean).join(" · ") : `${s.projects} projects on ${s.machines} machines`,
        issue: bad || warn ? `Docker: ${[s.critical && `${s.critical} critical`, warn && `${warn} degraded`, down && `${down} daemon${down === 1 ? "" : "s"} down`].filter(Boolean).join(", ")}.` : undefined,
      });
    }
    const mons = (Array.isArray(uptimeQ.data?.items) ? uptimeQ.data.items : []).filter((m) => m.enabled);
    if (uptimeQ.data && mons.length) {
      const downList = mons.filter((m) => m.state === "down");
      const down = downList.length;
      out.push({
        id: "uptime",
        label: "Uptime",
        href: "/docker/uptime",
        tone: down ? "bad" : "ok",
        value: `${mons.length - down}/${mons.length} up`,
        detail: down ? `${down} monitor${down === 1 ? "" : "s"} down` : "All monitors up",
        issue: down
          ? `${down} uptime monitor${down === 1 ? " is" : "s are"} down (${downList
              .slice(0, 3)
              .map((m) => m.name)
              .join(", ")}${down > 3 ? ", …" : ""}).`
          : undefined,
      });
    }
  }
  if (cloudflare) {
    const inv = cfQ.data;
    if (!inv) {
      out.push(pending("cloudflare", "Cloudflare", "/network/cloudflare", cfQ.error));
    } else {
      const tunnels = inv.tunnels ?? [];
      const routes = inv.routes ?? [];
      const healthy = tunnels.filter((t) => t.status === "healthy").length;
      const dns = routes.filter((r) => r.enabled && r.dns && r.dns.action !== "ok").length;
      const dnsBlocked = (inv.accounts ?? []).some((a) => a.dns_access === "denied" || a.dns_access === "partial");
      const problems = [
        healthy < tunnels.length ? `${tunnels.length - healthy} tunnel${tunnels.length - healthy === 1 ? "" : "s"} not healthy` : "",
        dns ? `${dns} DNS record${dns === 1 ? "" : "s"} out of date` : "",
        dnsBlocked ? "DNS not readable with the saved token" : "",
      ].filter(Boolean);
      out.push({
        id: "cloudflare",
        label: "Cloudflare",
        href: "/network/cloudflare",
        tone: healthy < tunnels.length ? "bad" : problems.length ? "warn" : "ok",
        value: `${healthy}/${tunnels.length} tunnels`,
        detail: problems.length ? problems.join(" · ") : `${routes.length} hostnames`,
        issue: problems.length ? `Cloudflare: ${problems.join(", ")}.` : undefined,
      });
    }
  }
  for (const [id, label, q, enabled] of [
    ["caddy", "Caddy", caddyQ, caddy],
    ["nginx", "Nginx", nginxQ, nginx],
  ] as const) {
    if (!enabled) {
      continue;
    }
    if (!q.data) {
      out.push(pending(id, label, `/network/${id}`, q.error));
      continue;
    }
    const inst = q.data.instances ?? [];
    const running = inst.filter((i) => i.active).length;
    const sites = inst.reduce((n, i) => n + i.sites.length, 0);
    out.push({
      id,
      label,
      href: `/network/${id}`,
      tone: inst.length === 0 ? "idle" : running < inst.length ? "warn" : "ok",
      value: inst.length ? `${running}/${inst.length} running` : "Not installed",
      detail: `${sites} site${sites === 1 ? "" : "s"}`,
      issue: inst.length && running < inst.length ? `${label}: ${inst.length - running} of ${inst.length} instances not running.` : undefined,
    });
  }
  if (runners) {
    const d = chQ.data;
    if (!d) {
      out.push(pending("codehold", "CodeHold", "/codehold", chQ.error));
    } else {
      const list = (d.runners ?? []).filter((r) => !r.detached);
      const ready = list.filter((r) => r.state === "running").length;
      const busy = list.reduce((n, r) => n + (r.busy || 0), 0);
      const bad = list.filter((r) => r.state === "error").length;
      const conn = d.controller?.status;
      const disconnected = !d.connected || (conn && conn !== "connected");
      out.push({
        id: "codehold",
        label: "CodeHold",
        href: "/codehold",
        tone: disconnected ? "bad" : bad ? "warn" : "ok",
        value: d.connected ? `${ready}/${list.length} runners` : "Not connected",
        detail: disconnected ? `CodeHold ${conn || "not connected"}` : bad ? `${bad} runner${bad === 1 ? "" : "s"} with errors` : `${busy} job${busy === 1 ? "" : "s"} running`,
        issue: disconnected ? `CodeHold is ${conn || "not connected"}.` : bad ? `${bad} CodeHold runner${bad === 1 ? " has" : "s have"} errors.` : undefined,
      });
    }
  }
  if (games) {
    const items = gamesQ.data?.items;
    if (!items) {
      out.push(pending("games", "Game servers", "/game-servers", gamesQ.error));
    } else {
      const running = items.filter((g) => g.status === "running").length;
      const broken = items.filter((g) => BROKEN.has(g.status)).length;
      out.push({
        id: "games",
        label: "Game servers",
        href: "/game-servers",
        tone: broken ? "bad" : items.length === 0 ? "idle" : "ok",
        value: `${running}/${items.length} running`,
        detail: broken ? `${broken} with errors` : `${items.length - running} stopped`,
        issue: broken ? `${broken} game server${broken === 1 ? " reports" : "s report"} an error.` : undefined,
      });
    }
  }
  const loading = out.some((s) => s.value === "Loading");
  return { services: out, loading };
}

export const TONE_LABEL: Record<Tone, string> = {
  ok: "Healthy",
  warn: "Needs attention",
  bad: "Problem",
  idle: "Idle",
  unknown: "Unknown",
};
