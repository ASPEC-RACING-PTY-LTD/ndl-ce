import type { NavModule } from "./modules";
import { isAdminPath, isInstancePath, type Section, type SectionChild } from "./sections";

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

  const overview: NavModule[] = [];
  if (on("dashboard")) {
    overview.push({ id: "dashboard", href: "/", label: "Dashboard", group: "Overview", match: (p) => p === "/" });
  }
  if (admin.length > 0) {
    overview.push({ id: "admin", href: "/admin", label: "Administration", group: "Overview", match: (p) => p === "/admin" });
  }
  if (overview.length) {
    groups.push({ label: "Overview", items: overview });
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
  const manage: NavModule[] = [];
  const iam = byId.get("iam");
  if (iam) {
    manage.push(...flatten(iam, "Administration"));
  }
  const system = byId.get("system");
  if (system) {
    // System's pages share one tab bar on the page itself.
    manage.push({ ...entry(system, "Administration"), href: system.href, match: system.match ?? underPath(system.href) });
  }
  if (manage.length) {
    groups.push({ label: "Administration", items: manage });
  }
  const ai = byId.get("intelligence");
  if (ai) {
    groups.push({ label: "Intelligence", items: flatten(ai, "Intelligence") });
  }
  return groups;
}

/**
 * hadAreaBar reports whether v1 showed an area bar above this page. Pages
 * kept from v1 (a workload's Terminal and Files) still lay out as they did.
 */
export function hadAreaBar(path: string, nav: string, instanceLayout: string, gameServerPage: boolean): boolean {
  return (instanceLayout === "instance" && isInstancePath(path) && !gameServerPage) || (nav === "modern" && isAdminPath(path));
}
