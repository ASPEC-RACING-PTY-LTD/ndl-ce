import type { ReactNode } from "react";
import type { IconName } from "../components/Icon";
import { SectionScopeProvider } from "../components/PageHeader";
import { hasGrant } from "../rbac";

type Section = { href: string; label: string; icon: IconName; permissions: string[]; also?: string[] };

const SECTIONS: Section[] = [
  // Users holds approval requests too.
  { href: "/users", label: "Users", icon: "users", permissions: ["users.read", "approvals.view"], also: ["/iam/approvals"] },
  { href: "/iam/access", label: "Access control", icon: "shield", permissions: ["identity.read", "roles.manage", "identity.group.manage"] },
  { href: "/api-access", label: "API access", icon: "key", permissions: ["api_access.manage"] },
  // Helix: SuperAdmins configure it; Admins see its kill switch.
  { href: "/iam/helix", label: "Helix", icon: "key", permissions: ["helix.manage", "helix.kill"] },
];

/** IAM sections the user may open, in bar order. */
export function iamSections(user: { roles?: string[]; grants?: string[] } | null): { href: string; label: string }[] {
  return SECTIONS.filter((s) => s.permissions.some((p) => hasGrant(user, p)));
}

/** IAM pages: their entries live in the Administration sidebar. */
export function IAMLayout({ children }: { children: ReactNode }) {
  return (
    <section className="page page-wide iam-page" aria-label="Identity and Access Management">
      <SectionScopeProvider>{children}</SectionScopeProvider>
    </section>
  );
}
