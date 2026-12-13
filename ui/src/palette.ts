import { itemOnlyPathOpen } from "./nav/sections";
import { hasGrant, hasRoleAccess, type GrantUser, type ItemUser } from "./rbac";

export type PaletteRequire = "mutate" | "audit" | "update" | "groups";

export type PaletteAction = {
  id: string;
  label: string;
  href: string;
  keywords: string[];
  require?: PaletteRequire;
  /** feature hides the action while that optional feature is off. */
  feature?: string;
};

export const PALETTE_ACTIONS: PaletteAction[] = [
  {
    id: "create-vm",
    label: "Create VM",
    href: "/workloads/new/vm",
    keywords: ["virtual", "machine", "qemu", "guest"],
    require: "mutate",
  },
  {
    id: "create-ct",
    label: "Create system container",
    href: "/workloads/new/system-container",
    keywords: ["lxc", "container", "ct"],
    require: "mutate",
  },
  {
    id: "create-oci",
    label: "Create OCI application",
    href: "/workloads/new/oci",
    keywords: ["oci", "containerd", "docker", "image"],
    require: "mutate",
  },
  { id: "dashboard", label: "Dashboard", href: "/", keywords: ["home", "overview"] },
  { id: "workloads", label: "Workloads", href: "/workloads", keywords: ["vm", "container"] },
  { id: "game-servers", label: "Game Servers", href: "/game-servers", keywords: ["minecraft", "valheim", "fivem", "gmod", "game"] },
  {
    id: "create-game-server",
    label: "Create game server",
    href: "/game-servers/create",
    keywords: ["minecraft", "valheim", "fivem", "game", "server"],
    require: "mutate",
  },
  { id: "terminal", label: "Jump to Terminal", href: "/terminal", keywords: ["shell", "pty", "console"] },
  { id: "files", label: "Jump to Files", href: "/files", keywords: ["browse", "upload", "download", "editor"] },
  { id: "oci", label: "OCI Containers", href: "/oci", keywords: ["compose", "multi-container", "oci", "containerd", "group", "stack"] },
  { id: "docker", label: "Docker", href: "/docker", keywords: ["docker", "compose", "container", "engine", "uptime", "health"] },
  { id: "edge", label: "Edge forwarding", href: "/network/edge", keywords: ["edge", "vps", "relay", "forward", "port forward", "wireguard", "tunnel", "public ip", "proxy", "home server"] },
  { id: "hosting", label: "Hosting Provider Integration", href: "/hosting", feature: "hosting", keywords: ["hosting", "provider", "integration", "pool", "resource pool", "billing", "panel", "whmcs", "provision", "api key", "webhook", "reseller"] },
  { id: "ddos", label: "DDoS Protection", href: "/network/ddos", feature: "ddos", keywords: ["ddos", "dos", "flood", "attack", "firewall", "ban", "block", "rate limit", "nftables", "protection"] },
  { id: "cloudflare", label: "Cloudflare", href: "/network/cloudflare", feature: "cloudflare", keywords: ["cloudflare", "tunnel", "dns", "hostname", "domain", "publish", "cloudflared"] },
  { id: "codehold", label: "CodeHold", href: "/codehold", feature: "codehold", keywords: ["codehold", "runner", "actions", "ci", "build", "cli", "ch"] },
  { id: "claude-agent", label: "AI", href: "/ai", feature: "claude_agent", keywords: ["claude", "codex", "chatgpt", "gemini", "agent", "ai", "remote control", "assistant", "code"] },
  { id: "caddy", label: "Caddy", href: "/network/caddy", feature: "caddy", keywords: ["caddy", "reverse proxy", "proxy", "https", "site", "domain"] },
  { id: "nginx", label: "Nginx", href: "/network/nginx", feature: "nginx", keywords: ["nginx", "reverse proxy", "proxy", "server block", "site", "domain"] },
  { id: "uptime", label: "Docker sites (uptime)", href: "/docker/uptime", keywords: ["uptime", "monitor", "url", "health", "recover", "restart", "status", "sites"] },
  {
    id: "import-stack",
    label: "Import Docker Compose",
    href: "/oci",
    keywords: ["compose", "yaml", "docker-compose"],
    require: "mutate",
  },
  {
    id: "templates",
    label: "VM templates",
    href: "/templates",
    keywords: ["clone", "golden", "image"],
    require: "mutate",
  },
  {
    id: "import-export",
    label: "Import / Export",
    href: "/import-export",
    keywords: ["migration", "proxmox", "ovf", "qcow2", "bundle", "export"],
    require: "mutate",
  },
  {
    id: "import-vm",
    label: "Import VM",
    href: "/workloads/import",
    keywords: ["qcow2", "disk", "convert"],
    require: "mutate",
  },
  { id: "tasks", label: "Jump to tasks", href: "/tasks", keywords: ["task", "operation", "job"] },
  { id: "storage", label: "Storage", href: "/storage", keywords: ["pool", "volume", "rbd", "ceph"] },
  { id: "network", label: "Network", href: "/network", keywords: ["bridge", "nic"] },
  { id: "node", label: "Node", href: "/node", keywords: ["host", "hardware"] },
  { id: "cluster", label: "Cluster", href: "/network/cluster", keywords: ["join", "worker", "node", "add node", "vps"] },
  { id: "features", label: "Add Features", href: "/settings/features", keywords: ["modules", "kubernetes", "gpu", "oci", "docker", "integrations", "features"] },
  { id: "kubernetes", label: "Kubernetes", href: "/settings/kubernetes", keywords: ["kubelet", "k8s"] },
  { id: "store", label: "Store", href: "/store", keywords: ["apps", "manifest", "jellyfin"] },
  { id: "automation", label: "Automation", href: "/automation", keywords: ["policy", "storage", "pressure", "migrate"] },
  { id: "ask", label: "Ask", href: "/ask", keywords: ["ai", "assistant", "diagnose"] },
  { id: "plans", label: "Plans", href: "/plans", keywords: ["ai", "approve", "operate", "automate"] },
  { id: "license", label: "License", href: "/settings/license", keywords: ["license", "ee", "key", "activation", "ce"] },
  { id: "docs", label: "Docs", href: "/docs", keywords: ["docs", "install", "backup", "cluster", "store", "ai", "recovery"] },
  { id: "helix", label: "Helix", href: "/iam/helix", keywords: ["helix", "ai", "operator", "agent", "kill switch", "automation", "incident"] },
  { id: "api-access", label: "API Access", href: "/api-access", keywords: ["token", "rest", "service account", "bearer", "api"] },
  { id: "alerts", label: "Alerts", href: "/alerts", keywords: ["notify"] },
  { id: "backups", label: "Backups", href: "/backups", keywords: ["restore"] },
  { id: "account", label: "Account", href: "/me", keywords: ["profile", "ux", "expert"] },
  { id: "certificates", label: "Certificates", href: "/settings/certificates", keywords: ["tls", "https"] },
  { id: "mfa", label: "Authenticator", href: "/settings/mfa", keywords: ["totp", "mfa"] },
  { id: "users", label: "Users", href: "/users", keywords: ["accounts", "rbac", "people", "approvals", "approve"] },
  { id: "roles", label: "Roles & Permissions", href: "/roles", keywords: ["rbac", "superadmin", "admin"] },
  { id: "security", label: "Security", href: "/settings/security", keywords: ["mfa", "lockout", "session"] },
  {
    id: "updates",
    label: "Updates",
    href: "/settings/updates",
    keywords: ["apt", "package"],
    require: "update",
  },
  {
    id: "groups",
    label: "Groups",
    href: "/groups",
    keywords: ["rbac", "members"],
    require: "groups",
  },
  {
    id: "audit",
    label: "Audit Log",
    href: "/audit",
    keywords: ["log", "security"],
    require: "audit",
  },
];

