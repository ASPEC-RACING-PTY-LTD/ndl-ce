package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
)

// The integration API. Every request carries an integration key; nothing
// here accepts a user session or a user API token, and no user token is
// accepted here. Every server lookup is scoped to the calling integration,
// so one integration can never see or touch another's servers.

const hostingAPIVersion = "v1"

type hostingCaller struct {
	integ  appdb.HostingIntegration
	cred   appdb.HostingCredential
	scopes []string
	ip     string
}

func (c *hostingCaller) actor() string { return "integration:" + c.integ.ID }

func (s *Server) registerHostingAPI(mux *http.ServeMux) {
	base := "/api/hosting/" + hostingAPIVersion
	mux.HandleFunc("GET "+base+"/ping", s.hapiPing)
	mux.HandleFunc("GET "+base+"/openapi.json", s.hapiOpenAPI)
	mux.HandleFunc("GET "+base+"/pools", s.hapiPools)
	mux.HandleFunc("GET "+base+"/templates", s.hapiTemplates)
	mux.HandleFunc("GET "+base+"/capacity", s.hapiCapacity)
	mux.HandleFunc("GET "+base+"/servers", s.hapiListServers)
	mux.HandleFunc("POST "+base+"/servers", s.hapiCreateServer)
	mux.HandleFunc("GET "+base+"/servers/{ext}", s.hapiGetServer)
	mux.HandleFunc("GET "+base+"/servers/{ext}/status", s.hapiServerStatus)
	mux.HandleFunc("DELETE "+base+"/servers/{ext}", s.hapiDestroy)
	for _, kind := range []string{taskStart, taskStop, taskRestart} {
		mux.HandleFunc("POST "+base+"/servers/{ext}/"+kind, s.hapiSimpleTask(kind, hosting.ScopeServersPower))
	}
	mux.HandleFunc("POST "+base+"/servers/{ext}/suspend", s.hapiSimpleTask(taskSuspend, hosting.ScopeServersSuspend))
	mux.HandleFunc("POST "+base+"/servers/{ext}/resume", s.hapiSimpleTask(taskResume, hosting.ScopeServersSuspend))
	mux.HandleFunc("POST "+base+"/servers/{ext}/reinstall", s.hapiSimpleTask(taskReinstall, hosting.ScopeServersInstall))
	mux.HandleFunc("POST "+base+"/servers/{ext}/resize", s.hapiResize)
	mux.HandleFunc("POST "+base+"/servers/{ext}/migrate", s.hapiMigrate)
	mux.HandleFunc("GET "+base+"/servers/{ext}/configuration", s.hapiGetConfig)
	mux.HandleFunc("PUT "+base+"/servers/{ext}/configuration", s.hapiPutConfig)
	mux.HandleFunc("GET "+base+"/servers/{ext}/usage", s.hapiUsage)
	mux.HandleFunc("GET "+base+"/servers/{ext}/logs", s.hapiLogs)
	mux.HandleFunc("GET "+base+"/servers/{ext}/console", s.hapiConsoleRead)
	mux.HandleFunc("POST "+base+"/servers/{ext}/console", s.hapiConsoleSend)
	mux.HandleFunc("GET "+base+"/servers/{ext}/files", s.hapiFilesList)
	mux.HandleFunc("GET "+base+"/servers/{ext}/files/content", s.hapiFileRead)
	mux.HandleFunc("PUT "+base+"/servers/{ext}/files/content", s.hapiFileWrite)
	mux.HandleFunc("GET "+base+"/servers/{ext}/backups", s.hapiBackups)
	mux.HandleFunc("POST "+base+"/servers/{ext}/backups", s.hapiCreateBackup)
	mux.HandleFunc("POST "+base+"/servers/{ext}/backups/{bid}/restore", s.hapiRestoreBackup)
	mux.HandleFunc("DELETE "+base+"/servers/{ext}/backups/{bid}", s.hapiDeleteBackup)
	mux.HandleFunc("GET "+base+"/servers/{ext}/tasks", s.hapiServerTasks)
	mux.HandleFunc("GET "+base+"/tasks/{id}", s.hapiGetTask)
	mux.HandleFunc(base+"/", func(w http.ResponseWriter, r *http.Request) {
		writeHostingErr(w, hosting.Errf(hosting.CodeNotFound, "no such endpoint; see %s/openapi.json", base))
	})
}

