import { describe, expect, it } from "vitest";
import type { Workload } from "./api/phase5";
import type { WorkloadExtra } from "./api/client";
import { FLOW_DISABLED_BY_UPDATE, flowsOffByUpdate } from "./automation/updateDisabled";
import { autoGrid, freeRect } from "./components/TerminalGrid";
import { mergeRows } from "./components/shell/GlobalSearch";
import { modernNav } from "./components/Shell";
import { adminNav, hasAdminArea, inAdminArea } from "./nav/sidebar";
import { createHref, num, str, strMap } from "./instanceTemplates";
import { daysUntil, recentCount } from "./nav/AdminDashboard";
import { createEntries } from "./nav/AreaFrames";
import { ADMIN_SECTIONS, createScope, INSTANCE_SECTIONS, isAdminPath, isInstancePath, visibleSections } from "./nav/sections";
import { featureState, popularityRank } from "./pages/FeaturesPage";
import { filterInstances, parseWidgets } from "./pages/InstanceHomePage";
import { nodeElsewhere, nodeTab, parseLayout, seriesStats } from "./pages/NodePage";
import { validAvatarURL } from "./pages/ProfilePage";
import { groupExtras } from "./workloadExtras";

const superadmin = { roles: ["superadmin"], grants: [] };
const plain = { roles: ["user"], grants: [] };

