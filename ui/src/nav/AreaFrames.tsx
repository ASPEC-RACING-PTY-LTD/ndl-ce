import { Fragment, useEffect, useRef, useState, type ReactNode } from "react";
import { Icon } from "../components/Icon";
import { Link } from "../components/Link";
import { usePageNavOrder } from "../components/PageNav";
import { hasGrant } from "../rbac";
import { usePath } from "../router";
import { useSession } from "../session";
import { useNavDisclosure } from "./NavDisclosure";
import { GameServersBarLinks } from "./GameServersBarLinks";
import { isGameServersHomePath } from "./gameServers";
import { CREATE_ENTRIES, createScope, INSTANCE_SECTIONS, visibleSections, type CreateEntry, type Section } from "./sections";

function useSections(sections: Section[]): Section[] {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const { capabilityOn } = useNavDisclosure();
  return visibleSections(sections, user, capabilityOn);
}

/**
 * createEntries lists the "Create +" choices: instances in the order of the
 * person's Instance bar, then templates. With a scope (the page's area) only
 * that area's choices are listed: an instance area gets its own types and
 * their template, the Templates page every template. A scope with no
 * choices of its own, or none, lists everything.
 */
export function createEntries(order: string[], capabilityOn: (id: string) => boolean, scope?: string | null): CreateEntry[] {
  const rank = new Map(order.map((id, i) => [id, i]));
  const at = (e: CreateEntry) => (e.group ? 1000 : 0) + (rank.get(e.section) ?? 99);
  const all = CREATE_ENTRIES.filter((e) => !e.capability || capabilityOn(e.capability)).sort((a, b) => at(a) - at(b));
  if (!scope) {
    return all;
  }
  const scoped = all.filter((e) => (scope === "templates" ? e.group === "Templates" : e.kind === scope));
  return scoped.length > 0 ? scoped : all;
}

/**
 * CreateMenu is the "Create +" button. It lists what the current page makes
 * (its instance types and their template), with every other type one click
 * away under "Show all types".
 */
export function CreateMenu() {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const { capabilityOn } = useNavDisclosure();
  const sections = useSections(INSTANCE_SECTIONS);
  const [ordered] = usePageNavOrder("instance", sections);
  const path = usePath();
  const [open, setOpen] = useState(false);
  const [showAll, setShowAll] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const order = ordered.map((s) => s.id);
  const all = createEntries(order, capabilityOn);
  const scoped = createEntries(order, capabilityOn, createScope(path));
  const entries = showAll ? all : scoped;

  useEffect(() => {
    if (!open) {
      setShowAll(false);
    }
  }, [open]);

  useEffect(() => {
    if (!open) {
      return;
    }
    function onDoc(e: MouseEvent) {
      if (root.current && !root.current.contains(e.target as Node)) {
        setOpen(false);
      }
    }
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") {
        setOpen(false);
      }
    }
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  if (!hasGrant(user, "compute.create") && !hasGrant(user, "gameserver.create")) {
    return null;
  }
  return (
    <div className="menu create-menu" ref={root}>
      <button className="btn btn-primary btn-sm" type="button" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        Create <Icon name="create" size={14} />
      </button>
      {open ? (
        <div className="menu-panel create-menu-panel" role="menu" aria-label="Create">
          {entries.map((e, i) => (
            <Fragment key={e.href}>
              {e.group && entries[i - 1]?.group !== e.group ? (
                <span className="create-menu-group" role="presentation">
                  {e.group}
                </span>
              ) : null}
              <Link href={e.href} role="menuitem" onClick={() => setOpen(false)}>
                {e.label}
              </Link>
            </Fragment>
          ))}
          {!showAll && scoped.length < all.length ? (
            <button type="button" role="menuitem" className="create-menu-more" onClick={() => setShowAll(true)}>
              Show all types
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

/**
 * AreaFrame wraps every page. Areas are reached from the sidebar, so the only
 * bar left is the Game Servers dashboard's views, shown as tabs above it.
 */
export function AreaFrame({ children }: { children: ReactNode }) {
  const path = usePath();
  return (
    <>
      {isGameServersHomePath(path) ? (
        <div className="page-nav is-sub area-views">
          <GameServersBarLinks />
        </div>
      ) : null}
      {children}
    </>
  );
}
