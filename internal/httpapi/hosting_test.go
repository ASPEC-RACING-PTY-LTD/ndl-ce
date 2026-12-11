package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/features"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
	"github.com/no-dal/ndl-ce/internal/inventory"
	"github.com/no-dal/ndl-ce/internal/storage"
)

// fakeHostedHost is the real local game host with the parts that need root
// (loop-mounted disks, docker update/stats) recorded in memory instead.
type fakeHostedHost struct {
	*gameserver.LocalHost
	mu      sync.Mutex
	disks   map[string]int64
	limits  map[string][2]int64
	used    map[string]int64 // measured memory bytes per server
	fsTotal int64
	fsUsed  int64
	failSet bool
}

func (f *fakeHostedHost) SetDiskLimit(_ context.Context, id string, bytes int64, live bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSet {
		return fmt.Errorf("disk image could not be created")
	}
	if cur, ok := f.disks[id]; ok && bytes < cur && live {
		return fmt.Errorf("a disk can only shrink while the server is stopped")
	}
	f.disks[id] = bytes
	return nil
}

func (f *fakeHostedHost) DiskUsage(_ context.Context, id string) (storage.SizedDirUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return storage.SizedDirUsage{Limited: true, Mounted: true, LimitBytes: f.disks[id], UsedBytes: 1 << 20, FreeBytes: f.disks[id] - 1<<20}, nil
}

func (f *fakeHostedHost) UpdateLimits(_ context.Context, id string, cpus int, mem int64, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limits[id] = [2]int64{int64(cpus), mem}
	return nil
}

func (f *fakeHostedHost) Usage(_ context.Context, id string) (gameserver.ServerUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return gameserver.ServerUsage{Running: true, CPUPercent: 12.5, MemoryBytes: f.used[id]}, nil
}

func (f *fakeHostedHost) DataFS(context.Context) (gameserver.FSTotals, error) {
	return gameserver.FSTotals{TotalBytes: f.fsTotal, UsedBytes: f.fsUsed}, nil
}

func (f *fakeHostedHost) RemoveData(ctx context.Context, id string) error {
	f.mu.Lock()
	delete(f.disks, id)
	f.mu.Unlock()
	return f.LocalHost.RemoveData(ctx, id)
}

type hostingEnv struct {
	t       *testing.T
	s       *Server
	mem     *appdb.Memory
	ts      *httptest.Server
	admin   gameAPI
	cluster string
	node    appdb.Node
	host    *fakeHostedHost
	running sync.Map // container name -> true
}