// hostingAuth authenticates an integration key and checks scope, address,
// rate limit and the feature switch. Every failure to authenticate looks
// the same, so a caller learns nothing about which keys exist.
func (s *Server) hostingAuth(w http.ResponseWriter, r *http.Request, scope string, write bool) (*hostingCaller, bool) {
	h := s.hostingInit()
	ip := s.clientIP(r)
	w.Header().Set("Cache-Control", "no-store")
	deny := func() (*hostingCaller, bool) {
		writeHostingErr(w, hosting.Errf(hosting.CodeUnauthorized, "a valid integration API key is required (Authorization: Bearer ndlh_...)"))
		return nil, false
	}
	raw := bearer(r)
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("X-API-Key"))
	}
	prefix, secret, ok := hosting.SplitKey(raw)
	if !ok {
		return deny()
	}
	cred, err := s.Store.GetHostingCredentialByPrefix(r.Context(), prefix)
	if err != nil || cred == nil || !hosting.SecretMatches(secret, cred.SecretHash) {
		// Slow down guessing from one address.
		if allowed, _ := h.limiter.Allow("authfail:"+ip, 30); !allowed {
			writeHostingErr(w, hosting.Errf(hosting.CodeRateLimited, "too many failed attempts; wait a minute"))
			return nil, false
		}
		return deny()
	}
	now := s.now()
	if cred.RevokedAt != nil || (cred.ExpiresAt != nil && !now.Before(*cred.ExpiresAt)) {
		return deny()
	}
	integ, err := s.Store.GetHostingIntegration(r.Context(), cred.ClusterID, cred.IntegrationID)
	if err != nil || integ == nil {
		return deny()
	}
	if !s.hostingEnabled(r.Context(), integ.ClusterID) {
		writeHostingErr(w, hosting.Errf(hosting.CodeDisabled, "the hosting integration feature is turned off on this NDL-CE; servers keep running"))
		return nil, false
	}
	if integ.Status != appdb.HostingIntegrationActive {
		writeHostingErr(w, hosting.Errf(hosting.CodeDisabled, "this integration is deactivated; its servers keep running"))
		return nil, false
	}
	if !hosting.IPAllowed(integ.Spec.AllowedIPs, ip) {
		writeHostingErr(w, hosting.Errf(hosting.CodePermission, "requests from this address are not allowed for this integration"))
		return nil, false
	}
	if allowed, retry := h.limiter.Allow("integration:"+integ.ID, integ.Spec.RateLimitPerMinute); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeHostingErr(w, hosting.Errf(hosting.CodeRateLimited, "rate limit reached; retry after %d seconds", int(retry.Seconds())+1))
		return nil, false
	}
	scopes := hosting.EffectiveScopes(integ.Spec.Permissions, cred.Scopes)
	if scope != "" && !slices.Contains(scopes, scope) {
		writeHostingErr(w, hosting.Errf(hosting.CodePermission, "this key does not have the %s permission", scope))
		return nil, false
	}
	if write && !s.enforceWriter(w, r, integ.ClusterID) {
		return nil, false
	}
	if cred.LastUsedAt == nil || now.Sub(*cred.LastUsedAt) > time.Minute || cred.LastUsedIP != ip {
		_ = s.Store.TouchHostingCredential(r.Context(), cred.ID, now, ip)
	}
	return &hostingCaller{integ: *integ, cred: *cred, scopes: scopes, ip: ip}, true
}

func decodeStrict(r *http.Request, v any) *hosting.Error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return hosting.Errf(hosting.CodeInvalidRequest, "the request body is not valid JSON for this endpoint: %s", err.Error())
	}
	return nil
}

func (s *Server) hostingServerFor(w http.ResponseWriter, r *http.Request, c *hostingCaller) (*appdb.HostingServer, bool) {
	ext := r.PathValue("ext")
	if !hostingExternalID.MatchString(ext) {
		writeHostingErr(w, hosting.Errf(hosting.CodeInvalidRequest, "the external service id is not valid"))
		return nil, false
	}
	srv, err := s.Store.GetHostingServerByExternal(r.Context(), c.integ.ID, ext)
	if err != nil || srv == nil {
		writeHostingErr(w, hosting.Errf(hosting.CodeNotFound, "no server with external service id %s", ext))
		return nil, false
	}
	return srv, true
}

func (s *Server) hapiPing(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, "", false)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "api_version": hostingAPIVersion, "integration": map[string]any{"id": c.integ.ID, "name": c.integ.Name},
		"scopes": c.scopes, "pools": c.integ.Spec.PoolIDs, "server_time": s.now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) hapiOpenAPI(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, "", false)
	if !ok {
		return
	}
	doc := hosting.OpenAPI(hostingBaseURL(r), c.integ.Name)
	writeJSON(w, http.StatusOK, doc)
}

func hostingBaseURL(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	return scheme + "://" + r.Host + "/api/hosting/" + hostingAPIVersion
}

