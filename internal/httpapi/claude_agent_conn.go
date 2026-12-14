package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/no-dal/ndl-ce/internal/claudeagent"
	"github.com/no-dal/ndl-ce/internal/lxc"
	"github.com/no-dal/ndl-ce/internal/secutil"
)

// Claude Agent connections: extra Remote Control connections in the
// agent's container, each its own entry in claude.ai/code with its own
// Linux user, sign-in and grants. A connection is granted system
// containers: folders of their filesystem (mounted into the agent's
// container where only root can reach them, and shown to the connection
// through a filter filesystem that hides secrets) and optionally a shell
// (ndl exec, run as root in the container through this API).

// caConnRemoveConfirm is the X-Nodal-Confirm value for removing one.
const caConnRemoveConfirm = "remove-claude-connection"

// caConnApplyTimeout bounds setting a connection up or applying it.
const caConnApplyTimeout = 40 * time.Minute

// Connection states.
const (
	caConnInstalling = "installing"
	caConnApplying   = "applying"
	caConnRemoving   = "removing"
)

// caConnApplied is a container folder mounted into the agent's container.
type caConnApplied struct {
	ContainerID string `json:"container_id"`
	Folder      string `json:"folder"`
	Sub         string `json:"sub,omitempty"`
	Source      string `json:"source"`
	Target      string `json:"target"`
}

// caConn is one connection in the claude_agent_config document.
type caConn struct {
	claudeagent.Connection
	TokenHash string          `json:"token_hash,omitempty"`
	State     string          `json:"state,omitempty"`
	Error     string          `json:"error,omitempty"`
	Applied   []caConnApplied `json:"applied,omitempty"`
}

func (c *caConfig) conn(id string) *caConn {
	for i := range c.Connections {
		if c.Connections[i].ID == id {
			return &c.Connections[i]
		}
	}
	return nil
}

// caConnMounts are the agent container's mounts for every connection,
// optionally with one connection's replaced by next (nil drops it).
func caConnMounts(conns []caConn, replace string, next []caConnApplied) []lxc.Mount {
	var out []lxc.Mount
	add := func(name string, applied []caConnApplied) {
		for _, a := range applied {
			out = append(out, lxc.Mount{Source: a.Source, Target: a.Target, Label: "Claude Agent: " + name})
		}
	}
	for _, c := range conns {
		if c.ID == replace {
			continue
		}
		add(c.Name, c.Applied)
	}
	if replace != "" {
		name := replace
		for _, c := range conns {
			if c.ID == replace {
				name = c.Name
			}
		}
		add(name, next)
	}
	return out
}

// caGameMounts are the agent container's mounts for the main connection's
// game server folders.
func caGameMounts(applied []caApplied) []lxc.Mount {
	out := make([]lxc.Mount, 0, len(applied))
	for _, a := range applied {
		out = append(out, lxc.Mount{Source: a.Source, Target: a.Target, ReadOnly: !a.Write, Label: "Claude Agent"})
	}
	return out
}

// caSetMounts sets the agent container's whole mount list and restarts it
// when the change needs that. It reports whether it restarted.
func (s *Server) caSetMounts(ctx context.Context, clusterID, workloadID string, mounts []lxc.Mount) (bool, error) {
	if len(mounts) > lxc.MaxMounts {
		return false, errBadRequest(fmt.Sprintf("the agent's container can have at most %d shared folders", lxc.MaxMounts))
	}
	res, err := s.Workloads.LifecycleCT(ctx, lxc.LifecycleRequest{WorkloadID: workloadID, Action: lxc.ActionMountsSet, Mounts: mounts})
	if err != nil {
		return false, errUnprocessable(err.Error())
	}
	if !res.RestartRequired && s.caRunning(ctx, clusterID, workloadID) {
		return false, nil
	}
	if err := s.caRestartContainer(ctx, clusterID, workloadID); err != nil {
		return true, err
	}
	return true, nil
}

// caConnGrantable lists the system containers a connection may be granted.
func (s *Server) caConnGrantable(ctx context.Context, clusterID, agentID string) []map[string]any {
	rows, _ := s.Store.ListWorkloads(ctx, clusterID)
	out := []map[string]any{}
	for _, w := range rows {
		if w.Kind != "system-container" || w.ID == agentID {
			continue
		}
		out = append(out, map[string]any{"id": w.ID, "name": w.Name, "slug": claudeagent.Slug(w.Name, w.ID), "status": w.Status})
	}
	return out
}

