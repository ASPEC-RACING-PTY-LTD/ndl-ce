import { useEffect, type ReactNode } from "react";
import { AuthBrand } from "./components/AuthBrand";
import { Shell } from "./components/Shell";
import { RequireGrant } from "./components/RequireGrant";
import { FeatureGate } from "./components/FeatureGate";
import { AccessControlArea } from "./iam/AccessControlArea";
import { IAMLayout, iamSections } from "./iam/IAMLayout";
import { SystemLayout } from "./nav/SystemLayout";
import { ADMIN_SECTIONS, SYSTEM_PAGES, itemOnlyPathOpen, visibleSections } from "./nav/sections";
import { firstItemArea, hasRoleAccess } from "./rbac";
import { useNavDisclosure } from "./nav/NavDisclosure";
import { ForbiddenPage } from "./pages/ForbiddenPage";
import { DashboardPage } from "./pages/DashboardPage";
import { LoginPage } from "./pages/LoginPage";
import { MePage } from "./pages/MePage";
import { NodePage } from "./pages/NodePage";
import { NotFoundPage } from "./pages/NotFoundPage";
import { SetupPage } from "./pages/SetupPage";
import { RecoverPage } from "./pages/RecoverPage";
import { NetworkHubPage, networkRoute } from "./pages/NetworkHubPage";
import { FilesPage } from "./pages/FilesPage";
import { HostOperatePage } from "./pages/HostOperatePage";
import { TerminalPage } from "./pages/TerminalPage";
import { TerminalWorkspaceProvider } from "./terminal/workspace";
import { TerminalWorkspacePage } from "./pages/TerminalWorkspacePage";
import { FilesWorkspacePage } from "./pages/FilesWorkspacePage";
import { WorkloadCreatePage } from "./pages/WorkloadCreatePage";
import { OciCreatePage } from "./pages/OciCreatePage";
import { WorkloadDetailPage } from "./pages/WorkloadDetailPage";
import { WorkloadDiagnosticsPage } from "./pages/WorkloadDiagnosticsPage";
import { WorkloadStoragePage } from "./pages/WorkloadStoragePage";
import { WorkloadsPage } from "./pages/WorkloadsPage";
import { VmCreatePage } from "./pages/VmCreatePage";
import { TemplatesPage } from "./pages/TemplatesPage";
import { ImportVMPage } from "./pages/ImportVMPage";
import { ImportExportPage } from "./pages/ImportExportPage";
import { ConsolePage } from "./pages/ConsolePage";
import { CertificatePage } from "./pages/CertificatePage";
import { FeaturesPage } from "./pages/FeaturesPage";
import { KubernetesPage } from "./pages/KubernetesPage";
import { StorePage } from "./pages/StorePage";
import { AutomationPage } from "./pages/AutomationPage";
import { UsersArea } from "./iam/UsersArea";
import { AutomationHome } from "./pages/automation/AutomationHome";
import { hostingPage } from "./hosting/HostingRoutes";
import { GameNodesPage } from "./gameservers/GameNodesPage";
import { NotificationsPage } from "./pages/NotificationsPage";
import { FlowEditorPage } from "./pages/automation/FlowEditorPage";
import { RunPage } from "./pages/automation/RunPage";
import { AskPage } from "./pages/AskPage";
import { PlansPage } from "./pages/PlansPage";
import { LicensePage } from "./pages/LicensePage";
import { DocsPage } from "./pages/DocsPage";
import { SnapshotsPage } from "./pages/SnapshotsPage";
import { BackupsPage } from "./pages/BackupsPage";
import { UpdatesPage } from "./pages/UpdatesPage";
import { RegistriesPage } from "./pages/RegistriesPage";
import { AuditPage } from "./pages/AuditPage";
import { GpuPage } from "./pages/GpuPage";
import { OciPage } from "./pages/OciPage";
import { ClaudeAgentPage } from "./pages/ClaudeAgentPage";
import { HelixPage } from "./pages/HelixPage";
import { DatabasesPage } from "./pages/DatabasesPage";
import { CodeholdPage } from "./pages/CodeholdPage";
import { DockerHubPage } from "./pages/DockerHubPage";
import { WorkloadExtensionsPage } from "./pages/WorkloadExtensionsPage";
import { StorageHubPage } from "./pages/StorageHubPage";
import { GameServersHomePage } from "./pages/GameServersHomePage";
import { GameServerCreatePage } from "./pages/GameServerCreatePage";
import { GameServerDetailPage } from "./pages/GameServerDetailPage";
import { AlertsPage } from "./pages/AlertsPage";
import { navigate, usePath } from "./router";
import { isGameServersCreatePath, isGameServersHomePath, legacyGameServersRedirect } from "./nav/gameServers";
import { GameServerFrame } from "./nav/GameServerFrame";
import { NavDisclosureProvider } from "./nav/NavDisclosure";
import { WorkloadFrame } from "./nav/WorkloadFrame";
import { selectedTargetFromPath } from "./nav/match";
import { isGameServersContext } from "./nav/gameServers";
import { SessionProvider, useSession } from "./session";
import { ErrorNotice } from "./components/ErrorNotice";
import { GlobalContextMenu } from "./components/ContextMenu";
import { bindPrefsUser, unbindPrefs } from "./prefs";
import { loadAppearanceDefaults, resetAppearanceDefaults, useInstanceLayout } from "./appearance/state";
import { AdminHome } from "./nav/AdminDashboard";
import { AreaFrame } from "./nav/AreaFrames";
import { ThemePage } from "./pages/ThemePage";
import { ThemeManagementPage } from "./pages/admin/ThemeManagementPage";
import { SearchManagementPage } from "./pages/admin/SearchManagementPage";
import { InstanceHomePage } from "./pages/InstanceHomePage";
import { ComponentsPage } from "./pages/ComponentsPage";
import { ProfilePage, PublicProfilePage } from "./pages/ProfilePage";
import { ensureNodeNicknames } from "./api/client";