func (s *Server) hostingPoolView(snap *hosting.Snapshot, p appdb.HostingPool, in *appdb.HostingIntegration) map[string]any {
	u := snap.PoolUsage(p)
	templates := p.Spec.TemplateIDs
	if in != nil {
		templates = nil
		for _, id := range p.Spec.TemplateIDs {
			if templateAllowed(*in, p, id) {
				templates = append(templates, id)
			}
		}
	}
	return map[string]any{
		"id": p.ID, "name": p.Name, "description": p.Spec.Description, "maintenance": p.Spec.Maintenance,
		"template_ids": nonNil(templates), "backups_per_server": p.Spec.BackupsPerServer,
		"per_server": map[string]any{
			"min": hosting.Resources{VCPU: p.Spec.MinVCPU, MemoryMB: p.Spec.MinMemoryMB, StorageGB: p.Spec.MinStorageGB},
			"max": hosting.Resources{VCPU: p.Spec.MaxVCPU, MemoryMB: p.Spec.MaxMemoryMB, StorageGB: p.Spec.MaxStorageGB},
		},
		"capacity": map[string]any{"allocatable": u.Allocatable, "committed": u.Committed, "remaining": u.Remaining, "servers": u.Servers, "max_servers": p.Spec.MaxServers},
	}
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (s *Server) hapiPools(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeCatalogRead, false)
	if !ok {
		return
	}
	snap, err := s.hostingSnapshot(r.Context(), c.integ.ClusterID)
	if err != nil {
		writeHostingErr(w, hosting.Errf(hosting.CodeRuntime, "capacity could not be read"))
		return
	}
	items := []map[string]any{}
	for _, p := range snap.Pools {
		if slices.Contains(c.integ.Spec.PoolIDs, p.ID) {
			items = append(items, s.hostingPoolView(snap, p, &c.integ))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func hostingTemplateView(t gameserver.Template) map[string]any {
	vars := []map[string]any{}
	for _, v := range hostingVariables(t) {
		vars = append(vars, map[string]any{
			"key": v.Env, "name": v.Name, "description": v.Description, "default": map[bool]string{true: "", false: v.Default}[v.Secret],
			"required": v.Required, "secret": v.Secret, "options": v.Options, "rules": v.Rules,
		})
	}
	ports := []map[string]any{}
	for _, p := range t.DefaultPorts {
		ports = append(ports, map[string]any{"name": p.Name, "protocol": firstNonEmptyStr(p.Protocol, "tcp")})
	}
	return map[string]any{
		"id": t.ID, "name": t.Name, "game": t.Game, "summary": t.Summary, "workload_type": workloadGameServer,
		"defaults":      hosting.Resources{VCPU: max(t.DefaultCPUs, 1), MemoryMB: int64(max(t.DefaultMemoryMB, t.MinMemoryMB)), StorageGB: int64((t.DefaultDiskMB + 1023) / 1024)},
		"min_memory_mb": t.MinMemoryMB, "configuration": vars, "ports": ports,
	}
}

func (s *Server) hapiTemplates(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeCatalogRead, false)
	if !ok {
		return
	}
	pools, _ := s.Store.ListHostingPools(r.Context(), c.integ.ClusterID)
	offered := map[string][]string{}
	for _, p := range pools {
		if !slices.Contains(c.integ.Spec.PoolIDs, p.ID) {
			continue
		}
		for _, id := range p.Spec.TemplateIDs {
			if templateAllowed(c.integ, p, id) {
				offered[id] = append(offered[id], p.ID)
			}
		}
	}
	items := []map[string]any{}
	for _, t := range s.hostingTemplates(r.Context(), c.integ.ClusterID) {
		if pools, ok := offered[t.ID]; ok {
			v := hostingTemplateView(t)
			v["pool_ids"] = pools
			items = append(items, v)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) hapiCapacity(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeCatalogRead, false)
	if !ok {
		return
	}
	snap, err := s.hostingSnapshot(r.Context(), c.integ.ClusterID)
	if err != nil {
		writeHostingErr(w, hosting.Errf(hosting.CodeRuntime, "capacity could not be read"))
		return
	}
	var used hosting.Resources
	count := 0
	for _, srv := range snap.Servers {
		if srv.IntegrationID == c.integ.ID {
			used = used.Plus(hosting.ServerResources(srv))
			count++
		}
	}
	pools := []map[string]any{}
	for _, p := range snap.Pools {
		if slices.Contains(c.integ.Spec.PoolIDs, p.ID) {
			u := snap.PoolUsage(p)
			pools = append(pools, map[string]any{"id": p.ID, "name": p.Name, "remaining": u.Remaining, "allocatable": u.Allocatable, "committed": u.Committed, "maintenance": p.Spec.Maintenance})
		}
	}
	sp := c.integ.Spec
	writeJSON(w, http.StatusOK, map[string]any{
		"integration": map[string]any{
			"servers": count, "max_servers": sp.MaxServers, "committed": used,
			"quota": hosting.Resources{VCPU: sp.MaxVCPU, MemoryMB: sp.MaxMemoryMB, StorageGB: sp.MaxStorageGB},
		},
		"pools": pools,
		"note":  "Committed counts each server's full allocation. A quota of 0 means the integration has no limit of its own; pool limits still apply.",
	})
}

func (s *Server) hapiListServers(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	rows, err := s.Store.ListHostingServers(r.Context(), appdb.HostingServerFilter{ClusterID: c.integ.ClusterID, IntegrationID: c.integ.ID})
	if err != nil {
		writeHostingErr(w, hosting.Errf(hosting.CodeRuntime, "servers could not be listed"))
		return
	}
	items := []map[string]any{}
	for _, srv := range rows {
		items = append(items, s.hostingServerView(r.Context(), srv, false))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// validateHostingCreate checks a create request without reserving
// anything. It returns the template.
func (s *Server) validateHostingCreate(ctx context.Context, in appdb.HostingIntegration, req *hostingCreateReq) (*appdb.HostingPool, *hosting.Error) {
	if !hostingExternalID.MatchString(req.ExternalServiceID) {
		return nil, hosting.Errf(hosting.CodeInvalidRequest, "external_service_id must be 1-128 letters, digits, '.', '_', ':' or '-'")
	}
	if len(in.Spec.WorkloadTypes) > 0 && !slices.Contains(in.Spec.WorkloadTypes, workloadGameServer) {
		return nil, hosting.Errf(hosting.CodePermission, "this integration may not create game servers")
	}
	req.Name = strings.TrimSpace(req.Name)
	if len(req.Name) > 60 {
		return nil, hosting.Errf(hosting.CodeInvalidRequest, "name is longer than 60 characters")
	}
	if !slices.Contains(in.Spec.PoolIDs, req.PoolID) {
		return nil, hosting.Errf(hosting.CodePermission, "this integration cannot use pool %s", req.PoolID)
	}
	pool, _ := s.Store.GetHostingPool(ctx, in.ClusterID, req.PoolID)
	if pool == nil {
		return nil, hosting.Errf(hosting.CodeNotFound, "pool %s does not exist", req.PoolID)
	}
	if !templateAllowed(in, *pool, req.TemplateID) {
		return nil, hosting.Errf(hosting.CodePermission, "template %s is not offered to this integration in pool %s", req.TemplateID, pool.Name)
	}
	tmpl, err := s.resolveTemplate(ctx, in.ClusterID, req.TemplateID)
	if err != nil {
		return nil, hosting.Errf(hosting.CodeNotFound, "template %s does not exist", req.TemplateID)
	}
	if herr := checkHostingConfig(tmpl, req.Configuration); herr != nil {
		return nil, herr
	}
	if tmpl.MinMemoryMB > 0 && req.Resources.MemoryMB < int64(tmpl.MinMemoryMB) {
		return nil, hosting.Errf(hosting.CodeInvalidRequest, "%s needs at least %d MB of memory", tmpl.Name, tmpl.MinMemoryMB)
	}
	if herr := hosting.CheckServerBounds(*pool, req.Resources); herr != nil {
		return nil, herr
	}
	env := gameserver.MergeEnv(tmpl, req.Configuration)
	if err := gameserver.ValidateEnv(tmpl, env); err != nil {
		return nil, hosting.Errf(hosting.CodeInvalidConfig, "%s", err.Error())
	}
	if err := gameserver.CheckInstallRequirements(tmpl, env); err != nil {
		return nil, hosting.Errf(hosting.CodeInvalidConfig, "%s", err.Error())
	}
	if err := gameserver.CheckStartRequirements(tmpl, env); err != nil {
		return nil, hosting.Errf(hosting.CodeInvalidConfig, "the server could not start with this configuration: %s", err.Error())
	}
	return pool, nil
}

func sameCreate(srv appdb.HostingServer, req hostingCreateReq) bool {
	return srv.PoolID == req.PoolID && srv.TemplateID == req.TemplateID && hosting.ServerResources(srv) == req.Resources
}

func (s *Server) hapiCreateServer(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersCreate, true)
	if !ok {
		return
	}
	var req hostingCreateReq
	if herr := decodeStrict(r, &req); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	ctx := r.Context()
	if _, herr := s.validateHostingCreate(ctx, c.integ, &req); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	// Idempotent per integration and external service id.
	if prev, _ := s.Store.GetHostingServerByExternal(ctx, c.integ.ID, req.ExternalServiceID); prev != nil {
		if !sameCreate(*prev, req) {
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "a server for external service %s already exists with different settings", req.ExternalServiceID))
			return
		}
		out := map[string]any{"server": s.hostingServerView(ctx, *prev, false), "replayed": true}
		if tasks, _ := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: c.integ.ClusterID, ServerID: prev.ID, Limit: 50}); len(tasks) > 0 {
			for _, t := range tasks {
				if t.Kind == taskCreate {
					out["task"] = taskView(t)
					break
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if waiting := s.waitingCreate(ctx, c.integ, req.ExternalServiceID); waiting != nil {
		writeJSON(w, http.StatusOK, map[string]any{"task": taskView(*waiting), "queued": true, "replayed": true})
		return
	}
	body := mustJSON(req)
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	srv, herr := s.hostingReserve(ctx, c.integ, req)
	if herr != nil {
		if herr.Code == hosting.CodeCapacity && c.integ.Spec.OnCapacityShortage == "queue" {
			t, _, qerr := s.hostingEnqueue(ctx, appdb.HostingTask{
				ClusterID: c.integ.ClusterID, IntegrationID: c.integ.ID, Kind: taskCreate, IdempotencyKey: key, Request: body,
				Result: mustJSON(map[string]any{"waiting": "capacity", "message": herr.Message}),
			})
			if qerr != nil {
				writeHostingErr(w, qerr)
				return
			}
			s.hostingNote(ctx, c.integ.ClusterID, c.integ.ID, "", c.actor(), "server.queued", req.ExternalServiceID+": "+herr.Message)
			writeJSON(w, http.StatusAccepted, map[string]any{"task": taskView(*t), "queued": true, "reason": herr.Message})
			return
		}
		s.hostingNote(ctx, c.integ.ClusterID, c.integ.ID, "", c.actor(), "server.rejected", req.ExternalServiceID+": "+herr.Message)
		writeHostingErr(w, herr)
		return
	}
	t, _, qerr := s.hostingEnqueue(ctx, appdb.HostingTask{
		ClusterID: c.integ.ClusterID, IntegrationID: c.integ.ID, ServerID: srv.ID, Kind: taskCreate, IdempotencyKey: key, Request: body,
	})
	if qerr != nil {
		writeHostingErr(w, qerr)
		return
	}
	s.hostingNote(ctx, c.integ.ClusterID, c.integ.ID, srv.ID, c.actor(), "server.reserved", fmtRes(req.Resources)+" in pool "+req.PoolID+" on node "+srv.NodeID)
	writeJSON(w, http.StatusAccepted, map[string]any{"server": s.hostingServerView(ctx, *srv, false), "task": taskView(*t)})
}

// waitingCreate is a queued create for the external id that has not found
// capacity yet.
func (s *Server) waitingCreate(ctx context.Context, in appdb.HostingIntegration, ext string) *appdb.HostingTask {
	tasks, _ := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: in.ClusterID, IntegrationID: in.ID, Statuses: []string{appdb.HostingTaskQueued, appdb.HostingTaskRunning}, Limit: 500})
	for _, t := range tasks {
		if t.Kind != taskCreate || t.ServerID != "" {
			continue
		}
		var req hostingCreateReq
		if json.Unmarshal(t.Request, &req) == nil && req.ExternalServiceID == ext {
			return &t
		}
	}
	return nil
}

func (s *Server) hapiGetServer(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.hostingServerView(r.Context(), *srv, false))
}

func (s *Server) hapiServerStatus(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	running := false
	if srv.GameServerID != "" {
		running = s.gameHost().Running(r.Context(), srv.GameServerID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"external_service_id": srv.ExternalServiceID, "status": srv.Status, "running": running,
		"restart_pending": srv.Spec.PendingRestart, "error": srv.LastError,
	})
}

// hostingQueueFor queues a task for a server, honouring Idempotency-Key.
func (s *Server) hostingQueueFor(w http.ResponseWriter, r *http.Request, c *hostingCaller, srv *appdb.HostingServer, kind string, body any, status string) {
	t, replay, herr := s.hostingEnqueue(r.Context(), appdb.HostingTask{
		ClusterID: c.integ.ClusterID, IntegrationID: c.integ.ID, ServerID: srv.ID, Kind: kind, Status: status,
		IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key")), Request: mustJSON(body),
	})
	if herr != nil {
		writeHostingErr(w, herr)
		return
	}
	code := http.StatusAccepted
	if replay {
		code = http.StatusOK
	}
	out := map[string]any{"task": taskView(*t)}
	if t.Status == appdb.HostingTaskAwaitingApproval {
		out["code"] = hosting.CodeApprovalRequired
		out["message"] = "an administrator must approve this change before it runs"
	}
	writeJSON(w, code, out)
}

func (s *Server) hapiSimpleTask(kind, scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.hostingAuth(w, r, scope, true)
		if !ok {
			return
		}
		srv, ok := s.hostingServerFor(w, r, c)
		if !ok {
			return
		}
		if srv.Status == appdb.HostingServerProvisioning || srv.Status == appdb.HostingServerDestroying {
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "the server is %s", srv.Status))
			return
		}
		// Refuse what the state cannot allow now, instead of queueing a task
		// that is bound to fail. The task checks again when it runs.
		suspended := srv.Status == appdb.HostingServerSuspended
		switch {
		case suspended && kind != taskResume:
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "the server is suspended; resume it first"))
			return
		case !suspended && kind == taskResume:
			writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "the server is not suspended"))
			return
		}
		s.hostingQueueFor(w, r, c, srv, kind, map[string]any{}, "")
	}
}