func setupHosting(t *testing.T) *hostingEnv {
	t.Helper()
	s, mem, token := testServer(t)
	e := &hostingEnv{t: t, s: s, mem: mem}
	rt := gameserver.NewRuntime(t.TempDir())
	rt.Run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if len(args) == 0 {
			return []byte("ok"), nil
		}
		switch args[0] {
		case "run":
			for i, a := range args {
				if a == "--name" && i+1 < len(args) {
					e.running.Store(args[i+1], true)
				}
			}
			return []byte("cid\n"), nil
		case "inspect":
			name := args[len(args)-1]
			if _, ok := e.running.Load(name); ok {
				return []byte("true\n"), nil
			}
			return nil, fmt.Errorf("no such container")
		case "rm", "kill", "stop":
			e.running.Delete(args[len(args)-1])
		}
		return []byte("ok"), nil
	}
	s.Game = rt
	e.host = &fakeHostedHost{LocalHost: &gameserver.LocalHost{RT: rt}, disks: map[string]int64{}, limits: map[string][2]int64{},
		used: map[string]int64{}, fsTotal: 2000 * gib, fsUsed: 100 * gib}
	s.GameHost = e.host
	s.HostingHTTP = http.DefaultClient
	e.ts = httptest.NewServer(s.Handler())
	t.Cleanup(e.ts.Close)
	cookie := claimAdmin(t, e.ts, token)
	e.admin = gameAPI{t: t, ts: e.ts, cookie: cookie}
	cluster, _ := mem.GetCluster(context.Background())
	e.cluster = cluster.ID
	enableGameServers(t, mem, cluster.ID)
	if err := mem.UpsertFeature(context.Background(), appdb.Feature{ClusterID: cluster.ID, ID: features.IDHosting, Enabled: true,
		PackageStatus: appdb.FeatureInstalled, RuntimeStatus: appdb.FeatureNotStarted, Reason: features.HostingReason, UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	node, _ := mem.GetNode(context.Background(), cluster.ID)
	if node == nil {
		node = &appdb.Node{ID: "11111111-0000-4000-8000-000000000001", ClusterID: cluster.ID, Name: "local"}
	}
	node.HostPlatform = json.RawMessage(`{"architecture":"amd64"}`)
	if err := mem.UpsertNode(context.Background(), *node); err != nil {
		t.Fatal(err)
	}
	e.node = *node
	inv := inventory.Inventory{}
	inv.Memory.TotalBytes = 128 << 30
	inv.CPU.Threads = 32
	body, _ := json.Marshal(inv)
	if err := mem.UpsertInventory(context.Background(), appdb.HardwareInventory{NodeID: node.ID, ClusterID: cluster.ID, Payload: body, ObservedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *hostingEnv) adm(method, path, body string) (int, map[string]any) {
	return e.admin.do(method, "/hosting"+path, body)
}

func (e *hostingEnv) mustAdm(method, path, body string, want int) map[string]any {
	e.t.Helper()
	code, out := e.adm(method, path, body)
	if code != want {
		e.t.Fatalf("%s %s = %d, want %d: %s", method, path, code, want, out["_raw"])
	}
	return out
}

// pool makes a pool on the control node with the given memory.
func (e *hostingEnv) pool(name string, memMB int64, extra string) string {
	body := fmt.Sprintf(`{"name":%q,"nodes":[{"node_id":%q,"vcpu":16,"memory_mb":%d,"storage_gb":500}],"template_ids":["ndl-valheim"],
		"udp_ports":{"from":30000,"to":30999},"tcp_ports":{"from":30000,"to":30999}%s}`, name, e.node.ID, memMB, extra)
	return e.mustAdm("POST", "/pools", body, http.StatusCreated)["id"].(string)
}

func (e *hostingEnv) integration(name string, extra string, pools ...string) string {
	pj, _ := json.Marshal(pools)
	body := fmt.Sprintf(`{"name":%q,"pool_ids":%s%s}`, name, pj, extra)
	return e.mustAdm("POST", "/integrations", body, http.StatusCreated)["id"].(string)
}

func (e *hostingEnv) key(integ string, scopes string) string {
	body := `{"name":"k"}`
	if scopes != "" {
		body = `{"name":"k","scopes":` + scopes + `}`
	}
	out := e.mustAdm("POST", "/integrations/"+integ+"/credentials", body, http.StatusCreated)
	return out["key"].(string)
}

func (e *hostingEnv) api(key, method, path, body string, hdr ...string) (int, map[string]any) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.ts.URL+"/api/hosting/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := e.ts.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	out["_raw"] = string(raw)
	if ra := res.Header.Get("Retry-After"); ra != "" {
		out["_retry_after"] = ra
	}
	return res.StatusCode, out
}

func errCode(out map[string]any) string {
	if m, ok := out["error"].(map[string]any); ok {
		s, _ := m["code"].(string)
		return s
	}
	return ""
}

func createBody(ext, pool string, memMB int) string {
	return fmt.Sprintf(`{"external_service_id":%q,"pool_id":%q,"template_id":"ndl-valheim","resources":{"vcpu":1,"memory_mb":%d,"storage_gb":10},"configuration":{}}`, ext, pool, memMB)
}

func taskID(out map[string]any) string {
	t, _ := out["task"].(map[string]any)
	id, _ := t["id"].(string)
	return id
}

// Exactly eight 8 GB servers fit in a 64 GB pool, even when twelve
// requests race for them.
func TestHostingConcurrentCreatesNeverOvercommit(t *testing.T) {
	e := setupHosting(t)
	pool := e.pool("Game pool", 64*1024, "")
	integ := e.integration("Panel", "", pool)
	key := e.key(integ, "")
	var wg sync.WaitGroup
	codes := make([]int, 12)
	outs := make([]map[string]any, 12)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], outs[i] = e.api(key, "POST", "/servers", createBody(fmt.Sprintf("svc-%d", i), pool, 8192))
		}(i)
	}
	wg.Wait()
	ok, full := 0, 0
	for i, c := range codes {
		switch {
		case c == http.StatusAccepted:
			ok++
		case c == http.StatusConflict && errCode(outs[i]) == hosting.CodeCapacity:
			full++
		default:
			t.Fatalf("unexpected %d %s", c, outs[i]["_raw"])
		}
	}
	if ok != 8 || full != 4 {
		t.Fatalf("accepted %d, refused %d; want 8 and 4", ok, full)
	}
	out := e.mustAdm("GET", "/pools/"+pool, "", 200)
	usage := out["usage"].(map[string]any)
	if rem := usage["remaining"].(map[string]any); rem["memory_mb"].(float64) != 0 {
		t.Fatalf("remaining %v", rem)
	}
	if com := usage["committed"].(map[string]any); com["memory_mb"].(float64) != 64*1024 {
		t.Fatalf("committed %v", com)
	}
}

