package claudeagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// ConnPair asks a Codex connection for a short-lived pairing code.
func (g Guest) ConnPair(ctx context.Context, id string) (PairInfo, error) {
	a := connAccount(id, ProviderCodex)
	out, err := g.as(ctx, a, a.bin(), "remote-control", "pair", "--json")
	if err != nil {
		return PairInfo{}, fmt.Errorf("Codex could not make a pairing code: %s", tail(string(out), 300))
	}
	code := findPairingCode(out)
	if code == "" {
		return PairInfo{}, fmt.Errorf("Codex printed no pairing code: %s", tail(string(out), 300))
	}
	return PairInfo{Code: code, Link: "https://chatgpt.com/codex/pair?pairing_code=" + code}, nil
}

// findPairingCode reads the code from codex remote-control pair --json.
func findPairingCode(raw []byte) string {
	i := strings.IndexByte(string(raw), '{')
	if i < 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(raw[i:], &m) != nil {
		return ""
	}
	for _, k := range []string{"pairingCode", "pairing_code", "code", "manualCode"} {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}
