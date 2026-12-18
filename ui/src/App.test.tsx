import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import type { GetHealthPath } from "./generated/openapi";
import type { MeResponse } from "./api/types";
import { enableUICapabilities, featuresOnRoute } from "./test/features";

vi.mock("./components/FileEditor", () => ({
  FileEditor: () => null,
}));

const admin: MeResponse = {
  user_id: "user-1",
  username: "admin",
  roles: ["superadmin"],
  edition: "ce",
  ux_level: "guided",
  expert_ack: false,
  // These tests cover the classic sidebar, which lists every page.
  ui_prefs: { "layout.nav": "classic", "layout.instance": "classic" },
};

const viewer: MeResponse = {
  user_id: "user-2",
  username: "view",
  roles: ["user"],
  edition: "ce",
  ux_level: "expert",
  expert_ack: true,
  // These tests cover the classic sidebar, which lists every page.
  ui_prefs: { "layout.nav": "classic", "layout.instance": "classic" },
};

function jsonResponse(status: number, body?: unknown): Response {
  if (body === undefined) {
    return new Response(null, { status });
  }
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function mockApi(routes: Record<string, { status: number; body?: unknown }>) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url =
      typeof input === "string"
        ? input
        : input instanceof URL
          ? input.href
          : input.url;
    const path = new URL(url, "http://localhost").pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    const hit = routes[`${method} ${path}`] ?? routes[path];
    if (!hit) {
      return jsonResponse(404, { error: `unmocked ${path}` });
    }
    return jsonResponse(hit.status, hit.body);
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const defaultRoutes = {
  "/api/v1/health": {
    status: 200,
    body: { status: "ok", service: "ndl-control" },
  },
  "/api/v1/setup/status": { status: 200, body: { open: false } },
  "/api/v1/me": { status: 401 },
  "/api/v1/nodes": { status: 200, body: { items: [] } },
  "/api/v1/events": { status: 200, body: { items: [] } },
  "/api/v1/timeline": { status: 200, body: { items: [] } },
  "/api/v1/alerts": { status: 200, body: { items: [] } },
  "/api/v1/alerts/channels": { status: 200, body: { items: [] } },
  "/api/v1/tasks": { status: 200, body: { items: [] } },
  "/api/v1/storage/pools": { status: 200, body: { items: [] } },
  "/api/v1/networks": { status: 200, body: { items: [], nics: [] } },
  "/api/v1/cluster/wg": { status: 200, body: { items: [], nodes: [] } },
  "/api/v1/cluster": { status: 200, body: { id: "cluster-1", name: "local", nodes: [] } },
  "/api/v1/cluster/ha": {
    status: 200,
    body: {
      mode: "single-writer",
      writer: true,
      replica_status: "not_configured",
      fencing_mode: "operator",
      multi_master: false,
    },
  },
  "/api/v1/cluster/update": { status: 200, body: { preview: [], note: "Rolling drains one node" } },
  "/api/v1/workloads": { status: 200, body: { items: [] } },
  "/api/v1/stacks": { status: 200, body: { items: [] } },
  "/api/v1/features": featuresOnRoute,
  "/api/v1/storage/images": { status: 200, body: { items: [] } },
  "/api/v1/policies": { status: 200, body: { items: [] } },
  "/api/v1/policy-runs": { status: 200, body: { items: [] } },
  "/api/v1/ai/ask": { status: 200, body: { answer: "", citations: [], provider_status: "not_configured", mutate: false } },
  "/api/v1/ai/plans": { status: 200, body: { items: [] } },
  "/api/v1/settings/license": {
    status: 200,
    body: {
      edition: "ce",
      status: "absent",
      reason: "Community Edition. License activation is not required.",
      has_key: false,
      workloads_stopped: false,
      ee_blobs: false,
      contacts_api: false,
    },
  },
  "/api/v1/migration/adapters": { status: 200, body: { items: [] } },
  "/api/v1/migration/modes": { status: 200, body: { items: [], source_safety: "PROTECTED" } },
  "/api/v1/migration/sources": { status: 200, body: { items: [] } },
  "/api/v1/migration/jobs": { status: 200, body: { items: [] } },
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState({}, "", "/");
  try {
    localStorage.clear();
  } catch {
    // jsdom may not expose Storage after global stubs are restored.
  }
});