function GateNotice({ children }: { children: string }) {
  return (
    <div className="auth-screen">
      <p className="gate-status" role="status">
        {children}
      </p>
    </div>
  );
}

function Redirect({ to }: { to: string }) {
  useEffect(() => {
    navigate(to, { replace: true });
  }, [to]);

  return <GateNotice>Redirecting</GateNotice>;
}

/** HomeRoute is the Dashboard, or the first area holding an item for people without a role. */
function HomeRoute() {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  if (hasRoleAccess(user)) {
    return <DashboardPage />;
  }
  const first = firstItemArea(user);
  if (!first) {
    return <NothingSharedPage />;
  }
  return <Redirect to={first} />;
}

/** NothingSharedPage greets a person without a role who holds no item grant yet. */
function NothingSharedPage() {
  return (
    <section className="page" aria-labelledby="nothing-shared-heading">
      <h1 id="nothing-shared-heading">Nothing shared with you yet</h1>
      <p className="muted">An administrator can share a workload, game server, Docker container or node with your account. It shows here once they do.</p>
    </section>
  );
}

/** AdminRoute is the Administration overview, or its first open area for people without a role. */
function AdminRoute() {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const { capabilityOn } = useNavDisclosure();
  if (hasRoleAccess(user)) {
    return <AdminHome />;
  }
  const first = visibleSections(ADMIN_SECTIONS, user, capabilityOn)[0];
  if (!first) {
    return <ForbiddenPage />;
  }
  return <Redirect to={first.href} />;
}

/** /iam opens the first IAM section the user may see. */
function IAMHome() {
  const session = useSession();
  const first = iamSections(session.status === "ready" ? session.user : null)[0];
  if (!first) {
    return <ForbiddenPage />;
  }
  return <Redirect to={first.href} />;
}

/** WorkloadsRoute is /workloads: system containers only in the Instance layout, everything in the classic one. */
function WorkloadsRoute() {
  const [layout] = useInstanceLayout();
  return <WorkloadsPage fixedKind={layout === "instance" ? "system-container" : undefined} />;
}

/** CodeholdCLIRoute keeps /codehold/cli working: the CLI is a section of the CodeHold page. */
function CodeholdCLIRoute() {
  useEffect(() => {
    window.history.replaceState({}, "", "/codehold");
    const timer = setTimeout(() => document.getElementById("codehold-cli")?.scrollIntoView?.({ block: "start" }), 500);
    return () => clearTimeout(timer);
  }, []);
  return <CodeholdPage />;
}