func (s *Server) hapiDestroy(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersDestroy, true)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	s.hostingQueueFor(w, r, c, srv, taskDestroy, map[string]any{}, "")
}

func (s *Server) hapiResize(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersResize, true)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	var req hostingResizeReq
	if herr := decodeStrict(r, &req); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	if req.VCPU < 0 || req.MemoryMB < 0 || req.StorageGB < 0 || (req.VCPU == 0 && req.MemoryMB == 0 && req.StorageGB == 0) {
		writeHostingErr(w, hosting.Errf(hosting.CodeInvalidRequest, "give at least one of vcpu, memory_mb or storage_gb, all positive"))
		return
	}
	if herr := s.hostingResizePrecheck(r.Context(), c.integ, *srv, req); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	status := ""
	if c.integ.Spec.RequireResizeApproval {
		status = appdb.HostingTaskAwaitingApproval
	}
	s.hostingQueueFor(w, r, c, srv, taskResize, req, status)
	if status != "" {
		s.hostingNote(r.Context(), c.integ.ClusterID, c.integ.ID, srv.ID, c.actor(), "resize.requested", "Resize waiting for approval")
		s.hostingEmit(r.Context(), c.integ.ClusterID, c.integ.ID, hosting.EventResizeAwaiting, map[string]any{"external_service_id": srv.ExternalServiceID, "request": req})
		s.notifyWithPermission(r.Context(), c.integ.ClusterID, "hosting.manage", "", "hosting.approval", "Resize waiting for approval",
			c.integ.Name+" asked to resize "+srv.ExternalServiceID, "/hosting?tab=tasks")
	}
}