// caConnView is a connection as the overview shows it.
func (s *Server) caConnView(ctx context.Context, c caConfig, running bool) []map[string]any {
	out := make([]map[string]any, 0, len(c.Connections))
	rpc, rpcOK := s.caRPC()
	for _, cn := range c.Connections {
		v := map[string]any{
			"id": cn.ID, "name": cn.Name, "permission_mode": cn.PermissionMode, "containers": cn.Containers,
			"provider": firstNonEmptyStr(cn.Provider, claudeagent.ProviderClaude), "provider_label": claudeagent.ProviderLabel(cn.Provider),
			"context_files": claudeagent.ContextFiles(firstNonEmptyStr(cn.Provider, claudeagent.ProviderClaude)),
			"state":         cn.State, "error": cn.Error, "work_dir": claudeagent.ConnWorkDir(cn.ID), "hidden": claudeagent.HiddenRule,
		}
		if running && rpcOK && cn.State == caStateReady {
			var st claudeagent.Status
			sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			if err := rpc.ClaudeAgent(sctx, "conn-status", claudeagent.Request{WorkloadID: c.WorkloadID, Conn: &claudeagent.Connection{ID: cn.ID, Provider: cn.Provider}}, &st); err != nil {
				v["status_error"] = err.Error()
			} else {
				v["status"] = st
			}
			cancel()
		}
		out = append(out, v)
	}
	return out
}

type caConnBody struct {
	Name string `json:"name"`
	// Provider is chosen when the connection is added and cannot change.
	Provider       string                       `json:"provider"`
	PermissionMode string                       `json:"permission_mode"`
	Containers     []claudeagent.ContainerGrant `json:"containers"`
}

// caConnGrants checks the containers in a request and names them.
func (s *Server) caConnGrants(ctx context.Context, clusterID, agentID string, in []claudeagent.ContainerGrant) ([]claudeagent.ContainerGrant, error) {
	for i, g := range in {
		w, _ := s.Store.GetWorkload(ctx, clusterID, g.ID)
		if w == nil || w.Kind != "system-container" {
			return nil, errBadRequest("system container " + g.ID + " was not found")
		}
		if w.ID == agentID {
			return nil, errBadRequest("the agent's own container cannot be granted")
		}
		in[i].Name = w.Name
	}
	out, err := claudeagent.NormalizeContainerGrants(in)
	if err != nil {
		return nil, errBadRequest(err.Error())
	}
	return out, nil
}

// caConnStart runs a connection job in the background, one per connection.
func (s *Server) caConnStart(clusterID, id string, job func(ctx context.Context) error) bool {
	s.claudeAgent.mu.Lock()
	if s.claudeAgent.connBusy == nil {
		s.claudeAgent.connBusy = map[string]bool{}
	}
	if s.claudeAgent.connBusy[id] {
		s.claudeAgent.mu.Unlock()
		return false
	}
	s.claudeAgent.connBusy[id] = true
	s.claudeAgent.mu.Unlock()
	go func() {
		defer func() {
			s.claudeAgent.mu.Lock()
			delete(s.claudeAgent.connBusy, id)
			s.claudeAgent.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), caConnApplyTimeout)
		defer cancel()
		if err := job(ctx); err != nil {
			s.caLog(ctx, clusterID, "connection %s: %v", id, err)
			_, _ = s.caUpdate(ctx, clusterID, caActor, func(c *caConfig) error {
				if cn := c.conn(id); cn != nil {
					cn.State, cn.Error = caStateFailed, err.Error()
				}
				return nil
			})
		}
	}()
	return true
}

