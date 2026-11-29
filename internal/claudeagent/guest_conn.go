package claudeagent

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// connSetupScript makes a connection's user, folders and units and
// installs Claude Code for it. $1 is the connection id, $2 its user id.
// It is safe to run again.
const connSetupScript = `set -eu
id=$1
uid=$2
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
[ -f "/etc/ndl-claude/conn/$id/fs.json" ] || echo '[]' > "/etc/ndl-claude/conn/$id/fs.json"
[ -f "/etc/ndl-claude/conn/$id/env" ] || printf 'NDL_RC_NAME="%s"\nNDL_RC_MODE=default\n' "$u" > "/etc/ndl-claude/conn/$id/env"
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
	if out, err := g.Run(ctx, "sh", "-c", connSetupScript, "sh", c.ID, strconv.Itoa(c.UID)); err != nil {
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
	err := g.writeFiles(ctx, []guestFile{
		{dir + "/env", fmt.Sprintf("NDL_RC_NAME=%q\nNDL_RC_MODE=%s\n", c.Name, c.PermissionMode), "0644", "root:root"},
		{dir + "/api.json", string(api) + "\n", "0600", u + ":" + u},
		{dir + "/fs.json", string(fsj) + "\n", "0644", "root:root"},
		{ConnWorkDir(c.ID) + "/CLAUDE.md", ConnClaudeMD(c), "0644", "root:root"},
	})
	if err != nil {
		return err
	}
	if out, err := g.Run(ctx, "systemctl", "restart", ConnFSService(c.ID)); err != nil {
		return fmt.Errorf("mounting the shared folders failed: %v: %s", err, tail(string(out), 300))
	}
	return g.restart(ctx, connAccount(c.ID))
}

// ConnToken rewrites only the connection's API access.
func (g Guest) ConnToken(ctx context.Context, id, apiURL, token string) error {
	api, _ := json.Marshal(map[string]string{"url": apiURL, "token": token})
	u := ConnUser(id)
	return g.writeFiles(ctx, []guestFile{{ConnConfigRoot + "/" + id + "/api.json", string(api) + "\n", "0600", u + ":" + u}})
}

// ConnStatus reports a connection's install, sign-in and Remote Control.
func (g Guest) ConnStatus(ctx context.Context, id string) Status {
	if _, err := g.Run(ctx, "id", "-u", ConnUser(id)); err != nil {
		return Status{Message: "the connection is not set up yet"}
	}
	st := g.status(ctx, connAccount(id))
	if out, _ := g.Run(ctx, "systemctl", "is-active", ConnFSService(id)); strings.TrimSpace(string(out)) == "failed" {
		st.Message = "its shared folders failed to mount; check them under Claude Agent"
	}
	return st
}

// ConnLoginStart starts a connection's sign-in.
func (g Guest) ConnLoginStart(ctx context.Context, id string) (string, error) {
	return g.loginStart(ctx, connAccount(id))
}

// ConnLoginCode finishes a connection's sign-in.
func (g Guest) ConnLoginCode(ctx context.Context, id, code string) (Status, error) {
	return g.loginCode(ctx, connAccount(id), code)
}

// ConnLogout signs a connection out.
func (g Guest) ConnLogout(ctx context.Context, id string) error {
	return g.logout(ctx, connAccount(id))
}

// ConnRestart restarts a connection's Remote Control.
func (g Guest) ConnRestart(ctx context.Context, id string) error {
	return g.restart(ctx, connAccount(id))
}

// ConnRemove deletes the connection's user, sign-in and settings.
func (g Guest) ConnRemove(ctx context.Context, id string) error {
	if out, err := g.Run(ctx, "sh", "-c", connRemoveScript, "sh", id); err != nil {
		return fmt.Errorf("removing connection %s failed: %v: %s", id, err, tail(string(out), 400))
	}
	return nil
}
