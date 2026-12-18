import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { setAutoConfirm } from "../confirm";
import { ClaudeAgentPage } from "./ClaudeAgentPage";

type Call = { method: string; path: string; body?: string };

function mock(state: Record<string, unknown>, extra?: (path: string, method: string, body?: string) => unknown) {
  const calls: Call[] = [];
  let overview: Record<string, unknown> = {
    enabled: true,
    workload_id: "wl1",
    state: "ready",
    container_running: true,
    name: "No-dal",
    permission_mode: "default",
    permission_modes: ["default", "acceptEdits", "plan"],
    grants: [],
    servers: [
      {
        id: "gs1",
        name: "JvS",
        game: "gmod",
        family: "source",
        slug: "jvs",
        default_folders: [
          { path: "garrysmod/addons", write: true },
          { path: "garrysmod/gamemodes", write: true },
        ],
      },
    ],
    status: { installed: true, logged_in: false, version: "2.1.312", service: "inactive" },
    ...state,
  };
  vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, "http://localhost");
    const method = (init?.method ?? "GET").toUpperCase();
    const body = typeof init?.body === "string" ? init.body : undefined;
    calls.push({ method, path: url.pathname + url.search, body });
    let out: unknown = overview;
    const fromExtra = extra?.(url.pathname, method, body);
    if (fromExtra !== undefined) {
      out = fromExtra;
    } else if (url.pathname === "/api/v1/claude-agent/login") {
      const action = JSON.parse(body ?? "{}").action;
      out =
        action === "start"
          ? { installed: true, logged_in: false, login_url: "https://claude.com/cai/oauth/authorize?x=1" }
          : { installed: true, logged_in: true, account: "op@example.com" };
      if (action === "code") {
        overview = { ...overview, status: { installed: true, logged_in: true, account: "op@example.com", plan: "max", service: "active" } };
      }
    } else if (url.pathname === "/api/v1/claude-agent/grants") {
      const grants = JSON.parse(body ?? "{}").grants;
      overview = { ...overview, grants };
      out = { grants, applied: true };
    } else if (url.pathname.startsWith("/api/v1/game-servers/gs1/files")) {
      const path = url.searchParams.get("path");
      out = {
        path,
        items:
          path === ""
            ? [
                { name: "srcds", dir: true },
                { name: "garrysmod", dir: true },
                { name: "srcds_run", dir: false },
              ]
            : [
                { name: "lua", dir: true },
                { name: "data", dir: true },
              ],
      };
    }
    return new Response(JSON.stringify(out), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  return calls;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Claude Agent", () => {
  it("offers setup before the container exists", async () => {
    const calls = mock({ workload_id: "", state: "", status: undefined });
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Set up agent" }));
    await waitFor(() =>
      expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/claude-agent/setup" && c.body === '{"name":"No-dal","permission_mode":"default"}')).toBe(true),
    );
  });

  it("signs in with the code from the sign-in page", async () => {
    const calls = mock({});
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByText("No-dal", { selector: "summary strong" }));
    fireEvent.click(await screen.findByRole("button", { name: "Get sign-in link" }));
    const link = await screen.findByRole("link", { name: "the sign-in page" });
    expect(link.getAttribute("href")).toBe("https://claude.com/cai/oauth/authorize?x=1");
    fireEvent.change(screen.getByLabelText("Code from the sign-in page"), { target: { value: "AbCdEf123456#xyz" } });
    fireEvent.click(screen.getByRole("button", { name: "Finish sign-in" }));
    expect(await screen.findByText("op@example.com", { selector: "strong" })).toBeTruthy();
    expect(calls.some((c) => c.body === '{"action":"code","code":"AbCdEf123456#xyz","provider":"claude"}')).toBe(true);
  });

  it("changes the game account provider without editing LXC connections", async () => {
    setAutoConfirm(true);
    const calls = mock({});
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByText("No-dal", { selector: "summary strong" }));
    const provider = screen.getByLabelText("Game server provider");
    for (const value of ["antigravity", "codex"]) {
      fireEvent.change(provider, { target: { value } });
      expect(screen.getByRole("button", { name: "Switch provider" })).toBeTruthy();
    }
    fireEvent.click(screen.getByRole("button", { name: "Switch provider" }));
    await waitFor(() => expect(calls.some((c) => c.path.endsWith("/claude-agent/provider")
      && c.method === "PUT" && JSON.parse(c.body!).provider === "codex")).toBe(true));
    expect(calls.some((c) => c.path.includes("/connections/"))).toBe(false);
    setAutoConfirm(false);
  });

  it("pairs the game server account with its own Codex service", async () => {
    const calls = mock({status:{installed:true, provider:"codex", logged_in:true, service:"active"}},
      (path) => path.endsWith("/claude-agent/pair") ? {code:"TEST-PAIR"} : undefined);
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByText("No-dal", {selector:"summary strong"}));
    const game = screen.getByLabelText("Game server provider").closest("details")!;
    expect(within(game).queryByLabelText("Permissions in chats")).toBeNull();
    fireEvent.click(within(game).getByRole("button", {name:"Pair ChatGPT app"}));
    expect(await screen.findByText("TEST-PAIR")).toBeTruthy();
    expect(calls.some((c) => c.path.endsWith("/claude-agent/pair"))).toBe(true);
  });

  it("shares a server with its default folders, adds one from the picker and saves", async () => {
    const calls = mock({});
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByText("No-dal", { selector: "summary strong" }));
    const server = await screen.findByRole("group", { name: "JvS" });
    fireEvent.click(within(server).getByRole("checkbox", { name: /JvS/ }));
    expect(within(server).getByText("garrysmod/addons")).toBeTruthy();
    expect(within(server).getByText("garrysmod/gamemodes")).toBeTruthy();
    fireEvent.change(within(server).getByLabelText("Access to garrysmod/gamemodes"), { target: { value: "ro" } });
    fireEvent.click(within(server).getByRole("checkbox", { name: "Read the server log" }));

    // The picker lists folders A to Z and shares the opened one.
    fireEvent.click(within(server).getByRole("button", { name: "Add folder" }));
    const picker = await screen.findByRole("group", { name: "Choose a folder" });
    await within(picker).findByRole("button", { name: "garrysmod/" });
    const names = within(picker)
      .getAllByRole("listitem")
      .map((li) => li.textContent);
    expect(names).toEqual(["garrysmod/", "srcds/"]);
    fireEvent.click(within(picker).getByRole("button", { name: "garrysmod/" }));
    fireEvent.click(await within(picker).findByRole("button", { name: "data/" }));
    fireEvent.click(await within(picker).findByRole("button", { name: "Share garrysmod/data" }));

    fireEvent.click(screen.getByRole("button", { name: "Save access" }));
    await waitFor(() => expect(calls.some((c) => c.method === "PUT" && c.path === "/api/v1/claude-agent/grants")).toBe(true));
    const sent = JSON.parse(calls.find((c) => c.method === "PUT")!.body!).grants[0];
    expect(sent.id).toBe("gs1");
    expect(sent.log).toBe(true);
    expect(sent.folders).toEqual([
      { path: "garrysmod/addons", write: true },
      { path: "garrysmod/gamemodes", write: false },
      { path: "garrysmod/data", write: true },
    ]);
  });

  it("adds a connection with the container picked from the list, no extra click", async () => {
    setAutoConfirm(true);
    const calls = mock({
      containers: [
        { id: "ct1", name: "GGL", slug: "ggl", status: "running" },
        { id: "ct2", name: "ZZL", slug: "zzl", status: "running" },
      ],
      connections: [],
      max_connections: 8,
    });
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Add connection" }));
    const form = screen.getByLabelText("Add a system container").closest("form")!;
    fireEvent.change(screen.getByLabelText("Assistant"), { target: { value: "claude" } });
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: "GGL" } });
    fireEvent.change(screen.getByLabelText("Add a system container"), { target: { value: "ct1" } });
    expect(screen.getByRole("group", { name: "GGL" })).toBeTruthy();
    fireEvent.click(screen.getByRole("checkbox", { name: /Shell/ }));
    fireEvent.click(within(form).getByRole("button", { name: "Add connection" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/claude-agent/connections")).toBe(true));
    const body = JSON.parse(calls.find((c) => c.path === "/api/v1/claude-agent/connections")!.body!);
    expect(body.containers).toEqual([{ id: "ct1", name: "GGL", folders: ["root"], shell: true }]);
    setAutoConfirm(false);
  });

  it("removes the agent after confirming", async () => {
    setAutoConfirm(true);
    const calls = mock({});
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Remove agent" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/api/v1/claude-agent/remove")).toBe(true));
    setAutoConfirm(false);
  });

  it("says when the container is stopped and starts it", async () => {
    const calls = mock({ container_running: false, status: undefined, log: ["07:48:45 the agent's container did not start"] });
    render(<ClaudeAgentPage />);
    expect(await screen.findByText("The agent's container is stopped.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Get sign-in link" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Start container" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/claude-agent/start")).toBe(true));
  });

  it("points to Add Features while off", async () => {
    mock({ enabled: false });
    render(<ClaudeAgentPage />);
    expect(await screen.findByText("AI is off")).toBeTruthy();
  });

  it("adds a connection running Codex or Antigravity instead of Claude", async () => {
    const calls = mock({ containers: [], connections: [], max_connections: 8 });
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Add connection" }));
    const form = screen.getByLabelText("Assistant").closest("form")!;
    expect(document.activeElement).toBe(screen.getByLabelText("Assistant"));
    expect((screen.getByLabelText("Assistant") as HTMLSelectElement).value).toBe("");
    expect(within(form).queryByLabelText("Permissions in chats")).toBeNull();
    fireEvent.change(screen.getByLabelText("Assistant"), { target: { value: "antigravity" } });
    // Permission modes are Claude Code's own; the name is just a name.
    expect(within(form).queryByLabelText("Permissions in chats")).toBeNull();
    expect(within(form).getByText(/personal Google account/)).toBeTruthy();
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: "Gem" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add connection" }));
    await waitFor(() => expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/claude-agent/connections")).toBe(true));
    const body = JSON.parse(calls.find((c) => c.path === "/api/v1/claude-agent/connections")!.body!);
    expect(body).toMatchObject({ name: "Gem", provider: "antigravity" });
  });

  it("signs a Codex connection in with a device code and pairs the ChatGPT app", async () => {
    setAutoConfirm(true);
    let signedIn = false;
    const conn = (logged: boolean) => ({
      id: "cx",
      name: "Ops",
      provider: "codex",
      provider_label: "Codex (ChatGPT)",
      permission_mode: "default",
      containers: [],
      state: "ready",
      work_dir: "/conn/cx",
      hidden: ".env",
      status: { provider: "codex", installed: true, logged_in: logged, service: logged ? "active" : "inactive" },
    });
    const calls = mock({ containers: [], connections: [conn(false)], max_connections: 8 }, (path, _method, body) => {
      if (path === "/api/v1/claude-agent/connections/cx/login") {
        const action = JSON.parse(body ?? "{}").action;
        if (action === "start") {
          return { provider: "codex", installed: true, logged_in: false, login_url: "https://auth.openai.com/codex/device", login_user_code: "Z66O-RLSLG" };
        }
        signedIn = true;
        return { provider: "codex", installed: true, logged_in: true, service: "activating" };
      }
      if (path === "/api/v1/claude-agent/connections/cx/pair") {
        return { code: "AB12-CD34", link: "https://chatgpt.com/codex/pair?pairing_code=AB12-CD34", note: "Experimental: pair from the ChatGPT app." };
      }
      if (path === "/api/v1/claude-agent") {
        return undefined;
      }
      return undefined;
    });
    render(<ClaudeAgentPage />);
    const list = (await screen.findByRole("heading", { name: "AI connections" })).closest("article")!;
    expect(list.querySelectorAll("summary")).toHaveLength(2);
    expect(list.querySelector("details[open]")).toBeNull();
    expect(screen.queryByRole("button", { name: "Game servers" })).toBeNull();
    expect(within(list).getByText("No-dal", { selector: "summary strong" })).toBeTruthy();
    fireEvent.click(await screen.findByText("Ops", { selector: "summary strong" }));
    fireEvent.click(await screen.findByRole("button", { name: "Sign in" }));
    expect(await screen.findByText("Z66O-RLSLG")).toBeTruthy();
    // Nothing is pasted back for Codex.
    expect(screen.queryByLabelText("Code from the sign-in page")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "I've entered the code" }));
    await waitFor(() => expect(signedIn).toBe(true));
    const finish = calls.find((c) => c.path === "/api/v1/claude-agent/connections/cx/login" && JSON.parse(c.body ?? "{}").action === "code");
    expect(JSON.parse(finish!.body!)).toEqual({ action: "code", code: "" });
    cleanup();
    mock({ containers: [], connections: [conn(true)], max_connections: 8 }, (path) =>
      path === "/api/v1/claude-agent/connections/cx/pair"
        ? { code: "AB12-CD34", link: "https://chatgpt.com/codex/pair?pairing_code=AB12-CD34", note: "Experimental: pair from the ChatGPT app." }
        : undefined,
    );
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByText("Ops", { selector: "summary strong" }));
    expect(await screen.findByText(/Signed in with ChatGPT/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Pair ChatGPT app" }));
    expect(await screen.findByText("AB12-CD34")).toBeTruthy();
    setAutoConfirm(false);
  });

  it("signs an Antigravity connection in with a pasted code", async () => {
    const calls = mock(
      {
        containers: [],
        max_connections: 8,
        connections: [
          {
            id: "ag",
            name: "Gem",
            provider: "antigravity",
            provider_label: "Antigravity (Google)",
            permission_mode: "default",
            containers: [],
            state: "ready",
            work_dir: "/conn/ag",
            hidden: ".env",
            status: { provider: "antigravity", installed: true, logged_in: false, service: "inactive" },
          },
        ],
      },
      (path, _m, body) =>
        path === "/api/v1/claude-agent/connections/ag/login"
          ? JSON.parse(body ?? "{}").action === "start"
            ? { installed: true, logged_in: false, login_url: "https://accounts.google.com/o/oauth2/auth?x=1", login_paste: true }
            : { installed: true, logged_in: true }
          : undefined,
    );
    render(<ClaudeAgentPage />);
    fireEvent.click(await screen.findByText("Gem", { selector: "summary strong" }));
    fireEvent.click(await screen.findByRole("button", { name: "Sign in" }));
    expect(await screen.findByText(/approve with your Google account/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Code from the sign-in page"), { target: { value: "4/0AVGzR1A-example" } });
    fireEvent.click(screen.getByRole("button", { name: "Finish sign-in" }));
    await waitFor(() =>
      expect(calls.some((c) => c.path === "/api/v1/claude-agent/connections/ag/login" && c.body?.includes("4/0AVGzR1A-example"))).toBe(true),
    );
  });
});
