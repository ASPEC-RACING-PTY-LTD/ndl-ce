package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/claudeagent"
	"github.com/no-dal/ndl-ce/internal/features"
	"github.com/no-dal/ndl-ce/internal/lxc"
)

// connWorkloads serialises the fake agent: connection jobs run in the
// background.
type connWorkloads struct {
	*agentWorkloads
	mu sync.Mutex
}

func (c *connWorkloads) GetWorkloads(ctx context.Context, h []lxc.Hint) (lxc.Observation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.agentWorkloads.GetWorkloads(ctx, h)
}

func (c *connWorkloads) LifecycleCT(ctx context.Context, req lxc.LifecycleRequest) (lxc.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.agentWorkloads.LifecycleCT(ctx, req)
}

func (c *connWorkloads) ClaudeAgent(ctx context.Context, action string, req claudeagent.Request, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var res any
	switch action {
	case "ct-resolve":
		var ms []claudeagent.CTMount
		for _, s := range req.Sources {
			ms = append(ms, claudeagent.CTMount{ContainerID: s.ContainerID, Folder: s.Folder, Source: "/var/lib/ndl/storage/zzl/" + s.Folder})
			ms = append(ms, claudeagent.CTMount{ContainerID: s.ContainerID, Folder: s.Folder, Sub: "zigzag-r2", Source: "/var/lib/ndl/storage/r2"})
		}
		res = ms
	case "ct-exec":
		res = claudeagent.ExecResult{Output: "ran in " + req.Exec.Cwd + "\n", ExitCode: 3}
	case "conn-status":
		res = claudeagent.Status{Installed: true, LoggedIn: true, Service: "active"}
	default:
		return c.agentWorkloads.ClaudeAgent(ctx, action, req, out)
	}
	c.agentWorkloads.calls = append(c.agentWorkloads.calls, action)
	c.agentWorkloads.reqs = append(c.agentWorkloads.reqs, req)
	raw, _ := json.Marshal(res)
	return json.Unmarshal(raw, out)
}

func (c *connWorkloads) snapshot() ([]string, []claudeagent.Request, []lxc.Mount) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.calls...), append([]claudeagent.Request{}, c.reqs...), append([]lxc.Mount{}, c.mounts...)
}