// hostingResizePrecheck refuses a resize that cannot fit, before it is
// queued. The task checks again when it runs.
func (s *Server) hostingResizePrecheck(ctx context.Context, in appdb.HostingIntegration, srv appdb.HostingServer, req hostingResizeReq) *hosting.Error {
	pool, _ := s.Store.GetHostingPool(ctx, in.ClusterID, srv.PoolID)
	if pool == nil {
		return hosting.Errf(hosting.CodeNotFound, "the server's pool is gone")
	}
	want := hosting.ServerResources(srv)
	if req.VCPU > 0 {
		want.VCPU = req.VCPU
	}
	if req.MemoryMB > 0 {
		want.MemoryMB = req.MemoryMB
	}
	if req.StorageGB > 0 {
		want.StorageGB = req.StorageGB
	}
	h := s.hostingInit()
	h.mu.Lock()
	defer h.mu.Unlock()
	snap, err := s.hostingSnapshot(ctx, in.ClusterID)
	if err != nil {
		return hosting.Errf(hosting.CodeRuntime, "capacity could not be read")
	}
	_, herr := snap.Place(hosting.PlaceInput{Integration: in, Pool: *pool, Want: want, Replace: &srv})
	return herr
}

func (s *Server) hapiMigrate(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersResize, true)
	if !ok {
		return
	}
	if _, ok := s.hostingServerFor(w, r, c); !ok {
		return
	}
	writeHostingErr(w, hosting.Errf(hosting.CodeUnsupported, "migration is not supported: game servers run only on the control node in this release, so there is no other node to move to"))
}

