package claudeagent

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestGameProviders(t *testing.T) {
	for _, script := range []string{gameProviderScript, gameInstallScript, selectGameScript} {
		if err := exec.Command("sh", "-n", "-c", script).Run(); err != nil {
			t.Fatal(err)
		}
	}
	for _, provider := range Providers {
		t.Run(provider, func(t *testing.T) {
			current := ProviderClaude
			if provider == current {
				current = ProviderCodex
			}
			var calls []string
			ctx := context.Background()
			g := Guest{Sleep: func(time.Duration) {}, Run: func(_ context.Context, v ...string) ([]byte, error) {
				line := strings.Join(v, " ")
				calls = append(calls, line)
				switch {
				case len(v) == 3 && v[2] == gameProviderScript:
					return []byte(current), nil
				case len(v) > 3 && v[2] == selectGameScript:
					current = v[4]
				case strings.Contains(line, "capture-pane"):
					return []byte(codexDeviceOutput), nil
				case strings.Contains(line, "login status"):
					return []byte("Not logged in"), nil
				case strings.Contains(line, "login --status"):
					return nil, errors.New("signed out")
				case strings.Contains(line, "ndl-pair"):
					return []byte(`{"manualPairingCode":"MOCK-CODE"}`), nil
				}
				return nil, nil
			}}
			req := Request{Provider: current, NextProvider: provider, Grants: []Grant{{ID: "g", Name: "Creative", Slug: "creative", Log: true}}}
			if _, err := g.GameAction(ctx, "game-switch", req); err != nil {
				t.Fatal(err)
			}
			st, err := g.GameAction(ctx, "status", Request{})
			if err != nil || st.(Status).Provider != provider {
				t.Fatal(st, err)
			}
			if _, err = g.GameAction(ctx, "login-start", req); err == nil {
				t.Fatal("accepted stale provider")
			}
			if provider == ProviderCodex {
				req.Provider = provider
				login, err := g.GameAction(ctx, "login-start", req)
				if err != nil || login.(Status).LoginUserCode == "" {
					t.Fatal(login, err)
				}
				if _, err = g.GameAction(ctx, "game-pair", req); err != nil {
					t.Fatal(err)
				}
			}
			all := strings.Join(calls, "\n")
			if !strings.Contains(all, "/srv/"+ContextFiles(provider)[0]) || !strings.Contains(all, "ndl log creative") || strings.Contains(all, "/conn/") {
				t.Fatal("incorrect access context")
			}
		})
	}
}
func TestGameProviderRejectsUnsafeSwitch(t *testing.T) {
	f := &fakeGuest{loggedIn: true}
	g := Guest{Run: f.run}
	for _, p := range []string{"codex", "bogus", "claude", ""} {
		if _, err := g.GameAction(context.Background(), "game-switch", Request{Provider: "claude", NextProvider: p}); err == nil {
			t.Fatal(p)
		}
	}
	if strings.Contains(strings.Join(f.cmds, " "), "systemctl stop") {
		t.Fatal("stopped a live account")
	}
}
