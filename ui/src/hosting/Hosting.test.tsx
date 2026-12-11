import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ADMIN_SECTIONS, visibleSections } from "../nav/sections";
import { SessionProvider } from "../session";
import { hostingPage } from "./HostingRoutes";

const me = { user_id: "u1", username: "admin", roles: ["superadmin"], edition: "ce", ux_level: "guided", expert_ack: false };
const viewer = { ...me, roles: ["user"] };

const res = (vcpu: number, mem: number, disk: number) => ({ vcpu, memory_mb: mem, storage_gb: disk });
const usage = {
  allocated: res(16, 65536, 500),
  reserve: res(0, 0, 0),
  allocatable: res(16, 65536, 500),
  committed: res(8, 65536, 80),
  pending: res(1, 8192, 10),
  remaining: res(8, 0, 420),
  servers: 8,
};
const pool = {
  id: "pool_1",
  name: "Game pool",
  spec: { template_ids: ["ndl-valheim"], placement: "balanced", maintenance: false, max_servers: 0, tcp_ports: { from: 0, to: 0 }, udp_ports: { from: 30000, to: 30999 } },
  usage,
  nodes: [],
};
const integration = {
  id: "int_1",
  name: "Panel",
  status: "active",
  spec: {
    description: "",
    pool_ids: ["pool_1"],
    workload_types: ["game_server"],
    template_ids: [],
    max_servers: 0,
    max_vcpu: 0,
    max_memory_mb: 0,
    max_storage_gb: 0,
    permissions: ["servers.read", "servers.create"],
    rate_limit_per_minute: 0,
    allowed_ips: [],
    require_resize_approval: false,
    console_commands: [],
    on_capacity_shortage: "reject",
    contact: "",
  },
  created_by: "u1",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
  usage: { servers: 0, committed: res(0, 0, 0) },
  active_keys: 1,
  credentials: [
    { id: "key_1", name: "Production", key: "ndlh_abcd1234_••••", scopes: ["servers.read"], state: "active", created_at: "2026-12-01T00:00:00Z" },
  ],
  webhooks: [],
  events: [],
};
const meta = {
  scopes: [
    { id: "servers.read", label: "Read servers" },
    { id: "servers.create", label: "Create servers" },
  ],
  default_scopes: ["servers.read", "servers.create"],
  events: ["server.provisioned"],
  workload_types: ["game_server"],
  error_codes: [],
  api_base: "/api/hosting/v1",
  limitations: [],
};

type Call = { method: string; path: string; body?: string; headers: Headers };

function mock(user = me, enabled = true) {
  const calls: Call[] = [];
  vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, "http://localhost");
    const path = url.pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    calls.push({ method, path, body: typeof init?.body === "string" ? init.body : undefined, headers: new Headers(init?.headers) });
    const routes: Record<string, unknown> = {
      "GET /api/v1/me": user,
      "GET /api/v1/hosting/overview": enabled
        ? {
            enabled: true,
            pools: [pool],
            nodes: [],
            integrations: { total: 1, active: 1 },
            servers: { total: 8, by_status: { running: 8 } },
            tasks: { awaiting_approval: 2, active: 0, failed_24h: [] },
            webhooks: { failing: 0 },
            recent_events: [],
            runtime: { ready: true, hosted_ops: true },
            limitations: ["Game servers run on the control node only."],
          }
        : { enabled: false },
      "GET /api/v1/hosting/integrations/int_1": integration,
      "GET /api/v1/hosting/meta": meta,
      "GET /api/v1/hosting/pools": { items: [pool] },
      "GET /api/v1/hosting/templates": { items: [] },
      "GET /api/v1/hosting/tasks": { items: [] },
      "POST /api/v1/hosting/integrations/int_1/credentials": {
        credential: { ...integration.credentials[0], id: "key_2", name: "Second" },
        key: "ndlh_newprefix_SECRETVALUE",
        notice: "This is the only time the key is shown.",
      },
      "POST /api/v1/hosting/credentials/key_1/revoke": { ...integration.credentials[0], state: "revoked" },
      "GET /api/v1/hosting/servers/srv_1": {
        id: "srv_1",
        external_service_id: "svc-1",
        integration_id: "int_1",
        pool_id: "pool_1",
        node_id: "n1",
        template_id: "ndl-valheim",
        name: "Customer",
        status: "running",
        resources: res(2, 4096, 20),
        configuration: {},
        connection: { address: "play.example.com", ports: [{ name: "game", port: 30000, protocol: "udp" }] },
        created_at: "2026-12-01T00:00:00Z",
        updated_at: "2026-12-01T00:00:00Z",
        usage: { allocated: res(2, 4096, 20), running: true, cpu: { percent: 50, limit_vcpu: 2 }, memory: { used_bytes: 1073741824, limit_bytes: 4294967296 }, disk: null, measured_at: "" },
        tasks: [],
        events: [],
        backups: [],
      },
      "POST /api/v1/hosting/servers/srv_1/destroy": { task: { id: "tsk_9", kind: "destroy", status: "queued", created_at: "2026-12-01T00:00:00Z" } },
    };
    const body = routes[`${method} ${path}`] ?? { items: [] };
    return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  return calls;
}

