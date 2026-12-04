package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
)

// After a reboot nothing is running. Autostart brings back the servers that
// were running, leaves the ones stopped on purpose alone, and marks a server
// with autostart off as stopped instead of leaving it shown as running.
func TestGameAutostartAfterRestart(t *testing.T) {
	s, mem, _ := testServer(t)
	rt := gameserver.NewRuntime(t.TempDir())
	var mu sync.Mutex
	running := map[string]bool{"ndl-gs-gs-live": true}
	var started []string
	rt.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		joined := strings.Join(args, " ")
		switch {
		case len(args) > 0 && args[0] == "inspect":
			return []byte(map[bool]string{true: "true", false: "false"}[running[args[len(args)-1]]]), nil
		case len(args) > 0 && args[0] == "run" && strings.Contains(joined, "--name ndl-gs-"):
			for i, a := range args {
				if a == "--name" && i+1 < len(args) {
					started = append(started, args[i+1])
					running[args[i+1]] = true
				}
			}
			return []byte("cid"), nil
		}
		return []byte("ok"), nil
	}
	s.Game = rt
	ctx := context.Background()
	cluster, _ := mem.GetCluster(ctx)
	enableGameServers(t, mem, cluster.ID)
	add := func(id string, desired string, autostart bool) {
		t.Helper()
		if err := mem.CreateGameServer(ctx, appdb.GameServer{
			ID: id, ClusterID: cluster.ID, Name: id, TemplateID: "ndl-mindustry", Status: "running",
			DesiredPower: desired, Autostart: autostart, DataDir: t.TempDir(),
			EnvJSON: []byte(`{}`), PortsJSON: []byte(`[]`), Capabilities: []byte(`[]`), CreatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("gs-back", "running", true)    // was running, autostart on: starts
	add("gs-off", "stopped", true)     // stopped on purpose: stays stopped
	add("gs-manual", "running", false) // autostart off: marked stopped
	add("gs-live", "running", true)    // still running: left alone

	n, stopped := s.AutostartGameServers(ctx)
	if n != 1 || stopped != 1 {
		t.Fatalf("started %d, stopped %d; want 1 and 1", n, stopped)
	}
	if len(started) != 1 || started[0] != "ndl-gs-gs-back" {
		t.Fatalf("started containers %v, want only gs-back", started)
	}
	if row, _ := mem.GetGameServer(ctx, cluster.ID, "gs-back"); row.Status != gameserver.StatusRunning || row.DesiredPower != "running" {
		t.Fatalf("gs-back: %s/%s", row.Status, row.DesiredPower)
	}
	if row, _ := mem.GetGameServer(ctx, cluster.ID, "gs-manual"); row.Status != gameserver.StatusStopped || row.DesiredPower != "stopped" {
		t.Fatalf("gs-manual must show stopped, got %s/%s", row.Status, row.DesiredPower)
	}
	if row, _ := mem.GetGameServer(ctx, cluster.ID, "gs-off"); row.DesiredPower != "stopped" {
		t.Fatalf("gs-off changed: %s", row.DesiredPower)
	}

	// A second pass (a control restart with everything up) starts nothing.
	if n, stopped := s.AutostartGameServers(ctx); n != 0 || stopped != 0 {
		t.Fatalf("second pass started %d, stopped %d", n, stopped)
	}
}

// New servers have autostart on, and the setting can be turned off and on.
func TestGameAutostartSetting(t *testing.T) {
	s, mem, token := testServer(t)
	rt := gameserver.NewRuntime(t.TempDir())
	rt.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) { return []byte("ok"), nil }
	s.Game = rt
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	cluster, _ := mem.GetCluster(context.Background())
	enableGameServers(t, mem, cluster.ID)

	code, created := apiJSON(t, ts, cookie, "POST", "/api/v1/game-servers", `{"name":"Auto","template_id":"ndl-mindustry"}`)
	if code != http.StatusAccepted {
		t.Fatalf("create %d %v", code, created)
	}
	if created["autostart"] != true {
		t.Fatalf("new servers must have autostart on: %v", created["autostart"])
	}
	id := created["id"].(string)
	code, got := apiJSON(t, ts, cookie, "PATCH", "/api/v1/game-servers/"+id, `{"autostart":false}`)
	if code != http.StatusOK || got["autostart"] != false {
		t.Fatalf("turn off: %d %v", code, got["autostart"])
	}
	if row, _ := mem.GetGameServer(context.Background(), cluster.ID, id); row.Autostart {
		t.Fatal("autostart off was not saved")
	}
	// Renaming leaves the setting alone.
	if _, got := apiJSON(t, ts, cookie, "PATCH", "/api/v1/game-servers/"+id, `{"name":"Renamed"}`); got["autostart"] != false {
		t.Fatalf("rename changed autostart: %v", got["autostart"])
	}
	if _, got := apiJSON(t, ts, cookie, "PATCH", "/api/v1/game-servers/"+id, `{"autostart":true}`); got["autostart"] != true {
		t.Fatalf("turn on: %v", got["autostart"])
	}
}
