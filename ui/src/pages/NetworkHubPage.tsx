import { useEffect } from "react";
import { SectionScopeProvider } from "../components/PageHeader";
import { useNavDisclosure } from "../nav/NavDisclosure";
import { CloudflarePage } from "./CloudflarePage";
import { DDoSPage } from "./DDoSPage";
import { EdgePage } from "./EdgePage";
import { NetworkPage } from "./NetworkPage";
import { ProxyPage } from "./ProxyPage";

/** Sections of the Network page. Their old addresses (tabs of their own once) scroll to them. */
export type NetworkSection = "networks" | "edge" | "ddos" | "cloudflare" | "caddy" | "nginx";

const SECTIONS: NetworkSection[] = ["edge", "ddos", "cloudflare", "caddy", "nginx"];

/**
 * networkRoute maps a path under /network (and the old Cloudflare path) to
 * the Network page and the section to scroll to. Cluster moved to Node.
 */
export function networkRoute(path: string): { section?: NetworkSection; moved?: string } | null {
  if (path === "/network") {
    return {};
  }
  if (path === "/network/cluster" || path === "/settings/cluster") {
    return { moved: "/node#cluster" };
  }
  if (path === "/cloudflare") {
    return { section: "cloudflare" };
  }
  const part = path.split("/")[2] as NetworkSection | undefined;
  return path.startsWith("/network/") && part && SECTIONS.includes(part) ? { section: part } : null;
}

/**
 * NetworkHubPage is one page for everything network: guest networks and
 * host NICs, Edge forwarding, DDoS Protection, and the optional Cloudflare,
 * Caddy and Nginx sections, one below the other.
 */
export function NetworkHubPage({ section }: { section?: NetworkSection }) {
  const { featureEnabled, features } = useNavDisclosure();
  const known = features.length > 0;
  const ddosOn = featureEnabled.ddos || !known;
  // An optional section opened by its address still shows while its feature is off.
  const show = (id: string) => Boolean(featureEnabled[id]) || section === id;

  useEffect(() => {
    if (!section) {
      return;
    }
    // Wait for the section to render before scrolling to it.
    const timer = setTimeout(() => document.getElementById(section)?.scrollIntoView?.({ block: "start" }), 300);
    return () => clearTimeout(timer);
  }, [section]);

  return (
    <section className="page page-wide net-hub">
      <div id="networks">
        <NetworkPage />
      </div>
      <SectionScopeProvider>
        <div className="net-section">
          <EdgePage embedded />
        </div>
        {ddosOn ? (
          <div className="net-section">
            <DDoSPage embedded />
          </div>
        ) : null}
        {show("cloudflare") ? (
          <div id="cloudflare" className="net-section">
            <CloudflarePage />
          </div>
        ) : null}
        {show("caddy") ? (
          <div id="caddy" className="net-section">
            <ProxyPage kind="caddy" />
          </div>
        ) : null}
        {show("nginx") ? (
          <div id="nginx" className="net-section">
            <ProxyPage kind="nginx" />
          </div>
        ) : null}
      </SectionScopeProvider>
    </section>
  );
}