func (s *Server) createClaudeConn(w http.ResponseWriter, r *http.Request) {
	p, ok := s.caRequire(w, r)
	if !ok {
		return
	}
	var req caConnBody
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request")
		return
	}
	ctx := r.Context()
	clusterID := p.User.ClusterID
	base, err := s.caLoad(ctx, clusterID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if base.WorkloadID == "" || base.State != caStateReady {
		writeErr(w, http.StatusConflict, "set up the agent first")
		return
	}
	grants, err := s.caConnGrants(ctx, clusterID, base.WorkloadID, req.Containers)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	var cn caConn
	_, err = s.caUpdate(ctx, clusterID, p.User.ID, func(c *caConfig) error {
		if len(c.Connections) >= claudeagent.MaxConnections {
			return errConflict(fmt.Sprintf("at most %d connections can be added", claudeagent.MaxConnections))
		}
		if strings.EqualFold(strings.TrimSpace(req.Name), c.Name) {
			return errConflict("the main connection is already called " + c.Name)
		}
		id := claudeagent.Slug(req.Name, "conn")
		if len(id) > 20 {
			id = strings.Trim(id[:20], "-")
		}
		for base, n := id, 2; c.conn(id) != nil; n++ {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		uid := claudeagent.FirstConnUID
		for _, o := range c.Connections {
			if o.UID >= uid {
				uid = o.UID + 1
			}
			if strings.EqualFold(o.Name, strings.TrimSpace(req.Name)) {
				return errConflict("a connection called " + o.Name + " already exists")
			}
		}
		conn, err := claudeagent.NormalizeConnection(claudeagent.Connection{
			ID: id, Name: strings.TrimSpace(req.Name), Provider: req.Provider, PermissionMode: req.PermissionMode, UID: uid, Containers: grants,
		})
		if err != nil {
			return errBadRequest(err.Error())
		}
		cn = caConn{Connection: conn, State: caConnInstalling}
		c.Connections = append(c.Connections, cn)
		return nil
	})
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	s.audit(r, clusterID, p.User.ID, "claude_agent.connection_add", "ok", cn.ID)
	s.caConnStart(clusterID, cn.ID, func(ctx context.Context) error {
		rpc, ok := s.caRPC()
		if !ok {
			return errors.New("this node's agent cannot run the AI agent; update No-dal")
		}
		s.caLog(ctx, clusterID, "connection %s: installing %s for its own user", cn.ID, claudeagent.ProviderLabel(cn.Provider))
		if err := rpc.ClaudeAgent(ctx, "conn-setup", claudeagent.Request{WorkloadID: base.WorkloadID, Conn: &cn.Connection}, nil); err != nil {
			return err
		}
		return s.caApplyConn(ctx, clusterID, caActor, cn.ID)
	})
	writeJSON(w, http.StatusAccepted, map[string]any{"id": cn.ID, "state": cn.State})
}

func (s *Server) putClaudeConn(w http.ResponseWriter, r *http.Request) {
	p, ok := s.caRequire(w, r)
	if !ok {
		return
	}
	var req caConnBody
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request")
		return
	}
	ctx := r.Context()
	clusterID := p.User.ClusterID
	id := r.PathValue("id")
	base, err := s.caLoad(ctx, clusterID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	grants, err := s.caConnGrants(ctx, clusterID, base.WorkloadID, req.Containers)
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	_, err = s.caUpdate(ctx, clusterID, p.User.ID, func(c *caConfig) error {
		cn := c.conn(id)
		if cn == nil {
			return errNotFound("connection " + id + " was not found")
		}
		if cn.State == caConnInstalling || cn.State == caConnRemoving {
			return errConflict("the connection is " + cn.State + "; wait for it to finish")
		}
		next := cn.Connection
		if req.Provider != "" && req.Provider != firstNonEmptyStr(cn.Provider, claudeagent.ProviderClaude) {
			return errBadRequest("a connection's assistant cannot change; add a new connection for another one")
		}
		next.Name, next.PermissionMode, next.Containers = strings.TrimSpace(req.Name), req.PermissionMode, grants
		clean, err := claudeagent.NormalizeConnection(next)
		if err != nil {
			return errBadRequest(err.Error())
		}
		cn.Connection, cn.State, cn.Error = clean, caConnApplying, ""
		return nil
	})
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	if !s.caConnStart(clusterID, id, func(ctx context.Context) error { return s.caApplyConn(ctx, clusterID, p.User.ID, id) }) {
		writeErr(w, http.StatusConflict, "the connection is busy; wait for it to finish")
		return
	}
	s.audit(r, clusterID, p.User.ID, "claude_agent.connection_update", "ok", id)
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "state": caConnApplying})
}