func TestHostingPoolCannotExceedHost(t *testing.T) {
	e := setupHosting(t)
	// The node has 128 GB; a 200 GB pool is refused, as is a second pool
	// that would double-count the first's memory.
	code, out := e.adm("POST", "/pools", fmt.Sprintf(`{"name":"huge","nodes":[{"node_id":%q,"vcpu":8,"memory_mb":204800,"storage_gb":10}]}`, e.node.ID))
	if code != http.StatusConflict || errCode(out) != hosting.CodeCapacity {
		t.Fatalf("oversized pool: %d %s", code, out["_raw"])
	}
	e.pool("a", 100*1024, "")
	code, out = e.adm("POST", "/pools", fmt.Sprintf(`{"name":"b","nodes":[{"node_id":%q,"vcpu":8,"memory_mb":40000,"storage_gb":10}]}`, e.node.ID))
	if code != http.StatusConflict {
		t.Fatalf("double counted: %d %s", code, out["_raw"])
	}
	// Unmanaged game servers count against the node too.
	if err := e.mem.CreateGameServer(context.Background(), appdb.GameServer{ID: "11111111-2222-3333-4444-555555555555", ClusterID: e.cluster, Name: "own",
		TemplateID: "ndl-valheim", Status: gameserver.StatusStopped, MemoryBytes: 20 << 30, CPUs: 2}); err != nil {
		t.Fatal(err)
	}
	code, out = e.adm("POST", "/pools", fmt.Sprintf(`{"name":"c","nodes":[{"node_id":%q,"vcpu":8,"memory_mb":20000,"storage_gb":10}]}`, e.node.ID))
	if code != http.StatusConflict {
		t.Fatalf("pool ignored an existing game server's memory: %d %s", code, out["_raw"])
	}
}

