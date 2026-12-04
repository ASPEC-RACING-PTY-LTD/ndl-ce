import { useEffect, useState, type ReactNode } from "react";
import { useNavDisclosure, useVisibleNav } from "../nav/NavDisclosure";
import { ADMIN_SECTIONS, INSTANCE_SECTIONS, visibleSections } from "../nav/sections";
import { adminNav, hadAreaBar, hasAdminArea, inAdminArea, modernNav, type ModernNavShow, type NavGroup } from "../nav/sidebar";
import { gameServerIdFromPath } from "../nav/gameServers";
import { CreateMenu } from "../nav/AreaFrames";
import { useInstanceLayout, useNavLayout } from "../appearance/state";
import { selectedTargetFromPath, viewFromPath } from "../nav/match";
import { saveLastView } from "../nav/prefs";
import { navigate, usePath } from "../router";
import { useSession } from "../session";
import { hasGrant, hasItemAccess, hasRoleAccess, type ItemKind, type ItemUser } from "../rbac";
import { HostDiskBanner } from "./HostDisk";
import { storageGet, storageSet } from "../storage";
import { BrandMark } from "./BrandMark";
import { Icon, navIcon } from "./Icon";
import { Link } from "./Link";
import { SidebarAccount } from "./shell/SidebarAccount";
import { ContextMenu, useContextMenu } from "./ContextMenu";
import { usePref } from "../prefs";
import { NAV_ORDER_KEY, applyNavOrder, moveNavItem, type NavOrder } from "../nav/disclosure";
import { NotificationBell } from "./shell/NotificationBell";
import { GlobalSearch } from "./shell/GlobalSearch";
import { UpdateBanner } from "./shell/UpdateBanner";

const SIDEBAR_KEY = "ndl-sidebar-collapsed";
const BACK_KEY = "ndl-admin-back";
const CLOSED_GROUPS_KEY = "ndl-sidebar-closed-groups";

export { modernNav };
export type { ModernNavShow };

function loadClosed(): string[] {
  try {
    const raw = JSON.parse(storageGet(CLOSED_GROUPS_KEY) || "[]");
    return Array.isArray(raw) ? raw.filter((v): v is string => typeof v === "string") : [];
  } catch {
    return [];
  }
}

/**
 * modernShow says which always-present sidebar entries a person may open.
 * People without a role see only the entries for items shared with them.
 */
export function modernShow(user: ItemUser | null): ModernNavShow {
  if (hasRoleAccess(user)) {
    return {};
  }
  const has = (kind: ItemKind, perm?: string) => hasItemAccess(user, kind, perm);
  return {
    dashboard: false,
    terminal: has("workload", "terminal.open") || has("node", "terminal.open"),
    files: has("workload", "files.read") || has("node", "files.read"),
  };
}

