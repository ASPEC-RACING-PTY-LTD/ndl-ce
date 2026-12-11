import { ApiError } from "../api/client";

// Admin client for Hosting Provider Integration (/api/v1/hosting). The
// integration API itself (/api/hosting/v1) is called by hosting platforms
// with their own keys, never from this UI.

export type Res = { vcpu: number; memory_mb: number; storage_gb: number };

export type PoolUsage = {
  allocated: Res;
  reserve: Res;
  allocatable: Res;
  committed: Res;
  pending: Res;
  remaining: Res;
  servers: number;
};

/** A place on a node a managed server's disk can live. */
export type StorageSource = {
  id: string;
  name: string;
  kind: "game_data" | "directory" | "zfs" | string;
  physical_gb: number;
  external_gb: number;
  reserve_gb: number;
  usable: boolean;
  reason?: string;
};

export type HostingNode = {
  id: string;
  name: string;
  physical: Res;
  known: boolean;
  /** RAM in use now outside managed servers, and disk used on each source. */
  external: Res;
  /** What other workloads may use at most; shown, not subtracted. */
  workload_limits: Res;
  memory_measured: boolean;
  storage: StorageSource[];
  game_capable: boolean;
  reason?: string;
};

export type SourceUsage = { source: StorageSource; pools_allocated_gb: number; committed_gb: number; unallocated_gb: number };

export type NodeUsage = {
  node: HostingNode;
  host_reserve: Res;
  pools_allocated: Res;
  committed: Res;
  unallocated: Res;
  storage: SourceUsage[];
};

export const DEFAULT_STORAGE = "game-data";

export type PortRange = { from: number; to: number };

export type PoolStorage = { source: string; storage_gb: number };

export type PoolNode = {
  node_id: string;
  vcpu: number;
  memory_mb: number;
  storage_gb: number;
  storage?: PoolStorage[];
  status: "active" | "maintenance" | "draining";
};

export type PoolSpec = {
  description: string;
  nodes: PoolNode[];
  max_servers: number;
  backups_per_server: number;
  tcp_ports: PortRange;
  udp_ports: PortRange;
  public_address: string;
  min_vcpu: number;
  max_vcpu: number;
  min_memory_mb: number;
  max_memory_mb: number;
  min_storage_gb: number;
  max_storage_gb: number;
  reserve_vcpu: number;
  reserve_memory_mb: number;
  reserve_storage_gb: number;
  placement: "balanced" | "pack" | "preferred";
  preferred_nodes: string[];
  maintenance: boolean;
};

export type PoolNodeView = {
  node_id: string;
  name: string;
  status: string;
  allocated: Res;
  committed: Res;
  servers: number;
  eligible: boolean;
  reason?: string;
  storage?: { source: string; name: string; kind: string; allocated_gb: number; committed_gb: number }[];
};

export type Pool = {
  id: string;
  name: string;
  spec: PoolSpec;
  usage: PoolUsage;
  nodes: PoolNodeView[];
  created_at: string;
  updated_at: string;
};

export type IntegrationSpec = {
  description: string;
  pool_ids: string[];
  workload_types: string[];
  max_servers: number;
  max_vcpu: number;
  max_memory_mb: number;
  max_storage_gb: number;
  permissions: string[];
  rate_limit_per_minute: number;
  allowed_ips: string[];
  require_resize_approval: boolean;
  console_commands: string[];
  on_capacity_shortage: "reject" | "queue";
  contact: string;
};

export type Credential = {
  id: string;
  name: string;
  key: string;
  scopes: string[];
  state: "active" | "expired" | "revoked";
  created_at: string;
  expires_at?: string;
  revoked_at?: string;
  last_used_at?: string;
  last_used_ip?: string;
};

export type Webhook = { id: string; integration_id: string; url: string; events: string[]; active: boolean; created_at: string; updated_at: string };

export type HostingEvent = { id: number; integration_id: string; server_id: string; actor: string; kind: string; detail: string; created_at: string };

