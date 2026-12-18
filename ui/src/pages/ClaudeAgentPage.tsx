import { useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import {
  createClaudeConnection,
  putClaudeConnection,
  claudeConnectionLogin,
  restartClaudeConnection,
  removeClaudeConnection,
  pairCodexConnection,
  pairGameCodex,
  switchGameProvider,
  type AIProvider,
  type ClaudeAgentConnection,
  type ClaudeAgentConnectionBody,
  type ClaudeAgentContainerGrant,
  claudeAgentLogin,
  getClaudeAgent,
  putClaudeAgentGrants,
  putClaudeAgentSettings,
  removeClaudeAgent,
  restartClaudeAgent,
  setupClaudeAgent,
  startClaudeAgent,
  type ClaudeAgentFolder,
  type ClaudeAgentGrant,
  type ClaudeAgentOverview,
  type ClaudeAgentServer,
} from "../api/client";
import { confirmAction } from "../confirm";
import { EmptyState, LoadingState } from "../components/EmptyState";
import { ErrorNotice } from "../components/ErrorNotice";
import { Icon } from "../components/Icon";
import { Link } from "../components/Link";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import { listGameFiles } from "../gameservers/api";

const modeLabel: Record<string, string> = {
  default: "Ask before edits and commands",
  acceptEdits: "Edit files without asking, ask before commands",
  plan: "Plan only, change nothing",
};

const errText = (err: unknown, fallback: string) =>
  err instanceof Error ? err.message : fallback;

export function ClaudeAgentPage() {
  const [data, setData] = useState<ClaudeAgentOverview | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const reload = useCallback(async () => {
    try {
      setData(await getClaudeAgent());
      setError(null);
    } catch (err) {
      setError(errText(err, "The AI agent could not be loaded"));
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const working =
    data?.state === "creating" ||
    data?.state === "installing" ||
    data?.status?.service === "activating" ||
    Boolean(
      data?.connections?.some(
        (c) =>
          c.state === "installing" ||
          c.state === "applying" ||
          c.state === "removing" ||
          c.status?.service === "activating",
      ),
    );
  useEffect(() => {
    if (!working) {
      return;
    }
    const timer = window.setInterval(() => void reload(), 4000);
    return () => window.clearInterval(timer);
  }, [working, reload]);

  async function run(label: string, fn: () => Promise<unknown>, done?: string) {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      await fn();
      if (done) {
        setNotice(done);
      }
      await reload();
    } catch (err) {
      setError(errText(err, `${label} failed`));
    } finally {
      setBusy(false);
    }
  }

  if (!data) {
    return (
      <section className="page">
        {error ? (
          <ErrorNotice error={error} />
        ) : (
          <LoadingState label="Reading the AI agent" />
        )}
      </section>
    );
  }
  const connections = data.connections ?? [];
  const running = Number(!data.status_error && data.status?.service === "active") + connections.filter(
    (c) => c.state === "ready" && !c.error && !c.status_error && c.status?.service === "active",
  ).length;
  const shared = new Set(connections.flatMap((c) => c.containers.map((g) => g.id)));
  const ready = data.state === "ready";
  const stopped =
    ready && Boolean(data.workload_id) && data.container_running === false;
  return (
    <section className="page page-wide ai-workspace" aria-labelledby="ca-heading">
      <PageHeader
        id="ca-heading"
        title="AI"
        kicker="Manage assistant access to projects, containers and game servers."
        actions={
          <>
            <button
              className="btn btn-secondary"
              type="button"
              onClick={() => void reload()}
            >
              <Icon name="restart" size={15} /> Refresh
            </button>
            {data.workload_id ? (
              <button
                className="btn btn-ghost ai-remove"
                type="button"
                disabled={busy}
                title="Removes all AI connections, stored sign-ins and the agent container. Shared project and game server files stay in place."
                onClick={() => {
                  if (
                    confirmAction(
                      "Remove the AI agent? Its container and every sign-in in it are deleted.",
                    )
                  ) {
                    void run(
                      "Removing the agent",
                      () => removeClaudeAgent(),
                      "The agent was removed.",
                    );
                  }
                }}
              >
                Remove agent
              </button>
            ) : null}
          </>
        }
      />
      {error ? <ErrorNotice error={error} /> : null}
      {notice ? (
        <p className="banner banner-ok" role="status">
          {notice}
        </p>
      ) : null}
      {!data.enabled ? (
        <EmptyState title="AI is off">
          Turn it on in <Link href="/settings/features">Add Features</Link>,
          then come back here to set it up.
        </EmptyState>
      ) : (
        <>
          <div className="ai-summary">
            <div className="ai-host">
              <Icon name="box" size={18} />
              {data.workload_id ? (
                <Link href={`/workloads/${data.workload_id}`}>AI container</Link>
              ) : "AI container"}
              <StatusBadge
                status={stopped || data.state === "failed" ? "critical" : ready ? "healthy" : "unknown"}
                label={stopped ? "stopped" : ready ? "running" : data.state || "not set up"}
              />
            </div>
            {ready && (
              <div className="ai-totals">
                <span><b>{stopped ? 0 : running} of {connections.length + 1}</b> running</span>
                <span><b>{shared.size}</b> {shared.size === 1 ? "container" : "containers"}</span>
                <span><b>{data.grants.length}</b> game {data.grants.length === 1 ? "server" : "servers"}</span>
              </div>
            )}
          </div>
          {stopped ? (
            <div className="banner banner-warn" role="alert">
              <p>
                <strong>The agent's container is stopped.</strong> Start it to reconnect your assistants.
                {data.log && data.log.length > 0
                  ? ` Last note: ${data.log[data.log.length - 1]}`
                  : ""}
              </p>
              <button
                className="btn btn-sm btn-primary"
                type="button"
                disabled={busy}
                onClick={() =>
                  void run(
                    "Starting the container",
                    () => startClaudeAgent(),
                    "The agent's container is running.",
                  )
                }
              >
                Start container
              </button>
            </div>
          ) : null}
          {data.status_error ? (
            <ErrorNotice
              error={`The agent's container did not answer: ${data.status_error}`}
            />
          ) : null}

          {ready ? (
            <ConnectionsPanel data={data} busy={busy} run={run} />
          ) : (
            <div className="ca-layout">
              <SetupPanel
                data={data}
                busy={busy}
                onSetup={(body) => run("Setup", () => setupClaudeAgent(body))}
              />
              <GrantsPanel data={data} busy={busy} run={run} />
            </div>
          )}
        </>
      )}
    </section>
  );
}

function SetupPanel({
  data,
  busy,
  onSetup,
}: {
  data: ClaudeAgentOverview;
  busy: boolean;
  onSetup: (body: { name: string; permission_mode: string }) => void;
}) {
  const [name, setName] = useState(data.name || "No-dal");
  const [mode, setMode] = useState(data.permission_mode || "default");
  const working = data.state === "creating" || data.state === "installing";
  return (
    <article className="panel sys-card">
      <h2>Set up the AI container</h2>
      {working ? (
        <LoadingState
          label={
            data.state === "creating"
              ? "Creating the agent's container"
              : "Installing the game server assistant (a few minutes)"
          }
        />
      ) : (
        <form
          className="stack"
          onSubmit={(ev) => {
            ev.preventDefault();
            onSetup({ name: name.trim(), permission_mode: mode });
          }}
        >
          <p className="muted">
            Creates a system container named claude-agent (2 vCPU, 2 GB memory,
            16 GB disk). After setup, add Codex, Antigravity or Claude Code
            connections. The settings below configure the game server connection (Claude Code).
          </p>
          {data.state === "failed" && data.error ? (
            <ErrorNotice error={`Setup failed: ${data.error}`} />
          ) : null}
          <ModeFields
            name={name}
            mode={mode}
            modes={data.permission_modes}
            onName={setName}
            onMode={setMode}
          />
          <div className="btn-row">
            <button
              className="btn btn-primary"
              type="submit"
              disabled={busy || !name.trim()}
            >
              {data.state === "failed" ? "Try again" : "Set up agent"}
            </button>
          </div>
        </form>
      )}
      {data.log && data.log.length > 0 ? (
        <pre className="code-block" aria-label="Setup log">
          {data.log.join("\n")}
        </pre>
      ) : null}
    </article>
  );
}

function ModeFields({
  name,
  mode,
  modes,
  onName,
  onMode,
  nameLabel = "Connection name",
  showMode = true,
}: {
  name: string;
  mode: string;
  modes: string[];
  onName: (v: string) => void;
  onMode: (v: string) => void;
  nameLabel?: string;
  showMode?: boolean;
}) {
  const uid = useId();
  return (
    <>
      <div className="field">
        <label className="field-label" htmlFor={`${uid}-name`}>
          {nameLabel}
        </label>
        <input
          id={`${uid}-name`}
          className="field-input"
          value={name}
          maxLength={40}
          onChange={(e) => onName(e.target.value)}
        />
      </div>
      {showMode ? (
        <div className="field">
          <label className="field-label" htmlFor={`${uid}-mode`}>
            Permissions in chats
          </label>
          <select
            id={`${uid}-mode`}
            className="field-input"
            value={mode}
            onChange={(e) => onMode(e.target.value)}
          >
            {modes.map((m) => (
              <option key={m} value={m}>
                {modeLabel[m] ?? m}
              </option>
            ))}
          </select>
        </div>
      ) : null}
    </>
  );
}

type Runner = (
  label: string,
  fn: () => Promise<unknown>,
  done?: string,
) => Promise<void>;

function GameProvider({ data, busy, run }: {
  data: ClaudeAgentOverview;
  busy: boolean;
  run: Runner;
}) {
  const current = data.status?.provider ?? "claude";
  const [next, setNext] = useState<AIProvider>(current);
  const changing = current !== next;
  return (
    <div className="field">
      <label className="field-label" htmlFor="game-provider">Game server provider</label>
      <select id="game-provider" className="field-input" value={next} disabled={busy}
        onChange={(event) => setNext(event.target.value as AIProvider)}>
        <option value="antigravity">{providerLabel.antigravity}</option>
        <option value="claude">{providerLabel.claude}</option>
        <option value="codex">{providerLabel.codex}</option>
      </select>
      {changing && (
        <>
          <p className="field-hint">
            {data.status?.logged_in
              ? "Sign out below before switching. Your game server permissions will stay in place."
              : "The new provider will use this connection’s Linux account and existing game server permissions. Other connections stay separate."}
          </p>
          <button type="button" className="btn btn-primary btn-sm"
            disabled={busy || Boolean(data.status?.logged_in)}
            onClick={() => {
              if (!confirmAction(`Switch ${data.name} to ${providerLabel[next]}? It will use the same Linux account, working folder and saved permissions for ${data.grants.length} game servers. Only switch between providers you trust with this account.`)) return;
              void run("Changing the game server provider",
                () => switchGameProvider(current, next),
                "Provider changed. Sign in to start remote control.");
            }}>
            {busy ? "Please wait…" : "Switch provider"}
          </button>
        </>
      )}
    </div>
  );
}

function sameGrants(a: ClaudeAgentGrant[], b: ClaudeAgentGrant[]): boolean {
  const norm = (gs: ClaudeAgentGrant[]) =>
    JSON.stringify(
      [...gs]
        .sort((x, y) => x.id.localeCompare(y.id))
        .map((g) => ({
          id: g.id,
          f: [...g.folders].sort((x, y) => x.path.localeCompare(y.path)),
          l: !!g.log,
          c: !!g.console,
          r: !!g.restart,
        })),
    );
  return norm(a) === norm(b);
}

function GrantsPanel({
  data,
  busy,
  run,
}: {
  data: ClaudeAgentOverview;
  busy: boolean;
  run: Runner;
}) {
  const [draft, setDraft] = useState<ClaudeAgentGrant[]>(data.grants);
  useEffect(() => setDraft(data.grants), [data.grants]);
  const changed = !sameGrants(draft, data.grants);
  const servers = useMemo(
    () =>
      [...data.servers].sort((a, b) =>
        a.name.localeCompare(b.name, undefined, { sensitivity: "base" }),
      ),
    [data.servers],
  );

  function update(
    id: string,
    change: (g: ClaudeAgentGrant) => ClaudeAgentGrant | null,
  ) {
    setDraft((cur) => {
      const g = cur.find((x) => x.id === id);
      const next = change(g ?? { kind: "gameserver", id, folders: [] });
      const rest = cur.filter((x) => x.id !== id);
      return next ? [...rest, next] : rest;
    });
  }

  return (
    <article className="panel sys-card ca-card ca-access">
      <h2>Access</h2>
      <p className="muted ca-text">
        Shared folders appear under /srv/&lt;server&gt;/.
        {data.state !== "ready"
          ? " Choices saved now take effect when setup finishes."
          : ""}
      </p>
      {servers.length === 0 ? (
        <EmptyState title="No game servers yet." />
      ) : null}
      <div className="ca-servers">
        {servers.map((srv) => {
          const g = draft.find((x) => x.id === srv.id);
          return (
            <fieldset
              key={srv.id}
              className={"stack ca-server" + (g ? " is-on" : "")}
              aria-label={srv.name}
            >
              <label className="check-row">
                <input
                  type="checkbox"
                  checked={Boolean(g)}
                  onChange={(e) =>
                    update(srv.id, () =>
                      e.target.checked
                        ? {
                            kind: "gameserver",
                            id: srv.id,
                            folders: srv.default_folders ?? [],
                          }
                        : null,
                    )
                  }
                />
                <strong>{srv.name}</strong>{" "}
                <span className="muted">({srv.game})</span>
              </label>
              {g ? (
                <GrantEditor
                  server={srv}
                  grant={g}
                  onChange={(next) => update(srv.id, () => next)}
                />
              ) : null}
            </fieldset>
          );
        })}
      </div>
      <div className="btn-row">
        <button
          className="btn btn-primary"
          type="button"
          disabled={busy || !changed}
          onClick={() =>
            void run(
              "Saving access",
              () => putClaudeAgentGrants(draft),
              "Access saved.",
            )
          }
        >
          Save access
        </button>
        {changed ? (
          <button
            className="btn btn-ghost"
            type="button"
            onClick={() => setDraft(data.grants)}
          >
            Undo changes
          </button>
        ) : null}
      </div>
      {changed && data.state === "ready" ? (
        <p className="muted">
          Changing folders restarts the agent's container for a few seconds,
          which ends open chats.
        </p>
      ) : null}
    </article>
  );
}

function GrantEditor({
  server,
  grant,
  onChange,
}: {
  server: ClaudeAgentServer;
  grant: ClaudeAgentGrant;
  onChange: (g: ClaudeAgentGrant) => void;
}) {
  const [picking, setPicking] = useState(false);
  const setFolders = (folders: ClaudeAgentFolder[]) =>
    onChange({ ...grant, folders });
  const folders = [...grant.folders].sort((a, b) =>
    a.path.localeCompare(b.path),
  );
  return (
    <div className="stack">
      {folders.length === 0 ? (
        <p className="muted">No folders shared yet.</p>
      ) : null}
      <ul className="plain-list">
        {folders.map((f) => (
          <li key={f.path} className="ca-folder">
            <code>{f.path}</code>
            <select
              className="field-input"
              aria-label={`Access to ${f.path}`}
              value={f.write ? "rw" : "ro"}
              onChange={(e) =>
                setFolders(
                  grant.folders.map((x) =>
                    x.path === f.path
                      ? { ...x, write: e.target.value === "rw" }
                      : x,
                  ),
                )
              }
            >
              <option value="rw">Read and write</option>
              <option value="ro">Read only</option>
            </select>
            <button
              className="btn btn-ghost btn-sm"
              type="button"
              onClick={() =>
                setFolders(grant.folders.filter((x) => x.path !== f.path))
              }
            >
              Remove
            </button>
          </li>
        ))}
      </ul>
      {picking ? (
        <FolderPicker
          serverId={server.id}
          onCancel={() => setPicking(false)}
          onPick={(path) => {
            setPicking(false);
            if (!grant.folders.some((x) => x.path === path)) {
              setFolders([...grant.folders, { path, write: true }]);
            }
          }}
        />
      ) : (
        <div>
          <button
            className="btn btn-secondary btn-sm"
            type="button"
            onClick={() => setPicking(true)}
          >
            Add folder
          </button>
        </div>
      )}
      <div className="ca-perms">
        <label className="check-row">
          <input
            type="checkbox"
            checked={Boolean(grant.log)}
            onChange={(e) => onChange({ ...grant, log: e.target.checked })}
          />{" "}
          Read the server log
        </label>
        <label className="check-row">
          <input
            type="checkbox"
            checked={Boolean(grant.console)}
            onChange={(e) => onChange({ ...grant, console: e.target.checked })}
          />{" "}
          Run console commands
        </label>
        <label className="check-row">
          <input
            type="checkbox"
            checked={Boolean(grant.restart)}
            onChange={(e) => onChange({ ...grant, restart: e.target.checked })}
          />{" "}
          Restart the server
        </label>
      </div>
    </div>
  );
}

/** FolderPicker browses a game server's folders, A to Z. */
function FolderPicker({
  serverId,
  onPick,
  onCancel,
}: {
  serverId: string;
  onPick: (path: string) => void;
  onCancel: () => void;
}) {
  const [path, setPath] = useState("");
  const [dirs, setDirs] = useState<string[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    let cancelled = false;
    setDirs(null);
    listGameFiles(serverId, path)
      .then((res) => {
        if (!cancelled) {
          setDirs(
            (res.items ?? [])
              .filter((i) => i.dir)
              .map((i) => i.name)
              .sort((a, b) =>
                a.localeCompare(b, undefined, {
                  numeric: true,
                  sensitivity: "base",
                }),
              ),
          );
          setError(null);
        }
      })
      .catch(
        (err) =>
          !cancelled && setError(errText(err, "Folders could not be listed")),
      );
    return () => {
      cancelled = true;
    };
  }, [serverId, path]);
  const parts = path ? path.split("/") : [];
  return (
    <div className="panel ca-picker" role="group" aria-label="Choose a folder">
      <p>
        <button
          className="btn btn-ghost btn-sm"
          type="button"
          onClick={() => setPath("")}
        >
          server
        </button>
        {parts.map((p, i) => (
          <span key={i}>
            /
            <button
              className="btn btn-ghost btn-sm"
              type="button"
              onClick={() => setPath(parts.slice(0, i + 1).join("/"))}
            >
              {p}
            </button>
          </span>
        ))}
      </p>
      {error ? <ErrorNotice error={error} /> : null}
      {dirs === null && !error ? (
        <LoadingState label="Listing folders" />
      ) : null}
      {dirs && dirs.length === 0 ? (
        <p className="muted">No folders in here.</p>
      ) : null}
      <ul className="plain-list">
        {(dirs ?? []).map((d) => (
          <li key={d}>
            <button
              className="btn btn-ghost btn-sm"
              type="button"
              onClick={() => setPath(path ? `${path}/${d}` : d)}
            >
              {d}/
            </button>
          </li>
        ))}
      </ul>
      <div className="btn-row">
        <button
          className="btn btn-primary btn-sm"
          type="button"
          disabled={!path}
          onClick={() => onPick(path)}
        >
          {path ? `Share ${path}` : "Open a folder to share it"}
        </button>
        <button
          className="btn btn-ghost btn-sm"
          type="button"
          onClick={onCancel}
        >
          Cancel
        </button>
      </div>
    </div>
  );
}

function SettingsPanel({
  data,
  busy,
  run,
}: {
  data: ClaudeAgentOverview;
  busy: boolean;
  run: Runner;
}) {
  const [name, setName] = useState(data.name);
  const [mode, setMode] = useState(data.permission_mode);
  useEffect(() => {
    setName(data.name);
    setMode(data.permission_mode);
  }, [data.name, data.permission_mode]);
  const changed = name.trim() !== data.name || mode !== data.permission_mode;
  return (
    <article className="panel sys-card ca-card">
      <h2>Settings</h2>
      <form
        className="stack"
        onSubmit={(ev) => {
          ev.preventDefault();
          void run(
            "Saving settings",
            () =>
              putClaudeAgentSettings({
                name: name.trim(),
                permission_mode: mode,
              }),
            "Settings saved; Remote Control restarted.",
          );
        }}
      >
        <ModeFields
          name={name}
          mode={mode}
          modes={data.permission_modes}
          onName={setName}
          onMode={setMode}
          showMode={(data.status?.provider ?? "claude") === "claude"}
        />
        <div className="btn-row">
          <button
            className="btn btn-primary"
            type="submit"
            disabled={busy || !changed || !name.trim()}
          >
            Save settings
          </button>
        </div>
      </form>
    </article>
  );
}

// ---- Connections ---------------------------------------------------------

const providerLabel: Record<AIProvider, string> = {
  claude: "Claude Code",
  codex: "Codex (ChatGPT)",
  antigravity: "Antigravity (Google)",
};

const providerHint: Record<AIProvider, string> = {
  claude:
    "Signs in with a Claude account. Chats start on claude.ai/code or in the Claude app.",
  codex:
    "Sign in with ChatGPT and enable multi-factor authentication for remote control.",
  antigravity:
    "Signs in with a personal Google account (free, AI Pro or AI Ultra). Chats start on antigravity.google.com with the same account.",
};

function ConnectionsPanel({
  data,
  busy,
  run,
}: {
  data: ClaudeAgentOverview;
  busy: boolean;
  run: Runner;
}) {
  const [adding, setAdding] = useState(false);
  const addButton = useRef<HTMLButtonElement>(null);
  const wasAdding = useRef(false);
  useEffect(() => {
    if (adding && !wasAdding.current) document.getElementById("ca-provider")?.focus();
    else if (wasAdding.current && !busy) addButton.current?.focus();
    if (!busy) wasAdding.current = adding;
  }, [adding, busy]);
  const conns = data.connections ?? [];
  const stopped = Boolean(data.workload_id) && data.container_running === false;
  // The game server account has a separate API and shares the same list.
  const entries = [...conns, null];
  const slots = Math.max(0, (data.max_connections ?? 8) - conns.length);
  return (
    <article className="panel sys-card ca-card ai-panel">
      <div className="ca-conn-head">
        <div>
          <h2>AI connections</h2>
          <p className="ca-text ai-hint">
            {adding ? "Choose a provider and grant access to its projects." :
              "Select a connection to manage sign-in and access."}
          </p>
        </div>
        {!stopped && !adding && slots > 0 ? (
          <button
            ref={addButton}
            className="btn btn-primary"
            type="button"
            disabled={busy}
            onClick={() => setAdding(true)}
          >
            <Icon name="create" size={16} /> Add connection
          </button>
        ) : null}
      </div>
      {adding ? (
        <ConnectionForm
          data={data}
          busy={busy}
          onCancel={() => setAdding(false)}
          onSave={(body) =>
            void run(
              "Adding the connection",
              async () => {
                await createClaudeConnection(body);
                setAdding(false);
              },
              "The connection is being set up. Sign in to it once it is ready.",
            )
          }
        />
      ) : null}
      <div className="ai-list" hidden={adding}>
        <div className="ai-columns" aria-hidden="true">
          <span>Connection</span><span>Provider</span><span>Access</span><span>Status</span>
        </div>
        {entries.map((conn) => {
          const status = conn ? conn.status : data.status;
          const state = conn?.state ?? data.state;
          const failed = state === "failed" || Boolean(conn ? conn.error || conn.status_error : data.status_error);
          const active = !stopped && !failed && state === "ready" && status?.service === "active";
          const label = stopped ? "stopped"
            : failed ? "error"
            : state !== "ready" ? state
            : active ? "running"
            : status?.logged_in ? status.service || "stopped" : "Sign in required";
          const access = conn
            ? conn.containers.map((c) => c.name || c.id).join(", ") || "Working folder only"
            : data.grants.length
              ? data.grants.map((g) => data.servers.find((s) => s.id === g.id)?.name || g.id).join(", ")
              : "No servers shared";
          return (
            <details className="ai-entry" name="ai-entry" key={conn ? "container-" + conn.id : "games"}>
              <summary className="ai-row">
                <span className="ai-name">
                  <Icon name={conn ? "box" : "game"} size={18} />
                  <strong>{conn ? conn.name : data.name}</strong>
                </span>
                <span className="ai-provider">
                  {conn ? providerLabel[conn.provider ?? "claude"]
                    : status ? providerLabel[status.provider ?? "claude"] : "Unavailable"}
                </span>
                <span className="ai-scope">
                  <span>{conn ? "System containers" : "Game servers"}</span>
                  <span title={access}>{access}</span>
                </span>
                <StatusBadge status={failed ? "critical" : active ? "healthy" : "warning"} label={label} />
                <span className="ai-toggle"><Icon name="chevron-down" size={18} /></span>
              </summary>
              <div className="ai-detail">
                {conn ? (
                  stopped ? <p>Start the AI container to manage this connection.</p> :
                  <ConnectionCard conn={conn} data={data} busy={busy} run={run} />
                ) : (
                  <div className="ca-layout">
                    <div className="ca-col">
                      {!stopped && data.status && (
                        <div key={data.status.provider ?? "claude"} className="ca-col">
                          <GameProvider data={data} busy={busy} run={run} />
                          <ConnectionCard conn={null} data={data} busy={busy} run={run} />
                        </div>
                      )}
                      <SettingsPanel data={data} busy={busy} run={run} />
                    </div>
                    <GrantsPanel data={data} busy={busy} run={run} />
                  </div>
                )}
              </div>
            </details>
          );
        })}
        <div className="ai-foot">
          {slots ? `${slots} more container ${slots === 1 ? "connection" : "connections"} available` : "Container connection limit reached"}
        </div>
      </div>
    </article>
  );
}

function ConnectionCard({
  conn: container,
  data,
  busy,
  run,
}: {
  conn: ClaudeAgentConnection | null;
  data: ClaudeAgentOverview;
  busy: boolean;
  run: Runner;
}) {
  const game = container === null;
  const conn = container ?? {
    name: data.name, state: data.state, provider: data.status?.provider, status: data.status,
  };
  const [editing, setEditing] = useState(false);
  const [link, setLink] = useState<string | null>(null);
  const [userCode, setUserCode] = useState<string | null>(null);
  const [code, setCode] = useState("");
  const [pair, setPair] = useState<{
    code: string;
    link?: string;
    note: string;
  } | null>(null);
  const st = conn.status;
  const ready = conn.state === "ready";
  const provider: AIProvider = conn.provider ?? "claude";
  const label = container?.provider_label ?? providerLabel[provider];
  const login = (body: Parameters<typeof claudeAgentLogin>[0]) =>
    container ? claudeConnectionLogin(container.id, body) : claudeAgentLogin({ ...body, provider });
  return (
    <div className="ca-conn">
      {container?.error ? <ErrorNotice error={container.error} /> : null}
      {container?.status_error ? <ErrorNotice error={container.status_error} /> : null}
      {container && (
        <p className="ca-conn-meta">
          {container.containers.map((g, i) => (
            <span key={g.id}>
              {i > 0 ? " · " : ""}
              <strong>{g.name || g.id}</strong>:{" "}
              {g.folders.length ? g.folders.join(", ") : "no folders"}
              {g.shell ? " + shell" : ""}
            </span>
          ))}
        </p>
      )}
      {container?.hidden ? <p className="muted ca-hidden">Hidden: {container.hidden}.</p> : null}
      {ready && st?.logged_in ? (
        <p className="muted ca-conn-meta">
          {provider === "codex" ? (
            <>
              Signed in with ChatGPT. Select Pair ChatGPT app to get a code.
            </>
          ) : provider === "antigravity" ? (
            <>
              Signed in with Google. Open{" "}
              <strong>antigravity.google.com</strong> with the same account and
              pick <strong>{conn.name}</strong>.
            </>
          ) : (
            <>
              Signed in as{" "}
              <strong>{st.account || "your account"}</strong>. Pick{" "}
              <strong>{conn.name}</strong> on claude.ai/code.
            </>
          )}
        </p>
      ) : null}
      {pair ? (
        <div className="banner banner-info ca-pair" role="status">
          <p>
            Pairing code: <strong className="cell-mono">{pair.code}</strong>
            {pair.link ? (
              <>
                {" "}
                ·{" "}
                <a href={pair.link} target="_blank" rel="noopener noreferrer">
                  open on your phone
                </a>
              </>
            ) : null}
          </p>
          <p className="muted">{pair.note}</p>
          <button
            className="btn btn-ghost btn-sm"
            type="button"
            onClick={() => setPair(null)}
          >
            Done
          </button>
        </div>
      ) : null}
      {editing && container ? (
        <ConnectionForm
          data={data}
          conn={container}
          busy={busy}
          onCancel={() => setEditing(false)}
          onSave={(body) =>
            void run(
              "Saving the connection",
              async () => {
                await putClaudeConnection(container.id, body);
                setEditing(false);
              },
              "Saving. The agent's container restarts if the folders changed.",
            )
          }
        />
      ) : link ? (
        <form
          className="stack"
          onSubmit={(ev) => {
            ev.preventDefault();
            void run(
              "Signing in",
              async () => {
                await login({
                  action: "code",
                  code: userCode ? "" : code.trim(),
                });
                setLink(null);
                setUserCode(null);
                setCode("");
              },
              "Signed in. Remote control is starting.",
            );
          }}
        >
          {userCode ? (
            <p>
              Open{" "}
              <a href={link} target="_blank" rel="noopener noreferrer">
                the sign-in page
              </a>
              , sign in with your ChatGPT account and enter the code{" "}
              <strong className="cell-mono">{userCode}</strong>. Then finish
              here.
            </p>
          ) : (
            <>
              <p>
                Open{" "}
                <a href={link} target="_blank" rel="noopener noreferrer">
                  the sign-in page
                </a>
                , approve with your{" "}
                {provider === "antigravity" ? "Google" : "Claude"} account, then
                paste the code it shows
                {provider === "antigravity"
                  ? " (or the whole address of the page it lands on)"
                  : ""}
                .
              </p>
              <input
                aria-label="Code from the sign-in page"
                className="field-input"
                autoComplete="off"
                value={code}
                onChange={(e) => setCode(e.target.value)}
              />
            </>
          )}
          <div className="btn-row">
            <button
              className="btn btn-primary"
              type="submit"
              disabled={busy || (!userCode && code.trim().length < 8)}
            >
              {userCode ? "I've entered the code" : "Finish sign-in"}
            </button>
            <button
              className="btn btn-ghost"
              type="button"
              onClick={() => {
                setLink(null);
                setUserCode(null);
              }}
            >
              Cancel
            </button>
          </div>
        </form>
      ) : (
        <div className="btn-row ca-conn-actions">
          {ready && !st?.logged_in ? (
            <button
              className="btn btn-primary btn-sm"
              type="button"
              disabled={busy || !st?.installed}
              onClick={() =>
                void run("Getting a sign-in link", async () => {
                  const res = await login({
                    action: "start",
                  });
                  setLink(res.login_url ?? null);
                  setUserCode(res.login_user_code ?? null);
                })
              }
            >
              {game && provider === "claude" ? "Get sign-in link" : "Sign in"}
            </button>
          ) : null}
          {ready && st?.logged_in ? (
            <button
              className="btn btn-secondary btn-sm"
              type="button"
              disabled={busy}
              onClick={() =>
                void run(
                  "Restart",
                  () => container ? restartClaudeConnection(container.id) : restartClaudeAgent(),
                  "Remote Control restarted.",
                )
              }
            >
              Restart
            </button>
          ) : null}
          {ready && st?.logged_in && provider === "codex" ? (
            <button
              className="btn btn-secondary btn-sm"
              type="button"
              disabled={busy}
              onClick={() =>
                void run("Getting a pairing code", async () => {
                  setPair(await (container ? pairCodexConnection(container.id) : pairGameCodex()));
                })
              }
            >
              Pair ChatGPT app
            </button>
          ) : null}
          {!game && (conn.state === "ready" || conn.state === "failed") ? (
            <button
              className="btn btn-secondary btn-sm"
              type="button"
              disabled={busy}
              onClick={() => setEditing(true)}
            >
              Edit access
            </button>
          ) : null}
          {ready && st?.logged_in ? (
            <button
              className="btn btn-secondary btn-sm"
              type="button"
              disabled={busy}
              onClick={() => {
                if (confirmAction(`Sign ${conn.name} out of ${label}?`)) {
                  void run(
                    "Sign out",
                    async () => { await login({ action: "logout" }); setPair(null); },
                    "Signed out.",
                  );
                }
              }}
            >
              Sign out
            </button>
          ) : null}
          {container && conn.state !== "removing" && conn.state !== "installing" ? (
            <button
              className="btn btn-danger btn-sm"
              type="button"
              disabled={busy}
              onClick={() => {
                if (
                  confirmAction(
                    `Remove ${conn.name}? Its ${label} sign-in is deleted and the agent's container restarts. The containers' files are not touched.`,
                  )
                ) {
                  void run(
                    "Removing the connection",
                    () => removeClaudeConnection(container.id),
                    "The connection is being removed.",
                  );
                }
              }}
            >
              Remove
            </button>
          ) : null}
        </div>
      )}
    </div>
  );
}

function ConnectionForm({
  data,
  conn,
  busy,
  onSave,
  onCancel,
}: {
  data: ClaudeAgentOverview;
  conn?: ClaudeAgentConnection;
  busy: boolean;
  onSave: (body: ClaudeAgentConnectionBody) => void;
  onCancel: () => void;
}) {
  const [name, setName] = useState(conn?.name ?? "");
  const [provider, setProvider] = useState<AIProvider | "">(
    conn ? conn.provider ?? "claude" : "",
  );
  const [mode, setMode] = useState(conn?.permission_mode ?? "default");
  const [grants, setGrants] = useState<ClaudeAgentContainerGrant[]>(
    conn?.containers ?? [],
  );
  const free = (data.containers ?? []).filter(
    (c) => !grants.some((g) => g.id === c.id),
  );
  const set = (i: number, g: ClaudeAgentContainerGrant) =>
    setGrants(grants.map((x, j) => (j === i ? g : x)));
  return (
    <form
      className="stack ai-form"
      onSubmit={(ev) => {
        ev.preventDefault();
        if (!provider) return;
        onSave({
          name: name.trim(),
          provider,
          permission_mode: mode,
          containers: grants,
        });
      }}
    >
      {conn ? null : (
        <div className="field">
          <label className="field-label" htmlFor="ca-provider">
            Assistant
          </label>
          <select
            id="ca-provider"
            className="field-input"
            value={provider}
            onChange={(e) => setProvider(e.target.value as AIProvider)}
          >
            <option value="" disabled>Choose an assistant</option>
            <option value="antigravity">{providerLabel.antigravity}</option>
            <option value="claude">{providerLabel.claude}</option>
            <option value="codex">{providerLabel.codex}</option>
          </select>
          {provider ? <p className="field-hint">{providerHint[provider]}</p> : null}
        </div>
      )}
      <ModeFields
        name={name}
        mode={mode}
        modes={data.permission_modes}
        onName={setName}
        onMode={setMode}
        nameLabel="Name"
        showMode={provider === "claude"}
      />
      <p className="muted ca-text">
        Each connection uses its own Linux account. Shared folders allow reading
        and writing. Saving folder changes restarts the AI container and ends open chats.
      </p>
      {grants.map((g, i) => (
        <fieldset key={g.id} className="stack">
          <legend>
            {g.name ||
              (data.containers ?? []).find((c) => c.id === g.id)?.name ||
              g.id}
          </legend>
          <div className="field">
            <label className="field-label" htmlFor={`cf-${g.id}`}>
              Folders (comma separated, paths in the container; / for
              everything)
            </label>
            <input
              id={`cf-${g.id}`}
              className="field-input"
              value={g.folders.join(", ")}
              onChange={(e) =>
                set(i, {
                  ...g,
                  folders: e.target.value
                    .split(",")
                    .map((f) => f.trim())
                    .filter(Boolean),
                })
              }
            />
          </div>
          <label>
            <input
              type="checkbox"
              checked={Boolean(g.shell)}
              onChange={(e) => set(i, { ...g, shell: e.target.checked })}
            />{" "}
            Shell: run commands in the container as root (ndl exec). Commands
            that read .env files or environments are refused, but a shell can
            still reach secrets other ways.
          </label>
          <button
            className="btn btn-ghost btn-sm"
            type="button"
            onClick={() => setGrants(grants.filter((_, j) => j !== i))}
          >
            Remove {g.name || g.id}
          </button>
        </fieldset>
      ))}
      {free.length > 0 ? (
        <div className="field">
          <select
            aria-label="Add a system container"
            className="field-input"
            value=""
            onChange={(e) => {
              const c = free.find((x) => x.id === e.target.value);
              if (c) {
                setGrants([
                  ...grants,
                  { id: c.id, name: c.name, folders: ["root"], shell: false },
                ]);
              }
            }}
          >
            <option value="">Add a system container…</option>
            {free.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </div>
      ) : null}
      {grants.length === 0 ? (
        <p className="muted">
          No containers yet: this connection will only have its own working
          folder.
        </p>
      ) : null}
      <div className="btn-row">
        <button
          className="btn btn-primary"
          type="submit"
          disabled={busy || !provider || !name.trim()}
        >
          {conn ? "Save" : "Add connection"}
        </button>
        <button className="btn btn-ghost" type="button" onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}
