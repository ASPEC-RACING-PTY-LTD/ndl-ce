import type { NavModule } from "./modules";
import { isIAMPath } from "./modules";
import { isAdminPath, isInstancePath, SYSTEM_PAGES, type Section, type SectionChild } from "./sections";

export type NavGroup = { label: string; items: NavModule[] };

/** Which of the always-present sidebar entries a person may open. */
export type ModernNavShow = { dashboard?: boolean; terminal?: boolean; files?: boolean };

const underPath = (href: string) => {
  const base = href.split(/[?#]/)[0];
  return (p: string) => p === base || p.startsWith(base + "/");
};

function entry(item: Section | SectionChild, group: string): NavModule {
  return { id: item.id, href: item.href, label: item.label, group, match: item.match ?? underPath(item.href) };
}

/** A section's own page first, then its sub-pages, each one click from the sidebar. */
function flatten(s: Section, group: string, ownLabel?: string): NavModule[] {
  const kids = s.children ?? [];
  const own = { ...entry(s, group), label: ownLabel ?? s.label };
  if (kids.length === 0) {
    return [own];
  }
  // A section that is only a heading for its pages (IAM, Infrastructure)
  // lists the pages; one with a home page of its own keeps it on top.
  const ownIsChild = kids.some((c) => c.href === s.href);
  if (ownIsChild) {
    return kids.map((c) => entry(c, group));
  }
  // The section's own matcher covers its pages too; the entry should light
  // up only on its own page so a page entry below it can take the mark.
  const kidPaths = (p: string) => kids.some((c) => (c.match ? c.match(p) : underPath(c.href)(p)));
  return [{ ...own, match: (p) => !kidPaths(p) && own.match(p) }, ...kids.map((c) => entry(c, group))];
}

/**
 * modernNav is the grouped sidebar of the default layout: every area and
 * page a person may open, one click away, with no area bars or dropdowns.
 * `instance` and `admin` are the sections already filtered by visibleSections.
 */
export function modernNav(instance: Section[], admin: Section[], show: ModernNavShow = {}): NavGroup[] {
  const on = (k: keyof ModernNavShow) => show[k] !== false;
  const groups: NavGroup[] = [];

  if (on("dashboard")) {
    groups.push({ label: "Overview", items: [{ id: "dashboard", href: "/", label: "Dashboard", group: "Overview", match: (p) => p === "/" }] });
  }

  const compute: NavModule[] = instance.flatMap((s) => flatten(s, "Compute"));
  if (on("terminal")) {
    compute.push({ id: "terminal", href: "/terminal", label: "Terminal", group: "Compute", match: (p) => p === "/terminal" });
  }
  if (on("files")) {
    compute.push({ id: "files", href: "/files", label: "Files", group: "Compute", match: (p) => p === "/files" });
  }
  if (compute.length) {
    groups.push({ label: "Compute", items: compute });
  }

  const byId = new Map(admin.map((s) => [s.id, s]));
  const infra = byId.get("infrastructure");
  if (infra) {
    groups.push({ label: "Infrastructure", items: flatten(infra, "Infrastructure") });
  }
  const ops = byId.get("operations");
  if (ops) {
    groups.push({ label: "Operations", items: flatten(ops, "Operations") });
  }
  // Hosting Provider Integration, when it is on and the person may see it.
  const hosting = byId.get("hosting");
  if (hosting) {
    groups.push({ label: "Hosting", items: flatten(hosting, "Hosting") });
  }
  const ai = byId.get("intelligence");
  if (ai) {
    groups.push({ label: "Intelligence", items: flatten(ai, "Intelligence") });
  }
  return groups.map((g) => ({ ...g, items: byDefaultOrder(g.label, g.items) }));
}

/** The admin sections a person can open; if any, the sidebar shows one Administration entry. */
export function hasAdminArea(admin: Section[]): boolean {
  return admin.some((s) => s.id === "iam" || s.id === "system");
}

/** inAdminArea reports whether a page belongs to the Administration area, which has its own sidebar. */
export function inAdminArea(path: string): boolean {
  const p = path.split(/[?#]/)[0];
  return (
    p === "/admin" ||
    p.startsWith("/admin/") ||
    isIAMPath(p) ||
    p === "/api-access" ||
    p.startsWith("/api-access/") ||
    SYSTEM_PAGES.some((c) => (c.match ? c.match(p) : p === c.href || p.startsWith(c.href + "/")))
  );
}

const ADMIN_GROUPS: { label: string; ids: string[] }[] = [
  { label: "Administration", ids: ["admin", "audit"] },
  { label: "Access", ids: ["users", "access", "api-access", "helix"] },
  { label: "Platform", ids: ["features", "kubernetes", "updates", "certificates", "license"] },
  { label: "Interface", ids: ["appearance", "search", "store", "docs"] },
];

/**
 * adminNav is the Administration area's own sidebar: the overview, identity
 * and access, and each System page as its own entry, grouped by what they
 * look after. `admin` is the admin sections already filtered by visibleSections.
 */
export function adminNav(admin: Section[]): NavGroup[] {
  const byId = new Map(admin.map((s) => [s.id, s]));
  const pool = new Map<string, NavModule>();
  if (hasAdminArea(admin)) {
    pool.set("admin", { id: "admin", href: "/admin", label: "Overview", group: "Administration", match: (p) => p === "/admin" });
  }
  for (const c of byId.get("iam")?.children ?? []) {
    pool.set(c.id, entry(c, ""));
  }
  for (const c of byId.get("system")?.children ?? []) {
    pool.set(c.id, entry(c, ""));
  }
  return ADMIN_GROUPS.map((g) => ({
    label: g.label,
    items: g.ids.flatMap((id) => {
      const m = pool.get(id);
      return m ? [{ ...m, group: g.label }] : [];
    }),
  })).filter((g) => g.items.length > 0);
}

/** The default order of each group's entries; a person's own order (Shell) overrides it. */
export const DEFAULT_NAV_ORDER: Record<string, string[]> = {
  Compute: ["terminal", "workloads", "files", "game-servers", "vms", "oci", "templates", "components", "registries"],
  Infrastructure: ["node", "storage", "network", "claude-agent", "docker", "codehold", "databases"],
  Operations: ["backups", "alerts", "import-export", "automation"],
};

function byDefaultOrder(group: string, items: NavModule[]): NavModule[] {
  const order = DEFAULT_NAV_ORDER[group];
  if (!order) {
    return items;
  }
  const rank = (id: string) => {
    const i = order.indexOf(id);
    return i < 0 ? order.length : i;
  };
  return items
    .map((m, i) => ({ m, i }))
    .sort((a, b) => rank(a.m.id) - rank(b.m.id) || a.i - b.i)
    .map((x) => x.m);
}

/**
 * hadAreaBar reports whether v1 showed an area bar above this page. Pages
 * kept from v1 (a workload's Terminal and Files) still lay out as they did.
 */
export function hadAreaBar(path: string, nav: string, instanceLayout: string, gameServerPage: boolean): boolean {
  return (instanceLayout === "instance" && isInstancePath(path) && !gameServerPage) || (nav === "modern" && isAdminPath(path));
}
