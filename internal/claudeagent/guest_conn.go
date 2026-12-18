package claudeagent

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const remoteInstallCases = `  codex)
    # Codex sandboxes its commands with bubblewrap.
    if ! command -v bwrap >/dev/null 2>&1; then
      DEBIAN_FRONTEND=noninteractive apt-get install -y -q bubblewrap >/dev/null 2>&1 || {
        apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q bubblewrap; }
    fi
    if [ ! -x "$home/.local/bin/codex" ]; then
      (cd "$home" && runuser -u "$u" -- env HOME="$home" PATH=/usr/local/bin:/usr/bin:/bin CODEX_NON_INTERACTIVE=true sh -c 'curl -fsSL https://chatgpt.com/codex/install.sh | sh')
    fi
    test -x "$home/.local/bin/codex"
    ;;
  antigravity)
    if [ ! -x "$home/.local/bin/agy" ]; then
      (cd "$home" && runuser -u "$u" -- env HOME="$home" PATH=/usr/local/bin:/usr/bin:/bin bash -c 'curl -fsSL https://antigravity.google/cli/install.sh | bash')
    fi
    test -x "$home/.local/bin/agy"
    # Its remote control daemon is a systemd user service that must run
    # without anyone logged in.
    loginctl enable-linger "$u" >/dev/null 2>&1 || true
    ;;
`

// connSetupScript makes a connection's user, folders and units and
// installs its assistant. $1 is the connection id, $2 its user id, $3 the
// provider (claude, codex or antigravity). It is safe to run again.
// Each provider's own installer puts it in the user's ~/.local/bin; they
// run from the user's home, since the Codex installer fails in a working
// folder the user cannot read.
const connSetupScript = `set -eu
id=$1
uid=$2
p=${3:-claude}
u=ca-$id
home=/home/$u
if ! id "$u" >/dev/null 2>&1; then
  if getent passwd "$uid" >/dev/null; then
    echo "user id $uid is already used by $(getent passwd "$uid" | cut -d: -f1)" >&2
    exit 1
  fi
  useradd -m -u "$uid" -U -s /bin/bash "$u"
fi
[ "$(id -u "$u")" = "$uid" ] || { echo "user $u does not have id $uid" >&2; exit 1; }
chmod 0700 "$home" /home/claude
mkdir -p "$home/.tmp" "/conn/$id" "/etc/ndl-claude/conn/$id" "/var/lib/ndl-claude/src/$id"
chown "$u:$u" "$home/.tmp" "/conn/$id"
chmod 0700 "$home/.tmp" "/conn/$id" "/var/lib/ndl-claude/src/$id"
case "$p" in
` + remoteInstallCases + `  *)
    if [ ! -x "$home/.local/bin/claude" ]; then
      runuser -u "$u" -- env HOME="$home" PATH=/usr/local/bin:/usr/bin:/bin sh -c 'curl -fsSL https://claude.ai/install.sh | bash'
    fi
    test -x "$home/.local/bin/claude"
    f=$home/.claude.json
    [ -s "$f" ] || echo '{}' > "$f"
    jq --arg d "/conn/$id" '.hasCompletedOnboarding = true | .projects[$d].hasTrustDialogAccepted = true' "$f" > "$f.tmp"
    mv "$f.tmp" "$f"
    chown "$u:$u" "$f"
    chmod 600 "$f"
    ;;
esac
[ -f "/etc/ndl-claude/conn/$id/fs.json" ] || echo '[]' > "/etc/ndl-claude/conn/$id/fs.json"
[ -f "/etc/ndl-claude/conn/$id/env" ] || printf 'NDL_RC_NAME="%s"\nNDL_RC_MODE=default\nNDL_PROVIDER=%s\n' "$u" "$p" > "/etc/ndl-claude/conn/$id/env"
systemctl enable "ndl-claude-fs@$id.service" "ndl-claude@$id.service" >/dev/null 2>&1 || true
`

// connRemoveScript takes a connection away. Its shared folders must
// already be unmounted: folders are only removed when empty, and the
// working folder never across a mount, so nothing of a granted container
// can be deleted through them.
const connRemoveScript = `set -eu
id=$1
u=ca-$id
systemctl disable --now "ndl-claude@$id.service" "ndl-claude-fs@$id.service" >/dev/null 2>&1 || true
loginctl disable-linger "$u" >/dev/null 2>&1 || true
if findmnt -rn -o TARGET | grep -q -e "^/conn/$id\(/\|$\)" -e "^/var/lib/ndl-claude/src/$id\(/\|$\)"; then
  echo "folders of connection $id are still mounted; restart the agent's container and remove it again" >&2
  exit 1
fi
pkill -KILL -u "$u" 2>/dev/null || true
if id "$u" >/dev/null 2>&1; then userdel -r "$u" 2>/dev/null || userdel "$u"; fi
rm -rf --one-file-system "/conn/$id" "/etc/ndl-claude/conn/$id"
[ -d "/var/lib/ndl-claude/src/$id" ] && find "/var/lib/ndl-claude/src/$id" -xdev -depth -type d -empty -delete
true
`

