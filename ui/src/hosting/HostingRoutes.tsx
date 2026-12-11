import { RequireGrant } from "../components/RequireGrant";
import { HostingCredentialsPage, HostingDocsPage, HostingIntegrationPage, HostingIntegrationsPage, HostingWebhooksPage } from "./IntegrationPages";
import { HostingActivityPage, HostingOverviewPage, HostingSettingsPage, HostingTasksPage, HostingTemplatesPage } from "./OverviewPages";
import { HostingPoolPage, HostingPoolsPage, HostingServerPage, HostingServersPage } from "./PoolServerPages";
import "./hosting.css";

/** hostingPage picks the Hosting page for a path, or null when the path is not one. */
export function hostingPage(path: string) {
  if (path !== "/hosting" && !path.startsWith("/hosting/")) {
    return null;
  }
  const rest = path.slice("/hosting".length).replace(/^\//, "");
  const [section, id] = rest.split("/");
  let page;
  switch (section) {
    case "":
      page = <HostingOverviewPage />;
      break;
    case "integrations":
      page = id ? <HostingIntegrationPage key={id} id={decodeURIComponent(id)} /> : <HostingIntegrationsPage />;
      break;
    case "pools":
      page = id ? <HostingPoolPage key={id} id={decodeURIComponent(id)} /> : <HostingPoolsPage />;
      break;
    case "servers":
      page = id ? <HostingServerPage key={id} id={decodeURIComponent(id)} /> : <HostingServersPage />;
      break;
    case "templates":
      page = <HostingTemplatesPage />;
      break;
    case "tasks":
      page = <HostingTasksPage />;
      break;
    case "credentials":
      page = <HostingCredentialsPage />;
      break;
    case "webhooks":
      page = <HostingWebhooksPage />;
      break;
    case "activity":
      page = <HostingActivityPage />;
      break;
    case "settings":
      page = <HostingSettingsPage />;
      break;
    case "docs":
      page = <HostingDocsPage />;
      break;
    default:
      return null;
  }
  return <RequireGrant permission="hosting.read">{page}</RequireGrant>;
}