func TestHostingIsolationBetweenIntegrations(t *testing.T) {
	e := setupHosting(t)
	poolA := e.pool("A", 16*1024, "")
	poolB := e.pool("B", 16*1024, "")
	a := e.integration("Alpha", "", poolA)
	b := e.integration("Beta", "", poolB)
	ka, kb := e.key(a, ""), e.key(b, "")
	if code, out := e.api(ka, "POST", "/servers", createBody("shared-id", poolA, 2048)); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, out["_raw"])
	}
	// B cannot see, read or act on A's server, even with the same external id.
	for _, p := range []string{"/servers/shared-id", "/servers/shared-id/status", "/servers/shared-id/configuration", "/servers/shared-id/backups"} {
		if code, out := e.api(kb, "GET", p, ""); code != http.StatusNotFound {
			t.Fatalf("B read %s: %d %s", p, code, out["_raw"])
		}
	}
	if code, _ := e.api(kb, "POST", "/servers/shared-id/stop", ""); code != http.StatusNotFound {
		t.Fatalf("B stopped A's server: %d", code)
	}
	if code, _ := e.api(kb, "DELETE", "/servers/shared-id", ""); code != http.StatusNotFound {
		t.Fatalf("B destroyed A's server: %d", code)
	}
	_, list := e.api(kb, "GET", "/servers", "")
	if items, _ := list["items"].([]any); len(items) != 0 {
		t.Fatalf("B lists A's servers: %s", list["_raw"])
	}
	// B cannot use A's pool, and the same external id is free for B.
	if code, out := e.api(kb, "POST", "/servers", createBody("x", poolA, 2048)); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Fatalf("B used A's pool: %d %s", code, out["_raw"])
	}
	if code, out := e.api(kb, "POST", "/servers", createBody("shared-id", poolB, 2048)); code != http.StatusAccepted {
		t.Fatalf("B's own create: %d %s", code, out["_raw"])
	}
	_, pools := e.api(kb, "GET", "/pools", "")
	if strings.Contains(pools["_raw"].(string), poolA) {
		t.Fatalf("B sees A's pool %s", pools["_raw"])
	}
	// Tasks are scoped too.
	_, created := e.api(ka, "GET", "/servers/shared-id/tasks", "")
	items, _ := created["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("no tasks: %s", created["_raw"])
	}
	tid := items[0].(map[string]any)["id"].(string)
	if code, _ := e.api(kb, "GET", "/tasks/"+tid, ""); code != http.StatusNotFound {
		t.Fatalf("B read A's task: %d", code)
	}
}