// FSBinary is where the agent's own binary is put in the container to run
// the filter filesystem (ndl-agent claude-fs).
const FSBinary = "/usr/local/lib/ndl-claude/ndl-agent"

// ConnSetup installs the shared pieces and the connection's user.
func (g Guest) ConnSetup(ctx context.Context, c Connection) error {
	if err := g.Setup(ctx); err != nil {
		return err
	}
	if out, err := g.Run(ctx, "sh", "-c", connSetupScript, "sh", c.ID, strconv.Itoa(c.UID), providerOf(c)); err != nil {
		return fmt.Errorf("setting up connection %s failed: %v: %s", c.ID, err, tail(string(out), 600))
	}
	return nil
}

// ConnApply writes the connection's settings, API access, folder list and
// CLAUDE.md, then restarts its filter filesystem and Remote Control.
func (g Guest) ConnApply(ctx context.Context, c Connection, apiURL, token string) error {
	// Setup is quick once installed, and brings the shared units up to date.
	if err := g.Setup(ctx); err != nil {
		return err
	}
	api, _ := json.Marshal(map[string]string{"url": apiURL, "token": token})
	mounts := HideMounts(c)
	if mounts == nil {
		mounts = []HideMount{}
	}
	fsj, _ := json.Marshal(mounts)
	dir := ConnConfigRoot + "/" + c.ID
	u := ConnUser(c.ID)
	files := []guestFile{
		{dir + "/env", fmt.Sprintf("NDL_RC_NAME=%q\nNDL_RC_MODE=%s\nNDL_PROVIDER=%s\n", c.Name, c.PermissionMode, providerOf(c)), "0644", "root:root"},
		{dir + "/api.json", string(api) + "\n", "0600", u + ":" + u},
		{dir + "/fs.json", string(fsj) + "\n", "0644", "root:root"},
	}
	// The same instructions under each name the assistant reads.
	for _, name := range ContextFiles(providerOf(c)) {
		files = append(files, guestFile{ConnWorkDir(c.ID) + "/" + name, ConnClaudeMD(c), "0644", "root:root"})
	}
	if err := g.writeFiles(ctx, files); err != nil {
		return err
	}
	if out, err := g.Run(ctx, "systemctl", "restart", ConnFSService(c.ID)); err != nil {
		return fmt.Errorf("mounting the shared folders failed: %v: %s", err, tail(string(out), 300))
	}
	return g.restart(ctx, connAccount(c.ID, c.Provider))
}

// ConnToken rewrites only the connection's API access.
func (g Guest) ConnToken(ctx context.Context, id, apiURL, token string) error {
	api, _ := json.Marshal(map[string]string{"url": apiURL, "token": token})
	u := ConnUser(id)
	return g.writeFiles(ctx, []guestFile{{ConnConfigRoot + "/" + id + "/api.json", string(api) + "\n", "0600", u + ":" + u}})
}

// ConnStatus reports a connection's install, sign-in and Remote Control.
func (g Guest) ConnStatus(ctx context.Context, c Connection) Status {
	id := c.ID
	if _, err := g.Run(ctx, "id", "-u", ConnUser(id)); err != nil {
		return Status{Provider: providerOf(c), Message: "the connection is not set up yet"}
	}
	st := g.status(ctx, connAccount(id, c.Provider))
	if out, _ := g.Run(ctx, "systemctl", "is-active", ConnFSService(id)); strings.TrimSpace(string(out)) == "failed" {
		st.Message = "its shared folders failed to mount; check them under AI"
	}
	return st
}

// ConnLoginStart starts a connection's sign-in.
func (g Guest) ConnLoginStart(ctx context.Context, c Connection) (LoginInfo, error) {
	return g.loginStart(ctx, connAccount(c.ID, c.Provider))
}

// ConnLoginCode finishes a connection's sign-in. For Codex, whose sign-in
// is approved on its own page, code is empty and this waits for it.
func (g Guest) ConnLoginCode(ctx context.Context, c Connection, code string) (Status, error) {
	return g.loginCode(ctx, connAccount(c.ID, c.Provider), code)
}

// ConnLogout signs a connection out.
func (g Guest) ConnLogout(ctx context.Context, c Connection) error {
	return g.logout(ctx, connAccount(c.ID, c.Provider))
}

// ConnRestart restarts a connection's Remote Control.
func (g Guest) ConnRestart(ctx context.Context, c Connection) error {
	return g.restart(ctx, connAccount(c.ID, c.Provider))
}

// providerOf is a connection's provider, Claude when unset.
func providerOf(c Connection) string {
	p, err := NormalizeProvider(c.Provider)
	if err != nil {
		return ProviderClaude
	}
	return p
}

// ConnRemove deletes the connection's user, sign-in and settings.
func (g Guest) ConnRemove(ctx context.Context, id string) error {
	if out, err := g.Run(ctx, "sh", "-c", connRemoveScript, "sh", id); err != nil {
		return fmt.Errorf("removing connection %s failed: %v: %s", id, err, tail(string(out), 400))
	}
	return nil
}
