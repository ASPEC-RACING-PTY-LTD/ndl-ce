package gameserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func ownerOf(t *testing.T, p string) int {
	t.Helper()
	var st syscall.Stat_t
	if err := syscall.Lstat(p, &st); err != nil {
		t.Fatal(err)
	}
	return int(st.Uid)
}

// Giving a hosted server its folder never follows a symlink the customer
// planted: the link changes owner, what it points at does not.
func TestClaimTreeNeverFollowsSymlinks(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to change owners")
	}
	base := t.TempDir()
	root := filepath.Join(base, "server")
	outside := filepath.Join(base, "host-secret")
	if err := os.MkdirAll(filepath.Join(root, "sub", "deep"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(root, "a.txt"), filepath.Join(root, "sub", "deep", "b.txt"), outside} {
		if err := os.WriteFile(p, []byte("x"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	outsideDir := filepath.Join(base, "host-dir")
	_ = os.MkdirAll(outsideDir, 0o750)
	_ = os.WriteFile(filepath.Join(outsideDir, "c.txt"), []byte("x"), 0o640)
	if err := os.Symlink(outside, filepath.Join(root, "link-file")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "link-dir")); err != nil {
		t.Fatal(err)
	}
	if err := ClaimTree(root, HostedUID, HostedGID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{root, filepath.Join(root, "a.txt"), filepath.Join(root, "sub"), filepath.Join(root, "sub", "deep", "b.txt"),
		filepath.Join(root, "link-file"), filepath.Join(root, "link-dir")} {
		if got := ownerOf(t, p); got != HostedUID {
			t.Fatalf("%s owned by %d", p, got)
		}
	}
	for _, p := range []string{outside, outsideDir, filepath.Join(outsideDir, "c.txt")} {
		if got := ownerOf(t, p); got != 0 {
			t.Fatalf("followed a symlink: %s now owned by %d", p, got)
		}
	}
	// The folder itself may not be a symlink either.
	if err := ClaimTree(filepath.Join(root, "link-dir"), HostedUID, HostedGID); err == nil {
		t.Fatal("claimed through a symlinked root")
	}
}

func TestHardenedStartArgs(t *testing.T) {
	ctx := context.Background()
	var calls [][]string
	netMade := false
	rt := NewRuntime(t.TempDir())
	rt.Run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, args)
		if len(args) > 2 && args[0] == "network" && args[1] == "inspect" && !netMade {
			return nil, os.ErrNotExist
		}
		if len(args) > 1 && args[0] == "network" && args[1] == "create" {
			netMade = true
		}
		return []byte("ok\n"), nil
	}
	h := &LocalHost{RT: rt}
	id := "0e1f2a3b-0000-4000-8000-000000000001"
	if _, err := h.Start(ctx, RunSpec{ID: id, Image: "img", CPUQuota: 1, Hardened: true, NetworkMode: "host"}); err != nil {
		t.Fatal(err)
	}
	var run, create string
	for _, c := range calls {
		switch {
		case len(c) > 0 && c[0] == "run":
			run = strings.Join(c, " ")
		case len(c) > 1 && c[0] == "network" && c[1] == "create":
			create = strings.Join(c, " ")
		}
	}
	for _, want := range []string{"--network ndl-hosted", "--user 10001:10001", "--cap-drop ALL", "--pids-limit 4096", "no-new-privileges"} {
		if !strings.Contains(run, want) {
			t.Fatalf("hardened run lacks %q: %s", want, run)
		}
	}
	if strings.Contains(run, "--network host") || strings.Contains(run, "/usr/local/bin/ch") {
		t.Fatalf("hardened run kept the host network or a host binary: %s", run)
	}
	if !strings.Contains(create, "com.docker.network.bridge.enable_icc=false") || !strings.Contains(create, "com.docker.network.bridge.name="+HostedBridge) {
		t.Fatalf("network create: %s", create)
	}
	if !h.isHardened(id) {
		t.Fatal("not marked hardened")
	}
	// The same server started without Hardened (it never is, for an admin's
	// own server) loses the mark and the flags.
	calls = nil
	if _, err := h.Start(ctx, RunSpec{ID: id, Image: "img"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls {
		if len(c) > 0 && c[0] == "run" && strings.Contains(strings.Join(c, " "), "--user") {
			t.Fatal("plain server started as the hosted user")
		}
	}
	if h.isHardened(id) {
		t.Fatal("mark kept")
	}
}

// The firewall chains are built once and left alone when they are right,
// so the timer never opens a gap; a changed chain is repaired in place.
func TestHostedFirewall(t *testing.T) {
	ctx := context.Background()
	chains := map[string][]string{} // chain -> rules
	jumps := map[string]bool{}
	var mutations int
	fw := HostedFirewall{Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		op, chain := args[0], args[1]
		rest := strings.Join(args[2:], " ")
		switch op {
		case "-N":
			if _, ok := chains[chain]; ok {
				return nil, os.ErrExist
			}
			chains[chain] = []string{}
			mutations++
		case "-S":
			rules, ok := chains[chain]
			if !ok {
				return nil, os.ErrNotExist
			}
			out := "-N " + chain + "\n"
			for _, r := range rules {
				out += "-A " + chain + " " + r + "\n"
			}
			return []byte(out), nil
		case "-A":
			chains[chain] = append(chains[chain], rest)
			mutations++
		case "-I":
			if chain == "INPUT" || chain == "DOCKER-USER" {
				jumps[chain+" "+strings.Join(args[3:], " ")] = true
			} else {
				chains[chain] = append([]string{strings.Join(args[3:], " ")}, chains[chain]...)
			}
			mutations++
		case "-D":
			// Deleting by number past the kept rules drops the last one.
			r := chains[chain]
			chains[chain] = r[:len(r)-1]
			mutations++
		case "-C":
			if !jumps[chain+" "+rest] {
				return nil, os.ErrNotExist
			}
		}
		return nil, nil
	}}
	if err := fw.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	in, fwd := HostedRules()
	if len(chains[hostedInChain]) != len(in) || len(chains[hostedFwdChain]) != len(fwd) {
		t.Fatalf("chains %v", chains)
	}
	if !jumps["INPUT -i "+HostedBridge+" -j "+hostedInChain] || !jumps["DOCKER-USER -i "+HostedBridge+" -j "+hostedFwdChain] {
		t.Fatalf("jumps %v", jumps)
	}
	if chains[hostedInChain][len(in)-1] != "-j DROP" || !strings.Contains(strings.Join(chains[hostedFwdChain], "\n"), "-d 169.254.0.0/16 -j DROP") {
		t.Fatalf("rules %v", chains)
	}
	before := mutations
	if err := fw.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	if mutations != before {
		t.Fatalf("re-assert changed a correct firewall (%d changes)", mutations-before)
	}
	// Someone adds an ACCEPT to the end: it is removed, and the chain is
	// never without its DROP meanwhile.
	chains[hostedInChain] = append(chains[hostedInChain], "-j ACCEPT")
	if err := fw.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Join(chains[hostedInChain], "|") != strings.Join(ruleStrings(in), "|") {
		t.Fatalf("repaired chain %v", chains[hostedInChain])
	}
}

func ruleStrings(rules [][]string) []string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = strings.Join(r, " ")
	}
	return out
}