func TestClaudeAgentConnections(t *testing.T) {
	s, mem, token := testServer(t)
	wl := &connWorkloads{agentWorkloads: &agentWorkloads{fakeWorkloads: &fakeWorkloads{}}}
	s.Workloads = wl
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	cookie := claimAdmin(t, ts, token)
	ctx := context.Background()
	cluster, _ := mem.GetCluster(ctx)
	_ = mem.UpsertFeature(ctx, appdb.Feature{ClusterID: cluster.ID, ID: features.IDClaudeAgent, Enabled: true, UpdatedAt: time.Now().UTC()})
	caPollEvery, caRestartWait = 10*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { caPollEvery, caRestartWait = 5*time.Second, 60*time.Second })
	_ = mem.CreateWorkload(ctx, appdb.Workload{ID: "wl-agent", ClusterID: cluster.ID, Name: caWorkloadName, Kind: lxc.KindSystemContainer, Status: lxc.StatusRunning, DesiredPower: "running"})
	_ = mem.CreateWorkload(ctx, appdb.Workload{ID: "wl-zzl", ClusterID: cluster.ID, Name: "ZZL", Kind: lxc.KindSystemContainer, Status: lxc.StatusRunning, DesiredPower: "running"})
	_, _ = s.caUpdate(ctx, cluster.ID, "test", func(c *caConfig) error {
		c.WorkloadID, c.State, c.TokenHash = "wl-agent", caStateReady, ""
		return nil
	})
	wait := func(want string) map[string]any {
		t.Helper()
		for i := 0; i < 300; i++ {
			_, out := jsonCall(t, ts, cookie, "GET", "/api/v1/claude-agent", "")
			conns, _ := out["connections"].([]any)
			if want == "" && len(conns) == 0 {
				return nil
			}
			if len(conns) == 1 {
				cn := conns[0].(map[string]any)
				if cn["state"] == want {
					return cn
				}
				if cn["state"] == caStateFailed {
					t.Fatalf("failed: %v", cn["error"])
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("connection never reached %q", want)
		return nil
	}

	body := `{"name":"ZZL","permission_mode":"acceptEdits","containers":[{"id":"wl-zzl","folders":["root"],"shell":true}]}`
	if code, out := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections", `{"name":"x","containers":[{"id":"wl-agent","folders":["root"]}]}`); code != http.StatusBadRequest {
		t.Fatalf("own container %d %v", code, out)
	}
	if code, out := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections", body); code != http.StatusAccepted || out["id"] != "zzl" {
		t.Fatalf("create %d %v", code, out)
	}
	cn := wait(caStateReady)
	if cn["status"] == nil {
		t.Fatalf("no status %v", cn)
	}
	calls, reqs, mounts := wl.snapshot()
	var steps []string
	for _, c := range calls {
		if c != "status" && c != "conn-status" {
			steps = append(steps, c)
		}
	}
	if strings.Join(steps, ",") != "conn-setup,ct-resolve,conn-apply" {
		t.Fatalf("calls %v", calls)
	}
	if len(mounts) != 2 || mounts[0].Target != "/var/lib/ndl-claude/src/zzl/zzl/root" || mounts[1].Target != "/var/lib/ndl-claude/src/zzl/zzl/root/zigzag-r2" || mounts[0].ReadOnly {
		t.Fatalf("mounts %+v", mounts)
	}
	var apply claudeagent.Request
	for i, c := range calls {
		if c == "conn-apply" {
			apply = reqs[i]
		}
	}
	if apply.Conn == nil || apply.Conn.UID != claudeagent.FirstConnUID || apply.Conn.PermissionMode != "acceptEdits" || !strings.HasPrefix(apply.APIToken, caTokenPrefix) {
		t.Fatalf("apply %+v", apply)
	}
	connToken := apply.APIToken

	// The main connection's grants keep the connection's folders.
	_, _ = s.caUpdate(ctx, cluster.ID, "test", func(c *caConfig) error { c.TokenHash = ""; return nil })
	if code, out := jsonCall(t, ts, cookie, "PUT", "/api/v1/claude-agent/grants", `{"grants":[]}`); code != 200 {
		t.Fatalf("grants %d %v", code, out)
	}
	calls, reqs, mounts = wl.snapshot()
	if len(mounts) != 2 {
		t.Fatalf("main grants dropped the connection's folders: %+v", mounts)
	}
	mainToken := ""
	for i, c := range calls {
		if c == "configure" {
			mainToken = reqs[i].APIToken
		}
	}

	// ndl: the connection sees its containers, not the game servers.
	code, out := bearerCall(t, ts, connToken, "GET", "/api/v1/claude-agent/api/containers", "")
	if code != 200 || len(out["containers"].([]any)) != 1 {
		t.Fatalf("containers %d %v", code, out)
	}
	if code, out := bearerCall(t, ts, connToken, "GET", "/api/v1/claude-agent/api/servers", ""); code != 200 || len(out["servers"].([]any)) != 0 {
		t.Fatalf("servers %d %v", code, out)
	}
	if code, out := bearerCall(t, ts, connToken, "POST", "/api/v1/claude-agent/api/containers/zzl/exec", `{"command":"cat .env"}`); code != http.StatusForbidden || !strings.Contains(out["error"].(string), "refused") {
		t.Fatalf("secret %d %v", code, out)
	}
	code, out = bearerCall(t, ts, connToken, "POST", "/api/v1/claude-agent/api/containers/zzl/exec", `{"command":"ls","cwd":"/conn/zzl/zzl/root/zigzag-backend"}`)
	if code != 200 || out["output"] != "ran in /root/zigzag-backend\n" || out["exit_code"].(float64) != 3 {
		t.Fatalf("exec %d %v", code, out)
	}
	if code, _ := bearerCall(t, ts, mainToken, "POST", "/api/v1/claude-agent/api/containers/zzl/exec", `{"command":"ls"}`); code != http.StatusForbidden {
		t.Fatalf("main token exec = %d", code)
	}

	// Removing it takes its folders out first.
	if code, _ := confirmCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections/zzl/remove", ``, ""); code != http.StatusPreconditionRequired {
		t.Fatalf("remove without confirm = %d", code)
	}
	if code, body := confirmCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections/zzl/remove", ``, caConnRemoveConfirm); code != http.StatusAccepted {
		t.Fatalf("remove %d %s", code, body)
	}
	wait("")
	calls, _, mounts = wl.snapshot()
	if len(mounts) != 0 || !strings.Contains(strings.Join(calls, ","), "conn-remove") {
		t.Fatalf("after remove %v %+v", calls, mounts)
	}
	if code, _ := bearerCall(t, ts, connToken, "GET", "/api/v1/claude-agent/api/containers", ""); code != http.StatusUnauthorized {
		t.Fatalf("token after remove = %d", code)
	}
}
