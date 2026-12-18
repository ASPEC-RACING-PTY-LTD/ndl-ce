package claudeagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// AI providers a connection can run. Each is installed for the
// connection's own user and runs as that user's remote control service,
// started from the provider's own app or website:
//
//   - claude: Claude Code Remote Control (claude.ai/code, the Claude app).
//   - codex: Codex (ChatGPT). Remote control is marked experimental by
//     the Codex CLI, and OpenAI does not support it on Linux hosts yet.
//     Paired from the ChatGPT app with a short code.
//   - antigravity: Google Antigravity CLI (personal Google accounts),
//     controlled from antigravity.google.com.
//
// Every command below was checked against the providers' own CLIs
// (claude, codex 0.177.4, agy 1.5.30) on Debian 13.
const (
	ProviderClaude      = "claude"
	ProviderCodex       = "codex"
	ProviderAntigravity = "antigravity"
)

// Providers in the order they are offered.
var Providers = []string{ProviderClaude, ProviderCodex, ProviderAntigravity}

// ProviderLabel is a provider's name for people.
func ProviderLabel(p string) string {
	switch p {
	case ProviderCodex:
		return "Codex (ChatGPT)"
	case ProviderAntigravity:
		return "Antigravity (Google)"
	}
	return "Claude Code"
}

// NormalizeProvider checks a provider; empty is Claude.
func NormalizeProvider(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return ProviderClaude, nil
	}
	for _, v := range Providers {
		if v == p {
			return p, nil
		}
	}
	return "", fmt.Errorf("provider must be one of %s", strings.Join(Providers, ", "))
}

// ContextFiles are the instruction files a provider reads from its
// working folder.
func ContextFiles(p string) []string {
	switch p {
	case ProviderCodex:
		return []string{"AGENTS.md"}
	case ProviderAntigravity:
		return []string{"GEMINI.md", "AGENTS.md"}
	}
	return []string{"CLAUDE.md"}
}

func binName(p string) string {
	switch p {
	case ProviderCodex:
		return "codex"
	case ProviderAntigravity:
		return "agy"
	}
	return "claude"
}

var (
	versionRe = regexp.MustCompile(`\d+\.\d+\.\d+`)
	// claude auth login prints a claude.ai authorize link.
	claudeLoginRe = regexp.MustCompile(`https://\S+/oauth/authorize\?\S+`)
	// codex login --device-auth prints a device page and a one-time code.
	codexLoginRe = regexp.MustCompile(`https://auth\.openai\.com/codex/device\S*`)
	codexCodeRe  = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4,6}\b`)
	// agy login --no-browser prints a Google sign-in link.
	agyLoginRe = regexp.MustCompile(`https://accounts\.google\.com/o/oauth2/auth\?\S+`)
	// Antigravity takes the code from the page or the whole callback URL.
	agyCodeRe = regexp.MustCompile(`^[A-Za-z0-9_#.~/:?&=%+-]+$`)
)

// loginArgv is the command that signs a provider in.
func (a account) loginArgv() []string {
	switch a.provider {
	case ProviderCodex:
		return []string{a.bin(), "login", "--device-auth"}
	case ProviderAntigravity:
		return []string{"env", "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1", a.bin(), "login", "--no-browser"}
	}
	return []string{a.bin(), "auth", "login", "--claudeai"}
}

// LoginInfo is what a started sign-in shows the operator: a link, and for
// Codex a one-time code to type there. Paste says whether a code from the
// page must be sent back.
type LoginInfo struct {
	URL      string
	UserCode string
	Paste    bool
}

// parseLogin finds a provider's sign-in details in its terminal output.
func (a account) parseLogin(out string) (LoginInfo, bool) {
	switch a.provider {
	case ProviderCodex:
		u := codexLoginRe.FindString(out)
		c := codexCodeRe.FindString(out)
		return LoginInfo{URL: u, UserCode: c}, u != "" && c != ""
	case ProviderAntigravity:
		u := agyLoginRe.FindString(out)
		return LoginInfo{URL: u, Paste: true}, u != ""
	}
	u := claudeLoginRe.FindString(out)
	return LoginInfo{URL: u, Paste: true}, u != ""
}

// validCode checks what the operator pasted back.
func (a account) validCode(code string) error {
	switch a.provider {
	case ProviderCodex:
		return nil // nothing is pasted back
	case ProviderAntigravity:
		if len(code) < 8 || len(code) > 2000 || !agyCodeRe.MatchString(code) {
			return errors.New("that does not look like a sign-in code; copy the whole code (or the whole page address) from the page")
		}
		return nil
	}
	return ValidCode(code)
}