func TestHostingAuthentication(t *testing.T) {
	e := setupHosting(t)
	pool := e.pool("P", 16*1024, "")
	integ := e.integration("Panel", `,"allowed_ips":["127.0.0.1"],"rate_limit_per_minute":5`, pool)
	readOnly := e.key(integ, `["servers.read","catalog.read"]`)
	if code, out := e.api("", "GET", "/ping", ""); code != 401 || errCode(out) != hosting.CodeUnauthorized {
		t.Fatalf("no key: %d %s", code, out["_raw"])
	}
	if code, _ := e.api("ndlh_nope_nope", "GET", "/ping", ""); code != 401 {
		t.Fatalf("bad key: %d", code)
	}
	// A user session is never an integration key.
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/hosting/v1/ping", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: e.admin.cookie})
	if res, _ := e.ts.Client().Do(req); res.StatusCode != 401 {
		t.Fatalf("session cookie accepted: %d", res.StatusCode)
	}
	if code, out := e.api(readOnly, "GET", "/ping", ""); code != 200 {
		t.Fatalf("ping %d %s", code, out["_raw"])
	}
	if code, out := e.api(readOnly, "POST", "/servers", createBody("s", pool, 1024)); code != 403 || errCode(out) != hosting.CodePermission {
		t.Fatalf("scope: %d %s", code, out["_raw"])
	}
	// Rate limit: 5 a minute, 2 used.
	var last map[string]any
	code := 0
	for i := 0; i < 5; i++ {
		code, last = e.api(readOnly, "GET", "/ping", "")
	}
	if code != 429 || errCode(last) != hosting.CodeRateLimited || last["_retry_after"] == nil {
		t.Fatalf("rate limit: %d %s", code, last["_raw"])
	}
	// IP allow-list.
	other := e.integration("Elsewhere", `,"allowed_ips":["203.0.113.9"]`, pool)
	ko := e.key(other, "")
	if code, out := e.api(ko, "GET", "/ping", ""); code != 403 {
		t.Fatalf("ip allow-list: %d %s", code, out["_raw"])
	}
	// Disabled integration and revoked or expired keys.
	open := e.integration("Open", "", pool)
	k := e.key(open, "")
	e.mustAdm("POST", "/integrations/"+open+"/status", `{"status":"disabled"}`, 200)
	if code, out := e.api(k, "GET", "/ping", ""); code != 403 || errCode(out) != hosting.CodeDisabled {
		t.Fatalf("disabled: %d %s", code, out["_raw"])
	}
	e.mustAdm("POST", "/integrations/"+open+"/status", `{"status":"active"}`, 200)
	creds := e.mustAdm("GET", "/integrations/"+open+"/credentials", "", 200)["items"].([]any)
	cid := creds[0].(map[string]any)["id"].(string)
	if strings.Contains(fmt.Sprint(creds), strings.Split(k, "_")[2]) {
		t.Fatal("credential list leaks the secret")
	}
	e.mustAdm("POST", "/credentials/"+cid+"/revoke", "", 200)
	if code, _ := e.api(k, "GET", "/ping", ""); code != 401 {
		t.Fatalf("revoked key works: %d", code)
	}
	// Rotation with no grace switches keys immediately.
	k2 := e.key(open, "")
	creds = e.mustAdm("GET", "/integrations/"+open+"/credentials", "", 200)["items"].([]any)
	var cid2 string
	for _, c := range creds {
		if c.(map[string]any)["state"] == "active" {
			cid2 = c.(map[string]any)["id"].(string)
		}
	}
	rot := e.mustAdm("POST", "/credentials/"+cid2+"/rotate", `{"grace_minutes":0}`, http.StatusCreated)
	if code, _ := e.api(k2, "GET", "/ping", ""); code != 401 {
		t.Fatal("rotated-out key still works")
	}
	if code, _ := e.api(rot["key"].(string), "GET", "/ping", ""); code != 200 {
		t.Fatal("new key rejected")
	}
	// Turning the feature off blocks the API but changes nothing else.
	_ = e.mem.UpsertFeature(context.Background(), appdb.Feature{ClusterID: e.cluster, ID: features.IDHosting, Enabled: false, UpdatedAt: time.Now()})
	if code, out := e.api(rot["key"].(string), "GET", "/ping", ""); code != 403 || errCode(out) != hosting.CodeDisabled {
		t.Fatalf("feature off: %d %s", code, out["_raw"])
	}
}

