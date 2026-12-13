import type { ReactNode } from "react";

export type IconName =
  | "x"
  | "shield"
  | "key"
  | "users"
  | "grip"
  | "sort"
  | "sort-up"
  | "sort-down"
  | "transfer"
  | "lock"
  | "backups"
  | "chevron-down"
  | "dashboard"
  | "workloads"
  | "node"
  | "storage"
  | "network"
  | "tasks"
  | "events"
  | "start"
  | "stop"
  | "restart"
  | "terminal"
  | "files"
  | "snapshots"
  | "settings"
  | "edit"
  | "create"
  | "delete"
  | "search"
  | "more"
  | "success"
  | "warning"
  | "error"
  | "info"
  | "account"
  | "activity"
  | "collapse"
  | "expand"
  | "mark-ok"
  | "mark-warn"
  | "mark-bad"
  | "mark-info"
  | "mark-neutral"
  | "diagnostics"
  | "game"
  | "sun"
  | "moon"
  | "monitor"
  | "palette"
  | "columns"
  | "cloud"
  | "globe"
  | "logout"
  | "check"
  | "bell"
  | "database"
  | "flow"
  | "layers"
  | "chat"
  | "box"
  | "registry"
  | "cpu"
  | "plan";

const PATHS: Record<IconName, ReactNode> = {
  database: (
    <>
      <ellipse cx="8" cy="3.8" rx="5" ry="1.8" />
      <path d="M3 3.8v8.4c0 1 2.2 1.8 5 1.8s5-.8 5-1.8V3.8M3 8c0 1 2.2 1.8 5 1.8S13 9 13 8" />
    </>
  ),
  flow: (
    <>
      <rect x="1.8" y="2.2" width="4.4" height="3.4" rx=".8" />
      <rect x="9.8" y="10.4" width="4.4" height="3.4" rx=".8" />
      <path d="M6.2 3.9h2.6a1.6 1.6 0 0 1 1.6 1.6v1.6M12 8.4v2M8 12.1H5.6A1.6 1.6 0 0 1 4 10.5V5.6" />
    </>
  ),
  layers: <path d="m8 2 6 3.2-6 3.2-6-3.2L8 2zM2 8.1l6 3.2 6-3.2M2 11l6 3.2 6-3.2" />,
  chat: <path d="M2.5 3.5h11v7.2H7.2L4.4 13v-2.3H2.5V3.5zM5 6.2h6M5 8.2h4" />,
  box: <path d="m8 1.8 5.6 3v6.4L8 14.2l-5.6-3V4.8L8 1.8zM2.6 4.9 8 7.9l5.4-3M8 7.9v6.2" />,
  registry: (
    <>
      <rect x="2" y="2.5" width="12" height="4" rx=".8" />
      <rect x="2" y="9.5" width="12" height="4" rx=".8" />
      <path d="M4.5 4.5h.01M4.5 11.5h.01M7 4.5h4M7 11.5h4" />
    </>
  ),
  cpu: (
    <>
      <rect x="4" y="4" width="8" height="8" rx="1" />
      <path d="M6.5 6.5h3v3h-3zM6 1.8V4M10 1.8V4M6 12v2.2M10 12v2.2M1.8 6H4M1.8 10H4M12 6h2.2M12 10h2.2" />
    </>
  ),
  plan: <path d="M3 2.5h10v11H3zM5.5 5.5h5M5.5 8h5M5.5 10.5h3" />,
  shield: <path d="M8 1.8 13 3.6v4c0 3.2-2.1 5.6-5 6.6-2.9-1-5-3.4-5-6.6v-4L8 1.8zM5.8 8l1.6 1.6 2.9-3" />,
  key: (
    <>
      <circle cx="5.5" cy="10.5" r="2.7" />
      <path d="M7.4 8.6 13.2 2.8M11.2 4.8l1.6 1.6M9.6 6.4l1.2 1.2" />
    </>
  ),
  users: (
    <>
      <circle cx="6" cy="5.6" r="2.3" />
      <path d="M1.8 13c.5-2.3 2.2-3.6 4.2-3.6s3.7 1.3 4.2 3.6M10.6 3.6a2.2 2.2 0 0 1 0 4.2M12 9.6c1.2.5 2 1.7 2.2 3.4" />
    </>
  ),
  grip: (
    <>
      <circle cx="6" cy="4" r=".9" fill="currentColor" stroke="none" />
      <circle cx="10" cy="4" r=".9" fill="currentColor" stroke="none" />
      <circle cx="6" cy="8" r=".9" fill="currentColor" stroke="none" />
      <circle cx="10" cy="8" r=".9" fill="currentColor" stroke="none" />
      <circle cx="6" cy="12" r=".9" fill="currentColor" stroke="none" />
      <circle cx="10" cy="12" r=".9" fill="currentColor" stroke="none" />
    </>
  ),
  sort: <path d="M5.5 6 8 3.5 10.5 6M5.5 10 8 12.5 10.5 10" />,
  sun: (
    <>
      <circle cx="8" cy="8" r="2.8" />
      <path d="M8 1.5v1.6M8 12.9v1.6M1.5 8h1.6M12.9 8h1.6M3.4 3.4l1.1 1.1M11.5 11.5l1.1 1.1M3.4 12.6l1.1-1.1M11.5 4.5l1.1-1.1" />
    </>
  ),
  moon: <path d="M13.2 9.6A5.6 5.6 0 0 1 6.4 2.8a5.6 5.6 0 1 0 6.8 6.8z" />,
  monitor: (
    <>
      <rect x="1.8" y="2.6" width="12.4" height="8.4" rx="1.2" />
      <path d="M5.8 13.6h4.4M8 11v2.6" />
    </>
  ),
  palette: (
    <>
      <path d="M8 1.8a6.2 6.2 0 1 0 0 12.4c.9 0 1.3-.6 1.1-1.3-.3-.9.3-1.7 1.2-1.7h1.4a2.5 2.5 0 0 0 2.5-2.5A6.4 6.4 0 0 0 8 1.8z" />
      <circle cx="4.9" cy="7.4" r=".8" fill="currentColor" stroke="none" />
      <circle cx="7" cy="4.6" r=".8" fill="currentColor" stroke="none" />
      <circle cx="10.3" cy="5.2" r=".8" fill="currentColor" stroke="none" />
    </>
  ),
  columns: <path d="M2.2 3h11.6v10H2.2zM6.1 3v10M9.9 3v10" />,
  cloud: <path d="M4.6 12.6h7a2.9 2.9 0 0 0 .4-5.8 4 4 0 0 0-7.7.9 2.5 2.5 0 0 0 .3 4.9z" />,
  globe: (
    <>
      <circle cx="8" cy="8" r="6.2" />
      <path d="M1.8 8h12.4M8 1.8c1.7 1.8 2.5 3.9 2.5 6.2S9.7 12.4 8 14.2C6.3 12.4 5.5 10.3 5.5 8S6.3 3.6 8 1.8z" />
    </>
  ),
  logout: <path d="M6.2 2.5H3.4v11h2.8M10.2 5l3 3-3 3M13.2 8H6" />,
  check: <path d="m3.2 8.4 3 3 6.6-6.8" />,
  x: <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" />,
  bell: <path d="M4 11.2V7.4a4 4 0 0 1 8 0v3.8l1.2 1.4H2.8L4 11.2zM6.6 13.8a1.5 1.5 0 0 0 2.8 0" />,
  "sort-up": <path d="M5 9.5 8 6.5 11 9.5" />,
  "sort-down": <path d="M5 6.5 8 9.5 11 6.5" />,
  transfer: <path d="M2.8 5.2h9.4L9.6 2.6M13.2 10.8H3.8l2.6 2.6" />,
  lock: (
    <>
      <rect x="3.2" y="7" width="9.6" height="6.6" rx="1.2" />
      <path d="M5.4 7V5.2a2.6 2.6 0 0 1 5.2 0V7" />
    </>
  ),
  backups: (
    <>
      <path d="M2.8 4.2c0-1 2.3-1.8 5.2-1.8s5.2.8 5.2 1.8v7.6c0 1-2.3 1.8-5.2 1.8s-5.2-.8-5.2-1.8V4.2z" />
      <path d="M2.8 4.2c0 1 2.3 1.8 5.2 1.8s5.2-.8 5.2-1.8M2.8 8c0 1 2.3 1.8 5.2 1.8s5.2-.8 5.2-1.8" />
    </>
  ),
  "chevron-down": <path d="M4.5 6.5 8 10l3.5-3.5" />,
  dashboard: (
    <>
      <rect x="2" y="2" width="5" height="5" rx="0.8" />
      <rect x="9" y="2" width="5" height="5" rx="0.8" />
      <rect x="2" y="9" width="5" height="5" rx="0.8" />
      <rect x="9" y="9" width="5" height="5" rx="0.8" />
    </>
  ),
  workloads: (
    <>
      <rect x="3" y="3.5" width="10" height="3" rx="0.6" />
      <rect x="3" y="8.5" width="10" height="3" rx="0.6" />
    </>
  ),
  node: (
    <>
      <rect x="2.5" y="2.5" width="11" height="11" rx="1.2" />
      <path d="M5 6h6M5 8.5h6M5 11h3.5" />
    </>
  ),
  storage: (
    <>
      <ellipse cx="8" cy="4.2" rx="5" ry="1.8" />
      <path d="M3 4.2v7.6c0 1 2.2 1.8 5 1.8s5-.8 5-1.8V4.2" />
      <path d="M3 8c0 1 2.2 1.8 5 1.8s5-.8 5-1.8" />
    </>
  ),
  network: (
    <>
      <circle cx="4" cy="8" r="1.6" />
      <circle cx="12" cy="4.5" r="1.6" />
      <circle cx="12" cy="11.5" r="1.6" />
      <path d="M5.4 7.3 10.5 5.1M5.4 8.7 10.5 10.9" />
    </>
  ),
  tasks: (
    <>
      <path d="M3.5 4.5h9M3.5 8h9M3.5 11.5h6" />
      <path d="M11.2 10.4 12.2 11.5 14.2 9.2" />
    </>
  ),
  events: (
    <>
      <circle cx="8" cy="8" r="2" />
      <circle cx="8" cy="8" r="5" />
    </>
  ),
  game: (
    <>
      <rect x="2" y="5" width="12" height="7" rx="2" />
      <path d="M5.5 8.5h2M6.5 7.5v2" />
      <path d="M10.2 7.8h.01M11.7 9.3h.01" />
    </>
  ),
  start: <path d="M5 3.5v9l8-4.5z" />,
  stop: <rect x="4.2" y="4.2" width="7.6" height="7.6" rx="0.8" />,
  restart: <path d="M12.5 8A4.5 4.5 0 1 1 11 4.2M12.5 2.8v3.2H9.4" />,
  terminal: <path d="M3.5 5 6.5 8 3.5 11M8.5 11.5h4" />,
  files: (
    <>
      <path d="M2.8 5.2V12a1 1 0 0 0 1 1h8.4a1 1 0 0 0 1-1V6.2a1 1 0 0 0-1-1H8.2L7 3.8H3.8a1 1 0 0 0-1 1.4z" />
    </>
  ),
  snapshots: (
    <>
      <rect x="3" y="5.5" width="10" height="7" rx="1" />
      <path d="M5 5.5V4.4A1.4 1.4 0 0 1 6.4 3h3.2A1.4 1.4 0 0 1 11 4.4V5.5" />
    </>
  ),
  settings: (
    <>
      <circle cx="8" cy="8" r="2" />
      <path d="M8 2.6v1.6M8 11.8v1.6M2.6 8h1.6M11.8 8h1.6M4.1 4.1l1.1 1.1M10.8 10.8l1.1 1.1M11.9 4.1l-1.1 1.1M5.2 10.8l-1.1 1.1" />
    </>
  ),
  edit: (
    <>
      <path d="M10.6 3.2 12.8 5.4 6.1 12.1H4v-2.1z" />
      <path d="M9.4 4.6 11.4 6.6" />
    </>
  ),
  create: <path d="M8 3.2v9.6M3.2 8h9.6" />,
  delete: (
    <>
      <path d="M3.4 5h9.2M6 5V3.8h4V5M5 5l.5 7.2h5L11 5" />
    </>
  ),
  search: (
    <>
      <circle cx="7" cy="7" r="3.4" />
      <path d="m10 10 3 3" />
    </>
  ),
  more: (
    <>
      <circle cx="4" cy="8" r="0.9" fill="currentColor" stroke="none" />
      <circle cx="8" cy="8" r="0.9" fill="currentColor" stroke="none" />
      <circle cx="12" cy="8" r="0.9" fill="currentColor" stroke="none" />
    </>
  ),
  success: <path d="M3.4 8.2 6.4 11.2 12.6 4.8" />,
  warning: <path d="M8 2.8 14.2 13.4H1.8L8 2.8zM8 6.6v3.2M8 11.4v.8" />,
  error: (
    <>
      <circle cx="8" cy="8" r="5.2" />
      <path d="m5.6 5.6 4.8 4.8M10.4 5.6 5.6 10.4" />
    </>
  ),
  info: (
    <>
      <circle cx="8" cy="8" r="5.2" />
      <path d="M8 7.2V11M8 5.2v.6" />
    </>
  ),
  account: (
    <>
      <circle cx="8" cy="6" r="2.2" />
      <path d="M3.4 13c.6-2.4 2.3-3.6 4.6-3.6s4 1.2 4.6 3.6" />
    </>
  ),
  activity: (
    <>
      <circle cx="8" cy="8" r="5.2" />
      <path d="M8 4.8V8l2.2 1.4" />
    </>
  ),
  diagnostics: <path d="M1.8 8.4h2.8l1.6-4 2.6 7.4 1.8-3.4h3.6" />,
  collapse: <path d="M10 3.5 5.5 8 10 12.5" />,
  expand: <path d="M6 3.5 10.5 8 6 12.5" />,
  "mark-ok": <circle cx="8" cy="8" r="4" fill="currentColor" stroke="none" />,
  "mark-warn": <path d="M8 3.2 13.4 12.6H2.6L8 3.2z" fill="currentColor" stroke="none" />,
  "mark-bad": <rect x="4" y="4" width="8" height="8" rx="1" fill="currentColor" stroke="none" />,
  "mark-info": <circle cx="8" cy="8" r="4" fill="currentColor" stroke="none" />,
  "mark-neutral": <circle cx="8" cy="8" r="3.2" />,
};

