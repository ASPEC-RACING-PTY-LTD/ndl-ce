import { RequireGrant } from "../components/RequireGrant";
import { APIAccessPage } from "../pages/APIAccessPage";
import { AccessControlPage } from "../pages/AccessControlPage";

export const ACCESS_ROLES_PATH = "/iam/access";
export const ACCESS_API_PATH = "/api-access";

/**
 * AccessControlArea renders Access control (roles and groups) or API access
 * (tokens and service accounts); each has its own entry in the IAM bar.
 */
export function AccessControlArea({ view }: { view: "roles" | "api" }) {
  return (
    <>
      {/* The page bar names the page visually; this names it for screen readers. */}
      <h1 className="visually-hidden">{view === "roles" ? "Access control" : "API access"}</h1>
      {view === "roles" ? (
        <RequireGrant permission="identity.read">
          <AccessControlPage />
        </RequireGrant>
      ) : (
        <RequireGrant permission="api_access.manage">
          <APIAccessPage />
        </RequireGrant>
      )}
    </>
  );
}