func (s *Server) hapiGetConfig(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	view := s.hostingServerView(r.Context(), *srv, false)
	out := map[string]any{"configuration": view["configuration"], "restart_pending": srv.Spec.PendingRestart}
	if tmpl, err := s.resolveTemplate(r.Context(), srv.ClusterID, srv.TemplateID); err == nil {
		out["template"] = hostingTemplateView(tmpl)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) hapiPutConfig(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersConfig, true)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	var req hostingConfigReq
	if herr := decodeStrict(r, &req); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	if len(req.Configuration) == 0 {
		writeHostingErr(w, hosting.Errf(hosting.CodeInvalidRequest, "configuration is empty"))
		return
	}
	tmpl, err := s.resolveTemplate(r.Context(), srv.ClusterID, srv.TemplateID)
	if err != nil {
		writeHostingErr(w, hosting.Errf(hosting.CodeRuntime, "the template is no longer available"))
		return
	}
	if herr := checkHostingConfig(tmpl, req.Configuration); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	s.hostingQueueFor(w, r, c, srv, taskConfig, req, "")
}

func (s *Server) hapiUsage(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.hostingUsage(r.Context(), *srv))
}

// hostingUsage measures a server. Values that cannot be measured are null
// with a reason; nothing is estimated.
func (s *Server) hostingUsage(ctx context.Context, srv appdb.HostingServer) map[string]any {
	out := map[string]any{
		"allocated": hosting.ServerResources(srv),
		"cpu":       nil, "memory": nil, "disk": nil, "measured_at": s.now().UTC().Format(time.RFC3339),
	}
	ops := s.hostedOps()
	if ops == nil || srv.GameServerID == "" {
		out["note"] = "usage cannot be measured on this host"
		return out
	}
	notes := []string{}
	if u, err := ops.Usage(ctx, srv.GameServerID); err != nil {
		notes = append(notes, "CPU and memory: "+gameserver.HumanError(err.Error()))
	} else if !u.Running {
		out["running"] = false
		notes = append(notes, "the server is not running, so it uses no CPU or memory")
	} else {
		out["running"] = true
		out["cpu"] = map[string]any{"percent": u.CPUPercent, "limit_vcpu": srv.VCPU}
		out["memory"] = map[string]any{"used_bytes": u.MemoryBytes, "limit_bytes": u.MemoryLimit}
	}
	if d, err := ops.DiskUsage(ctx, srv.GameServerID); err != nil {
		notes = append(notes, "disk: "+gameserver.HumanError(err.Error()))
	} else if d.Limited && d.Mounted {
		out["disk"] = map[string]any{"used_bytes": d.UsedBytes, "free_bytes": d.FreeBytes, "limit_bytes": d.LimitBytes}
	} else if d.Limited {
		notes = append(notes, "the disk is not mounted right now")
	}
	if len(notes) > 0 {
		out["note"] = strings.Join(notes, "; ")
	}
	return out
}

func (s *Server) hapiLogs(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if tail <= 0 || tail > 2000 {
		tail = 300
	}
	s.writeHostingLogs(w, r, srv, tail)
}