export type Integration = {
  id: string;
  name: string;
  status: "active" | "disabled";
  spec: IntegrationSpec;
  created_by: string;
  created_at: string;
  updated_at: string;
  usage: { servers: number; committed: Res };
  active_keys: number;
  credentials?: Credential[];
  webhooks?: Webhook[];
  events?: HostingEvent[];
};

export type Task = {
  id: string;
  kind: string;
  status: string;
  server_id?: string;
  integration_id?: string;
  integration_name?: string;
  error?: { code: string; message: string };
  result?: Record<string, unknown>;
  request?: Record<string, unknown>;
  decided_by?: string;
  attempts?: number;
  created_at: string;
  updated_at?: string;
  started_at?: string;
  finished_at?: string;
};

export type ManagedServer = {
  id: string;
  external_service_id: string;
  integration_id: string;
  integration_name?: string;
  pool_id: string;
  pool_name?: string;
  node_id: string;
  template_id: string;
  game_server_id?: string;
  game_status?: string;
  disk_ready?: boolean;
  name: string;
  status: string;
  resources: Res;
  /** shared, priority or dedicated; cores are a dedicated server's own CPUs. */
  cpu_class?: "shared" | "priority" | "dedicated";
  cores?: number[];
  configuration?: Record<string, string>;
  connection?: { address: string; ports: { name: string; port: number; protocol: string }[] };
  restart_pending?: boolean;
  error?: string;
  created_at: string;
  updated_at: string;
  released_at?: string;
  usage?: {
    allocated: Res;
    running?: boolean;
    cpu: { percent: number; limit_vcpu: number } | null;
    memory: { used_bytes: number; limit_bytes: number } | null;
    disk: { used_bytes: number; free_bytes: number; limit_bytes: number } | null;
    measured_at: string;
    note?: string;
  };
  tasks?: Task[];
  events?: HostingEvent[];
  backups?: { id: string; name: string; bytes: number; created_at: string; rollback: boolean }[];
};

export type Delivery = {
  id: string;
  integration_id: string;
  webhook_id: string;
  event_id: string;
  event: string;
  status: "pending" | "delivered" | "failed";
  attempts: number;
  last_status: number;
  last_error: string;
  created_at: string;
  next_attempt_at: string;
  delivered_at?: string;
};

export type Settings = {
  host_reserve_vcpu: number;
  host_reserve_memory_mb: number;
  host_reserve_storage_gb: number;
  public_address: string;
  task_timeout_minutes: number;
  alert_committed_percent: number;
  webhook_allow_private: boolean;
  updated_at?: string;
};

export type Overview = {
  enabled: boolean;
  settings?: Settings;
  pools?: (Pool & { usage: PoolUsage })[];
  nodes?: NodeUsage[];
  integrations?: { total: number; active: number };
  servers?: { total: number; by_status: Record<string, number> };
  tasks?: { awaiting_approval: number; active: number; failed_24h: Task[] };
  webhooks?: { failing: number };
  recent_events?: HostingEvent[];
  runtime?: { ready: boolean; hosted_ops: boolean; reason?: string };
  limitations?: string[];
  generated_at?: string;
  accounting_doc?: string;
};

export type Meta = {
  scopes: { id: string; label: string }[];
  default_scopes: string[];
  events: string[];
  workload_types: string[];
  error_codes: string[];
  api_base: string;
  limitations: string[];
};

export type Template = {
  id: string;
  name: string;
  game?: string;
  summary?: string;
  workload_type: string;
  defaults: Res;
  min_memory_mb: number;
  configuration: { key: string; name: string; description?: string; required?: boolean; secret?: boolean }[];
  ports: { name: string; protocol: string }[];
};

export type CheckResult = { name: string; ok: boolean; detail: string };

async function call<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body !== undefined && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }
  const res = await fetch(`/api/v1/hosting${path}`, { cache: "no-store", ...init, credentials: "include", headers });
  if (!res.ok) {
    let message = `Request failed (${res.status})`;
    let body: Record<string, unknown> | null = null;
    try {
      body = (await res.json()) as Record<string, unknown>;
      const err = body?.error;
      if (typeof err === "string") {
        message = err;
      } else if (err && typeof err === "object" && typeof (err as { message?: unknown }).message === "string") {
        message = (err as { message: string }).message;
      }
    } catch {
      // keep the status text
    }
    throw new ApiError(res.status, message, body);
  }
  return (await res.json()) as T;
}