func TestHostingLifecycleAndRelease(t *testing.T) {
	e := setupHosting(t)
	pool := e.pool("P", 16*1024, `,"backups_per_server":1`)
	integ := e.integration("Panel", "", pool)
	key := e.key(integ, "")
	ctx := context.Background()
	code, out := e.api(key, "POST", "/servers", createBody("svc-1", pool, 8192), "Idempotency-Key", "abc")
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, out["_raw"])
	}
	tid := taskID(out)
	// Same request again: same server, nothing new reserved.
	code, again := e.api(key, "POST", "/servers", createBody("svc-1", pool, 8192), "Idempotency-Key", "abc")
	if code != http.StatusOK || again["replayed"] != true {
		t.Fatalf("replay %d %s", code, again["_raw"])
	}
	if code, diff := e.api(key, "POST", "/servers", createBody("svc-1", pool, 4096)); code != http.StatusConflict {
		t.Fatalf("different settings, same id: %d %s", code, diff["_raw"])
	}
	if err := e.s.RunHostingTaskNow(ctx, tid); err != nil {
		t.Fatal(err)
	}
	_, task := e.api(key, "GET", "/tasks/"+tid, "")
	if task["status"] != appdb.HostingTaskSucceeded {
		t.Fatalf("create task %s", task["_raw"])
	}
	_, srv := e.api(key, "GET", "/servers/svc-1", "")
	if srv["status"] != appdb.HostingServerRunning {
		t.Fatalf("server %s", srv["_raw"])
	}
	conn, _ := srv["connection"].(map[string]any)
	ports, _ := conn["ports"].([]any)
	if len(ports) == 0 {
		t.Fatalf("no ports %s", srv["_raw"])
	}
	for _, p := range ports {
		hp := int(p.(map[string]any)["port"].(float64))
		if hp < 30000 || hp > 30999 {
			t.Fatalf("port %d outside the pool's range", hp)
		}
	}
	rows, _ := e.mem.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: e.cluster})
	gid := rows[0].GameServerID
	if e.host.disks[gid] != 10*gib {
		t.Fatalf("disk limit %d", e.host.disks[gid])
	}
	game, _ := e.mem.GetGameServer(ctx, e.cluster, gid)
	if game.MemoryBytes != 8192<<20 || game.CPUs != 1 {
		t.Fatalf("game limits %d %d", game.MemoryBytes, game.CPUs)
	}
	// The regular game server API may not change what the integration sold.
	if code, _ := e.admin.do("PUT", "/game-servers/"+gid+"/resources", `{"memory_mb":32768}`); code != http.StatusConflict {
		t.Fatalf("regular resize of a managed server: %d", code)
	}
	if code, _ := e.admin.do("POST", "/game-servers/"+gid+"/delete", ""); code != http.StatusConflict {
		t.Fatalf("regular delete of a managed server: %d", code)
	}

	// Live resize within the pool; shrinking memory below measured use is refused.
	e.host.used[gid] = 6000 << 20
	code, rz := e.api(key, "POST", "/servers/svc-1/resize", `{"vcpu":2,"memory_mb":12288,"storage_gb":20}`)
	if code != http.StatusAccepted {
		t.Fatalf("resize %d %s", code, rz["_raw"])
	}
	if err := e.s.RunHostingTaskNow(ctx, taskID(rz)); err != nil {
		t.Fatal(err)
	}
	if e.host.limits[gid] != [2]int64{2, 12288 << 20} || e.host.disks[gid] != 20*gib {
		t.Fatalf("live limits %v disk %d", e.host.limits[gid], e.host.disks[gid])
	}
	if code, big := e.api(key, "POST", "/servers/svc-1/resize", `{"vcpu":2,"memory_mb":20000,"storage_gb":20}`); code != http.StatusConflict || errCode(big) != hosting.CodeCapacity {
		t.Fatalf("resize past the pool: %d %s", code, big["_raw"])
	}
	code, small := e.api(key, "POST", "/servers/svc-1/resize", `{"vcpu":2,"memory_mb":4096,"storage_gb":20}`)
	if code == http.StatusAccepted {
		_ = e.s.RunHostingTaskNow(ctx, taskID(small))
		_, st := e.api(key, "GET", "/tasks/"+taskID(small), "")
		if st["status"] != appdb.HostingTaskFailed {
			t.Fatalf("shrink below use succeeded: %s", st["_raw"])
		}
	}
	// Suspended servers only resume; everything else is refused at once.
	code, sus := e.api(key, "POST", "/servers/svc-1/suspend", "")
	if code != http.StatusAccepted {
		t.Fatalf("suspend %d %s", code, sus["_raw"])
	}
	_ = e.s.RunHostingTaskNow(ctx, taskID(sus))
	for _, a := range []string{"start", "restart", "reinstall", "suspend"} {
		if code, out := e.api(key, "POST", "/servers/svc-1/"+a, ""); code != http.StatusConflict {
			t.Fatalf("%s while suspended: %d %s", a, code, out["_raw"])
		}
	}
	code, res := e.api(key, "POST", "/servers/svc-1/resume", "")
	if code != http.StatusAccepted {
		t.Fatalf("resume %d %s", code, res["_raw"])
	}
	_ = e.s.RunHostingTaskNow(ctx, taskID(res))
	if code, _ := e.api(key, "POST", "/servers/svc-1/resume", ""); code != http.StatusConflict {
		t.Fatalf("resume while not suspended: %d", code)
	}
	// Migration is honestly unsupported.
	if code, mg := e.api(key, "POST", "/servers/svc-1/migrate", `{}`); code != http.StatusNotImplemented || errCode(mg) != hosting.CodeUnsupported {
		t.Fatalf("migrate %d %s", code, mg["_raw"])
	}
	// Backups honour the allowance.
	code, b1 := e.api(key, "POST", "/servers/svc-1/backups", `{}`)
	if code != http.StatusAccepted {
		t.Fatalf("backup %d %s", code, b1["_raw"])
	}
	_ = e.s.RunHostingTaskNow(ctx, taskID(b1))
	code, b2 := e.api(key, "POST", "/servers/svc-1/backups", `{}`)
	if code == http.StatusAccepted {
		_ = e.s.RunHostingTaskNow(ctx, taskID(b2))
		_, st := e.api(key, "GET", "/tasks/"+taskID(b2), "")
		if st["status"] != appdb.HostingTaskFailed || st["error_code"] != hosting.CodeLimitExceeded {
			t.Fatalf("second backup over an allowance of 1: %s", st["_raw"])
		}
	} else if errCode(b2) != hosting.CodeLimitExceeded {
		t.Fatalf("second backup: %d %s", code, b2["_raw"])
	}

	// Destroy takes the backup folder with it, backup settings included.
	backupDir := filepath.Join(e.host.RT.Root, "game-backups", gid)
	if err := os.MkdirAll(backupDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, "scope.json"), []byte(`{}`), 0o640); err != nil {
		t.Fatal(err)
	}

	// Destroy releases the reservation only once the workload is gone.
	code, d := e.api(key, "DELETE", "/servers/svc-1", "")
	if code != http.StatusAccepted {
		t.Fatalf("destroy %d %s", code, d["_raw"])
	}
	if err := e.s.RunHostingTaskNow(ctx, taskID(d)); err != nil {
		t.Fatal(err)
	}
	if g, _ := e.mem.GetGameServer(ctx, e.cluster, gid); g != nil {
		t.Fatal("game server row left behind")
	}
	if _, ok := e.host.disks[gid]; ok {
		t.Fatal("disk left behind")
	}
	if _, err := os.Stat(backupDir); !os.IsNotExist(err) {
		t.Fatalf("backup folder left behind: %v", err)
	}
	usage := e.mustAdm("GET", "/pools/"+pool, "", 200)["usage"].(map[string]any)
	if usage["committed"].(map[string]any)["memory_mb"].(float64) != 0 {
		t.Fatalf("reservation not released %v", usage)
	}
	if code, _ := e.api(key, "GET", "/servers/svc-1", ""); code != http.StatusNotFound {
		t.Fatalf("destroyed server still visible: %d", code)
	}
}