export function Icon({
  name,
  size = 16,
  className,
}: {
  name: IconName;
  size?: number;
  className?: string;
}) {
  return (
    <svg
      className={className ? `icon ${className}` : "icon"}
      width={size}
      height={size}
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {PATHS[name]}
    </svg>
  );
}

export function navIcon(label: string): IconName {
  switch (label) {
    case "Dashboard":
      return "dashboard";
    case "Workloads":
    case "Instance":
      return "workloads";
    case "Administration":
      return "shield";
    case "Game Servers":
      return "game";
    case "Terminal":
      return "terminal";
    case "Files":
      return "files";
    case "Uptime":
      return "activity";
    case "OCI Containers":
      return "cloud";
    case "Node":
      return "node";
    case "Storage":
      return "storage";
    case "CodeHold Runners":
      return "activity";
    case "Network":
      return "network";
    case "Tasks":
      return "tasks";
    case "Events":
      return "events";
    case "Add Features":
      return "settings";
    case "API Access":
    case "API access":
      return "key";
    case "Users":
      return "users";
    case "IAM":
      return "shield";
    case "Import / Export":
      return "transfer";
    case "Backups":
      return "backups";
    case "Roles & Permissions":
      return "settings";
    case "Updates":
      return "restart";
    case "License":
      return "key";
    case "Audit log":
      return "events";
    case "Appearance":
      return "palette";
    case "Search":
      return "search";
    case "Certificates":
      return "lock";
    case "Store":
      return "cloud";
    case "Kubernetes":
      return "network";
    case "Docs":
      return "files";
    case "Security":
      return "lock";
    case "Audit Log":
      return "events";
    case "Groups":
      return "users";
    case "VMs":
      return "monitor";
    case "Templates":
      return "layers";
    case "Registries":
      return "registry";
    case "Components":
      return "box";
    case "Docker":
      return "box";
    case "CodeHold":
      return "flow";
    case "AI":
    case "Claude Agent":
      return "chat";
    case "Databases":
      return "database";
    case "Alerts":
      return "bell";
    case "Automation":
      return "flow";
    case "Access control":
      return "key";
    case "Helix":
      return "lock";
    case "System":
      return "settings";
    case "Ask":
      return "chat";
    case "Plans":
      return "plan";
    case "Overview":
      return "dashboard";
    default:
      return "info";
  }
}
