import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const putGameStartup = vi.fn().mockResolvedValue({});
const putGameConfig = vi.fn().mockResolvedValue({});
const patchGameServer = vi.fn((_id: string, body: { autostart?: boolean }) => Promise.resolve({ id: "gs-1", autostart: body.autostart }));
let syncState: Record<string, unknown> = { supported: true, enabled: false, collection: "3520969473", running: true, checking: false, seq: 0, errors: [], items: [] };
const putWorkshopSync = vi.fn().mockResolvedValue({ ...syncState, enabled: true });
const checkWorkshopSync = vi.fn().mockResolvedValue({ ...syncState, enabled: true, pending_request: "panel-1" });
vi.mock("../gameservers/api", async (orig) => ({
  ...(await orig<typeof import("../gameservers/api")>()),
  getGameStartup: vi.fn().mockResolvedValue({
    startup: "./srcds_run",
    variables: [
      { env: "MAP", name: "Map", value: "gm_flatgrass" },
      { env: "GAMEMODE", name: "Gamemode", value: "sandbox" },
      { env: "SERVER_NAME", name: "Server name", value: "Dev" },
    ],
  }),
  putGameStartup: (...args: unknown[]) => putGameStartup(...args),
  getGameConfig: vi.fn().mockResolvedValue({
    settings: [
      { id: "map", label: "Start map", kind: "text", env: "MAP" },
      { id: "sv_password", label: "Join password", kind: "password" },
      { id: "sv_region", label: "Region", kind: "number" },
    ],
    values: { map: "rp_ag_jvs", sv_password: "", sv_region: "255" },
  }),
  putGameConfig: (...args: unknown[]) => putGameConfig(...args),
  getWorkshopSync: () => Promise.resolve(syncState),
  putWorkshopSync: (...args: unknown[]) => putWorkshopSync(...args),
  checkWorkshopSync: (...args: unknown[]) => checkWorkshopSync(...args),
  patchGameServer: (id: string, body: { autostart?: boolean }) => patchGameServer(id, body),
}));

import { AutostartPane, ConfigPane, StartupPane, WorkshopSyncPane } from "./GameServerDetailPage";
import type { GameServer } from "../gameservers/types";

afterEach(cleanup);

describe("StartupPane", () => {
  // Settings saved elsewhere (the Config tab) after this tab loaded must not
  // be put back to the values it loaded.
  it("saves only what changed here", async () => {
    render(<StartupPane id="gs-1" />);
    const name = await screen.findByDisplayValue("Dev");
    // Map is edited under Server settings, so Startup does not repeat it.
    await waitFor(() => expect(screen.queryByDisplayValue("gm_flatgrass")).toBeNull());
    expect(screen.getByDisplayValue("sandbox")).toBeInTheDocument();
    fireEvent.change(name, { target: { value: "Dev 2" } });
    fireEvent.click(screen.getByRole("button", { name: "Save startup" }));
    await waitFor(() => expect(putGameStartup).toHaveBeenCalledTimes(1));
    expect(putGameStartup).toHaveBeenCalledWith("gs-1", { env: { SERVER_NAME: "Dev 2" } });
  });
});

describe("AutostartPane", () => {
  it("shows the saved setting and turns it off", async () => {
    render(<AutostartPane server={{ id: "gs-1", autostart: true } as GameServer} />);
    const toggle = screen.getByRole("switch", { name: /start this server again after a reboot/i });
    expect(toggle).toBeChecked();
    fireEvent.click(toggle);
    await waitFor(() => expect(patchGameServer).toHaveBeenCalledWith("gs-1", { autostart: false }));
    expect(await screen.findByText("Autostart is off.")).toBeInTheDocument();
    expect(toggle).not.toBeChecked();
  });

  it("shows off for a server with autostart off", () => {
    render(<AutostartPane server={{ id: "gs-2", autostart: false } as GameServer} />);
    expect(screen.getByRole("switch", { name: /start this server again/i })).not.toBeChecked();
  });
});

describe("ConfigPane", () => {
  it("saves only what changed here and masks passwords", async () => {
    render(<ConfigPane id="gs-1" />);
    const region = await screen.findByDisplayValue("255");
    fireEvent.change(region, { target: { value: "5" } });
    expect(screen.getByLabelText("Join password")).toHaveAttribute("type", "password");
    fireEvent.click(screen.getByRole("button", { name: "Save settings" }));
    await waitFor(() => expect(putGameConfig).toHaveBeenCalledTimes(1));
    expect(putGameConfig).toHaveBeenCalledWith("gs-1", { sv_region: "5" });
  });
});

describe("WorkshopSyncPane", () => {
  it("renders when the lists come back null", async () => {
    const saved = syncState;
    syncState = { ...saved, errors: null, items: null };
    render(<WorkshopSyncPane id="gs-1" />);
    expect(await screen.findByText("3520969473")).toBeTruthy();
    syncState = saved;
  });
  it("turns live sync on, then allows Check now", async () => {
    render(<WorkshopSyncPane id="gs-1" />);
    expect(await screen.findByText("3520969473")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check now" })).toBeDisabled();
    fireEvent.click(screen.getByLabelText("Live Workshop sync"));
    await waitFor(() => expect(putWorkshopSync).toHaveBeenCalledWith("gs-1", true));
    await waitFor(() => expect(screen.getByRole("button", { name: "Check now" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "Check now" }));
    await waitFor(() => expect(checkWorkshopSync).toHaveBeenCalledWith("gs-1"));
    expect(await screen.findByText(/\(requested\)/)).toBeInTheDocument();
  });
});
