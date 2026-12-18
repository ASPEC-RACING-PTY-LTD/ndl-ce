import type { HealthResponse } from "../generated/openapi";
import { nodeLabel, setNodeNicknames, withNickname } from "../nodeNames";
import type {
  ErrorResponse,
  LoginRequest,
  MeResponse,
  SetupClaimRequest,
  SetupStatusResponse,
} from "./types";

const API_PREFIX = "/api/v1";

export class ApiError extends Error {
  readonly status: number;
  /** The JSON error body, when there was one (for codes such as host_tunnel_protected). */
  readonly body: Record<string, unknown> | null;

  constructor(
    status: number,
    message: string,
    body: Record<string, unknown> | null = null,
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.body = body;
  }
}

async function readErrorMessage(res: Response): Promise<string> {
  try {
    const body = (await res.json()) as ErrorResponse;
    if (body && typeof body.error === "string" && body.error.length > 0) {
      return body.error;
    }
  } catch {
    // Response was not JSON.
  }
  return `Request failed (${res.status})`;
}

/** SESSION_EXPIRED is dispatched on window when any call finds the session gone. */
export const SESSION_EXPIRED = "ndl:session-expired";

async function request(
  path: string,
  init: RequestInit = {},
): Promise<Response> {
  const headers = new Headers(init.headers);
  if (init.body !== undefined && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  // API answers change with every action; never let the browser or a proxy
  // answer a list from cache, or a deleted row returns until a hard refresh.
  const res = await fetch(`${API_PREFIX}${path}`, {
    cache: "no-store",
    ...init,
    credentials: "include",
    headers,
  });
  // A 401 outside sign-in means the session expired. The app returns to the
  // sign-in page instead of showing every panel empty with "not
  // authenticated".
  if (
    res.status === 401 &&
    !path.startsWith("/auth/") &&
    !path.startsWith("/setup/") &&
    path !== "/me" &&
    typeof window !== "undefined"
  ) {
    window.dispatchEvent(new Event(SESSION_EXPIRED));
  }
  return res;
}

async function readJson<T>(res: Response): Promise<T> {
  if (!res.ok) {
    const body = (await res
      .clone()
      .json()
      .catch(() => null)) as Record<string, unknown> | null;
    throw new ApiError(
      res.status,
      await readErrorMessage(res),
      body && typeof body === "object" ? body : null,
    );
  }
  return (await res.json()) as T;
}

export async function getHealth(): Promise<HealthResponse> {
  return readJson<HealthResponse>(await request("/health"));
}

export async function getSetupStatus(): Promise<SetupStatusResponse> {
  return readJson<SetupStatusResponse>(await request("/setup/status"));
}

export async function getRecoveryStatus(): Promise<
  import("../generated/openapi").RecoveryStatus
> {
  return readJson(await request("/setup/recover"));
}

export async function recoverConnect(
  body: import("../generated/openapi").RecoveryConnectRequest,
): Promise<import("../generated/openapi").RecoveryConnectResponse> {
  return readJson(
    await request("/setup/recover/connect", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function recoverUnlock(
  body: import("../generated/openapi").RecoveryUnlockRequest,
): Promise<import("../generated/openapi").RecoveryPlan> {
  return readJson(
    await request("/setup/recover/unlock", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function recoverRestore(
  body: import("../generated/openapi").RecoveryRestoreRequest,
): Promise<import("../generated/openapi").RecoveryRestoreResponse> {
  return readJson(
    await request("/setup/recover/restore", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function claimSetup(body: SetupClaimRequest): Promise<MeResponse> {
  return readJson<MeResponse>(
    await request("/setup/claim", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function login(
  body: LoginRequest,
): Promise<MeResponse | import("../generated/openapi").MFAChallengeResponse> {
  const data = await readJson<
    MeResponse | import("../generated/openapi").MFAChallengeResponse
  >(
    await request("/auth/login", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
  return data;
}

export async function logout(): Promise<void> {
  const res = await request("/auth/logout", { method: "POST" });
  if (res.status === 204) {
    return;
  }
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
}

export async function getMe(): Promise<MeResponse | null> {
  const res = await request("/me");
  if (res.status === 401) {
    return null;
  }
  return readJson<MeResponse>(res);
}

export async function patchMe(body: {
  ux_level?: "guided" | "advanced" | "expert";
  expert_ack?: boolean;
  workload_sort?: "" | "name" | "custom";
  workload_order?: string[];
}): Promise<MeResponse> {
  return readJson<MeResponse>(
    await request("/me", {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export async function listNodes(): Promise<import("./phase2").NodeSummary[]> {
  const names = ensureNodeNicknames();
  const body = await readJson<{ items: import("./phase2").NodeSummary[] }>(
    await request("/nodes"),
  );
  await names;
  return (body.items ?? []).map(withNickname);
}

export async function getNode(
  id: string,
): Promise<import("./phase2").NodeSummary> {
  const names = ensureNodeNicknames();
  const node = await readJson<import("./phase2").NodeSummary>(
    await request(`/nodes/${id}`),
  );
  await names;
  return withNickname(node);
}

const NICKNAMES_FRESH_MS = 30_000;
let nicknamesLoad: { at: number; p: Promise<void> } | null = null;

/** ensureNodeNicknames loads the cluster's node nicknames, at most every 30 seconds. A failure leaves names as they are. */
export function ensureNodeNicknames(force = false): Promise<void> {
  if (
    !force &&
    nicknamesLoad &&
    Date.now() - nicknamesLoad.at < NICKNAMES_FRESH_MS
  ) {
    return nicknamesLoad.p;
  }
  const p = request("/node-nicknames")
    .then((res) => (res.ok ? (res.json() as Promise<unknown>) : null))
    .then((body) => {
      const b = body as { nicknames?: unknown; can_edit?: unknown } | null;
      if (
        b &&
        b.nicknames &&
        typeof b.nicknames === "object" &&
        !Array.isArray(b.nicknames)
      ) {
        setNodeNicknames(
          b.nicknames as Record<string, string>,
          b.can_edit === true,
        );
      }
    })
    .catch(() => undefined);
  nicknamesLoad = { at: Date.now(), p };
  return p;
}

/** setNodeNickname sets (or, with an empty name, clears) the name the UI shows for a node. */
export async function setNodeNickname(
  nodeId: string,
  nickname: string,
): Promise<void> {
  const body = await readJson<{
    nicknames?: Record<string, string>;
    can_edit?: boolean;
  }>(
    await request("/node-nicknames", {
      method: "PUT",
      body: JSON.stringify({ node_id: nodeId, nickname }),
    }),
  );
  setNodeNicknames(body.nicknames ?? {}, body.can_edit);
}

export type WGPeer = {
  id: string;
  name?: string;
  role?: string;
  public_key?: string;
  listen_port?: number;
  address_cidr?: string;
  endpoint?: string;
  locator?: string;
  status?: string;
  reason?: string;
  last_handshake_unix?: number;
};

export type WGStatus = {
  items?: WGPeer[];
  nodes?: import("./phase2").NodeSummary[];
  join?: string;
};

export type WGPeerCreateResult = {
  id: string;
  name?: string;
  local?: WGPeer;
  worker?: WGPeer;
  node?: import("./phase2").NodeSummary;
  worker_private_key?: string;
  pairing_token?: string;
  desired?: Record<string, unknown>;
  warning?: string;
};

export async function listWG(): Promise<WGStatus> {
  return readJson(await request("/cluster/wg"));
}

export async function createWGPeer(body: {
  name: string;
  endpoint?: string;
  local_address?: string;
  worker_address?: string;
}): Promise<WGPeerCreateResult> {
  return readJson(
    await request("/cluster/wg/peers", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export type ClusterNode = import("./phase2").NodeSummary & {
  hostname?: string;
  revoked?: boolean;
  revoked_at?: string;
};

export type ClusterInventory = {
  id: string;
  name?: string;
  nodes?: ClusterNode[];
  writer?: boolean;
  lease_holder?: string;
};

export type JoinTokenCreateResult = {
  id: string;
  token: string;
  expires_at: string;
  /** Address the new node posts its join to. */
  join_url?: string;
  /** SHA-256 of this control node's HTTPS certificate, pinned by the join. */
  control_fingerprint?: string;
  /** Port this control node dials on the worker agent. */
  agent_port?: string;
  /** Saved Cloudflare Access service token, for a control node behind Access. */
  access_client_id?: string;
  access_client_secret?: string;
  warning?: string;
};

export type ClusterJoinSettings =
  import("../generated/openapi").ClusterJoinSettings;

export async function getJoinSettings(): Promise<ClusterJoinSettings> {
  return readJson(await request("/cluster/join-settings"));
}

export async function putJoinSettings(
  body: import("../generated/openapi").ClusterJoinSettingsUpdate,
): Promise<ClusterJoinSettings> {
  return readJson(
    await request("/cluster/join-settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export type WorkerLinkCheck = import("../generated/openapi").WorkerLinkCheck;

/** checkNode dials a worker node's agent now, over mutual TLS. */
export async function checkNode(id: string): Promise<WorkerLinkCheck> {
  return readJson(
    await request(`/nodes/${encodeURIComponent(id)}/check`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export type ItemKind = "workload" | "gameserver" | "docker" | "node";
/** GrantScope is where a direct grant applies: everywhere, or one item. */
export type GrantScope = "cluster" | ItemKind;
export type ResourceGrant = import("../generated/openapi").ResourceGrant;
export type ResourceAccess = {
  grants: ResourceGrant[];
  /** The permissions each kind of item's own pages check, in display order. */
  suggested: Record<ItemKind, string[]>;
  /** Every permission that can be given, including "*". */
  permissions: string[];
};
export type ResourceGrantBody = {
  id?: string;
  subject_kind: "user" | "group" | "role";
  /** A user or group ID, or a role name. */
  subject_id: string;
  resource_kind: GrantScope;
  /** Workload, game server or node ID; for Docker, machine_id/container_name; empty for cluster. */
  resource_id: string;
  /** Empty removes the grant. */
  permissions: string[];
};

/** listResourceAccess returns every grant on single items and what each kind can grant. */
export async function listResourceAccess(): Promise<ResourceAccess> {
  return readJson(await request("/iam/resource-access"));
}

/** putResourceAccess creates or replaces a grant on one item for a user or group. */
export async function putResourceAccess(
  body: ResourceGrantBody,
): Promise<ResourceAccess> {
  return readJson(
    await request("/iam/resource-access", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function deleteResourceAccess(
  id: string,
): Promise<ResourceAccess> {
  return readJson(
    await request(`/iam/resource-access/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  );
}

export type AgentTunnel = {
  /** The agent address to save: cloudflare:<hostname>. */
  address: string;
  hostname: string;
  tunnel_id: string;
  tunnel_name: string;
  dns_action?: string;
  warnings?: string[];
  /** One-time command for the worker that installs its connector. */
  install_command: string;
  expires_at: string;
};

/** createAgentTunnel makes or reuses a tunnel that routes hostname to a worker's agent port. */
export async function createAgentTunnel(
  accountId: string,
  hostname: string,
): Promise<AgentTunnel> {
  return readJson(
    await request("/cluster/agent-tunnels", {
      method: "POST",
      body: JSON.stringify({ account_id: accountId, hostname }),
    }),
  );
}

/** setNodeAgentAddress records where this control node dials a worker's agent. */
export async function setNodeAgentAddress(
  id: string,
  listenAddr: string,
): Promise<unknown> {
  return readJson(
    await request(`/nodes/${encodeURIComponent(id)}/dest-listen`, {
      method: "POST",
      body: JSON.stringify({ listen_addr: listenAddr }),
    }),
  );
}

export async function getCluster(): Promise<ClusterInventory> {
  const names = ensureNodeNicknames();
  const inv = await readJson<ClusterInventory>(await request("/cluster"));
  await names;
  return inv.nodes ? { ...inv, nodes: inv.nodes.map(withNickname) } : inv;
}

export async function createJoinToken(): Promise<JoinTokenCreateResult> {
  return readJson(
    await request("/cluster/join-tokens", {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function revokeClusterNode(
  id: string,
): Promise<{ id: string; revoked: boolean }> {
  return readJson(
    await request(`/cluster/nodes/${id}/revoke`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function getClusterHA(): Promise<
  import("../generated/openapi").HAStatus
> {
  return readJson(await request("/cluster/ha"));
}

export async function configureHAReplica(
  body: import("../generated/openapi").ConfigureHAReplicaRequest,
): Promise<import("../generated/openapi").HAStatus> {
  return readJson(
    await request("/cluster/ha/replica", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function fenceClusterHA(): Promise<
  import("../generated/openapi").HAStatus
> {
  return readJson(
    await request("/cluster/ha/fence", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "fence" },
      body: JSON.stringify({}),
    }),
  );
}

export async function promoteClusterHA(): Promise<
  import("../generated/openapi").HAStatus
> {
  return readJson(
    await request("/cluster/ha/promote", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "promote" },
      body: JSON.stringify({}),
    }),
  );
}

export async function getClusterUpdate(): Promise<
  import("../generated/openapi").RollingUpdatePreview
> {
  return readJson(await request("/cluster/update"));
}

export async function runClusterUpdate(): Promise<
  import("../generated/openapi").RollingPlan
> {
  return readJson(
    await request("/cluster/update", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "cluster-update" },
      body: JSON.stringify({}),
    }),
  );
}

export async function listFeatures(): Promise<
  import("../generated/openapi").FeatureList
> {
  return readJson(await request("/features"));
}

export async function getDocker(
  refresh = false,
): Promise<import("../generated/openapi").DockerInventory> {
  return readJson(await request(refresh ? "/docker?refresh=1" : "/docker"));
}

export async function dockerContainerAction(
  machineId: string,
  containerId: string,
  action:
    "start" | "stop" | "restart" | "pull" | "recreate" | "update" | "remove",
): Promise<import("../generated/openapi").DockerActionResult> {
  const headers = new Headers();
  if (action === "remove") {
    headers.set("X-Nodal-Confirm", "remove");
  }
  return readJson(
    await request(
      `/docker/machines/${encodeURIComponent(machineId)}/containers/${encodeURIComponent(containerId)}/actions`,
      {
        method: "POST",
        headers,
        body: JSON.stringify({ action }),
      },
    ),
  );
}

export async function dockerContainerLogs(
  machineId: string,
  containerId: string,
  tail = 200,
): Promise<import("../generated/openapi").DockerLogs> {
  return readJson(
    await request(
      `/docker/machines/${encodeURIComponent(machineId)}/containers/${encodeURIComponent(containerId)}/logs?tail=${tail}`,
    ),
  );
}

export type DockerPref = {
  machine_id: string;
  scope: "container" | "project";
  name: string;
  ignored: boolean;
  note?: string;
  updated_by?: string;
  updated_at?: string;
};

/** listDockerPrefs returns saved Docker choices, such as ignored containers. */
export async function listDockerPrefs(): Promise<{ items: DockerPref[] }> {
  return readJson(await request("/docker/prefs"));
}

/** putDockerPref saves (or, with ignored false and no note, clears) a Docker choice. */
export async function putDockerPref(body: {
  machine_id: string;
  scope: "container" | "project";
  name: string;
  ignored: boolean;
  note?: string;
}): Promise<DockerPref> {
  return readJson(
    await request("/docker/prefs", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function getKubernetes(): Promise<
  import("../generated/openapi").KubernetesStatus
> {
  return readJson(await request("/kubernetes"));
}

export async function startKubernetes(): Promise<
  import("../generated/openapi").KubernetesStatus
> {
  return readJson(
    await request("/kubernetes/start", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "start-kubelet" },
      body: JSON.stringify({}),
    }),
  );
}

export async function stopKubernetes(): Promise<
  import("../generated/openapi").KubernetesStatus
> {
  return readJson(
    await request("/kubernetes/stop", {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function enableFeature(
  id: string,
  confirm?: string,
): Promise<import("../generated/openapi").Feature> {
  const headers: Record<string, string> = {};
  if (confirm) {
    headers["X-Nodal-Confirm"] = confirm;
  }
  return readJson(
    await request(`/features/${id}/enable`, {
      method: "POST",
      headers,
      body: JSON.stringify({}),
    }),
  );
}

export async function disableFeature(
  id: string,
  confirm?: string,
): Promise<import("../generated/openapi").Feature> {
  const headers: Record<string, string> = {};
  if (confirm) {
    headers["X-Nodal-Confirm"] = confirm;
  }
  return readJson(
    await request(`/features/${id}/disable`, {
      method: "POST",
      headers,
      body: JSON.stringify({}),
    }),
  );
}

export async function listStoreApps(): Promise<
  import("../generated/openapi").StoreAppList
> {
  return readJson(await request("/store/apps"));
}

export async function getStoreApp(
  id: string,
): Promise<import("../generated/openapi").StoreApp> {
  return readJson(await request(`/store/apps/${id}`));
}

export async function installStoreApp(
  id: string,
  body: import("../generated/openapi").StoreInstallRequest,
): Promise<import("../generated/openapi").StoreInstallation> {
  return readJson(
    await request(`/store/apps/${id}/install`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function verifyStoreApp(
  id: string,
): Promise<import("../generated/openapi").StoreVerifyResult> {
  return readJson(
    await request(`/store/apps/${id}/verify`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function getStoreAppScans(
  id: string,
): Promise<import("../generated/openapi").StoreScanList> {
  return readJson(await request(`/store/apps/${id}/scans`));
}

export async function getStorePolicy(): Promise<
  import("../generated/openapi").StorePolicy
> {
  return readJson(await request("/store/policy"));
}

export async function setStorePolicy(
  body: import("../generated/openapi").StorePolicy,
): Promise<import("../generated/openapi").StorePolicy> {
  return readJson(
    await request("/store/policy", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function listAutomationPolicies(): Promise<
  import("../generated/openapi").AutomationPolicyList
> {
  return readJson(await request("/policies"));
}

export async function listAutomationPolicyRuns(): Promise<
  import("../generated/openapi").AutomationPolicyRunList
> {
  return readJson(await request("/policy-runs"));
}

export async function createAutomationPolicy(
  body: import("../generated/openapi").AutomationPolicyCreateRequest,
): Promise<import("../generated/openapi").AutomationPolicy> {
  return readJson(
    await request("/policies", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function applyAutomationPolicy(
  id: string,
  confirm?: string,
): Promise<import("../generated/openapi").AutomationPolicyRun> {
  const headers: Record<string, string> = {};
  if (confirm) {
    headers["X-Nodal-Confirm"] = confirm;
  }
  return readJson(
    await request(`/policies/${id}/apply`, {
      method: "POST",
      headers,
      body: JSON.stringify({}),
    }),
  );
}

// --- Automations ---

export type AutomationFlow = import("../generated/openapi").AutomationFlow;
export type AutomationRun = import("../generated/openapi").AutomationRun;
export type AutomationProblem =
  import("../generated/openapi").AutomationProblem;
export type AutomationConnection =
  import("../generated/openapi").AutomationConnection;

async function autoNoContent(res: Response): Promise<void> {
  if (!res.ok && res.status !== 204) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
}

function autoPost(
  path: string,
  body?: unknown,
  headers?: Record<string, string>,
): Promise<Response> {
  return request(path, {
    method: "POST",
    headers,
    body: JSON.stringify(body ?? {}),
  });
}

export async function listAutomationFlows(): Promise<
  import("../generated/openapi").AutomationFlowList
> {
  return readJson(await request("/automations/flows"));
}

export async function getAutomationFlow(id: string): Promise<AutomationFlow> {
  return readJson(
    await request(`/automations/flows/${encodeURIComponent(id)}`),
  );
}

export async function createAutomationFlow(
  body: import("../generated/openapi").AutomationFlowRequest,
): Promise<AutomationFlow> {
  return readJson(await autoPost("/automations/flows", body));
}

export async function patchAutomationFlow(
  id: string,
  body: import("../generated/openapi").AutomationFlowRequest,
): Promise<AutomationFlow> {
  return readJson(
    await request(`/automations/flows/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export async function deleteAutomationFlow(id: string): Promise<void> {
  return autoNoContent(
    await request(`/automations/flows/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  );
}

export async function validateAutomationFlow(
  id: string,
  definition?: unknown,
): Promise<import("../generated/openapi").AutomationValidation> {
  return readJson(
    await autoPost(
      `/automations/flows/${encodeURIComponent(id)}/validate`,
      definition ? { definition } : {},
    ),
  );
}

export async function automationFlowAction(
  id: string,
  action: "publish" | "enable" | "disable" | "clone",
  body?: Record<string, unknown>,
): Promise<AutomationFlow> {
  return readJson(
    await autoPost(
      `/automations/flows/${encodeURIComponent(id)}/${action}`,
      body,
    ),
  );
}

export async function executeAutomationFlow(
  id: string,
  body?: {
    inputs?: Record<string, unknown>;
    payload?: Record<string, unknown>;
  },
): Promise<import("../generated/openapi").AutomationRunStart> {
  return readJson(
    await autoPost(
      `/automations/flows/${encodeURIComponent(id)}/execute`,
      body,
    ),
  );
}

export async function dryRunAutomationFlow(
  id: string,
  body: import("../generated/openapi").AutomationDryRunRequest,
): Promise<import("../generated/openapi").AutomationDryRunResult> {
  return readJson(
    await autoPost(
      `/automations/flows/${encodeURIComponent(id)}/dry-run`,
      body,
    ),
  );
}

export async function listAutomationFlowVersions(
  id: string,
): Promise<import("../generated/openapi").AutomationVersionList> {
  return readJson(
    await request(`/automations/flows/${encodeURIComponent(id)}/versions`),
  );
}

export async function listAutomationRuns(
  params: {
    flow_id?: string;
    status?: string;
    mode?: string;
    limit?: number;
  } = {},
): Promise<import("../generated/openapi").AutomationRunList> {
  const qs = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== "") {
      qs.set(k, String(v));
    }
  }
  const q = qs.toString();
  return readJson(await request(`/automations/runs${q ? `?${q}` : ""}`));
}

export async function getAutomationRun(id: string): Promise<AutomationRun> {
  return readJson(await request(`/automations/runs/${encodeURIComponent(id)}`));
}

export async function automationRunAction(
  id: string,
  action: "cancel" | "retry" | "approve",
  body?: Record<string, unknown>,
): Promise<AutomationRun> {
  return readJson(
    await autoPost(
      `/automations/runs/${encodeURIComponent(id)}/${action}`,
      body,
    ),
  );
}

export async function listAutomationRunNodes(
  id: string,
): Promise<import("../generated/openapi").AutomationItems> {
  return readJson(
    await request(`/automations/runs/${encodeURIComponent(id)}/nodes`),
  );
}

export async function listAutomationRunLogs(
  id: string,
): Promise<import("../generated/openapi").AutomationItems> {
  return readJson(
    await request(`/automations/runs/${encodeURIComponent(id)}/logs`),
  );
}

export async function getAutomationWebhook(
  id: string,
): Promise<import("../generated/openapi").AutomationWebhook> {
  return readJson(
    await request(`/automations/flows/${encodeURIComponent(id)}/webhook`),
  );
}

export async function createAutomationWebhook(
  id: string,
  rotate = false,
): Promise<import("../generated/openapi").AutomationWebhookSecret> {
  return readJson(
    await autoPost(
      `/automations/flows/${encodeURIComponent(id)}/webhook${rotate ? "/rotate" : ""}`,
    ),
  );
}

export async function listAutomationConnections(): Promise<
  import("../generated/openapi").AutomationConnectionList
> {
  return readJson(await request("/automations/connections"));
}

export async function saveAutomationConnection(
  body: import("../generated/openapi").AutomationConnectionRequest,
  id?: string,
): Promise<AutomationConnection> {
  if (id) {
    return readJson(
      await request(`/automations/connections/${encodeURIComponent(id)}`, {
        method: "PATCH",
        body: JSON.stringify(body),
      }),
    );
  }
  return readJson(await autoPost("/automations/connections", body));
}

export async function deleteAutomationConnection(id: string): Promise<void> {
  return autoNoContent(
    await request(`/automations/connections/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  );
}

export async function testAutomationConnection(
  id: string,
): Promise<import("../generated/openapi").AutomationConnectionTest> {
  return readJson(
    await autoPost(`/automations/connections/${encodeURIComponent(id)}/test`),
  );
}

export async function getAutomationCatalogue(): Promise<
  import("../generated/openapi").AutomationCatalogue
> {
  return readJson(await request("/automations/nodes"));
}

export async function listAutomationTargets(
  kind: string,
): Promise<import("../generated/openapi").AutomationItems> {
  return readJson(
    await request(`/automations/targets?kind=${encodeURIComponent(kind)}`),
  );
}

export async function listAutomationTemplates(): Promise<
  import("../generated/openapi").AutomationItems
> {
  return readJson(await request("/automations/templates"));
}

export async function askAI(
  body: import("../generated/openapi").AIAskRequest,
): Promise<import("../generated/openapi").AIAskResponse> {
  return readJson(
    await request("/ai/ask", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function listAIPlans(): Promise<
  import("../generated/openapi").AIPlanList
> {
  return readJson(await request("/ai/plans"));
}

export async function createAIPlan(
  body: import("../generated/openapi").AIPlanCreateRequest,
): Promise<import("../generated/openapi").AIPlan> {
  return readJson(
    await request("/ai/plans", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function approveAIPlan(
  id: string,
): Promise<import("../generated/openapi").AIPlan> {
  return readJson(
    await request(`/ai/plans/${id}/approve`, {
      method: "POST",
      headers: { "X-Nodal-Confirm": "approve-plan" },
      body: JSON.stringify({}),
    }),
  );
}

export async function getLicense(): Promise<
  import("../generated/openapi").LicenseStatus
> {
  return readJson(await request("/settings/license"));
}

export async function activateLicense(
  key: string,
): Promise<import("../generated/openapi").LicenseStatus> {
  return readJson(
    await request("/settings/license", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "activate-license" },
      body: JSON.stringify({ key }),
    }),
  );
}

export async function clearLicense(): Promise<
  import("../generated/openapi").LicenseStatus
> {
  return readJson(
    await request("/settings/license/clear", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "clear-license" },
      body: JSON.stringify({}),
    }),
  );
}

export async function getNodeHardware(
  id: string,
): Promise<import("./phase2").HardwareResponse> {
  return readJson(await request(`/nodes/${id}/hardware`));
}

export async function getNodeCapabilities(id: string): Promise<{
  capabilities: import("./phase2").Capability[];
  stale?: boolean;
}> {
  return readJson(await request(`/nodes/${id}/capabilities`));
}

export async function getNodeMetrics(
  id: string,
  params?: { from?: string; to?: string; minutes?: number },
): Promise<import("./phase2").MetricsResponse> {
  const q = new URLSearchParams();
  if (params?.from) q.set("from", params.from);
  if (params?.to) q.set("to", params.to);
  if (params?.minutes) q.set("minutes", String(params.minutes));
  const suffix = q.size ? `?${q.toString()}` : "";
  return readJson(await request(`/nodes/${id}/metrics${suffix}`));
}

export async function getWorkloadMetrics(
  id: string,
  params?: { from?: string; to?: string; minutes?: number },
): Promise<import("./phase2").MetricsResponse> {
  const q = new URLSearchParams();
  if (params?.from) q.set("from", params.from);
  if (params?.to) q.set("to", params.to);
  if (params?.minutes) q.set("minutes", String(params.minutes));
  const suffix = q.size ? `?${q.toString()}` : "";
  return readJson(await request(`/workloads/${id}/metrics${suffix}`));
}

export async function getNodeLogs(
  id: string,
  unit = "ndl-agent.service",
): Promise<{
  status: string;
  unit?: string;
  lines: string[];
  message?: string;
}> {
  return readJson(
    await request(`/nodes/${id}/logs?unit=${encodeURIComponent(unit)}`),
  );
}

export async function getNodeSmart(
  id: string,
): Promise<{
  status: string;
  items: { name: string; smart_status: string }[];
}> {
  return readJson(await request(`/nodes/${id}/smart`));
}

export async function getNodeCapacity(id: string): Promise<{
  status: string;
  message?: string;
  samples?: number;
  last_bytes?: number;
  hours_to_zero?: number;
}> {
  return readJson(await request(`/nodes/${id}/capacity`));
}

export async function getTimeline(): Promise<{
  items: {
    kind: string;
    id: string;
    title: string;
    created_at: string;
    result?: string;
    state?: string;
    message?: string;
  }[];
}> {
  return readJson(await request("/timeline"));
}

export async function listAlerts(): Promise<{
  items: import("../generated/openapi").AlertRule[];
}> {
  return readJson(await request("/alerts"));
}

export async function createAlert(body: {
  name: string;
  metric: string;
  op: string;
  threshold: number;
}): Promise<import("../generated/openapi").AlertRule> {
  return readJson(
    await request("/alerts", { method: "POST", body: JSON.stringify(body) }),
  );
}

export async function listAlertChannels(): Promise<{
  items: import("../generated/openapi").NotificationChannel[];
}> {
  return readJson(await request("/alerts/channels"));
}

export async function createAlertChannel(
  body: Record<string, unknown>,
): Promise<import("../generated/openapi").NotificationChannel> {
  return readJson(
    await request("/alerts/channels", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function listTasks(
  limit?: number,
): Promise<import("./phase2").TaskItem[]> {
  const body = await readJson<{ items: import("./phase2").TaskItem[] }>(
    await request(
      limit ? `/tasks?limit=${encodeURIComponent(String(limit))}` : "/tasks",
    ),
  );
  return body.items ?? [];
}

/** clearActivityLog deletes audit events and finished tasks before a time, or all of them. */
export async function clearActivityLog(body: {
  before?: string;
  all?: boolean;
  audit: boolean;
  tasks: boolean;
}): Promise<{ audit_deleted?: number; tasks_deleted?: number }> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "clear-log");
  return readJson(
    await request("/audit/clear", {
      method: "POST",
      headers,
      body: JSON.stringify(body),
    }),
  );
}

export async function listEvents(): Promise<import("./phase2").EventItem[]> {
  const body = await readJson<{ items: import("./phase2").EventItem[] }>(
    await request("/events"),
  );
  return body.items ?? [];
}

export async function listPools(): Promise<
  import("./phase3").PoolListResponse
> {
  return readJson(await request("/storage/pools"));
}

export async function createPool(body: {
  name: string;
  path: string;
}): Promise<import("./phase3").StoragePool> {
  return readJson(
    await request("/storage/pools", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function zfsRuntime(): Promise<import("./phase3").ZFSRuntime> {
  return readJson(await request("/storage/zfs"));
}

export async function importZFS(body: {
  guid: string;
  name?: string;
}): Promise<import("./phase3").StoragePool> {
  return readJson(
    await request("/storage/zfs/import", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function createZFS(body: {
  name: string;
  disks: string[];
}): Promise<import("./phase3").StoragePool> {
  return readJson(
    await request("/storage/zfs/create", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function lvmRuntime(): Promise<import("./phase3").LVMRuntime> {
  return readJson(await request("/storage/lvm"));
}

export async function createLVM(body: {
  name: string;
  disks: string[];
}): Promise<import("./phase3").StoragePool> {
  return readJson(
    await request("/storage/lvm/create", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function datastoreRuntime(): Promise<
  import("./phase3").DatastoreRuntime
> {
  return readJson(await request("/storage/datastores"));
}

export async function createNFS(body: {
  name: string;
  locator: string;
}): Promise<import("./phase3").StoragePool> {
  return readJson(
    await request("/storage/nfs", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function createSMB(body: {
  name: string;
  locator: string;
  username?: string;
  password?: string;
}): Promise<import("./phase3").StoragePool> {
  return readJson(
    await request("/storage/smb", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function createISCSI(body: {
  name: string;
  iqn: string;
  portal: string;
}): Promise<import("./phase3").StoragePool> {
  return readJson(
    await request("/storage/iscsi", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function distributedRuntime(): Promise<
  import("./phase3").DistributedRuntime
> {
  return readJson(await request("/storage/distributed"));
}

export async function attachDistributed(body: {
  name: string;
  locator: string;
  user?: string;
  cephx_key: string;
}): Promise<import("./phase3").StoragePool> {
  return readJson(
    await request("/storage/distributed", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function createDistributedOSD(body: {
  disk: string;
  pool_id?: string;
}): Promise<{
  id: string;
  disk: string;
  status: string;
  reason?: string;
  osd_started?: boolean;
}> {
  return readJson(
    await request("/storage/distributed/osds", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "start-ceph-osd" },
      body: JSON.stringify(body),
    }),
  );
}

export async function getPool(
  id: string,
): Promise<import("./phase3").StoragePool> {
  return readJson(await request(`/storage/pools/${id}`));
}

export async function listVolumes(
  poolId?: string,
): Promise<import("./phase3").StorageVolume[]> {
  const q = poolId ? `?pool_id=${encodeURIComponent(poolId)}` : "";
  const body = await readJson<{ items: import("./phase3").StorageVolume[] }>(
    await request(`/storage/volumes${q}`),
  );
  return body.items ?? [];
}

export async function createVolume(body: {
  pool_id: string;
  class: string;
  size_bytes: number;
  format?: string;
}): Promise<import("./phase3").StorageVolume> {
  return readJson(
    await request("/storage/volumes", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function listImages(
  poolId?: string,
): Promise<import("./phase3").LibraryItem[]> {
  const q = poolId ? `?pool_id=${encodeURIComponent(poolId)}` : "";
  const body = await readJson<{ items: import("./phase3").LibraryItem[] }>(
    await request(`/storage/images${q}`),
  );
  return body.items ?? [];
}

export async function uploadImage(
  poolId: string,
  kind: string,
  file: File,
): Promise<import("./phase3").LibraryItem> {
  const data = new FormData();
  data.append("pool_id", poolId);
  data.append("kind", kind);
  data.append("filename", file.name);
  data.append("file", file);
  const res = await fetch("/api/v1/storage/images", {
    method: "POST",
    credentials: "include",
    body: data,
  });
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
  return (await res.json()) as import("./phase3").LibraryItem;
}

export async function listNetworks(): Promise<
  import("./phase4").NetworkListResponse
> {
  return readJson(await request("/networks"));
}

type NetworkWriteBody = {
  name: string;
  kind: string;
  ipv4_cidr?: string;
  uplink_ifname?: string;
  confirm_ifname?: string;
  dry_run?: boolean;
};

type NetworkWriteResult =
  | import("./phase4").Network
  | import("./phase4").NetworkPreview
  | import("./phase4").ConfirmRequired;

const nodalConfirmHeader = "X-Nodal-Confirm";

function isConfirmRequired(
  value: unknown,
): value is import("./phase4").ConfirmRequired {
  return Boolean(
    value &&
    typeof value === "object" &&
    "code" in value &&
    (value as import("./phase4").ConfirmRequired).code ===
      "confirmation_required",
  );
}

function ifnamesMatch(typed?: string, expected?: string): boolean {
  const a = typed?.trim().toLowerCase() ?? "";
  const b = expected?.trim().toLowerCase() ?? "";
  return a !== "" && a === b;
}

async function parseNetworkWrite(res: Response): Promise<NetworkWriteResult> {
  const parsed = (await res
    .json()
    .catch(() => ({
      error: `Request failed (${res.status})`,
    }))) as NetworkWriteResult;
  if (res.status === 409) {
    return parsed;
  }
  if (!res.ok) {
    const message =
      parsed && "error" in parsed && typeof parsed.error === "string"
        ? parsed.error
        : `Request failed (${res.status})`;
    throw new ApiError(res.status, message);
  }
  return parsed;
}

async function postNetworkCreate(
  body: NetworkWriteBody,
  confirmToken?: string,
): Promise<NetworkWriteResult> {
  const headers = new Headers();
  if (confirmToken) {
    headers.set(nodalConfirmHeader, confirmToken);
  }
  return parseNetworkWrite(
    await request("/networks", {
      method: "POST",
      headers,
      body: JSON.stringify(body),
    }),
  );
}

function shouldRetryDangerousConfirm(
  result: NetworkWriteResult,
  typedIfName: string | undefined,
  alreadyConfirmed: boolean,
  dryRun: boolean | undefined,
): string | undefined {
  if (dryRun || alreadyConfirmed || !isConfirmRequired(result)) {
    return undefined;
  }
  const token = result.confirm_token?.trim();
  if (!token || !ifnamesMatch(typedIfName, result.typed_ifname)) {
    return undefined;
  }
  return token;
}

export async function createNetwork(
  body: NetworkWriteBody,
  confirmToken?: string,
): Promise<NetworkWriteResult> {
  const first = await postNetworkCreate(body, confirmToken);
  const retryToken = shouldRetryDangerousConfirm(
    first,
    body.confirm_ifname,
    Boolean(confirmToken),
    body.dry_run,
  );
  if (!retryToken) {
    return first;
  }
  return postNetworkCreate(body, retryToken);
}

export async function applyNetwork(
  id: string,
  dryRun: boolean,
  confirmIfName?: string,
  confirmToken?: string,
): Promise<NetworkWriteResult> {
  const post = async (token?: string) => {
    const headers = new Headers();
    if (token) {
      headers.set(nodalConfirmHeader, token);
    }
    const q = dryRun ? "?dry_run=true" : "";
    return parseNetworkWrite(
      await request(`/networks/${id}/apply${q}`, {
        method: "POST",
        headers,
        body: JSON.stringify({
          confirm_ifname: confirmIfName,
          dry_run: dryRun,
        }),
      }),
    );
  };
  const first = await post(confirmToken);
  const retryToken = shouldRetryDangerousConfirm(
    first,
    confirmIfName,
    Boolean(confirmToken),
    dryRun,
  );
  if (!retryToken) {
    return first;
  }
  return post(retryToken);
}

export async function createVLAN(body: {
  name?: string;
  network_id?: string;
  vlan_id: number;
  parent_ifname?: string;
  access_ifname?: string;
  mode?: string;
  confirm_ifname?: string;
}): Promise<import("./phase4").NetworkVLAN> {
  return readJson(
    await request("/networks/vlans", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function createBond(body: {
  name: string;
  mode?: string;
  members: string[];
  confirm_ifname?: string;
}): Promise<import("./phase4").NetworkBond> {
  return readJson(
    await request("/networks/bonds", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function createPolicy(body: {
  name: string;
  action?: string;
  src_workload_id: string;
  dst_workload_id: string;
}): Promise<import("./phase4").NetworkPolicy> {
  return readJson(
    await request("/networks/policies", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function applyPolicy(
  id: string,
): Promise<import("./phase4").NetworkPolicy> {
  return readJson(
    await request(`/networks/policies/${id}/apply`, {
      method: "POST",
      body: "{}",
    }),
  );
}

export async function createOverlay(body: {
  name?: string;
  vni: number;
}): Promise<import("./phase4").NetworkOverlay> {
  return readJson(
    await request("/networks/overlays", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function listWorkloads(): Promise<
  import("./phase5").WorkloadListResponse
> {
  return readJson(await request("/workloads"));
}

export async function getWorkload(
  id: string,
): Promise<import("./phase5").Workload> {
  return readJson(await request(`/workloads/${id}`));
}

export async function getHostDisk(): Promise<
  import("../generated/openapi").HostDiskResult
> {
  return readJson(await request("/host/disk"));
}

export async function getHostDiskUsage(): Promise<
  import("../generated/openapi").HostDiskResult
> {
  return readJson(await request("/host/disk/usage"));
}

export async function cleanupHostDisk(
  category: import("../generated/openapi").HostDiskCleanupRequest["category"],
): Promise<import("../generated/openapi").HostDiskResult> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "clean-up");
  return readJson(
    await request("/host/disk/cleanup", {
      method: "POST",
      headers,
      body: JSON.stringify({ category }),
    }),
  );
}

export async function releaseHostDiskReserve(): Promise<
  import("../generated/openapi").HostDiskResult
> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "release-reserve");
  return readJson(
    await request("/host/disk/reserve/release", {
      method: "POST",
      headers,
      body: "{}",
    }),
  );
}

export async function getWorkloadStorage(
  id: string,
): Promise<import("../generated/openapi").WorkloadStorage> {
  return readJson(await request(`/workloads/${id}/storage`));
}

export async function setWorkloadMounts(
  id: string,
  mounts: import("../generated/openapi").WorkloadMountInput[],
): Promise<import("../generated/openapi").WorkloadStorage> {
  return readJson(
    await request(`/workloads/${id}/storage/mounts`, {
      method: "PUT",
      body: JSON.stringify({ mounts }),
    }),
  );
}

export async function resizeWorkloadMount(
  id: string,
  target: string,
  sizeBytes: number,
): Promise<import("../generated/openapi").WorkloadStorage> {
  return readJson(
    await request(`/workloads/${id}/storage/mounts/size`, {
      method: "PUT",
      body: JSON.stringify({ target, size_bytes: sizeBytes }),
    }),
  );
}

export async function getWorkloadGPUDiagnostics(
  id: string,
): Promise<import("../generated/openapi").WorkloadGPUDiagnostics> {
  return readJson(await request(`/workloads/${id}/diagnostics/gpu`));
}

export async function reapplyWorkloadGPUs(
  id: string,
): Promise<import("../generated/openapi").GPUReapplyResponse> {
  return readJson(
    await request(`/workloads/${id}/gpus/reapply`, { method: "POST" }),
  );
}

export type GuestChannelState = {
  state: "ok" | "not_installed" | "stale" | "unavailable";
  version?: string;
  reason?: string;
};

export type WorkloadGuest = {
  workload_id: string;
  qemu_ga: GuestChannelState;
  nodal_ga: GuestChannelState;
  guest_os?: string | null;
  guest_arch?: string | null;
  ipv4?: string[];
  observed_at: string;
  install?: { linux?: string; windows?: string };
};

export async function getWorkloadGuest(id: string): Promise<WorkloadGuest> {
  return readJson(await request(`/workloads/${id}/guest`));
}

export async function createWorkload(
  body: {
    name: string;
    kind: string;
    image_pin?: string;
    cpus?: number;
    memory_bytes?: number;
    disk_bytes?: number;
    mac?: string;
    pool_id?: string;
    network_id?: string;
    ipv4_mode?: string;
    ipv4_address?: string;
    ipv4_gateway?: string;
    ipv6_mode?: string;
    ipv6_address?: string;
    ipv6_gateway?: string;
    dns?: string[];
    registry_id?: string;
    volume_ids?: string[];
    network_mode?: string;
    env?: { name: string; value?: string }[];
    ports?: { container_port: number; host_port?: number; protocol?: string }[];
    volumes?: {
      volume_id: string;
      container_path: string;
      read_only?: boolean;
    }[];
    args?: string[];
    health?: { http_path?: string; port?: number };
    privileged?: boolean;
    extras?: string[];
    /** false keeps the CodeHold CLI out of this container. */
    codehold_cli?: boolean;
    firmware?: string;
    autostart?: boolean;
    cloud_image_id?: string;
    iso_library_id?: string;
    nocloud?: {
      enable?: boolean;
      hostname?: string;
      username?: string;
      ssh_authorized_keys?: string[];
      user_data?: string;
    };
  },
  idempotencyKey?: string,
): Promise<import("./phase5").Workload> {
  const headers = new Headers();
  if (idempotencyKey) {
    headers.set("Idempotency-Key", idempotencyKey);
  }
  return readJson(
    await request("/workloads", {
      method: "POST",
      headers,
      body: JSON.stringify(body),
    }),
  );
}

export type WorkloadExtra = {
  id: string;
  name: string;
  description: string;
  category: string;
  requires?: string[];
  needs_nesting?: boolean;
  available: boolean;
  unavailable_reason?: string;
  /** Installed from a download rather than the guest's package manager. */
  download?: boolean;
  /** New containers get it unless it is turned off for them. */
  default?: boolean;
  /** Baseline tools go on every new container and are not listed for picking. */
  baseline?: boolean;
};

export async function listWorkloadExtras(imagePin?: string) {
  const suffix = imagePin ? `?image_pin=${encodeURIComponent(imagePin)}` : "";
  return readJson<{ items: WorkloadExtra[] }>(
    await request(`/workload-extras${suffix}`),
  );
}

export async function setupWorkloadExtras(id: string, extras: string[]) {
  return readJson<import("./phase5").Workload>(
    await request(`/workloads/${id}/setup-extras`, {
      method: "POST",
      body: JSON.stringify({ extras }),
    }),
  );
}

export type Registry = {
  id: string;
  name: string;
  url: string;
  insecure?: boolean;
  has_credentials?: boolean;
  status?: string;
};

export async function listRegistries(): Promise<{ items: Registry[] }> {
  return readJson(await request("/registries"));
}

export type StackMember = {
  id: string;
  service_name: string;
  status: string;
  sort_order?: number;
  workload_id?: string | null;
  reason?: string;
  desired?: Record<string, unknown>;
  workload?: {
    id: string;
    name?: string;
    kind?: string;
    status?: string;
    image_pin?: string;
    health?: { status?: string; message?: string };
  };
};

export type Stack = {
  id: string;
  name: string;
  status: string;
  created_at?: string;
  updated_at?: string;
  has_source_compose?: boolean;
  members?: StackMember[];
  desired?: Record<string, unknown>;
};

export async function listStacks(
  withMembers = false,
): Promise<{ items: Stack[] }> {
  return readJson(
    await request(withMembers ? "/stacks?members=true" : "/stacks"),
  );
}

/** createOCIGroup makes an empty container group. */
export async function createOCIGroup(name: string): Promise<Stack> {
  return readJson(
    await request("/stacks", {
      method: "POST",
      body: JSON.stringify({ name }),
    }),
  );
}

/** addToOCIGroup puts an existing OCI container into a group, moving it out of any other. */
export async function addToOCIGroup(
  groupId: string,
  workloadId: string,
): Promise<Stack> {
  return readJson(
    await request(`/stacks/${encodeURIComponent(groupId)}/members`, {
      method: "POST",
      body: JSON.stringify({ workload_id: workloadId }),
    }),
  );
}

/** removeFromOCIGroup takes a container out of its group; the container keeps running. */
export async function removeFromOCIGroup(
  groupId: string,
  memberId: string,
): Promise<Stack> {
  return readJson(
    await request(
      `/stacks/${encodeURIComponent(groupId)}/members/${encodeURIComponent(memberId)}`,
      { method: "DELETE" },
    ),
  );
}

/** ociGroupPower starts, stops or restarts every container in a group. */
export async function ociGroupPower(
  groupId: string,
  action: "start" | "stop" | "restart",
): Promise<{
  failed: number;
  results: { workload_id: string; name: string; ok: boolean; error?: string }[];
}> {
  return readJson(
    await request(`/stacks/${encodeURIComponent(groupId)}/power`, {
      method: "POST",
      body: JSON.stringify({ action }),
    }),
  );
}

export type OCIConfig = {
  image_pin?: string;
  registry_id?: string;
  env?: { name: string; value?: string }[];
  ports?: { container_port: number; host_port?: number; protocol?: string }[];
  volumes?: {
    volume_id: string;
    container_path: string;
    read_only?: boolean;
  }[];
  command?: string[];
  health?: { http_path?: string; port?: number };
  privileged?: boolean;
  cpus?: number;
  memory_bytes?: number;
  network_id?: string;
  network_mode?: "none" | "bridge" | "host";
  ipv4_mode?: "dhcp" | "static";
  ipv4_address?: string;
  ipv4_gateway?: string;
  dns?: string[];
};

/** updateOCIConfig changes an existing OCI container; a running one restarts on the new settings. */
export async function updateOCIConfig(
  id: string,
  body: OCIConfig,
): Promise<
  import("./phase5").Workload & {
    applied_status?: string;
    applied_message?: string;
  }
> {
  return readJson(
    await request(`/workloads/${encodeURIComponent(id)}/oci`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function getStack(id: string): Promise<Stack> {
  return readJson(await request(`/stacks/${id}`));
}

export async function importStack(body: {
  name: string;
  compose: string;
  pool_id?: string;
  network_id?: string;
  registry_id?: string;
  apply?: boolean;
}): Promise<Stack> {
  return readJson(
    await request("/stacks/import", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function renameStack(id: string, name: string): Promise<Stack> {
  return readJson(
    await request(`/stacks/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ name }),
    }),
  );
}

/** deleteStack removes a stack; with deleteWorkloads its containers go too. */
export async function deleteStack(
  id: string,
  deleteWorkloads: boolean,
): Promise<void> {
  const res = await request(
    `/stacks/${encodeURIComponent(id)}${deleteWorkloads ? "?delete_workloads=true" : ""}`,
    { method: "DELETE" },
  );
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
}

export async function applyStack(id: string): Promise<Stack> {
  return readJson(
    await request(`/stacks/${id}/apply`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function patchStackMember(
  stackId: string,
  memberId: string,
  body: {
    name?: string;
    image_pin?: string;
    env?: { name: string; value?: string }[];
    privileged?: boolean;
    cpus?: number;
    memory_bytes?: number;
  },
): Promise<Stack> {
  return readJson(
    await request(`/stacks/${stackId}/members/${memberId}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export async function getWorkloadLogs(
  id: string,
  lines = 200,
): Promise<{
  status: string;
  unit: string;
  lines: string[];
  message?: string;
}> {
  return readJson(await request(`/workloads/${id}/logs?lines=${lines}`));
}

export async function patchWorkload(
  id: string,
  body: {
    network_id?: string;
    cpus?: number;
    memory_bytes?: number;
    disk_bytes?: number;
    desired_power?: string;
    autostart?: boolean;
    firmware?: string;
    name?: string;
    ipv4_mode?: string;
    ipv4_address?: string;
    ipv4_gateway?: string;
    ipv6_mode?: string;
    ipv6_address?: string;
    ipv6_gateway?: string;
    dns?: string[];
    mac?: string;
    restart_after_save?: boolean;
    expand_filesystem?: boolean;
    tun?: boolean;
  },
): Promise<import("./phase5").Workload> {
  return readJson(
    await request(`/workloads/${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export async function createTerminalSession(
  kind: "node" | "workload" | "docker" | "gameserver",
  id: string,
  cwd = "/",
): Promise<import("./phase6").IOSession> {
  if (kind === "gameserver") {
    return readJson(
      await request(
        `/game-servers/${encodeURIComponent(id)}/terminal/sessions`,
        {
          method: "POST",
          body: JSON.stringify({ cwd }),
        },
      ),
    );
  }
  if (kind === "docker") {
    const slash = id.indexOf("/");
    const machine = slash >= 0 ? id.slice(0, slash) : id;
    const container = slash >= 0 ? id.slice(slash + 1) : "";
    return readJson(
      await request(
        `/docker/machines/${encodeURIComponent(machine)}/containers/${encodeURIComponent(container)}/terminal/sessions`,
        {
          method: "POST",
          body: JSON.stringify({ cwd }),
        },
      ),
    );
  }
  const prefix = kind === "node" ? "nodes" : "workloads";
  return readJson(
    await request(`/${prefix}/${id}/terminal/sessions`, {
      method: "POST",
      body: JSON.stringify({ cwd }),
    }),
  );
}

export async function listIOSessions(): Promise<{
  items: import("./phase6").IOSession[];
}> {
  return readJson(await request("/io/sessions"));
}

export async function listFiles(
  kind: "node" | "workload",
  id: string,
  path = "/",
): Promise<import("./phase6").FileList> {
  const prefix = kind === "node" ? "nodes" : "workloads";
  return readJson(
    await request(`/${prefix}/${id}/files?path=${encodeURIComponent(path)}`),
  );
}

export async function statFile(
  kind: "node" | "workload",
  id: string,
  path: string,
): Promise<import("./phase6").FileEntry> {
  const prefix = kind === "node" ? "nodes" : "workloads";
  return readJson(
    await request(
      `/${prefix}/${id}/files/stat?path=${encodeURIComponent(path)}`,
    ),
  );
}

export async function readFileContent(
  kind: "node" | "workload",
  id: string,
  path: string,
): Promise<import("./phase6").FileContent> {
  const prefix = kind === "node" ? "nodes" : "workloads";
  return readJson(
    await request(
      `/${prefix}/${id}/files/content?path=${encodeURIComponent(path)}`,
    ),
  );
}

async function mutateFile(
  kind: "node" | "workload",
  id: string,
  action: "mkdir" | "delete" | "move" | "copy" | "chmod" | "chown",
  body: import("./phase6").FileMutation,
): Promise<void> {
  const prefix = kind === "node" ? "nodes" : "workloads";
  await readJson(
    await request(`/${prefix}/${id}/files/${action}`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function mkdirFile(
  kind: "node" | "workload",
  id: string,
  path: string,
): Promise<void> {
  await mutateFile(kind, id, "mkdir", { path });
}

export async function deleteFile(
  kind: "node" | "workload",
  id: string,
  path: string,
  expectedMtime?: string,
): Promise<void> {
  await mutateFile(kind, id, "delete", { path, expected_mtime: expectedMtime });
}

export async function moveFile(
  kind: "node" | "workload",
  id: string,
  path: string,
  destPath: string,
): Promise<void> {
  await mutateFile(kind, id, "move", { path, dest_path: destPath });
}

export async function copyFile(
  kind: "node" | "workload",
  id: string,
  path: string,
  destPath: string,
): Promise<void> {
  await mutateFile(kind, id, "copy", { path, dest_path: destPath });
}

export async function chmodFile(
  kind: "node" | "workload",
  id: string,
  path: string,
  mode: number,
): Promise<void> {
  await mutateFile(kind, id, "chmod", { path, mode });
}

export async function chownFile(
  kind: "node" | "workload",
  id: string,
  path: string,
  uid: number,
  gid: number,
): Promise<void> {
  await mutateFile(kind, id, "chown", { path, uid, gid });
}

export type UploadProgress = { loaded: number; total: number };

export async function uploadFile(
  kind: "node" | "workload",
  id: string,
  path: string,
  file: File,
  opts?: {
    expectedMtime?: string;
    signal?: AbortSignal;
    onProgress?: (p: UploadProgress) => void;
  },
): Promise<void> {
  const prefix = kind === "node" ? "nodes" : "workloads";
  const data = new FormData();
  data.append("path", path);
  data.append("file", file);
  if (opts?.expectedMtime) {
    data.append("expected_mtime", opts.expectedMtime);
  }
  await new Promise<void>((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", `/api/v1/${prefix}/${id}/files/upload`);
    xhr.withCredentials = true;
    xhr.upload.onprogress = (ev) => {
      opts?.onProgress?.({ loaded: ev.loaded, total: ev.total || file.size });
    };
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve();
        return;
      }
      let message = `Request failed (${xhr.status})`;
      try {
        const parsed = JSON.parse(xhr.responseText) as { error?: string };
        if (parsed.error) {
          message = parsed.error;
        }
      } catch {
        // not JSON
      }
      reject(new ApiError(xhr.status, message));
    };
    xhr.onerror = () => reject(new ApiError(0, "Upload failed"));
    xhr.onabort = () => reject(new ApiError(0, "Upload cancelled"));
    if (opts?.signal) {
      if (opts.signal.aborted) {
        xhr.abort();
        return;
      }
      opts.signal.addEventListener("abort", () => xhr.abort(), { once: true });
    }
    xhr.send(data);
  });
}

export async function downloadFile(
  kind: "node" | "workload",
  id: string,
  path: string,
  filename: string,
): Promise<void> {
  const prefix = kind === "node" ? "nodes" : "workloads";
  const res = await fetch(
    `/api/v1/${prefix}/${id}/files/download?path=${encodeURIComponent(path)}`,
    {
      credentials: "include",
    },
  );
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
  const blob = await res.blob();
  const href = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = href;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(href);
}

export async function createConsoleSession(
  id: string,
  mode: "serial" | "vnc",
): Promise<import("./phase6").IOSession> {
  return readJson(
    await request(`/workloads/${id}/console/sessions`, {
      method: "POST",
      body: JSON.stringify({ mode }),
    }),
  );
}

export async function migrateWorkload(
  id: string,
  body: { dest_node_id: string; mode?: "live" | "offline" },
): Promise<{
  id?: string;
  state?: string;
  reason?: string;
  dest_node_id?: string;
  source_running?: boolean;
  dest_running?: boolean;
  epoch?: number;
}> {
  return readJson(
    await request(`/workloads/${id}/migrate`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function bulkDeleteWorkloads(
  ids: string[],
): Promise<import("../generated/openapi").BulkDeleteWorkloadsResponse> {
  return readJson(
    await request("/workloads/bulk-delete", {
      method: "POST",
      body: JSON.stringify({ ids }),
    }),
  );
}

export async function workloadAction(
  id: string,
  action: "start" | "stop" | "restart" | "delete" | "clone" | "force-stop",
  body?: { name?: string },
  confirm?: string,
): Promise<import("./phase5").Workload> {
  const headers = new Headers();
  if (confirm) {
    headers.set("X-Nodal-Confirm", confirm);
  }
  return readJson(
    await request(`/workloads/${id}/${action}`, {
      method: "POST",
      headers,
      body: JSON.stringify(body ?? {}),
    }),
  );
}

export async function getCerts(): Promise<
  import("../generated/openapi").CertificateStatus
> {
  return readJson(await request("/certs"));
}

export async function generateCert(
  body: import("../generated/openapi").GenerateCertRequest,
  confirm = "enable-tls",
): Promise<import("../generated/openapi").CertificateStatus> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", confirm);
  return readJson(
    await request("/certs/generate", {
      method: "POST",
      headers,
      body: JSON.stringify(body),
    }),
  );
}

export async function importCert(
  body: import("../generated/openapi").ImportCertRequest,
  confirm = "enable-tls",
): Promise<import("../generated/openapi").CertificateStatus> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", confirm);
  return readJson(
    await request("/certs/import", {
      method: "POST",
      headers,
      body: JSON.stringify(body),
    }),
  );
}

export async function acmeCert(
  body: import("../generated/openapi").AcmeCertRequest,
  confirm = "enable-tls",
): Promise<import("../generated/openapi").CertificateStatus> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", confirm);
  return readJson(
    await request("/certs/acme", {
      method: "POST",
      headers,
      body: JSON.stringify(body),
    }),
  );
}

export async function listWorkloadSnapshots(
  id: string,
): Promise<import("../generated/openapi").SnapshotListResponse> {
  return readJson(await request(`/workloads/${id}/snapshots`));
}

export async function createWorkloadSnapshot(
  id: string,
  body: import("../generated/openapi").CreateSnapshotRequest,
): Promise<import("../generated/openapi").Snapshot> {
  return readJson(
    await request(`/workloads/${id}/snapshots`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function rollbackSnapshot(
  id: string,
  confirm = "rollback",
): Promise<import("../generated/openapi").Snapshot> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", confirm);
  return readJson(
    await request(`/snapshots/${id}/rollback`, {
      method: "POST",
      headers,
      body: JSON.stringify({}),
    }),
  );
}

export async function flattenWorkloadSnapshots(
  id: string,
  confirm = "flatten",
): Promise<import("../generated/openapi").SnapshotListResponse> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", confirm);
  return readJson(
    await request(`/workloads/${id}/snapshots/flatten`, {
      method: "POST",
      headers,
      body: JSON.stringify({}),
    }),
  );
}

export async function listBackupTargets(): Promise<
  import("../generated/openapi").BackupTargetListResponse
> {
  return readJson(await request("/backups/targets"));
}

export async function createBackupTarget(
  body: import("../generated/openapi").CreateBackupTargetRequest,
): Promise<import("../generated/openapi").BackupTarget> {
  return readJson(
    await request("/backups/targets", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function testBackupTarget(
  id: string,
): Promise<import("../generated/openapi").BackupTarget> {
  return readJson(
    await request(`/backups/targets/${id}/test`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function listBackupPolicies(): Promise<
  import("../generated/openapi").BackupPolicyListResponse
> {
  return readJson(await request("/backups/policies"));
}

export async function createBackupPolicy(
  body: import("../generated/openapi").CreateBackupPolicyRequest,
): Promise<import("../generated/openapi").BackupPolicy> {
  return readJson(
    await request("/backups/policies", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function updateBackupPolicy(
  id: string,
  body: import("../generated/openapi").CreateBackupPolicyRequest,
): Promise<import("../generated/openapi").BackupPolicy> {
  return readJson(
    await request(`/backups/policies/${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export async function deleteBackupPolicy(id: string): Promise<void> {
  const res = await request(`/backups/policies/${id}`, { method: "DELETE" });
  if (res.status === 204) {
    return;
  }
  throw new ApiError(res.status, await readErrorMessage(res));
}

/** deleteBackupPolicyHistory deletes a policy's run history; runs a restore point needs are kept. */
export async function deleteBackupPolicyHistory(
  id: string,
): Promise<{ removed: number; kept: number }> {
  return readJson(
    await request(`/backups/policies/${id}/runs`, { method: "DELETE" }),
  );
}

/** resetBackups clean-slates the backup system; policies, targets and the key stay. */
export async function resetBackups(): Promise<{
  stopped: number;
  legacy_removed: number;
}> {
  return readJson(
    await request("/backups/reset", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "backup-reset" },
      body: JSON.stringify({}),
    }),
  );
}

/** clearBackupPolicyQueue drops a paused policy's queued Run now and the backups its pause stopped. */
export async function clearBackupPolicyQueue(
  id: string,
): Promise<{ cleared: number }> {
  return readJson(
    await request(`/backups/policies/${id}/queue/clear`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function runBackupPolicy(
  id: string,
): Promise<import("../generated/openapi").BackupRunListResponse> {
  return readJson(
    await request(`/backups/policies/${id}/run`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function listBackupRuns(): Promise<
  import("../generated/openapi").BackupRunListResponse
> {
  return readJson(await request("/backups/runs"));
}

export async function listBackupArtifacts(): Promise<
  import("../generated/openapi").BackupArtifactListResponse
> {
  return readJson(await request("/backups/artifacts"));
}

export async function getBackupWorkspace(): Promise<
  import("../generated/openapi").BackupWorkspace
> {
  return readJson(await request("/backups/workspace"));
}

export async function getBackupStorage(): Promise<
  import("../generated/openapi").BackupStorageReport
> {
  return readJson(await request("/backups/storage"));
}

export async function runBackupMaintenance(): Promise<
  import("../generated/openapi").BackupMaintenanceResponse
> {
  return readJson(
    await request("/backups/workspace/maintenance", {
      method: "POST",
      body: "{}",
    }),
  );
}

export async function relocateBackupRepository(
  body: import("../generated/openapi").BackupRelocateRequest,
): Promise<import("../generated/openapi").BackupRelocateResponse> {
  return readJson(
    await request("/backups/workspace/relocate", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

/** deleteBackupArtifact deletes one backup; forget removes the record even when its data cannot be reached. */
export async function deleteBackupArtifact(
  id: string,
  forget = false,
): Promise<void> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "delete-backup");
  const res = await request(
    `/backups/artifacts/${encodeURIComponent(id)}${forget ? "?forget=true" : ""}`,
    { method: "DELETE", headers },
  );
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
}

/** purgeDeletedWorkloadBackups deletes every backup whose workload no longer exists. */
export async function purgeDeletedWorkloadBackups(): Promise<{
  deleted?: number;
  data_unreachable?: number;
  protected_kept?: number;
}> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "delete-backup");
  return readJson(
    await request("/backups/deleted-workloads/purge", {
      method: "POST",
      headers,
      body: "{}",
    }),
  );
}

/** deleteBackupTargetWithBackups deletes a target and every backup on it. */
export async function deleteBackupTargetWithBackups(id: string): Promise<void> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "delete-backup");
  const res = await request(
    `/backups/targets/${encodeURIComponent(id)}?delete_backups=true`,
    { method: "DELETE", headers },
  );
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
}

export async function listBackupLocations(): Promise<
  import("../generated/openapi").BackupLocationListResponse
> {
  return readJson(await request("/backups/locations"));
}

export async function exportBackupKey(): Promise<
  import("../generated/openapi").BackupKeyExportResponse
> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "export-backup-key");
  return readJson(
    await request("/backups/key/export", {
      method: "POST",
      headers,
      body: "{}",
    }),
  );
}

export async function wipeBackupTarget(
  id: string,
  confirmName: string,
): Promise<import("../generated/openapi").BackupWipeResponse> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "wipe-target");
  return readJson(
    await request(`/backups/targets/${encodeURIComponent(id)}/wipe`, {
      method: "POST",
      headers,
      body: JSON.stringify({ confirm_name: confirmName }),
    }),
  );
}

export async function runBackupVerify(): Promise<
  import("../generated/openapi").BackupVerifyResponse
> {
  return readJson(
    await request("/backups/workspace/verify", { method: "POST", body: "{}" }),
  );
}

export async function protectBackupArtifact(
  id: string,
  protectedFlag: boolean,
): Promise<import("../generated/openapi").BackupProtectResponse> {
  return readJson(
    await request(`/backups/artifacts/${encodeURIComponent(id)}/protect`, {
      method: "POST",
      body: JSON.stringify({ protected: protectedFlag }),
    }),
  );
}

export async function getBackupTargetUsage(
  id: string,
): Promise<import("../generated/openapi").BackupTargetUsageResponse> {
  return readJson(
    await request(`/backups/targets/${encodeURIComponent(id)}/usage`),
  );
}

export async function listWorkloadBackupFiles(
  id: string,
  path: string,
): Promise<import("../generated/openapi").WorkloadFileListing> {
  return readJson(
    await request(
      `/workloads/${encodeURIComponent(id)}/backup-files?path=${encodeURIComponent(path)}`,
    ),
  );
}

export async function getWorkloadBackupRules(
  id: string,
): Promise<import("../generated/openapi").WorkloadBackupRules> {
  return readJson(
    await request(`/workloads/${encodeURIComponent(id)}/backup-rules`),
  );
}

export async function putWorkloadBackupRules(
  id: string,
  rules: { skip: string[]; keep: string[] },
): Promise<import("../generated/openapi").WorkloadBackupRules> {
  return readJson(
    await request(`/workloads/${encodeURIComponent(id)}/backup-rules`, {
      method: "PUT",
      body: JSON.stringify(rules),
    }),
  );
}

/** deleteWorkloadBackups deletes every backup of a workload, here and offsite. */
export async function deleteWorkloadBackups(
  id: string,
  includeProtected = false,
): Promise<{
  deleted?: number;
  data_unreachable?: number;
  protected_kept?: number;
  failed?: number;
}> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", "delete-backup");
  const q = includeProtected ? "?include_protected=true" : "";
  return readJson(
    await request(`/backups/workloads/${encodeURIComponent(id)}/delete${q}`, {
      method: "POST",
      headers,
    }),
  );
}

export async function getLiveUpdates(): Promise<
  import("../generated/openapi").LiveUpdateStatus
> {
  return readJson(await request("/live-updates"));
}

/** uploadLiveUpdateBundle queues a signed bundle; the host verifies it first. */
export async function uploadLiveUpdateBundle(
  file: Blob,
): Promise<import("../generated/openapi").LiveUpdateQueued> {
  const headers = new Headers({ "Content-Type": "application/octet-stream" });
  return readJson(
    await request("/live-updates/bundles", {
      method: "POST",
      body: file,
      headers,
    }),
  );
}

export async function rollbackLiveUpdate(): Promise<{ requested?: boolean }> {
  return readJson(await request("/live-updates/rollback", { method: "POST" }));
}

export async function getPlatformBackup(): Promise<
  import("../generated/openapi").PlatformBackupStatus
> {
  return readJson(await request("/platform-backup"));
}

export async function updatePlatformBackup(
  body: import("../generated/openapi").PlatformBackupUpdate,
): Promise<import("../generated/openapi").PlatformBackupStatus> {
  return readJson(
    await request("/platform-backup", {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export async function runPlatformBackup(): Promise<
  import("../generated/openapi").PlatformBackupStatus
> {
  return readJson(await request("/platform-backup/run", { method: "POST" }));
}

export async function verifyPlatformBackup(
  deep: boolean,
): Promise<import("../generated/openapi").PlatformBackupStatus> {
  return readJson(
    await request("/platform-backup/verify", {
      method: "POST",
      body: JSON.stringify({ deep }),
    }),
  );
}

export async function rotatePlatformBackupKey(
  password: string,
): Promise<import("../generated/openapi").PlatformBackupStatus> {
  return readJson(
    await request("/platform-backup/rotate", {
      method: "POST",
      body: JSON.stringify({ password }),
    }),
  );
}

export async function getRecovery(): Promise<
  import("../generated/openapi").RecoveryWorkloads
> {
  return readJson(await request("/recovery"));
}

export async function restoreRecoveredWorkload(
  id: string,
  approvals: import("../generated/openapi").RecoveryApprovals = {},
): Promise<import("../generated/openapi").RecoveryWorkloads> {
  return readJson(
    await request(`/recovery/workloads/${encodeURIComponent(id)}/restore`, {
      method: "POST",
      body: JSON.stringify(approvals),
    }),
  );
}

export async function listBackupWorkloadOptions(): Promise<
  import("../generated/openapi").BackupWorkloadOptionsList
> {
  return readJson(await request("/backups/workload-options"));
}

export async function setBackupWorkloadOptions(
  id: string,
  body: import("../generated/openapi").BackupWorkloadOptions,
): Promise<import("../generated/openapi").BackupWorkloadOptions> {
  return readJson(
    await request(`/backups/workload-options/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function listBackupGitHolds(): Promise<
  import("../generated/openapi").BackupGitHoldListResponse
> {
  return readJson(await request("/backups/git-holds"));
}

export async function resolveBackupGitHold(
  workloadId: string,
  action: "retry" | "save",
): Promise<import("../generated/openapi").BackupGitHoldResult> {
  return readJson(
    await request(`/backups/git-holds/${encodeURIComponent(workloadId)}`, {
      method: "POST",
      body: JSON.stringify({ action }),
    }),
  );
}

export async function patchBackupWorkspace(
  body: import("../generated/openapi").BackupWorkspace,
): Promise<import("../generated/openapi").BackupWorkspace> {
  return readJson(
    await request("/backups/workspace", {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export async function listBackupRestorePoints(): Promise<
  import("../generated/openapi").BackupRestorePointListResponse
> {
  return readJson(await request("/backups/restore-points"));
}

export async function previewBackupScope(
  body: import("../generated/openapi").BackupScopePreviewRequest,
): Promise<import("../generated/openapi").BackupScopePreviewResponse> {
  return readJson(
    await request("/backups/scope-preview", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function runBackup(
  body: import("../generated/openapi").RunBackupRequest,
): Promise<import("../generated/openapi").BackupRun> {
  return readJson(
    await request("/backups/run", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function restoreBackupArtifact(
  id: string,
  body: import("../generated/openapi").RestoreBackupRequest,
): Promise<import("../generated/openapi").BackupRun> {
  const headers = new Headers();
  if (body.mode === "replace") {
    headers.set("X-Nodal-Confirm", "restore");
  }
  return readJson(
    await request(`/backups/artifacts/${id}/restore`, {
      method: "POST",
      headers,
      body: JSON.stringify(body),
    }),
  );
}

export async function exportBackupDR(): Promise<
  import("../generated/openapi").DRExportResponse
> {
  return readJson(await request("/backups/dr-export"));
}

export async function verifyBackupArtifact(
  id: string,
  body: import("../generated/openapi").VerifyBackupRequest,
): Promise<import("../generated/openapi").BackupArtifact> {
  return readJson(
    await request(`/backups/artifacts/${id}/verify`, {
      method: "POST",
      body: JSON.stringify(body ?? {}),
    }),
  );
}

export async function restoreBackupFile(
  id: string,
  body: import("../generated/openapi").RestoreBackupFileRequest,
): Promise<import("../generated/openapi").RestoreBackupFileResponse> {
  return readJson(
    await request(`/backups/artifacts/${id}/restore-file`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function getUpdates(): Promise<
  import("../generated/openapi").UpdateStatus
> {
  return readJson(await request("/updates"));
}

export async function checkUpdates(): Promise<
  import("../generated/openapi").UpdatePreview
> {
  return readJson(
    await request("/updates/check", {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function preflightUpdates(): Promise<
  import("../generated/openapi").UpdatePreflight
> {
  return readJson(
    await request("/updates/preflight", {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function checkpointUpdates(): Promise<
  import("../generated/openapi").UpdateCheckpoint
> {
  return readJson(
    await request("/updates/checkpoint", {
      method: "POST",
      body: JSON.stringify({}),
    }),
  );
}

export async function applyUpdates(
  confirm = "apply-update",
): Promise<import("../generated/openapi").UpdateOperation> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", confirm);
  return readJson(
    await request("/updates/apply", {
      method: "POST",
      headers,
      body: JSON.stringify({}),
    }),
  );
}

export async function enableUpdateRepository(
  confirm = "enable-repository",
): Promise<import("../generated/openapi").UpdateOperation> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", confirm);
  return readJson(
    await request("/updates/repository", {
      method: "POST",
      headers,
      body: JSON.stringify({}),
    }),
  );
}

export async function rollbackUpdates(
  confirm = "rollback-update",
): Promise<import("../generated/openapi").UpdateOperation> {
  const headers = new Headers();
  headers.set("X-Nodal-Confirm", confirm);
  return readJson(
    await request("/updates/rollback", {
      method: "POST",
      headers,
      body: JSON.stringify({}),
    }),
  );
}

export async function verifyMfa(
  body: import("../generated/openapi").MFAVerifyRequest,
) {
  return readJson<MeResponse>(
    await request("/auth/mfa/verify", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

// ---- Account self-service ----

export async function getMyProfile(): Promise<
  import("../generated/openapi").AccountProfile
> {
  return readJson(await request("/me/profile"));
}

export async function patchMyProfile(
  body: import("../generated/openapi").AccountProfilePatch,
): Promise<import("../generated/openapi").AccountProfile> {
  return readJson(
    await request("/me/profile", {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export async function changeMyPassword(
  body: import("../generated/openapi").PasswordChangeRequest,
): Promise<void> {
  const res = await request("/me/password", {
    method: "POST",
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    await readJson(res);
  }
}

export async function signOutOtherSessions(): Promise<void> {
  const res = await request("/me/sessions/revoke-others", {
    method: "POST",
    body: "{}",
  });
  if (!res.ok) {
    await readJson(res);
  }
}

export async function putMyAvatar(
  image: Blob,
): Promise<import("../generated/openapi").AccountProfile> {
  return readJson(
    await request("/me/avatar", {
      method: "PUT",
      body: image,
      headers: { "Content-Type": image.type || "image/png" },
    }),
  );
}

export async function deleteMyAvatar(): Promise<void> {
  const res = await request("/me/avatar", { method: "DELETE" });
  if (!res.ok) {
    await readJson(res);
  }
}

/** avatarURL is a user's picture, versioned so a new upload shows at once. */
export function avatarURL(userID: string, updatedAt?: string): string | null {
  return updatedAt
    ? `${API_PREFIX}/users/${encodeURIComponent(userID)}/avatar?v=${encodeURIComponent(updatedAt)}`
    : null;
}

export async function disableMyMfa(
  body: import("../generated/openapi").MFADisableRequest,
): Promise<void> {
  const res = await request("/me/mfa/disable", {
    method: "POST",
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    await readJson(res);
  }
}

export async function getMyIP(): Promise<
  import("../generated/openapi").ClientIPInfo
> {
  return readJson(await request("/me/ip"));
}

export async function getMyAllowlist(): Promise<
  import("../generated/openapi").IPAllowlist
> {
  return readJson(await request("/me/ip-allowlist"));
}

export async function putMyAllowlist(
  body: import("../generated/openapi").IPAllowlistInput,
): Promise<import("../generated/openapi").IPAllowlist> {
  return readJson(
    await request("/me/ip-allowlist", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function getUserAllowlist(
  id: string,
): Promise<import("../generated/openapi").IPAllowlist> {
  return readJson(
    await request(`/users/${encodeURIComponent(id)}/ip-allowlist`),
  );
}

export async function putUserAllowlist(
  id: string,
  body: import("../generated/openapi").IPAllowlistInput,
): Promise<import("../generated/openapi").IPAllowlist> {
  return readJson(
    await request(`/users/${encodeURIComponent(id)}/ip-allowlist`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function unlockUser(id: string): Promise<void> {
  const res = await request(`/users/${encodeURIComponent(id)}/unlock`, {
    method: "POST",
    body: "{}",
  });
  if (!res.ok) {
    await readJson(res);
  }
}

export async function resetUserMfa(id: string): Promise<void> {
  const res = await request(`/users/${encodeURIComponent(id)}/mfa/reset`, {
    method: "POST",
    body: "{}",
    headers: { "X-Nodal-Confirm": "reset-mfa" },
  });
  if (!res.ok) {
    await readJson(res);
  }
}

export async function getTrustedProxies(): Promise<
  import("../generated/openapi").TrustedProxies
> {
  return readJson(await request("/settings/trusted-proxies"));
}

export async function putTrustedProxies(
  body: import("../generated/openapi").TrustedProxiesInput,
): Promise<import("../generated/openapi").TrustedProxies> {
  return readJson(
    await request("/settings/trusted-proxies", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function getMfa() {
  return readJson<import("../generated/openapi").MFAStatus>(
    await request("/mfa"),
  );
}

export async function enrollMfa() {
  return readJson<import("../generated/openapi").MFAEnrollResponse>(
    await request("/mfa/enroll", { method: "POST", body: JSON.stringify({}) }),
  );
}

export async function confirmMfa(code: string) {
  return readJson<import("../generated/openapi").MFAStatus>(
    await request("/mfa/confirm", {
      method: "POST",
      body: JSON.stringify({ code }),
    }),
  );
}

export async function listAudit(limit?: number) {
  return readJson<import("../generated/openapi").AuditListResponse>(
    await request(
      limit ? `/audit?limit=${encodeURIComponent(String(limit))}` : "/audit",
    ),
  );
}

export type APITokenItem = {
  id: string;
  name: string;
  prefix: string;
  user_id: string;
  username?: string;
  user_kind?: string;
  permissions?: string[];
  created_at?: string;
  expires_at?: string;
  expired?: boolean;
  revoked_at?: string;
  last_used_at?: string;
  disabled?: boolean;
  preset?: string;
};

export type CreatedAPIToken = {
  id: string;
  prefix: string;
  token: string;
  name?: string;
  permissions?: string[];
  expires_at?: string;
  preset?: string;
};

export async function listAPITokens(includeRevoked = false) {
  const suffix = includeRevoked ? "?include_revoked=1" : "";
  return readJson<{ items: APITokenItem[] }>(await request(`/tokens${suffix}`));
}

export async function createAPIToken(body: {
  name: string;
  permissions?: string[];
  preset?: string;
  ttl_hours?: number;
}): Promise<CreatedAPIToken> {
  return readJson<CreatedAPIToken>(
    await request("/tokens", { method: "POST", body: JSON.stringify(body) }),
  );
}

export async function revokeAPIToken(id: string): Promise<void> {
  const res = await request("/tokens/revoke", {
    method: "POST",
    body: JSON.stringify({ id }),
  });
  if (res.status === 204) {
    return;
  }
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
}

export async function deleteAPIToken(id: string): Promise<void> {
  const res = await request(`/tokens/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
  if (!res.ok && res.status !== 204) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
}

export async function rollAPIToken(
  id: string,
): Promise<{ id: string; token: string; prefix: string }> {
  return readJson(
    await request(`/tokens/${encodeURIComponent(id)}/roll`, { method: "POST" }),
  );
}

export async function updateAPIToken(
  id: string,
  body: { name?: string; ttl_hours?: number },
): Promise<APITokenItem> {
  return readJson(
    await request(`/tokens/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

export type TokenUsageItem = {
  ip: string;
  first_at: string;
  last_at: string;
  count: number;
};

export async function getAPITokenUsage(
  id: string,
): Promise<{ items: TokenUsageItem[] }> {
  return readJson(await request(`/tokens/${encodeURIComponent(id)}/usage`));
}

export type ServicePrincipalItem = {
  id: string;
  name: string;
  user_id: string;
  kind?: string;
};

/** A place a service account is still associated; blocking ones stop a normal delete. */
export type ServicePrincipalReference = {
  kind: "token" | "group" | "role" | string;
  id: string;
  label: string;
  blocking: boolean;
};

export async function getServicePrincipalReferences(id: string) {
  return readJson<{
    id: string;
    name: string;
    references: ServicePrincipalReference[];
    can_force: boolean;
  }>(await request(`/service-principals/${encodeURIComponent(id)}/references`));
}

/**
 * deleteServicePrincipal deletes a service account. While it still has
 * live tokens or group memberships the server answers 409 with them in
 * ApiError.body.references; force (SuperAdmin only) deletes anyway and
 * removes every reference.
 */
export async function deleteServicePrincipal(
  id: string,
  force = false,
): Promise<void> {
  const res = await request(
    `/service-principals/${encodeURIComponent(id)}${force ? "?force=true" : ""}`,
    { method: "DELETE" },
  );
  if (res.status === 409) {
    // readJson throws with the body, so the caller gets the references.
    await readJson(res);
  }
  return noContent(res);
}

export async function listServicePrincipals() {
  return readJson<{ items: ServicePrincipalItem[] }>(
    await request("/service-principals"),
  );
}

export async function createServicePrincipal(body: {
  name: string;
  permissions?: string[];
  preset?: string;
  ttl_hours?: number;
}) {
  return readJson<
    ServicePrincipalItem & {
      token: string;
      permissions?: string[];
      expires_at?: string;
      preset?: string;
    }
  >(
    await request("/service-principals", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function listGroups() {
  return readJson<import("../generated/openapi").GroupListResponse>(
    await request("/groups"),
  );
}

export async function createGroup(name: string) {
  return readJson<import("../generated/openapi").Group>(
    await request("/groups", {
      method: "POST",
      body: JSON.stringify({ name }),
    }),
  );
}

export async function addGroupMember(id: string, userId: string) {
  return readJson(
    await request(`/groups/${id}/members`, {
      method: "POST",
      body: JSON.stringify({ user_id: userId }),
    }),
  );
}

export async function bindGroupRole(id: string, role: string) {
  return readJson(
    await request(`/groups/${id}/roles`, {
      method: "POST",
      body: JSON.stringify({ role }),
    }),
  );
}

export async function listGpus() {
  return readJson<import("../generated/openapi").GPUListResponse>(
    await request("/gpus"),
  );
}

export async function assignGpu(
  body: import("../generated/openapi").GPUAssignRequest,
) {
  return readJson<import("../generated/openapi").GPUAssignment>(
    await request("/gpus/assign", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function unassignGpu(
  id: string,
): Promise<import("../generated/openapi").GPUUnassignResponse> {
  return readJson(
    await request("/gpus/unassign", {
      method: "POST",
      body: JSON.stringify({ id }),
    }),
  );
}

export type VMTemplate = {
  id: string;
  name: string;
  source_workload_id?: string;
  snapshot_id?: string;
  created_at?: string;
};

export async function listTemplates() {
  return readJson<{ items: VMTemplate[] }>(await request("/templates"));
}

export async function createTemplate(body: {
  workload_id: string;
  name?: string;
}) {
  return readJson<VMTemplate>(
    await request("/templates", { method: "POST", body: JSON.stringify(body) }),
  );
}

export async function deployTemplate(id: string, name?: string) {
  return readJson<import("./phase5").Workload>(
    await request(`/templates/${id}/deploy`, {
      method: "POST",
      body: JSON.stringify({ name }),
    }),
  );
}

export async function importWorkload(body: {
  name?: string;
  library_id: string;
  pool_id?: string;
  network_id: string;
  firmware?: string;
}) {
  return readJson<import("./phase5").Workload>(
    await request("/workloads/import", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function exportWorkload(id: string, displayName?: string) {
  return readJson<{ id: string; kind: string; display_name: string }>(
    await request(`/workloads/${id}/export`, {
      method: "POST",
      body: JSON.stringify({ display_name: displayName }),
    }),
  );
}

export async function listMigrationAdapters() {
  return readJson<{ items: unknown[] }>(await request("/migration/adapters"));
}

export async function listMigrationModes() {
  return readJson<{
    items: unknown[];
    strategies?: unknown[];
    source_safety?: string;
    source_policy?: string;
  }>(await request("/migration/modes"));
}

export async function listMigrationSources() {
  return readJson<{ items: unknown[] }>(await request("/migration/sources"));
}

export async function createMigrationSource(body: Record<string, unknown>) {
  return readJson<Record<string, unknown>>(
    await request("/migration/sources", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function discoverMigrationSource(id: string) {
  return readJson<Record<string, unknown>>(
    await request(`/migration/sources/${id}/discover`, {
      method: "POST",
      body: "{}",
    }),
  );
}

export async function analyzeMigration(body: Record<string, unknown>) {
  return readJson<Record<string, unknown>>(
    await request("/migration/compatibility", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function createMigrationPlan(body: Record<string, unknown>) {
  return readJson<Record<string, unknown>>(
    await request("/migration/plans", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function startMigrationJob(body: Record<string, unknown>) {
  return readJson<Record<string, unknown>>(
    await request("/migration/jobs", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function getMigrationJob(id: string) {
  return readJson<Record<string, unknown>>(
    await request(`/migration/jobs/${id}`),
  );
}

export async function listMigrationJobs() {
  return readJson<{ items: unknown[] }>(await request("/migration/jobs"));
}

export async function cancelMigrationJob(id: string) {
  return readJson<Record<string, unknown>>(
    await request(`/migration/jobs/${id}/cancel`, {
      method: "POST",
      body: "{}",
    }),
  );
}

export async function exportMigration(body: Record<string, unknown>) {
  return readJson<Record<string, unknown>>(
    await request("/migration/export", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function importMigrationDisk(body: Record<string, unknown>) {
  return readJson<Record<string, unknown>>(
    await request("/migration/import/disk", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function importMigrationBundle(body: Record<string, unknown>) {
  return readJson<Record<string, unknown>>(
    await request("/migration/import/bundle", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function retryMigrationJob(id: string) {
  return readJson<Record<string, unknown>>(
    await request(`/migration/jobs/${id}/retry`, {
      method: "POST",
      body: "{}",
    }),
  );
}

export async function getMigrationJobDiagnostics(id: string) {
  return readJson<Record<string, unknown>>(
    await request(`/migration/jobs/${id}/diagnostics`),
  );
}

export async function getWorkloadMigrationDiagnostics(id: string) {
  return readJson<Record<string, unknown>>(
    await request(`/workloads/${id}/migration-diagnostics`),
  );
}

export async function cleanupMigrationJob(id: string) {
  return readJson<Record<string, unknown>>(
    await request(`/migration/jobs/${id}/cleanup`, {
      method: "POST",
      body: "{}",
    }),
  );
}

export type USBDeviceRow = {
  address: string;
  vendor?: string;
  product?: string;
  name?: string;
  claimed_by?: string;
};

export async function listNodeUSB(nodeId: string) {
  return readJson<{ items: USBDeviceRow[] }>(
    await request(`/nodes/${nodeId}/usb`),
  );
}

export async function listNodePCI(nodeId: string) {
  return readJson<{
    items: Array<{
      id: string;
      vendor?: string;
      device?: string;
      class?: string;
      iommu_group?: string;
      claimed_by?: string;
    }>;
  }>(await request(`/nodes/${nodeId}/pci`));
}

export async function attachWorkloadUSB(id: string, address: string) {
  return readJson(
    await request(`/workloads/${id}/usb`, {
      method: "POST",
      body: JSON.stringify({ address }),
    }),
  );
}

export async function attachWorkloadPCI(id: string, pci: string) {
  return readJson(
    await request(`/workloads/${id}/pci`, {
      method: "POST",
      body: JSON.stringify({ pci }),
    }),
  );
}

export type PhysicalDisk = {
  id: string;
  by_id_path?: string;
  kernel_name?: string;
  kernel_path?: string;
  model?: string;
  vendor?: string;
  serial?: string;
  size_bytes?: number;
  transport?: string;
  rotational?: boolean | null;
  removable?: boolean | null;
  partitions?: Array<{
    kernel?: string;
    number?: number;
    size_bytes?: number;
    fs_type?: string;
    label?: string;
    mount_point?: string;
  }>;
  fs_signatures?: string[];
  mounted?: string[];
  swap?: boolean;
  host_disk?: boolean;
  pool_kind?: string;
  pool_name?: string;
  assigned_workload_id?: string;
  assigned_workload_name?: string;
  assigned_running?: boolean;
  existing_data?: boolean;
  eligible?: boolean;
  reasons?: string[];
  display_name?: string;
};

export async function listPhysicalDisks(nodeId?: string) {
  const path = nodeId ? `/nodes/${nodeId}/physical-disks` : "/physical-disks";
  return readJson<{ items: PhysicalDisk[] }>(await request(path));
}

export async function assignPhysicalDisk(body: {
  workload_id: string;
  device_id: string;
  role?: string;
  bus?: string;
  boot?: boolean;
}) {
  return readJson(
    await request("/physical-disks/assign", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function unassignPhysicalDisk(body: {
  workload_id?: string;
  device_id: string;
}) {
  return readJson(
    await request("/physical-disks/unassign", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function attachWorkloadPhysicalDisk(
  id: string,
  body: { device_id: string; role?: string; bus?: string; boot?: boolean },
) {
  return readJson(
    await request(`/workloads/${id}/physical-disks`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function removeWorkloadPhysicalDisk(id: string, deviceId: string) {
  return readJson(
    await request(
      `/workloads/${id}/physical-disks/${encodeURIComponent(deviceId)}/remove`,
      { method: "POST" },
    ),
  );
}

export type ManagedUser = {
  id: string;
  username: string;
  display_name?: string;
  kind?: string;
  roles?: string[];
  status?: string;
  mfa_enabled?: boolean;
  mfa_required?: boolean;
  mfa_status?: string;
  api_token_count?: number;
  created_at?: string;
  last_login_at?: string;
  disabled_at?: string;
  protected?: boolean;
  /** The account that claimed the appliance; only it can manage itself. */
  is_root?: boolean;
  email?: string;
  email_secondary?: string;
  ip_allowlist_on?: boolean;
  avatar_updated_at?: string;
};

export type RoleInfo = {
  name: string;
  title: string;
  summary: string;
  login: boolean;
  immutable: boolean;
  permissions: string[];
  user_count: number;
};

export type SecuritySettings = {
  mfa_required: boolean;
  session_ttl_hours: number;
  lockout_max_failures: number;
  lockout_window_minutes: number;
  lockout_minutes: number;
  recover_admin: string;
};

export async function listManagedUsers(
  opts: {
    q?: string;
    role?: string;
    status?: string;
    sort?: string;
    perPage?: number;
  } = {},
) {
  const params = new URLSearchParams();
  if (opts.q) params.set("q", opts.q);
  if (opts.perPage) params.set("per_page", String(opts.perPage));
  if (opts.role) params.set("role", opts.role);
  if (opts.status) params.set("status", opts.status);
  if (opts.sort) params.set("sort", opts.sort);
  const suffix = params.toString() ? `?${params.toString()}` : "";
  return readJson<{
    items: ManagedUser[];
    total: number;
    page: number;
    per_page: number;
  }>(await request(`/users${suffix}`));
}

export async function createManagedUser(body: {
  username: string;
  password: string;
  display_name?: string;
  role?: string;
}) {
  return readJson<ManagedUser>(
    await request("/users", { method: "POST", body: JSON.stringify(body) }),
  );
}

export async function patchManagedUser(
  id: string,
  body: {
    display_name?: string;
    disabled?: boolean;
    mfa_required?: boolean;
    role?: string;
    username?: string;
    email?: string;
    email_secondary?: string;
  },
  confirm?: string,
) {
  const headers: Record<string, string> = {};
  if (confirm) {
    headers["X-Nodal-Confirm"] = confirm;
  }
  return readJson<ManagedUser>(
    await request(`/users/${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
      headers,
    }),
  );
}

export async function deleteManagedUser(id: string) {
  const res = await request(`/users/${id}`, {
    method: "DELETE",
    headers: { "X-Nodal-Confirm": "delete-user" },
  });
  if (res.status === 204) {
    return;
  }
  throw new ApiError(res.status, await readErrorMessage(res));
}

export async function resetManagedUserPassword(id: string, password: string) {
  const res = await request(`/users/${id}/password`, {
    method: "POST",
    headers: { "X-Nodal-Confirm": "reset-password" },
    body: JSON.stringify({ password }),
  });
  if (res.status === 204) {
    return;
  }
  throw new ApiError(res.status, await readErrorMessage(res));
}

export async function revokeManagedUserSessions(id: string) {
  const res = await request(`/users/${id}/sessions/revoke`, { method: "POST" });
  if (res.status === 204) {
    return;
  }
  throw new ApiError(res.status, await readErrorMessage(res));
}

export async function revokeManagedUserTokens(id: string) {
  const res = await request(`/users/${id}/tokens/revoke`, { method: "POST" });
  if (res.status === 204) {
    return;
  }
  throw new ApiError(res.status, await readErrorMessage(res));
}

export async function listRoles() {
  return readJson<{ items: RoleInfo[]; custom_roles: boolean }>(
    await request("/roles"),
  );
}

export async function getSecuritySettings() {
  return readJson<SecuritySettings>(await request("/settings/security"));
}

export async function patchSecuritySettings(body: { mfa_required: boolean }) {
  return readJson<SecuritySettings>(
    await request("/settings/security", {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  );
}

/**
 * Deletes a configurable resource. The server answers 409 with the reason
 * when something still depends on it.
 */
export async function deleteResource(
  path: string,
  body?: Record<string, unknown>,
): Promise<void> {
  const res = await request(path, {
    method: "DELETE",
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204 || res.ok) {
    return;
  }
  throw new ApiError(res.status, await readErrorMessage(res));
}

export async function createRegistry(
  body: import("../generated/openapi").CreateRegistryRequest,
): Promise<Registry> {
  return readJson(
    await request("/registries", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function listAIProviders(): Promise<
  import("../generated/openapi").AIProviderList
> {
  return readJson(await request("/ai/providers"));
}

export async function createAIProvider(
  body: import("../generated/openapi").AIProviderCreateRequest,
): Promise<import("../generated/openapi").AIProvider> {
  return readJson(
    await request("/ai/providers", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function listNodeGroups(): Promise<
  import("../generated/openapi").NodeGroupListResponse
> {
  return readJson(await request("/node-groups"));
}

export async function createNodeGroup(
  body: import("../generated/openapi").NodeGroupCreateRequest,
): Promise<import("../generated/openapi").NodeGroup> {
  return readJson(
    await request("/node-groups", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

// --- Docker bulk tasks, tunnels and JSON scripts ---

export type OpsJobLine = { at: string; level: string; message: string };
export type OpsJob = {
  id: string;
  kind: string;
  name: string;
  status: "running" | "succeeded" | "failed" | string;
  started_by?: string;
  started_at: string;
  finished_at?: string;
  failed: number;
  valid?: boolean;
  lines?: OpsJobLine[];
};

export type DockerTunnel = {
  machine_id: string;
  machine_name: string;
  unit: string;
  active: boolean;
  state: string;
  sub_state?: string;
  remote_managed: boolean;
  config_path?: string;
  error_count: number;
  /** Errors inside the one-minute status scope; only these are current. */
  current_errors?: number;
  last_error_at?: string;
  health: string;
  reason?: string;
  ingress?: { hostname?: string; path?: string; service: string }[];
  errors?: {
    origin?: string;
    hostname?: string;
    message: string;
    count: number;
    last?: string;
    recent?: number;
  }[];
  links?: {
    origin: string;
    hostnames?: string[];
    container_id: string;
    id: string;
    name: string;
    project?: string;
    state: string;
    health: string;
    errors: number;
    recent_errors?: number;
  }[];
};

export async function getDockerTunnels(
  refresh = false,
): Promise<{ items: DockerTunnel[]; supported: boolean }> {
  return readJson(
    await request(refresh ? "/docker/tunnels?refresh=1" : "/docker/tunnels"),
  );
}

export async function dockerTunnelAction(
  machineId: string,
  unit: string,
  action: "start" | "restart",
  approveHost = false,
): Promise<void> {
  await readJson(
    await request("/docker/tunnels/action", {
      method: "POST",
      body: JSON.stringify({
        machine_id: machineId,
        unit,
        action,
        approve_host: approveHost,
      }),
    }),
  );
}

export async function dockerBulk(body: {
  action: "start-all" | "stop-all" | "restart-all" | "fix";
  machine_id?: string;
  project?: string;
  include_ignored?: boolean;
}): Promise<OpsJob> {
  return readJson(
    await request("/docker/bulk", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

/** sendScript posts a JSON script; a 422 comes back as { valid: false, error }. */
async function sendScript(
  path: string,
  script: unknown,
  dryRun: boolean,
): Promise<Record<string, unknown>> {
  const res = await request(path, {
    method: "POST",
    body: JSON.stringify({ script, dry_run: dryRun }),
  });
  if (res.status === 422) {
    return (await res.json()) as Record<string, unknown>;
  }
  return readJson(res);
}

export async function runDockerScript(
  script: unknown,
  dryRun: boolean,
): Promise<OpsJob & { error?: string }> {
  return (await sendScript("/docker/script", script, dryRun)) as OpsJob & {
    error?: string;
  };
}

export async function getOpsJob(id: string): Promise<OpsJob> {
  return readJson(await request(`/ops/jobs/${encodeURIComponent(id)}`));
}

export async function listOpsJobs(): Promise<{ items: OpsJob[] }> {
  return readJson(await request("/ops/jobs"));
}

export type SavedScript = {
  id: string;
  kind: "docker" | "uptime";
  name: string;
  body: string;
  created_by?: string;
  updated_at?: string;
};

export async function listSavedScripts(
  kind: "docker" | "uptime",
): Promise<{ items: SavedScript[] }> {
  return readJson(await request(`/scripts?kind=${kind}`));
}

export async function saveScript(body: {
  id?: string;
  kind: "docker" | "uptime";
  name: string;
  body: string;
}): Promise<SavedScript> {
  const { id, ...rest } = body;
  return readJson(
    await request(id ? `/scripts/${encodeURIComponent(id)}` : "/scripts", {
      method: id ? "PUT" : "POST",
      body: JSON.stringify(rest),
    }),
  );
}

export async function deleteSavedScript(id: string): Promise<void> {
  await readJson(
    await request(`/scripts/${encodeURIComponent(id)}`, { method: "DELETE" }),
  );
}

// --- Uptime ---

export type UptimeEvent = {
  at: string;
  ok: boolean;
  status_code: number;
  latency_ms: number;
  error?: string;
  action?: string;
};
export type UptimeMonitor = {
  id: string;
  name: string;
  target: string;
  expect_status: string;
  keyword: string;
  containers: { machine_id: string; name: string }[];
  auto_restart: boolean;
  enabled: boolean;
  state: "up" | "down" | "pending" | string;
  last_check_at?: string | null;
  last_ok_at?: string | null;
  last_change_at?: string | null;
  last_status: number;
  last_latency_ms: number;
  last_error: string;
  failures: number;
  last_restart_at?: string | null;
  next_check_at?: string | null;
  events?: UptimeEvent[];
  uptime_percent?: number;
};

export type UptimeMonitorIn = {
  name: string;
  target: string;
  expect_status?: string;
  keyword?: string;
  containers: { machine: string; name: string }[];
  auto_restart: boolean;
  enabled: boolean;
};

export async function listUptimeMonitors(): Promise<{
  items: UptimeMonitor[];
}> {
  return readJson(await request("/uptime/monitors"));
}

export async function saveUptimeMonitor(
  body: UptimeMonitorIn,
  id?: string,
): Promise<UptimeMonitor> {
  return readJson(
    await request(
      id ? `/uptime/monitors/${encodeURIComponent(id)}` : "/uptime/monitors",
      {
        method: id ? "PUT" : "POST",
        body: JSON.stringify(body),
      },
    ),
  );
}

export async function deleteUptimeMonitor(id: string): Promise<void> {
  await readJson(
    await request(`/uptime/monitors/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  );
}

export async function checkUptimeMonitor(
  id: string,
  recover = false,
): Promise<UptimeMonitor> {
  return readJson(
    await request(
      `/uptime/monitors/${encodeURIComponent(id)}/check${recover ? "?recover=true" : ""}`,
      { method: "POST" },
    ),
  );
}

export async function checkAllUptime(): Promise<OpsJob> {
  return readJson(await request("/uptime/check", { method: "POST" }));
}

export type UptimeImportResult = {
  valid: boolean;
  error?: string;
  dry_run?: boolean;
  results?: {
    name: string;
    change: string;
    error?: string;
    check?: {
      ok: boolean;
      status_code: number;
      latency_ms: number;
      error?: string;
    };
  }[];
};

export async function importUptime(
  script: unknown,
  dryRun: boolean,
): Promise<UptimeImportResult> {
  return (await sendScript(
    "/uptime/import",
    script,
    dryRun,
  )) as UptimeImportResult;
}

// --- Cloudflare Tunnel Manager ---

export type CfAccountScope = {
  id: string;
  name: string;
  zones: number;
  tunnels: boolean;
  dns: boolean;
  listed?: boolean;
  problems?: string[];
};
export type CfCredential = {
  id: string;
  name: string;
  account_hint?: string;
  account_owned: boolean;
  token_last4: string;
  status: "active" | "limited" | "invalid" | "error" | string;
  status_reason?: string;
  accounts: CfAccountScope[];
  created_by?: string;
  created_at: string;
  last_verified_at?: string;
  expires_at?: string;
};
export type CfZone = {
  id: string;
  name: string;
  status?: string;
  account?: { id: string; name: string };
};
export type CfAccount = {
  id: string;
  name: string;
  credentials: { id: string; name: string; status: string }[];
  zones: CfZone[] | null;
  problems?: string[];
  /** Whether DNS could be read on the last refresh. */
  dns_access?: "ok" | "partial" | "denied" | "none" | "unknown" | string;
  dns_reason?: string;
  dns_unreadable?: number;
};
export type CfConnector = {
  id: string;
  version: string;
  arch: string;
  run_at?: string;
  conns?: { colo_name: string; origin_ip: string }[];
};
export type CfLocalConnector = {
  machine_id: string;
  machine_name: string;
  unit: string;
  active: boolean;
  managed: boolean;
};
export type CfTunnel = {
  id: string;
  name: string;
  account_tag: string;
  account_name: string;
  status: string;
  config_src: string;
  remote_managed: boolean;
  created_at?: string;
  connectors: CfConnector[];
  route_count: number;
  local: CfLocalConnector[];
  error?: string;
};
export type CfOriginOptions = {
  no_tls_verify?: boolean;
  origin_server_name?: string;
  http_host_header?: string;
  http2_origin?: boolean;
  disable_chunked_encoding?: boolean;
  connect_timeout_seconds?: number;
};
export type CfDNSPlan = {
  action:
    | "create"
    | "ok"
    | "proxy"
    | "retarget"
    | "conflict"
    | "unavailable"
    | string;
  hostname: string;
  current_tunnel?: string;
  reason?: string;
};
export type CfRoute = {
  key: string;
  hostname: string;
  path?: string;
  service: string;
  origin?: { protocol: string; host: string; port: number };
  options: CfOriginOptions;
  enabled: boolean;
  editable: boolean;
  account_id: string;
  account_name: string;
  tunnel_id: string;
  tunnel_name: string;
  tunnel_status: string;
  zone_id?: string;
  zone_name?: string;
  dns?: CfDNSPlan;
  workload?: { id: string; name: string; current_ip?: string; linked: boolean };
  ip_changed?: boolean;
};
export type CfDNSEntry = {
  zone_id: string;
  zone_name: string;
  account_id: string;
  account_name: string;
  record: {
    id: string;
    name: string;
    type: string;
    content: string;
    proxied: boolean;
    comment?: string;
  };
  tunnel_id: string;
  tunnel_name?: string;
  status: "routed" | "no-route" | "unknown-tunnel" | string;
  managed: boolean;
};
export type CfInventory = {
  fetched_at: string;
  refreshing: boolean;
  accounts: CfAccount[] | null;
  tunnels: CfTunnel[] | null;
  routes: CfRoute[] | null;
  dns: CfDNSEntry[] | null;
  errors: string[] | null;
};
export type CfRouteRef = {
  account_id: string;
  tunnel_id: string;
  hostname: string;
  path?: string;
};
export type CfRouteIn = CfRouteRef & {
  protocol?: string;
  host?: string;
  port?: number;
  status_code?: number;
  options?: CfOriginOptions;
  dns?: boolean;
  replace_dns?: boolean;
  workload_id?: string;
  original?: CfRouteRef;
};
export type CfRouteResult = {
  key: string;
  hostname: string;
  service: string;
  dns_action: string;
  replaced: boolean;
  warnings?: string[];
};
export type CfCheck = {
  area: "tunnel" | "dns" | "origin" | "public" | string;
  status: "ok" | "warn" | "fail" | "skip" | string;
  detail: string;
};
export type CfMovePlan = {
  route: CfRoute;
  ok: boolean;
  blockers: string[];
  warnings: string[];
};
export type CfMachine = { id: string; name: string; kind: string };

const json = (body: unknown): RequestInit => ({
  method: "POST",
  body: JSON.stringify(body),
});

export async function listCfCredentials(): Promise<{ items: CfCredential[] }> {
  return readJson(await request("/cloudflare/credentials"));
}
export async function addCfCredential(body: {
  name: string;
  token: string;
  account_id?: string;
}): Promise<CfCredential> {
  return readJson(await request("/cloudflare/credentials", json(body)));
}
export async function updateCfCredential(
  id: string,
  body: {
    name?: string;
    token?: string;
    account_id?: string;
    allow_narrower?: boolean;
  },
): Promise<CfCredential> {
  return readJson(
    await request(`/cloudflare/credentials/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function validateCfCredential(id: string): Promise<CfCredential> {
  return readJson(
    await request(
      `/cloudflare/credentials/${encodeURIComponent(id)}/validate`,
      { method: "POST" },
    ),
  );
}
export async function deleteCfCredential(
  id: string,
): Promise<{ deleted: boolean; note: string }> {
  return readJson(
    await request(`/cloudflare/credentials/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  );
}
export async function getCfInventory(refresh = false): Promise<CfInventory> {
  return readJson(
    await request(
      refresh ? "/cloudflare/inventory?refresh=1" : "/cloudflare/inventory",
    ),
  );
}

/**
 * getCfInventoryIfChanged reads the inventory unless it still matches etag,
 * in which case it returns null and the server sends no body.
 */
export async function getCfInventoryIfChanged(
  etag: string,
  refresh = false,
): Promise<{ inventory: CfInventory; etag: string } | null> {
  const res = await request(
    refresh ? "/cloudflare/inventory?refresh=1" : "/cloudflare/inventory",
    etag ? { headers: { "If-None-Match": etag } } : {},
  );
  if (res.status === 304) {
    return null;
  }
  const inventory = await readJson<CfInventory>(res);
  return { inventory, etag: res.headers.get("ETag") ?? "" };
}

export type CfGuidePermission = {
  id: string;
  scope: string;
  group: string;
  level: string;
  description: string;
  in_docs: boolean;
};
export type CfGuideUseCase = {
  id: string;
  title: string;
  why: string;
  needs: string[];
  resources: string;
  check?: "accounts" | "tunnels" | "zones" | "dns" | string;
  user_tokens_only?: boolean;
};
export type CfGuide = {
  source: "cloudflare-docs" | "built-in" | string;
  fetched_at: string;
  docs_updated?: string;
  docs_url: string;
  create_url: string;
  account_tokens_url: string;
  dashboard_url: string;
  steps: string[];
  permissions: CfGuidePermission[];
  use_cases: CfGuideUseCase[];
  error?: string;
};
export async function getCfPermissionsGuide(refresh = false): Promise<CfGuide> {
  return readJson(
    await request(
      refresh ? "/cloudflare/permissions?refresh=1" : "/cloudflare/permissions",
    ),
  );
}
export async function listCfMachines(): Promise<{
  items: CfMachine[];
  supported: boolean;
}> {
  return readJson(await request("/cloudflare/machines"));
}
export async function createCfTunnel(
  account_id: string,
  name: string,
): Promise<{ id: string; name: string }> {
  return readJson(
    await request("/cloudflare/tunnels", json({ account_id, name })),
  );
}
export async function renameCfTunnel(
  id: string,
  account_id: string,
  name: string,
): Promise<void> {
  await readJson(
    await request(`/cloudflare/tunnels/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ account_id, name }),
    }),
  );
}
export async function deleteCfTunnel(
  id: string,
  account_id: string,
  confirm: string,
): Promise<void> {
  await readJson(
    await request(
      `/cloudflare/tunnels/${encodeURIComponent(id)}/delete`,
      json({ account_id, confirm }),
    ),
  );
}
export async function cfConnectorAction(
  tunnelId: string,
  body: {
    account_id: string;
    machine_id: string;
    action: "install" | "update" | "restart" | "remove";
    unit?: string;
    confirm?: boolean;
    approve_host?: boolean;
  },
): Promise<{ unit?: string; version?: string; message?: string }> {
  return readJson(
    await request(
      `/cloudflare/tunnels/${encodeURIComponent(tunnelId)}/connectors`,
      json(body),
    ),
  );
}
export async function upsertCfRoute(body: CfRouteIn): Promise<CfRouteResult> {
  return readJson(await request("/cloudflare/routes", json(body)));
}
export async function planCfRoute(
  body: CfRouteRef,
): Promise<{ zone: CfZone; plan: CfDNSPlan; remote_managed: boolean }> {
  return readJson(await request("/cloudflare/routes/plan", json(body)));
}
export async function setCfRouteEnabled(
  ref: CfRouteRef,
  enabled: boolean,
): Promise<void> {
  await readJson(
    await request("/cloudflare/routes/enabled", json({ ...ref, enabled })),
  );
}
export async function deleteCfRoute(
  ref: CfRouteRef,
  deleteDNS: boolean,
  confirm: string,
): Promise<{ note: string }> {
  return readJson(
    await request(
      "/cloudflare/routes/delete",
      json({ ...ref, delete_dns: deleteDNS, confirm }),
    ),
  );
}
export async function syncCfRouteIP(ref: CfRouteRef): Promise<CfRouteResult> {
  return readJson(await request("/cloudflare/routes/sync-ip", json(ref)));
}
export async function diagnoseCfRoute(
  ref: CfRouteRef,
): Promise<{ checks: CfCheck[]; summary: string }> {
  return readJson(await request("/cloudflare/routes/diagnose", json(ref)));
}
export async function previewCfMove(
  routes: CfRouteRef[],
  dest_account_id: string,
  dest_tunnel_id: string,
): Promise<{ destination: { id: string; name: string }; items: CfMovePlan[] }> {
  return readJson(
    await request(
      "/cloudflare/move/preview",
      json({ routes, dest_account_id, dest_tunnel_id }),
    ),
  );
}
export async function moveCfRoutes(
  routes: CfRouteRef[],
  dest_account_id: string,
  dest_tunnel_id: string,
): Promise<OpsJob> {
  return readJson(
    await request(
      "/cloudflare/move",
      json({ routes, dest_account_id, dest_tunnel_id, confirm: true }),
    ),
  );
}
export type CfWorkloadInfo = {
  routes: CfRoute[];
  suggestions: { label: string; host: string; port?: number }[];
  connected: boolean;
  refreshing: boolean;
  preferred?: { account_id: string; tunnel_id: string };
  current_ip?: string;
};
export async function getWorkloadCloudflare(
  id: string,
): Promise<CfWorkloadInfo> {
  return readJson(
    await request(`/workloads/${encodeURIComponent(id)}/cloudflare`),
  );
}
export async function publishWorkload(
  id: string,
  body: CfRouteIn,
): Promise<CfRouteResult> {
  return readJson(
    await request(
      `/workloads/${encodeURIComponent(id)}/cloudflare/publish`,
      json(body),
    ),
  );
}

// --- Reverse proxies (Caddy, Nginx) ---

export type ProxyKind = "caddy" | "nginx";
export type ProxySite = {
  name?: string;
  domains: string[];
  upstream?: string;
  redirect?: string;
  tls?: "auto" | "internal" | "http" | "cert" | string;
  cert_path?: string;
  key_path?: string;
  websocket?: boolean;
  listen?: string[];
  managed: boolean;
  file?: string;
  line?: number;
  workload?: { id: string; name: string };
};
export type ProxyInstance = {
  kind: ProxyKind;
  machine_id: string;
  machine_name: string;
  binary: string;
  version?: string;
  service: string;
  active: boolean;
  state: string;
  config_path: string;
  managed_dir: string;
  included: boolean;
  sites: ProxySite[];
  errors?: string[];
  notes?: string[];
  workload?: { id: string; name: string };
};
export type ProxyMachine = {
  id: string;
  name: string;
  installed: boolean;
  can_apt: boolean;
};
export type ProxyResult = {
  message?: string;
  output?: string;
  site?: ProxySite;
};

/** ProxyError carries the proxy's own validator output when a change is refused. */
export class ProxyError extends ApiError {
  readonly output: string;
  constructor(status: number, message: string, output: string) {
    super(status, message);
    this.output = output;
  }
}

async function readProxy<T>(res: Response): Promise<T> {
  if (res.ok) {
    return (await res.json()) as T;
  }
  let body: { error?: string; output?: string } = {};
  try {
    body = (await res.json()) as typeof body;
  } catch {
    // Not JSON.
  }
  throw new ProxyError(
    res.status,
    body.error || `Request failed (${res.status})`,
    body.output ?? "",
  );
}

export async function getProxies(
  kind: ProxyKind,
  refresh = false,
): Promise<{ instances: ProxyInstance[]; machines: ProxyMachine[] }> {
  return readJson(
    await request(`/proxies/${kind}${refresh ? "?refresh=1" : ""}`),
  );
}
export async function upsertProxySite(
  kind: ProxyKind,
  body: { machine_id: string; previous?: string; site: Partial<ProxySite> },
): Promise<ProxyResult> {
  return readProxy(await request(`/proxies/${kind}/sites`, json(body)));
}
export async function deleteProxySite(
  kind: ProxyKind,
  machine_id: string,
  name: string,
): Promise<ProxyResult> {
  return readProxy(
    await request(`/proxies/${kind}/sites/delete`, json({ machine_id, name })),
  );
}
export async function proxyService(
  kind: ProxyKind,
  machine_id: string,
  action: "reload" | "restart" | "start" | "stop" | "validate" | "install",
): Promise<ProxyResult> {
  return readProxy(
    await request(`/proxies/${kind}/service`, json({ machine_id, action })),
  );
}

// --- CodeHold runners ---

export type CodeholdSettings = {
  cpus: number;
  memory_mb: number;
  disk_gb: number;
  pool_id?: string;
  network_id?: string;
  image_pin: string;
  capacity_cpus?: number;
  capacity_memory_mb?: number;
  source: "public" | "local" | "url";
  local_machine_id?: string;
  local_container?: string;
  download_url?: string;
  checksum_required: boolean;
  sha256?: string;
};
export type CodeholdInstance = {
  machine_id: string;
  machine_name: string;
  container_id: string;
  container_name: string;
  image: string;
  http_port?: number;
  has_runner: boolean;
  url?: string;
};
export type CodeholdRunner = {
  id: string;
  name: string;
  desired: "running" | "stopped" | "removed" | string;
  state: "provisioning" | "running" | "stopped" | "error" | "removed" | string;
  error?: string;
  busy: number;
  limits: {
    concurrency?: number;
    cpus?: number;
    memory_mb?: number;
    isolation?: string;
    image?: string;
  };
  workload_id?: string;
  workload_name?: string;
  workload_ip?: string;
  power?: string;
  setting_up: boolean;
  detached: boolean;
  delete_after?: string;
  updated_at: string;
};
export type CodeholdStatus = {
  connected: boolean;
  controller?: {
    url: string;
    runner_url: string;
    controller_id: string;
    name: string;
    status: "connected" | "unreachable" | "rejected" | "disconnected" | string;
    status_reason?: string;
    syncing: boolean;
    cloudflare_access: boolean;
    last_sync_at?: string;
    credential_expires_at?: string;
  };
  settings: CodeholdSettings;
  runners: CodeholdRunner[];
  capacity: { cpus: number; memory_mb: number };
  instances: CodeholdInstance[] | null;
};

export async function getCodehold(): Promise<CodeholdStatus> {
  return readJson(await request("/codehold"));
}
export async function detectCodehold(): Promise<{
  instances: CodeholdInstance[] | null;
}> {
  return readJson(await request("/codehold/detect", { method: "POST" }));
}
export async function connectCodehold(body: {
  url: string;
  runner_url?: string;
  enrollment_token: string;
  name?: string;
  cf_client_id?: string;
  cf_client_secret?: string;
}): Promise<{ connected: boolean; name: string }> {
  return readJson(await request("/codehold/connect", json(body)));
}
export async function disconnectCodehold(): Promise<void> {
  await readJson(await request("/codehold/disconnect", { method: "POST" }));
}
export async function saveCodeholdSettings(
  body: CodeholdSettings,
): Promise<CodeholdSettings> {
  return readJson(
    await request("/codehold/settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function retryCodeholdRunner(id: string): Promise<void> {
  await readJson(
    await request(`/codehold/runners/${encodeURIComponent(id)}/retry`, {
      method: "POST",
    }),
  );
}
export async function disableCodehold(body: {
  decisions?: Record<string, "stop" | "delete">;
  force?: boolean;
}): Promise<{
  disabled: boolean;
  results?: { runner: string; action: string; ok: boolean; error?: string }[];
}> {
  return readJson(await request("/codehold/disable", json(body)));
}
export async function getCodeholdPending(): Promise<{
  items: CodeholdRunner[];
}> {
  return readJson(await request("/codehold/pending"));
}
export async function actOnCodeholdPending(
  action: "keep" | "delete",
  ids?: string[],
): Promise<{ done: number }> {
  return readJson(await request("/codehold/pending", json({ action, ids })));
}

// --- Workload extensions ---

export type WorkloadExtension = {
  id: string;
  name: string;
  description: string;
  category: string;
  requires?: string[] | null;
  available: boolean;
  unavailable_reason?: string;
  state: "installed" | "installing" | "failed" | "missing" | string;
  requested: boolean;
  version?: string;
  package?: string;
  detail?: string;
  message?: string;
  updated_at?: string;
};
export async function listWorkloadExtensions(
  id: string,
  refresh = false,
): Promise<{
  items: WorkloadExtension[];
  busy: boolean;
  note?: string;
  image_pin?: string;
}> {
  return readJson(
    await request(
      `/workloads/${encodeURIComponent(id)}/extensions${refresh ? "?refresh=1" : ""}`,
    ),
  );
}
export async function changeWorkloadExtensions(
  id: string,
  body: {
    action: "install" | "update" | "reinstall";
    extras?: string[];
    all?: boolean;
  },
): Promise<{ started: boolean; extras: string[]; operation_id?: string }> {
  return readJson(
    await request(
      `/workloads/${encodeURIComponent(id)}/extensions`,
      json(body),
    ),
  );
}

// --- Storage manager ---

export type ScanTarget = {
  label: string;
  path: string;
  kind: "host" | "pool" | string;
  pool_id?: string;
  total_bytes?: number;
  used_bytes?: number;
};
export type ScanStatus = {
  id: string;
  root: string;
  one_filesystem: boolean;
  state: "running" | "done" | "failed" | "cancelled" | string;
  error?: string;
  started_at: string;
  finished_at?: string;
  entries: number;
  bytes: number;
  current?: string;
  fs_total: number;
  fs_free: number;
};
export type ScanInsight = {
  purpose: string;
  importance: "low" | "review" | "important" | "critical" | string;
  confidence: "known" | "likely" | "unknown" | string;
  advice?: string;
  protected?: boolean;
};
export type ScanItem = {
  name: string;
  path: string;
  dir: boolean;
  symlink?: boolean;
  size: number;
  apparent: number;
  files: number;
  dirs: number;
  mtime: number;
  mount?: boolean;
  error?: string;
  has_children?: boolean;
  other?: { count: number; size: number };
  insight: ScanInsight;
};
export async function listScanTargets(): Promise<{
  items: ScanTarget[];
  can_delete: boolean;
  can_override?: boolean;
}> {
  return readJson(await request("/storage/scan/targets"));
}
export async function startStorageScan(
  path: string,
  oneFilesystem = true,
): Promise<ScanStatus> {
  return readJson(
    await request(
      "/storage/scan",
      json({ path, one_filesystem: oneFilesystem }),
    ),
  );
}
export async function getStorageScan(
  id: string,
  path = "",
): Promise<{
  scan: ScanStatus;
  path: string;
  node?: ScanItem;
  items?: ScanItem[];
}> {
  return readJson(
    await request(
      `/storage/scan/${encodeURIComponent(id)}?path=${encodeURIComponent(path)}`,
    ),
  );
}
export async function cancelStorageScan(id: string): Promise<ScanStatus> {
  return readJson(
    await request(`/storage/scan/${encodeURIComponent(id)}/cancel`, {
      method: "POST",
    }),
  );
}
export async function deleteScannedItems(
  id: string,
  items: string[],
  override = false,
): Promise<{
  results: { path: string; deleted: boolean; freed: number; error?: string }[];
  deleted: number;
  freed_bytes: number;
}> {
  return readJson(
    await request(
      `/storage/scan/${encodeURIComponent(id)}/delete`,
      json({
        items,
        confirm: `delete ${items.length}`,
        ...(override ? { override: true } : {}),
      }),
    ),
  );
}

// --- CodeHold CLI ("ch") in system containers ---

export type CodeholdCLISettings = {
  url: string;
  auto_install: boolean;
  concurrency: number;
  timeout_seconds: number;
};

export type CodeholdCLITarget = {
  workload_id: string;
  name: string;
  status: string;
  installed: boolean;
  version?: string;
  plan?: "install" | "update" | "skip" | "unknown";
  outcome?:
    | "installed"
    | "updated"
    | "current"
    | "failed"
    | "not_running"
    | "unsupported";
  reason?: string;
  done: boolean;
};

export type CodeholdCLIRollout = {
  id: string;
  operation_id?: string;
  dry_run: boolean;
  update: boolean;
  include_stopped: boolean;
  concurrency: number;
  timeout_seconds: number;
  url: string;
  started_at: string;
  finished_at?: string;
  running: boolean;
  targets: CodeholdCLITarget[];
  skipped: CodeholdCLITarget[] | null;
  summary: Record<string, number>;
};

export async function getCodeholdCLI(): Promise<{
  settings: CodeholdCLISettings;
  rollout: CodeholdCLIRollout | null;
}> {
  return readJson(await request("/codehold-cli"));
}
export async function saveCodeholdCLISettings(
  body: Partial<CodeholdCLISettings>,
): Promise<{ settings: CodeholdCLISettings }> {
  return readJson(
    await request("/codehold-cli/settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function startCodeholdCLIRollout(body: {
  dry_run?: boolean;
  update?: boolean;
  include_stopped?: boolean;
  concurrency?: number;
  timeout_seconds?: number;
  workload_ids?: string[];
}): Promise<{ rollout: CodeholdCLIRollout }> {
  return readJson(await request("/codehold-cli/rollout", json(body)));
}
export async function getCodeholdCLIRollout(): Promise<{
  rollout: CodeholdCLIRollout | null;
}> {
  return readJson(await request("/codehold-cli/rollout"));
}

export type R2Bucket = {
  name: string;
  creation_date?: string;
  location?: string;
  storage_class?: string;
};
export type R2Account = {
  account_id: string;
  account_name: string;
  buckets: R2Bucket[];
  error?: string;
};
export async function listR2Buckets(): Promise<{ accounts: R2Account[] }> {
  return readJson(await request("/cloudflare/r2/buckets"));
}
export async function createR2Bucket(
  account_id: string,
  name: string,
  location: string,
): Promise<R2Bucket> {
  return readJson(
    await request(
      "/cloudflare/r2/buckets",
      json({ account_id, name, location }),
    ),
  );
}
export async function deleteR2Bucket(
  account_id: string,
  name: string,
): Promise<void> {
  await readJson(
    await request("/cloudflare/r2/buckets/delete", json({ account_id, name })),
  );
}
/** attachTerminalSession reattaches to a running shell. With ifFree it fails
 * (409) rather than take the shell from a window that is using it. */
export async function attachTerminalSession(
  id: string,
  ifFree = false,
): Promise<import("./phase6").IOSession> {
  return readJson(
    await request(
      `/io/sessions/${encodeURIComponent(id)}/attach${ifFree ? "?if_free=1" : ""}`,
      { method: "POST" },
    ),
  );
}
export async function endTerminalSession(id: string): Promise<void> {
  await request(`/io/sessions/${encodeURIComponent(id)}/end`, {
    method: "POST",
  });
}

export type DockerPruneMachine = {
  id: string;
  name: string;
  images_deleted: number;
  bytes_freed: number;
  error?: string;
};
export type DockerPruneRun = {
  started_at: string;
  finished_at: string;
  trigger: string;
  machines: DockerPruneMachine[];
  images_deleted: number;
  bytes_freed: number;
  failed: number;
};
export type DockerPruneStatus = {
  enabled: boolean;
  run_at: string;
  timezone: string;
  next_run_at?: string;
  last_run_at?: string;
  last_result?: DockerPruneRun;
  running?: boolean;
};
export async function getDockerPrune(): Promise<DockerPruneStatus> {
  return readJson(await request("/docker/prune"));
}
export async function putDockerPruneSettings(body: {
  enabled?: boolean;
  run_at?: string;
  timezone?: string;
}): Promise<DockerPruneStatus> {
  return readJson(
    await request("/docker/prune/settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function runDockerPrune(): Promise<{ started: boolean }> {
  return readJson(await request("/docker/prune", { method: "POST" }));
}

// --- Docker Compose project deployments ---

export type DeployProject = import("../generated/openapi").DeployProject;
export type DeployProjectList =
  import("../generated/openapi").DeployProjectList;
export type DeployProjectInput =
  import("../generated/openapi").DeployProjectInput;
export type DeployProjectConfig =
  import("../generated/openapi").DeployProjectConfig;
export type DeploySettings = import("../generated/openapi").DeploySettings;
export type Deployment = import("../generated/openapi").Deployment;
export type DeploymentLog = import("../generated/openapi").DeploymentLog;
export type DeployDiscovered = import("../generated/openapi").DeployDiscovered;

const deployPath = (id: string) =>
  `/docker/deploy/projects/${encodeURIComponent(id)}`;
const deploymentPath = (id: string) =>
  `/docker/deployments/${encodeURIComponent(id)}`;

export async function listDeployProjects(): Promise<DeployProjectList> {
  return readJson(await request("/docker/deploy/projects"));
}

export async function createDeployProject(
  body: DeployProjectInput,
): Promise<DeployProject> {
  return readJson(
    await request("/docker/deploy/projects", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function updateDeployProject(
  id: string,
  body: DeployProjectInput,
): Promise<DeployProject> {
  return readJson(
    await request(deployPath(id), {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function deleteDeployProject(id: string): Promise<void> {
  const res = await request(deployPath(id), { method: "DELETE" });
  if (!res.ok) {
    await readJson(res);
  }
}

export async function deployProject(
  id: string,
  force = false,
): Promise<Deployment> {
  return readJson(
    await request(`${deployPath(id)}/deploy`, {
      method: "POST",
      body: JSON.stringify({ force }),
    }),
  );
}

export async function listProjectDeployments(
  id: string,
  limit = 50,
): Promise<{ deployments: Deployment[] }> {
  return readJson(
    await request(`${deployPath(id)}/deployments?limit=${limit}`),
  );
}

export async function listDeployments(
  active = false,
  limit = 50,
): Promise<{ deployments: Deployment[] }> {
  return readJson(
    await request(
      `/docker/deployments?limit=${limit}${active ? "&active=1" : ""}`,
    ),
  );
}

export async function getDeployment(id: string): Promise<Deployment> {
  return readJson(await request(deploymentPath(id)));
}

export async function getDeploymentLog(
  id: string,
  offset: number,
): Promise<DeploymentLog> {
  return readJson(await request(`${deploymentPath(id)}/log?offset=${offset}`));
}

export function deploymentLogDownloadURL(id: string): string {
  return `${API_PREFIX}${deploymentPath(id)}/log/download`;
}

export async function cancelDeployment(id: string): Promise<Deployment> {
  return readJson(
    await request(`${deploymentPath(id)}/cancel`, { method: "POST" }),
  );
}

export async function forceDeployment(id: string): Promise<Deployment> {
  return readJson(
    await request(`${deploymentPath(id)}/force`, { method: "POST" }),
  );
}

export async function getDeploySettings(): Promise<DeploySettings> {
  return readJson(await request("/docker/deploy/settings"));
}

export async function putDeploySettings(
  body: DeploySettings,
): Promise<DeploySettings> {
  return readJson(
    await request("/docker/deploy/settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export type DeployBulkResult = import("../generated/openapi").DeployBulkResult;

export async function checkDeployProject(id: string): Promise<DeployProject> {
  return readJson(await request(`${deployPath(id)}/check`, { method: "POST" }));
}

export async function checkAllDeployProjects(): Promise<{
  started: boolean;
  message?: string;
}> {
  return readJson(await request("/docker/deploy/check", { method: "POST" }));
}

export async function bulkDeploy(body: {
  project_ids?: string[];
  due?: boolean;
  force?: boolean;
}): Promise<DeployBulkResult> {
  return readJson(
    await request("/docker/deploy/bulk", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function setDeployWebhook(
  id: string,
  enabled: boolean,
): Promise<import("../generated/openapi").DeployWebhook> {
  return readJson(
    await request(`${deployPath(id)}/webhook`, {
      method: "POST",
      body: JSON.stringify({ enabled }),
    }),
  );
}

// --- Access control (roles, groups, permissions) ----------------------------

export type IAMRole = {
  name: string;
  title: string;
  summary: string;
  permissions: string[];
  rank: number;
  builtin: boolean;
  login: boolean;
  user_count: number;
  owner: boolean;
  /** Ranked above SuperAdmin; only the root SuperAdmin manages it. */
  above_top?: boolean;
  editable: boolean;
};

export type IAMGroup = {
  id: string;
  name: string;
  member_ids: string[];
  roles: string[];
  editable: boolean;
};

export type IAMAccess = {
  roles: IAMRole[];
  groups: IAMGroup[];
  users: { id: string; username: string; display_name?: string }[];
  permissions: string[];
  can_order: boolean;
  /** Only the root SuperAdmin may place roles above SuperAdmin. */
  can_order_above_top?: boolean;
  is_root?: boolean;
  can_manage_roles: boolean;
};

async function noContent(res: Response): Promise<void> {
  if (!res.ok && res.status !== 204) {
    throw new ApiError(res.status, await readErrorMessage(res));
  }
}

export async function getIAMAccess(): Promise<IAMAccess> {
  return readJson(await request("/iam/access"));
}

export async function saveIAMRole(
  name: string,
  body: {
    title: string;
    summary: string;
    permissions: string[];
    login?: boolean;
  },
): Promise<void> {
  return noContent(
    await request(`/iam/roles/${encodeURIComponent(name)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function deleteIAMRole(
  name: string,
  reassign?: string,
): Promise<void> {
  const qs = reassign ? `?reassign=${encodeURIComponent(reassign)}` : "";
  return noContent(
    await request(`/iam/roles/${encodeURIComponent(name)}${qs}`, {
      method: "DELETE",
    }),
  );
}

export async function setIAMRoleOrder(names: string[]): Promise<void> {
  return noContent(
    await request("/iam/roles/order", {
      method: "PUT",
      body: JSON.stringify({ names }),
    }),
  );
}

export async function saveIAMGroup(
  id: string,
  body: { name?: string; member_ids?: string[]; roles?: string[] },
): Promise<void> {
  return noContent(
    await request(`/iam/groups/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function deleteIAMGroup(id: string): Promise<void> {
  return noContent(
    await request(`/groups/${encodeURIComponent(id)}`, { method: "DELETE" }),
  );
}

// --- IAM settings, approvals, notifications ---------------------------------

export type AutomationCreators = {
  min_role: string;
  roles: string[];
  locked: boolean;
  admins_may_edit: boolean;
  can_edit: boolean;
  i_may_create: boolean;
};

export type IAMSettings = {
  root: { user_id: string; username: string; is_me: boolean };
  automation_creators: AutomationCreators;
  /** SuperAdmins only: role -> approvals.view / approvals.decide. */
  approvals_access?: Record<string, string[]>;
};

export async function getIAMSettings(): Promise<IAMSettings> {
  return readJson(await request("/iam/settings"));
}

export async function saveAutomationCreators(body: {
  min_role?: string;
  roles?: string[];
  admins_may_edit?: boolean;
}): Promise<IAMSettings> {
  return readJson(
    await request("/iam/settings/automation-creators", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function saveApprovalsAccess(
  access: Record<string, string[]>,
): Promise<IAMSettings> {
  return readJson(
    await request("/iam/settings/approvals-access", {
      method: "PUT",
      body: JSON.stringify({ access }),
    }),
  );
}

export type ProtectedStep = {
  node_id: string;
  name: string;
  type: string;
  kind: "harmful" | "security" | "own_api";
  reason: string;
};

export type ApprovalStatus = "pending" | "approved" | "denied" | "superseded";

export type Approval = {
  flow_id: string;
  flow_name: string;
  version: number;
  status: ApprovalStatus;
  hash: string;
  requested_by: string;
  requested_by_id: string;
  note: string;
  created_at: string;
  protected_steps: ProtectedStep[];
  decided_by: string;
  decided_at: string | null;
  decision_note: string;
  running_version: number;
};

export type ApprovalDetail = Approval & {
  definition: unknown;
  base_version: number;
  base_definition: unknown;
  can_decide: boolean;
};

export type ApprovalList = {
  items: Approval[];
  pending: number;
  can_decide: boolean;
  can_manage_access: boolean;
};

export async function listApprovals(
  status?: ApprovalStatus,
): Promise<ApprovalList> {
  const qs = status ? `?status=${status}` : "";
  return readJson(await request(`/approvals${qs}`));
}

export async function getApproval(
  flowID: string,
  version: number,
): Promise<ApprovalDetail> {
  return readJson(
    await request(`/approvals/${encodeURIComponent(flowID)}/${version}`),
  );
}

export async function decideApproval(
  flowID: string,
  version: number,
  approve: boolean,
  note: string,
): Promise<Approval> {
  const verb = approve ? "approve" : "deny";
  return readJson(
    await request(
      `/approvals/${encodeURIComponent(flowID)}/${version}/${verb}`,
      { method: "POST", body: JSON.stringify({ note }) },
    ),
  );
}

export type AppNotification = {
  id: string;
  kind: string;
  title: string;
  body: string;
  link: string;
  created_at: string;
  read: boolean;
  read_at: string | null;
  /** The workload a backup.approval notification asks about. */
  subject_id?: string;
  /** For backup.approval: pending, approved or denied; empty once the workload is gone. */
  approval?: string;
};

export async function listNotifications(
  opts: { unread?: boolean; limit?: number } = {},
): Promise<{ items: AppNotification[]; unread: number }> {
  const qs = new URLSearchParams();
  if (opts.unread) qs.set("unread", "true");
  if (opts.limit) qs.set("limit", String(opts.limit));
  const q = qs.toString();
  return readJson(await request(`/notifications${q ? `?${q}` : ""}`));
}

export async function getUnreadNotifications(): Promise<{ unread: number }> {
  return readJson(await request("/notifications/unread-count"));
}

/** Marks the given notifications read, or all of them when ids is empty. */
/** decideBackupApproval approves or denies a new workload for All workloads backup policies. */
export async function decideBackupApproval(
  workloadId: string,
  decision: "approve" | "deny",
): Promise<{ workload_id: string; state: string }> {
  return readJson(
    await request(`/backups/approvals/${encodeURIComponent(workloadId)}`, {
      method: "POST",
      body: JSON.stringify({ decision }),
    }),
  );
}

export async function markNotificationsRead(
  ids: string[] = [],
): Promise<{ unread: number }> {
  return readJson(
    await request("/notifications/read", {
      method: "POST",
      body: JSON.stringify({ ids }),
    }),
  );
}

// ---- Appearance, search, profiles, components (Round 4) ----

export type MyAppearance = import("../generated/openapi").MyAppearance;
export type AppearanceSettings = import("../generated/openapi").Appearance;
export type SearchResults = import("../generated/openapi").SearchResults;
export type SearchSettingsView =
  import("../generated/openapi").SearchSettingsView;
export type SearchSettingsBody = import("../generated/openapi").SearchSettings;
export type PublicProfile = import("../generated/openapi").PublicProfile;

export async function getMyAppearance(): Promise<MyAppearance> {
  return readJson(await request("/me/appearance"));
}

export async function getAppearanceSettings(): Promise<AppearanceSettings> {
  return readJson(await request("/settings/appearance"));
}

export async function putAppearanceSettings(
  body: Partial<AppearanceSettings>,
): Promise<AppearanceSettings> {
  return readJson(
    await request("/settings/appearance", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function searchAll(
  q: string,
  opts: {
    kinds?: string[];
    status?: string;
    node?: string;
    limit?: number;
    signal?: AbortSignal;
  } = {},
): Promise<SearchResults> {
  const p = new URLSearchParams({ q });
  if (opts.kinds?.length) {
    p.set("kind", opts.kinds.join(","));
  }
  if (opts.status) {
    p.set("status", opts.status);
  }
  if (opts.node) {
    p.set("node", opts.node);
  }
  if (opts.limit) {
    p.set("limit", String(opts.limit));
  }
  return readJson(
    await request(`/search?${p.toString()}`, { signal: opts.signal }),
  );
}

export async function getSearchSettings(): Promise<SearchSettingsView> {
  return readJson(await request("/search/settings"));
}

export async function putSearchSettings(
  body: SearchSettingsBody,
): Promise<SearchSettingsView> {
  return readJson(
    await request("/search/settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}

export async function startSearchIndex(): Promise<SearchSettingsView> {
  return readJson(await request("/search/index", { method: "POST" }));
}

export async function cancelSearchIndex(): Promise<SearchSettingsView> {
  return readJson(await request("/search/index/cancel", { method: "POST" }));
}

export async function clearDeepSearchIndex(): Promise<SearchSettingsView> {
  return readJson(await request("/search/index/deep", { method: "DELETE" }));
}

export async function getUserProfile(id: string): Promise<PublicProfile> {
  return readJson(await request(`/users/${encodeURIComponent(id)}/profile`));
}

export async function wipeUpdateRollback(): Promise<
  import("../generated/openapi").UpdateRollback
> {
  return readJson(
    await request("/updates/rollback/wipe", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "wipe-rollback" },
    }),
  );
}

export async function bulkInstallComponents(body: {
  workload_ids: string[];
  extras: string[];
}): Promise<import("../generated/openapi").BulkComponentsResult> {
  return readJson(
    await request("/workload-extras/bulk", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export type InstanceTemplate = import("../generated/openapi").InstanceTemplate;

export async function listInstanceTemplates(
  kind?: string,
): Promise<{ items: InstanceTemplate[] }> {
  return readJson(
    await request(
      `/instance-templates${kind ? `?kind=${encodeURIComponent(kind)}` : ""}`,
    ),
  );
}

export async function getInstanceTemplate(
  id: string,
): Promise<InstanceTemplate> {
  return readJson(
    await request(`/instance-templates/${encodeURIComponent(id)}`),
  );
}

export async function createInstanceTemplate(
  body: import("../generated/openapi").InstanceTemplateCreate,
): Promise<InstanceTemplate> {
  return readJson(
    await request("/instance-templates", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}

export async function deleteInstanceTemplate(id: string): Promise<void> {
  const res = await request(`/instance-templates/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
  if (!res.ok) {
    await readJson(res);
  }
}

export async function undoUpdateRollback(): Promise<
  import("../generated/openapi").UpdateOperation
> {
  return readJson(
    await request("/updates/rollback/undo", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "undo-rollback" },
    }),
  );
}

// DDoS protection (Network > DDoS Protection).
export type DDoSLimits = {
  per_source_pps?: number;
  per_source_burst?: number;
  total_pps?: number;
  syn_per_source?: number;
  conns_per_source?: number;
  query_per_source?: number;
  min_udp_payload?: number;
  max_packet?: number;
  block_amplification?: boolean;
  drop_fragments?: boolean;
};
export type DDoSProtocol = "udp" | "tcp" | "both" | "any";
export type DDoSTargetKind = "gameserver" | "workload" | "host" | "custom";
export type DDoSProfile = {
  id: string;
  title: string;
  summary: string;
  protocol: DDoSProtocol;
  limits: DDoSLimits;
  action: "ban" | "drop";
};
export type DDoSCounters = { packets: number; bytes: number };
export type DDoSSample = { at: string; in_pps: number; drop_pps: number };
export type DDoSTarget = {
  id: string;
  name: string;
  kind: DDoSTargetKind;
  ref_id?: string;
  ref_name?: string;
  enabled: boolean;
  profile: string;
  protocol: DDoSProtocol;
  ports: string[] | null;
  dest: string[] | null;
  limits: DDoSLimits;
  action: "ban" | "drop";
  ban_seconds?: number;
  allow: string[] | null;
  block: string[] | null;
  auto: boolean;
  warnings?: string[];
  rule?: {
    ports?: string[];
    dest?: string[];
    host?: boolean;
    protocol: DDoSProtocol;
  } | null;
  traffic: {
    in_packets: number;
    dropped_packets: number;
    dropped_bytes: number;
    reasons?: Record<string, DDoSCounters>;
    bans: number;
    in_pps: number;
    drop_pps: number;
    under_attack: boolean;
  };
  history?: DDoSSample[];
};
export type DDoSSettings = {
  mode: "enforce" | "monitor";
  interfaces: string[] | null;
  trusted: string[] | null;
  trust_local: boolean;
  blocked: string[] | null;
  drop_invalid_tcp: boolean;
  hardening: boolean;
  auto_game_servers: boolean;
  attack_pps: number;
  notify: boolean;
  edge_ssh_allow?: string[] | null;
};
export type DDoSBan = {
  addr: string;
  target_id?: string;
  target?: string;
  seconds: number;
  manual: boolean;
  reason?: string;
  by?: string;
};
export type DDoSOverview = {
  settings: DDoSSettings;
  targets: DDoSTarget[];
  bans: DDoSBan[];
  status: {
    active: boolean;
    mode?: string;
    applied_at?: string;
    devices?: string[] | null;
    host?: string[] | null;
    blocked: DDoSCounters;
    banned: DDoSCounters;
    conntrack: { count: number; max: number };
    hardening?:
      | {
          key: string;
          value: number;
          want: number;
          applied: boolean;
          reason: string;
        }[]
      | null;
    error?: string;
    sampled_at?: string;
  };
  edges?: DDoSEdge[];
  profiles: DDoSProfile[];
  amp_ports: number[];
  under_attack: boolean;
};
/** DDoSEdge is protection loaded on an edge node for the services it forwards. */
export type DDoSEdge = {
  node_id: string;
  name: string;
  active: boolean;
  mode?: string;
  devices?: string[] | null;
  targets: string[];
  error?: string;
  checked_at?: string;
};
export type DDoSTargetInput = {
  name: string;
  kind: DDoSTargetKind;
  ref_id?: string;
  enabled?: boolean;
  profile: string;
  protocol?: DDoSProtocol;
  ports?: string[];
  dest?: string[];
  limits?: DDoSLimits;
  action?: "ban" | "drop";
  ban_seconds?: number;
  allow?: string[];
  block?: string[];
};
export type DDoSEvent = {
  id: string;
  rule_id: string;
  target: string;
  started_at: string;
  ended_at?: string;
  peak_pps: number;
  dropped_packets: number;
  dropped_bytes: number;
  top_reason: string;
  sources: number;
};

export async function getDDoS(): Promise<DDoSOverview> {
  return readJson(await request("/ddos"));
}
export async function putDDoSSettings(
  body: Partial<DDoSSettings>,
): Promise<DDoSOverview> {
  return readJson(
    await request("/ddos/settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function createDDoSTarget(
  body: DDoSTargetInput,
): Promise<DDoSOverview> {
  return readJson(await request("/ddos/targets", json(body)));
}
export async function updateDDoSTarget(
  id: string,
  body: DDoSTargetInput,
): Promise<DDoSOverview> {
  return readJson(
    await request(`/ddos/targets/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function deleteDDoSTarget(id: string): Promise<DDoSOverview> {
  return readJson(
    await request(`/ddos/targets/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  );
}
export async function banDDoS(
  addr: string,
  minutes: number,
  reason: string,
): Promise<DDoSOverview> {
  return readJson(await request("/ddos/bans", json({ addr, minutes, reason })));
}
export async function unbanDDoS(addr: string): Promise<DDoSOverview> {
  return readJson(
    await request(`/ddos/bans/${encodeURIComponent(addr)}`, {
      method: "DELETE",
    }),
  );
}
export async function listDDoSEvents(): Promise<{ items: DDoSEvent[] }> {
  return readJson(await request("/ddos/events"));
}
export async function applyDDoS(): Promise<DDoSOverview> {
  return readJson(await request("/ddos/apply", { method: "POST" }));
}

// Edge forwarding (Network > Edge forwarding): services on a node with no
// public address published on a node that has one, through WireGuard.
export type EdgeKind = "gameserver" | "workload" | "host";
export type EdgePort = {
  protocol: "udp" | "tcp";
  port: number;
  port_end?: number;
  to_port?: number;
};
export type EdgeNode = {
  id: string;
  name: string;
  role: string;
  local: boolean;
  public_addr?: string;
  set_addr?: string;
  error?: string;
  warnings?: string[] | null;
  checked_at?: string;
};
export type EdgeTunnel = {
  id: string;
  edge_node_id: string;
  origin_node_id: string;
  interface: string;
  edge_addr: string;
  origin_addr: string;
  listen_port: number;
  connected: boolean;
  handshake?: string;
  endpoint?: string;
  rx_bytes: number;
  tx_bytes: number;
  egress?: string[] | null;
  error?: string;
};
export type EdgeForward = {
  id: string;
  name: string;
  kind: EdgeKind;
  ref_id?: string;
  edge_node_id: string;
  origin_node_id?: string;
  ports: EdgePort[];
  keep_address: boolean;
  egress: boolean;
  enabled: boolean;
  ref_name?: string;
  edge_name?: string;
  origin_name?: string;
  public_addr?: string;
  resolved_ports: EdgePort[];
  target?: string;
  tunnel_id?: string;
  warnings?: string[] | null;
  packets: number;
  bytes: number;
  active: boolean;
};
export type EdgeOverview = {
  nodes: EdgeNode[];
  tunnels: EdgeTunnel[];
  forwards: EdgeForward[];
};
export type EdgeForwardInput = {
  name?: string;
  kind?: EdgeKind;
  ref_id?: string;
  edge_node_id?: string;
  origin_node_id?: string;
  ports?: EdgePort[];
  keep_address?: boolean;
  egress?: boolean;
  enabled?: boolean;
};

/** readEdge reads an edge overview with node nicknames in place of node names. */
async function readEdge(res: Response): Promise<EdgeOverview> {
  const names = ensureNodeNicknames();
  const o = await readJson<EdgeOverview>(res);
  await names;
  return {
    ...o,
    nodes: (o.nodes ?? []).map(withNickname),
    forwards: (o.forwards ?? []).map((f) => ({
      ...f,
      edge_name: nodeLabel(f.edge_node_id, f.edge_name),
      origin_name: nodeLabel(f.origin_node_id, f.origin_name),
    })),
  };
}
export async function getEdge(): Promise<EdgeOverview> {
  return readEdge(await request("/edge"));
}
export async function createEdgeForward(
  body: EdgeForwardInput,
): Promise<EdgeOverview> {
  return readEdge(await request("/edge/forwards", json(body)));
}
export async function updateEdgeForward(
  id: string,
  body: EdgeForwardInput,
): Promise<EdgeOverview> {
  return readEdge(
    await request(`/edge/forwards/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function deleteEdgeForward(id: string): Promise<EdgeOverview> {
  return readEdge(
    await request(`/edge/forwards/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),
  );
}
export async function putEdgeNode(
  id: string,
  publicAddr: string,
): Promise<EdgeOverview> {
  return readEdge(
    await request(`/edge/nodes/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify({ public_addr: publicAddr }),
    }),
  );
}
export async function applyEdge(): Promise<EdgeOverview> {
  return readEdge(await request("/edge/apply", { method: "POST" }));
}
/** updateWorkerNode starts a worker's No-dal update from its own package repository. */
export async function updateWorkerNode(
  id: string,
): Promise<{ status: string; reason?: string }> {
  return readJson(
    await request(`/nodes/${encodeURIComponent(id)}/update`, {
      method: "POST",
      headers: { "X-Nodal-Confirm": "update-node" },
    }),
  );
}

// ---- Claude Agent -------------------------------------------------------

export type ClaudeAgentFolder = { path: string; write: boolean };
export type ClaudeAgentGrant = {
  kind: "gameserver";
  id: string;
  name?: string;
  slug?: string;
  folders: ClaudeAgentFolder[];
  log?: boolean;
  console?: boolean;
  restart?: boolean;
};
export type ClaudeAgentStatus = {
  /** claude, codex or antigravity. */
  provider?: AIProvider;
  installed: boolean;
  version?: string;
  logged_in: boolean;
  account?: string;
  plan?: string;
  service?: string;
  login_url?: string;
  /** A one-time code to type on the sign-in page (Codex). */
  login_user_code?: string;
  /** Whether a code from the sign-in page must be pasted back. */
  login_paste?: boolean;
  message?: string;
};
/** An AI assistant a connection runs. */
export type AIProvider = "claude" | "codex" | "antigravity";
export type ClaudeAgentServer = {
  id: string;
  name: string;
  game: string;
  family: string;
  slug: string;
  default_folders: ClaudeAgentFolder[] | null;
};
export type ClaudeAgentOverview = {
  enabled: boolean;
  workload_id: string;
  state: "" | "creating" | "installing" | "ready" | "failed";
  error?: string;
  log?: string[] | null;
  name: string;
  permission_mode: string;
  permission_modes: string[];
  grants: ClaudeAgentGrant[];
  servers: ClaudeAgentServer[];
  container_running?: boolean;
  status?: ClaudeAgentStatus;
  status_error?: string;
  connections?: ClaudeAgentConnection[];
  containers?: ClaudeAgentContainer[];
  max_connections?: number;
};
export type ClaudeAgentContainerGrant = {
  id: string;
  name?: string;
  slug?: string;
  folders: string[];
  shell?: boolean;
};
export type ClaudeAgentConnection = {
  id: string;
  name: string;
  provider?: AIProvider;
  provider_label?: string;
  context_files?: string[];
  permission_mode: string;
  containers: ClaudeAgentContainerGrant[];
  state: string;
  error?: string;
  work_dir: string;
  hidden: string;
  status?: ClaudeAgentStatus;
  status_error?: string;
};
export type ClaudeAgentContainer = {
  id: string;
  name: string;
  slug: string;
  status: string;
};
export type ClaudeAgentConnectionBody = {
  name: string;
  /** Chosen when the connection is added; it cannot change afterwards. */
  provider?: AIProvider;
  permission_mode: string;
  containers: ClaudeAgentContainerGrant[];
};

export async function createClaudeConnection(
  body: ClaudeAgentConnectionBody,
): Promise<{ id: string; state: string }> {
  return readJson(
    await request("/claude-agent/connections", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}
export async function putClaudeConnection(
  id: string,
  body: ClaudeAgentConnectionBody,
): Promise<{ id: string; state: string }> {
  return readJson(
    await request(`/claude-agent/connections/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function claudeConnectionLogin(
  id: string,
  body: { action: "start" | "code" | "logout"; code?: string },
): Promise<ClaudeAgentStatus> {
  return readJson(
    await request(`/claude-agent/connections/${encodeURIComponent(id)}/login`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}
export async function restartClaudeConnection(
  id: string,
): Promise<ClaudeAgentStatus> {
  return readJson(
    await request(
      `/claude-agent/connections/${encodeURIComponent(id)}/restart`,
      { method: "POST" },
    ),
  );
}
/** pairCodexConnection makes a short-lived code that pairs the ChatGPT app with a Codex connection (experimental). */
export async function pairCodexConnection(id: string): Promise<{ code: string; link?: string; note: string }> {
  return readJson(
    await request(`/claude-agent/connections/${encodeURIComponent(id)}/pair`, {
      method: "POST",
    }),
  );
}
export async function removeClaudeConnection(id: string): Promise<unknown> {
  return readJson(
    await request(
      `/claude-agent/connections/${encodeURIComponent(id)}/remove`,
      {
        method: "POST",
        headers: { "X-Nodal-Confirm": "remove-claude-connection" },
      },
    ),
  );
}

export async function getClaudeAgent(): Promise<ClaudeAgentOverview> {
  return readJson(await request("/claude-agent"));
}
export async function setupClaudeAgent(body: {
  name: string;
  permission_mode: string;
}): Promise<{ state: string }> {
  return readJson(
    await request("/claude-agent/setup", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}
export function switchGameProvider(current: AIProvider, provider: AIProvider): Promise<ClaudeAgentStatus> {
  return request("/claude-agent/provider", {
    method: "PUT",
    headers: { "X-Nodal-Confirm": "switch-game-provider" },
    body: JSON.stringify({ current, provider }),
  }).then((res) => readJson<ClaudeAgentStatus>(res));
}

export async function pairGameCodex(): Promise<{ code: string; link?: string; note: string }> {
  return readJson(await request("/claude-agent/pair", { method: "POST" }));
}

export async function claudeAgentLogin(body: {
  provider?: AIProvider;
  action: "start" | "code" | "logout";
  code?: string;
}): Promise<ClaudeAgentStatus> {
  return readJson(
    await request("/claude-agent/login", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  );
}
export async function putClaudeAgentSettings(body: {
  name: string;
  permission_mode: string;
}): Promise<unknown> {
  return readJson(
    await request("/claude-agent/settings", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  );
}
export async function putClaudeAgentGrants(
  grants: ClaudeAgentGrant[],
): Promise<{
  grants: ClaudeAgentGrant[];
  applied: boolean;
  restarted?: boolean;
}> {
  return readJson(
    await request("/claude-agent/grants", {
      method: "PUT",
      body: JSON.stringify({ grants }),
    }),
  );
}
export async function startClaudeAgent(): Promise<{ running: boolean }> {
  return readJson(await request("/claude-agent/start", { method: "POST" }));
}
export async function restartClaudeAgent(): Promise<ClaudeAgentStatus> {
  return readJson(await request("/claude-agent/restart", { method: "POST" }));
}
export async function removeClaudeAgent(): Promise<unknown> {
  return readJson(
    await request("/claude-agent/remove", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "remove-claude-agent" },
    }),
  );
}

// ---- Leftover system containers -----------------------------------------

export type CTLeftover = {
  id: string;
  name?: string;
  unit_enabled: boolean;
  unit_active: boolean;
  has_config: boolean;
  has_state: boolean;
  rootfs?: string;
  rootfs_bytes?: number;
  rootfs_mount?: boolean;
  bridge?: string;
  modified: string;
};

export async function listCTLeftovers(
  sizes = true,
): Promise<{ items: CTLeftover[] }> {
  return readJson(
    await request(`/workloads/leftovers${sizes ? "" : "?sizes=0"}`),
  );
}
export async function removeCTLeftovers(
  ids: string[],
): Promise<{
  results: {
    id: string;
    removed_data: boolean;
    kept?: string;
    kept_reason?: string;
  }[];
}> {
  return readJson(
    await request("/workloads/leftovers/remove", {
      method: "POST",
      headers: { "X-Nodal-Confirm": "remove-leftovers" },
      body: JSON.stringify({ ids }),
    }),
  );
}