const json = (method: string, body?: unknown): RequestInit => ({ method, body: body === undefined ? undefined : JSON.stringify(body) });

export const hostingApi = {
  overview: () => call<Overview>("/overview"),
  meta: () => call<Meta>("/meta"),
  settings: () => call<Settings>("/settings"),
  putSettings: (s: Partial<Settings>) => call<Settings>("/settings", json("PUT", s)),
  nodes: () => call<{ items: NodeUsage[]; host_reserve: Res }>("/nodes"),
  templates: () => call<{ items: Template[] }>("/templates"),

  integrations: () => call<{ items: Integration[] }>("/integrations"),
  integration: (id: string) => call<Integration>(`/integrations/${encodeURIComponent(id)}`),
  createIntegration: (body: Partial<IntegrationSpec> & { name: string }) => call<Integration>("/integrations", json("POST", body)),
  updateIntegration: (id: string, body: Partial<IntegrationSpec> & { name: string }) => call<Integration>(`/integrations/${encodeURIComponent(id)}`, json("PUT", body)),
  setIntegrationStatus: (id: string, status: "active" | "disabled") => call<Integration>(`/integrations/${encodeURIComponent(id)}/status`, json("POST", { status })),
  deleteIntegration: (id: string) => call<{ deleted: string }>(`/integrations/${encodeURIComponent(id)}`, { method: "DELETE" }),
  testIntegration: (id: string) => call<{ ok: boolean; checks: CheckResult[]; note: string }>(`/integrations/${encodeURIComponent(id)}/test`, json("POST", {})),
  docs: (id: string) => call<{ markdown: string; openapi: unknown; base_url: string }>(`/integrations/${encodeURIComponent(id)}/docs`),
  docsExportURL: (id: string) => `/api/v1/hosting/integrations/${encodeURIComponent(id)}/docs/export`,

  credentials: (id: string) => call<{ items: Credential[] }>(`/integrations/${encodeURIComponent(id)}/credentials`),
  createCredential: (id: string, body: { name: string; scopes: string[]; expires_in_days: number }) =>
    call<{ credential: Credential; key: string; notice: string }>(`/integrations/${encodeURIComponent(id)}/credentials`, json("POST", body)),
  rotateCredential: (cid: string, body: { grace_minutes: number; expires_in_days: number }) =>
    call<{ credential: Credential; key: string; previous: Credential; notice: string }>(`/credentials/${encodeURIComponent(cid)}/rotate`, json("POST", body)),
  revokeCredential: (cid: string) => call<Credential>(`/credentials/${encodeURIComponent(cid)}/revoke`, json("POST", {})),

  webhooks: (id: string) => call<{ items: Webhook[] }>(`/integrations/${encodeURIComponent(id)}/webhooks`),
  createWebhook: (id: string, body: { url: string; events: string[] }) =>
    call<{ webhook: Webhook; secret: string; notice: string }>(`/integrations/${encodeURIComponent(id)}/webhooks`, json("POST", body)),
  updateWebhook: (wid: string, body: { url?: string; events?: string[]; active?: boolean; rotate_secret?: boolean }) =>
    call<{ webhook: Webhook; secret?: string; notice?: string }>(`/webhooks/${encodeURIComponent(wid)}`, json("PUT", body)),
  deleteWebhook: (wid: string) => call<{ deleted: string }>(`/webhooks/${encodeURIComponent(wid)}`, { method: "DELETE" }),
  testWebhook: (wid: string) => call<Delivery>(`/webhooks/${encodeURIComponent(wid)}/test`, json("POST", {})),
  deliveries: (integrationId = "") => call<{ items: Delivery[] }>(`/deliveries${integrationId ? `?integration_id=${encodeURIComponent(integrationId)}` : ""}`),
  retryDelivery: (did: string) => call<Delivery>(`/deliveries/${encodeURIComponent(did)}/retry`, json("POST", {})),

  pools: () => call<{ items: Pool[] }>("/pools"),
  pool: (id: string) => call<Pool>(`/pools/${encodeURIComponent(id)}`),
  createPool: (body: Partial<PoolSpec> & { name: string }) => call<Pool>("/pools", json("POST", body)),
  updatePool: (id: string, body: Partial<PoolSpec> & { name: string }) => call<Pool>(`/pools/${encodeURIComponent(id)}`, json("PUT", body)),
  deletePool: (id: string) => call<{ deleted: string }>(`/pools/${encodeURIComponent(id)}`, { method: "DELETE" }),

  servers: (q: { integration_id?: string; pool_id?: string; released?: boolean } = {}) => {
    const p = new URLSearchParams();
    if (q.integration_id) p.set("integration_id", q.integration_id);
    if (q.pool_id) p.set("pool_id", q.pool_id);
    if (q.released) p.set("released", "1");
    const qs = p.toString();
    return call<{ items: ManagedServer[] }>(`/servers${qs ? `?${qs}` : ""}`);
  },
  server: (id: string) => call<ManagedServer>(`/servers/${encodeURIComponent(id)}`),
  resizeServer: (id: string, r: Res) => call<{ task: Task }>(`/servers/${encodeURIComponent(id)}/resize`, json("POST", r)),
  serverAction: (id: string, action: string) =>
    call<{ task: Task }>(`/servers/${encodeURIComponent(id)}/${action}`, {
      method: "POST",
      body: "{}",
      headers: action === "destroy" ? { "X-Nodal-Confirm": "destroy" } : undefined,
    }),

  tasks: (q: { integration_id?: string; server_id?: string; status?: string } = {}) => {
    const p = new URLSearchParams(Object.entries(q).filter(([, v]) => v) as [string, string][]);
    const qs = p.toString();
    return call<{ items: Task[] }>(`/tasks${qs ? `?${qs}` : ""}`);
  },
  approveTask: (id: string) => call<Task>(`/tasks/${encodeURIComponent(id)}/approve`, json("POST", {})),
  rejectTask: (id: string, reason: string) => call<Task>(`/tasks/${encodeURIComponent(id)}/reject`, json("POST", { reason })),
  events: (q: { integration_id?: string; server_id?: string } = {}) => {
    const p = new URLSearchParams(Object.entries(q).filter(([, v]) => v) as [string, string][]);
    const qs = p.toString();
    return call<{ items: HostingEvent[] }>(`/events${qs ? `?${qs}` : ""}`);
  },
};