// authStatus reads whether a provider is signed in.
func (g Guest) authStatus(ctx context.Context, a account, st *Status) {
	switch a.provider {
	case ProviderCodex:
		out, _ := g.as(ctx, a, a.bin(), "login", "status")
		s := string(out)
		st.LoggedIn = strings.Contains(s, "Logged in") && !strings.Contains(s, "Not logged in")
		if st.LoggedIn && strings.Contains(s, "ChatGPT") {
			st.Plan = "ChatGPT"
		}
	case ProviderAntigravity:
		_, err := g.as(ctx, a, "env", "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1", a.bin(), "login", "--status")
		st.LoggedIn = err == nil
	default:
		if out, err := g.as(ctx, a, a.bin(), "auth", "status", "--json"); err == nil || len(out) > 0 {
			parseAuth(out, st)
		}
	}
}

// logoutArgv signs a provider out.
func (a account) logoutArgv() []string {
	switch a.provider {
	case ProviderCodex:
		// Older builds lack "codex logout"; the sign-in is this file.
		return []string{"sh", "-c", `"$1" logout 2>/dev/null || rm -f "$HOME/.codex/auth.json"`, "sh", a.bin()}
	case ProviderAntigravity:
		return []string{"env", "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1", a.bin(), "logout"}
	}
	return []string{a.bin(), "auth", "logout"}
}

// PairInfo is a Codex pairing code for the ChatGPT app.
type PairInfo struct {
	Code string `json:"code"`
	// Link opens the pairing on a phone with the ChatGPT app.
	Link string `json:"link,omitempty"`
}

// The supervised Codex runs with --no-daemon in the connection's project
// directory. Point only the pairing client at its foreground socket. Never
// start another server or change the user's real daemon socket.
const codexPairScript = `set -eu
socket=
for dir in /tmp/codex-rc-* "$HOME"/.tmp/codex-rc-*; do
    [ -d "$dir" ] && [ ! -L "$dir" ] && [ -O "$dir" ] || continue
    [ -S "$dir/rc.sock" ] && [ -O "$dir/rc.sock" ] || continue
    target=$(readlink -f "$dir/rc.sock") || continue
    awk -v path="$target" '$4 == "00010000" && $8 == path { found=1 } END { exit !found }' /proc/net/unix || continue
    if [ -n "$socket" ]; then echo NDL_PAIR_AMBIGUOUS; exit 1; fi
    socket=$target
done
if [ -z "$socket" ]; then echo NDL_PAIR_OFFLINE; exit 1; fi
umask 077
base=$(mktemp -d "$HOME/.tmp/ndl-pair.XXXXXXXX")
trap 'rm -rf -- "$base"' EXIT
mkdir "$base/app-server-control"
ln -s "$socket" "$base/app-server-control/app-server-control.sock"
CODEX_HOME="$base" "$1" remote-control pair --json`

// ConnPair asks a Codex connection for a short-lived pairing code.
func (g Guest) ConnPair(ctx context.Context, id string) (PairInfo, error) {
	if err := ValidConnID(id); err != nil {
		return PairInfo{}, err
	}
	return g.pair(ctx, connAccount(id, ProviderCodex))
}

func (g Guest) pair(ctx context.Context, a account) (PairInfo, error) {
	out, err := g.as(ctx, a, "sh", "-c", codexPairScript, "ndl-pair", a.bin())
	if err != nil {
		switch strings.TrimSpace(string(out)) {
		case "NDL_PAIR_OFFLINE":
			return PairInfo{}, errors.New("Codex remote control is not listening for this connection")
		case "NDL_PAIR_AMBIGUOUS":
			return PairInfo{}, errors.New("multiple Codex servers are listening for this connection")
		}
		return PairInfo{}, errors.New("Codex could not create a pairing code")
	}
	return parsePairInfo(out)
}

func parsePairInfo(raw []byte) (PairInfo, error) {
	var reply struct {
		Manual string `json:"manualPairingCode"`
		Pair   string `json:"pairingCode"`
		Legacy string `json:"pairing_code"`
		Code   string `json:"code"`
		Short  string `json:"manualCode"`
	}
	i := strings.IndexByte(string(raw), '{')
	if i < 0 || json.Unmarshal(raw[i:], &reply) != nil {
		return PairInfo{}, errors.New("invalid Codex pairing response")
	}
	info := PairInfo{}
	for _, s := range []string{reply.Manual, reply.Short, reply.Pair, reply.Legacy, reply.Code} {
		if s != "" {
			info.Code = s
			break
		}
	}
	if info.Code == "" {
		return PairInfo{}, errors.New("Codex returned no pairing code")
	}
	token := reply.Pair
	if token == "" {
		token = reply.Legacy
	}
	if token != "" {
		info.Link = "https://chatgpt.com/codex/pair?pairing_code=" + url.QueryEscape(token)
	}
	return info, nil
}