// caApplyConn mounts a connection's container folders into the agent's
// container (restarting it when the mounts change), then writes the
// connection's settings and restarts its filter filesystem and Remote
// Control. When the container does not come back, the previous folders
// are put back.
func (s *Server) caApplyConn(ctx context.Context, clusterID, by, id string) error {
	s.claudeAgent.apply.Lock()
	defer s.claudeAgent.apply.Unlock()
	c, err := s.caLoad(ctx, clusterID)
	if err != nil {
		return err
	}
	cn := c.conn(id)
	if cn == nil {
		return errors.New("the connection was removed")
	}
	rpc, ok := s.caRPC()
	if !ok {
		return errors.New("this node's agent cannot run the AI agent; update No-dal")
	}
	var sources []claudeagent.CTSource
	for _, g := range cn.Containers {
		for _, f := range g.Folders {
			sources = append(sources, claudeagent.CTSource{ContainerID: g.ID, Folder: f})
		}
	}
	var found []claudeagent.CTMount
	if len(sources) > 0 {
		if err := rpc.ClaudeAgent(ctx, "ct-resolve", claudeagent.Request{WorkloadID: c.WorkloadID, Sources: sources}, &found); err != nil {
			return err
		}
	}
	grant := map[string]claudeagent.ContainerGrant{}
	for _, g := range cn.Containers {
		grant[g.ID] = g
	}
	next := make([]caConnApplied, 0, len(found))
	for _, m := range found {
		g := grant[m.ContainerID]
		next = append(next, caConnApplied{ContainerID: m.ContainerID, Folder: m.Folder, Sub: m.Sub, Source: m.Source,
			Target: claudeagent.StagePath(id, g, m.Folder, m.Sub)})
	}
	prev := cn.Applied
	mounts := append(caGameMounts(c.Applied), caConnMounts(c.Connections, id, next)...)
	restarted, err := s.caSetMounts(ctx, clusterID, c.WorkloadID, mounts)
	if err != nil {
		if restarted {
			back := append(caGameMounts(c.Applied), caConnMounts(c.Connections, id, prev)...)
			_, _ = s.caSetMounts(ctx, clusterID, c.WorkloadID, back)
			return fmt.Errorf("the agent's container did not start with the new folders, so the previous ones were put back: %v", err)
		}
		return err
	}
	if restarted {
		s.caLog(ctx, clusterID, "connection %s: the agent's container restarted to mount its folders", id)
	}
	if _, err := s.caUpdate(ctx, clusterID, by, func(cc *caConfig) error {
		if x := cc.conn(id); x != nil {
			x.Applied = next
		}
		return nil
	}); err != nil {
		return err
	}
	token, err := s.caConnToken(ctx, clusterID, id)
	if err != nil {
		return err
	}
	conn := cn.Connection
	if err := rpc.ClaudeAgent(ctx, "conn-apply", claudeagent.Request{
		WorkloadID: c.WorkloadID, Conn: &conn, APIURL: s.caAPIURL(ctx, clusterID, c.WorkloadID), APIToken: token,
	}, nil); err != nil {
		return err
	}
	_, err = s.caUpdate(ctx, clusterID, by, func(cc *caConfig) error {
		if x := cc.conn(id); x != nil {
			x.State, x.Error = caStateReady, ""
		}
		return nil
	})
	s.caLog(ctx, clusterID, "connection %s is ready", id)
	return err
}

// caConnToken makes a new API token for a connection; only its hash is
// kept.
func (s *Server) caConnToken(ctx context.Context, clusterID, id string) (string, error) {
	token, err := secutil.RandomHex(24)
	if err != nil {
		return "", err
	}
	token = caTokenPrefix + token
	_, err = s.caUpdate(ctx, clusterID, caActor, func(c *caConfig) error {
		cn := c.conn(id)
		if cn == nil {
			return errors.New("the connection was removed")
		}
		cn.TokenHash = secutil.HashSHA256(token)
		return nil
	})
	return token, err
}

