package claudeagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GuestRunner runs one fixed argv inside the agent container as root.
type GuestRunner func(ctx context.Context, argv ...string) ([]byte, error)

// Guest drives Claude Code inside the agent container. Every command is a
// fixed argv; values (names, codes, file contents) are passed as arguments,
// never spliced into a shell string.
type Guest struct {
	Run GuestRunner
	// Sleep waits between polls; tests replace it.
	Sleep func(time.Duration)
}

// setupScript installs the tools, the claude user, Claude Code, the
// Remote Control service and the ndl command. It is safe to run again.
const setupScript = `set -eu
export DEBIAN_FRONTEND=noninteractive
need=
for c in tmux curl jq git rg runuser; do command -v "$c" >/dev/null 2>&1 || need=1; done
if [ -n "$need" ]; then
  apt-get update -q
  apt-get install -y -q tmux curl jq git ripgrep ca-certificates procps util-linux
fi
if ! id claude >/dev/null 2>&1; then
  if getent passwd 1000 >/dev/null; then
    echo "user id 1000 is already used by $(getent passwd 1000 | cut -d: -f1)" >&2
    exit 1
  fi
  useradd -m -u 1000 -s /bin/bash claude
fi
mkdir -p /srv /etc/ndl-claude /usr/local/lib/ndl-claude
chown claude:claude /srv
if [ ! -x /home/claude/.local/bin/claude ]; then
  runuser -u claude -- env HOME=/home/claude PATH=/usr/local/bin:/usr/bin:/bin sh -c 'curl -fsSL https://claude.ai/install.sh | bash'
fi
test -x /home/claude/.local/bin/claude
f=/home/claude/.claude.json
[ -s "$f" ] || echo '{}' > "$f"
jq '.hasCompletedOnboarding = true | .projects["/srv"].hasTrustDialogAccepted = true' "$f" > "$f.tmp"
mv "$f.tmp" "$f"
chown claude:claude "$f"
chmod 600 "$f"
cat > /usr/local/lib/ndl-claude/logged-in <<'EOF'
#!/bin/sh
# NDL_PROVIDER picks the assistant (unset is Claude Code).
case "${NDL_PROVIDER:-claude}" in
  codex)
    out=$(codex login status 2>&1) || true
    case "$out" in *"Not logged in"*) exit 1 ;; *"Logged in"*) exit 0 ;; esac
    exit 1 ;;
  antigravity) AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1 agy login --status >/dev/null 2>&1 ;;
  *) claude auth status --json 2>/dev/null | grep -q '"loggedIn": *true' ;;
esac
EOF
cat > /usr/local/lib/ndl-claude/run <<'EOF'
#!/bin/sh
case "${NDL_PROVIDER:-claude}" in
  codex)
    # [experimental] in the Codex CLI: the app-server with remote control,
    # in the foreground so this unit supervises it.
    exec codex remote-control --no-daemon ;;
  antigravity)
    # The Antigravity daemon runs as this user's own systemd service
    # (lingering is on); this unit stays up while it does.
    export XDG_RUNTIME_DIR="/run/user/$(id -u)"
    export DBUS_SESSION_BUS_ADDRESS="unix:path=$XDG_RUNTIME_DIR/bus"
    export AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1
    agy remote-control start --name "$NDL_RC_NAME" || exit 1
    while agy remote-control status 2>/dev/null | grep -q 'Daemon status: active'; do sleep 60; done
    exit 1 ;;
  *)
    # Remote Control asks once whether to enable it; there is no terminal
    # to answer on, so the answer comes on stdin.
    printf 'y\n' | exec claude remote-control --name "$NDL_RC_NAME" --permission-mode "$NDL_RC_MODE" ;;
esac
EOF
cat > /usr/local/lib/ndl-claude/stop <<'EOF'
#!/bin/sh
# Antigravity's daemon is its own service; stop it with this unit.
case "${NDL_PROVIDER:-claude}" in
  antigravity)
    export XDG_RUNTIME_DIR="/run/user/$(id -u)"
    export DBUS_SESSION_BUS_ADDRESS="unix:path=$XDG_RUNTIME_DIR/bus"
    AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1 agy remote-control stop >/dev/null 2>&1 || true ;;
esac
exit 0
EOF
chmod 0755 /usr/local/lib/ndl-claude/logged-in /usr/local/lib/ndl-claude/run /usr/local/lib/ndl-claude/stop
cat > /etc/systemd/system/ndl-claude.service <<'EOF'
[Unit]
Description=No-dal Claude Agent (Claude Code Remote Control)
After=network-online.target
Wants=network-online.target

[Service]
User=claude
Group=claude
WorkingDirectory=/srv
Environment=HOME=/home/claude
Environment=PATH=/home/claude/.local/bin:/usr/local/bin:/usr/bin:/bin
EnvironmentFile=/etc/ndl-claude/env
ExecCondition=/usr/local/lib/ndl-claude/logged-in
ExecStart=/usr/local/lib/ndl-claude/run
# Its screen redraws several times a second; errors go to stderr.
StandardOutput=null
StandardError=journal
Restart=on-failure
RestartSec=15
# Remote Control can ignore SIGTERM while it starts; don't wait the default
# 90 seconds for it on every restart.
TimeoutStopSec=10

[Install]
WantedBy=multi-user.target
EOF
[ -f /etc/ndl-claude/env ] || printf 'NDL_RC_NAME="No-dal"\nNDL_RC_MODE=default\n' > /etc/ndl-claude/env
cat > /usr/local/bin/ndl <<'EOF'
#!/bin/sh
# ndl: the No-dal actions this Claude Agent was granted. See /srv/CLAUDE.md.
set -eu
cfg=${NDL_API_CONFIG:-/etc/ndl-claude/api.json}
if [ ! -r "$cfg" ]; then
  echo "ndl: this agent has no No-dal access configured yet" >&2
  exit 1
fi
url=$(jq -r .url "$cfg")
token=$(jq -r .token "$cfg")
# call prints the reply, or the API's error on stderr and fails.
call() {
  method=$1
  route=$2
  shift 2
  if ! body=$(curl -sS --fail-with-body -X "$method" -H "Authorization: Bearer $token" -H 'Content-Type: application/json' "$url/api/v1/claude-agent/api$route" "$@"); then
    msg=$(printf '%s' "$body" | jq -r '.error // empty' 2>/dev/null || true)
    echo "ndl: ${msg:-request failed}" >&2
    exit 1
  fi
  printf '%s\n' "$body"
}
usage() {
  echo "usage: ndl servers | ndl log SERVER [LINES] | ndl console SERVER COMMAND... | ndl restart SERVER" >&2
  echo "       ndl containers | ndl exec CONTAINER [--timeout SECONDS] COMMAND..." >&2
  exit 2
}
cmd=${1:-}
[ $# -gt 0 ] && shift
case "$cmd" in
  servers) out=$(call GET /servers); printf '%s\n' "$out" | jq . ;;
  log) [ $# -ge 1 ] || usage; out=$(call GET "/servers/$1/log?lines=${2:-200}"); printf '%s\n' "$out" | jq -r .log ;;
  console) [ $# -ge 2 ] || usage; srv=$1; shift; out=$(call POST "/servers/$srv/console" --data "$(jq -nc --arg c "$*" '{command:$c}')"); printf '%s\n' "$out" | jq -r .message ;;
  restart) [ $# -ge 1 ] || usage; out=$(call POST "/servers/$1/restart"); printf '%s\n' "$out" | jq -r .message ;;
  containers) out=$(call GET /containers); printf '%s\n' "$out" | jq . ;;
  exec)
    [ $# -ge 2 ] || usage
    ct=$1; shift
    timeout=300
    if [ "$1" = "--timeout" ]; then [ $# -ge 3 ] || usage; timeout=$2; shift 2; fi
    [ "${1:-}" = "--" ] && shift
    [ $# -ge 1 ] || usage
    out=$(call POST "/containers/$ct/exec" --max-time $((timeout + 60)) --data "$(jq -nc --arg c "$*" --arg d "$PWD" --argjson t "$timeout" '{command:$c, cwd:$d, timeout_sec:$t}')")
    printf '%s' "$out" | jq -j .output
    if [ "$(printf '%s' "$out" | jq -r '.timed_out // false')" = true ]; then echo "ndl: the command timed out after ${timeout}s" >&2; fi
    if [ "$(printf '%s' "$out" | jq -r '.truncated // false')" = true ]; then echo "ndl: only the end of the output is shown" >&2; fi
    exit "$(printf '%s' "$out" | jq -r '.exit_code // 1')"
    ;;
  *) usage ;;
esac
EOF
chmod 0755 /usr/local/bin/ndl
cat > /etc/systemd/system/ndl-claude@.service <<'EOF'
[Unit]
Description=No-dal Claude Agent connection %i (Claude Code Remote Control)
After=network-online.target ndl-claude-fs@%i.service
Wants=network-online.target
Requires=ndl-claude-fs@%i.service

[Service]
User=ca-%i
Group=ca-%i
WorkingDirectory=/conn/%i
Environment=HOME=/home/ca-%i
Environment=TMPDIR=/home/ca-%i/.tmp
Environment=PATH=/home/ca-%i/.local/bin:/usr/local/bin:/usr/bin:/bin
Environment=NDL_API_CONFIG=/etc/ndl-claude/conn/%i/api.json
EnvironmentFile=/etc/ndl-claude/conn/%i/env
ExecCondition=/usr/local/lib/ndl-claude/logged-in
ExecStart=/usr/local/lib/ndl-claude/run
ExecStopPost=-/usr/local/lib/ndl-claude/stop
StandardOutput=null
StandardError=journal
Restart=on-failure
RestartSec=15
# Remote Control can ignore SIGTERM while it starts; don't wait the default
# 90 seconds for it on every restart.
TimeoutStopSec=10

[Install]
WantedBy=multi-user.target
EOF
cat > /etc/systemd/system/ndl-claude-fs@.service <<'EOF'
[Unit]
Description=No-dal Claude Agent connection %i: shared folders with secrets hidden

[Service]
Type=notify
# systemd-tmpfiles sets /srv back to 0755 at boot; the main connection's
# folders must stay out of other connections' reach.
ExecStartPre=/bin/chmod 0700 /srv /home/claude
ExecStart=/usr/local/lib/ndl-claude/ndl-agent claude-fs --config /etc/ndl-claude/conn/%i/fs.json
Restart=always
RestartSec=5
TimeoutStopSec=10

[Install]
WantedBy=multi-user.target
EOF
chmod 0700 /srv
mkdir -p /conn /var/lib/ndl-claude/src
chmod 0755 /conn
chmod 0700 /var/lib/ndl-claude /var/lib/ndl-claude/src
systemctl daemon-reload
systemctl enable ndl-claude.service >/dev/null 2>&1 || true
`