func (s *Server) writeHostingLogs(w http.ResponseWriter, r *http.Request, srv *appdb.HostingServer, tail int) {
	if srv.GameServerID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"lines": []string{}})
		return
	}
	text, err := s.gameHost().Logs(r.Context(), srv.GameServerID, tail)
	if err != nil {
		writeHostingErr(w, runtimeErr(err))
		return
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
}

func (s *Server) hapiConsoleRead(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersConsole, false)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	s.writeHostingLogs(w, r, srv, 200)
}

// consoleAllowed reports whether a console line's command is on the
// integration's allow list.
func consoleAllowed(allow []string, line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	cmd := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	for _, a := range allow {
		if strings.ToLower(strings.TrimSpace(a)) == cmd {
			return true
		}
	}
	return false
}

func (s *Server) hapiConsoleSend(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersConsole, true)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	var req struct {
		Command string `json:"command"`
	}
	if herr := decodeStrict(r, &req); herr != nil {
		writeHostingErr(w, herr)
		return
	}
	line := strings.TrimSpace(req.Command)
	if line == "" || len(line) > 256 || strings.ContainsAny(line, "\x00\r\n\x1b") {
		writeHostingErr(w, hosting.Errf(hosting.CodeInvalidRequest, "the command must be one line of up to 256 printable characters"))
		return
	}
	if !consoleAllowed(c.integ.Spec.ConsoleCommands, line) {
		writeHostingErr(w, hosting.Errf(hosting.CodePermission, "this command is not on the integration's allowed console commands"))
		return
	}
	if srv.GameServerID == "" || !s.gameHost().Running(r.Context(), srv.GameServerID) {
		writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "the server is not running"))
		return
	}
	if err := s.gameHost().Send(r.Context(), srv.GameServerID, line); err != nil {
		writeHostingErr(w, runtimeErr(err))
		return
	}
	s.hostingNote(r.Context(), c.integ.ClusterID, c.integ.ID, srv.ID, c.actor(), "server.console", strings.Fields(line)[0])
	writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

// hostingRel validates a file path relative to the server folder. The
// agent jails every path again; this refuses obvious escapes early.
func hostingRel(raw string) (string, *hosting.Error) {
	rel := strings.TrimSpace(raw)
	rel = strings.TrimPrefix(rel, "/")
	if strings.ContainsAny(rel, "\x00\\") || len(rel) > 1024 {
		return "", hosting.Errf(hosting.CodeInvalidRequest, "the path is not valid")
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return "", hosting.Errf(hosting.CodeInvalidRequest, "the path may not leave the server folder")
		}
	}
	return rel, nil
}

func (s *Server) hostingFileTarget(w http.ResponseWriter, r *http.Request, write bool) (*hostingCaller, *appdb.HostingServer, string, bool) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersFiles, write)
	if !ok {
		return nil, nil, "", false
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return nil, nil, "", false
	}
	if srv.GameServerID == "" {
		writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "the server has no files yet"))
		return nil, nil, "", false
	}
	rel, herr := hostingRel(r.URL.Query().Get("path"))
	if herr != nil {
		writeHostingErr(w, herr)
		return nil, nil, "", false
	}
	return c, srv, rel, true
}

func fileErr(err error) *hosting.Error {
	if errors.Is(err, fs.ErrNotExist) {
		return hosting.Errf(hosting.CodeNotFound, "no such file or folder")
	}
	return hosting.Errf(hosting.CodeInvalidRequest, "%s", gameserver.HumanError(err.Error()))
}

func (s *Server) hapiFilesList(w http.ResponseWriter, r *http.Request) {
	_, srv, rel, ok := s.hostingFileTarget(w, r, false)
	if !ok {
		return
	}
	list, err := s.gameHost().ListDir(r.Context(), srv.GameServerID, rel)
	if err != nil {
		writeHostingErr(w, fileErr(err))
		return
	}
	writeJSON(w, http.StatusOK, list)
}

const hostingFileMax = 4 << 20

func (s *Server) hapiFileRead(w http.ResponseWriter, r *http.Request) {
	_, srv, rel, ok := s.hostingFileTarget(w, r, false)
	if !ok {
		return
	}
	body, err := s.gameHost().ReadFile(r.Context(), srv.GameServerID, rel, hostingFileMax)
	if err != nil {
		writeHostingErr(w, fileErr(err))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}

func (s *Server) hapiFileWrite(w http.ResponseWriter, r *http.Request) {
	c, srv, rel, ok := s.hostingFileTarget(w, r, true)
	if !ok {
		return
	}
	if rel == "" {
		writeHostingErr(w, hosting.Errf(hosting.CodeInvalidRequest, "give the file path in ?path="))
		return
	}
	if srv.Status == appdb.HostingServerSuspended {
		writeHostingErr(w, hosting.Errf(hosting.CodeConflict, "the server is suspended"))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, hostingFileMax+1))
	if err != nil || len(body) > hostingFileMax {
		writeHostingErr(w, hosting.Errf(hosting.CodeInvalidRequest, "files are limited to %d MB here", hostingFileMax>>20))
		return
	}
	if _, err := s.gameHost().WriteFileFrom(r.Context(), srv.GameServerID, rel, bytes.NewReader(body), hostingFileMax); err != nil {
		writeHostingErr(w, fileErr(err))
		return
	}
	s.hostingNote(r.Context(), c.integ.ClusterID, c.integ.ID, srv.ID, c.actor(), "server.file_written", rel)
	writeJSON(w, http.StatusOK, map[string]any{"written": rel, "bytes": len(body)})
}