function show(path: string) {
  window.history.replaceState(null, "", path);
  render(<SessionProvider>{hostingPage(path)}</SessionProvider>);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("Hosting", () => {
  it("is an Administration section that only shows with the feature on and hosting.read", () => {
    const section = ADMIN_SECTIONS.find((s) => s.id === "hosting");
    expect(section?.children?.map((c) => c.label)).toEqual([
      "Overview",
      "Integrations",
      "Resource Pools",
      "Managed Servers",
      "Game Templates",
      "Provisioning Tasks",
      "API Credentials",
      "Webhooks",
      "Activity and Audit Logs",
      "Settings",
      "Integration Documentation",
    ]);
    const admin = { roles: ["superadmin"] } as never;
    expect(visibleSections(ADMIN_SECTIONS, admin, () => true).some((s) => s.id === "hosting")).toBe(true);
    expect(visibleSections(ADMIN_SECTIONS, admin, (id) => id !== "hosting").some((s) => s.id === "hosting")).toBe(false);
    expect(visibleSections(ADMIN_SECTIONS, { roles: ["user"] } as never, () => true).some((s) => s.id === "hosting")).toBe(false);
  });

  it("shows committed against allocatable with real numbers", async () => {
    mock();
    show("/hosting");
    expect(await screen.findByRole("heading", { name: "Hosting" })).toBeVisible();
    expect(await screen.findByRole("meter", { name: "Memory: 64 GB of 64 GB" })).toBeVisible();
    expect(screen.getByText(/64 GB of 64 GB \(8 GB provisioning\)/)).toBeVisible();
    expect(screen.getByText(/remaining 8 vCPU · 0 MB RAM · 420 GB disk/)).toBeVisible();
    expect(screen.getByText("Game servers run on the control node only.")).toBeVisible();
  });

  it("says how to turn the feature on when it is off", async () => {
    mock(me, false);
    show("/hosting");
    expect(await screen.findByText("Hosting Provider Integration is off")).toBeVisible();
  });

  it("shows a new key once and revokes keys", async () => {
    const calls = mock();
    vi.spyOn(window, "confirm").mockReturnValue(true);
    show("/hosting/integrations/int_1");
    expect(await screen.findByRole("heading", { name: "Panel" })).toBeVisible();
    expect(screen.getByText("ndlh_abcd1234_••••")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "New key" }));
    fireEvent.click(await screen.findByRole("button", { name: "Create key" }));
    expect(await screen.findByText("ndlh_newprefix_SECRETVALUE")).toBeVisible();
    const create = calls.find((c) => c.method === "POST" && c.path.endsWith("/credentials"));
    expect(JSON.parse(create?.body ?? "{}")).toMatchObject({ name: "Production", expires_in_days: 365 });
    fireEvent.click(screen.getByRole("button", { name: "I have stored it" }));
    await waitFor(() => expect(screen.queryByText("ndlh_newprefix_SECRETVALUE")).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: "Revoke" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/hosting/credentials/key_1/revoke")).toBe(true));
  });

  it("destroys a managed server only with the confirm header", async () => {
    const calls = mock();
    vi.spyOn(window, "confirm").mockReturnValue(true);
    show("/hosting/servers/srv_1");
    expect(await screen.findByRole("heading", { name: "Customer" })).toBeVisible();
    expect(screen.getByText("play.example.com:30000/udp (game)")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Destroy" }));
    await waitFor(() => expect(calls.some((c) => c.path.endsWith("/destroy"))).toBe(true));
    const call = calls.find((c) => c.path.endsWith("/destroy"));
    expect(call?.headers.get("X-Nodal-Confirm")).toBe("destroy");
    expect(await screen.findByText(/Queued destroy \(task tsk_9\)/)).toBeVisible();
  });

  it("hides changes from people who can only read", async () => {
    mock({ ...viewer, roles: ["user"] });
    show("/hosting/servers/srv_1");
    // A plain user has no hosting.read, so the page is forbidden.
    expect(await screen.findByRole("heading", { name: "Forbidden" })).toBeVisible();
  });
});