function matchPage(path: string) {
  if (path === "/me") {
    return <MePage />;
  }
  if (path === "/profile") {
    return <ProfilePage />;
  }
  if (/^\/people\/[^/]+$/.test(path)) {
    return <PublicProfilePage key={path} id={decodeURIComponent(path.split("/")[2])} />;
  }
  if (path === "/theme" || path.startsWith("/theme/")) {
    return <ThemePage />;
  }
  if (path === "/admin") {
    return <AdminRoute />;
  }
  if (path === "/admin/theme") {
    return (
      <RequireGrant permission="settings.appearance.manage">
        <ThemeManagementPage />
      </RequireGrant>
    );
  }
  if (path === "/admin/search") {
    return (
      <RequireGrant permission="search.manage">
        <SearchManagementPage />
      </RequireGrant>
    );
  }
  if (path === "/instance") {
    return <InstanceHomePage />;
  }
  if (path === "/instance/vms") {
    return <WorkloadsPage fixedKind="vm" />;
  }
  if (path === "/instance/components") {
    return <ComponentsPage />;
  }
  if (path === "/codehold/cli") {
    return <CodeholdCLIRoute />;
  }
  if (path === "/tasks") {
    // Tasks live in the Audit Log; this keeps old links working.
    return <AuditPage initialSource="task" />;
  }
  if (path === "/events") {
    // Events were folded into the Audit log.
    return <Redirect to="/audit" />;
  }
  if (path === "/alerts") {
    return <AlertsPage />;
  }
  if (path === "/storage" || path === "/storage/manage") {
    return <StorageHubPage tab={path === "/storage/manage" ? "manage" : "storage"} />;
  }
  const network = networkRoute(path);
  if (network) {
    if (network.moved) {
      // Cluster moved to the Node page; its old addresses still land there.
      return <Redirect to={network.moved} />;
    }
    return <NetworkHubPage section={network.section} />;
  }
  if (path === "/workloads/new/system-container") {
    return <WorkloadCreatePage />;
  }
  if (path === "/workloads/new/oci") {
    return <OciCreatePage />;
  }
  if (path === "/workloads/new/vm") {
    return <VmCreatePage />;
  }
  if (path === "/workloads/import") {
    return <ImportVMPage />;
  }
  const legacyGame = legacyGameServersRedirect(path, window.location.search);
  if (legacyGame) {
    return <Redirect to={legacyGame} />;
  }
  if (path === "/game-servers/fleet") {
    // Fleet was a copy of the server list; bulk actions live there now.
    return <Redirect to="/game-servers" />;
  }
  if (path === "/game-servers/catalogue") {
    return <Redirect to="/game-servers/create" />;
  }
  if (isGameServersHomePath(path)) {
    return <GameServersHomePage />;
  }
  if (isGameServersCreatePath(path)) {
    return <GameServerCreatePage />;
  }
  if (path === "/game-servers/nodes") {
    return <GameNodesPage />;
  }
  if (path.startsWith("/game-servers/")) {
    return (
      <GameServerFrame>
        <GameServerDetailPage />
      </GameServerFrame>
    );
  }
  if (path === "/import-export") {
    return <ImportExportPage />;
  }
  if (path === "/templates") {
    return <TemplatesPage />;
  }
  if (path === "/registries") {
    return <RegistriesPage />;
  }
  if (path === "/files") {
    return <FilesWorkspacePage />;
  }
  if (path === "/terminal") {
    return <TerminalWorkspacePage />;
  }
  if (/^\/workloads\/[^/]+\/console$/.test(path)) {
    return <ConsolePage />;
  }
  if (/^\/workloads\/[^/]+\/terminal$/.test(path)) {
    // Keyed by path so switching workloads starts from a clean state.
    return <TerminalPage key={path} />;
  }
  if (/^\/workloads\/[^/]+\/files$/.test(path)) {
    return <FilesPage />;
  }
  if (/^\/workloads\/[^/]+\/snapshots$/.test(path)) {
    return <SnapshotsPage />;
  }
  if (/^\/nodes\/[^/]+\/terminal$/.test(path)) {
    return <TerminalPage key={path} />;
  }
  if (/^\/nodes\/[^/]+\/files$/.test(path)) {
    return <FilesPage />;
  }
  if (/^\/nodes\/[^/]+$/.test(path)) {
    return <HostOperatePage />;
  }
  if (/^\/workloads\/[^/]+\/gpus$/.test(path)) {
    return <GpuPage />;
  }
  if (/^\/workloads\/[^/]+\/diagnostics$/.test(path)) {
    return <WorkloadDiagnosticsPage />;
  }
  if (/^\/workloads\/[^/]+\/extensions$/.test(path)) {
    return <WorkloadExtensionsPage />;
  }
  if (/^\/workloads\/[^/]+\/storage$/.test(path)) {
    return <WorkloadStoragePage />;
  }
  if (path.startsWith("/workloads/") && path !== "/workloads") {
    return <WorkloadDetailPage />;
  }
  if (path === "/workloads") {
    return <WorkloadsRoute />;
  }
  if (path === "/uptime" || path === "/docker/uptime") {
    // Uptime lives on the Docker page; the old address still lands there.
    if (path === "/uptime") {
      window.history.replaceState({}, "", "/docker/uptime");
    }
    return <DockerHubPage tab="uptime" />;
  }
  if (path === "/codehold") {
    return <CodeholdPage />;
  }
  if (path === "/claude-agent") {
    return <Redirect to="/ai" />;
  }
  if (path === "/ai") {
    return <ClaudeAgentPage />;
  }
  if (path === "/databases") {
    return (
      <RequireGrant anyPermission={["databases.manage"]}>
        <DatabasesPage />
      </RequireGrant>
    );
  }
  if (path === "/oci") {
    return <OciPage />;
  }
  if (path === "/stacks" || path.startsWith("/stacks/")) {
    // Stacks became OCI container groups; old links land on the OCI page.
    window.history.replaceState({}, "", "/oci");
    return <OciPage />;
  }
  if (path === "/docker/deploy") {
    return <DockerHubPage tab="deploy" />;
  }
  if (path === "/docker" || path.startsWith("/docker/")) {
    return <DockerHubPage tab="docker" />;
  }
  if (path === "/node" || path.startsWith("/node/")) {
    return <NodePage />;
  }
  if (path === "/settings/features") {
    return (
      <RequireGrant permission="feature.manage">
        <FeaturesPage />
      </RequireGrant>
    );
  }
  if (path === "/settings/kubernetes") {
    return (
      <RequireGrant permission="feature.manage">
        <KubernetesPage />
      </RequireGrant>
    );
  }
  if (path === "/store") {
    return <StorePage />;
  }
  const hosting = hostingPage(path);
  if (hosting) {
    return hosting;
  }
  if (path === "/automation") {
    return <AutomationHome />;
  }
  if (path === "/automation/policies") {
    return <AutomationPage />;
  }
  if (/^\/automation\/flows\/[^/]+$/.test(path)) {
    return <FlowEditorPage key={path} />;
  }
  if (/^\/automation\/runs\/[^/]+$/.test(path)) {
    return <RunPage key={path} />;
  }
  if (path === "/ask") {
    return <AskPage />;
  }
  if (path === "/plans") {
    return <PlansPage />;
  }
  if (path === "/settings/license") {
    return (
      <RequireGrant permission="settings.license.manage">
        <LicensePage />
      </RequireGrant>
    );
  }
  if (path === "/docs") {
    return <DocsPage />;
  }
  if (path === "/settings/certificates") {
    return (
      <RequireGrant permission="settings.tls.manage">
        <CertificatePage />
      </RequireGrant>
    );
  }
  if (path === "/settings/updates") {
    return (
      <RequireGrant permission="updates.manage">
        <UpdatesPage />
      </RequireGrant>
    );
  }
  if (path === "/settings/security" || path === "/roles/assignments") {
    // Security moved to the Users page (MFA policy); Assignments live on Users.
    return <Redirect to="/users" />;
  }
  if (path === "/settings/mfa") {
    // MFA moved to Account → Security; the old address still lands there.
    return <Redirect to="/me?tab=security" />;
  }
  if (path === "/groups" || path === "/roles" || path === "/roles/permissions") {
    return <Redirect to="/iam/access" />;
  }
  if (path === "/iam/helix") {
    return (
      <IAMLayout>
        <RequireGrant anyPermission={["helix.manage", "helix.kill"]}>
          <HelixPage />
        </RequireGrant>
      </IAMLayout>
    );
  }
  if (path === "/iam/access") {
    return (
      <IAMLayout>
        <AccessControlArea view="roles" />
      </IAMLayout>
    );
  }
  if (path === "/iam/approvals") {
    // Approvals are part of the Users page; the old address scrolls to them.
    window.history.replaceState({}, "", "/users");
    return (
      <IAMLayout>
        <RequireGrant permission="approvals.view">
          <UsersArea focus="approvals" />
        </RequireGrant>
      </IAMLayout>
    );
  }
  if (path === "/notifications") {
    return <NotificationsPage />;
  }
  if (path === "/audit") {
    // Without audit.read the page shows tasks only.
    return <AuditPage />;
  }
  if (path === "/iam") {
    return <IAMHome />;
  }
  if (path === "/users") {
    return (
      <IAMLayout>
        <RequireGrant anyPermission={["users.read", "approvals.view"]}>
          <UsersArea />
        </RequireGrant>
      </IAMLayout>
    );
  }
  if (path === "/backups") {
    return <BackupsPage />;
  }
  if (path === "/api-access") {
    // API access lives under Access control; its address is kept for bookmarks.
    return (
      <IAMLayout>
        <AccessControlArea view="api" />
      </IAMLayout>
    );
  }
  if (path === "/") {
    return <HomeRoute />;
  }
  return <NotFoundPage />;
}