func TestHostingFailedProvisionReleasesOnlyWhenGone(t *testing.T) {
	e := setupHosting(t)
	pool := e.pool("P", 16*1024, "")
	integ := e.integration("Panel", "", pool)
	key := e.key(integ, "")
	e.host.failSet = true
	code, out := e.api(key, "POST", "/servers", createBody("svc-f", pool, 8192))
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, out["_raw"])
	}
	_ = e.s.RunHostingTaskNow(context.Background(), taskID(out))
	_, task := e.api(key, "GET", "/tasks/"+taskID(out), "")
	if task["status"] != appdb.HostingTaskFailed {
		t.Fatalf("task %s", task["_raw"])
	}
	usage := e.mustAdm("GET", "/pools/"+pool, "", 200)["usage"].(map[string]any)
	if usage["committed"].(map[string]any)["memory_mb"].(float64) != 0 {
		t.Fatalf("a failed create with nothing left behind must release its reservation: %v", usage)
	}
}

func TestHostingQueuePolicyAndApproval(t *testing.T) {
	e := setupHosting(t)
	pool := e.pool("P", 8*1024, "")
	integ := e.integration("Panel", `,"on_capacity_shortage":"queue","require_resize_approval":true`, pool)
	key := e.key(integ, "")
	ctx := context.Background()
	_, first := e.api(key, "POST", "/servers", createBody("one", pool, 8192))
	_ = e.s.RunHostingTaskNow(ctx, taskID(first))
	code, queued := e.api(key, "POST", "/servers", createBody("two", pool, 4096))
	if code != http.StatusAccepted || queued["queued"] != true {
		t.Fatalf("queue policy: %d %s", code, queued["_raw"])
	}
	// Resize needs approval and changes nothing until approved.
	code, rz := e.api(key, "POST", "/servers/one/resize", `{"vcpu":2,"memory_mb":8192,"storage_gb":10}`)
	if code != http.StatusAccepted || errCode(rz) != "" && errCode(rz) != hosting.CodeApprovalRequired {
		t.Fatalf("resize %d %s", code, rz["_raw"])
	}
	_, st := e.api(key, "GET", "/tasks/"+taskID(rz), "")
	if st["status"] != appdb.HostingTaskAwaitingApproval {
		t.Fatalf("resize should wait: %s", st["_raw"])
	}
	e.mustAdm("POST", "/tasks/"+taskID(rz)+"/reject", `{"reason":"not now"}`, 200)
	_, st = e.api(key, "GET", "/tasks/"+taskID(rz), "")
	if st["status"] != appdb.HostingTaskRejected {
		t.Fatalf("reject: %s", st["_raw"])
	}
	// The connection test creates nothing.
	before, _ := e.mem.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: e.cluster, IncludeReleased: true})
	res := e.mustAdm("POST", "/integrations/"+integ+"/test", "", 200)
	after, _ := e.mem.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: e.cluster, IncludeReleased: true})
	if len(before) != len(after) || res["checks"] == nil {
		t.Fatalf("connection test changed state %s", res["_raw"])
	}
}