// writeFileScript writes $2 to $1 atomically with mode $3 and owner $4.
const writeFileScript = `set -eu
umask 077
printf '%s' "$2" > "$1.ndl-tmp"
chmod "$3" "$1.ndl-tmp"
chown "$4" "$1.ndl-tmp"
mv "$1.ndl-tmp" "$1"`

func (g Guest) sleep(d time.Duration) {
	if g.Sleep != nil {
		g.Sleep(d)
		return
	}
	time.Sleep(d)
}

// account is a Linux user an assistant runs as: the main connection's
// game server user, or a connection's own user with the
// provider it was set up with.
type account struct {
	user, home, session, service, provider string
}

func mainAccount() account {
	return account{user: GuestUser, home: GuestHome, session: LoginSession, service: Service, provider: ProviderClaude}
}

func connAccount(id, provider string) account {
	p, err := NormalizeProvider(provider)
	if err != nil {
		p = ProviderClaude
	}
	return account{user: ConnUser(id), home: ConnHome(id), session: LoginSession + "-" + id, service: ConnService(id), provider: p}
}

func (a account) bin() string { return a.home + "/.local/bin/" + binName(a.provider) }

func (g Guest) as(ctx context.Context, a account, argv ...string) ([]byte, error) {
	path := a.home + "/.local/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	return g.Run(ctx, append([]string{"runuser", "-u", a.user, "--", "env", "HOME=" + a.home, "PATH=" + path}, argv...)...)
}