describe("navigation model", () => {
  it("puts pages in the right area", () => {
    expect(isAdminPath("/users")).toBe(true);
    expect(isAdminPath("/settings/updates")).toBe(true);
    expect(isAdminPath("/admin/theme")).toBe(true);
    expect(isAdminPath("/workloads")).toBe(false);
    expect(isInstancePath("/workloads/abc")).toBe(true);
    expect(isInstancePath("/instance/vms")).toBe(true);
    expect(isInstancePath("/node")).toBe(false);
    expect(isInstancePath("/docker")).toBe(false);
    expect(isAdminPath("/docker/uptime")).toBe(true);
    expect(isAdminPath("/codehold/cli")).toBe(true);
  });

  it("shows only areas a person may open, with features on", () => {
    const all = visibleSections(ADMIN_SECTIONS, superadmin, () => false).map((s) => s.id);
    expect(all).toContain("iam");
    expect(all).not.toContain("intelligence");
    expect(visibleSections(ADMIN_SECTIONS, plain, () => true).map((s) => s.id)).not.toContain("updates");
    const inst = visibleSections(INSTANCE_SECTIONS, superadmin, (id) => id === "gameservers").map((s) => s.id);
    expect(inst).toEqual(["workloads", "vms", "game-servers", "templates", "registries"]);
    // Docker and CodeHold (runners and CLI on one page) live under Infrastructure; Cluster is part of Network.
    const infra = visibleSections(ADMIN_SECTIONS, superadmin, () => true).find((s) => s.id === "infrastructure");
    expect(infra?.children?.map((c) => c.id)).toEqual(["node", "storage", "network", "docker", "codehold", "claude-agent", "databases"]);
    // Settings-like pages and the Audit log live under System.
    const system = visibleSections(ADMIN_SECTIONS, superadmin, () => true).find((s) => s.id === "system");
    expect(system?.children?.map((c) => c.id)).toEqual(expect.arrayContaining(["features", "updates", "appearance", "search", "certificates", "license", "store", "docs", "audit"]));
    expect(all).not.toEqual(expect.arrayContaining(["features", "updates", "appearance", "search", "security", "catalog"]));
    const iam = visibleSections(ADMIN_SECTIONS, superadmin, () => true).find((s) => s.id === "iam");
    expect(iam?.children?.map((c) => c.id)).toEqual(["users", "access", "api-access", "helix"]);
    expect(visibleSections(ADMIN_SECTIONS, superadmin, () => false).find((s) => s.id === "infrastructure")?.children?.map((c) => c.id)).not.toContain("docker");
  });

  it("lists every area in the modern sidebar, one click away", () => {
    const inst = visibleSections(INSTANCE_SECTIONS, superadmin, () => true);
    const admin = visibleSections(ADMIN_SECTIONS, superadmin, () => true);
    const groups = modernNav(inst, admin);
    expect(groups.map((g) => g.label)).toEqual(["Overview", "Compute", "Infrastructure", "Operations", "Hosting", "Intelligence"]);
    const labels = groups.flatMap((g) => g.items.map((i) => i.label));
    expect(labels).toEqual(expect.arrayContaining(["Dashboard", "Workloads", "VMs", "Terminal", "Files", "Storage", "Backups"]));
    expect(labels).not.toContain("Events");
    expect(hasAdminArea(admin)).toBe(true);
    expect(hasAdminArea([])).toBe(false);
    // Administration has its own sidebar, with each System page as an entry.
    const adminGroups = adminNav(admin);
    const adminLabels = adminGroups.flatMap((g) => g.items.map((i) => i.label));
    expect(adminLabels).toEqual(expect.arrayContaining(["Overview", "Users", "Access control", "API access", "Helix", "Add Features", "Updates", "Appearance", "Audit log"]));
    // Exactly one entry is marked for a page, in whichever sidebar shows it.
    for (const path of ["/", "/workloads", "/instance/components", "/storage", "/network", "/settings/cluster"]) {
      expect(inAdminArea(path)).toBe(false);
      expect(groups.flatMap((g) => g.items).filter((i) => i.match(path)).length).toBe(1);
    }
    for (const path of ["/admin", "/users", "/settings/updates", "/api-access", "/iam/helix", "/audit"]) {
      expect(inAdminArea(path)).toBe(true);
      expect(adminGroups.flatMap((g) => g.items).filter((i) => i.match(path)).length).toBe(1);
    }
  });

  it("puts every way to create an instance in Create + only", () => {
    for (const sec of INSTANCE_SECTIONS) {
      for (const c of sec.children ?? []) {
        expect(c.href).not.toMatch(/\/new\/|\/create|\/import/);
      }
    }
    expect(createEntries([], () => true).map((e) => e.href)).toEqual(
      expect.arrayContaining(["/workloads/new/system-container", "/workloads/new/vm", "/workloads/import", "/workloads/new/oci", "/game-servers/create"]),
    );
  });

  it("orders Create + like the Instance bar", () => {
    const on = () => true;
    expect(createEntries(["vms", "workloads", "oci", "game-servers"], on).map((e) => e.section)).toEqual([
      "vms",
      "vms",
      "workloads",
      "oci",
      "oci",
      "oci",
      "game-servers",
      "templates",
      "templates",
      "templates",
      "templates",
    ]);
    expect(createEntries([], (id) => id !== "oci").map((e) => e.section)).not.toContain("oci");
  });

  it("lists only the page's own types in Create +", () => {
    const on = () => true;
    const labels = (path: string) => createEntries([], on, createScope(path)).map((e) => e.label);
    expect(labels("/workloads")).toEqual(["System container", "System container template"]);
    expect(labels("/instance/vms")).toEqual(["Virtual machine", "Import a VM disk", "VM template"]);
    expect(labels("/oci")).toEqual(["OCI container", "OCI app from Compose", "OCI container group", "OCI container template"]);
    expect(labels("/game-servers")).toEqual(["Game server", "Game server template"]);
    expect(labels("/templates")).toEqual(["System container template", "OCI container template", "Game server template", "VM template"]);
    // A page that makes nothing of its own lists everything.
    expect(labels("/registries")).toHaveLength(createEntries([], on).length);
    expect(createEntries([], on, null)).toHaveLength(createEntries([], on).length);
  });
});

