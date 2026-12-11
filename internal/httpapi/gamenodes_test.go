package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
	"github.com/no-dal/ndl-ce/internal/inventory"
)

const secondaryID = "22222222-0000-4000-8000-000000000003"

type secondaryNode struct {
	host    *fakeHostedHost
	mu      sync.Mutex
	running map[string]bool
	runs    [][]string
}

// addSecondary adds a worker node whose game host is a LocalHost over its
// own folder with a fake Docker.
func (e *hostingEnv) addSecondary(t *testing.T) *secondaryNode {
	t.Helper()
	ctx := context.Background()
	control := e.node
	control.Role = "control"
	if err := e.mem.UpsertNode(ctx, control); err != nil {
		t.Fatal(err)
	}
	if err := e.mem.UpsertNode(ctx, appdb.Node{ID: secondaryID, ClusterID: e.cluster, Name: "gunceler-motors", Hostname: "gunceler-motors", Role: "worker",
		HostPlatform: json.RawMessage(`{"architecture":"amd64"}`)}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := e.mem.CreateRemoteNode(ctx, appdb.RemoteNode{ID: secondaryID, ClusterID: e.cluster, Name: "gunceler-motors", ListenAddr: "203.0.113.9:9444",
		Status: "Ready", LastSeenAt: &now, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	inv := inventory.Inventory{}
	inv.Memory.TotalBytes = 16 << 30
	inv.CPU.Threads = 16
	body, _ := json.Marshal(inv)
	if err := e.mem.UpsertInventory(ctx, appdb.HardwareInventory{NodeID: secondaryID, ClusterID: e.cluster, Payload: body, ObservedAt: now}); err != nil {
		t.Fatal(err)
	}
	sec := &secondaryNode{running: map[string]bool{}}
	rt := gameserver.NewRuntime(t.TempDir())
	rt.Run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		sec.mu.Lock()
		defer sec.mu.Unlock()
		if len(args) == 0 {
			return []byte("ok"), nil
		}
		name := args[len(args)-1]
		switch args[0] {
		case "run":
			sec.runs = append(sec.runs, append([]string(nil), args...))
			for i, a := range args {
				if a == "--name" && i+1 < len(args) {
					sec.running[args[i+1]] = true
				}
			}
			return []byte("cid\n"), nil
		case "inspect":
			if sec.running[name] {
				return []byte("true\n"), nil
			}
			return nil, fmt.Errorf("no such container")
		case "rm", "kill", "stop":
			delete(sec.running, name)
		}
		return []byte("ok"), nil
	}
	sec.host = &fakeHostedHost{LocalHost: &gameserver.LocalHost{RT: rt}, disks: map[string]int64{}, limits: map[string][2]int64{},
		used: map[string]int64{}, fsTotal: 500 * gib, fsUsed: 50 * gib, placed: map[string]string{}}
	e.s.NodeGameHosts = map[string]gameserver.Host{secondaryID: sec.host}
	return sec
}

// Game servers run on a secondary node: created there, files there, started
// there with self-heal, reached at its address, within its caps; while the
// node is unreachable nothing marks its servers failed.
func TestGameServersOnSecondaryNodes(t *testing.T) {
	e := setupHosting(t)
	sec := e.addSecondary(t)
	ctx := context.Background()

	nodes := e.mustAdmRaw("GET", "/game-nodes", "", 200)["items"].([]any)
	if len(nodes) != 2 {
		t.Fatalf("nodes %v", nodes)
	}
	var secView map[string]any
	for _, n := range nodes {
		if v := n.(map[string]any); v["id"] == secondaryID {
			secView = v
		}
	}
	if secView["role"] != "secondary" || secView["online"] != true || secView["address"] != "203.0.113.9" ||
		secView["runtime"].(map[string]any)["ready"] != true || !strings.Contains(fmt.Sprint(secView["self_heal_note"]), "control node is offline") {
		t.Fatalf("secondary view %v", secView)
	}
	if nodes[0].(map[string]any)["role"] != "control" {
		t.Fatal("control node is not listed first")
	}

	code, out := e.admin.do("POST", "/game-servers", fmt.Sprintf(`{"name":"remote","template_id":"ndl-valheim","node_id":%q,"memory_bytes":2147483648}`, secondaryID))
	if code != http.StatusAccepted {
		t.Fatalf("create on secondary: %d %s", code, out["_raw"])
	}
	id := out["id"].(string)
	if out["node_address"] != "203.0.113.9" {
		t.Fatalf("node address %v", out["node_address"])
	}
	// The install runs in the background; wait for it to finish.
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if r, _ := e.mem.GetGameServer(ctx, e.cluster, id); r != nil && r.Status != gameserver.StatusPending && r.Status != gameserver.StatusInstalling {
			break
		}
	}
	if _, err := os.Stat(filepath.Join(sec.host.RT.Root, "gameservers", id)); err != nil {
		t.Fatalf("files not on the secondary: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.host.RT.Root, "gameservers", id)); err == nil {
		t.Fatal("files were made on the control node")
	}
	row, _ := e.mem.GetGameServer(ctx, e.cluster, id)
	if row == nil || row.NodeID != secondaryID {
		t.Fatalf("row %+v", row)
	}
	if row.Status != gameserver.StatusReady && row.Status != gameserver.StatusStopped {
		t.Fatalf("install on the secondary: %s %s", row.Status, row.ErrorRaw)
	}
	if code, out := e.admin.do("POST", "/game-servers/"+id+"/start", "{}"); code != http.StatusOK {
		t.Fatalf("start: %d %s", code, out["_raw"])
	}
	if !sec.host.Running(ctx, id) {
		t.Fatal("not running on the secondary")
	}
	// An administrator's own server is never run as an untrusted one.
	sec.mu.Lock()
	adminRun := strings.Join(sec.runs[len(sec.runs)-1], " ")
	sec.mu.Unlock()
	if strings.Contains(adminRun, "--user") || strings.Contains(adminRun, "ndl-hosted") || strings.Contains(adminRun, "--cap-drop") {
		t.Fatalf("admin server hardened: %s", adminRun)
	}
	if heal := sec.host.HealList(); len(heal) != 1 || heal[0].ID != id {
		t.Fatalf("secondary does not keep it for self-heal: %+v", heal)
	}
	// The control node's own servers do not self-heal (control restarts them).
	if len(e.host.HealList()) != 0 {
		t.Fatal("control node kept a spec")
	}

	// Caps.
	e.mustAdmRaw("PUT", "/game-nodes/"+secondaryID, `{"max_memory_mb":3072,"public_address":"play2.example.com"}`, 200)
	code, out = e.admin.do("POST", "/game-servers", fmt.Sprintf(`{"name":"over","template_id":"ndl-valheim","node_id":%q,"memory_bytes":2147483648}`, secondaryID))
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(out["_raw"]), "allows game servers") {
		t.Fatalf("over the memory cap: %d %s", code, out["_raw"])
	}
	_, got := e.admin.do("GET", "/game-servers/"+id, "")
	if got["node_address"] != "play2.example.com" {
		t.Fatalf("public address %v", got["node_address"])
	}
	// The cap holds hosting pools on the node too: 3 GB less the 2 GB the
	// unmanaged server is allowed leaves 1 GB.
	if code, out := e.adm("POST", "/pools", fmt.Sprintf(`{"name":"sec","nodes":[{"node_id":%q,"vcpu":2,"memory_mb":2048,"storage_gb":10}]}`, secondaryID)); code != http.StatusConflict || errCode(out) != hosting.CodeCapacity {
		t.Fatalf("pool past the cap: %d %s", code, out["_raw"])
	}
	pool := e.mustAdm("POST", "/pools", fmt.Sprintf(`{"name":"sec","nodes":[{"node_id":%q,"vcpu":2,"memory_mb":1024,"storage_gb":10}]}`, secondaryID), http.StatusCreated)["id"].(string)
	// A managed server lands on the secondary: its disk, its container, its address.
	key := e.key(e.integration("Shop", "", pool), "")
	code, cr := e.api(key, "POST", "/servers", fmt.Sprintf(`{"external_service_id":"remote-1","pool_id":%q,"template_id":"ndl-valheim",
		"resources":{"vcpu":0.5,"memory_mb":512,"storage_gb":5},"configuration":{}}`, pool))
	if code != http.StatusAccepted {
		t.Fatalf("hosted create: %d %s", code, cr["_raw"])
	}
	if err := e.s.RunHostingTaskNow(ctx, taskID(cr)); err != nil {
		t.Fatal(err)
	}
	_, hs := e.api(key, "GET", "/servers/remote-1", "")
	if hs["status"] != appdb.HostingServerRunning || hs["connection"].(map[string]any)["address"] != "play2.example.com" {
		t.Fatalf("hosted server on the secondary: %s", hs["_raw"])
	}
	hrows, _ := e.mem.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: e.cluster})
	if len(hrows) != 1 || hrows[0].NodeID != secondaryID || sec.host.disks[hrows[0].GameServerID] != 5*gib || e.host.disks[hrows[0].GameServerID] != 0 {
		t.Fatalf("hosted disk not on the secondary: %+v", hrows)
	}

	// The control node's runtime is set up with No-dal, not here.
	if code, _ := e.admin.do("POST", "/game-nodes/"+e.node.ID+"/setup", "{}"); code != http.StatusConflict {
		t.Fatalf("setup on control: %d", code)
	}

	// The node goes unreachable: its server is not marked failed or stopped.
	e.s.NodeGameHosts = map[string]gameserver.Host{}
	e.s.gameNodes().mu.Lock()
	e.s.gameNodes().ready = map[string]gameReady{}
	e.s.gameNodes().mu.Unlock()
	row, _ = e.mem.GetGameServer(ctx, e.cluster, id)
	before := row.Status
	e.s.AutostartGameServers(ctx)
	row, _ = e.mem.GetGameServer(ctx, e.cluster, id)
	if row.Status != before || row.DesiredPower != "running" {
		t.Fatalf("offline node's server changed: %s %s", row.Status, row.DesiredPower)
	}
	if code, out := e.admin.do("POST", "/game-servers/"+id+"/restart", "{}"); code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(out["_raw"]), "cannot be reached") {
		t.Fatalf("restart on an offline node: %d %s", code, out["_raw"])
	}
}

