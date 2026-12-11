import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { SessionProvider } from "../session";
import { GameNodesPage } from "./GameNodesPage";

const me = { user_id: "u1", username: "admin", roles: ["superadmin"], edition: "ce", ux_level: "guided", expert_ack: false };
const node = (over: Record<string, unknown>) => ({
  online: true,
  runtime: { ready: true, installing: false },
  settings: { max_vcpu: 0, max_memory_mb: 0, max_storage_gb: 0, public_address: "" },
  hardware: { vcpu: 16, memory_mb: 16384, storage_gb: 0 },
  servers: 0,
  committed: { vcpu: 0, memory_mb: 0, storage_gb: 0 },
  ...over,
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Game server nodes", () => {
  it("sets up a secondary node and saves its caps in GB", async () => {
    const calls: { method: string; path: string; body?: string }[] = [];
    let installing = false;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, "http://localhost");
      const method = (init?.method ?? "GET").toUpperCase();
      calls.push({ method, path: url.pathname, body: typeof init?.body === "string" ? init.body : undefined });
      let body: unknown = { items: [] };
      if (url.pathname === "/api/v1/me") body = me;
      if (url.pathname === "/api/v1/game-nodes") {
        body = {
          items: [
            node({ id: "c1", name: "local", role: "control" }),
            node({
              id: "w1",
              name: "gunceler-motors",
              role: "secondary",
              address: "203.0.113.9",
              runtime: { ready: false, installing, reason: "Docker Engine is not installed" },
              self_heal_note: "Keeps its game servers running while the control node is offline.",
            }),
          ],
        };
      }
      if (url.pathname === "/api/v1/game-nodes/w1/setup") {
        installing = true;
        body = { runtime: { ready: false, installing: true }, note: "Installing Docker (docker.io) on gunceler-motors." };
      }
      if (url.pathname === "/api/v1/game-nodes/w1" && method === "PUT") body = {};
      return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
    });
    render(
      <SessionProvider>
        <GameNodesPage />
      </SessionProvider>,
    );
    const card = await screen.findByRole("article", { name: "Node gunceler-motors" });
    expect(card).toHaveTextContent("Not set up");
    expect(card).toHaveTextContent("203.0.113.9");
    expect(card).toHaveTextContent("while the control node is offline");
    fireEvent.click(await screen.findByRole("button", { name: "Set up game servers" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/game-nodes/w1/setup")).toBe(true));
    expect(await screen.findByText(/Installing Docker \(docker.io\)/)).toBeVisible();
    fireEvent.change(document.getElementById("gn-mem-w1") as HTMLInputElement, { target: { value: "12" } });
    fireEvent.change(document.getElementById("gn-cpu-w1") as HTMLInputElement, { target: { value: "6.5" } });
    const saves = screen.getAllByRole("button", { name: "Save" });
    fireEvent.click(saves[1]);
    await waitFor(() => expect(calls.some((c) => c.method === "PUT" && c.path === "/api/v1/game-nodes/w1")).toBe(true));
    const put = JSON.parse(calls.find((c) => c.method === "PUT")?.body ?? "{}");
    expect(put).toEqual({ max_vcpu: 6.5, max_memory_mb: 12288, max_storage_gb: 0, public_address: "", dedicated_vcpu: 0 });
  });
});