describe("header search", () => {
  it("puts pages first and groups server results by kind", () => {
    const rows = mergeRows(
      [{ key: "page:x", title: "Storage", href: "/storage", group: "Pages" }],
      [
        { kind: "user", id: "1", title: "alice", link: "/users?u=1" },
        { kind: "workload", id: "2", title: "web", link: "/workloads/2" },
        { kind: "user", id: "3", title: "bob", link: "/users?u=3" },
      ],
    );
    expect(rows.map((r) => r.title)).toEqual(["Storage", "alice", "bob", "web"]);
    expect(rows[1].group).toBe("Users");
  });
});

describe("terminal grid", () => {
  it("has room for any number of sessions", () => {
    expect(autoGrid(1)).toEqual({ cols: 1, rows: 1 });
    expect(autoGrid(5)).toEqual({ cols: 3, rows: 2 });
    expect(autoGrid(30).cols * autoGrid(30).rows).toBeGreaterThanOrEqual(30);
  });

  it("keeps free places inside the area", () => {
    const r = freeRect({ x: 95, y: -10, w: 50, h: 500, z: 3 }, 0);
    expect(r.x + r.w).toBeLessThanOrEqual(100);
    expect(r.y).toBe(0);
    expect(r.h).toBe(100);
    expect(freeRect(null, 2)).toMatchObject({ w: 48, h: 46 });
  });
});

describe("instance overview", () => {
  const items = [
    { id: "a", name: "web", kind: "system-container", status: "running" },
    { id: "b", name: "db", kind: "vm", status: "stopped" },
    { id: "c", name: "broken", kind: "oci", status: "failed" },
  ] as Workload[];

  it("filters by text, type and status", () => {
    expect(filterInstances(items, "we", "all", "all").map((w) => w.id)).toEqual(["a"]);
    expect(filterInstances(items, "", "vm", "all").map((w) => w.id)).toEqual(["b"]);
    expect(filterInstances(items, "", "all", "stopped").map((w) => w.id)).toEqual(["b", "c"]);
    expect(filterInstances(items, "", "all", "attention").map((w) => w.id)).toEqual(["c"]);
  });

  it("keeps known widgets in order", () => {
    expect(parseWidgets(["running", "nope", "types", "running"])).toEqual(["running", "types"]);
    expect(parseWidgets(null)).toHaveLength(4);
  });
});

describe("node page", () => {
  it("sends old addresses to their new sections", () => {
    // Hardware is part of Summary; metrics, events and logs share one tab.
    expect(nodeTab("/node/gpu")).toBe("summary");
    expect(nodeTab("/node/hardware")).toBe("summary");
    expect(nodeTab("/node/events")).toBe("metrics");
    expect(nodeTab("/node/logs")).toBe("metrics");
    expect(nodeTab("/node/activity")).toBe("metrics");
    expect(nodeTab("/node")).toBe("summary");
    expect(nodeElsewhere("/node/terminal")).toBe("/terminal");
    expect(nodeElsewhere("/node/files")).toBe("/files");
    expect(nodeElsewhere("/node")).toBeNull();
  });

  it("summarises a metric series", () => {
    const st = seriesStats({ name: "cpu", status: "ok", points: [{ time: "", value: 1 }, { time: "", value: 3 }, { time: "", value: 2 }] });
    expect(st).toEqual({ last: 2, min: 1, max: 3, avg: 2 });
    expect(seriesStats({ name: "x", status: "ok", points: [] })).toEqual({});
  });

  it("keeps a saved layout to known sections", () => {
    expect(parseLayout(["b", "zz", "a"], ["a", "b", "c"] as const)).toEqual(["b", "a"]);
    expect(parseLayout(undefined, ["a", "b"] as const)).toEqual(["a", "b"]);
  });
});

