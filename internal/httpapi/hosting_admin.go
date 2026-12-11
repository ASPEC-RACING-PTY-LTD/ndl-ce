package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
	"github.com/no-dal/ndl-ce/internal/rbac"
)

func badReq(w http.ResponseWriter, format string, args ...any) {
	writeHostingErr(w, hosting.Errf(hosting.CodeInvalidRequest, format, args...))
}

func userActor(p *principal) string { return "user:" + p.User.ID }

// --- overview, meta, settings ---

func (s *Server) hostingOverview(w http.ResponseWriter, r *http.Request) {
	p, err := s.require(w, r, rbac.HostingRead)
	if err != nil {
		return
	}
	ctx := r.Context()
	cid := p.User.ClusterID
	if !s.hostingEnabled(ctx, cid) {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	snap, serr := s.hostingSnapshot(ctx, cid)
	if serr != nil {
		writeErr(w, http.StatusInternalServerError, "capacity could not be read")
		return
	}
	pools := []map[string]any{}
	for _, pl := range snap.Pools {
		v := s.hostingPoolView(snap, pl, nil)
		v["usage"] = snap.PoolUsage(pl)
		pools = append(pools, v)
	}
	nodes := []hosting.NodeUsage{}
	for id := range snap.Nodes {
		nodes = append(nodes, snap.NodeUsage(id))
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Node.Name < nodes[j].Node.Name })
	integs, _ := s.Store.ListHostingIntegrations(ctx, cid)
	active := 0
	for _, in := range integs {
		if in.Status == appdb.HostingIntegrationActive {
			active++
		}
	}
	byStatus := map[string]int{}
	for _, srv := range snap.Servers {
		byStatus[srv.Status]++
	}
	awaiting, _ := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: cid, Statuses: []string{appdb.HostingTaskAwaitingApproval}, Limit: 100})
	running, _ := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: cid, Statuses: []string{appdb.HostingTaskQueued, appdb.HostingTaskRunning}, Limit: 500})
	failedTasks, _ := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: cid, Statuses: []string{appdb.HostingTaskFailed}, Limit: 20})
	deliveries, _ := s.Store.ListHostingDeliveries(ctx, cid, "", 200)
	failing := 0
	for _, d := range deliveries {
		if d.Status == "failed" || (d.Status == "pending" && d.Attempts > 0) {
			failing++
		}
	}
	events, _ := s.Store.ListHostingEvents(ctx, cid, "", "", 15)
	runtime := map[string]any{"ready": true, "hosted_ops": s.hostedOps() != nil}
	if err := s.gameRuntimeReady(ctx); err != nil {
		runtime["ready"] = false
		runtime["reason"] = gameserver.HumanError(err.Error())
	}
	recentFailed := []map[string]any{}
	for _, t := range failedTasks {
		if s.now().Sub(t.UpdatedAt) < 24*time.Hour {
			recentFailed = append(recentFailed, taskView(t))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true, "settings": snap.Settings, "pools": pools, "nodes": nodes,
		"integrations":   map[string]any{"total": len(integs), "active": active},
		"servers":        map[string]any{"total": len(snap.Servers), "by_status": byStatus},
		"tasks":          map[string]any{"awaiting_approval": len(awaiting), "active": len(running), "failed_24h": recentFailed},
		"webhooks":       map[string]any{"failing": failing},
		"recent_events":  eventViews(events),
		"runtime":        runtime,
		"limitations":    hostingLimitations(),
		"generated_at":   s.now().UTC().Format(time.RFC3339),
		"accounting_doc": "Physical is what the node has (RAM never includes swap). Other workloads count by the RAM they use now and hold no CPU (CPU is shared by time); each storage source counts the disk already used on it. Reserved is the host reserve plus each pool's reserve. Allocatable is a pool's share minus its reserve. Committed is the full allocation of every managed server; pending is the part still being provisioned. Remaining is what can still be sold.",
	})
}

func hostingLimitations() []string {
	return []string{
		"Secondary nodes take managed servers once game servers are set up on them (Game Servers > Nodes). Moving a server between nodes is not supported.",
		"Storage pools can hold managed servers' disks when they are directory pools, or ZFS pools on the control node.",
		"Only game servers can be provisioned through integrations; other workload types are not offered yet.",
		"Managed servers run as an unprivileged user without capabilities on an isolated network; a game that needs root inside its container will not start.",
		"Other workloads count by the RAM they use when a pool is saved or a server placed. If they later grow into memory a pool holds, the host can run short; keep a host reserve for that.",
	}
}

func eventViews(events []appdb.HostingEvent) []map[string]any {
	out := []map[string]any{}
	for _, e := range events {
		out = append(out, map[string]any{
			"id": e.ID, "integration_id": e.IntegrationID, "server_id": e.ServerID, "actor": e.Actor, "kind": e.Kind,
			"detail": e.Detail, "created_at": e.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return out
}

func (s *Server) hostingMeta(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHosting(w, r, rbac.HostingRead); !ok {
		return
	}
	scopes := []map[string]string{}
	for _, sc := range hosting.AllScopes {
		scopes = append(scopes, map[string]string{"id": sc, "label": hosting.ScopeLabels[sc]})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scopes": scopes, "default_scopes": defaultHostingScopes(), "events": hosting.AllEvents, "workload_types": []string{workloadGameServer},
		"error_codes": []string{hosting.CodeUnauthorized, hosting.CodePermission, hosting.CodeNotFound, hosting.CodeInvalidRequest, hosting.CodeInvalidConfig,
			hosting.CodeCapacity, hosting.CodeLimitExceeded, hosting.CodeApprovalRequired, hosting.CodeUnsupported, hosting.CodeConflict, hosting.CodeRateLimited, hosting.CodeRuntime, hosting.CodeDisabled},
		"api_base": "/api/hosting/" + hostingAPIVersion, "limitations": hostingLimitations(),
	})
}

func defaultHostingScopes() []string {
	return []string{hosting.ScopeCatalogRead, hosting.ScopeServersRead, hosting.ScopeServersCreate, hosting.ScopeServersPower, hosting.ScopeServersSuspend,
		hosting.ScopeServersResize, hosting.ScopeServersConfig, hosting.ScopeServersInstall, hosting.ScopeServersBackup, hosting.ScopeServersDestroy}
}

func (s *Server) hostingGetSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.hostingSettings(r.Context(), p.User.ClusterID))
}

func (s *Server) hostingPutSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	var in appdb.HostingSettings
	if err := readJSON(r, &in); err != nil {
		badReq(w, "invalid JSON")
		return
	}
	in.HostReserveVCPU = hosting.CPU(in.HostReserveVCPU)
	if in.HostReserveVCPU < 0 || in.HostReserveMemoryMB < 0 || in.HostReserveStorageGB < 0 {
		badReq(w, "reserves cannot be negative")
		return
	}
	if in.TaskTimeoutMinutes < 0 || in.TaskTimeoutMinutes > 360 {
		badReq(w, "the task timeout must be between 1 and 360 minutes")
		return
	}
	if in.AlertCommittedPercent < 0 || in.AlertCommittedPercent > 100 {
		badReq(w, "the alert threshold must be 0-100")
		return
	}
	in.PublicAddress = strings.TrimSpace(in.PublicAddress)
	if in.PublicAddress != "" && !validHostAddr(in.PublicAddress) {
		badReq(w, "the public address must be a host name or IP address")
		return
	}
	in.ClusterID = p.User.ClusterID
	h := s.hostingInit()
	h.mu.Lock()
	defer h.mu.Unlock()
	// A bigger host reserve must still leave room for what pools hold.
	snap, err := s.hostingSnapshot(r.Context(), in.ClusterID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "capacity could not be read")
		return
	}
	snap.Settings = in
	for _, pl := range snap.Pools {
		if herr := snap.ValidatePool(pl); herr != nil {
			writeHostingErr(w, hosting.Errf(herr.Code, "pool %s would no longer fit: %s", pl.Name, herr.Message))
			return
		}
	}
	if err := s.Store.PutHostingSettings(r.Context(), in); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hostingNote(r.Context(), in.ClusterID, "", "", userActor(p), "settings.updated", fmt.Sprintf("host reserve %s vCPU, %s, %d GB", hosting.FmtCPU(in.HostReserveVCPU), hosting.FmtMB(in.HostReserveMemoryMB), in.HostReserveStorageGB))
	writeJSON(w, http.StatusOK, s.hostingSettings(r.Context(), in.ClusterID))
}

var hostNamePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,62}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,62}[A-Za-z0-9])?)*$`)

func validHostAddr(v string) bool {
	return net.ParseIP(v) != nil || (len(v) <= 253 && hostNamePattern.MatchString(v))
}

func (s *Server) hostingNodes(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	snap, err := s.hostingSnapshot(r.Context(), p.User.ClusterID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "capacity could not be read")
		return
	}
	nodes := []hosting.NodeUsage{}
	for id := range snap.Nodes {
		nodes = append(nodes, snap.NodeUsage(id))
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Node.Name < nodes[j].Node.Name })
	writeJSON(w, http.StatusOK, map[string]any{"items": nodes, "host_reserve": snap.HostReserve()})
}

func (s *Server) hostingAdminTemplates(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	// Every game template is offered to every integration; providers pick
	// what they sell.
	items := []map[string]any{}
	for _, t := range s.hostingTemplates(r.Context(), p.User.ClusterID) {
		items = append(items, hostingTemplateView(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// --- integrations ---

type integrationInput struct {
	Name string `json:"name"`
	appdb.HostingIntegrationSpec
}

var consoleWord = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

func (s *Server) normalizeIntegration(ctx context.Context, clusterID string, in *integrationInput) *hosting.Error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		return hosting.Errf(hosting.CodeInvalidRequest, "the integration needs a name of up to 80 characters")
	}
	sp := &in.HostingIntegrationSpec
	sp.MaxVCPU = hosting.CPU(sp.MaxVCPU)
	if sp.MaxServers < 0 || sp.MaxVCPU < 0 || sp.MaxMemoryMB < 0 || sp.MaxStorageGB < 0 {
		return hosting.Errf(hosting.CodeInvalidRequest, "limits cannot be negative")
	}
	if sp.RateLimitPerMinute < 0 || sp.RateLimitPerMinute > 10000 {
		return hosting.Errf(hosting.CodeInvalidRequest, "the rate limit must be 0-10000 requests a minute (0 uses the default of %d)", hosting.DefaultRateLimit)
	}
	switch sp.OnCapacityShortage {
	case "":
		sp.OnCapacityShortage = "reject"
	case "reject", "queue":
	default:
		return hosting.Errf(hosting.CodeInvalidRequest, "on_capacity_shortage must be reject or queue")
	}
	if len(sp.WorkloadTypes) == 0 {
		sp.WorkloadTypes = []string{workloadGameServer}
	}
	for _, wt := range sp.WorkloadTypes {
		if wt != workloadGameServer {
			return hosting.Errf(hosting.CodeUnsupported, "workload type %q is not supported; only game_server can be provisioned", wt)
		}
	}
	perms, err := hosting.NormalizeScopes(sp.Permissions)
	if err != nil {
		return hosting.Errf(hosting.CodeInvalidRequest, "%s", err.Error())
	}
	if sp.Permissions == nil {
		perms = defaultHostingScopes()
	}
	sp.Permissions = perms
	ips, err := hosting.NormalizeIPs(sp.AllowedIPs)
	if err != nil {
		return hosting.Errf(hosting.CodeInvalidRequest, "%s", err.Error())
	}
	sp.AllowedIPs = ips
	words := []string{}
	for _, c := range sp.ConsoleCommands {
		c = strings.ToLower(strings.TrimSpace(c))
		if c == "" {
			continue
		}
		if !consoleWord.MatchString(c) {
			return hosting.Errf(hosting.CodeInvalidRequest, "console command %q must be a single word", c)
		}
		if !slices.Contains(words, c) {
			words = append(words, c)
		}
	}
	sp.ConsoleCommands = words
	pools, _ := s.Store.ListHostingPools(ctx, clusterID)
	known := map[string]bool{}
	for _, p := range pools {
		known[p.ID] = true
	}
	sp.PoolIDs = dedupe(sp.PoolIDs)
	for _, id := range sp.PoolIDs {
		if !known[id] {
			return hosting.Errf(hosting.CodeInvalidRequest, "pool %s does not exist", id)
		}
	}
	sp.Description = strings.TrimSpace(sp.Description)
	sp.Contact = strings.TrimSpace(sp.Contact)
	return nil
}

func dedupe(in []string) []string {
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (s *Server) integrationView(ctx context.Context, in appdb.HostingIntegration, snap *hosting.Snapshot) map[string]any {
	var used hosting.Resources
	count := 0
	if snap != nil {
		for _, srv := range snap.Servers {
			if srv.IntegrationID == in.ID {
				used = used.Plus(hosting.ServerResources(srv))
				count++
			}
		}
	}
	creds, _ := s.Store.ListHostingCredentials(ctx, in.ClusterID, in.ID)
	activeKeys := 0
	now := s.now()
	for _, c := range creds {
		if c.RevokedAt == nil && (c.ExpiresAt == nil || now.Before(*c.ExpiresAt)) {
			activeKeys++
		}
	}
	return map[string]any{
		"id": in.ID, "name": in.Name, "status": in.Status, "spec": in.Spec, "created_by": in.CreatedBy,
		"created_at": in.CreatedAt.UTC().Format(time.RFC3339), "updated_at": in.UpdatedAt.UTC().Format(time.RFC3339),
		"usage": map[string]any{"servers": count, "committed": used}, "active_keys": activeKeys,
	}
}

func (s *Server) hostingListIntegrations(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	integs, err := s.Store.ListHostingIntegrations(r.Context(), p.User.ClusterID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	snap, _ := s.hostingSnapshot(r.Context(), p.User.ClusterID)
	items := []map[string]any{}
	for _, in := range integs {
		items = append(items, s.integrationView(r.Context(), in, snap))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) loadIntegration(w http.ResponseWriter, r *http.Request, p *principal) (*appdb.HostingIntegration, bool) {
	in, err := s.Store.GetHostingIntegration(r.Context(), p.User.ClusterID, r.PathValue("id"))
	if err != nil || in == nil {
		writeErr(w, http.StatusNotFound, "integration not found")
		return nil, false
	}
	return in, true
}

func (s *Server) hostingCreateIntegration(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	var in integrationInput
	if err := readJSON(r, &in); err != nil {
		badReq(w, "invalid JSON")
		return
	}
	if herr := s.normalizeIntegration(r.Context(), p.User.ClusterID, &in); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	row := appdb.HostingIntegration{
		ID: newHostingID("int_"), ClusterID: p.User.ClusterID, Name: in.Name, Status: appdb.HostingIntegrationActive,
		Spec: in.HostingIntegrationSpec, CreatedBy: p.User.ID,
	}
	if err := s.Store.CreateHostingIntegration(r.Context(), row); err != nil {
		if errors.Is(err, appdb.ErrHostingDuplicate) {
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "an integration named %s already exists", in.Name))
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hostingNote(r.Context(), row.ClusterID, row.ID, "", userActor(p), "integration.created", row.Name)
	created, _ := s.Store.GetHostingIntegration(r.Context(), row.ClusterID, row.ID)
	writeJSON(w, http.StatusCreated, s.integrationView(r.Context(), *created, nil))
}

func (s *Server) hostingGetIntegration(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	in, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	snap, _ := s.hostingSnapshot(r.Context(), p.User.ClusterID)
	out := s.integrationView(r.Context(), *in, snap)
	creds, _ := s.Store.ListHostingCredentials(r.Context(), in.ClusterID, in.ID)
	out["credentials"] = s.credViews(creds)
	hooks, _ := s.Store.ListHostingWebhooks(r.Context(), in.ClusterID, in.ID)
	out["webhooks"] = webhookViews(hooks)
	events, _ := s.Store.ListHostingEvents(r.Context(), in.ClusterID, in.ID, "", 50)
	out["events"] = eventViews(events)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) hostingUpdateIntegration(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	cur, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	var in integrationInput
	if err := readJSON(r, &in); err != nil {
		badReq(w, "invalid JSON")
		return
	}
	if herr := s.normalizeIntegration(r.Context(), p.User.ClusterID, &in); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	// A pool can only be taken away once the integration has no servers in it.
	h := s.hostingInit()
	h.mu.Lock()
	defer h.mu.Unlock()
	servers, _ := s.Store.ListHostingServers(r.Context(), appdb.HostingServerFilter{ClusterID: cur.ClusterID, IntegrationID: cur.ID})
	for _, srv := range servers {
		if !slices.Contains(in.PoolIDs, srv.PoolID) {
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "the integration still has servers in pool %s; destroy them before removing the pool", srv.PoolID))
			return
		}
	}
	cur.Name, cur.Spec = in.Name, in.HostingIntegrationSpec
	if err := s.Store.UpdateHostingIntegration(r.Context(), *cur); err != nil {
		if errors.Is(err, appdb.ErrHostingDuplicate) {
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "an integration named %s already exists", in.Name))
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hostingNote(r.Context(), cur.ClusterID, cur.ID, "", userActor(p), "integration.updated", cur.Name)
	writeJSON(w, http.StatusOK, s.integrationView(r.Context(), *cur, nil))
}

func (s *Server) hostingSetIntegrationStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	cur, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := readJSON(r, &req); err != nil || (req.Status != appdb.HostingIntegrationActive && req.Status != appdb.HostingIntegrationDisabled) {
		badReq(w, "status must be active or disabled")
		return
	}
	cur.Status = req.Status
	if err := s.Store.UpdateHostingIntegration(r.Context(), *cur); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	kind := "integration.activated"
	if req.Status == appdb.HostingIntegrationDisabled {
		kind = "integration.deactivated"
	}
	s.hostingNote(r.Context(), cur.ClusterID, cur.ID, "", userActor(p), kind, "Servers are not changed")
	writeJSON(w, http.StatusOK, s.integrationView(r.Context(), *cur, nil))
}

func (s *Server) hostingDeleteIntegration(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	cur, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	if err := s.Store.DeleteHostingIntegration(r.Context(), cur.ClusterID, cur.ID); err != nil {
		writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "%s; deactivate it instead to keep its history", err.Error()))
		return
	}
	s.hostingNote(r.Context(), cur.ClusterID, cur.ID, "", userActor(p), "integration.deleted", cur.Name)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": cur.ID})
}

// --- credentials ---

func (s *Server) credViews(creds []appdb.HostingCredential) []map[string]any {
	out := []map[string]any{}
	now := s.now()
	for _, c := range creds {
		state := "active"
		switch {
		case c.RevokedAt != nil:
			state = "revoked"
		case c.ExpiresAt != nil && !now.Before(*c.ExpiresAt):
			state = "expired"
		}
		v := map[string]any{
			"id": c.ID, "name": c.Name, "key": hosting.MaskKey(c.Prefix), "scopes": c.Scopes, "state": state,
			"created_at": c.CreatedAt.UTC().Format(time.RFC3339), "last_used_ip": c.LastUsedIP,
		}
		for k, t := range map[string]*time.Time{"expires_at": c.ExpiresAt, "revoked_at": c.RevokedAt, "last_used_at": c.LastUsedAt} {
			if t != nil {
				v[k] = t.UTC().Format(time.RFC3339)
			}
		}
		out = append(out, v)
	}
	return out
}

func (s *Server) hostingListCredentials(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	in, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	creds, _ := s.Store.ListHostingCredentials(r.Context(), in.ClusterID, in.ID)
	writeJSON(w, http.StatusOK, map[string]any{"items": s.credViews(creds)})
}

func (s *Server) issueHostingKey(ctx context.Context, in appdb.HostingIntegration, name string, scopes []string, expires *time.Time, actor string) (*appdb.HostingCredential, string, error) {
	full, prefix, hash, err := hosting.NewKey()
	if err != nil {
		return nil, "", err
	}
	c := appdb.HostingCredential{
		ID: newHostingID("key_"), ClusterID: in.ClusterID, IntegrationID: in.ID, Name: name, Prefix: prefix, SecretHash: hash,
		Scopes: scopes, ExpiresAt: expires, CreatedBy: actor, CreatedAt: s.now(),
	}
	if err := s.Store.CreateHostingCredential(ctx, c); err != nil {
		return nil, "", err
	}
	return &c, full, nil
}

func (s *Server) hostingCreateCredential(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingCredentials)
	if !ok {
		return
	}
	in, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	var req struct {
		Name          string   `json:"name"`
		Scopes        []string `json:"scopes"`
		ExpiresInDays int      `json:"expires_in_days"`
	}
	if err := readJSON(r, &req); err != nil {
		badReq(w, "invalid JSON")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 80 {
		badReq(w, "the key needs a name of up to 80 characters")
		return
	}
	scopes, err := hosting.NormalizeScopes(req.Scopes)
	if err != nil {
		badReq(w, "%s", err.Error())
		return
	}
	for _, sc := range scopes {
		if !slices.Contains(in.Spec.Permissions, sc) {
			badReq(w, "the integration itself does not have %s", sc)
			return
		}
	}
	if req.ExpiresInDays < 0 || req.ExpiresInDays > 3650 {
		badReq(w, "expiry must be 0 (never) to 3650 days")
		return
	}
	var exp *time.Time
	if req.ExpiresInDays > 0 {
		t := s.now().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		exp = &t
	}
	c, full, err := s.issueHostingKey(r.Context(), *in, req.Name, scopes, exp, p.User.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "the key could not be created")
		return
	}
	s.hostingNote(r.Context(), in.ClusterID, in.ID, "", userActor(p), "credential.created", c.Name+" ("+hosting.MaskKey(c.Prefix)+")")
	writeJSON(w, http.StatusCreated, map[string]any{
		"credential": s.credViews([]appdb.HostingCredential{*c})[0], "key": full,
		"notice": "This is the only time the key is shown. Store it in the hosting platform's secret store.",
	})
}

func (s *Server) loadCredential(w http.ResponseWriter, r *http.Request, p *principal) (*appdb.HostingCredential, *appdb.HostingIntegration, bool) {
	creds, _ := s.Store.ListHostingCredentials(r.Context(), p.User.ClusterID, "")
	for i := range creds {
		if creds[i].ID == r.PathValue("cid") {
			in, _ := s.Store.GetHostingIntegration(r.Context(), p.User.ClusterID, creds[i].IntegrationID)
			if in == nil {
				break
			}
			return &creds[i], in, true
		}
	}
	writeErr(w, http.StatusNotFound, "key not found")
	return nil, nil, false
}

// hostingRotateCredential issues a replacement key with the same name and
// scopes. The old key keeps working for the grace period, so the platform
// can switch without a gap; servers are never affected.
func (s *Server) hostingRotateCredential(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingCredentials)
	if !ok {
		return
	}
	old, in, ok := s.loadCredential(w, r, p)
	if !ok {
		return
	}
	if old.RevokedAt != nil {
		badReq(w, "a revoked key cannot be rotated; create a new one")
		return
	}
	var req struct {
		GraceMinutes  int `json:"grace_minutes"`
		ExpiresInDays int `json:"expires_in_days"`
	}
	_ = readJSON(r, &req)
	if req.GraceMinutes < 0 || req.GraceMinutes > 30*24*60 || req.ExpiresInDays < 0 || req.ExpiresInDays > 3650 {
		badReq(w, "grace must be 0-43200 minutes and expiry 0-3650 days")
		return
	}
	var exp *time.Time
	if req.ExpiresInDays > 0 {
		t := s.now().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		exp = &t
	}
	c, full, err := s.issueHostingKey(r.Context(), *in, old.Name, old.Scopes, exp, p.User.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "the key could not be created")
		return
	}
	now := s.now()
	if req.GraceMinutes == 0 {
		old.RevokedAt = &now
	} else {
		until := now.Add(time.Duration(req.GraceMinutes) * time.Minute)
		if old.ExpiresAt == nil || old.ExpiresAt.After(until) {
			old.ExpiresAt = &until
		}
	}
	_ = s.Store.UpdateHostingCredential(r.Context(), *old)
	s.hostingNote(r.Context(), in.ClusterID, in.ID, "", userActor(p), "credential.rotated", fmt.Sprintf("%s replaced by %s (old key works for %d more minutes)", hosting.MaskKey(old.Prefix), hosting.MaskKey(c.Prefix), req.GraceMinutes))
	writeJSON(w, http.StatusCreated, map[string]any{
		"credential": s.credViews([]appdb.HostingCredential{*c})[0], "key": full, "previous": s.credViews([]appdb.HostingCredential{*old})[0],
		"notice": "This is the only time the new key is shown.",
	})
}

func (s *Server) hostingRevokeCredential(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingCredentials)
	if !ok {
		return
	}
	c, in, ok := s.loadCredential(w, r, p)
	if !ok {
		return
	}
	if c.RevokedAt == nil {
		now := s.now()
		c.RevokedAt = &now
		if err := s.Store.UpdateHostingCredential(r.Context(), *c); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.hostingNote(r.Context(), in.ClusterID, in.ID, "", userActor(p), "credential.revoked", hosting.MaskKey(c.Prefix)+"; servers are not affected")
		s.hostingEmit(r.Context(), in.ClusterID, in.ID, hosting.EventCredentialRevoked, map[string]any{"credential_id": c.ID, "name": c.Name})
	}
	writeJSON(w, http.StatusOK, s.credViews([]appdb.HostingCredential{*c})[0])
}

// --- webhooks ---

func webhookViews(hooks []appdb.HostingWebhook) []map[string]any {
	out := []map[string]any{}
	for _, h := range hooks {
		out = append(out, map[string]any{
			"id": h.ID, "integration_id": h.IntegrationID, "url": h.URL, "events": nonNil(h.Events), "active": h.Active,
			"created_at": h.CreatedAt.UTC().Format(time.RFC3339), "updated_at": h.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
	return out
}

func (s *Server) hostingListWebhooks(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	in, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	hooks, _ := s.Store.ListHostingWebhooks(r.Context(), in.ClusterID, in.ID)
	writeJSON(w, http.StatusOK, map[string]any{"items": webhookViews(hooks)})
}

func newWebhookSecret() (string, error) {
	_, _, _, err := hosting.NewKey()
	if err != nil {
		return "", err
	}
	full, _, _, err := hosting.NewKey()
	if err != nil {
		return "", err
	}
	_, secret, _ := hosting.SplitKey(full)
	return "whsec_" + secret, nil
}

func (s *Server) checkWebhookURL(ctx context.Context, clusterID, raw string) (string, *hosting.Error) {
	allow := s.hostingSettings(ctx, clusterID).WebhookAllowPrivate
	u, err := hosting.ValidateWebhookURL(raw, allow)
	if err != nil {
		return "", hosting.Errf(hosting.CodeInvalidRequest, "%s", err.Error())
	}
	if !allow {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		addrs, err := net.DefaultResolver.LookupIPAddr(rctx, u.Hostname())
		if err == nil {
			for _, a := range addrs {
				if hosting.PrivateIP(a.IP) {
					return "", hosting.Errf(hosting.CodeInvalidRequest, "the webhook host resolves to a private or reserved address")
				}
			}
		}
	}
	return u.String(), nil
}

func (s *Server) hostingCreateWebhook(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	in, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	var req struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}
	if err := readJSON(r, &req); err != nil {
		badReq(w, "invalid JSON")
		return
	}
	u, herr := s.checkWebhookURL(r.Context(), in.ClusterID, req.URL)
	if herr != nil {
		writeHostingErr(w, herr)
		return
	}
	events, err := hosting.NormalizeEvents(req.Events)
	if err != nil {
		badReq(w, "%s", err.Error())
		return
	}
	secret, err := newWebhookSecret()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "the secret could not be created")
		return
	}
	hook := appdb.HostingWebhook{ID: newHostingID("whk_"), ClusterID: in.ClusterID, IntegrationID: in.ID, URL: u, Events: events, Active: true}
	sealed, err := s.cfSealer().Seal(hostingHookAAD(hook.ClusterID, hook.ID), secret)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "the secret could not be stored")
		return
	}
	hook.SecretSealed = sealed
	if err := s.Store.CreateHostingWebhook(r.Context(), hook); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hostingNote(r.Context(), in.ClusterID, in.ID, "", userActor(p), "webhook.created", u)
	writeJSON(w, http.StatusCreated, map[string]any{"webhook": webhookViews([]appdb.HostingWebhook{hook})[0], "secret": secret,
		"notice": "This is the only time the signing secret is shown."})
}

func (s *Server) loadWebhook(w http.ResponseWriter, r *http.Request, p *principal) (*appdb.HostingWebhook, bool) {
	hook, _ := s.Store.GetHostingWebhook(r.Context(), p.User.ClusterID, r.PathValue("wid"))
	if hook == nil {
		writeErr(w, http.StatusNotFound, "webhook not found")
		return nil, false
	}
	return hook, true
}

func (s *Server) hostingUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	hook, ok := s.loadWebhook(w, r, p)
	if !ok {
		return
	}
	var req struct {
		URL          *string  `json:"url"`
		Events       []string `json:"events"`
		Active       *bool    `json:"active"`
		RotateSecret bool     `json:"rotate_secret"`
	}
	if err := readJSON(r, &req); err != nil {
		badReq(w, "invalid JSON")
		return
	}
	if req.URL != nil {
		u, herr := s.checkWebhookURL(r.Context(), hook.ClusterID, *req.URL)
		if herr != nil {
			writeHostingErr(w, herr)
			return
		}
		hook.URL = u
	}
	if req.Events != nil {
		events, err := hosting.NormalizeEvents(req.Events)
		if err != nil {
			badReq(w, "%s", err.Error())
			return
		}
		hook.Events = events
	}
	if req.Active != nil {
		hook.Active = *req.Active
	}
	out := map[string]any{}
	if req.RotateSecret {
		secret, err := newWebhookSecret()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "the secret could not be created")
			return
		}
		sealed, err := s.cfSealer().Seal(hostingHookAAD(hook.ClusterID, hook.ID), secret)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "the secret could not be stored")
			return
		}
		hook.SecretSealed = sealed
		out["secret"] = secret
		out["notice"] = "This is the only time the new signing secret is shown."
	}
	if err := s.Store.UpdateHostingWebhook(r.Context(), *hook); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hostingNote(r.Context(), hook.ClusterID, hook.IntegrationID, "", userActor(p), "webhook.updated", hook.URL)
	out["webhook"] = webhookViews([]appdb.HostingWebhook{*hook})[0]
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) hostingDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	hook, ok := s.loadWebhook(w, r, p)
	if !ok {
		return
	}
	_ = s.Store.DeleteHostingWebhook(r.Context(), hook.ClusterID, hook.ID)
	s.hostingNote(r.Context(), hook.ClusterID, hook.IntegrationID, "", userActor(p), "webhook.deleted", hook.URL)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": hook.ID})
}

// hostingTestWebhook sends one signed webhook.test event now and reports
// what the endpoint answered.
func (s *Server) hostingTestWebhook(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	hook, ok := s.loadWebhook(w, r, p)
	if !ok {
		return
	}
	eventID := newHostingID("evt_")
	payload, _ := json.Marshal(map[string]any{"id": eventID, "type": hosting.EventTest, "created_at": s.now().UTC().Format(time.RFC3339),
		"integration_id": hook.IntegrationID, "data": map[string]any{"message": "Test delivery from NDL-CE"}})
	d := appdb.HostingDelivery{ID: newHostingID("dlv_"), ClusterID: hook.ClusterID, IntegrationID: hook.IntegrationID, WebhookID: hook.ID,
		EventID: eventID, Event: hosting.EventTest, Payload: payload, Status: "pending", NextAttemptAt: s.now()}
	if err := s.Store.CreateHostingDelivery(r.Context(), d); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	d = s.deliverHostingWebhook(r.Context(), d)
	if d.Status != "delivered" {
		// A test is not retried.
		d.Status = "failed"
		_ = s.Store.UpdateHostingDelivery(r.Context(), d)
	}
	writeJSON(w, http.StatusOK, deliveryView(d))
}

func deliveryView(d appdb.HostingDelivery) map[string]any {
	v := map[string]any{
		"id": d.ID, "integration_id": d.IntegrationID, "webhook_id": d.WebhookID, "event_id": d.EventID, "event": d.Event,
		"status": d.Status, "attempts": d.Attempts, "last_status": d.LastStatus, "last_error": d.LastError,
		"created_at": d.CreatedAt.UTC().Format(time.RFC3339), "next_attempt_at": d.NextAttemptAt.UTC().Format(time.RFC3339),
	}
	if d.DeliveredAt != nil {
		v["delivered_at"] = d.DeliveredAt.UTC().Format(time.RFC3339)
	}
	return v
}

func (s *Server) hostingListDeliveries(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	ds, _ := s.Store.ListHostingDeliveries(r.Context(), p.User.ClusterID, r.URL.Query().Get("integration_id"), 200)
	items := []map[string]any{}
	for _, d := range ds {
		items = append(items, deliveryView(d))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) hostingRetryDelivery(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	ds, _ := s.Store.ListHostingDeliveries(r.Context(), p.User.ClusterID, "", 500)
	for _, d := range ds {
		if d.ID == r.PathValue("did") {
			d.Status, d.NextAttemptAt = "pending", s.now()
			if d.Attempts >= hosting.MaxAttempts {
				d.Attempts = hosting.MaxAttempts - 1
			}
			_ = s.Store.UpdateHostingDelivery(r.Context(), d)
			s.hostingWakeHooks()
			writeJSON(w, http.StatusOK, deliveryView(d))
			return
		}
	}
	writeErr(w, http.StatusNotFound, "delivery not found")
}

// --- pools ---

type poolInput struct {
	Name string `json:"name"`
	appdb.HostingPoolSpec
}

func (s *Server) normalizePool(ctx context.Context, clusterID string, in *poolInput) *hosting.Error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		return hosting.Errf(hosting.CodeInvalidRequest, "the pool needs a name of up to 80 characters")
	}
	if in.Placement == "" {
		in.Placement = "balanced"
	}
	for i := range in.Nodes {
		if in.Nodes[i].Status == "" {
			in.Nodes[i].Status = "active"
		}
		in.Nodes[i].VCPU = hosting.CPU(in.Nodes[i].VCPU)
		in.Nodes[i].NormalizeStorage()
		for _, st := range in.Nodes[i].Storage {
			if st.StorageGB < 0 {
				return hosting.Errf(hosting.CodeInvalidRequest, "storage cannot be negative")
			}
		}
	}
	in.MinVCPU, in.MaxVCPU, in.ReserveVCPU = hosting.CPU(in.MinVCPU), hosting.CPU(in.MaxVCPU), hosting.CPU(in.ReserveVCPU)
	in.PreferredNodes = dedupe(in.PreferredNodes)
	in.PublicAddress = strings.TrimSpace(in.PublicAddress)
	if in.PublicAddress != "" && !validHostAddr(in.PublicAddress) {
		return hosting.Errf(hosting.CodeInvalidRequest, "the public address must be a host name or IP address")
	}
	if in.BackupsPerServer > 100 {
		return hosting.Errf(hosting.CodeInvalidRequest, "at most 100 backups per server")
	}
	return nil
}

func (s *Server) hostingListPools(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	snap, err := s.hostingSnapshot(r.Context(), p.User.ClusterID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "capacity could not be read")
		return
	}
	items := []map[string]any{}
	for _, pl := range snap.Pools {
		items = append(items, s.adminPoolView(snap, pl))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) adminPoolView(snap *hosting.Snapshot, pl appdb.HostingPool) map[string]any {
	nodes := []map[string]any{}
	for _, pn := range pl.Spec.Nodes {
		n := snap.Nodes[pn.NodeID]
		var onNode hosting.Resources
		count := 0
		for _, srv := range snap.Servers {
			if srv.PoolID == pl.ID && srv.NodeID == pn.NodeID {
				onNode = onNode.Plus(hosting.ServerResources(srv))
				count++
			}
		}
		storage := []map[string]any{}
		for _, st := range pn.Sources() {
			src, _ := n.Source(st.Source)
			storage = append(storage, map[string]any{
				"source": appdb.HostingStorageSource(st.Source), "name": firstNonEmptyStr(src.Name, st.Source), "kind": src.Kind,
				"allocated_gb": st.StorageGB, "committed_gb": snap.CommittedGB(pl.ID, pn.NodeID, st.Source),
			})
		}
		nodes = append(nodes, map[string]any{
			"node_id": pn.NodeID, "name": firstNonEmptyStr(n.Name, pn.NodeID), "status": pn.Status,
			"allocated": hosting.Resources{VCPU: pn.VCPU, MemoryMB: pn.MemoryMB, StorageGB: pn.StorageGB},
			"committed": onNode, "servers": count, "eligible": n.GameCapable, "reason": n.Reason, "storage": storage,
		})
	}
	return map[string]any{
		"id": pl.ID, "name": pl.Name, "spec": pl.Spec, "usage": snap.PoolUsage(pl), "nodes": nodes,
		"created_at": pl.CreatedAt.UTC().Format(time.RFC3339), "updated_at": pl.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func (s *Server) hostingGetPool(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	snap, err := s.hostingSnapshot(r.Context(), p.User.ClusterID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "capacity could not be read")
		return
	}
	for _, pl := range snap.Pools {
		if pl.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, s.adminPoolView(snap, pl))
			return
		}
	}
	writeErr(w, http.StatusNotFound, "pool not found")
}

func (s *Server) savePool(w http.ResponseWriter, r *http.Request, p *principal, id string) {
	var in poolInput
	if err := readJSON(r, &in); err != nil {
		badReq(w, "invalid JSON")
		return
	}
	cid := p.User.ClusterID
	if herr := s.normalizePool(r.Context(), cid, &in); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	h := s.hostingInit()
	h.mu.Lock()
	defer h.mu.Unlock()
	pool := appdb.HostingPool{ID: id, ClusterID: cid, Name: in.Name, Spec: in.HostingPoolSpec}
	create := id == ""
	if create {
		pool.ID = newHostingID("pool_")
	} else if cur, _ := s.Store.GetHostingPool(r.Context(), cid, id); cur == nil {
		writeErr(w, http.StatusNotFound, "pool not found")
		return
	}
	snap, err := s.hostingSnapshot(r.Context(), cid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "capacity could not be read")
		return
	}
	if herr := snap.ValidatePool(pool); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	if create {
		err = s.Store.CreateHostingPool(r.Context(), pool)
	} else {
		err = s.Store.UpdateHostingPool(r.Context(), pool)
	}
	if err != nil {
		if errors.Is(err, appdb.ErrHostingDuplicate) {
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "a pool named %s already exists", in.Name))
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	kind := "pool.updated"
	if create {
		kind = "pool.created"
	}
	s.hostingNote(r.Context(), cid, "", "", userActor(p), kind, fmt.Sprintf("%s: %s", pool.Name, fmtRes(hosting.PoolAllocated(pool))))
	snap, _ = s.hostingSnapshot(r.Context(), cid)
	for _, pl := range snap.Pools {
		if pl.ID == pool.ID {
			status := http.StatusOK
			if create {
				status = http.StatusCreated
			}
			writeJSON(w, status, s.adminPoolView(snap, pl))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": pool.ID})
}

func (s *Server) hostingCreatePool(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	s.savePool(w, r, p, "")
}

func (s *Server) hostingUpdatePool(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	s.savePool(w, r, p, r.PathValue("id"))
}

func (s *Server) hostingDeletePool(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	id := r.PathValue("id")
	integs, _ := s.Store.ListHostingIntegrations(r.Context(), p.User.ClusterID)
	for _, in := range integs {
		if slices.Contains(in.Spec.PoolIDs, id) {
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "integration %s still uses this pool", in.Name))
			return
		}
	}
	if err := s.Store.DeleteHostingPool(r.Context(), p.User.ClusterID, id); err != nil {
		writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "%s; put it in maintenance instead to keep its history", err.Error()))
		return
	}
	s.hostingNote(r.Context(), p.User.ClusterID, "", "", userActor(p), "pool.deleted", id)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

// --- servers ---

func (s *Server) hostingAdminServers(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	q := r.URL.Query()
	rows, err := s.Store.ListHostingServers(r.Context(), appdb.HostingServerFilter{
		ClusterID: p.User.ClusterID, IntegrationID: q.Get("integration_id"), PoolID: q.Get("pool_id"), IncludeReleased: q.Get("released") == "1",
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := []map[string]any{}
	for i := len(rows) - 1; i >= 0; i-- {
		items = append(items, s.hostingServerView(r.Context(), rows[i], true))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) loadAdminServer(w http.ResponseWriter, r *http.Request, p *principal) (*appdb.HostingServer, bool) {
	srv, _ := s.Store.GetHostingServer(r.Context(), p.User.ClusterID, r.PathValue("id"))
	if srv == nil {
		writeErr(w, http.StatusNotFound, "managed server not found")
		return nil, false
	}
	return srv, true
}

func (s *Server) hostingAdminServer(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	srv, ok := s.loadAdminServer(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	out := s.hostingServerView(ctx, *srv, true)
	if srv.ReleasedAt == nil {
		out["usage"] = s.hostingUsage(ctx, *srv)
	}
	tasks, _ := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: srv.ClusterID, ServerID: srv.ID, Limit: 50})
	tv := []map[string]any{}
	for _, t := range tasks {
		tv = append(tv, taskView(t))
	}
	out["tasks"] = tv
	events, _ := s.Store.ListHostingEvents(ctx, srv.ClusterID, "", srv.ID, 100)
	out["events"] = eventViews(events)
	backups := []map[string]any{}
	if srv.GameServerID != "" {
		bs, _ := s.Store.ListGameBackups(ctx, srv.GameServerID)
		for _, b := range bs {
			v := backupView(b)
			v["rollback"] = strings.HasPrefix(b.Reason, "pre-")
			backups = append(backups, v)
		}
	}
	out["backups"] = backups
	if in, _ := s.Store.GetHostingIntegration(ctx, srv.ClusterID, srv.IntegrationID); in != nil {
		out["integration_name"] = in.Name
	}
	if pl, _ := s.Store.GetHostingPool(ctx, srv.ClusterID, srv.PoolID); pl != nil {
		out["pool_name"] = pl.Name
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) adminQueue(w http.ResponseWriter, r *http.Request, p *principal, srv *appdb.HostingServer, kind string, body any) {
	t, _, herr := s.hostingEnqueue(r.Context(), appdb.HostingTask{
		ClusterID: srv.ClusterID, IntegrationID: srv.IntegrationID, ServerID: srv.ID, Kind: kind, Request: mustJSON(body), DecidedBy: userActor(p),
	})
	if herr != nil {
		writeHostingErr(w, herr)
		return
	}
	s.audit(r, p.User.ClusterID, p.User.ID, "hosting.server."+kind, "queued", srv.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"task": taskView(*t)})
}

func (s *Server) hostingAdminResize(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	srv, ok := s.loadAdminServer(w, r, p)
	if !ok {
		return
	}
	var req hostingResizeReq
	if err := readJSON(r, &req); err != nil || req.VCPU < 0 || req.MemoryMB < 0 || req.StorageGB < 0 {
		badReq(w, "give vcpu, memory_mb and storage_gb as positive numbers")
		return
	}
	in, _ := s.Store.GetHostingIntegration(r.Context(), srv.ClusterID, srv.IntegrationID)
	if in == nil {
		writeErr(w, http.StatusNotFound, "integration not found")
		return
	}
	if herr := s.hostingResizePrecheck(r.Context(), *in, *srv, req); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	s.adminQueue(w, r, p, srv, taskResize, req)
}

func (s *Server) hostingAdminAction(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	srv, ok := s.loadAdminServer(w, r, p)
	if !ok {
		return
	}
	action := r.PathValue("action")
	switch action {
	case taskStart, taskStop, taskRestart, taskSuspend, taskResume, taskReinstall:
	case taskDestroy:
		if strings.TrimSpace(r.Header.Get(confirmHeader)) != "destroy" {
			writeErr(w, http.StatusConflict, "destroying a managed server requires X-Nodal-Confirm: destroy")
			return
		}
	default:
		writeErr(w, http.StatusNotFound, "unknown action")
		return
	}
	if srv.ReleasedAt != nil {
		writeErr(w, http.StatusConflict, "the server has been destroyed")
		return
	}
	s.adminQueue(w, r, p, srv, action, map[string]any{})
}

// --- tasks ---

func (s *Server) hostingListTasks(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := appdb.HostingTaskFilter{ClusterID: p.User.ClusterID, IntegrationID: q.Get("integration_id"), ServerID: q.Get("server_id"), Limit: 200}
	if st := q.Get("status"); st != "" {
		f.Statuses = strings.Split(st, ",")
	}
	tasks, err := s.Store.ListHostingTasks(r.Context(), f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	names := map[string]string{}
	integs, _ := s.Store.ListHostingIntegrations(r.Context(), p.User.ClusterID)
	for _, in := range integs {
		names[in.ID] = in.Name
	}
	items := []map[string]any{}
	for _, t := range tasks {
		v := taskView(t)
		v["integration_id"] = t.IntegrationID
		v["integration_name"] = names[t.IntegrationID]
		items = append(items, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) loadTask(w http.ResponseWriter, r *http.Request, p *principal) (*appdb.HostingTask, bool) {
	t, _ := s.Store.GetHostingTask(r.Context(), p.User.ClusterID, r.PathValue("id"))
	if t == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return nil, false
	}
	if t.Status != appdb.HostingTaskAwaitingApproval {
		writeErr(w, http.StatusConflict, "the task is not waiting for approval")
		return nil, false
	}
	return t, true
}

func (s *Server) hostingApproveTask(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	t, ok := s.loadTask(w, r, p)
	if !ok {
		return
	}
	if t.Kind == taskResize {
		srv, _ := s.Store.GetHostingServer(r.Context(), t.ClusterID, t.ServerID)
		in, _ := s.Store.GetHostingIntegration(r.Context(), t.ClusterID, t.IntegrationID)
		var req hostingResizeReq
		_ = json.Unmarshal(t.Request, &req)
		if srv == nil || in == nil {
			writeErr(w, http.StatusConflict, "the server or integration is gone")
			return
		}
		if herr := s.hostingResizePrecheck(r.Context(), *in, *srv, req); herr != nil {
			writeHostingErr(w, hosting.Errf(herr.Code, "the resize no longer fits: %s", herr.Message))
			return
		}
	}
	t.Status, t.DecidedBy = appdb.HostingTaskQueued, userActor(p)
	if err := s.Store.UpdateHostingTask(r.Context(), *t); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hostingNote(r.Context(), t.ClusterID, t.IntegrationID, t.ServerID, userActor(p), "task.approved", t.Kind)
	s.hostingWake()
	writeJSON(w, http.StatusOK, taskView(*t))
}

func (s *Server) hostingRejectTask(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingManage)
	if !ok {
		return
	}
	t, ok := s.loadTask(w, r, p)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = readJSON(r, &req)
	now := s.now()
	t.Status, t.DecidedBy, t.FinishedAt = appdb.HostingTaskRejected, userActor(p), &now
	t.ErrorCode, t.Error = hosting.CodePermission, firstNonEmptyStr(clip(strings.TrimSpace(req.Reason), 300), "rejected by an administrator")
	if err := s.Store.UpdateHostingTask(r.Context(), *t); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hostingNote(r.Context(), t.ClusterID, t.IntegrationID, t.ServerID, userActor(p), "task.rejected", t.Kind+": "+t.Error)
	s.hostingEmit(r.Context(), t.ClusterID, t.IntegrationID, hosting.EventResizeRejected, map[string]any{"task": taskView(*t)})
	writeJSON(w, http.StatusOK, taskView(*t))
}

func (s *Server) hostingListEvents(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	q := r.URL.Query()
	events, err := s.Store.ListHostingEvents(r.Context(), p.User.ClusterID, q.Get("integration_id"), q.Get("server_id"), 300)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": eventViews(events)})
}

// --- connection test and documentation ---

type checkResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// hostingTestIntegration checks that an integration could work end to end.
// It reads only: nothing is created, reserved or sent.
func (s *Server) hostingTestIntegration(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	in, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	checks := []checkResult{}
	add := func(name string, ok bool, detail string) { checks = append(checks, checkResult{name, ok, detail}) }
	add("Integration active", in.Status == appdb.HostingIntegrationActive, "status "+in.Status)
	creds, _ := s.Store.ListHostingCredentials(ctx, in.ClusterID, in.ID)
	usable := 0
	for _, c := range creds {
		if c.RevokedAt == nil && (c.ExpiresAt == nil || s.now().Before(*c.ExpiresAt)) {
			usable++
		}
	}
	add("Usable API key", usable > 0, fmt.Sprintf("%d active key(s)", usable))
	add("Can create servers", slices.Contains(in.Spec.Permissions, hosting.ScopeServersCreate), "servers.create permission")
	ready := s.gameRuntimeReady(ctx)
	add("Game server runtime ready", ready == nil, map[bool]string{true: "ready", false: func() string {
		if ready != nil {
			return gameserver.HumanError(ready.Error())
		}
		return ""
	}()}[ready == nil])
	add("Host enforces disk limits", s.hostedOps() != nil, "loop-mounted per-server disks")
	snap, err := s.hostingSnapshot(ctx, in.ClusterID)
	if err != nil {
		add("Capacity readable", false, err.Error())
	} else {
		if len(in.Spec.PoolIDs) == 0 {
			add("Pools assigned", false, "no pool is assigned")
		}
		for _, pid := range in.Spec.PoolIDs {
			var pool *appdb.HostingPool
			for i := range snap.Pools {
				if snap.Pools[i].ID == pid {
					pool = &snap.Pools[i]
				}
			}
			if pool == nil {
				add("Pool "+pid, false, "missing")
				continue
			}
			u := snap.PoolUsage(*pool)
			eligible := 0
			for _, pn := range pool.Spec.Nodes {
				if n := snap.Nodes[pn.NodeID]; n.GameCapable && (pn.Status == "" || pn.Status == "active") {
					eligible++
				}
			}
			okPool := !pool.Spec.Maintenance && eligible > 0 && u.Remaining.VCPU > 0 && u.Remaining.MemoryMB > 0 && u.Remaining.StorageGB > 0
			add("Pool "+pool.Name, okPool, fmt.Sprintf("%d eligible node(s), remaining %s%s", eligible, fmtRes(u.Remaining),
				map[bool]string{true: ", in maintenance", false: ""}[pool.Spec.Maintenance]))
		}
	}
	hooks, _ := s.Store.ListHostingWebhooks(ctx, in.ClusterID, in.ID)
	for _, h := range hooks {
		_, herr := hosting.ValidateWebhookURL(h.URL, s.hostingSettings(ctx, in.ClusterID).WebhookAllowPrivate)
		add("Webhook "+h.URL, herr == nil && h.Active, map[bool]string{true: "URL accepted (not called; use Send test)", false: "inactive or URL refused"}[herr == nil && h.Active])
	}
	all := true
	for _, c := range checks {
		all = all && c.OK
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": all, "checks": checks, "note": "Nothing was created, reserved or sent."})
}

func (s *Server) hostingDocBundle(r *http.Request, in appdb.HostingIntegration) (string, map[string]any) {
	base := hostingBaseURL(r)
	doc := hosting.OpenAPI(base, in.Name)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: NDL-CE Hosting API\n\n", in.Name)
	fmt.Fprintf(&b, "Base URL: `%s`\n\n", base)
	b.WriteString("## Authentication\n\nSend the integration key as `Authorization: Bearer <key>`. Keys start with `ndlh_` and are shown once when created; NDL-CE keeps only a hash. ")
	b.WriteString("Store the key in your platform's secret store. Keys can expire and be rotated with a grace period, and revoking a key never affects running servers.\n\n")
	fmt.Fprintf(&b, "Permissions of this integration: %s.\n\n", strings.Join(in.Spec.Permissions, ", "))
	if len(in.Spec.AllowedIPs) > 0 {
		fmt.Fprintf(&b, "Requests are accepted only from: %s.\n\n", strings.Join(in.Spec.AllowedIPs, ", "))
	}
	rl := in.Spec.RateLimitPerMinute
	if rl <= 0 {
		rl = hosting.DefaultRateLimit
	}
	fmt.Fprintf(&b, "Rate limit: %d requests a minute; over it the API answers 429 `rate_limited` with `Retry-After`.\n\n", rl)
	b.WriteString("## Quick start\n\n```sh\nexport NDL_KEY=...   # the integration key\n")
	fmt.Fprintf(&b, "curl -H \"Authorization: Bearer $NDL_KEY\" %s/ping\n", base)
	fmt.Fprintf(&b, "curl -H \"Authorization: Bearer $NDL_KEY\" %s/pools\n", base)
	fmt.Fprintf(&b, "curl -H \"Authorization: Bearer $NDL_KEY\" %s/templates\n", base)
	fmt.Fprintf(&b, "curl -X POST -H \"Authorization: Bearer $NDL_KEY\" -H 'Content-Type: application/json' %s/servers -d '{\n", base)
	b.WriteString("  \"external_service_id\": \"svc-1001\",\n  \"pool_id\": \"<pool id>\",\n  \"template_id\": \"<template id>\",\n")
	b.WriteString("  \"resources\": {\"vcpu\": 1.5, \"memory_mb\": 4096, \"storage_gb\": 20},\n  \"configuration\": {}\n}'\n```\n\n")
	b.WriteString("The create answers 202 with the server and a task. Poll `/tasks/{id}` or wait for the `server.provisioned` webhook; the server's `connection` holds the address and ports.\n\n")
	b.WriteString("## Behaviour\n\n")
	b.WriteString("- `vcpu` may be a fraction in steps of 0.1: 0.5 is half of one core's time.\n")
	b.WriteString("- `cpu_class` sets how CPU is given: `shared` (default) is a ceiling and other workloads share the cores, so performance can vary; `priority` keeps the ceiling but gives the server CPU priority, so under full load it still gets what it was sold; `dedicated` pins the server to whole cores nothing else can use (whole vCPU only, and the node needs free dedicated cores). The class is chosen at create.\n")
	b.WriteString("- Every game template in `/templates` can be used; your platform decides which to sell.\n")
	b.WriteString("- Servers run isolated as untrusted, since customers run their own addons and plugins: as an unprivileged user (uid 10001) that owns only the server's folder, with no Linux capabilities, a process limit, and a network of their own. From it they reach the internet and their own published ports, but never another customer's server, the NDL-CE host or private networks.\n")
	b.WriteString("- A pool can hold storage from more than one place (`/pools` lists it under `storage`). A server's disk lives on one of them: send `storage` with its id, or leave it out to take the first with room.\n")
	b.WriteString("- Every server is identified by your `external_service_id`; creating the same id with the same settings again returns the existing server.\n")
	b.WriteString("- Changes are asynchronous tasks. Send `Idempotency-Key` to repeat a request safely.\n")
	b.WriteString("- Capacity is counted by full allocation and never overcommitted. When it is short the API answers 409 `capacity_unavailable`")
	if in.Spec.OnCapacityShortage == "queue" {
		b.WriteString(", or (this integration's policy) queues the create until capacity frees up")
	}
	b.WriteString(".\n- Resizes change CPU and memory live when possible, never lower memory below current use, and shrink disks only while stopped. A task result with `restart_required: true` means a restart applies the rest; nothing restarts on its own.\n")
	if in.Spec.RequireResizeApproval {
		b.WriteString("- Resizes for this integration wait for an administrator's approval (`approval_required`).\n")
	}
	b.WriteString("- Suspended servers keep their capacity, ports and data.\n- Migration is not supported in this release and answers `unsupported_operation`.\n\n")
	b.WriteString("## Error codes\n\n| Code | HTTP | Meaning |\n|---|---|---|\n")
	for _, row := range [][3]string{
		{hosting.CodeUnauthorized, "401", "missing, invalid, expired or revoked key"},
		{hosting.CodePermission, "403", "the key or integration may not do this"},
		{hosting.CodeDisabled, "403", "the integration or the feature is turned off"},
		{hosting.CodeNotFound, "404", "not found, or not this integration's"},
		{hosting.CodeInvalidRequest, "422", "the request is malformed"},
		{hosting.CodeInvalidConfig, "422", "the configuration is not allowed or not valid"},
		{hosting.CodeCapacity, "409", "not enough capacity in the pool or on its nodes"},
		{hosting.CodeLimitExceeded, "409", "the integration's quota or an allowance is used up"},
		{hosting.CodeConflict, "409", "the server's state does not allow this now"},
		{hosting.CodeApprovalRequired, "202", "queued until an administrator approves"},
		{hosting.CodeUnsupported, "501", "the operation is not supported here"},
		{hosting.CodeRateLimited, "429", "too many requests"},
		{hosting.CodeRuntime, "500", "the host failed to carry out the change"},
	} {
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", row[0], row[1], row[2])
	}
	b.WriteString("\n## Webhooks\n\nEach delivery is a POST with a JSON body `{id, type, created_at, integration_id, data}` and the headers ")
	b.WriteString("`X-NDL-Event`, `X-NDL-Event-Id`, `X-NDL-Delivery`, `X-NDL-Timestamp` and `X-NDL-Signature: t=<unix>,v1=<hex>`. ")
	b.WriteString("The signature is HMAC-SHA256 of `<t>.<raw body>` with the webhook's signing secret. Reject deliveries more than 5 minutes old and ignore an `X-NDL-Event-Id` you have seen before. ")
	b.WriteString("Answer 2xx to acknowledge; anything else is retried with backoff (30 s, 2 min, 8 min, 32 min, then every 2 h, up to 15 attempts).\n\n")
	fmt.Fprintf(&b, "Events: %s.\n\n", strings.Join(hosting.AllEvents, ", "))
	b.WriteString("Verification example (Python):\n\n```python\nimport hmac, hashlib, time\n\ndef verify(secret, header, body):\n    parts = dict(p.split('=', 1) for p in header.split(','))\n    t = int(parts['t'])\n    if abs(time.time() - t) > 300:\n        return False\n    mac = hmac.new(secret.encode(), f\"{t}.\".encode() + body, hashlib.sha256).hexdigest()\n    return hmac.compare_digest(mac, parts['v1'])\n```\n\n")
	b.WriteString("## Limitations\n\n")
	for _, l := range hostingLimitations() {
		fmt.Fprintf(&b, "- %s\n", l)
	}
	b.WriteString("\nThe full machine-readable description is in `openapi.json`.\n")
	return b.String(), doc
}