describe("App", () => {
  beforeEach(() => enableUICapabilities());

  it("renders the setup form", async () => {
    window.history.replaceState({}, "", "/setup");
    mockApi({
      ...defaultRoutes,
      "/api/v1/setup/status": { status: 200, body: { open: true } },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /create the first administrator/i })).toBeVisible();
    expect(screen.getByLabelText(/setup token/i)).toBeVisible();
    expect(screen.getByLabelText(/^username$/i)).toBeVisible();
    expect(screen.getByLabelText(/^password$/i)).toBeVisible();
    expect(screen.getByLabelText(/confirm password/i)).toBeVisible();
    expect(screen.queryByRole("heading", { name: /ci works/i })).not.toBeInTheDocument();
  });

  it("renders the login form", async () => {
    window.history.replaceState({}, "", "/login");
    mockApi(defaultRoutes);

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^sign in$/i })).toBeVisible();
    const mark = screen.getByRole("img", { name: /^no-dal$/i }) as HTMLImageElement;
    expect(mark).toBeVisible();
    expect(mark.getAttribute("src")).toBe("/logo.png");
    expect(mark.getAttribute("width")).toBe("72");
    expect(screen.getByLabelText(/^username$/i)).toBeVisible();
    expect(screen.getByLabelText(/^password$/i)).toBeVisible();
    expect(screen.getByRole("button", { name: /^sign in$/i })).toBeVisible();
  });

  it("shows the local node without fake infrastructure data", async () => {
    window.history.replaceState({}, "", "/");
    globalThis.localStorage?.clear();
    mockApi({
      ...defaultRoutes,
      "/api/v1/features": { status: 200, body: { items: [] } },
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/nodes": {
        status: 200,
        body: {
          items: [
            {
              id: "node-1",
              name: "local",
              status: "available",
              host_os: "Debian GNU/Linux 13 (trixie)",
              cpu_model: "Test CPU",
              cpu_cores: 4,
              cpu_threads: 8,
              memory_bytes: 8 * 1024 * 1024 * 1024,
              disk_count: 1,
              disk_bytes: 20 * 1024 * 1024 * 1024,
              nic_count: 1,
              gpu_present: false,
              gpu_count: 0,
            },
          ],
        },
      },
      "/api/v1/events": { status: 200, body: { items: [] } },
      "/api/v1/tasks": { status: 200, body: { items: [] } },
      "/api/v1/nodes/node-1/metrics": {
        status: 200,
        body: { status: "collecting", series: [] },
      },
    });

    const { container } = render(<App />);

    expect(await screen.findByRole("heading", { name: /dashboard/i })).toBeVisible();
    const home = screen.getAllByRole("link", { name: /^no-dal$/i }).find((el) => el.querySelector("img.brand-logo-sidebar"));
    expect(home).toBeTruthy();
    expect(home?.querySelector("img.brand-logo-sidebar")).toHaveAttribute("src", "/logo.png");
    expect(await screen.findByText(/debian gnu\/linux 13/i)).toBeVisible();
    expect(screen.getByRole("heading", { name: /processor activity/i })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /^health/i }));
    expect(screen.getByText(/none detected/i)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /^processor/i }));
    expect(screen.getAllByText(/collecting|not reported/i).length).toBeGreaterThan(0);
    expect(screen.getByText(/^CE$/)).toBeVisible();
    expect(screen.getByRole("navigation", { name: /appliance/i })).toBeVisible();
    expect(screen.getByRole("link", { name: /^workloads$/i })).toBeVisible();
    expect(screen.getAllByRole("link", { name: /^add features$/i })[0]).toBeVisible();
    expect(screen.queryByRole("link", { name: /^cluster$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^automation$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^ask$/i })).not.toBeInTheDocument();
    // The account lives at the bottom of the sidebar, with the theme controls.
    fireEvent.click(screen.getByRole("button", { name: /^admin menu$/i }));
    expect(screen.getByRole("menuitem", { name: /log out/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^dark mode$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^light mode$/i })).toBeVisible();
    expect(screen.queryByText(/ci works/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/21 workloads/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/12 running/i)).not.toBeInTheDocument();
    // Setup hints live in the header bell's Attention list, not on the page.
    fireEvent.click(screen.getByRole("button", { name: /notifications/i }));
    expect(await screen.findByText(/no usable storage pool yet/i)).toBeVisible();

    const text = container.textContent ?? "";
    expect(text).not.toMatch(/192\.168\./);
    expect(container.querySelector("svg.metric-chart")).toBeNull();
  });

  it("shows the current user on /me", async () => {
    window.history.replaceState({}, "", "/me");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/me/profile": {
        status: 200,
        body: {
          user_id: "user-1",
          username: "admin",
          display_name: "",
          email: "",
          email_secondary: "",
          email_verified: false,
          roles: ["superadmin"],
          mfa_enabled: false,
          ip_allowlist: { enabled: false, entries: [] },
        },
      },
    });

    render(<App />);

    // /me is Settings now; the profile and the interface level moved out.
    expect(await screen.findByRole("heading", { name: /^settings$/i })).toBeVisible();
    expect(await screen.findByText("user-1")).toBeVisible();
    expect(screen.getByRole("heading", { name: /^email$/i })).toBeVisible();
    expect(screen.getByRole("link", { name: /edit profile/i })).toHaveAttribute("href", "/profile");
    expect(screen.queryByRole("button", { name: /^appearance$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: /^sidebar layout$/i })).not.toBeInTheDocument();
  });

  it("posts setup claim JSON and opens the dashboard", async () => {
    window.history.replaceState({}, "", "/setup");
    const fetchMock = mockApi({
      ...defaultRoutes,
      "/api/v1/setup/status": { status: 200, body: { open: true } },
      "/api/v1/setup/claim": { status: 200, body: admin },
    });

    render(<App />);
    await screen.findByLabelText(/setup token/i);

    fireEvent.change(screen.getByLabelText(/setup token/i), {
      target: { value: "setup-token" },
    });
    fireEvent.change(screen.getByLabelText(/^username$/i), {
      target: { value: "admin" },
    });
    fireEvent.change(screen.getByLabelText(/^password$/i), {
      target: { value: "secret-pass" },
    });
    fireEvent.change(screen.getByLabelText(/confirm password/i), {
      target: { value: "secret-pass" },
    });
    fireEvent.click(screen.getByRole("button", { name: /create administrator/i }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/setup/claim",
        expect.objectContaining({
          method: "POST",
          credentials: "include",
          body: JSON.stringify({
            token: "setup-token",
            username: "admin",
            password: "secret-pass",
          }),
        }),
      );
    });
    expect(await screen.findByRole("heading", { name: /dashboard/i })).toBeVisible();
  });

  it("shows storage pools with locator, capacity, and create form", async () => {
    window.history.replaceState({}, "", "/storage");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/storage/pools": {
        status: 200,
        body: {
          default_path: "/var/lib/ndl/storage/local",
          items: [
            {
              id: "pool-1",
              name: "local",
              backend_type: "directory",
              status: "warning",
              locator: "/var/lib/ndl/storage/local",
              usable_bytes: 40 * 1024 * 1024 * 1024,
              allocated_bytes: 2 * 1024 * 1024 * 1024,
              provisioned_bytes: 10 * 1024 * 1024 * 1024,
              storage_classes: ["vm-disk", "iso"],
              capabilities: { incremental_send: false },
              warning_text: [
                "This Directory pool shares the host root filesystem. Filling it can fill the host and destabilize No-dal.",
              ],
            },
          ],
        },
      },
      "/api/v1/storage/volumes": { status: 200, body: { items: [] } },
      "/api/v1/storage/images": { status: 200, body: { items: [] } },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^storage$/i })).toBeVisible();
    expect(
      await screen.findByText(/filling it can fill the host and destabilize no-dal/i),
    ).toBeVisible();
    expect(screen.getByRole("button", { name: "local" })).toBeVisible();
    expect(screen.getByText(/^no$/i)).toBeVisible();
    expect(screen.getByText(/directory remains the default/i)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /add storage/i }));
    expect(await screen.findByRole("heading", { name: /^add storage$/i })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /^directory$/i }));
    expect(await screen.findByRole("heading", { name: /create directory pool/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /create directory pool/i })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /^back$/i }));
    fireEvent.click(await screen.findByRole("button", { name: /^zfs$/i }));
    expect(await screen.findByRole("heading", { name: /^zfs$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /import zfs pool/i })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /^back$/i }));
    fireEvent.click(await screen.findByRole("button", { name: /lvm-thin/i }));
    expect(await screen.findByRole("heading", { name: /lvm-thin/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /create lvm-thin pool/i })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /^back$/i }));
    fireEvent.click(await screen.findByRole("button", { name: /distributed \/ ceph/i }));
    expect(await screen.findByRole("heading", { name: /^distributed storage$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /attach distributed pool/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /bring up osd/i })).toBeVisible();
  });

  it("does not show the first-run storage modal while pools are still loading", async () => {
    window.history.replaceState({}, "", "/storage");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/storage/volumes": { status: 200, body: { items: [] } },
      "/api/v1/storage/images": { status: 200, body: { items: [] } },
      "/api/v1/storage/zfs": { status: 200, body: { status: "installed", host_supported: true } },
    });
    const inner = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
      const path = new URL(url, "http://localhost").pathname;
      if (path === "/api/v1/storage/pools") {
        return new Promise(() => undefined) as Promise<Response>;
      }
      return inner(input, init);
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^storage$/i })).toBeVisible();
    expect(screen.getByText("Collecting")).toBeVisible();
    expect(screen.queryByRole("heading", { name: /first storage pool/i })).not.toBeInTheDocument();
    expect(screen.queryByText(/this installation has no usable storage pool yet/i)).not.toBeInTheDocument();
  });

  it("does not claim ZFS userland is missing when the runtime is installed", async () => {
    window.history.replaceState({}, "", "/storage");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/storage/pools": {
        status: 200,
        body: {
          items: [
            {
              id: "zfs-1",
              name: "storage",
              backend_type: "zfs",
              status: "available",
              total_bytes: 3985729650688,
              usable_bytes: 3985728643072,
              allocated_bytes: 1007616,
            },
          ],
        },
      },
      "/api/v1/storage/volumes": { status: 200, body: { items: [] } },
      "/api/v1/storage/images": { status: 200, body: { items: [] } },
      "/api/v1/storage/zfs": { status: 200, body: { status: "installed", host_supported: true, directory_default: true } },
    });
    render(<App />);
    expect(await screen.findByRole("button", { name: "storage" })).toBeVisible();
    expect((await screen.findAllByText(/^available$/i)).length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole("button", { name: /add storage/i }));
    fireEvent.click(await screen.findByRole("button", { name: /^zfs$/i }));
    expect(await screen.findByRole("heading", { name: /^zfs$/i })).toBeVisible();
    expect(screen.queryByText(/zfs userland is not installed/i)).not.toBeInTheDocument();
  });

  it("shows isolated network first-run and create form", async () => {
    window.history.replaceState({}, "", "/network");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/networks": {
        status: 200,
        body: {
          first_run: true,
          items: [],
          nics: [{ name: "eth0", ifindex: 2, state: "up", addresses: ["192.168.1.10/24"] }],
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^network$/i })).toBeVisible();
    expect(await screen.findByRole("heading", { name: /first-run guest network/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /create network/i })).toBeVisible();
    expect(await screen.findByText(/eth0/)).toBeVisible();
    expect(screen.getByText("192.168.1.10/24")).toBeVisible();
  });

  it("creates a management-NIC LAN bridge by sending X-Nodal-Confirm after typing the interface", async () => {
    window.history.replaceState({}, "", "/network");
    const confirmToken = "hmac-confirm-token";
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
      const path = new URL(url, "http://localhost").pathname;
      const method = (init?.method ?? "GET").toUpperCase();
      if (path === "/api/v1/me") {
        return jsonResponse(200, admin);
      }
      if (path === "/api/v1/networks" && method === "GET") {
        return jsonResponse(200, {
          first_run: true,
          items: [],
          nics: [{ name: "enp6s0", ifindex: 2, state: "up", addresses: ["192.168.1.10/24"] }],
        });
      }
      if (path === "/api/v1/networks" && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          dry_run?: boolean;
          confirm_ifname?: string;
          uplink_ifname?: string;
        };
        if (body.dry_run) {
          expect(new Headers(init?.headers).get("X-Nodal-Confirm")).toBeNull();
          return jsonResponse(200, {
            kind: "lan-bridge",
            danger: "dangerous",
            requires_confirm: true,
            typed_ifname: "enp6s0",
            uplink_ifname: "enp6s0",
            dry_run: true,
            management_ifname: "enp6s0",
          });
        }
        const confirm = new Headers(init?.headers).get("X-Nodal-Confirm");
        if (!confirm) {
          expect(body.confirm_ifname).toBe("enp6s0");
          expect(body.uplink_ifname).toBe("enp6s0");
          return jsonResponse(409, {
            error: "confirmation_required",
            code: "confirmation_required",
            typed_ifname: "enp6s0",
            confirm_token: confirmToken,
            message: "Enslaving the management NIC requires typing the interface name and sending X-Nodal-Confirm.",
          });
        }
        expect(confirm).toBe(confirmToken);
        expect(body.confirm_ifname).toBe("enp6s0");
        return jsonResponse(201, {
          id: "net-1",
          name: "lan",
          kind: "lan-bridge",
          status: "available",
          uplink_ifname: "enp6s0",
        });
      }
      const hit = defaultRoutes[path as keyof typeof defaultRoutes];
      if (hit) {
        return jsonResponse(hit.status, "body" in hit ? hit.body : undefined);
      }
      return jsonResponse(404, { error: `unmocked ${path}` });
    });
    vi.stubGlobal("fetch", fetchMock);

    render(<App />);

    expect(await screen.findByRole("heading", { name: /first-run guest network/i })).toBeVisible();
    fireEvent.click(screen.getByRole("radio", { name: /^lan bridge$/i }));
    fireEvent.change(screen.getByLabelText(/uplink interface/i), { target: { value: "enp6s0" } });
    fireEvent.change(screen.getByLabelText(/type the interface name to confirm/i), { target: { value: "enp6s0" } });
    fireEvent.click(screen.getByRole("button", { name: /dry-run/i }));
    expect(await screen.findByText(/"requires_confirm": true/i)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /create network/i }));
    await waitFor(() => {
      const creates = fetchMock.mock.calls.filter(([input, init]) => {
        const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
        const path = new URL(url, "http://localhost").pathname;
        const method = (init?.method ?? "GET").toUpperCase();
        if (path !== "/api/v1/networks" || method !== "POST") {
          return false;
        }
        const body = JSON.parse(String(init?.body ?? "{}")) as { dry_run?: boolean };
        return !body.dry_run;
      });
      expect(creates).toHaveLength(2);
      expect(new Headers(creates[1]?.[1]?.headers).get("X-Nodal-Confirm")).toBe(confirmToken);
    });
  });

  it("shows the remote worker WireGuard helper", async () => {
    // It sits on Network > Cluster, next to the other ways to add a node.
    window.history.replaceState({}, "", "/network/cluster");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/nodes": {
        status: 200,
        body: {
          items: [
            { id: "node-1", name: "local", status: "available", host_os: "Debian GNU/Linux 13 (trixie)" },
            { id: "worker-1", name: "worker-1", role: "worker", status: "NotReady", reason: "wireguard handshake not observed" },
          ],
        },
      },
      "/api/v1/cluster/wg": {
        status: 200,
        body: {
          items: [],
          nodes: [{ id: "worker-1", name: "worker-1", role: "worker", status: "NotReady" }],
          join: "Cluster join remains Phase 30.",
        },
      },
      "/api/v1/nodes/node-1": {
        status: 200,
        body: { id: "node-1", name: "local", status: "available", host_os: "Debian GNU/Linux 13 (trixie)" },
      },
      "/api/v1/nodes/node-1/capabilities": { status: 200, body: { node_id: "node-1", capabilities: [] } },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^remote worker$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /add wireguard worker/i })).toBeVisible();
    expect(await screen.findByText(/not ready/i)).toBeVisible();
    expect(screen.getByText(/join the worker from cluster/i)).toBeVisible();
  });

  it("renders the workloads route without fake counts", async () => {
    window.history.replaceState({}, "", "/workloads");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^workloads$/i })).toBeVisible();
    expect(await screen.findByText(/no workloads yet/i)).toBeVisible();
    expect(screen.queryByText(/21 workloads/i)).not.toBeInTheDocument();
    // Classic layout: "Create" lists this page's types, the rest behind Show all types.
    fireEvent.click(screen.getByRole("button", { name: /^create$/i }));
    expect(screen.getByRole("menuitem", { name: /^system container$/i })).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: /^virtual machine$/i })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("menuitem", { name: /^show all types$/i }));
    expect(screen.getByRole("menuitem", { name: /^virtual machine$/i })).toBeVisible();
  });

  it("imports generated OpenAPI path types", () => {
    const path: GetHealthPath = "/api/v1/health";
    expect(path).toBe("/api/v1/health");
  });

  it("renders workload files without inventing a session", async () => {
    window.history.replaceState({}, "", "/workloads/wl-1/files");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/workloads/wl-1": {
        status: 200,
        body: { id: "wl-1", name: "accept-ct", kind: "system-container", status: "running" },
      },
      "/api/v1/workloads/wl-1/files": {
        status: 200,
        body: { path: "/", entries: [{ name: "etc", type: "dir", size: 0, path: "etc" }] },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^files$/i })).toBeVisible();
    expect(await screen.findByText("etc")).toBeVisible();
    expect(screen.getByRole("button", { name: /^upload$/i })).toBeVisible();
    expect(screen.queryByText(/fake session/i)).not.toBeInTheDocument();
  });

  it("does not render a fake Workload heading while the detail is loading", async () => {
    window.history.replaceState({}, "", "/workloads/ct-1");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
    });
    const inner = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
      const path = new URL(url, "http://localhost").pathname;
      if (path === "/api/v1/workloads/ct-1") {
        return new Promise(() => undefined) as Promise<Response>;
      }
      return inner(input, init);
    });
    render(<App />);
    expect(await screen.findByText("Loading workload")).toBeVisible();
    expect(screen.queryByRole("heading", { name: /^workload$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^stop$/i })).not.toBeInTheDocument();
  });

  it("enables Start after Stop even if Docker inventory is still loading", async () => {
    window.history.replaceState({}, "", "/workloads/ct-1");
    const running = {
      id: "ct-1",
      name: "ndl-audit-ct1",
      kind: "system-container",
      status: "running",
      desired_power: "running",
    };
    const stopped = { ...running, status: "stopped", desired_power: "stopped", unit_active: false };
    let current = running;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
      const path = new URL(url, "http://localhost").pathname;
      const method = (init?.method ?? "GET").toUpperCase();
      if (path === "/api/v1/docker") {
        return new Promise(() => undefined) as Promise<Response>;
      }
      if (path === "/api/v1/workloads/ct-1" && method === "GET") {
        return jsonResponse(200, current);
      }
      if (path === "/api/v1/workloads/ct-1/stop" && method === "POST") {
        current = stopped;
        return jsonResponse(200, stopped);
      }
      const routes: Record<string, { status: number; body?: unknown }> = {
        ...defaultRoutes,
        "/api/v1/me": { status: 200, body: admin },
        "/api/v1/workloads/ct-1/metrics": { status: 200, body: { series: [] } },
      };
      const hit = routes[`${method} ${path}`] ?? routes[path];
      if (!hit) {
        return jsonResponse(404, { error: `unmocked ${method} ${path}` });
      }
      return jsonResponse(hit.status, hit.body);
    });
    vi.stubGlobal("fetch", fetchMock);
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^ndl-audit-ct1$/i })).toBeVisible();
    const shortcut = screen
      .getAllByRole("link", { name: /^diagnostics$/i })
      .find((link) => link.classList.contains("btn-icon"));
    expect(shortcut).toHaveAttribute("href", "/workloads/ct-1/diagnostics");
    expect(shortcut).toHaveAttribute("title", "Diagnostics");
    fireEvent.click(screen.getByRole("button", { name: /^stop$/i }));
    expect((await screen.findAllByText("Stopped")).length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: /^start$/i })).not.toBeDisabled();
    expect(screen.queryByText("Collecting")).not.toBeInTheDocument();
  });

  it("says VM terminal is unsupported", async () => {
    window.history.replaceState({}, "", "/workloads/vm-1/terminal");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/workloads/vm-1": {
        status: 200,
        body: { id: "vm-1", name: "win", kind: "vm", status: "stopped" },
      },
      "/api/v1/workloads/vm-1/guest": {
        status: 200,
        body: {
          workload_id: "vm-1",
          qemu_ga: { state: "unavailable" },
          nodal_ga: { state: "not_installed", reason: "nodal guest is not connected" },
          observed_at: "2026-09-01T00:00:00Z",
        },
      },
    });

    render(<App />);

    expect(await screen.findByText(/nodal guest is not connected/i)).toBeVisible();
    expect(screen.queryByText(/^connected$/i)).not.toBeInTheDocument();
  });

  it("renders the create VM wizard", async () => {
    window.history.replaceState({}, "", "/workloads/new/vm");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /create vm/i })).toBeVisible();
    expect(screen.getByText(/step 1 of 7/i)).toBeVisible();
  });

  it("shows VM console and honest guest-agent limits", async () => {
    window.history.replaceState({}, "", "/workloads/vm-1");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/workloads/vm-1": {
        status: 200,
        body: { id: "vm-1", name: "web", kind: "vm", status: "running", firmware: "bios", pending_restart: false },
      },
      "/api/v1/workloads/vm-1/guest": {
        status: 200,
        body: {
          workload_id: "vm-1",
          qemu_ga: { state: "unavailable", reason: "vm is stopped" },
          nodal_ga: { state: "not_installed", reason: "nodal guest is not connected" },
          observed_at: "2026-09-01T00:00:00Z",
          install: {
            linux: "Install the ndl-guest package inside the guest and enable ndl-guest.service.",
            windows: "Install ndl-guest.exe inside the guest.",
          },
        },
      },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^web$/i })).toBeVisible();
    expect(screen.getByRole("link", { name: /console/i })).toBeVisible();
    expect(screen.getByRole("heading", { name: /guest agent/i })).toBeVisible();
    expect(screen.getByText(/not_installed/i)).toBeVisible();
    expect(screen.getAllByText(/nodal guest is not connected/i).length).toBeGreaterThan(0);
    expect(screen.queryByText(/terminal \(unavailable\)/i)).not.toBeInTheDocument();
    const io = screen.getByRole("navigation", { name: /vm io/i });
    expect(io.querySelector('a[href$="/terminal"]')).toBeNull();
    expect(io.querySelector('a[href$="/files"]')).toBeNull();
  });

  it("enables VM Terminal and Files when the guest agent is ok", async () => {
    window.history.replaceState({}, "", "/workloads/vm-1");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/workloads/vm-1": {
        status: 200,
        body: { id: "vm-1", name: "web", kind: "vm", status: "running", firmware: "bios", pending_restart: false },
      },
      "/api/v1/workloads/vm-1/guest": {
        status: 200,
        body: {
          workload_id: "vm-1",
          qemu_ga: { state: "ok" },
          nodal_ga: { state: "ok", version: "0.1.18" },
          guest_os: "linux",
          observed_at: "2026-09-01T00:00:00Z",
        },
      },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^web$/i })).toBeVisible();
    const io = screen.getByRole("navigation", { name: /vm io/i });
    await waitFor(() => {
      expect(io.querySelector('a[href$="/terminal"]')).toBeTruthy();
    });
    expect(within(io).getByRole("link", { name: /^files$/i })).toBeVisible();
  });

  it("renders the certificates settings page for admin", async () => {
    window.history.replaceState({}, "", "/settings/certificates");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/certs": {
        status: 200,
        body: {
          enabled: false,
          mode: "",
          common_name: "",
          sans: [],
          fingerprint: "",
          acme_status: "not_configured",
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^certificates$/i })).toBeVisible();
    expect(screen.getAllByRole("link", { name: /^certificates$/i })[0]).toBeVisible();
    expect(await screen.findByRole("heading", { name: /^status$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /generate self-signed/i })).toBeVisible();
    expect(screen.queryByRole("button", { name: /download.*key/i })).not.toBeInTheDocument();
  });

  it("renders the cluster page with worker links and the add node flow", async () => {
    window.history.replaceState({}, "", "/settings/cluster");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/nodes": {
        status: 200,
        body: {
          items: [
            { id: "node-a", name: "local", role: "control", status: "available", local: true, host_os: "Debian GNU/Linux 13" },
            {
              id: "node-b",
              name: "vps-1",
              role: "worker",
              status: "available",
              cpu_threads: 4,
              agent: { listen_addr: "203.0.113.10:9444", status: "Ready", last_seen_at: "2026-10-22T10:00:00Z" },
            },
            {
              id: "node-c",
              name: "vps-2",
              role: "worker",
              status: "unknown",
              agent: { listen_addr: "198.51.100.7:9444", status: "NotReady", reason: "timed out: a firewall or NAT is blocking TCP 9444 to the node" },
            },
          ],
        },
      },
      "/api/v1/cluster/join-settings": {
        status: 200,
        body: { join_url: "https://nodal.example.com", access_client_id: "abc.access", access_secret_set: true },
      },
      "POST /api/v1/cluster/join-tokens": {
        status: 201,
        body: {
          id: "t1",
          token: "abc123",
          expires_at: "2026-10-23T10:00:00Z",
          join_url: "https://nodal.example.com",
          control_fingerprint: "ff00",
          agent_port: "9444",
          access_client_id: "abc.access",
          access_client_secret: "s3cret",
        },
      },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^cluster$/i })).toBeVisible();
    expect(screen.getByRole("link", { name: /^cluster$/i })).toBeVisible();
    const table = await screen.findByRole("table", { name: /cluster nodes/i });
    expect(within(table).getByText("vps-1")).toBeVisible();
    expect(within(table).getByText("Connected")).toBeVisible();
    expect(within(table).getByText("203.0.113.10:9444")).toBeVisible();
    expect(within(table).getByText("Not reachable")).toBeVisible();
    expect(within(table).getByText(/firewall or nat is blocking/i)).toBeVisible();
    expect(within(table).getAllByRole("button", { name: /^revoke$/i })).toHaveLength(2);
    expect(within(table).getAllByRole("button", { name: /^check$/i })).toHaveLength(2);
    expect(screen.getByText(/1 of 2 workers connected/i)).toBeVisible();
    expect(await screen.findByRole("heading", { name: /^high availability$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /fence old writer/i })).toBeVisible();
    expect(await screen.findByRole("heading", { name: /^join settings$/i })).toBeVisible();
    expect(await screen.findByDisplayValue("abc.access")).toBeVisible();
    expect(screen.getByText(/saved. leave blank to keep it/i)).toBeVisible();
    expect(screen.getByRole("button", { name: /remove service token/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /run rolling update/i })).toBeVisible();

    fireEvent.click(screen.getByRole("button", { name: /^add node$/i }));
    const dialog = await screen.findByRole("dialog", { name: /add a node/i });
    expect(within(dialog).getByText(/no vpn or tunnel is needed/i)).toBeVisible();
    expect(within(dialog).getByText(/get-nodal\.sh \| sudo sh/)).toBeVisible();
    fireEvent.change(within(dialog).getByLabelText(/public ip or hostname/i), { target: { value: "203.0.113.20" } });
    fireEvent.click(within(dialog).getByRole("button", { name: /create join command/i }));
    expect(
      await within(dialog).findByText(
        "sudo nodalctl cluster join --url https://nodal.example.com --token abc123 --fingerprint ff00 --advertise 203.0.113.20 --access-client-id abc.access --access-client-secret s3cret",
      ),
    ).toBeVisible();
    expect(within(dialog).getByText(/waiting for the node to join/i)).toBeVisible();
  });

  it("renders the features page with optional GPU and Kubernetes install", async () => {
    window.history.replaceState({}, "", "/settings/features");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/features": {
        status: 200,
        body: {
          base_install: "light",
          gpu_optional: true,
          items: [
            {
              id: "vm",
              title: "Virtual Machines",
              enabled: true,
              core: true,
              package_status: "installed",
              runtime_status: "installed",
              starts_runtime: true,
              kubelet_started: false,
              workload_count: 0,
            },
            {
              id: "gpu",
              title: "GPU Services",
              enabled: false,
              core: false,
              package: "nodal-feature-gpu",
              package_status: "not_configured",
              runtime_status: "not_started",
              starts_runtime: false,
              kubelet_started: false,
              workload_count: 0,
            },
            {
              id: "k8s",
              title: "Kubernetes",
              enabled: false,
              core: false,
              package: "nodal-feature-k8s",
              package_status: "not_configured",
              runtime_status: "not_started",
              starts_runtime: false,
              kubelet_started: false,
              workload_count: 0,
              tiny_node: true,
            },
          ],
        },
      },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^add features$/i })).toBeVisible();
    expect(screen.getAllByRole("link", { name: /^add features$/i })[0]).toBeVisible();
    expect(await screen.findByText(/enabling kubernetes does not start kubelet/i)).toBeVisible();
    // Each feature is a table row with its title in bold.
    expect(await screen.findByText(/^gpu services$/i, { selector: "strong" })).toBeVisible();
    expect(await screen.findByText(/^kubernetes$/i, { selector: "strong" })).toBeVisible();
    expect(screen.getAllByRole("button", { name: /^install$/i }).length).toBeGreaterThan(0);
    expect(screen.queryByText(/kubelet started yes/i)).not.toBeInTheDocument();
  });

  it("shows a capability in the sidebar only once it is enabled", async () => {
    window.history.replaceState({}, "", "/settings/features");
    globalThis.localStorage?.clear();
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/features": {
        status: 200,
        body: { base_install: "light", gpu_optional: true, items: [] },
      },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^add features$/i })).toBeVisible();
    // Add Features lists each feature as a table row; Clustering adds the Cluster tab to Network.
    const clustering = (await screen.findByText(/^clustering$/i, { selector: "strong" })).closest("tr");
    expect(clustering).toBeTruthy();
    expect(within(clustering as HTMLElement).getByText(/^disabled$/i)).toBeVisible();
    fireEvent.click(within(clustering as HTMLElement).getByRole("button", { name: /^enable$/i }));
    await waitFor(() => {
      const after = screen.getByText(/^clustering$/i, { selector: "strong" }).closest("tr");
      expect(within(after as HTMLElement).getByText(/^enabled$/i)).toBeVisible();
    });
  });

  it("shows a disabled feature's address as a disabled page with a way back", async () => {
    window.history.replaceState({}, "", "/automation");
    globalThis.localStorage?.clear();
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/features": { status: 200, body: { base_install: "light", gpu_optional: true, items: [] } },
    });
    render(<App />);
    expect(await screen.findByText(/^this feature is disabled$/i)).toBeVisible();
    expect(screen.getByRole("button", { name: /^go back$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^enable feature$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^visit features page$/i })).toBeVisible();
    expect(screen.queryByRole("link", { name: /^automation$/i })).not.toBeInTheDocument();
  });

  it("renders the kubernetes page with no kube process by default", async () => {
    window.history.replaceState({}, "", "/settings/kubernetes");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/kubernetes": {
        status: 200,
        body: {
          enabled: false,
          kubelet_started: false,
          kube_process: false,
          state: "absent",
          vm_requires_k8s: false,
          ct_requires_k8s: false,
          reason: "Kubernetes is not enabled. Virtual machines and system containers do not require it.",
        },
      },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^kubernetes$/i })).toBeVisible();
    expect(screen.getAllByRole("link", { name: /^kubernetes$/i })[0]).toBeVisible();
    expect(await screen.findByText(/kubelet started no/i)).toBeVisible();
    expect(screen.getByText(/kube process no/i)).toBeVisible();
    expect(screen.queryByText(/kubelet started yes/i)).not.toBeInTheDocument();
  });

  it("renders the store catalog with official sample install", async () => {
    window.history.replaceState({}, "", "/store");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/store/apps": {
        status: 200,
        body: {
          items: [
            {
              id: "pkg-1",
              name: "sample-web",
              version: "1.0.0",
              class: "official",
              title: "Sample Web",
              summary: "Official sample",
              gpu_optional: true,
              image: "docker.io/library/caddy:2.8.4",
              signed: true,
            },
          ],
        },
      },
      "/api/v1/store/policy": { status: 200, body: { install_policy: "community-allowed" } },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^store$/i })).toBeVisible();
    expect(screen.getAllByRole("link", { name: /^store$/i })[0]).toBeVisible();
    expect(await screen.findByRole("heading", { name: /^sample web$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^install$/i })).toBeVisible();
    expect(screen.getByText(/official badge/i)).toBeVisible();
    expect(screen.getByText(/install policy community-allowed/i)).toBeVisible();
  });

  it("renders the automation page with a storage-pressure policy", async () => {
    window.history.replaceState({}, "", "/automation/policies");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/policies": {
        status: 200,
        body: {
          items: [
            {
              id: "pol-1",
              name: "storage pressure",
              kind: "storage_pressure",
              action: "enqueue_migrate_low_priority",
              threshold_percent: 85,
              require_approval: false,
              enabled: true,
            },
          ],
        },
      },
      "/api/v1/policy-runs": { status: 200, body: { items: [] } },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^automation$/i })).toBeVisible();
    expect(await screen.findByRole("heading", { name: /^storage pressure$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^apply policy$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^create policy$/i })).toBeVisible();
    expect(screen.getByText(/not an llm loop/i)).toBeVisible();
    expect(screen.getAllByText(/queued migrate is not live until/i).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/dest agent/i).length).toBeGreaterThan(0);
  });

  it("renders the ask page as read-only without a vendor", async () => {
    window.history.replaceState({}, "", "/ask");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^ask$/i })).toBeVisible();
    expect(screen.getByRole("link", { name: /^ask$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^ask$/i })).toBeVisible();
    expect(screen.getByText(/cannot host.exec/i)).toBeVisible();
    expect(screen.getByText(/offline install has no ai vendor/i)).toBeVisible();
  });

  it("renders the plans page as a reviewable existing-API preview", async () => {
    window.history.replaceState({}, "", "/plans");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/ai/plans": {
        status: 200,
        body: {
          items: [
            {
              id: "plan-1",
              prompt: "install a database on node-02",
              status: "preview",
              actor_type: "ai",
              steps: [
                {
                  id: "step-1",
                  method: "POST",
                  path: "/api/v1/workloads",
                  permission: "compute.create",
                  status: "preview",
                },
              ],
            },
            {
              id: "plan-2",
              prompt: "move a vm after approve",
              status: "queued",
              actor_type: "ai",
              reason: "queued pending dest agent",
              steps: [
                {
                  id: "step-2",
                  method: "POST",
                  path: "/api/v1/workloads/wl-1/migrate",
                  permission: "compute.migrate",
                  status: "queued",
                  reason: "dest agent is not connected",
                },
              ],
            },
          ],
        },
      },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^plans$/i })).toBeVisible();
    expect(screen.getByRole("link", { name: /^plans$/i })).toBeVisible();
    expect(await screen.findByText(/execute existing apis only after/i)).toBeVisible();
    expect(screen.getByText(/not a live llm/i)).toBeVisible();
    expect(await screen.findByText(/POST \/api\/v1\/workloads \(/i)).toBeVisible();
    expect(await screen.findByText(/\/api\/v1\/workloads\/wl-1\/migrate/i)).toBeVisible();
    expect(screen.getByRole("button", { name: /^approve$/i })).toBeVisible();
    expect(screen.getByText(/cannot host.exec/i)).toBeVisible();
    expect(screen.getAllByText(/missing dest agent or create validation/i).length).toBeGreaterThan(0);
  });

  it("renders the license page as Community Edition without a key", async () => {
    window.history.replaceState({}, "", "/settings/license");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^license$/i })).toBeVisible();
    // The sidebar link waits on the session's grants, which can land after the heading.
    expect((await screen.findAllByRole("link", { name: /^license$/i }))[0]).toBeVisible();
    expect(screen.getByText(/does not require a key/i)).toBeVisible();
    expect(screen.getByText(/does not download ee blobs/i)).toBeVisible();
    expect(screen.getByText(/hardware gates are not proven on this host/i)).toBeVisible();
    expect(await screen.findByText(/ee blobs no/i)).toBeVisible();
    expect(await screen.findByText(/workloads stopped no/i)).toBeVisible();
    expect(screen.getByRole("button", { name: /^activate license$/i })).toBeVisible();
  });

  it("renders the docs page with CE 1.0 summaries", async () => {
    window.history.replaceState({}, "", "/docs");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
    });
    render(<App />);
    expect(await screen.findByRole("heading", { name: /^docs$/i })).toBeVisible();
    expect(screen.getAllByRole("link", { name: /^docs$/i })[0]).toBeVisible();
    expect(screen.getByText(/operator runbooks shipped/i)).toBeVisible();
    expect(screen.getByText(/no cloud or ee key required/i)).toBeVisible();
    expect(screen.getAllByText(/hardware gates are not proven on this host/i).length).toBeGreaterThan(0);
    expect(screen.getByText(/does not ship ee blobs/i)).toBeVisible();
    expect(screen.getByText(/not proof this host ran them/i)).toBeVisible();
  });

  it("shows Create snapshot on the VM snapshots tab, not Backup", async () => {
    window.history.replaceState({}, "", "/workloads/vm-1/snapshots");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/workloads/vm-1": {
        status: 200,
        body: { id: "vm-1", name: "web", kind: "vm", status: "running" },
      },
      "/api/v1/workloads/vm-1/snapshots": {
        status: 200,
        body: {
          items: [],
          capability: {
            supported: true,
            mechanism: "qcow2-overlay",
            chain_max: 32,
            chain_depth: 0,
            reason: "",
          },
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^snapshots$/i })).toBeVisible();
    expect(screen.getByText(/point-in-time restore on the same pool\. this is not a backup\./i)).toBeVisible();
    expect(await screen.findByRole("button", { name: /^create snapshot$/i })).toBeVisible();
    expect(screen.getByRole("button", { name: /^flatten chain$/i })).toBeVisible();
    expect(screen.queryByRole("button", { name: /backup/i })).not.toBeInTheDocument();
    expect(screen.queryByText(/^\/backups$/i)).not.toBeInTheDocument();
  });

  it("shows Unsupported / not ZFS for Directory system container snapshots", async () => {
    window.history.replaceState({}, "", "/workloads/ct-1/snapshots");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/workloads/ct-1": {
        status: 200,
        body: { id: "ct-1", name: "accept-ct", kind: "system-container", status: "running" },
      },
      "/api/v1/workloads/ct-1/snapshots": {
        status: 200,
        body: {
          items: [],
          capability: {
            supported: false,
            mechanism: "",
            chain_max: 0,
            chain_depth: 0,
            reason: "Directory system containers do not support snapshots; this is not ZFS.",
          },
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^snapshots$/i })).toBeVisible();
    expect(await screen.findByText(/Unsupported\./i)).toBeVisible();
    expect(screen.getAllByText(/not ZFS/i).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: /^create snapshot$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /backup/i })).not.toBeInTheDocument();
  });

  it("renders /settings/updates and keeps snapshot actions off this page", async () => {
    window.history.replaceState({}, "", "/settings/updates");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/updates": {
        status: 200,
        body: {
          channel: "stable",
          host_supported: true,
          host_reason: "Debian 13 amd64",
          packages: [
            { name: "ndl-control", version: "0.1.10", status: "current" },
            { name: "ndl-agent", version: "0.1.10", status: "current" },
            { name: "ndl-ui", version: "0.1.10", status: "current" },
          ],
          last_check: {
            id: "check-1",
            action: "check",
            status: "succeeded",
            dry_run: true,
            started_at: "2026-09-26T00:00:00Z",
            version: "1.0.1",
            candidates: [{ name: "nodal", current_version: "1.0.1", candidate_version: "1.0.2" }],
            release_url: "https://github.com/ASPEC-RACING-PTY-LTD/ndl-ce/releases/tag/v1.0.2",
          },
          last_operation: {
            id: "op-apply-7",
            action: "apply",
            status: "succeeded",
            dry_run: false,
            packages: ["nodal"],
            started_at: "2026-09-26T01:00:00Z",
            finished_at: "2026-09-26T01:02:00Z",
          },
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^updates$/i })).toBeVisible();
    expect(screen.getAllByRole("link", { name: /^updates$/i })[0]).toBeVisible();
    expect(
      screen.getByText(/control-plane package bumps must not stop guests/i),
    ).toBeVisible();
    expect(screen.queryByRole("button", { name: /^create snapshot$/i })).not.toBeInTheDocument();
    expect(await screen.findByText("ndl-control")).toBeVisible();
    const check = screen.getByRole("button", { name: /^check for updates$/i });
    expect(screen.getByRole("button", { name: /^apply update$/i })).toBeVisible();
    expect(screen.getByRole("status")).toHaveTextContent(/version 1\.0\.2 is available/i);
    expect(screen.getByRole("link", { name: /view release on github/i })).toHaveAttribute(
      "href",
      "https://github.com/ASPEC-RACING-PTY-LTD/ndl-ce/releases/tag/v1.0.2",
    );
    // The actions sit together in this order.
    const order = ["check for updates", "dry run", "create checkpoint", "roll back", "apply update"].map((n) => screen.getByRole("button", { name: new RegExp(`^${n}$`, "i") }));
    for (let i = 1; i < order.length; i++) {
      expect(order[i - 1].compareDocumentPosition(order[i]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    }
    expect(screen.queryByRole("heading", { name: /^last operation$/i })).not.toBeInTheDocument();

    const lastOpCard = screen.getByRole("button", { name: /last operation/i });
    expect(check.compareDocumentPosition(lastOpCard) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByText("op-apply-7")).not.toBeInTheDocument();
    fireEvent.click(lastOpCard);
    const dialog = await screen.findByRole("dialog", { name: /^last operation$/i });
    expect(within(dialog).getByText("op-apply-7")).toBeVisible();
    expect(within(dialog).getByText("apply")).toBeVisible();
    expect(within(dialog).getByText("Succeeded")).toBeVisible();
    fireEvent.click(within(dialog).getByRole("button", { name: /^close$/i }));
    await waitFor(() => expect(screen.queryByText("op-apply-7")).not.toBeInTheDocument());
  });

  it("shows only the available version and release link after a check", async () => {
    window.history.replaceState({}, "", "/settings/updates");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "GET /api/v1/updates": {
        status: 200,
        body: { channel: "stable", host_supported: true, host_reason: "Debian 13 amd64", packages: [] },
      },
      "POST /api/v1/updates/check": {
        status: 200,
        body: {
          dry_run: true,
          channel: "stable",
          items: [{ name: "nodal", current_version: "1.0.1", candidate_version: "1.0.3", action: "upgrade" }],
          changelog: "Full changelog text that must stay out of the UI",
          version: "1.0.3",
          release_url: "https://github.com/ASPEC-RACING-PTY-LTD/ndl-ce/releases/tag/v1.0.3",
        },
      },
    });

    render(<App />);

    const check = await screen.findByRole("button", { name: /^check for updates$/i });
    await waitFor(() => expect(check).not.toBeDisabled());
    fireEvent.click(check);
    expect(await screen.findByText(/version 1\.0\.3 is available/i)).toBeVisible();
    expect(screen.getByRole("link", { name: /view release on github/i })).toHaveAttribute(
      "href",
      "https://github.com/ASPEC-RACING-PTY-LTD/ndl-ce/releases/tag/v1.0.3",
    );
    expect(screen.queryByText(/full changelog text/i)).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: /^preview$/i })).not.toBeInTheDocument();
  });

  it("offers to enable the release repository when the host has none", async () => {
    window.history.replaceState({}, "", "/settings/updates");
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);
    const fetchMock = mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "GET /api/v1/updates": {
        status: 200,
        body: {
          channel: "stable",
          host_supported: true,
          host_reason: "Debian 13 amd64",
          repository_configured: false,
          packages: [],
        },
      },
      "POST /api/v1/updates/repository": {
        status: 200,
        body: {
          id: "op-repo",
          action: "repository-enable",
          status: "succeeded",
          dry_run: false,
          started_at: "2026-09-30T00:00:00Z",
        },
      },
    });

    render(<App />);

    expect(await screen.findByText(/not subscribed to the signed release repository/i)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /^enable release repository$/i }));
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(([url, init]) => String(url).endsWith("/api/v1/updates/repository") && init?.method === "POST"),
      ).toBe(true),
    );
    const call = fetchMock.mock.calls.find(([url]) => String(url).endsWith("/api/v1/updates/repository"));
    expect(new Headers(call?.[1]?.headers).get("X-Nodal-Confirm")).toBe("enable-repository");
    confirmSpy.mockRestore();
  });

  it("follows a running apply until the host reports the result", async () => {
    window.history.replaceState({}, "", "/settings/updates");
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const running = {
      id: "op-apply-9",
      action: "apply",
      status: "running",
      dry_run: false,
      started_at: "2026-09-30T00:00:00Z",
    };
    const routes: Record<string, { status: number; body: unknown }> = {
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "GET /api/v1/updates": {
        status: 200,
        body: { channel: "stable", host_supported: true, host_reason: "", repository_configured: true, packages: [], last_operation: running },
      },
    };
    mockApi(routes);

    render(<App />);

    expect(await screen.findByText(/control plane restarts during it/i)).toBeVisible();
    expect(screen.getByRole("button", { name: /^apply update$/i })).toBeDisabled();

    routes["GET /api/v1/updates"] = {
      status: 200,
      body: {
        channel: "stable",
        host_supported: true,
        host_reason: "",
        repository_configured: true,
        packages: [],
        last_operation: { ...running, status: "succeeded", version: "1.1.1", finished_at: "2026-09-30T00:02:00Z" },
      },
    };
    await vi.advanceTimersByTimeAsync(3_500);

    expect(await screen.findByText(/update installed \(1\.1\.1\)/i)).toBeVisible();
    expect(screen.getByRole("button", { name: /^reload$/i })).toBeVisible();
    vi.useRealTimers();
  });

  it("shows Unsupported host honestly on /settings/updates", async () => {
    window.history.replaceState({}, "", "/settings/updates");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/updates": {
        status: 200,
        body: {
          channel: "stable",
          host_supported: false,
          host_reason: "Host platform is not Debian 13 amd64.",
          packages: [],
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^updates$/i })).toBeVisible();
    expect(await screen.findByText(/Unsupported\./i)).toBeVisible();
    expect(screen.getByText(/Host platform is not Debian 13 amd64\./i)).toBeVisible();
    expect(screen.getByText(/will not pretend an upgrade succeeded/i)).toBeVisible();
    expect(screen.queryByRole("button", { name: /^create snapshot$/i })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^apply update$/i })).toBeDisabled();
  });

  it("renders /backups with honest restore copy and no Create snapshot button", async () => {
    window.history.replaceState({}, "", "/backups");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/backups/targets": {
        status: 200,
        body: {
          items: [
            {
              id: "tgt-1",
              name: "local-disk",
              kind: "local",
              locator: "/var/lib/ndl/backups",
              status: "available",
            },
          ],
        },
      },
      "/api/v1/backups/policies": { status: 200, body: { items: [] } },
      "/api/v1/backups/runs": {
        status: 200,
        body: {
          items: [
            {
              id: "run-1",
              policy_id: "",
              target_id: "tgt-1",
              workload_id: "wl-1",
              snapshot_id: "snap-1",
              status: "running",
              error: "",
              started_at: "2026-09-01T12:00:00Z",
            },
          ],
        },
      },
      "/api/v1/backups/artifacts": {
        status: 200,
        body: {
          items: [
            {
              id: "art-1",
              run_id: "run-0",
              workload_id: "wl-1",
              checksum_sha256: "abc123",
              size_bytes: 1024,
              locator: "/var/lib/ndl/backups/art-1",
              format: "full",
              created_at: "2026-08-31T12:00:00Z",
            },
          ],
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^backups$/i })).toBeVisible();
    expect(screen.getByRole("link", { name: /^backups$/i })).toBeVisible();
    expect(screen.getByText(/backups are independent copies\. snapshots are not backups\./i)).toBeVisible();
    expect(screen.queryByRole("button", { name: /^create snapshot$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: /^run backup$/i })).not.toBeInTheDocument();
    await screen.findByRole("table", { name: /^workload backups$/i });
    const more = (label: RegExp) => {
      fireEvent.click(screen.getByRole("button", { name: /^more backup actions$/i }));
      fireEvent.click(screen.getByRole("menuitem", { name: label }));
    };
    // The running run shows in Run history.
    more(/^run history$/i);
    const runs = await screen.findByRole("dialog", { name: /^backup runs$/i });
    expect(within(runs).getByText(/^Running$/)).toBeVisible();
    fireEvent.click(within(runs).getByRole("button", { name: /^close$/i }));
    // Restore copy is honest about what each restore does.
    more(/^restore points$/i);
    const points = await screen.findByRole("dialog", { name: /^restore points$/i });
    fireEvent.click(await within(points).findByRole("button", { name: /^restore or verify$/i }));
    const detail = await screen.findByRole("dialog", { name: /^restore or verify$/i });
    expect(
      within(detail).getByText(/restore as new creates a new workload uuid\. restore replace overwrites the existing workload/i),
    ).toBeVisible();
    expect(within(detail).getByLabelText(/^restore dest node$/i)).toBeVisible();
    expect(within(detail).getByRole("button", { name: /^restore as new$/i })).toBeVisible();
    expect(within(detail).getByRole("button", { name: /^restore replace$/i })).toBeVisible();
    expect(within(detail).getByRole("button", { name: /^verify$/i })).toBeVisible();
    expect(within(detail).getByText(/^Unverified$/)).toBeVisible();
    fireEvent.click(within(detail).getByRole("button", { name: /^close$/i }));
    fireEvent.click(within(points).getByRole("button", { name: /^close$/i }));
    more(/^disaster recovery$/i);
    const dr = await screen.findByRole("dialog", { name: /^disaster recovery$/i });
    expect(within(dr).getByRole("button", { name: /^export dr metadata$/i })).toBeVisible();
    fireEvent.click(within(dr).getByRole("button", { name: /^close$/i }));
    expect(screen.getAllByText("local-disk").length).toBeGreaterThan(0);
    expect(screen.queryByLabelText(/^password$/i)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /^policies$/i }));
    const policies = await screen.findByRole("dialog", { name: /^backup policies$/i });
    expect(within(policies).getByText(/no backup policies yet/i)).toBeVisible();
    fireEvent.click(within(policies).getByRole("button", { name: /^create policy$/i }));
    const policyDialog = await screen.findByRole("dialog", { name: /create backup policy/i });
    expect(within(policyDialog).getByLabelText(/^selected workloads$/i)).toBeChecked();
    expect(within(policyDialog).getByLabelText(/^full machine \/ full lxc$/i)).toBeChecked();
    expect(within(policyDialog).getByLabelText(/^smart application data$/i)).not.toBeChecked();
    expect(within(policyDialog).getByLabelText(/^search workloads$/i)).toBeVisible();
    expect(within(policyDialog).getByText(/full machine \/ full lxc is the default/i)).toBeVisible();
    expect(within(policyDialog).queryByText(/backup scope preview/i)).not.toBeInTheDocument();
  });

  it("renders R2 object target fields and last-run transferred bytes", async () => {
    window.history.replaceState({}, "", "/backups");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/backups/targets": {
        status: 200,
        body: {
          items: [
            {
              id: "tgt-r2",
              name: "r2-offsite",
              kind: "r2",
              locator: "s3://ndl-backups/node1",
              status: "not_configured",
              endpoint: "https://account.r2.cloudflarestorage.com",
              bucket: "ndl-backups",
              no_check_bucket: true,
              has_encryption_key: true,
            },
          ],
        },
      },
      "/api/v1/backups/policies": { status: 200, body: { items: [] } },
      "/api/v1/backups/runs": {
        status: 200,
        body: {
          items: [
            {
              id: "run-r2",
              target_id: "tgt-r2",
              workload_id: "wl-1",
              status: "succeeded",
              started_at: "2026-09-01T12:00:00Z",
              finished_at: "2026-09-01T12:01:00Z",
              transferred_bytes: 2048,
              incremental: true,
            },
          ],
        },
      },
      "/api/v1/backups/artifacts": {
        status: 200,
        body: {
          items: [
            {
              id: "art-r2",
              run_id: "run-r2",
              workload_id: "wl-1",
              checksum_sha256: "abc123",
              size_bytes: 1024,
              transferred_bytes: 2048,
              locator: "s3://ndl-backups/art-r2.qcow2.ndl",
              format: "qcow2",
              encrypted: true,
              created_at: "2026-09-01T12:01:00Z",
            },
          ],
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^backups$/i })).toBeVisible();
    expect((await screen.findAllByText("r2-offsite"))[0]).toBeVisible();
    expect(screen.getAllByText(/not configured/i).length).toBeGreaterThan(0);
    // The run's transferred bytes and incremental flag show in Run history.
    fireEvent.click(screen.getByRole("button", { name: /^more backup actions$/i }));
    fireEvent.click(screen.getByRole("menuitem", { name: /^run history$/i }));
    const runs = await screen.findByRole("dialog", { name: /^backup runs$/i });
    fireEvent.change(within(runs).getByLabelText(/^which runs to show$/i), { target: { value: "all" } });
    expect(within(runs).getByText("2.0 KiB")).toBeVisible();
    expect(within(runs).getAllByText(/incremental/).length).toBeGreaterThan(0);
    fireEvent.click(within(runs).getByRole("button", { name: /^close$/i }));
    // The bucket and the add form live in the Targets window.
    fireEvent.click(screen.getByRole("button", { name: /^targets$/i }));
    const targets = await screen.findByRole("dialog", { name: /^backup targets$/i });
    expect(within(targets).getByText(/ndl-backups/)).toBeVisible();
    fireEvent.click(within(targets).getByRole("button", { name: /^add target$/i }));
    const targetDialog = await screen.findByRole("dialog", { name: /add backup target/i });
    fireEvent.change(within(targetDialog).getByLabelText(/^kind$/i), { target: { value: "r2" } });
    expect(within(targetDialog).getByLabelText(/^endpoint$/i)).toBeVisible();
    expect(within(targetDialog).getByLabelText(/^bucket$/i)).toBeVisible();
    expect(within(targetDialog).getByLabelText(/^access key id$/i)).toBeVisible();
    expect(within(targetDialog).getByLabelText(/^secret access key$/i)).toBeVisible();
    expect(within(targetDialog).getByLabelText(/skip bucket probe/i)).toBeVisible();
    expect(within(targetDialog).queryByLabelText(/^locator$/i)).not.toBeInTheDocument();
  });

  it("renders MFA, groups, and audit pages from the shell", async () => {
    window.history.replaceState({}, "", "/settings/mfa");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/mfa": { status: 200, body: { enabled: false, kind: "not_configured" } },
      "/api/v1/me/profile": {
        status: 200,
        body: {
          user_id: "user-1",
          username: "admin",
          display_name: "",
          email: "",
          email_secondary: "",
          email_verified: false,
          roles: ["superadmin"],
          mfa_enabled: false,
          ip_allowlist: { enabled: false, entries: [] },
        },
      },
      "/api/v1/me/ip-allowlist": { status: 200, body: { enabled: false, entries: [], current_ip: "127.0.0.1", mfa_enabled: false } },
      "/api/v1/me/ip": { status: 200, body: { ip: "127.0.0.1", peer: "127.0.0.1", via_proxy: false } },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^multi-factor authentication$/i })).toBeVisible();
    expect(screen.queryByRole("link", { name: /^mfa$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^groups$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^audit$/i })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^set up mfa$/i })).toBeVisible();
  });

  it("sends /groups to Access control and shows an honest empty group list", async () => {
    window.history.replaceState({}, "", "/groups");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/iam/access": {
        status: 200,
        body: {
          roles: [
            { name: "superadmin", title: "SuperAdmin", summary: "", permissions: [], rank: 0, builtin: true, login: true, user_count: 1, owner: true, editable: false },
            { name: "user", title: "User", summary: "", permissions: ["events.read"], rank: 3, builtin: true, login: true, user_count: 0, owner: false, editable: true },
          ],
          groups: [],
          users: [],
          permissions: ["events.read"],
          can_order: true,
          can_manage_roles: true,
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^access control$/i })).toBeVisible();
    expect(await screen.findByText(/no groups yet/i)).toBeVisible();
    // One + creates a role or a group; the hierarchy is the list order itself.
    expect(screen.getByRole("button", { name: /^create a role or group$/i })).toBeVisible();
    expect(screen.queryByRole("button", { name: /^role hierarchy$/i })).toBeNull();
  });

  it("renders audit events and keeps license activation off this page", async () => {
    window.history.replaceState({}, "", "/audit");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/audit": {
        status: 200,
        body: {
          items: [
            {
              id: "aud-1",
              action: "auth.login",
              result: "ok",
              created_at: "2026-09-01T12:00:00Z",
            },
          ],
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^audit log$/i })).toBeVisible();
    expect(screen.getByText(/passwords, token values and mfa secrets are never stored/i)).toBeVisible();
    expect(await screen.findByText("auth.login")).toBeVisible();
    expect(screen.queryByText(/activate license/i)).not.toBeInTheDocument();
  });

  it("prompts for a TOTP code when login returns an MFA challenge", async () => {
    window.history.replaceState({}, "", "/login");
    mockApi({
      ...defaultRoutes,
      "/api/v1/auth/login": {
        status: 200,
        body: {
          mfa_required: true,
          mfa_challenge_id: "ch-1",
          mfa_token: "tok-1",
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^sign in$/i })).toBeVisible();
    fireEvent.change(screen.getByLabelText(/^username$/i), { target: { value: "admin" } });
    fireEvent.change(screen.getByLabelText(/^password$/i), { target: { value: "secret" } });
    fireEvent.click(screen.getByRole("button", { name: /^sign in$/i }));

    expect(await screen.findByRole("heading", { name: /^authenticator$/i })).toBeVisible();
    expect(screen.getByLabelText(/authenticator code/i)).toBeVisible();
    expect(screen.queryByLabelText(/^password$/i)).not.toBeInTheDocument();
  });

  it("renders the node GPU tab without assigning by default", async () => {
    window.history.replaceState({}, "", "/node/gpu");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/nodes": {
        status: 200,
        body: {
          items: [
            {
              id: "node-1",
              name: "local",
              status: "available",
              host_os: "Debian GNU/Linux 13 (trixie)",
            },
          ],
        },
      },
      "/api/v1/nodes/node-1/hardware": {
        status: 200,
        body: { status: "ok", inventory: { gpus: [{ id: "gpu0", vendor: "NVIDIA", pci: "0000:02:00.0", driver: "nvidia" }] } },
      },
      "/api/v1/gpus": {
        status: 200,
        body: {
          items: [
            {
              id: "0000:02:00.0",
              pci: "0000:02:00.0",
              vendor: "NVIDIA",
              iommu_group: "12",
              group_members: [
                { pci: "0000:02:00.0", kind: "display" },
                { pci: "0000:02:00.1", kind: "audio" },
              ],
              assignments: [],
            },
          ],
          acs_override: "refused",
          default_devices: [],
          note: "Workloads created without a GPU assignment do not receive /dev/dri.",
          runtime: { host_supported: false, status: "unsupported", cuda: "not_reported", rocm: "not_reported" },
        },
      },
    });

    render(<App />);

    // GPU is part of Summary's hardware; the old address lands there.
    const summary = await screen.findByRole("link", { name: /^summary$/i });
    expect(summary).toHaveAttribute("aria-current", "page");
    expect(await screen.findByText(/0000:02:00.1 audio/i)).toBeVisible();
    expect(await screen.findByText(/creating a workload without a gpu does not attach \/dev\/dri/i)).toBeVisible();
    expect(screen.queryByRole("button", { name: /^assign gpu$/i })).not.toBeInTheDocument();
  });

  it("renders alert settings without inventing a firing state", async () => {
    window.history.replaceState({}, "", "/alerts");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /^alerts$/i })).toBeVisible();
    expect(await screen.findByText(/no alert rules yet/i)).toBeVisible();
    expect(screen.getByText(/^Not configured$/i)).toBeVisible();
    expect(screen.queryByText(/^firing$/i)).not.toBeInTheDocument();
  });

  it("hides Create VM in header search for a viewer", async () => {
    window.history.replaceState({}, "", "/");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: viewer },
      "/api/v1/search": { status: 200, body: { items: [], counts: {}, filters: [] } },
    });

    render(<App />);
    const box = await screen.findByRole("combobox", { name: /search everything/i });
    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    expect(box).toHaveFocus();
    fireEvent.change(box, { target: { value: "create" } });
    expect(await screen.findByRole("option", { name: /create game server/i, hidden: true }).catch(() => null)).toBeNull();
    expect(screen.queryByRole("option", { name: /^create vm$/i })).not.toBeInTheDocument();
    fireEvent.change(box, { target: { value: "tasks" } });
    expect(await screen.findByRole("option", { name: /jump to tasks/i })).toHaveAttribute("href", "/tasks");
  });

  it("lists Create VM in header search for an admin", async () => {
    window.history.replaceState({}, "", "/");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/search": {
        status: 200,
        body: { items: [{ kind: "user", id: "u9", title: "alice", link: "/users?user=u9" }], counts: { user: 1 }, filters: [] },
      },
    });

    render(<App />);
    const box = await screen.findByRole("combobox", { name: /search everything/i });
    fireEvent.focus(box);
    fireEvent.change(box, { target: { value: "create vm" } });
    expect(await screen.findByRole("option", { name: /^create vm$/i })).toHaveAttribute("href", "/workloads/new/vm");
    fireEvent.change(box, { target: { value: "alice" } });
    // Server results are links, so middle-click opens them in a new tab.
    expect(await screen.findByRole("option", { name: /alice/i })).toHaveAttribute("href", "/users?user=u9");
  });

  it("shows imported Compose groups on the OCI page instead of a Stacks page", async () => {
    window.history.replaceState({}, "", "/stacks/st-1");
    mockApi({
      ...defaultRoutes,
      "/api/v1/me": { status: 200, body: admin },
      "/api/v1/stacks": {
        status: 200,
        body: {
          items: [
            {
              id: "st-1",
              name: "demo",
              status: "draft",
              members: [{ id: "m-1", service_name: "web", status: "pending", desired: { image_pin: "nginx:alpine" } }],
            },
          ],
        },
      },
    });

    render(<App />);

    expect(await screen.findByRole("heading", { name: /oci containers/i })).toBeVisible();
    expect(await screen.findByText(/not deployed/i)).toBeVisible();
    expect(screen.getByRole("article", { name: /group demo/i })).toBeVisible();
    expect(window.location.pathname).toBe("/oci");
  });
});