describe("components and templates", () => {
  it("groups pickable extras and hides baseline tools", () => {
    const catalog = [
      { id: "curl", name: "curl", description: "", category: "utilities", available: true, baseline: true },
      { id: "docker", name: "Docker", description: "", category: "containers", available: true },
      { id: "redis", name: "Redis", description: "", category: "databases", available: true },
    ] as WorkloadExtra[];
    const groups = groupExtras(catalog);
    expect(groups.map((g) => g.label)).toEqual(["Containers", "Databases"]);
    expect(groups.flatMap((g) => g.items.map((i) => i.id))).not.toContain("curl");
  });

  it("reads template specs safely and links each kind to its create page", () => {
    const spec = { cpus: 2, memory_bytes: -1, image: "nginx", env: { A: "1", B: 2 } };
    expect(num(spec, "cpus")).toBe(2);
    expect(num(spec, "memory_bytes")).toBeUndefined();
    expect(str(spec, "image")).toBe("nginx");
    expect(strMap(spec, "env")).toEqual({ A: "1" });
    expect(createHref({ id: "t 1", kind: "oci", name: "x", spec: {} })).toBe("/workloads/new/oci?template=t%201");
    expect(createHref({ id: "t", kind: "game-server", name: "x", spec: { game_template_id: "mc" } })).toBe("/game-servers/create?template=t&game=mc");
    expect(createHref({ id: "t", kind: "system-container", name: "x", spec: {} })).toBe("/workloads/new/system-container?template=t");
  });
});

describe("other pages", () => {
  it("sorts features by how widely they are used", () => {
    expect(popularityRank("docker")).toBeLessThan(popularityRank("kubernetes"));
    expect(popularityRank("unknown")).toBeGreaterThan(popularityRank("ai"));
  });

  it("takes only https picture addresses", () => {
    expect(validAvatarURL("")).toBe(true);
    expect(validAvatarURL("https://example.com/me.png")).toBe(true);
    expect(validAvatarURL("http://example.com/me.png")).toBe(false);
    expect(validAvatarURL("javascript:alert(1)")).toBe(false);
  });

  it("finds flows the update turned off", () => {
    const flows = [
      { id: "a", name: "a", enabled: false, disabled_reason: FLOW_DISABLED_BY_UPDATE },
      { id: "b", name: "b", enabled: true, disabled_reason: FLOW_DISABLED_BY_UPDATE },
      { id: "c", name: "c", enabled: false, disabled_reason: "failed 5 times" },
    ] as Parameters<typeof flowsOffByUpdate>[0];
    expect(flowsOffByUpdate(flows).map((f) => f.id)).toEqual(["a"]);
  });
});

describe("round 5", () => {
  it("counts the admin dashboard's last day", () => {
    const now = Date.parse("2026-10-20T12:00:00Z");
    expect(recentCount(["2026-10-20T01:00:00Z", "2026-10-18T12:00:00Z", undefined, "bad"], now)).toBe(1);
    expect(daysUntil("2026-10-25T12:00:00Z", now)).toBe(5);
    expect(daysUntil(undefined, now)).toBeNull();
  });

  it("puts template creation in Create + after the instances", () => {
    const entries = createEntries([], () => true);
    const firstTemplate = entries.findIndex((e) => e.group === "Templates");
    expect(firstTemplate).toBeGreaterThan(0);
    expect(entries.slice(firstTemplate).every((e) => e.group === "Templates")).toBe(true);
    expect(entries.map((e) => e.href)).toEqual(expect.arrayContaining(["/templates?new=vm", "/templates?new=system-container", "/oci?new=compose", "/oci?new=group"]));
    expect(createEntries([], (id) => id !== "oci").map((e) => e.href)).not.toContain("/templates?new=oci");
  });

  it("keeps turned-off features apart from installed ones", () => {
    const f = { id: "docker", title: "Docker", enabled: false, installed: true, core: false, package_status: "installed", runtime_status: "installed", starts_runtime: false, kubelet_started: false, workload_count: 0 } as const;
    expect(featureState(f, false)).toBe("disabled");
  });
});
