import { useEffect } from "react";
import { StoragePage } from "./StoragePage";

/** StorageHubPage is the Storage page; the old Manage address scrolls to its space finder. */
export function StorageHubPage({ tab }: { tab: "storage" | "manage" }) {
  useEffect(() => {
    if (tab !== "manage") {
      return;
    }
    const timer = setTimeout(() => document.getElementById("manage")?.scrollIntoView?.({ block: "start" }), 400);
    return () => clearTimeout(timer);
  }, [tab]);
  return <StoragePage />;
}