func (g Guest) asClaude(ctx context.Context, argv ...string) ([]byte, error) {
	return g.as(ctx, mainAccount(), argv...)
}

// Setup installs everything; it takes several minutes on a fresh container.
func (g Guest) Setup(ctx context.Context) error {
	if out, err := g.Run(ctx, "sh", "-c", setupScript); err != nil {
		return fmt.Errorf("setting up Claude Code failed: %v: %s", err, tail(string(out), 600))
	}
	return nil
}

// Configure writes the Remote Control settings, the API access for ndl and
// CLAUDE.md. It does not restart anything.
func (g Guest) Configure(ctx context.Context, req Request) error {
	name := firstNonEmpty(req.Name, "No-dal")
	if err := ValidName(name); err != nil {
		return err
	}
	mode := firstNonEmpty(req.PermissionMode, "default")
	if err := ValidMode(mode); err != nil {
		return err
	}
	api, _ := json.Marshal(map[string]string{"url": req.APIURL, "token": req.APIToken})
	files := []guestFile{
		{ConfigDir + "/env", fmt.Sprintf("NDL_RC_NAME=%q\nNDL_RC_MODE=%s\n", name, mode), "0644", "root:root"},
		{ConfigDir + "/api.json", string(api) + "\n", "0600", GuestUser + ":" + GuestUser},
	}
	a, err := g.gameAccount(ctx)
	if err != nil {
		return err
	}
	if err = g.writeFiles(ctx, files); err != nil {
		return err
	}
	return g.gameInstructions(ctx, a.provider, req.Grants)
}

