//go:build hostinge2e

package httpapi

// End-to-end run of Hosting Provider Integration against the real host:
// real Docker, real loop-mounted per-server disks, real docker update and
// stats, and a real signed webhook receiver. It uses its own in-memory
// control plane, its own data root and its own test game server, and never
// touches existing workloads.
//
// Run as root on a host with Docker:
//
//	NODAL_HOSTING_E2E_ROOT=/var/tmp/ndl-hosting-e2e NODAL_HOSTING_E2E_PORTS=41200-41299 \
//	  go test -tags hostinge2e -run TestHostingEndToEnd -v -timeout 30m ./httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/features"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
	"github.com/no-dal/ndl-ce/internal/inventory"
)

func e2eSh(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Logf("%s %v: %v: %s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func hostMemMB(t *testing.T) int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "MemTotal:"); ok {
			kb, _ := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "kB")), 10, 64)
			return kb / 1024
		}
	}
	t.Fatal("no MemTotal")
	return 0
}

func TestHostingEndToEnd(t *testing.T) {
	root := os.Getenv("NODAL_HOSTING_E2E_ROOT")
	ports := os.Getenv("NODAL_HOSTING_E2E_PORTS")
	if root == "" || ports == "" || os.Geteuid() != 0 {
		t.Skip("set NODAL_HOSTING_E2E_ROOT and NODAL_HOSTING_E2E_PORTS and run as root")
	}
	pf, pt, _ := strings.Cut(ports, "-")
	portFrom, _ := strconv.Atoi(pf)
	portTo, _ := strconv.Atoi(pt)
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}

	s, mem, token := testServer(t)
	rt := gameserver.NewRuntime(root)
	s.Game = rt
	host := &gameserver.LocalHost{RT: rt}
	s.GameHost = host
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	admin := gameAPI{t: t, ts: ts, cookie: claimAdmin(t, ts, token)}
	cluster, _ := mem.GetCluster(ctx)
	enableGameServers(t, mem, cluster.ID)
	if err := mem.UpsertFeature(ctx, appdb.Feature{ClusterID: cluster.ID, ID: features.IDHosting, Enabled: true,
		PackageStatus: appdb.FeatureInstalled, RuntimeStatus: appdb.FeatureNotStarted, Reason: features.HostingReason, UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	node := &appdb.Node{ID: "e2e00000-0000-4000-8000-000000000001", ClusterID: cluster.ID, Name: "e2e-host", HostPlatform: json.RawMessage(`{"architecture":"amd64"}`)}
	if n, _ := mem.GetNode(ctx, cluster.ID); n != nil {
		node = n
		node.HostPlatform = json.RawMessage(`{"architecture":"amd64"}`)
	}
	if err := mem.UpsertNode(ctx, *node); err != nil {
		t.Fatal(err)
	}
	inv := inventory.Inventory{}
	inv.CPU.Threads = runtime.NumCPU()
	inv.Memory.TotalBytes = uint64(hostMemMB(t)) << 20
	body, _ := json.Marshal(inv)
	_ = mem.UpsertInventory(ctx, appdb.HardwareInventory{NodeID: node.ID, ClusterID: cluster.ID, Payload: body, ObservedAt: time.Now().UTC()})

	// Webhook receiver that verifies every signature.
	var hookMu sync.Mutex
	var hookSecret string
	received := map[string]int{}
	seenIDs := map[string]bool{}
	badSig := 0
	hooks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		hookMu.Lock()
		defer hookMu.Unlock()
		if hookSecret != "" && hosting.Verify(hookSecret, r.Header.Get("X-NDL-Signature"), raw, time.Now()) != nil {
			badSig++
		}
		id := r.Header.Get("X-NDL-Event-Id")
		if !seenIDs[id] {
			seenIDs[id] = true
			received[r.Header.Get("X-NDL-Event")]++
		}
		w.WriteHeader(204)
	}))
	defer hooks.Close()
	s.HostingHTTP = nil
	go s.RunHostingTasks(ctx)
	go s.RunHostingWebhooks(ctx)
	go s.RunHostingReconcile(ctx)

	do := func(method, path, body string, want int) map[string]any {
		t.Helper()
		code, out := admin.do(method, "/hosting"+path, body)
		if code != want {
			t.Fatalf("%s %s = %d: %s", method, path, code, out["_raw"])
		}
		return out
	}
	do("PUT", "/settings", `{"webhook_allow_private":true,"task_timeout_minutes":30,"public_address":"127.0.0.1"}`, 200)
	nodes := do("GET", "/nodes", "", 200)
	t.Logf("node accounting: %s", nodes["_raw"])

	pool := do("POST", "/pools", fmt.Sprintf(`{"name":"E2E pool","nodes":[{"node_id":%q,"vcpu":4,"memory_mb":2048,"storage_gb":8}],
		"template_ids":["ndl-teeworlds"],"udp_ports":{"from":%d,"to":%d},"tcp_ports":{"from":%d,"to":%d},"backups_per_server":1,"placement":"balanced"}`,
		node.ID, portFrom, portTo, portFrom, portTo), 201)["id"].(string)
	integ := do("POST", "/integrations", fmt.Sprintf(`{"name":"E2E platform","pool_ids":[%q],"console_commands":["status"]}`, pool), 201)["id"].(string)
	other := do("POST", "/integrations", fmt.Sprintf(`{"name":"E2E other","pool_ids":[%q]}`, pool), 201)["id"].(string)
	key := do("POST", "/integrations/"+integ+"/credentials", `{"name":"e2e"}`, 201)["key"].(string)
	otherKey := do("POST", "/integrations/"+other+"/credentials", `{"name":"e2e"}`, 201)["key"].(string)
	hook := do("POST", "/integrations/"+integ+"/webhooks", fmt.Sprintf(`{"url":%q,"events":[]}`, hooks.URL), 201)
	hookMu.Lock()
	hookSecret = hook["secret"].(string)
	hookMu.Unlock()
	test := do("POST", "/integrations/"+integ+"/test", "", 200)
	t.Logf("connection test: %s", test["_raw"])
	if test["ok"] != true {
		t.Fatalf("connection test not ok: %s", test["_raw"])
	}

	api := func(k, method, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+"/api/hosting/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+k)
		req.Header.Set("Content-Type", "application/json")
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		out["_raw"] = string(raw)
		return res.StatusCode, out
	}
	waitTask := func(id string, limit time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(limit)
		for time.Now().Before(deadline) {
			_, out := api(key, "GET", "/tasks/"+id, "")
			switch out["status"] {
			case "succeeded", "failed", "rejected", "cancelled":
				return out
			}
			time.Sleep(3 * time.Second)
		}
		t.Fatalf("task %s did not finish in %s", id, limit)
		return nil
	}
	taskOf := func(out map[string]any) string {
		tk, _ := out["task"].(map[string]any)
		id, _ := tk["id"].(string)
		return id
	}
	gameID := ""
	t.Cleanup(func() {
		// Leave nothing behind even when a step failed.
		if gameID != "" {
			_ = exec.Command("docker", "rm", "-f", "ndl-gs-"+gameID).Run()
			_ = host.RemoveData(context.Background(), gameID)
		}
	})

	// 1. Create.
	start := time.Now()
	code, created := api(key, "POST", "/servers", `{"external_service_id":"e2e-svc-1","pool_id":"`+pool+`","template_id":"ndl-teeworlds","name":"E2E Teeworlds",
		"resources":{"vcpu":1,"memory_mb":512,"storage_gb":2},"configuration":{"SERVER_NAME":"NDL hosting e2e"}}`)
	if code != http.StatusAccepted {
		t.Fatalf("create %d %s", code, created["_raw"])
	}
	done := waitTask(taskOf(created), 15*time.Minute)
	if done["status"] != "succeeded" {
		t.Fatalf("provision failed: %s", done["_raw"])
	}
	t.Logf("provisioned in %s", time.Since(start).Round(time.Second))
	_, srv := api(key, "GET", "/servers/e2e-svc-1", "")
	t.Logf("server: %s", srv["_raw"])
	rows, _ := mem.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: cluster.ID})
	gameID = rows[0].GameServerID
	cname := "ndl-gs-" + gameID
	dataDir := filepath.Join(root, "gameservers", gameID)

	// Real enforcement on the host.
	if st := e2eSh(t, "docker", "inspect", "-f", "{{.State.Running}} {{.HostConfig.Memory}} {{.HostConfig.MemorySwap}} {{.HostConfig.NanoCpus}}", cname); st != fmt.Sprintf("true %d %d %d", 512<<20, 512<<20, 1_000_000_000) {
		t.Fatalf("container limits: %q", st)
	}
	mnt := e2eSh(t, "findmnt", "-n", "-o", "SOURCE,FSTYPE,SIZE", "--target", dataDir)
	if !strings.Contains(mnt, "/dev/loop") || !strings.Contains(mnt, "ext4") {
		t.Fatalf("data dir is not on its own disk: %q", mnt)
	}
	t.Logf("disk: %s", mnt)
	conn := srv["connection"].(map[string]any)
	port := int(conn["ports"].([]any)[0].(map[string]any)["port"].(float64))
	if port < portFrom || port > portTo {
		t.Fatalf("port %d outside %s", port, ports)
	}
	time.Sleep(3 * time.Second)
	if !strings.Contains(e2eSh(t, "ss", "-lun"), fmt.Sprintf(":%d ", port)) {
		t.Fatalf("nothing listens on udp %d", port)
	}
	_, usage := api(key, "GET", "/servers/e2e-svc-1/usage", "")
	t.Logf("usage: %s", usage["_raw"])
	if usage["memory"] == nil || usage["disk"] == nil {
		t.Fatalf("usage not measured: %s", usage["_raw"])
	}

	// 2. Isolation and limits.
	if code, _ := api(otherKey, "GET", "/servers/e2e-svc-1", ""); code != http.StatusNotFound {
		t.Fatalf("other integration read the server: %d", code)
	}
	if code, out := api(otherKey, "POST", "/servers", `{"external_service_id":"too-big","pool_id":"`+pool+`","template_id":"ndl-teeworlds","resources":{"vcpu":1,"memory_mb":2048,"storage_gb":1}}`); code != http.StatusConflict {
		t.Fatalf("overcommit accepted: %d %s", code, out["_raw"])
	} else {
		t.Logf("overcommit refused: %s", out["_raw"])
	}

	// 3. Live resize: CPU and memory in place, disk grows while running.
	code, rz := api(key, "POST", "/servers/e2e-svc-1/resize", `{"vcpu":2,"memory_mb":768,"storage_gb":3}`)
	if code != http.StatusAccepted {
		t.Fatalf("resize %d %s", code, rz["_raw"])
	}
	rzDone := waitTask(taskOf(rz), 5*time.Minute)
	t.Logf("resize: %s", rzDone["_raw"])
	if rzDone["status"] != "succeeded" {
		t.Fatalf("resize failed: %s", rzDone["_raw"])
	}
	if st := e2eSh(t, "docker", "inspect", "-f", "{{.State.Running}} {{.HostConfig.Memory}} {{.HostConfig.MemorySwap}} {{.HostConfig.NanoCpus}}", cname); st != fmt.Sprintf("true %d %d %d", 768<<20, 768<<20, 2_000_000_000) {
		t.Fatalf("live limits after resize: %q", st)
	}
	t.Logf("disk after grow: %s", e2eSh(t, "findmnt", "-n", "-o", "SOURCE,SIZE", "--target", dataDir))

	// 4. Power, suspend, console and backups.
	for _, step := range []string{"stop", "start", "restart"} {
		code, out := api(key, "POST", "/servers/e2e-svc-1/"+step, "")
		if code != http.StatusAccepted {
			t.Fatalf("%s %d %s", step, code, out["_raw"])
		}
		if r := waitTask(taskOf(out), 5*time.Minute); r["status"] != "succeeded" {
			t.Fatalf("%s failed: %s", step, r["_raw"])
		}
	}
	code, sus := api(key, "POST", "/servers/e2e-svc-1/suspend", "")
	if code != http.StatusAccepted || waitTask(taskOf(sus), 5*time.Minute)["status"] != "succeeded" {
		t.Fatalf("suspend: %s", sus["_raw"])
	}
	if e2eSh(t, "docker", "inspect", "-f", "{{.State.Running}}", cname) == "true" {
		t.Fatal("suspended server still running")
	}
	if code, out := api(key, "POST", "/servers/e2e-svc-1/start", ""); code != http.StatusConflict {
		t.Fatalf("starting a suspended server: %d %s", code, out["_raw"])
	}
	code, res := api(key, "POST", "/servers/e2e-svc-1/resume", "")
	if code != http.StatusAccepted || waitTask(taskOf(res), 5*time.Minute)["status"] != "succeeded" {
		t.Fatalf("resume: %s", res["_raw"])
	}
	if code, out := api(key, "POST", "/servers/e2e-svc-1/console", `{"command":"quit"}`); code != http.StatusForbidden && code != http.StatusUnprocessableEntity {
		t.Fatalf("console command outside the allow-list: %d %s", code, out["_raw"])
	}
	code, bk := api(key, "POST", "/servers/e2e-svc-1/backups", `{}`)
	if code != http.StatusAccepted {
		t.Fatalf("backup %d %s", code, bk["_raw"])
	}
	if r := waitTask(taskOf(bk), 10*time.Minute); r["status"] != "succeeded" {
		t.Fatalf("backup failed: %s", r["_raw"])
	}

	// 5. Destroy releases everything.
	code, ds := api(key, "DELETE", "/servers/e2e-svc-1", "")
	if code != http.StatusAccepted {
		t.Fatalf("destroy %d %s", code, ds["_raw"])
	}
	if r := waitTask(taskOf(ds), 10*time.Minute); r["status"] != "succeeded" {
		t.Fatalf("destroy failed: %s", r["_raw"])
	}
	if out := e2eSh(t, "docker", "ps", "-a", "--filter", "name="+cname, "--format", "{{.Names}}"); out != "" {
		t.Fatalf("container left behind: %s", out)
	}
	if _, err := os.Stat(dataDir); err == nil {
		t.Fatalf("data left behind: %s", dataDir)
	}
	if _, err := os.Stat(dataDir + ".img"); err == nil {
		t.Fatal("disk image left behind")
	}
	if _, err := os.Stat(filepath.Join(root, "game-backups", gameID)); err == nil {
		t.Fatal("backup folder left behind")
	}
	poolOut := do("GET", "/pools/"+pool, "", 200)
	if c := poolOut["usage"].(map[string]any)["committed"].(map[string]any); c["memory_mb"].(float64) != 0 {
		t.Fatalf("reservation kept: %v", c)
	}
	gameID = ""

	// 6. Webhooks arrived, signed, once each.
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		hookMu.Lock()
		got := received[hosting.EventServerDestroyed]
		hookMu.Unlock()
		if got > 0 {
			break
		}
		time.Sleep(2 * time.Second)
	}
	hookMu.Lock()
	t.Logf("webhooks received: %v (bad signatures: %d)", received, badSig)
	if badSig > 0 || received[hosting.EventServerProvisioned] != 1 || received[hosting.EventServerDestroyed] != 1 {
		hookMu.Unlock()
		t.Fatalf("webhook deliveries wrong: %v bad=%d", received, badSig)
	}
	hookMu.Unlock()
	events := do("GET", "/events?integration_id="+integ, "", 200)
	t.Logf("activity entries: %d", len(events["items"].([]any)))
}
