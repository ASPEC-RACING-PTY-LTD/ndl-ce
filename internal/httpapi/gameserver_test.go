package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/features"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/rbac"
	"github.com/no-dal/ndl-ce/internal/secutil"
)

func enableGameServers(t *testing.T, mem *appdb.Memory, clusterID string) {
	t.Helper()
	if err := mem.UpsertFeature(context.Background(), appdb.Feature{
		ClusterID: clusterID, ID: features.IDGameServers, Enabled: true,
		PackageStatus: appdb.FeatureInstalled, RuntimeStatus: appdb.FeatureNotStarted,
		Reason: features.GameServersReason, UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGameServersHiddenUntilEnabled(t *testing.T) {
	s, mem, token := testServer(t)
	s.Game = gameserver.NewRuntime(t.TempDir())
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/game-servers", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ := ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled=%d", res.StatusCode)
	}
	cluster, _ := mem.GetCluster(context.Background())
	enableGameServers(t, mem, cluster.ID)
	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/game-servers", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("enabled=%d", res.StatusCode)
	}
	_ = res.Body.Close()
}

func TestGameServerLifecycleWithFakeRuntime(t *testing.T) {
	s, mem, token := testServer(t)
	rt := gameserver.NewRuntime(t.TempDir())
	rt.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "run") && !strings.Contains(joined, "--rm") {
			return []byte("cid-test"), nil
		}
		if strings.Contains(joined, "inspect") {
			return []byte("true"), nil
		}
		return []byte("ok"), nil
	}
	s.Game = rt
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	cluster, _ := mem.GetCluster(context.Background())
	enableGameServers(t, mem, cluster.ID)

	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/game-servers", strings.NewReader(`{"name":"Paper Lab","template_id":"ndl-minecraft-paper","env":{"EULA":"true"}}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("create %d %s", res.StatusCode, raw)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal(string(raw))
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		row, _ := mem.GetGameServer(context.Background(), cluster.ID, id)
		if row != nil && (row.Status == gameserver.StatusReady || row.Status == gameserver.StatusFailed) {
			if row.Status != gameserver.StatusReady {
				t.Fatalf("install %s %s", row.Status, row.ErrorHuman)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("install did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}

	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/start", strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("start %d %s", res.StatusCode, raw)
	}

	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/files/content", strings.NewReader(`{"path":"server.properties","content":"motd=Hi\nmax-players=8\n"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("write %d", res.StatusCode)
	}

	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/files/content", strings.NewReader(`{"path":"../escape","content":"no"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("escape %d", res.StatusCode)
	}

	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/backups", strings.NewReader(`{"name":"snap"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("backup %d %s", res.StatusCode, raw)
	}
	// The backup runs in the background; the list reports it once done.
	s.waitGameJobs()
	listBackups := func() map[string]any {
		req, _ := http.NewRequest("GET", ts.URL+"/api/v1/game-servers/"+id+"/backups", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		res, _ := ts.Client().Do(req)
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	got := listBackups()
	items, _ := got["items"].([]any)
	job, _ := got["job"].(map[string]any)
	if len(items) != 1 || job["running"] != false || job["error"] != nil || job["op"] != "backup" {
		t.Fatalf("backup list after the job: %v", got)
	}
	bid, _ := items[0].(map[string]any)["id"].(string)
	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/backups/"+bid+"/restore", strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("restore %d %s", res.StatusCode, raw)
	}
	s.waitGameJobs()
	got = listBackups()
	job, _ = got["job"].(map[string]any)
	if job["op"] != "restore" || job["running"] != false || job["error"] != nil {
		t.Fatalf("restore job: %v", got)
	}
	// The restore took a safety backup first.
	if items, _ := got["items"].([]any); len(items) != 2 {
		t.Fatalf("want the backup plus a pre-restore rollback, got %v", got)
	}

	// The backup scope: bad paths are refused, a good one is kept.
	putScope := func(body string) (int, map[string]any) {
		req, _ := http.NewRequest("PUT", ts.URL+"/api/v1/game-servers/"+id+"/backup-scope", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		res, _ := ts.Client().Do(req)
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return res.StatusCode, out
	}
	if code, _ := putScope(`{"include":["../../etc"]}`); code != http.StatusBadRequest {
		t.Fatalf("escaping scope accepted: %d", code)
	}
	if code, out := putScope(`{"include":["server.properties"],"exclude":[],"newest":[]}`); code != http.StatusOK || len(out["include"].([]any)) != 1 {
		t.Fatalf("scope %d %v", code, out)
	}
	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/game-servers/"+id+"/backup-scope", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !strings.Contains(string(raw), "server.properties") {
		t.Fatalf("scope read back %s", raw)
	}

	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/stop", strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stop %d", res.StatusCode)
	}

	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/delete", strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("delete without confirm %d", res.StatusCode)
	}
	// Backup rows go with the server, so their archives must too.
	backupDir := filepath.Join(rt.Root, "game-backups", id)
	if err := os.MkdirAll(backupDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, "old.tar.gz"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/delete", strings.NewReader(`{}`))
	req.Header.Set(confirmHeader, "delete")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("delete %d", res.StatusCode)
	}
	if _, err := os.Stat(backupDir); !os.IsNotExist(err) {
		t.Fatalf("backup archives left behind: %v", err)
	}
}