type guestFile struct{ path, body, mode, owner string }

func (g Guest) writeFiles(ctx context.Context, files []guestFile) error {
	for _, f := range files {
		if out, err := g.Run(ctx, "sh", "-c", writeFileScript, "sh", f.path, f.body, f.mode, f.owner); err != nil {
			return fmt.Errorf("writing %s: %v: %s", f.path, err, tail(string(out), 300))
		}
	}
	return nil
}

// Status reports Claude Code's install, sign-in and Remote Control state.
func (g Guest) Status(ctx context.Context) Status {
	return g.status(ctx, mainAccount())
}

func (g Guest) status(ctx context.Context, a account) Status {
	st := Status{Provider: a.provider}
	if _, err := g.Run(ctx, "test", "-x", a.bin()); err != nil {
		st.Message = ProviderLabel(a.provider) + " is not installed yet"
		return st
	}
	st.Installed = true
	if out, err := g.as(ctx, a, a.bin(), "--version"); err == nil {
		st.Version = versionRe.FindString(string(out))
	}
	g.authStatus(ctx, a, &st)
	out, _ := g.Run(ctx, "systemctl", "is-active", a.service)
	st.Service = strings.TrimSpace(string(out))
	return st
}

// parseAuth reads claude auth status --json. Only the sign-in state, the
// account's email and the plan are kept.
func parseAuth(raw []byte, st *Status) {
	i := strings.IndexByte(string(raw), '{')
	if i < 0 {
		return
	}
	var m map[string]any
	if json.Unmarshal(raw[i:], &m) != nil {
		return
	}
	st.LoggedIn, _ = m["loggedIn"].(bool)
	for _, k := range []string{"email", "emailAddress", "account"} {
		switch v := m[k].(type) {
		case string:
			st.Account = v
		case map[string]any:
			if e, ok := v["email"].(string); ok {
				st.Account = e
			}
		}
		if st.Account != "" {
			break
		}
	}
	for _, k := range []string{"subscriptionType", "plan"} {
		if v, ok := m[k].(string); ok && v != "" {
			st.Plan = v
			break
		}
	}
}

// LoginStart starts claude auth login in a tmux session and returns the
// sign-in link it prints.
func (g Guest) LoginStart(ctx context.Context) (string, error) {
	info, err := g.loginStart(ctx, mainAccount())
	return info.URL, err
}