/** Workload pages carry the workload's own tab bar; System pages share the System sub-bar. */
function withFrame(path: string, page: ReactNode): ReactNode {
  if (SYSTEM_PAGES.some((c) => (c.match ? c.match(path) : path === c.href))) {
    return <SystemLayout>{page}</SystemLayout>;
  }
  const selected = selectedTargetFromPath(path);
  if (selected?.kind !== "workload" || isGameServersContext(path)) {
    return page;
  }
  return <WorkloadFrame id={selected.id}>{page}</WorkloadFrame>;
}

function AppRoutes() {
  const path = usePath();
  const session = useSession();

  if (session.status === "loading") {
    return <GateNotice>Loading</GateNotice>;
  }

  if (session.status === "error") {
    return (
      <div className="auth-screen">
        <AuthBrand />
        <main className="panel auth-panel" aria-labelledby="session-error-heading">
          <h1 id="session-error-heading">Cannot reach the appliance</h1>
          <ErrorNotice error={session.message} />
          <button className="btn btn-primary" type="button" onClick={() => void session.refresh()}>
            Try again
          </button>
        </main>
      </div>
    );
  }

  if (path === "/setup/recover") {
    // The page checks for itself whether recovery is still possible, and
    // stays up through the restart that ends it.
    return <RecoverPage />;
  }

  if (path === "/setup") {
    if (!session.setupOpen) {
      return <Redirect to="/login" />;
    }
    return <SetupPage />;
  }

  if (path === "/login") {
    if (session.user) {
      return <Redirect to="/" />;
    }
    return <LoginPage />;
  }

  if (!session.user) {
    return <Redirect to={session.setupOpen ? "/setup" : "/login"} />;
  }

  return (
    <NavDisclosureProvider>
      <Shell>
        <TerminalWorkspaceProvider>
          <AreaFrame>{withFrame(path, <ItemOnlyGate path={path} />)}</AreaFrame>
        </TerminalWorkspaceProvider>
      </Shell>
    </NavDisclosureProvider>
  );
}