func TestHostingDocsExportHasNoSecrets(t *testing.T) {
	e := setupHosting(t)
	pool := e.pool("P", 8*1024, "")
	integ := e.integration("Panel", "", pool)
	key := e.key(integ, "")
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/v1/hosting/integrations/"+integ+"/docs/export", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: e.admin.cookie})
	res, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("export %d", res.StatusCode)
	}
	_, secret, _ := hosting.SplitKey(key)
	if strings.Contains(string(raw), secret) {
		t.Fatal("export contains the key")
	}
	_, spec := e.api(key, "GET", "/openapi.json", "")
	if spec["openapi"] == nil {
		t.Fatalf("openapi %.200s", spec["_raw"])
	}
}

func TestHostingWebhookDelivery(t *testing.T) {
	e := setupHosting(t)
	pool := e.pool("P", 8*1024, "")
	integ := e.integration("Panel", "", pool)
	var mu sync.Mutex
	var got []*http.Request
	var bodies [][]byte
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got, bodies = append(got, r), append(bodies, b)
		mu.Unlock()
		w.WriteHeader(204)
	}))
	defer hook.Close()
	// Loopback is refused unless private targets are allowed.
	if code, _ := e.adm("POST", "/integrations/"+integ+"/webhooks", `{"url":"`+hook.URL+`","events":["server.provisioned"]}`); code == http.StatusCreated {
		t.Fatal("loopback webhook accepted")
	}
	e.mustAdm("PUT", "/settings", `{"webhook_allow_private":true,"task_timeout_minutes":45}`, 200)
	out := e.mustAdm("POST", "/integrations/"+integ+"/webhooks", `{"url":"`+hook.URL+`","events":[]}`, http.StatusCreated)
	secret := out["secret"].(string)
	wid := out["webhook"].(map[string]any)["id"].(string)
	d := e.mustAdm("POST", "/webhooks/"+wid+"/test", "", 200)
	if d["status"] != "delivered" {
		t.Fatalf("test delivery %v", d)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("deliveries %d", len(got))
	}
	if err := hosting.Verify(secret, got[0].Header.Get("X-NDL-Signature"), bodies[0], time.Now()); err != nil {
		t.Fatalf("signature: %v", err)
	}
	if got[0].Header.Get("X-NDL-Event-Id") == "" || got[0].Header.Get("X-NDL-Event") != hosting.EventTest {
		t.Fatal("headers")
	}
}