func (s *Server) caConnReady(w http.ResponseWriter, r *http.Request, clusterID string) (caConfig, *caConn, claudeAgentRPC, bool) {
	c, rpc, ok := s.caReady(w, r, clusterID)
	if !ok {
		return c, nil, nil, false
	}
	cn := c.conn(r.PathValue("id"))
	if cn == nil {
		writeErr(w, http.StatusNotFound, "connection "+r.PathValue("id")+" was not found")
		return c, nil, nil, false
	}
	if cn.State == caConnInstalling || cn.State == caConnRemoving {
		writeErr(w, http.StatusConflict, "the connection is "+cn.State+"; wait for it to finish")
		return c, nil, nil, false
	}
	return c, cn, rpc, true
}

func (s *Server) claudeConnLogin(w http.ResponseWriter, r *http.Request) {
	p, ok := s.caRequire(w, r)
	if !ok {
		return
	}
	c, cn, rpc, ok := s.caConnReady(w, r, p.User.ClusterID)
	if !ok {
		return
	}
	var req struct {
		Action string `json:"action"`
		Code   string `json:"code"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request")
		return
	}
	areq := claudeagent.Request{WorkloadID: c.WorkloadID, Conn: &claudeagent.Connection{ID: cn.ID, Provider: cn.Provider}}
	var st claudeagent.Status
	var err error
	switch req.Action {
	case "start":
		err = rpc.ClaudeAgent(r.Context(), "conn-login-start", areq, &st)
	case "code":
		// Codex is approved on its own device page: nothing comes back.
		// The agent checks the other providers' codes.
		if cn.Provider != claudeagent.ProviderCodex && strings.TrimSpace(req.Code) == "" {
			writeErr(w, http.StatusBadRequest, "paste the code from the sign-in page")
			return
		}
		areq.Code = req.Code
		if err = rpc.ClaudeAgent(r.Context(), "conn-login-code", areq, &st); err == nil {
			s.audit(r, p.User.ClusterID, p.User.ID, "claude_agent.connection_login", "ok", cn.ID+" "+st.Account)
		}
	case "logout":
		if err = rpc.ClaudeAgent(r.Context(), "conn-logout", areq, &st); err == nil {
			s.audit(r, p.User.ClusterID, p.User.ID, "claude_agent.connection_logout", "ok", cn.ID)
		}
	default:
		writeErr(w, http.StatusBadRequest, "action must be start, code or logout")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) restartClaudeConn(w http.ResponseWriter, r *http.Request) {
	p, ok := s.caRequire(w, r)
	if !ok {
		return
	}
	c, cn, rpc, ok := s.caConnReady(w, r, p.User.ClusterID)
	if !ok {
		return
	}
	var st claudeagent.Status
	if err := rpc.ClaudeAgent(r.Context(), "conn-restart", claudeagent.Request{WorkloadID: c.WorkloadID, Conn: &claudeagent.Connection{ID: cn.ID, Provider: cn.Provider}}, &st); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.audit(r, p.User.ClusterID, p.User.ID, "claude_agent.connection_restart", "ok", cn.ID)
	writeJSON(w, http.StatusOK, st)
}

// removeClaudeConn takes a connection's folders out of the agent's
// container (restarting it), then deletes the connection's user, sign-in
// and settings. The granted containers' files are not touched.
func (s *Server) removeClaudeConn(w http.ResponseWriter, r *http.Request) {
	p, ok := s.caRequire(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(r.Header.Get(confirmHeader)) != caConnRemoveConfirm {
		writeErr(w, http.StatusPreconditionRequired, "removing a connection deletes its Claude sign-in and restarts the agent's container; send X-Nodal-Confirm: "+caConnRemoveConfirm)
		return
	}
	ctx := r.Context()
	clusterID := p.User.ClusterID
	id := r.PathValue("id")
	c, err := s.caUpdate(ctx, clusterID, p.User.ID, func(c *caConfig) error {
		cn := c.conn(id)
		if cn == nil {
			return errNotFound("connection " + id + " was not found")
		}
		cn.State, cn.Error = caConnRemoving, ""
		return nil
	})
	if err != nil {
		writeErr(w, statusFor(err), err.Error())
		return
	}
	job := func(ctx context.Context) error {
		s.claudeAgent.apply.Lock()
		defer s.claudeAgent.apply.Unlock()
		c, err := s.caLoad(ctx, clusterID)
		if err != nil {
			return err
		}
		if cn := c.conn(id); cn != nil && c.WorkloadID != "" {
			if len(cn.Applied) > 0 {
				mounts := append(caGameMounts(c.Applied), caConnMounts(c.Connections, id, nil)...)
				if _, err := s.caSetMounts(ctx, clusterID, c.WorkloadID, mounts); err != nil {
					return err
				}
				_, _ = s.caUpdate(ctx, clusterID, caActor, func(cc *caConfig) error {
					if x := cc.conn(id); x != nil {
						x.Applied = nil
					}
					return nil
				})
			}
			if rpc, ok := s.caRPC(); ok && s.caRunning(ctx, clusterID, c.WorkloadID) {
				if err := rpc.ClaudeAgent(ctx, "conn-remove", claudeagent.Request{WorkloadID: c.WorkloadID, Conn: &claudeagent.Connection{ID: id}}, nil); err != nil {
					return err
				}
			}
		}
		_, err = s.caUpdate(ctx, clusterID, caActor, func(cc *caConfig) error {
			out := cc.Connections[:0]
			for _, x := range cc.Connections {
				if x.ID != id {
					out = append(out, x)
				}
			}
			cc.Connections = out
			return nil
		})
		s.caLog(ctx, clusterID, "connection %s was removed", id)
		return err
	}
	if !s.caConnStart(clusterID, id, job) {
		writeErr(w, http.StatusConflict, "the connection is busy; wait for it to finish")
		return
	}
	s.audit(r, clusterID, p.User.ID, "claude_agent.connection_remove", "ok", id+" "+c.WorkloadID)
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "state": caConnRemoving})
}

// ---- the connection's own API (ndl) --------------------------------------

// caAgentConn checks a bearer token that belongs to a connection.
func (s *Server) caAgentConn(w http.ResponseWriter, r *http.Request) (string, caConfig, *caConn, bool) {
	clusterID, c, cn, ok := s.caAgentAuthAny(w, r)
	if !ok {
		return "", c, nil, false
	}
	if cn == nil {
		writeErr(w, http.StatusForbidden, "no containers are shared with the main connection")
		return "", c, nil, false
	}
	return clusterID, c, cn, true
}

// caAgentAuthAny checks the bearer token ndl sends: the main connection's
// (cn is nil) or a connection's.
func (s *Server) caAgentAuthAny(w http.ResponseWriter, r *http.Request) (string, caConfig, *caConn, bool) {
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if !strings.HasPrefix(token, caTokenPrefix) {
		writeErr(w, http.StatusUnauthorized, "agent token required")
		return "", caConfig{}, nil, false
	}
	// A database that is down (restarting for an update) is not a bad
	// token: say so, so the agent retries instead of reporting its token.
	cluster, err := s.Store.GetCluster(r.Context())
	if err != nil {
		caUnavailable(w)
		return "", caConfig{}, nil, false
	}
	if cluster == nil {
		writeErr(w, http.StatusUnauthorized, "agent token is not valid")
		return "", caConfig{}, nil, false
	}
	c, err := s.caLoad(r.Context(), cluster.ID)
	if err != nil {
		caUnavailable(w)
		return "", caConfig{}, nil, false
	}
	if !s.caEnabled(r.Context(), cluster.ID) {
		writeErr(w, http.StatusUnauthorized, "agent token is not valid")
		return "", caConfig{}, nil, false
	}
	hash := []byte(secutil.HashSHA256(token))
	if c.TokenHash != "" && subtle.ConstantTimeCompare([]byte(c.TokenHash), hash) == 1 {
		return cluster.ID, c, nil, true
	}
	for i := range c.Connections {
		cn := &c.Connections[i]
		if cn.TokenHash != "" && subtle.ConstantTimeCompare([]byte(cn.TokenHash), hash) == 1 {
			return cluster.ID, c, cn, true
		}
	}
	writeErr(w, http.StatusUnauthorized, "agent token is not valid")
	return "", caConfig{}, nil, false
}

func (s *Server) caAgentContainers(w http.ResponseWriter, r *http.Request) {
	_, _, cn, ok := s.caAgentAuthAny(w, r)
	if !ok {
		return
	}
	items := []map[string]any{}
	if cn != nil {
		for _, g := range cn.Containers {
			folders := make([]map[string]any, 0, len(g.Folders))
			for _, f := range g.Folders {
				cp, _ := claudeagent.ContainerPath(cn.ID, g, claudeagent.ViewPath(cn.ID, g, f))
				folders = append(folders, map[string]any{"path": claudeagent.ViewPath(cn.ID, g, f), "container_path": cp, "write": true})
			}
			items = append(items, map[string]any{"container": g.Slug, "name": g.Name, "folders": folders, "shell": g.Shell, "hidden": claudeagent.HiddenRule})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"containers": items})
}

func (s *Server) caAgentExec(w http.ResponseWriter, r *http.Request) {
	clusterID, c, cn, ok := s.caAgentConn(w, r)
	if !ok {
		return
	}
	name := r.PathValue("container")
	var g *claudeagent.ContainerGrant
	for i := range cn.Containers {
		if cn.Containers[i].Slug == name || cn.Containers[i].ID == name {
			g = &cn.Containers[i]
		}
	}
	if g == nil {
		writeErr(w, http.StatusNotFound, "no container "+name+" is shared with this connection; run ndl containers")
		return
	}
	if !g.Shell {
		writeErr(w, http.StatusForbidden, "running commands in "+g.Slug+" is not granted")
		return
	}
	var req struct {
		Command    string `json:"command"`
		Cwd        string `json:"cwd"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Command) == "" {
		writeErr(w, http.StatusBadRequest, "command is required")
		return
	}
	if len(req.Command) > 16000 || strings.ContainsRune(req.Command, 0) {
		writeErr(w, http.StatusBadRequest, "the command is too long")
		return
	}
	if why := claudeagent.SecretCommand(req.Command); why != "" {
		s.audit(r, clusterID, caActor, "claude_agent.exec", "refused", cn.ID+"/"+g.Slug+": "+clipGame(req.Command, 120))
		writeErr(w, http.StatusForbidden, "refused: "+why+". This connection may not read secrets; ask the operator for the value you need")
		return
	}
	cwd, ok := claudeagent.ContainerPath(cn.ID, *g, req.Cwd)
	if !ok {
		cwd = "/"
	}
	rpc, okRPC := s.caRPC()
	if !okRPC {
		writeErr(w, http.StatusBadGateway, "this node's agent cannot run the AI agent; update No-dal")
		return
	}
	var res claudeagent.ExecResult
	err := rpc.ClaudeAgent(r.Context(), "ct-exec", claudeagent.Request{WorkloadID: c.WorkloadID, Exec: &claudeagent.ExecRequest{
		ContainerID: g.ID, Command: req.Command, Cwd: cwd, TimeoutSec: req.TimeoutSec,
	}}, &res)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.audit(r, clusterID, caActor, "claude_agent.exec", "ok", fmt.Sprintf("%s/%s exit %d: %s", cn.ID, g.Slug, res.ExitCode, clipGame(req.Command, 120)))
	writeJSON(w, http.StatusOK, res)
}

