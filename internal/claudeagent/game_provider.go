package claudeagent

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// The game account owns /srv and its mapped UID is part of every game ACL.
// Keep that identity and exactly one supervised service. The target of the
// systemd drop-in is the provider selection, including after a guest reboot.
const gameProviderScript = `set -eu
link=/etc/systemd/system/ndl-claude.service.d/50-provider.conf
if [ -L "$link" ]; then
  case "$(readlink "$link")" in
    /etc/ndl-claude/game-claude.conf) echo claude ;;
    /etc/ndl-claude/game-codex.conf) echo codex ;;
    /etc/ndl-claude/game-antigravity.conf) echo antigravity ;;
    *) exit 1 ;;
  esac
elif [ -e "$link" ]; then exit 1
else echo claude
fi`

func (g Guest) gameAccount(ctx context.Context) (account, error) {
	out, err := g.Run(ctx, "sh", "-c", gameProviderScript)
	p := strings.TrimSpace(string(out))
	if err != nil || p == "" {
		return account{}, errors.New("cannot determine the game server provider")
	}
	if _, err = NormalizeProvider(p); err != nil {
		return account{}, err
	}
	a := mainAccount()
	a.provider = p
	if p != ProviderClaude {
		a.session += "-" + p
	}
	return a, nil
}

const gameInstallScript = `set -eu
p=$1
u=claude
home=/home/claude
test "$(id -u "$u")" = 1000
test -x /usr/local/lib/ndl-claude/stop
runuser -u "$u" -- mkdir -p "$home/.tmp"
case "$p" in
` + remoteInstallCases + `
  claude) test -x "$home/.local/bin/claude" ;;
  *) exit 1 ;;
esac`

const selectGameScript = `set -eu
p=$1
case "$p" in claude|codex|antigravity) ;; *) exit 1 ;; esac
dir=/etc/systemd/system/ndl-claude.service.d
file=/etc/ndl-claude/game-$p.conf
link=$dir/50-provider.conf
mkdir -p "$dir"
printf '[Service]\nEnvironment=NDL_PROVIDER=%s\nEnvironment=TMPDIR=/home/claude/.tmp\nExecStopPost=-/usr/local/lib/ndl-claude/stop\n' "$p" > "$file.tmp"
mv -T "$file.tmp" "$file"
old=$(readlink "$link" || true)
systemctl stop ndl-claude.service
ln -sfn "$file" "$link.new"
mv -Tf "$link.new" "$link"
if ! systemctl daemon-reload; then
  if [ -n "$old" ]; then ln -sfn "$old" "$link"; else unlink "$link"; fi
  systemctl daemon-reload
  exit 1
fi`

// Write provider instructions as the unprivileged game user. The working
// directory is writable by that account, so never follow a pre-existing link.
func (g Guest) gameInstructions(ctx context.Context, provider string, grants []Grant) error {
	for _, name := range ContextFiles(provider) {
		body := strings.Replace(ClaudeMD(grants), "# No-dal Claude Agent", "# No-dal AI", 1)
		_, err := g.as(ctx, mainAccount(), "sh", "-c", `set -eu
tmp=$(mktemp /srv/.ndl-instructions.XXXXXXXX)
printf '%s' "$2" > "$tmp"
mv -Tf "$tmp" "$1"`, "sh", WorkDir+"/"+name, body)
		if err != nil {
			return fmt.Errorf("cannot update game server instructions for %s", ProviderLabel(provider))
		}
	}
	return nil
}

// GameAction routes the game account through the same provider logic as LXC
// connections. A stale tab may never send a login code to a different CLI.
func (g Guest) GameAction(ctx context.Context, action string, req Request) (any, error) {
	a, err := g.gameAccount(ctx)
	if err != nil {
		return nil, err
	}
	if action != "status" && action != "" && action != "restart" {
		expected, err := NormalizeProvider(req.Provider)
		if err != nil || expected != a.provider {
			return nil, errors.New("game server provider changed; refresh AI and try again")
		}
	}
	switch action {
	case "game-switch":
		p, err := NormalizeProvider(req.NextProvider)
		if err != nil || p == a.provider || req.NextProvider != p {
			return nil, errors.New("choose a different supported provider")
		}
		if g.status(ctx, a).LoggedIn {
			return nil, errors.New("sign out of the current game server provider before switching")
		}
		if _, err = g.Run(ctx, "sh", "-c", gameInstallScript, "sh", p); err != nil {
			return nil, fmt.Errorf("could not prepare %s in the AI container", ProviderLabel(p))
		}
		if err = g.gameInstructions(ctx, p, req.Grants); err != nil {
			return nil, err
		}
		_, _ = g.as(ctx, a, "tmux", "kill-session", "-t", a.session)
		if _, err = g.Run(ctx, "sh", "-c", selectGameScript, "sh", p); err != nil {
			return nil, errors.New("could not switch the game server service; refresh AI to check its status")
		}
		a.provider = p
	case "game-pair":
		if a.provider != ProviderCodex {
			return nil, errors.New("pairing requires Codex")
		}
		return g.pair(ctx, a)
	case "login-start":
		info, err := g.loginStart(ctx, a)
		if err != nil {
			return nil, err
		}
		st := g.status(ctx, a)
		st.LoginURL, st.LoginUserCode, st.LoginPaste = info.URL, info.UserCode, info.Paste
		return st, nil
	case "login-code":
		return g.loginCode(ctx, a, req.Code)
	case "logout":
		err = g.logout(ctx, a)
	case "restart":
		err = g.restart(ctx, a)
	case "status", "":
	default:
		return nil, errors.New("unknown game server action")
	}
	if err != nil {
		return nil, err
	}
	return g.status(ctx, a), nil
}
