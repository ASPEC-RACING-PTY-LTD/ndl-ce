package gameserver

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// healDocker answers docker the way the self-heal path needs: run starts a
// container, inspect says whether it runs, stop/kill/rm end it.
type healDocker struct {
	mu      sync.Mutex
	running map[string]bool
	runs    int
}

func (f *healDocker) run(_ context.Context, _ string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(args) == 0 {
		return nil, nil
	}
	name := args[len(args)-1]
	switch args[0] {
	case "version":
		return []byte("27.0\n"), nil
	case "run":
		for i, a := range args {
			if a == "--name" && i+1 < len(args) {
				f.running[args[i+1]] = true
			}
		}
		f.runs++
		return []byte("cid\n"), nil
	case "inspect":
		if f.running[name] {
			return []byte("true\n"), nil
		}
		return []byte("false\n"), nil
	case "stop", "kill", "rm":
		delete(f.running, name)
	}
	return nil, nil
}

func (f *healDocker) crash(id string) {
	f.mu.Lock()
	delete(f.running, containerName(id))
	f.mu.Unlock()
}

func TestSelfHealRestartsOnlyWhatShouldRun(t *testing.T) {
	ctx := context.Background()
	d := &healDocker{running: map[string]bool{}}
	rt := NewRuntime(t.TempDir())
	rt.Run = d.run
	h := &LocalHost{RT: rt}
	healed := "0c1d2e3f-0000-4000-8000-000000000001"
	plain := "0c1d2e3f-0000-4000-8000-000000000002"
	if _, err := h.Start(ctx, RunSpec{ID: healed, Image: "img", SelfHeal: true, CPUQuota: 0.5, Env: map[string]string{"A": "b"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Start(ctx, RunSpec{ID: plain, Image: "img"}); err != nil {
		t.Fatal(err)
	}
	if list := h.HealList(); len(list) != 1 || list[0].ID != healed || list[0].CPUQuota != 0.5 || list[0].Env["A"] != "b" {
		t.Fatalf("kept specs %+v", list)
	}
	// Both crash (or the node reboots): only the self-healing one returns.
	d.crash(healed)
	d.crash(plain)
	if n, errs := h.HealOnce(ctx); n != 1 || len(errs) != 0 {
		t.Fatalf("healed %d %v", n, errs)
	}
	if !h.Running(ctx, healed) || h.Running(ctx, plain) {
		t.Fatal("wrong servers running after heal")
	}
	// A running server is left alone.
	before := d.runs
	if n, _ := h.HealOnce(ctx); n != 0 || d.runs != before {
		t.Fatal("restarted a running server")
	}
	// Stopped on purpose: never started again.
	if err := h.Stop(ctx, healed); err != nil {
		t.Fatal(err)
	}
	if n, _ := h.HealOnce(ctx); n != 0 || h.Running(ctx, healed) {
		t.Fatal("restarted a server stopped on purpose")
	}
	// Started again without self-heal (autostart turned off): forgotten.
	if _, err := h.Start(ctx, RunSpec{ID: healed, Image: "img", SelfHeal: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Start(ctx, RunSpec{ID: healed, Image: "img"}); err != nil {
		t.Fatal(err)
	}
	if len(h.HealList()) != 0 {
		t.Fatal("spec kept after a start without self-heal")
	}
}

func TestSelfHealGivesUpOnACrashLoop(t *testing.T) {
	ctx := context.Background()
	d := &healDocker{running: map[string]bool{}}
	rt := NewRuntime(t.TempDir())
	rt.Run = d.run
	h := &LocalHost{RT: rt}
	id := "0c1d2e3f-0000-4000-8000-000000000003"
	if _, err := h.Start(ctx, RunSpec{ID: id, Image: "img", SelfHeal: true}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < HealMaxRestarts; i++ {
		d.crash(id)
		if n, errs := h.HealOnce(ctx); n != 1 {
			t.Fatalf("restart %d: %d %v", i, n, errs)
		}
	}
	d.crash(id)
	n, errs := h.HealOnce(ctx)
	if n != 0 || len(errs) != 1 || !strings.Contains(errs[0].Error(), "restarted too often") {
		t.Fatalf("crash loop: %d %v", n, errs)
	}
	// Deleting the server forgets it too.
	if err := h.RemoveData(ctx, id); err != nil {
		t.Fatal(err)
	}
	if len(h.HealList()) != 0 {
		t.Fatal("deleted server still kept")
	}
}