export function Shell({ children }: { children: ReactNode }) {
  const path = usePath();
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const [collapsed, setCollapsed] = useState(() => {
    const saved = storageGet(SIDEBAR_KEY);
    if (saved === "1") {
      return true;
    }
    if (saved === "0") {
      return false;
    }
    return typeof window !== "undefined" ? window.innerWidth < 1366 : false;
  });

  useEffect(() => {
    if (selectedTargetFromPath(path)) {
      saveLastView(viewFromPath(path));
    }
  }, [path]);

  function toggleSidebar() {
    setCollapsed((cur) => {
      const next = !cur;
      storageSet(SIDEBAR_KEY, next ? "1" : "0");
      return next;
    });
  }

  const [navOrder, setNavOrder] = usePref<NavOrder>(NAV_ORDER_KEY, {});
  const [layout] = useNavLayout();
  const [instanceLayout] = useInstanceLayout();
  const { capabilityOn } = useNavDisclosure();
  const classic = useVisibleNav();
  const instance = visibleSections(INSTANCE_SECTIONS, user, capabilityOn);
  const admin = visibleSections(ADMIN_SECTIONS, user, capabilityOn);
  // Administration has its own sidebar; the main one shows a single entry into it.
  const adminArea = layout !== "classic" && inAdminArea(path);
  const showAdminEntry = layout !== "classic" && !adminArea && hasAdminArea(admin);
  const groups: NavGroup[] = applyNavOrder(layout === "classic" ? classic : adminArea ? adminNav(admin) : modernNav(instance, admin, modernShow(user)), navOrder);
  const [backHref, setBackHref] = useState<string>(() => storageGet(BACK_KEY) || "/");
  useEffect(() => {
    if (!inAdminArea(path)) {
      const here = path + (typeof window !== "undefined" ? window.location.search : "");
      setBackHref(here);
      storageSet(BACK_KEY, here);
    }
  }, [path]);
  const [closed, setClosed] = useState<string[]>(loadClosed);
  const current = groups.flatMap((g) => g.items.map((item) => ({ group: g.label, item }))).find((x) => x.item.match(path));
  const areaBar = hadAreaBar(path, layout, instanceLayout, Boolean(gameServerIdFromPath(path)));

  function toggleGroup(label: string) {
    setClosed((cur) => {
      const next = cur.includes(label) ? cur.filter((l) => l !== label) : [...cur, label];
      storageSet(CLOSED_GROUPS_KEY, JSON.stringify(next));
      return next;
    });
  }
  const navMenu = useContextMenu();
  const [drag, setDrag] = useState<{ group: string; id: string } | null>(null);
  const [dropAt, setDropAt] = useState<{ id: string; after: boolean } | null>(null);

  function moveTo(group: string, ids: string[], id: string, target: string, after: boolean) {
    setNavOrder((cur) => moveNavItem(cur ?? {}, group, ids, id, target, after));
  }

  function moveBy(group: string, ids: string[], id: string, delta: number) {
    const i = ids.indexOf(id);
    const j = i + delta;
    if (i < 0 || j < 0 || j >= ids.length) {
      return;
    }
    moveTo(group, ids, id, ids[j], delta > 0);
  }

  function resetGroup(group: string) {
    setNavOrder((cur) => {
      const next = { ...(cur ?? {}) };
      delete next[group];
      return next;
    });
  }

  return (
    <div className={collapsed ? "shell is-collapsed" : "shell"}>
      <a className="skip-link" href="#main">
        Skip to content
      </a>
      <aside className="sidebar">
        <div className="sidebar-brand">
          <Link href="/" className="brand-mark" aria-label="No-dal">
            <BrandMark size="sidebar" decorative />
          </Link>
          <Link href="/" className="wordmark">
            No-dal
          </Link>
          <span className="edition-badge">CE</span>
          <button
            className="btn btn-ghost btn-sm btn-icon sidebar-collapse"
            type="button"
            aria-expanded={!collapsed}
            aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            title={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            onClick={toggleSidebar}
          >
            <Icon name={collapsed ? "expand" : "collapse"} />
          </button>
        </div>
        <nav className={adminArea ? "sidebar-nav is-admin" : "sidebar-nav"} aria-label={adminArea ? "Administration" : "Appliance"}>
          {adminArea ? (
            <Link href={backHref} className="nav-link nav-back" aria-label="Back" title="Back to the appliance">
              <Icon name="collapse" />
              <span className="nav-link-label">Back</span>
            </Link>
          ) : null}
          {(
            groups.map((group) => {
              const ids = group.items.map((item) => item.id);
              // The group holding the open page always stays open.
              const isClosed = closed.includes(group.label) && current?.group !== group.label;
              const listId = `nav-group-${group.label.toLowerCase().replace(/[^a-z0-9]+/g, "-")}`;
              return (
                <div className={isClosed ? "nav-group is-closed" : "nav-group"} key={group.label}>
                  <button
                    type="button"
                    className="nav-group-label"
                    aria-expanded={!isClosed}
                    aria-controls={listId}
                    onClick={() => toggleGroup(group.label)}
                  >
                    <span>{group.label}</span>
                    <Icon name="chevron-down" size={12} />
                  </button>
                  <div className="nav-group-items" id={listId} hidden={isClosed && !collapsed}>
                  {group.items.map((item, i) => (
                    <Link
                      key={item.href}
                      href={item.href}
                      className={
                        "nav-link" +
                        (drag?.id === item.id ? " is-dragging" : "") +
                        (dropAt?.id === item.id ? (dropAt.after ? " is-drop-after" : " is-drop-before") : "")
                      }
                      aria-label={item.label}
                      title={item.label}
                      aria-current={item.match(path) ? "page" : undefined}
                      aria-keyshortcuts="Alt+ArrowUp Alt+ArrowDown"
                      draggable
                      onDragStart={(e) => {
                        e.dataTransfer.effectAllowed = "move";
                        e.dataTransfer.setData("text/plain", item.label);
                        setDrag({ group: group.label, id: item.id });
                      }}
                      onDragOver={(e) => {
                        // Entries move within their own category only.
                        if (!drag || drag.group !== group.label) {
                          return;
                        }
                        e.preventDefault();
                        const r = e.currentTarget.getBoundingClientRect();
                        const after = e.clientY > r.top + r.height / 2;
                        if (dropAt?.id !== item.id || dropAt.after !== after) {
                          setDropAt({ id: item.id, after });
                        }
                      }}
                      onDragLeave={() => setDropAt((cur) => (cur?.id === item.id ? null : cur))}
                      onDrop={(e) => {
                        e.preventDefault();
                        if (drag && drag.group === group.label && dropAt) {
                          moveTo(group.label, ids, drag.id, item.id, dropAt.after);
                        }
                        setDrag(null);
                        setDropAt(null);
                      }}
                      onDragEnd={() => {
                        setDrag(null);
                        setDropAt(null);
                      }}
                      onKeyDown={(e) => {
                        if (e.altKey && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
                          e.preventDefault();
                          moveBy(group.label, ids, item.id, e.key === "ArrowUp" ? -1 : 1);
                        }
                      }}
                      onContextMenu={(e) =>
                        navMenu.openAt(e, item.label, [
                          { label: "Open", onClick: () => navigate(item.href) },
                          { label: "Open in new tab", onClick: () => window.open(item.href, "_blank", "noopener") },
                          "sep",
                          { label: "Move up", disabled: i === 0, onClick: () => moveBy(group.label, ids, item.id, -1) },
                          { label: "Move down", disabled: i === ids.length - 1, onClick: () => moveBy(group.label, ids, item.id, 1) },
                          { label: `Reset ${group.label} order`, disabled: !navOrder[group.label], onClick: () => resetGroup(group.label) },
                        ])
                      }
                    >
                      <Icon name={navIcon(item.label)} />
                      <span className="nav-link-label">{item.label}</span>
                    </Link>
                  ))}
                  </div>
                </div>
              );
            })
          )}
          {showAdminEntry ? (
            <div className="nav-group nav-admin-entry">
              <Link href="/admin" className="nav-link" aria-label="Administration" title="Administration">
                <Icon name="shield" />
                <span className="nav-link-label">Administration</span>
              </Link>
            </div>
          ) : null}
        </nav>
        <div className="sidebar-footer">
          {user ? <SidebarAccount user={user} collapsed={collapsed} /> : null}
        </div>
      </aside>
      <div className="shell-body">
        <header className="shell-header">
          <nav className="shell-crumbs" aria-label="Location">
            {current ? (
              <>
                <span className="shell-crumb-group">{current.group}</span>
                <span className="shell-crumb-sep" aria-hidden="true">/</span>
                <span className="shell-crumb-page" aria-current="page">
                  {current.item.label}
                </span>
              </>
            ) : null}
          </nav>
          <GlobalSearch />
          <div className="shell-tools">
            {user ? <CreateMenu /> : null}
            {user ? <NotificationBell /> : null}
          </div>
        </header>
        <ContextMenu menu={navMenu.menu} onClose={navMenu.close} />
        <main id="main" className="shell-main" data-area-bar={areaBar ? "" : undefined}>
          <UpdateBanner />
          <HostDiskBanner enabled={hasGrant(user, "storage.read")} />
          {children}
        </main>
      </div>
    </div>
  );
}