func TestGameServerDisableDoesNotDelete(t *testing.T) {
	s, mem, token := testServer(t)
	rt := gameserver.NewRuntime(t.TempDir())
	rt.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) { return []byte("ok"), nil }
	s.Game = rt
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	cluster, _ := mem.GetCluster(context.Background())
	enableGameServers(t, mem, cluster.ID)
	_ = mem.CreateGameServer(context.Background(), appdb.GameServer{
		ID: "gs-keep", ClusterID: cluster.ID, Name: "Keep", TemplateID: "ndl-mindustry", Status: "ready",
		EnvJSON: []byte(`{}`), PortsJSON: []byte(`[]`), Capabilities: []byte(`[]`), CreatedAt: time.Now().UTC(),
	})
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/features/gameservers/disable", strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ := ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("disable without confirm %d", res.StatusCode)
	}
	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/features/gameservers/disable", strings.NewReader(`{}`))
	req.Header.Set(confirmHeader, features.DisableConfirm)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("disable %d", res.StatusCode)
	}
	row, _ := mem.GetGameServer(context.Background(), cluster.ID, "gs-keep")
	if row == nil {
		t.Fatal("disable deleted the server")
	}
}

func TestGameServerSecretsRedactedAndViewerDenied(t *testing.T) {
	s, mem, token := testServer(t)
	s.Game = gameserver.NewRuntime(t.TempDir())
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	cluster, _ := mem.GetCluster(context.Background())
	enableGameServers(t, mem, cluster.ID)
	_ = mem.CreateGameServer(context.Background(), appdb.GameServer{
		ID: "gs-secret", ClusterID: cluster.ID, Name: "Secret", TemplateID: "ndl-fivem", Status: "ready",
		OwnerUserID: "nobody", EnvJSON: []byte(`{"FIVEM_LICENSE":"super-secret-key","SERVER_NAME":"RP"}`),
		PortsJSON: []byte(`[]`), Capabilities: []byte(`["console"]`), CreatedAt: time.Now().UTC(),
	})
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/game-servers/gs-secret", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ := ts.Client().Do(req)
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", res.StatusCode, raw)
	}
	if strings.Contains(string(raw), "super-secret-key") {
		t.Fatalf("license leaked: %s", raw)
	}

	viewer := appdb.User{ID: uuid.NewString(), ClusterID: cluster.ID, Username: "view"}
	if err := mem.CreateUser(context.Background(), viewer); err != nil {
		t.Fatal(err)
	}
	if err := mem.BindRole(context.Background(), cluster.ID, viewer.ID, rbac.User); err != nil {
		t.Fatal(err)
	}
	plain := "ndl_viewer_gs"
	_ = mem.CreateToken(context.Background(), appdb.APIToken{
		ID: uuid.NewString(), ClusterID: cluster.ID, UserID: viewer.ID, Name: "v",
		TokenHash: secutil.HashSHA256(plain), Prefix: "ndl_view",
	})
	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/gs-secret/start", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+plain)
	res, _ = ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("viewer power %d", res.StatusCode)
	}
}

func TestGameFileWriteStaysInJail(t *testing.T) {
	dir := t.TempDir()
	s, mem, token := testServer(t)
	s.Game = gameserver.NewRuntime(dir)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	cluster, _ := mem.GetCluster(context.Background())
	enableGameServers(t, mem, cluster.ID)
	data := filepath.Join(dir, "gameservers", "gs-jail")
	_ = os.MkdirAll(data, 0o750)
	_ = mem.CreateGameServer(context.Background(), appdb.GameServer{
		ID: "gs-jail", ClusterID: cluster.ID, Name: "Jail", TemplateID: "ndl-mindustry", Status: "ready",
		DataDir: data, EnvJSON: []byte(`{}`), PortsJSON: []byte(`[]`), Capabilities: []byte(`["files"]`), CreatedAt: time.Now().UTC(),
	})
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/game-servers/gs-jail/files/content", strings.NewReader(`{"path":"ok.txt","content":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ := ts.Client().Do(req)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("write %d", res.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dir, "ok.txt")); err == nil {
		t.Fatal("wrote outside jail")
	}
}

