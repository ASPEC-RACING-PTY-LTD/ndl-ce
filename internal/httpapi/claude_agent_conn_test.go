package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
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
	case "conn-pair":
		c.agentWorkloads.calls = append(c.agentWorkloads.calls, action)
		c.agentWorkloads.reqs = append(c.agentWorkloads.reqs, req)
		if p, ok := out.(*claudeagent.PairInfo); ok {
			*p = claudeagent.PairInfo{Code: "AB12-CD34", Link: "https://chatgpt.com/codex/pair?pairing_code=AB12-CD34"}
		}
		return nil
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

// Connections run the assistant chosen when they are added: the agent is
// told which on every call, it cannot change later, Codex finishes its
// sign-in without a pasted code, and only Codex pairs with a code.
func TestClaudeAgentConnectionProviders(t *testing.T) {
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
	_, _ = s.caUpdate(ctx, cluster.ID, "test", func(c *caConfig) error {
		c.WorkloadID, c.State = "wl-agent", caStateReady
		return nil
	})
	if code, out := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections", `{"name":"Bad","provider":"gemini-api","containers":[]}`); code != http.StatusBadRequest {
		t.Fatalf("unknown provider: %d %v", code, out)
	}
	if code, out := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections", `{"name":"Ops","provider":"codex","containers":[]}`); code != http.StatusAccepted {
		t.Fatalf("create: %d %v", code, out)
	}
	var cn map[string]any
	for i := 0; i < 300 && (cn == nil || cn["state"] != caStateReady); i++ {
		_, out := jsonCall(t, ts, cookie, "GET", "/api/v1/claude-agent", "")
		if conns, _ := out["connections"].([]any); len(conns) == 1 {
			cn = conns[0].(map[string]any)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if cn["state"] != caStateReady || cn["provider"] != "codex" || cn["provider_label"] != "Codex (ChatGPT)" || fmt.Sprint(cn["context_files"]) != "[AGENTS.md]" {
		t.Fatalf("connection %v", cn)
	}
	_, reqs, _ := wl.snapshot()
	if len(reqs) == 0 || reqs[0].Conn == nil || reqs[0].Conn.Provider != "codex" {
		t.Fatalf("setup did not carry the provider: %+v", reqs)
	}
	id := cn["id"].(string)
	if code, out := jsonCall(t, ts, cookie, "PUT", "/api/v1/claude-agent/connections/"+id, `{"name":"Ops","provider":"antigravity","containers":[]}`); code != http.StatusBadRequest {
		t.Fatalf("changing the assistant: %d %v", code, out)
	}
	// Codex finishes its device sign-in with no code; the provider goes along.
	if code, out := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections/"+id+"/login", `{"action":"code","code":""}`); code != http.StatusOK {
		t.Fatalf("codex finish: %d %v", code, out)
	}
	_, reqs, _ = wl.snapshot()
	if last := reqs[len(reqs)-1]; last.Conn == nil || last.Conn.Provider != "codex" {
		t.Fatalf("login without the provider: %+v", last)
	}
	code, out := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections/"+id+"/pair", "")
	if code != http.StatusOK || out["code"] != "AB12-CD34" || !strings.Contains(fmt.Sprint(out["note"]), "Experimental") {
		t.Fatalf("pair: %d %v", code, out)
	}
	// A Claude connection needs its code, and has nothing to pair.
	if code, out := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections", `{"name":"Main2","containers":[]}`); code != http.StatusAccepted {
		t.Fatalf("claude create: %d %v", code, out)
	}
	for i := 0; i < 300; i++ {
		_, out := jsonCall(t, ts, cookie, "GET", "/api/v1/claude-agent", "")
		conns, _ := out["connections"].([]any)
		if len(conns) == 2 && conns[1].(map[string]any)["state"] == caStateReady {
			if conns[1].(map[string]any)["provider"] != "claude" {
				t.Fatalf("default provider %v", conns[1])
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code, _ := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections/main2/login", `{"action":"code","code":""}`); code != http.StatusBadRequest {
		t.Fatalf("claude without a code: %d", code)
	}
	if code, _ := jsonCall(t, ts, cookie, "POST", "/api/v1/claude-agent/connections/main2/pair", ""); code != http.StatusConflict {
		t.Fatalf("pairing a claude connection: %d", code)
	}
}