func (e *hostingEnv) mustAdmRaw(method, path, body string, want int) map[string]any {
	e.t.Helper()
	code, out := e.admin.do(method, path, body)
	if code != want {
		e.t.Fatalf("%s %s = %d, want %d: %s", method, path, code, want, out["_raw"])
	}
	return out
}

// fakeCPU is a 4-core, 8-thread node (CPU n and n+4 share a core).
func fakeCPU(t *testing.T) gameserver.CPUHost {
	t.Helper()
	base := t.TempDir()
	put := func(p, v string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(base, "sys", "online"), "0-7\n")
	for cpu := 0; cpu < 8; cpu++ {
		put(filepath.Join(base, "sys", fmt.Sprintf("cpu%d", cpu), "topology", "thread_siblings_list"), fmt.Sprintf("%d,%d\n", cpu%4, cpu%4+4))
	}
	_ = os.MkdirAll(filepath.Join(base, "units"), 0o755)
	cg := filepath.Join(base, "cgroup")
	return gameserver.CPUHost{CgroupRoot: cg, SysCPU: filepath.Join(base, "sys"), UnitDir: filepath.Join(base, "units"),
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name == "systemctl" && len(args) == 2 && args[0] == "start" {
				_ = os.MkdirAll(filepath.Join(cg, args[1]), 0o755)
			}
			return nil, nil
		}}
}