// claudeConnPair makes a short-lived code that pairs the ChatGPT app with
// a Codex connection's remote control. Codex marks remote control
// experimental and OpenAI does not support it on Linux hosts yet.
func (s *Server) claudeConnPair(w http.ResponseWriter, r *http.Request) {
	p, ok := s.caRequire(w, r)
	if !ok {
		return
	}
	c, cn, rpc, ok := s.caConnReady(w, r, p.User.ClusterID)
	if !ok {
		return
	}
	if cn.Provider != claudeagent.ProviderCodex {
		writeErr(w, http.StatusConflict, "only Codex connections are paired with a code; the others are reached from their own app or website")
		return
	}
	var out claudeagent.PairInfo
	if err := rpc.ClaudeAgent(r.Context(), "conn-pair", claudeagent.Request{WorkloadID: c.WorkloadID, Conn: &claudeagent.Connection{ID: cn.ID, Provider: cn.Provider}}, &out); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.audit(r, p.User.ClusterID, p.User.ID, "claude_agent.connection_pair", "ok", cn.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"code": out.Code, "link": out.Link,
		"note": "Experimental: open the ChatGPT app, Codex, and add this computer with the code (or open the link on your phone). The code is short-lived.",
	})
}

// caUnavailable answers an agent call that could not reach the database.
func caUnavailable(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "10")
	writeErr(w, http.StatusServiceUnavailable, "No-dal's database is not reachable right now (it may be restarting for an update); try again shortly")
}