func (s *Server) hostingDocs(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	in, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	md, doc := s.hostingDocBundle(r, *in)
	writeJSON(w, http.StatusOK, map[string]any{"markdown": md, "openapi": doc, "base_url": hostingBaseURL(r)})
}

// hostingDocsExport downloads the documentation package: README, OpenAPI
// description and a webhook verification sample. It never contains a key
// or secret.
func (s *Server) hostingDocsExport(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireHosting(w, r, rbac.HostingRead)
	if !ok {
		return
	}
	in, ok := s.loadIntegration(w, r, p)
	if !ok {
		return
	}
	md, doc := s.hostingDocBundle(r, *in)
	spec, _ := json.MarshalIndent(doc, "", "  ")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string][]byte{
		"README.md":    []byte(md),
		"openapi.json": spec,
		"examples/create-server.json": []byte(`{
  "external_service_id": "svc-1001",
  "pool_id": "<pool id>",
  "template_id": "<template id>",
  "name": "Customer server",
  "resources": {"vcpu": 2, "memory_mb": 4096, "storage_gb": 20},
  "configuration": {}
}
`),
		"examples/verify_webhook.py": []byte("import hmac, hashlib, time\n\n\ndef verify(secret: str, header: str, body: bytes, window: int = 300) -> bool:\n    parts = dict(p.split('=', 1) for p in header.split(','))\n    t = int(parts['t'])\n    if abs(time.time() - t) > window:\n        return False\n    mac = hmac.new(secret.encode(), f\"{t}.\".encode() + body, hashlib.sha256).hexdigest()\n    return hmac.compare_digest(mac, parts['v1'])\n"),
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f, err := zw.Create(n)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, _ = f.Write(files[n])
	}
	if err := zw.Close(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	slug := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(in.Name), "-"), "-")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ndl-hosting-%s-docs.zip"`, firstNonEmptyStr(slug, "integration")))
	w.Header().Set("Cache-Control", "no-store")
	s.hostingNote(r.Context(), in.ClusterID, in.ID, "", userActor(p), "docs.exported", in.Name)
	_, _ = w.Write(buf.Bytes())
}
