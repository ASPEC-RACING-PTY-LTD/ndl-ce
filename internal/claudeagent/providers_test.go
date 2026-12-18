package claudeagent

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Sign-in output exactly as the real CLIs printed it (codex 0.177.4,
// agy 1.5.30) in a Debian 13 container.
const (
	codexDeviceOutput = `Welcome to Codex [v0.177.4]
OpenAI's command-line coding agent
Follow these steps to sign in with ChatGPT using device code authorization:
1. Open this link in your browser and sign in to your account
   https://auth.openai.com/codex/device
2. Enter this one-time code (expires in 15 minutes)
   Z66O-RLSLG
Continue only if you started this login in Codex. If a website or another person gave you this code, cancel.`
	agyLoginOutput = `Open this URL in a browser to sign in with Google:
  https://accounts.google.com/o/oauth2/auth?access_type=offline&client_id=884354919052-x.apps.googleusercontent.com&code_challenge=LEaB&code_challenge_method=S256&prompt=consent&redirect_uri=https%3A%2F%2Fantigravity.google%2Foauth-callback&response_type=code&scope=https%3A%2F%2Fwww.googleapis.com%2Fauth%2Fflexible-api&state=VV5a
Paste the authorization code (or full callback URL) and press Enter:`
)

func TestProvidersNormalizeAndFiles(t *testing.T) {
	if p, err := NormalizeProvider(""); err != nil || p != ProviderClaude {
		t.Fatalf("empty provider: %q %v", p, err)
	}
	if _, err := NormalizeProvider("gpt"); err == nil {
		t.Fatal("unknown provider accepted")
	}
	c, err := NormalizeConnection(Connection{ID: "ops", Name: "Ops", UID: FirstConnUID, Provider: "codex"})
	if err != nil || c.Provider != ProviderCodex {
		t.Fatalf("codex connection: %+v %v", c, err)
	}
	if _, err := NormalizeConnection(Connection{ID: "ops", Name: "Ops", UID: FirstConnUID, Provider: "gemini-api"}); err == nil {
		t.Fatal("bad provider accepted")
	}
	if strings.Join(ContextFiles(ProviderCodex), ",") != "AGENTS.md" || strings.Join(ContextFiles(ProviderAntigravity), ",") != "GEMINI.md,AGENTS.md" ||
		strings.Join(ContextFiles(ProviderClaude), ",") != "CLAUDE.md" {
		t.Fatal("context files")
	}
	for p, bin := range map[string]string{ProviderClaude: "/home/ca-x/.local/bin/claude", ProviderCodex: "/home/ca-x/.local/bin/codex", ProviderAntigravity: "/home/ca-x/.local/bin/agy"} {
		if got := connAccount("x", p).bin(); got != bin {
			t.Fatalf("%s bin %s", p, got)
		}
	}
}

func TestParseLoginPerProvider(t *testing.T) {
	info, ok := connAccount("x", ProviderCodex).parseLogin(codexDeviceOutput)
	if !ok || info.URL != "https://auth.openai.com/codex/device" || info.UserCode != "Z66O-RLSLG" || info.Paste {
		t.Fatalf("codex: %+v %v", info, ok)
	}
	info, ok = connAccount("x", ProviderAntigravity).parseLogin(agyLoginOutput)
	if !ok || !strings.HasPrefix(info.URL, "https://accounts.google.com/o/oauth2/auth?") || !strings.HasSuffix(info.URL, "state=VV5a") || !info.Paste {
		t.Fatalf("antigravity: %+v %v", info, ok)
	}
	// Codex must show both the page and the code before it counts.
	if _, ok := connAccount("x", ProviderCodex).parseLogin("1. Open this link\n   https://auth.openai.com/codex/device\n"); ok {
		t.Fatal("codex sign-in without its code")
	}
	agy := connAccount("x", ProviderAntigravity)
	for _, good := range []string{"4/0AVGzR1A-example_code", "https://antigravity.google/oauth-callback?code=4/0AVG&state=VV5a"} {
		if err := agy.validCode(good); err != nil {
			t.Fatalf("antigravity code %q: %v", good, err)
		}
	}
	for _, bad := range []string{"short", "has space in it", "x\";rm -rf /"} {
		if agy.validCode(bad) == nil {
			t.Fatalf("antigravity accepted %q", bad)
		}
	}
	if connAccount("x", ProviderCodex).validCode("") != nil {
		t.Fatal("codex needs no code")
	}
}

// fakeContainer answers the commands the guest runs.
type fakeContainer struct {
	calls  [][]string
	answer func(argv []string) ([]byte, error)
}

func (f *fakeContainer) run(_ context.Context, argv ...string) ([]byte, error) {
	f.calls = append(f.calls, argv)
	if f.answer != nil {
		return f.answer(argv)
	}
	return nil, nil
}

func (f *fakeContainer) joined() string {
	var b strings.Builder
	for _, c := range f.calls {
		b.WriteString(strings.Join(c, " "))
		b.WriteString("\n")
	}
	return b.String()
}

func TestCodexSignInNeedsNoPastedCode(t *testing.T) {
	ctx := context.Background()
	signedIn := false
	f := &fakeContainer{}
	f.answer = func(argv []string) ([]byte, error) {
		s := strings.Join(argv, " ")
		switch {
		case strings.Contains(s, "tmux capture-pane"):
			return []byte(codexDeviceOutput), nil
		case strings.Contains(s, "tmux has-session"):
			if signedIn {
				return nil, errors.New("no session")
			}
			return nil, nil
		case strings.Contains(s, "codex login status"):
			if signedIn {
				return []byte("Logged in using ChatGPT\n"), nil
			}
			return []byte("Not logged in\n"), nil
		case strings.Contains(s, "codex --version"):
			return []byte("codex-cli 0.177.4\n"), nil
		}
		return nil, nil
	}
	g := Guest{Run: f.run, Sleep: func(time.Duration) {}}
	c := Connection{ID: "ops", Provider: ProviderCodex}
	info, err := g.ConnLoginStart(ctx, c)
	if err != nil || info.UserCode != "Z66O-RLSLG" {
		t.Fatalf("start: %+v %v", info, err)
	}
	if !strings.Contains(f.joined(), "codex login --device-auth") {
		t.Fatalf("calls:\n%s", f.joined())
	}
	// The operator approves on the device page; then "finish" with no code.
	signedIn = true
	st, err := g.ConnLoginCode(ctx, c, "")
	if err != nil || !st.LoggedIn || st.Plan != "ChatGPT" || st.Version != "0.177.4" || st.Provider != ProviderCodex {
		t.Fatalf("finish: %+v %v", st, err)
	}
	if strings.Contains(f.joined(), "send-keys") {
		t.Fatal("typed into a Codex device sign-in")
	}
}

func TestAntigravitySignInPastesTheCode(t *testing.T) {
	ctx := context.Background()
	signedIn := false
	f := &fakeContainer{}
	f.answer = func(argv []string) ([]byte, error) {
		s := strings.Join(argv, " ")
		switch {
		case strings.Contains(s, "tmux capture-pane"):
			return []byte(agyLoginOutput), nil
		case strings.Contains(s, "agy login --status"):
			if signedIn {
				return nil, nil
			}
			return []byte("Error: not signed in"), errors.New("exit 1")
		case strings.Contains(s, "send-keys") && strings.Contains(s, "Enter"):
			signedIn = true
		}
		return nil, nil
	}
	g := Guest{Run: f.run, Sleep: func(time.Duration) {}}
	c := Connection{ID: "gem", Provider: ProviderAntigravity}
	info, err := g.ConnLoginStart(ctx, c)
	if err != nil || !info.Paste || info.UserCode != "" {
		t.Fatalf("start: %+v %v", info, err)
	}
	if !strings.Contains(f.joined(), "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1 /home/ca-gem/.local/bin/agy login --no-browser") {
		t.Fatalf("calls:\n%s", f.joined())
	}
	if _, err := g.ConnLoginCode(ctx, c, "bad code"); err == nil {
		t.Fatal("bad code accepted")
	}
	st, err := g.ConnLoginCode(ctx, c, "4/0AVGzR1A-example_code")
	if err != nil || !st.LoggedIn {
		t.Fatalf("finish: %+v %v", st, err)
	}
	if !strings.Contains(f.joined(), "send-keys -t ndl-login-gem -l 4/0AVGzR1A-example_code") {
		t.Fatalf("code not typed:\n%s", f.joined())
	}
}

func TestConnSetupAndApplyByProvider(t *testing.T) {
	ctx := context.Background()
	f := &fakeContainer{}
	g := Guest{Run: f.run, Sleep: func(time.Duration) {}}
	c, _ := NormalizeConnection(Connection{ID: "gem", Name: "Gem", UID: FirstConnUID + 3, Provider: ProviderAntigravity})
	if err := g.ConnSetup(ctx, c); err != nil {
		t.Fatal(err)
	}
	var setupArgs []string
	for _, call := range f.calls {
		if len(call) > 3 && call[0] == "sh" && strings.Contains(call[2], "u=ca-$id") {
			setupArgs = call[4:]
		}
	}
	if strings.Join(setupArgs, " ") != "gem 1104 antigravity" {
		t.Fatalf("setup args %v", setupArgs)
	}
	f.calls = nil
	if err := g.ConnApply(ctx, c, "http://10.0.0.1:8080", "tok"); err != nil {
		t.Fatal(err)
	}
	out := f.joined()
	for _, want := range []string{"/conn/gem/GEMINI.md", "/conn/gem/AGENTS.md", "NDL_PROVIDER=antigravity"} {
		if !strings.Contains(out, want) {
			t.Fatalf("apply lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "/conn/gem/CLAUDE.md") {
		t.Fatal("wrote CLAUDE.md for Antigravity")
	}
}

func TestCodexPair(t *testing.T) {
	g := Guest{Run: func(_ context.Context, args ...string) ([]byte, error) {
		if strings.Join(args[:4], " ") != "runuser -u ca-ggl --" || args[len(args)-1] != "/home/ca-ggl/.local/bin/codex" {
			t.Fatal("wrong connection account")
		}
		return []byte(`{"manualPairingCode":"ABCD-EFGH","pairingCode":"opaque+/="}`), nil
	}}
	info, err := g.ConnPair(context.Background(), "ggl")
	if err != nil || info.Code != "ABCD-EFGH" || info.Link != "https://chatgpt.com/codex/pair?pairing_code=opaque%2B%2F%3D" {
		t.Fatal(info, err)
	}
	for _, key := range []string{"pairingCode", "pairing_code", "code", "manualCode", "manualPairingCode"} {
		if got, err := parsePairInfo([]byte(`{"` + key + `":"AB12-CD34"}`)); err != nil || got.Code != "AB12-CD34" {
			t.Fatal(key, err)
		}
	}
	for _, body := range []string{"Error: remoteControl/pairing/start failed", `{}`, `{"pairingCode":42}`} {
		if _, err := parsePairInfo([]byte(body)); err == nil {
			t.Fatal("accepted invalid response")
		}
	}
}

func TestCodexPairIsolation(t *testing.T) {
	for _, msg := range []string{"NDL_PAIR_OFFLINE", "NDL_PAIR_AMBIGUOUS", "private output"} {
		g := Guest{Run: func(_ context.Context, args ...string) ([]byte, error) {
			return []byte(msg), errors.New("private error")
		}}
		if _, err := g.ConnPair(context.Background(), "ggl"); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
}

// The scripts that run in the container must be valid shell.
func TestGuestScriptsParse(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for name, script := range map[string]string{"setup": setupScript, "conn-setup": connSetupScript, "conn-remove": connRemoveScript} {
		if out, err := exec.Command(sh, "-n", "-c", script).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
	}
	for _, want := range []string{"codex remote-control --no-daemon", "agy remote-control start --name", "claude remote-control --name", "ExecStopPost=-/usr/local/lib/ndl-claude/stop"} {
		if !strings.Contains(setupScript, want) {
			t.Fatalf("setup script lacks %q", want)
		}
	}
	for _, want := range []string{"https://chatgpt.com/codex/install.sh", "https://antigravity.google/cli/install.sh", "https://claude.ai/install.sh", "loginctl enable-linger", "bubblewrap"} {
		if !strings.Contains(connSetupScript, want) {
			t.Fatalf("connection setup lacks %q", want)
		}
	}
}

// The scripts the setup writes into the container (run, logged-in, stop)
// are heredoc bodies, so sh -n of the setup does not check them.
func TestWrittenScriptsParse(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for _, name := range []string{"logged-in", "run", "stop"} {
		start := "cat > /usr/local/lib/ndl-claude/" + name + " <<'EOF'\n"
		i := strings.Index(setupScript, start)
		if i < 0 {
			t.Fatalf("setup does not write %s", name)
		}
		body := setupScript[i+len(start):]
		body = body[:strings.Index(body, "\nEOF\n")]
		if out, err := exec.Command(sh, "-n", "-c", body).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s\n%s", name, err, out, body)
		}
	}
}
