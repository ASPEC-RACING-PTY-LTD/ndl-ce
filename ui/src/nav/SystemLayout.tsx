import type { ReactNode } from "react";

/**
 * SystemLayout wraps the System pages (Add Features, Updates, Appearance,
 * Search, Certificates, License, Store, Docs and the Audit log). Each has its
 * own entry in the Administration sidebar, so there is no sub-bar.
 */
export function SystemLayout({ children }: { children: ReactNode }) {
  return <>{children}</>;
}