func backupView(b appdb.GameBackup) map[string]any {
	return map[string]any{"id": b.ID, "name": b.Name, "bytes": b.Bytes, "created_at": b.CreatedAt.UTC().Format(time.RFC3339)}
}

func (s *Server) hapiBackups(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	items := []map[string]any{}
	if srv.GameServerID != "" {
		backups, _ := s.Store.ListGameBackups(r.Context(), srv.GameServerID)
		for _, b := range backups {
			if !strings.HasPrefix(b.Reason, "pre-") {
				items = append(items, backupView(b))
			}
		}
	}
	pool, _ := s.Store.GetHostingPool(r.Context(), srv.ClusterID, srv.PoolID)
	allowed := 0
	if pool != nil {
		allowed = pool.Spec.BackupsPerServer
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "allowed": allowed})
}

func (s *Server) hapiCreateBackup(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersBackup, true)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if r.ContentLength != 0 {
		if herr := decodeStrict(r, &req); herr != nil {
			writeHostingErr(w, herr)
			return
		}
	}
	if len(req.Name) > 80 {
		writeHostingErr(w, hosting.Errf(hosting.CodeInvalidRequest, "the backup name is longer than 80 characters"))
		return
	}
	pool, _ := s.Store.GetHostingPool(r.Context(), srv.ClusterID, srv.PoolID)
	if pool == nil || pool.Spec.BackupsPerServer <= 0 {
		writeHostingErr(w, hosting.Errf(hosting.CodeLimitExceeded, "this pool has no backup allowance"))
		return
	}
	if srv.GameServerID != "" && s.hostingBackupCount(r.Context(), srv.GameServerID) >= pool.Spec.BackupsPerServer {
		writeHostingErr(w, hosting.Errf(hosting.CodeLimitExceeded, "the server already has its %d allowed backups; delete one first", pool.Spec.BackupsPerServer))
		return
	}
	s.hostingQueueFor(w, r, c, srv, taskBackup, req, "")
}

func (s *Server) hapiRestoreBackup(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersBackup, true)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	bid := r.PathValue("bid")
	if srv.GameServerID == "" {
		writeHostingErr(w, hosting.Errf(hosting.CodeNotFound, "backup %s does not exist", bid))
		return
	}
	if b, _ := s.Store.GetGameBackup(r.Context(), srv.GameServerID, bid); b == nil || strings.HasPrefix(b.Reason, "pre-") {
		writeHostingErr(w, hosting.Errf(hosting.CodeNotFound, "backup %s does not exist", bid))
		return
	}
	s.hostingQueueFor(w, r, c, srv, taskRestore, map[string]any{"backup_id": bid}, "")
}

func (s *Server) hapiDeleteBackup(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersBackup, true)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	bid := r.PathValue("bid")
	b, _ := s.Store.GetGameBackup(r.Context(), srv.GameServerID, bid)
	if srv.GameServerID == "" || b == nil || strings.HasPrefix(b.Reason, "pre-") {
		writeHostingErr(w, hosting.Errf(hosting.CodeNotFound, "backup %s does not exist", bid))
		return
	}
	if err := s.gameHost().DeleteBackup(r.Context(), srv.GameServerID, bid); err != nil && !errors.Is(err, fs.ErrNotExist) {
		writeHostingErr(w, runtimeErr(err))
		return
	}
	_ = s.Store.DeleteGameBackup(r.Context(), srv.GameServerID, bid)
	s.hostingNote(r.Context(), c.integ.ClusterID, c.integ.ID, srv.ID, c.actor(), "server.backup_deleted", b.Name)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": bid})
}

func (s *Server) hapiServerTasks(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	srv, ok := s.hostingServerFor(w, r, c)
	if !ok {
		return
	}
	tasks, _ := s.Store.ListHostingTasks(r.Context(), appdb.HostingTaskFilter{ClusterID: c.integ.ClusterID, IntegrationID: c.integ.ID, ServerID: srv.ID, Limit: 100})
	items := []map[string]any{}
	for _, t := range tasks {
		items = append(items, taskView(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) hapiGetTask(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hostingAuth(w, r, hosting.ScopeServersRead, false)
	if !ok {
		return
	}
	t, _ := s.Store.GetHostingTask(r.Context(), c.integ.ClusterID, r.PathValue("id"))
	if t == nil || t.IntegrationID != c.integ.ID {
		writeHostingErr(w, hosting.Errf(hosting.CodeNotFound, "no such task"))
		return
	}
	writeJSON(w, http.StatusOK, taskView(*t))
}