/** requirePerm is the permission each palette requirement stands for. */
const requirePerm: Record<PaletteRequire, string> = {
  mutate: "compute.create",
  update: "updates.manage",
  groups: "identity.group.manage",
  audit: "audit.read",
};

export function paletteAllowed(roles: string[] | undefined, require?: PaletteRequire, user?: GrantUser | null): boolean {
  if (!require) {
    return true;
  }
  const perm = requirePerm[require];
  return Boolean(perm) && hasGrant(user ?? { roles }, perm);
}

/**
 * visiblePaletteActions lists the actions a person may use. With a user
 * that holds no role, only the pages of the items shared with them remain.
 */
export function visiblePaletteActions(roles: string[] | undefined, user?: ItemUser | null): PaletteAction[] {
  if (user && !hasRoleAccess(user)) {
    return PALETTE_ACTIONS.filter((action) => !action.require && itemOnlyPathOpen(action.href, user) && action.href !== "/");
  }
  return PALETTE_ACTIONS.filter((action) => paletteAllowed(roles, action.require, user));
}

export function filterPaletteActions(actions: PaletteAction[], query: string): PaletteAction[] {
  const needle = query.trim().toLowerCase();
  if (!needle) {
    return actions;
  }
  return actions.filter((action) => {
    if (action.label.toLowerCase().includes(needle)) {
      return true;
    }
    if (action.href.toLowerCase().includes(needle)) {
      return true;
    }
    return action.keywords.some((word) => word.includes(needle));
  });
}