func (g Guest) loginStart(ctx context.Context, a account) (LoginInfo, error) {
	_, _ = g.as(ctx, a, "tmux", "kill-session", "-t", a.session)
	argv := append([]string{"env", "BROWSER=/bin/false", "tmux", "new-session", "-d", "-s", a.session, "-x", "1000", "-y", "50"}, a.loginArgv()...)
	if out, err := g.as(ctx, a, argv...); err != nil {
		return LoginInfo{}, fmt.Errorf("starting the sign-in failed: %v: %s", err, tail(string(out), 300))
	}
	for range 30 {
		g.sleep(time.Second)
		out, err := g.as(ctx, a, "tmux", "capture-pane", "-p", "-J", "-t", a.session)
		if err != nil {
			continue
		}
		if info, ok := a.parseLogin(string(out)); ok {
			return info, nil
		}
	}
	return LoginInfo{}, fmt.Errorf("%s did not print a sign-in link; check that the container can reach the internet", ProviderLabel(a.provider))
}

// LoginCode types the code from the sign-in page into the waiting login
// and waits until Claude Code reports it is signed in.
func (g Guest) LoginCode(ctx context.Context, code string) (Status, error) {
	return g.loginCode(ctx, mainAccount(), code)
}

func (g Guest) loginCode(ctx context.Context, a account, code string) (Status, error) {
	code = strings.TrimSpace(code)
	if err := a.validCode(code); err != nil {
		return Status{}, err
	}
	if _, err := g.as(ctx, a, "tmux", "has-session", "-t", a.session); err != nil {
		// A Codex device sign-in ends by itself once approved.
		if st := g.status(ctx, a); st.LoggedIn {
			_ = g.restart(ctx, a)
			st.Service = "activating"
			return st, nil
		}
		return Status{}, errors.New("the sign-in expired; get a new sign-in link")
	}
	// Codex waits for approval on its device page; nothing is typed.
	if a.provider != ProviderCodex {
		if _, err := g.as(ctx, a, "tmux", "send-keys", "-t", a.session, "-l", code); err != nil {
			return Status{}, fmt.Errorf("typing the code failed: %v", err)
		}
		if _, err := g.as(ctx, a, "tmux", "send-keys", "-t", a.session, "Enter"); err != nil {
			return Status{}, fmt.Errorf("typing the code failed: %v", err)
		}
	}
	var st Status
	for range 30 {
		g.sleep(2 * time.Second)
		st = g.status(ctx, a)
		if st.LoggedIn {
			_, _ = g.as(ctx, a, "tmux", "kill-session", "-t", a.session)
			_ = g.restart(ctx, a)
			st.Service = "activating"
			return st, nil
		}
		if _, err := g.as(ctx, a, "tmux", "has-session", "-t", a.session); err != nil {
			break
		}
	}
	out, _ := g.as(ctx, a, "tmux", "capture-pane", "-p", "-J", "-t", a.session)
	_, _ = g.as(ctx, a, "tmux", "kill-session", "-t", a.session)
	msg := "the sign-in did not finish; get a new sign-in link and try again"
	if line := lastLine(string(out)); line != "" {
		msg += " (" + ProviderLabel(a.provider) + " said: " + line + ")"
	}
	return st, errors.New(msg)
}

// Logout signs Claude Code out and stops Remote Control.
func (g Guest) Logout(ctx context.Context) error {
	return g.logout(ctx, mainAccount())
}

func (g Guest) logout(ctx context.Context, a account) error {
	_, _ = g.Run(ctx, "systemctl", "stop", a.service)
	if out, err := g.as(ctx, a, a.logoutArgv()...); err != nil {
		return fmt.Errorf("signing out failed: %v: %s", err, tail(string(out), 300))
	}
	return nil
}

// Restart restarts Remote Control. Its condition skips it while signed out.
func (g Guest) Restart(ctx context.Context) error {
	return g.restart(ctx, mainAccount())
}

func (g Guest) restart(ctx context.Context, a account) error {
	if out, err := g.Run(ctx, "systemctl", "restart", a.service); err != nil {
		return fmt.Errorf("restarting Remote Control failed: %v: %s", err, tail(string(out), 300))
	}
	return nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = "..." + s[len(s)-n:]
	}
	return s
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" && !strings.HasPrefix(l, "Paste code") {
			return tail(l, 200)
		}
	}
	return ""
}