func TestGameCatalogueSearchAndRequiredFields(t *testing.T) {
	s, mem, token := testServer(t)
	rt := gameserver.NewRuntime(t.TempDir())
	rt.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) { return []byte("ok"), nil }
	s.Game = rt
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	cluster, _ := mem.GetCluster(context.Background())
	enableGameServers(t, mem, cluster.ID)

	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/game-servers/catalogue?q=pz", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ := ts.Client().Do(req)
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(raw), "ndl-zomboid") {
		t.Fatalf("pz search %d %s", res.StatusCode, raw)
	}

	req, _ = http.NewRequest("GET", ts.URL+"/api/v1/game-servers/catalogue?group=minecraft", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !strings.Contains(string(raw), "ndl-minecraft-paper") || strings.Contains(string(raw), "ndl-valheim") {
		t.Fatalf("minecraft group %s", raw)
	}

	// A required field left empty is refused before anything is created.
	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers", strings.NewReader(`{"name":"No Name","template_id":"ndl-valheim","env":{"WORLD":""}}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("valheim empty world %d %s", res.StatusCode, raw)
	}

	// A required password marked generate is filled with a random secret
	// instead of shipping a default credential.
	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers", strings.NewReader(`{"name":"No Name","template_id":"ndl-valheim","env":{"SERVER_PASSWORD":""}}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusAccepted || !strings.Contains(string(raw), `"SERVER_PASSWORD":"[redacted]"`) {
		t.Fatalf("valheim generated password %d %s", res.StatusCode, raw)
	}

	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers", strings.NewReader(`{"name":"DST Lab","template_id":"ndl-dst","env":{"CLUSTER_TOKEN":""}}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("dst create without token should install %d %s", res.StatusCode, raw)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	id, _ := created["id"].(string)
	deadline := time.Now().Add(3 * time.Second)
	for {
		row, _ := mem.GetGameServer(context.Background(), cluster.ID, id)
		if row != nil && (row.Status == gameserver.StatusReady || row.Status == gameserver.StatusFailed) {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	req, _ = http.NewRequest("POST", ts.URL+"/api/v1/game-servers/"+id+"/start", strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	res, _ = ts.Client().Do(req)
	raw, _ = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadGateway || !strings.Contains(string(raw), "Klei") {
		t.Fatalf("dst start without token %d %s", res.StatusCode, raw)
	}
}

func TestGameServerStartsWithItsSavedStartupCommand(t *testing.T) {
	s, mem, token := testServer(t)
	rt := gameserver.NewRuntime(t.TempDir())
	var mu sync.Mutex
	var runs []string
	rt.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		mu.Lock()
		runs = append(runs, joined)
		mu.Unlock()
		if strings.Contains(joined, "run") && !strings.Contains(joined, "--rm") {
			return []byte("cid-test"), nil
		}
		if strings.Contains(joined, "inspect") {
			return []byte("true"), nil
		}
		return []byte("ok"), nil
	}
	s.Game = rt
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	cluster, _ := mem.GetCluster(context.Background())
	enableGameServers(t, mem, cluster.ID)
	call := func(method, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return res.StatusCode, out
	}
	code, created := call("POST", "/api/v1/game-servers", `{"name":"GMod","template_id":"ndl-gmod"}`)
	if code != http.StatusAccepted {
		t.Fatalf("create %d %v", code, created)
	}
	id, _ := created["id"].(string)
	deadline := time.Now().Add(3 * time.Second)
	for {
		row, _ := mem.GetGameServer(context.Background(), cluster.ID, id)
		if row != nil && row.Status == gameserver.StatusReady {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("install did not finish: %+v", row)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, out := call("PUT", "/api/v1/game-servers/"+id+"/startup", `{"startup":"./srcds_run_x64 -game garrysmod -port {{SERVER_PORT}}"}`); code != http.StatusOK {
		t.Fatalf("save startup %d %v", code, out)
	}
	// The 64-bit launcher is in place, so the start needs no download.
	if err := os.WriteFile(filepath.Join(rt.DataDir(id), "srcds_run_x64"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	runs = nil
	mu.Unlock()
	if code, out := call("POST", "/api/v1/game-servers/"+id+"/start", `{}`); code != http.StatusOK {
		t.Fatalf("start %d %v", code, out)
	}
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, r := range runs {
		if strings.Contains(r, "./srcds_run_x64 -game garrysmod -port 27015") {
			found = true
		}
		if strings.Contains(r, "./srcds_run ") {
			t.Fatalf("started with the template's command: %s", r)
		}
	}
	if !found {
		t.Fatalf("saved startup command not used; runs: %v", runs)
	}
}