// Performance tiers: dedicated servers run pinned to their own whole cores
// in the exclusive partition; priority servers run in the priority slice;
// cores a dedicated server holds cannot be taken back.
func TestHostingCPUClasses(t *testing.T) {
	e := setupHosting(t)
	ctx := context.Background()
	e.host.LocalHost.CPU = fakeCPU(t)
	node := e.mustAdmRaw("PUT", "/game-nodes/"+e.node.ID, `{"dedicated_vcpu":2}`, 200)
	if fmt.Sprint(node["dedicated_cpus"]) != "[3 7]" {
		t.Fatalf("dedicated CPUs %v", node["dedicated_cpus"])
	}
	pool := e.pool("perf", 16384, "")
	key := e.key(e.integration("Shop", "", pool), "")
	create := func(ext, class string, vcpu string) map[string]any {
		code, out := e.api(key, "POST", "/servers", fmt.Sprintf(`{"external_service_id":%q,"pool_id":%q,"template_id":"ndl-valheim","cpu_class":%q,
			"resources":{"vcpu":%s,"memory_mb":1024,"storage_gb":5},"configuration":{}}`, ext, pool, class, vcpu))
		if code != http.StatusAccepted {
			t.Fatalf("%s: %d %s", ext, code, out["_raw"])
		}
		if err := e.s.RunHostingTaskNow(ctx, taskID(out)); err != nil {
			t.Fatal(err)
		}
		_, srv := e.api(key, "GET", "/servers/"+ext, "")
		if srv["status"] != appdb.HostingServerRunning || srv["cpu_class"] != class {
			t.Fatalf("%s: %s", ext, srv["_raw"])
		}
		return srv
	}
	lastRun := func() string {
		e.runMu.Lock()
		defer e.runMu.Unlock()
		return strings.Join(e.runs[len(e.runs)-1], " ")
	}
	create("ded", "dedicated", "2")
	if run := lastRun(); !strings.Contains(run, "--cgroup-parent ndldedicated.slice --cpuset-cpus 3,7") || strings.Contains(run, "--cpus ") {
		t.Fatalf("dedicated run: %s", run)
	}
	// Hosted servers run customer code: always isolated as untrusted.
	if run := lastRun(); !strings.Contains(run, "--network ndl-hosted") || !strings.Contains(run, "--user 10001:10001") ||
		!strings.Contains(run, "--cap-drop ALL") || !strings.Contains(run, "--pids-limit 4096") {
		t.Fatalf("hosted server not hardened: %s", run)
	}
	create("prio", "priority", "1.5")
	if run := lastRun(); !strings.Contains(run, "--cgroup-parent ndlpriority.slice") || !strings.Contains(run, "--cpus 1.5") {
		t.Fatalf("priority run: %s", run)
	}
	create("plain", "shared", "1")
	if run := lastRun(); strings.Contains(run, "--cgroup-parent") {
		t.Fatalf("shared run: %s", run)
	}
	// Both dedicated CPUs are held: another dedicated server does not fit,
	// and the cores cannot be taken back.
	if code, out := e.api(key, "POST", "/servers", fmt.Sprintf(`{"external_service_id":"ded2","pool_id":%q,"template_id":"ndl-valheim","cpu_class":"dedicated",
		"resources":{"vcpu":1,"memory_mb":1024,"storage_gb":5},"configuration":{}}`, pool)); code != http.StatusConflict || errCode(out) != hosting.CodeCapacity {
		t.Fatalf("dedicated past the cores: %d %s", code, out["_raw"])
	}
	if code, out := e.admin.do("PUT", "/game-nodes/"+e.node.ID, `{"dedicated_vcpu":0}`); code != http.StatusConflict || !strings.Contains(fmt.Sprint(out["_raw"]), "hold 2 CPUs") {
		t.Fatalf("taking held cores back: %d %s", code, out["_raw"])
	}
	nodes := e.mustAdmRaw("GET", "/game-nodes", "", 200)["items"].([]any)
	if n := nodes[0].(map[string]any); n["dedicated_held"].(float64) != 2 {
		t.Fatalf("held %v", n["dedicated_held"])
	}
}