export function errText(err: unknown, fallback: string): string {
  return err instanceof Error && err.message ? err.message : fallback;
}

export function fmtMB(mb: number): string {
  if (mb >= 1024 && mb % 1024 === 0) return `${mb / 1024} GB`;
  if (mb >= 1024) return `${(mb / 1024).toFixed(1)} GB`;
  return `${mb} MB`;
}

/** fmtCPU prints a vCPU amount without float noise (0.1 + 0.2 is 0.3). */
export function fmtCPU(v: number): string {
  return String(Math.round(v * 1000) / 1000);
}

export function fmtRes(r: Res | undefined): string {
  if (!r) return "–";
  return `${fmtCPU(r.vcpu)} vCPU · ${fmtMB(r.memory_mb)} RAM · ${r.storage_gb} GB disk`;
}

/** gbToMB turns a GB field (decimals allowed, 0.5 is 512 MB) into MB. */
export function gbToMB(v: string): number {
  const n = Number(v.trim());
  return Number.isFinite(n) && n > 0 ? Math.round(n * 1024) : 0;
}

/** mbToGB shows MB as a GB field value; 0 is empty. */
export function mbToGB(mb: number | undefined): string {
  if (!mb) return "";
  return String(Math.round((mb / 1024) * 1000) / 1000);
}

/** cpuValue reads a vCPU field: steps of 0.1, empty is 0. */
export function cpuValue(v: string): number {
  const n = Number(v.trim());
  return Number.isFinite(n) && n > 0 ? Math.round(n * 10) / 10 : 0;
}