/**
 * ItemOnlyGate draws the page. People without a role reach only their own
 * account and the areas holding items shared with them; other addresses
 * show the "no access" page instead of a page full of refused requests.
 */
function ItemOnlyGate({ path }: { path: string }) {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  if (!hasRoleAccess(user) && !itemOnlyPathOpen(path, user)) {
    return <ForbiddenPage />;
  }
  // Item grants stand in for the feature list, which is closed to people without a role.
  if (!hasRoleAccess(user)) {
    return <>{matchPage(path)}</>;
  }
  return <FeatureGate path={path}>{matchPage(path)}</FeatureGate>;
}

/** PrefsBinder loads the signed-in user's saved interface preferences. */
function PrefsBinder() {
  const session = useSession();
  const user = session.status === "ready" ? session.user : null;
  const uid = user?.user_id ?? "";
  useEffect(() => {
    if (session.status !== "ready") {
      return;
    }
    if (user) {
      bindPrefsUser(user.user_id, user.ui_prefs);
      // Node nicknames show on every page, including ones that never list nodes.
      void ensureNodeNicknames(true);
    } else {
      unbindPrefs();
    }
    // Rebinding on every profile change would reset unsaved preferences.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session.status, uid]);
  return null;
}

/** AppearanceBinder loads the theme and layouts an admin set for this person. */
function AppearanceBinder() {
  const session = useSession();
  const uid = session.status === "ready" ? (session.user?.user_id ?? "") : "";
  useEffect(() => {
    if (uid) {
      void loadAppearanceDefaults();
    } else {
      resetAppearanceDefaults();
    }
  }, [uid]);
  return null;
}

export function App() {
  return (
    <SessionProvider>
      <PrefsBinder />
      <AppearanceBinder />
      <GlobalContextMenu />
      <AppRoutes />
    </SessionProvider>
  );
}
