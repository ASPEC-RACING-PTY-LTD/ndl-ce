package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
)

// Task kinds.
const (
	taskCreate       = "create"
	taskStart        = "start"
	taskStop         = "stop"
	taskRestart      = "restart"
	taskSuspend      = "suspend"
	taskResume       = "resume"
	taskReinstall    = "reinstall"
	taskResize       = "resize"
	taskConfig       = "config"
	taskBackup       = "backup"
	taskRestore      = "restore"
	taskDestroy      = "destroy"
	hostingParallel  = 4
	capacityRetryGap = 30 * time.Second
)

type hostingCreateReq struct {
	ExternalServiceID string            `json:"external_service_id"`
	PoolID            string            `json:"pool_id"`
	TemplateID        string            `json:"template_id"`
	Name              string            `json:"name"`
	Resources         hosting.Resources `json:"resources"`
	Configuration     map[string]string `json:"configuration"`
	// Storage names the storage source for the disk (see the pool's
	// storage list); empty takes the first with room.
	Storage string `json:"storage,omitempty"`
	// CPUClass is shared (default), priority or dedicated.
	CPUClass string `json:"cpu_class,omitempty"`
}

type hostingResizeReq struct {
	VCPU      float64 `json:"vcpu"`
	MemoryMB  int64   `json:"memory_mb"`
	StorageGB int64   `json:"storage_gb"`
}

type hostingConfigReq struct {
	Configuration map[string]string `json:"configuration"`
	Restart       bool              `json:"restart"`
}

// hostingEnqueue stores a task. A repeated idempotency key returns the
// task it first created.
func (s *Server) hostingEnqueue(ctx context.Context, t appdb.HostingTask) (*appdb.HostingTask, bool, *hosting.Error) {
	if t.ID == "" {
		t.ID = newHostingID("tsk_")
	}
	if t.Status == "" {
		t.Status = appdb.HostingTaskQueued
	}
	if t.IdempotencyKey != "" {
		if prev, _ := s.Store.GetHostingTaskByKey(ctx, t.IntegrationID, t.IdempotencyKey); prev != nil {
			if prev.Kind != t.Kind || prev.ServerID != t.ServerID {
				return nil, false, hosting.Errf(hosting.CodeConflict, "the idempotency key was already used for a different request")
			}
			return prev, true, nil
		}
	}
	if err := s.Store.CreateHostingTask(ctx, t); err != nil {
		if errors.Is(err, appdb.ErrHostingDuplicate) {
			if prev, _ := s.Store.GetHostingTaskByKey(ctx, t.IntegrationID, t.IdempotencyKey); prev != nil {
				return prev, true, nil
			}
		}
		return nil, false, hosting.Errf(hosting.CodeRuntime, "the task could not be saved")
	}
	if t.Status == appdb.HostingTaskQueued {
		s.hostingWake()
	}
	return &t, false, nil
}

// RunHostingTasks runs queued tasks until ctx ends. Tasks a restart cut off
// are queued again; every step is safe to repeat.
func (s *Server) RunHostingTasks(ctx context.Context) {
	h := s.hostingInit()
	if cl, _ := s.Store.GetCluster(ctx); cl != nil {
		if running, err := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: cl.ID, Statuses: []string{appdb.HostingTaskRunning}}); err == nil {
			for _, t := range running {
				t.Status = appdb.HostingTaskQueued
				_ = s.Store.UpdateHostingTask(ctx, t)
				log.Printf("hosting: task %s (%s) was cut off by a restart; queued again", t.ID, t.Kind)
			}
		}
	}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		s.hostingDispatch(ctx)
		select {
		case <-ctx.Done():
			return
		case <-h.wake:
		case <-tick.C:
		}
	}
}

func (s *Server) hostingDispatch(ctx context.Context) {
	cl, err := s.Store.GetCluster(ctx)
	if err != nil || cl == nil || !s.hostingEnabled(ctx, cl.ID) {
		return
	}
	queued, err := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: cl.ID, Statuses: []string{appdb.HostingTaskQueued}, Limit: 200})
	if err != nil {
		return
	}
	sort.Slice(queued, func(i, j int) bool { return queued[i].CreatedAt.Before(queued[j].CreatedAt) })
	h := s.hostingInit()
	h.runMu.Lock()
	defer h.runMu.Unlock()
	busy := map[string]bool{}
	for _, sid := range h.inflight {
		if sid != "" {
			busy[sid] = true
		}
	}
	for _, t := range queued {
		if len(h.inflight) >= hostingParallel {
			return
		}
		if _, running := h.inflight[t.ID]; running {
			continue
		}
		// One task at a time per server, in the order they came.
		if t.ServerID != "" && busy[t.ServerID] {
			continue
		}
		if t.Kind == taskCreate && t.ServerID == "" && strings.Contains(string(t.Result), "capacity") && s.now().Sub(t.UpdatedAt) < capacityRetryGap {
			continue
		}
		h.inflight[t.ID] = t.ServerID
		if t.ServerID != "" {
			busy[t.ServerID] = true
		}
		go func(t appdb.HostingTask) {
			defer func() {
				h.runMu.Lock()
				delete(h.inflight, t.ID)
				h.runMu.Unlock()
				s.hostingWake()
			}()
			s.runHostingTask(ctx, t)
		}(t)
	}
}

// RunHostingTaskNow runs one task inline (tests).
func (s *Server) RunHostingTaskNow(ctx context.Context, id string) error {
	cl, err := s.Store.GetCluster(ctx)
	if err != nil || cl == nil {
		return fmt.Errorf("no cluster")
	}
	t, err := s.Store.GetHostingTask(ctx, cl.ID, id)
	if err != nil || t == nil {
		return fmt.Errorf("task not found")
	}
	s.runHostingTask(ctx, *t)
	return nil
}

func (s *Server) runHostingTask(parent context.Context, t appdb.HostingTask) {
	st := s.hostingSettings(parent, t.ClusterID)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), time.Duration(st.TaskTimeoutMinutes)*time.Minute)
	defer cancel()
	now := s.now()
	t.Status = appdb.HostingTaskRunning
	t.Attempts++
	if t.StartedAt == nil {
		t.StartedAt = &now
	}
	_ = s.Store.UpdateHostingTask(ctx, t)

	result, herr := s.execHostingTask(ctx, &t)
	if herr != nil && herr.Code == errWaitCapacityErr.Code {
		t.Status = appdb.HostingTaskQueued
		t.Result = mustJSON(map[string]any{"waiting": "capacity", "message": herr.Message})
		_ = s.Store.UpdateHostingTask(ctx, t)
		return
	}
	fin := s.now()
	t.FinishedAt = &fin
	if herr != nil {
		t.Status = appdb.HostingTaskFailed
		t.ErrorCode, t.Error = herr.Code, herr.Message
		if result != nil {
			t.Result = mustJSON(result)
		}
		_ = s.Store.UpdateHostingTask(ctx, t)
		s.hostingNote(ctx, t.ClusterID, t.IntegrationID, t.ServerID, "system", "task.failed", t.Kind+": "+herr.Message)
		s.hostingEmit(ctx, t.ClusterID, t.IntegrationID, hosting.EventTaskFailed, map[string]any{"task": taskView(t)})
		return
	}
	t.Status = appdb.HostingTaskSucceeded
	t.ErrorCode, t.Error = "", ""
	if result != nil {
		t.Result = mustJSON(result)
	}
	_ = s.Store.UpdateHostingTask(ctx, t)
	s.hostingEmit(ctx, t.ClusterID, t.IntegrationID, hosting.EventTaskSucceeded, map[string]any{"task": taskView(t)})
}

// errWaitCapacityErr marks a queued create that found no room yet.
var errWaitCapacityErr = &hosting.Error{Code: "wait_capacity", Message: "waiting for capacity"}

// hostingTaskEnv is what one task acts on.
type hostingTaskEnv struct {
	task  *appdb.HostingTask
	srv   *appdb.HostingServer
	integ *appdb.HostingIntegration
	pool  *appdb.HostingPool
	game  *appdb.GameServer
	actor string
}

func (s *Server) execHostingTask(ctx context.Context, t *appdb.HostingTask) (map[string]any, *hosting.Error) {
	if t.Kind == taskCreate && t.ServerID == "" {
		if herr := s.hostingReserveQueued(ctx, t); herr != nil {
			return nil, herr
		}
	}
	env := &hostingTaskEnv{task: t, actor: "integration:" + t.IntegrationID}
	if t.DecidedBy != "" && !strings.HasPrefix(t.DecidedBy, "integration:") {
		env.actor = t.DecidedBy
	}
	var err error
	if env.srv, err = s.Store.GetHostingServer(ctx, t.ClusterID, t.ServerID); err != nil || env.srv == nil {
		return nil, hosting.Errf(hosting.CodeNotFound, "the managed server no longer exists")
	}
	if env.srv.ReleasedAt != nil && t.Kind != taskDestroy {
		return nil, hosting.Errf(hosting.CodeConflict, "the server has been destroyed")
	}
	env.integ, _ = s.Store.GetHostingIntegration(ctx, t.ClusterID, env.srv.IntegrationID)
	env.pool, _ = s.Store.GetHostingPool(ctx, t.ClusterID, env.srv.PoolID)
	if env.integ == nil || env.pool == nil {
		return nil, hosting.Errf(hosting.CodeNotFound, "the server's integration or pool is gone")
	}
	if env.srv.GameServerID != "" {
		env.game, _ = s.Store.GetGameServer(ctx, t.ClusterID, env.srv.GameServerID)
	}
	if t.Kind != taskCreate && t.Kind != taskDestroy && env.game == nil {
		return nil, hosting.Errf(hosting.CodeConflict, "the server has no game server behind it (it was never provisioned or was removed)")
	}
	switch t.Kind {
	case taskCreate:
		return s.hostingProvision(ctx, env)
	case taskStart, taskStop, taskRestart:
		return s.hostingPowerTask(ctx, env, t.Kind)
	case taskSuspend:
		return s.hostingSuspend(ctx, env)
	case taskResume:
		return s.hostingResume(ctx, env)
	case taskReinstall:
		return s.hostingReinstall(ctx, env)
	case taskResize:
		return s.hostingResize(ctx, env)
	case taskConfig:
		return s.hostingConfig(ctx, env)
	case taskBackup:
		return s.hostingBackup(ctx, env)
	case taskRestore:
		return s.hostingRestore(ctx, env)
	case taskDestroy:
		return s.hostingDestroy(ctx, env)
	}
	return nil, hosting.Errf(hosting.CodeUnsupported, "task kind %q is not supported", t.Kind)
}

// hostingReserveQueued places a create that was queued for capacity.
func (s *Server) hostingReserveQueued(ctx context.Context, t *appdb.HostingTask) *hosting.Error {
	var req hostingCreateReq
	if err := json.Unmarshal(t.Request, &req); err != nil {
		return hosting.Errf(hosting.CodeInvalidRequest, "the stored request is unreadable")
	}
	integ, _ := s.Store.GetHostingIntegration(ctx, t.ClusterID, t.IntegrationID)
	if integ == nil {
		return hosting.Errf(hosting.CodeNotFound, "the integration is gone")
	}
	srv, herr := s.hostingReserve(ctx, *integ, req)
	if herr != nil {
		if herr.Code == hosting.CodeCapacity {
			return &hosting.Error{Code: errWaitCapacityErr.Code, Message: herr.Message}
		}
		return herr
	}
	t.ServerID = srv.ID
	_ = s.Store.UpdateHostingTask(ctx, *t)
	return nil
}

// hostingReserve validates a create and, under the reservation lock,
// places it and writes its reservation.
func (s *Server) hostingReserve(ctx context.Context, integ appdb.HostingIntegration, req hostingCreateReq) (*appdb.HostingServer, *hosting.Error) {
	h := s.hostingInit()
	h.mu.Lock()
	defer h.mu.Unlock()
	if prev, _ := s.Store.GetHostingServerByExternal(ctx, integ.ID, req.ExternalServiceID); prev != nil {
		return nil, hosting.Errf(hosting.CodeConflict, "a server for external service %s already exists", req.ExternalServiceID)
	}
	pool, _ := s.Store.GetHostingPool(ctx, integ.ClusterID, req.PoolID)
	if pool == nil {
		return nil, hosting.Errf(hosting.CodeNotFound, "pool %s does not exist", req.PoolID)
	}
	snap, err := s.hostingSnapshot(ctx, integ.ClusterID)
	if err != nil {
		return nil, hosting.Errf(hosting.CodeRuntime, "capacity could not be read")
	}
	at, herr := snap.Place(hosting.PlaceInput{Integration: integ, Pool: *pool, Want: req.Resources, Storage: req.Storage, CPUClass: req.CPUClass})
	if herr != nil {
		return nil, herr
	}
	srv := appdb.HostingServer{
		ID: newHostingID("srv_"), ClusterID: integ.ClusterID, IntegrationID: integ.ID, PoolID: pool.ID,
		ExternalServiceID: req.ExternalServiceID, NodeID: at.NodeID, TemplateID: req.TemplateID,
		Status: appdb.HostingServerProvisioning, VCPU: hosting.CPU(req.Resources.VCPU), MemoryMB: req.Resources.MemoryMB, StorageGB: req.Resources.StorageGB,
		Spec: appdb.HostingServerSpec{Name: req.Name, Configuration: req.Configuration, StorageSource: at.Storage,
			CPUClass: cpuClassOrEmpty(req.CPUClass), Cores: at.Cores},
	}
	if err := s.Store.CreateHostingServer(ctx, srv); err != nil {
		if errors.Is(err, appdb.ErrHostingDuplicate) {
			return nil, hosting.Errf(hosting.CodeConflict, "a server for external service %s already exists", req.ExternalServiceID)
		}
		return nil, hosting.Errf(hosting.CodeRuntime, "the reservation could not be saved")
	}
	return &srv, nil
}

func (s *Server) saveHostingServer(ctx context.Context, srv *appdb.HostingServer) {
	if err := s.Store.UpdateHostingServer(ctx, *srv); err != nil {
		log.Printf("hosting: save server %s: %v", srv.ID, err)
	}
}

// cpuClassOrEmpty stores shared as empty, as servers made before classes.
func cpuClassOrEmpty(c string) string {
	if c == gameserver.CPUShared {
		return ""
	}
	return c
}

// wholeCPUs is a managed server's CPU limit as the game server records it:
// whole cores, rounded up. The container gets the exact fraction.
func wholeCPUs(v float64) int { return max(int(math.Ceil(v-1e-9)), 1) }

func runtimeErr(err error) *hosting.Error {
	return hosting.Errf(hosting.CodeRuntime, "%s", gameserver.HumanError(err.Error()))
}

// hostingProvision deploys a reserved server: disk with its hard limit,
// game server row, install, start. Every step checks what is already done,
// so a task cut off by a restart continues where it stopped.
func (s *Server) hostingProvision(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv := env.srv
	var req hostingCreateReq
	_ = json.Unmarshal(env.task.Request, &req)
	ops := s.hostedOps()
	if ops == nil {
		return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeUnsupported, "this game host cannot enforce disk limits, so it cannot host managed servers"))
	}
	if st, err := s.gameRuntimeStatus(ctx, srv.ClusterID, srv.NodeID, true); err != nil {
		return nil, s.hostingAbandon(ctx, env, runtimeErr(err))
	} else if !st.Ready {
		return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeRuntime, "the game runtime on the server's node is not ready: %s", firstNonEmptyStr(st.Reason, "Docker is not running")))
	}
	tmpl, err := s.resolveTemplate(ctx, srv.ClusterID, srv.TemplateID)
	if err != nil {
		return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeInvalidRequest, "template %s is not available", srv.TemplateID))
	}
	if env.task.Attempts == 1 {
		s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerProvisioning, map[string]any{"server": s.hostingServerView(ctx, *srv, false)})
	}
	if srv.GameServerID == "" {
		srv.GameServerID = uuid.NewString()
		s.saveHostingServer(ctx, srv)
	}
	gid := srv.GameServerID
	if s.isSecondaryNode(ctx, srv.ClusterID, srv.NodeID) {
		s.assignGameNode(gid, srv.NodeID)
	}
	if env.game == nil {
		if !srv.Spec.DiskReady {
			base, err := s.hostingSourceBase(ctx, srv.ClusterID, srv.Spec.StorageSource)
			if err != nil {
				return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeRuntime, "the storage for the disk could not be prepared: %s", gameserver.HumanError(err.Error())))
			}
			if err := ops.PlaceData(ctx, gid, base); err != nil {
				return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeRuntime, "the disk could not be placed: %s", gameserver.HumanError(err.Error())))
			}
			if err := ops.SetDiskLimit(ctx, gid, srv.StorageGB*gib, false); err != nil {
				return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeRuntime, "the disk could not be created: %s", gameserver.HumanError(err.Error())))
			}
			srv.Spec.DiskReady = true
			s.saveHostingServer(ctx, srv)
		}
		cfg := map[string]string{}
		for k, v := range srv.Spec.Configuration {
			cfg[k] = v
		}
		ports, portEnv, herr := s.hostingAllocatePorts(ctx, srv.ClusterID, srv.NodeID, *env.pool, tmpl, "")
		if herr != nil {
			return nil, s.hostingAbandon(ctx, env, herr)
		}
		for k, v := range portEnv {
			cfg[k] = v
		}
		plan := s.planGameServer(ctx, srv.ClusterID, tmpl, createGameReq{
			Name: srv.Spec.Name, TemplateID: tmpl.ID, NodeID: srv.NodeID, Env: cfg, Ports: ports,
			CPUs: wholeCPUs(srv.VCPU), MemoryBytes: mbBytes(srv.MemoryMB), DiskBytes: srv.StorageGB * gib,
		})
		if !plan.OK {
			return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeInvalidConfig, "%s", strings.Join(plan.Errors, "; ")))
		}
		dir, err := s.gameHost().EnsureData(ctx, gid)
		if err != nil {
			return nil, s.hostingAbandon(ctx, env, runtimeErr(err))
		}
		name := firstNonEmptyStr(srv.Spec.Name, tmpl.Name+" "+srv.ExternalServiceID)
		row := appdb.GameServer{
			ID: gid, ClusterID: srv.ClusterID, NodeID: plan.nodeID, OwnerUserID: env.integ.CreatedBy,
			Name: sanitizeGameName(name), Notes: fmt.Sprintf("Managed by hosting integration %s (external service %s). Change it from Hosting.", env.integ.Name, srv.ExternalServiceID),
			TemplateID: tmpl.ID, TemplateName: tmpl.Name, Game: tmpl.Game, Implementation: tmpl.Implementation, Family: tmpl.Family,
			Status: gameserver.StatusPending, DesiredPower: "stopped", Image: plan.Image, ImageLabel: plan.ImageLabel,
			Startup: tmpl.Startup, EnvJSON: mustJSON(plan.env), PortsJSON: mustJSON(plan.Ports),
			CPUs: wholeCPUs(srv.VCPU), MemoryBytes: mbBytes(srv.MemoryMB), DiskBytes: srv.StorageGB * gib, Capabilities: mustJSON(tmpl.Capabilities),
			DataDir: dir, Autostart: true, CreatedAt: s.now(), UpdatedAt: s.now(),
		}
		if err := s.Store.CreateGameServer(ctx, row); err != nil {
			return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeRuntime, "the game server could not be saved"))
		}
		env.game = &row
		srv.Status = appdb.HostingServerInstalling
		s.saveHostingServer(ctx, srv)
		s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.deploying", fmt.Sprintf("%s on node %s with %s", tmpl.Name, srv.NodeID, fmtRes(hosting.ServerResources(*srv))))
	}
	g := env.game
	if g.Status != gameserver.StatusReady && g.Status != gameserver.StatusStopped && g.Status != gameserver.StatusRunning {
		srv.Status = appdb.HostingServerInstalling
		s.saveHostingServer(ctx, srv)
		s.installGame(*g, tmpl)
		if g, _ = s.Store.GetGameServer(ctx, srv.ClusterID, gid); g == nil {
			return nil, hosting.Errf(hosting.CodeRuntime, "the game server disappeared during install")
		}
		if g.Status != gameserver.StatusReady {
			return nil, s.hostingAbandon(ctx, env, hosting.Errf(hosting.CodeRuntime, "install failed: %s", firstNonEmptyStr(g.ErrorHuman, g.Status)))
		}
	}
	if herr := s.hostingGamePower(ctx, g, "start"); herr != nil {
		return nil, s.hostingAbandon(ctx, env, herr)
	}
	srv.Status = appdb.HostingServerRunning
	srv.LastError = ""
	s.saveHostingServer(ctx, srv)
	view := s.hostingServerView(ctx, *srv, false)
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.provisioned", "Provisioned and started")
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerProvisioned, map[string]any{"server": view})
	return map[string]any{"server": view}, nil
}

// hostingAllocatePorts picks collision-free host ports inside the pool's
// ranges. skipGame leaves one server's own ports out (none on create).
func (s *Server) hostingAllocatePorts(ctx context.Context, clusterID, nodeID string, pool appdb.HostingPool, tmpl gameserver.Template, skipGame string) ([]gameserver.Port, map[string]string, *hosting.Error) {
	used := map[string]string{}
	rows, _ := s.Store.ListGameServers(ctx, clusterID)
	for _, row := range rows {
		if row.ID == skipGame {
			continue
		}
		var ports []gameserver.Port
		_ = json.Unmarshal(row.PortsJSON, &ports)
		for _, p := range ports {
			used[gameserver.PortKey(gameserver.HostPortOf(p), p.Protocol)] = row.Name
		}
	}
	rt := s.gameRuntime()
	probe := gameserver.PortProbe(gameserver.LocalPortFree)
	if rt.Run != nil || s.isSecondaryNode(ctx, clusterID, nodeID) {
		probe = nil // a fake runtime in tests, or another node's ports
	}
	plan, err := gameserver.AllocatePortsInRange(tmpl, used, probe, rt.NetworkMode == "host",
		gameserver.PortRange{From: pool.Spec.TCPPorts.From, To: pool.Spec.TCPPorts.To},
		gameserver.PortRange{From: pool.Spec.UDPPorts.From, To: pool.Spec.UDPPorts.To})
	if err != nil {
		return nil, nil, hosting.Errf(hosting.CodeCapacity, "%s", err.Error())
	}
	return plan.Ports, plan.Env, nil
}

// hostingAbandon cleans up a failed deployment and releases its
// reservation once the workload is confirmed gone. When cleanup fails the
// reservation is kept and the server is marked failed.
func (s *Server) hostingAbandon(ctx context.Context, env *hostingTaskEnv, cause *hosting.Error) *hosting.Error {
	srv := env.srv
	srv.LastError = cause.Message
	if gone, why := s.hostingRemoveWorkload(ctx, srv); !gone {
		srv.Status = appdb.HostingServerFailed
		srv.LastError = cause.Message + " (cleanup failed: " + why + "; the reservation is kept until it is removed)"
		s.saveHostingServer(ctx, srv)
		s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, "system", "server.provision_failed", srv.LastError)
		s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerProvisionFail, map[string]any{"server": s.hostingServerView(ctx, *srv, false), "error": cause})
		return cause
	}
	now := s.now()
	srv.Status = appdb.HostingServerFailed
	srv.ReleasedAt = &now
	s.saveHostingServer(ctx, srv)
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, "system", "server.provision_failed", cause.Message+" (cleaned up; reservation released)")
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerProvisionFail, map[string]any{"server": s.hostingServerView(ctx, *srv, false), "error": cause})
	return cause
}

// hostingRemoveWorkload removes a managed server's game server, data and
// backups, and reports whether it is confirmed absent.
func (s *Server) hostingRemoveWorkload(ctx context.Context, srv *appdb.HostingServer) (bool, string) {
	gid := srv.GameServerID
	if gid == "" {
		return true, ""
	}
	host := s.gameHost()
	_ = host.Kill(ctx, gid)
	if host.Running(ctx, gid) {
		return false, "the server is still running"
	}
	s.removeWorkshopSync(ctx, gid)
	if backups, err := s.Store.ListGameBackups(ctx, gid); err == nil {
		for _, b := range backups {
			if err := host.DeleteBackup(ctx, gid, b.ID); err == nil {
				_ = s.Store.DeleteGameBackup(ctx, gid, b.ID)
			}
		}
	}
	if err := host.RemoveData(ctx, gid); err != nil {
		return false, "its data could not be removed: " + gameserver.HumanError(err.Error())
	}
	if ops := s.hostedOps(); ops != nil {
		if err := ops.PurgeBackups(ctx, gid); err != nil {
			return false, "its backups could not be removed: " + gameserver.HumanError(err.Error())
		}
	}
	// A create that failed early never wrote the row; that is not an error.
	if g, _ := s.Store.GetGameServer(ctx, srv.ClusterID, gid); g != nil {
		if err := s.Store.DeleteGameServer(ctx, srv.ClusterID, gid); err != nil {
			return false, "its record could not be removed"
		}
	}
	if g, _ := s.Store.GetGameServer(ctx, srv.ClusterID, gid); g != nil || host.Running(ctx, gid) {
		return false, "it is still present"
	}
	return true, ""
}

// hostingGamePower starts or stops a game server and saves it. A start
// waits until the server runs (a build may download first).
func (s *Server) hostingGamePower(ctx context.Context, g *appdb.GameServer, action string) *hosting.Error {
	host := s.gameHost()
	stop := func() {
		_ = host.StopGraceful(ctx, g.ID, s.gameStopCommand(ctx, g), s.gameStopTimeout(ctx, g))
		g.Status = gameserver.StatusStopped
		g.DesiredPower = "stopped"
		g.ContainerID = ""
	}
	start := func() *hosting.Error {
		if st, err := s.gameRuntimeStatus(ctx, g.ClusterID, g.NodeID, false); err != nil {
			return runtimeErr(err)
		} else if !st.Ready {
			return hosting.Errf(hosting.CodeRuntime, "the game runtime on the server's node is not ready: %s", firstNonEmptyStr(st.Reason, "Docker is not running"))
		}
		preparing, err := s.startOrPrepare(ctx, host, g)
		if err != nil {
			g.Status = gameserver.StatusFailed
			g.ErrorRaw, g.ErrorHuman = err.Error(), gameserver.HumanError(err.Error())
			_ = s.Store.UpdateGameServer(ctx, *g)
			return runtimeErr(err)
		}
		if preparing {
			for {
				select {
				case <-ctx.Done():
					return hosting.Errf(hosting.CodeRuntime, "the server did not start in time")
				case <-time.After(3 * time.Second):
				}
				cur, _ := s.Store.GetGameServer(ctx, g.ClusterID, g.ID)
				if cur == nil {
					return hosting.Errf(hosting.CodeRuntime, "the game server disappeared")
				}
				*g = *cur
				if g.Status == gameserver.StatusRunning {
					return nil
				}
				if g.Status == gameserver.StatusFailed {
					return hosting.Errf(hosting.CodeRuntime, "%s", firstNonEmptyStr(g.ErrorHuman, "the server failed to start"))
				}
			}
		}
		g.ErrorHuman, g.ErrorRaw = "", ""
		return nil
	}
	var herr *hosting.Error
	switch action {
	case "start":
		herr = start()
	case "stop":
		stop()
	case "restart":
		stop()
		herr = start()
	}
	g.UpdatedAt = s.now()
	if herr == nil {
		_ = s.Store.UpdateGameServer(ctx, *g)
	}
	return herr
}

func (s *Server) hostingPowerTask(ctx context.Context, env *hostingTaskEnv, action string) (map[string]any, *hosting.Error) {
	srv := env.srv
	if srv.Status == appdb.HostingServerSuspended && action != taskStop {
		return nil, hosting.Errf(hosting.CodeConflict, "the server is suspended; resume it first")
	}
	if gameInstalling(env.game) {
		return nil, hosting.Errf(hosting.CodeConflict, "the server is still installing")
	}
	if herr := s.hostingGamePower(ctx, env.game, action); herr != nil {
		srv.Status, srv.LastError = appdb.HostingServerFailed, herr.Message
		s.saveHostingServer(ctx, srv)
		s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerFailed, map[string]any{"server": s.hostingServerView(ctx, *srv, false), "error": herr})
		return nil, herr
	}
	event := map[string]string{taskStart: hosting.EventServerStarted, taskStop: hosting.EventServerStopped, taskRestart: hosting.EventServerRestarted}[action]
	if srv.Status != appdb.HostingServerSuspended {
		srv.Status = appdb.HostingServerRunning
		if action == taskStop {
			srv.Status = appdb.HostingServerStopped
		}
	}
	if action != taskStop {
		srv.Spec.PendingRestart = false
	}
	srv.LastError = ""
	s.saveHostingServer(ctx, srv)
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server."+action, "Power "+action)
	view := s.hostingServerView(ctx, *srv, false)
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, event, map[string]any{"server": view})
	return map[string]any{"server": view}, nil
}

// hostingSuspend stops the server and keeps its reservation, ports and
// data. Only resume (or destroy) changes it again.
func (s *Server) hostingSuspend(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv := env.srv
	if srv.Status != appdb.HostingServerSuspended {
		srv.Spec.SuspendedPower = env.game.DesiredPower
		if herr := s.hostingGamePower(ctx, env.game, "stop"); herr != nil {
			return nil, herr
		}
		env.game.Autostart = false
		_ = s.Store.UpdateGameServer(ctx, *env.game)
		srv.Status = appdb.HostingServerSuspended
		s.saveHostingServer(ctx, srv)
		s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.suspended", "Suspended; reservation kept")
	}
	view := s.hostingServerView(ctx, *srv, false)
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerSuspended, map[string]any{"server": view})
	return map[string]any{"server": view}, nil
}

func (s *Server) hostingResume(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv := env.srv
	if srv.Status != appdb.HostingServerSuspended {
		return nil, hosting.Errf(hosting.CodeConflict, "the server is not suspended")
	}
	env.game.Autostart = true
	_ = s.Store.UpdateGameServer(ctx, *env.game)
	srv.Status = appdb.HostingServerStopped
	if srv.Spec.SuspendedPower == "running" {
		if herr := s.hostingGamePower(ctx, env.game, "start"); herr != nil {
			srv.LastError = herr.Message
			s.saveHostingServer(ctx, srv)
			return nil, herr
		}
		srv.Status = appdb.HostingServerRunning
	}
	srv.Spec.SuspendedPower = ""
	s.saveHostingServer(ctx, srv)
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.resumed", "Resumed")
	view := s.hostingServerView(ctx, *srv, false)
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerResumed, map[string]any{"server": view})
	return map[string]any{"server": view}, nil
}

// pruneRollbacks keeps only the newest rollback of a managed server, so
// rollbacks never eat into disk nobody sold.
func (s *Server) pruneRollbacks(ctx context.Context, gid string) {
	backups, err := s.Store.ListGameBackups(ctx, gid)
	if err != nil {
		return
	}
	var rollbacks []appdb.GameBackup
	for _, b := range backups {
		if strings.HasPrefix(b.Reason, "pre-") {
			rollbacks = append(rollbacks, b)
		}
	}
	sort.Slice(rollbacks, func(i, j int) bool { return rollbacks[i].CreatedAt.After(rollbacks[j].CreatedAt) })
	for _, b := range rollbacks[min(1, len(rollbacks)):] {
		if s.gameHost().DeleteBackup(ctx, gid, b.ID) == nil {
			_ = s.Store.DeleteGameBackup(ctx, gid, b.ID)
		}
	}
}

func (s *Server) hostingReinstall(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv, g := env.srv, env.game
	if srv.Status == appdb.HostingServerSuspended {
		return nil, hosting.Errf(hosting.CodeConflict, "the server is suspended; resume it first")
	}
	tmpl, err := s.resolveTemplate(ctx, g.ClusterID, g.TemplateID)
	if err != nil {
		return nil, hosting.Errf(hosting.CodeRuntime, "the template is no longer available")
	}
	wasRunning := g.DesiredPower == "running"
	if herr := s.hostingGamePower(ctx, g, "stop"); herr != nil {
		return nil, herr
	}
	s.createRollback(ctx, *g, "pre-reinstall")
	s.pruneRollbacks(ctx, g.ID)
	g.Status = gameserver.StatusPending
	_ = s.Store.UpdateGameServer(ctx, *g)
	srv.Status = appdb.HostingServerInstalling
	s.saveHostingServer(ctx, srv)
	s.installGame(*g, tmpl)
	cur, _ := s.Store.GetGameServer(ctx, g.ClusterID, g.ID)
	if cur == nil || cur.Status != gameserver.StatusReady {
		msg := "reinstall failed"
		if cur != nil {
			msg += ": " + firstNonEmptyStr(cur.ErrorHuman, cur.Status)
		}
		srv.Status, srv.LastError = appdb.HostingServerFailed, msg
		s.saveHostingServer(ctx, srv)
		return nil, hosting.Errf(hosting.CodeRuntime, "%s", msg)
	}
	srv.Status = appdb.HostingServerStopped
	if wasRunning {
		if herr := s.hostingGamePower(ctx, cur, "start"); herr != nil {
			srv.LastError = herr.Message
			s.saveHostingServer(ctx, srv)
			return nil, herr
		}
		srv.Status = appdb.HostingServerRunning
	}
	srv.LastError = ""
	s.saveHostingServer(ctx, srv)
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.reinstalled", "Reinstalled")
	view := s.hostingServerView(ctx, *srv, false)
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerReinstalled, map[string]any{"server": view})
	return map[string]any{"server": view}, nil
}

// hostingResize changes a server's vCPU, memory and disk. The reservation
// grows before anything is applied and shrinks only after; a failure rolls
// every applied change back. Memory never drops below what the server uses
// and the disk never below what its data needs. Nothing restarts the
// server: when a change can only apply at the next start, the result says so.
func (s *Server) hostingResize(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv, g := env.srv, env.game
	var req hostingResizeReq
	_ = json.Unmarshal(env.task.Request, &req)
	old := hosting.ServerResources(*srv)
	want := old
	if req.VCPU > 0 {
		want.VCPU = req.VCPU
	}
	if req.MemoryMB > 0 {
		want.MemoryMB = req.MemoryMB
	}
	if req.StorageGB > 0 {
		want.StorageGB = req.StorageGB
	}
	if want == old {
		return map[string]any{"server": s.hostingServerView(ctx, *srv, false), "changed": false, "restart_required": false}, nil
	}
	ops := s.hostedOps()
	if ops == nil {
		return nil, hosting.Errf(hosting.CodeUnsupported, "this game host cannot change limits")
	}
	host := s.gameHost()
	running := host.Running(ctx, g.ID)
	if want.MemoryMB < old.MemoryMB && running {
		u, err := ops.Usage(ctx, g.ID)
		if err != nil {
			return nil, hosting.Errf(hosting.CodeConflict, "memory use cannot be measured right now, so memory can only be lowered while the server is stopped")
		}
		if floor := u.MemoryBytes + u.MemoryBytes/10; mbBytes(want.MemoryMB) < floor {
			return nil, hosting.Errf(hosting.CodeConflict, "the server uses %d MB now; memory cannot go below that (plus 10%% headroom) while it runs", u.MemoryBytes>>20)
		}
	}
	if want.StorageGB < old.StorageGB && running {
		return nil, hosting.Errf(hosting.CodeConflict, "the disk can only shrink while the server is stopped")
	}
	// Reserve the larger of old and new in every dimension.
	h := s.hostingInit()
	h.mu.Lock()
	snap, err := s.hostingSnapshot(ctx, srv.ClusterID)
	if err != nil {
		h.mu.Unlock()
		return nil, hosting.Errf(hosting.CodeRuntime, "capacity could not be read")
	}
	at, herr := snap.Place(hosting.PlaceInput{Integration: *env.integ, Pool: *env.pool, Want: want, Replace: srv, CPUClass: srv.Spec.CPUClass})
	if herr != nil {
		h.mu.Unlock()
		s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerResizeFailed, map[string]any{"server": s.hostingServerView(ctx, *srv, false), "error": herr})
		return nil, herr
	}
	// A dedicated server's cores: it keeps its own first, so the new set is
	// a prefix of the old or the old plus more; hold the larger meanwhile.
	oldCores := append([]int(nil), srv.Spec.Cores...)
	newCores := at.Cores
	dedicated := srv.Spec.CPUClass == gameserver.CPUDedicated
	if dedicated && len(newCores) > len(oldCores) {
		srv.Spec.Cores = newCores
	}
	peak := hosting.Resources{VCPU: max(old.VCPU, want.VCPU), MemoryMB: max(old.MemoryMB, want.MemoryMB), StorageGB: max(old.StorageGB, want.StorageGB)}
	srv.VCPU, srv.MemoryMB, srv.StorageGB = peak.VCPU, peak.MemoryMB, peak.StorageGB
	s.saveHostingServer(ctx, srv)
	h.mu.Unlock()

	cpuset := func(cores []int) string {
		if !dedicated {
			return ""
		}
		return gameserver.FormatCPUList(cores)
	}
	revert := func(herr *hosting.Error) (map[string]any, *hosting.Error) {
		h.mu.Lock()
		srv.VCPU, srv.MemoryMB, srv.StorageGB = old.VCPU, old.MemoryMB, old.StorageGB
		srv.Spec.Cores = oldCores
		s.saveHostingServer(ctx, srv)
		h.mu.Unlock()
		s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.resize_failed", herr.Message+" (rolled back to "+fmtRes(old)+")")
		s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerResizeFailed, map[string]any{"server": s.hostingServerView(ctx, *srv, false), "error": herr})
		return nil, herr
	}
	restartRequired := false
	cpuMemChanged := want.VCPU != old.VCPU || want.MemoryMB != old.MemoryMB
	if cpuMemChanged && running {
		if err := ops.UpdateLimits(ctx, g.ID, want.VCPU, mbBytes(want.MemoryMB), true, cpuset(newCores)); err != nil {
			shrinks := want.VCPU < old.VCPU || want.MemoryMB < old.MemoryMB
			if shrinks {
				return revert(hosting.Errf(hosting.CodeRuntime, "the limits could not be lowered while running: %s", gameserver.HumanError(err.Error())))
			}
			// A larger limit that cannot apply live is still safe to
			// promise: the reservation already holds it.
			restartRequired = true
		}
	}
	if want.StorageGB != old.StorageGB {
		if err := ops.SetDiskLimit(ctx, g.ID, want.StorageGB*gib, running); err != nil {
			if cpuMemChanged && running && !restartRequired {
				_ = ops.UpdateLimits(ctx, g.ID, old.VCPU, mbBytes(old.MemoryMB), true, cpuset(oldCores))
			}
			return revert(hosting.Errf(hosting.CodeRuntime, "the disk could not be resized: %s", gameserver.HumanError(err.Error())))
		}
	}
	g.CPUs, g.MemoryBytes, g.DiskBytes = wholeCPUs(want.VCPU), mbBytes(want.MemoryMB), want.StorageGB*gib
	g.UpdatedAt = s.now()
	_ = s.Store.UpdateGameServer(ctx, *g)
	h.mu.Lock()
	srv.VCPU, srv.MemoryMB, srv.StorageGB = want.VCPU, want.MemoryMB, want.StorageGB
	if dedicated {
		srv.Spec.Cores = newCores
	}
	srv.Spec.PendingRestart = srv.Spec.PendingRestart || restartRequired
	s.saveHostingServer(ctx, srv)
	h.mu.Unlock()
	detail := fmtRes(old) + " -> " + fmtRes(want)
	if restartRequired {
		detail += " (CPU/memory apply at the next restart)"
	}
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.resized", detail)
	view := s.hostingServerView(ctx, *srv, false)
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerResized, map[string]any{"server": view, "previous": old, "restart_required": restartRequired})
	return map[string]any{"server": view, "changed": true, "previous": old, "restart_required": restartRequired, "applied_live": running && !restartRequired}, nil
}

func (s *Server) hostingConfig(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv, g := env.srv, env.game
	var req hostingConfigReq
	_ = json.Unmarshal(env.task.Request, &req)
	tmpl, err := s.resolveTemplate(ctx, g.ClusterID, g.TemplateID)
	if err != nil {
		return nil, hosting.Errf(hosting.CodeRuntime, "the template is no longer available")
	}
	if herr := checkHostingConfig(tmpl, req.Configuration); herr != nil {
		return nil, herr
	}
	vars := map[string]string{}
	_ = json.Unmarshal(g.EnvJSON, &vars)
	for k, v := range req.Configuration {
		vars[k] = v
	}
	if err := gameserver.ValidateEnv(tmpl, vars); err != nil {
		return nil, hosting.Errf(hosting.CodeInvalidConfig, "%s", err.Error())
	}
	g.EnvJSON = mustJSON(vars)
	g.UpdatedAt = s.now()
	_ = s.Store.UpdateGameServer(ctx, *g)
	if srv.Spec.Configuration == nil {
		srv.Spec.Configuration = map[string]string{}
	}
	for k, v := range req.Configuration {
		srv.Spec.Configuration[k] = v
	}
	running := s.gameHost().Running(ctx, g.ID)
	restarted := false
	if running && req.Restart && srv.Status != appdb.HostingServerSuspended {
		if herr := s.hostingGamePower(ctx, g, "restart"); herr != nil {
			return nil, herr
		}
		restarted = true
		srv.Spec.PendingRestart = false
	} else if running {
		srv.Spec.PendingRestart = true
	}
	s.saveHostingServer(ctx, srv)
	keys := make([]string, 0, len(req.Configuration))
	for k := range req.Configuration {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.config_changed", "Changed "+strings.Join(keys, ", "))
	view := s.hostingServerView(ctx, *srv, false)
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerConfigChanged, map[string]any{"server": view, "keys": keys})
	return map[string]any{"server": view, "restarted": restarted, "restart_required": srv.Spec.PendingRestart}, nil
}

// hostingBackupCount counts a server's backups, rollbacks left out.
func (s *Server) hostingBackupCount(ctx context.Context, gid string) int {
	backups, _ := s.Store.ListGameBackups(ctx, gid)
	n := 0
	for _, b := range backups {
		if !strings.HasPrefix(b.Reason, "pre-") {
			n++
		}
	}
	return n
}

func (s *Server) hostingBackup(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv, g := env.srv, env.game
	allowed := env.pool.Spec.BackupsPerServer
	if allowed <= 0 {
		return nil, hosting.Errf(hosting.CodeLimitExceeded, "this pool has no backup allowance")
	}
	if s.hostingBackupCount(ctx, g.ID) >= allowed {
		return nil, hosting.Errf(hosting.CodeLimitExceeded, "the server already has its %d allowed backups; delete one first", allowed)
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(env.task.Request, &req)
	b, err := s.snapshotBackup(ctx, *g, firstNonEmptyStr(req.Name, "Backup"), "hosting")
	if err != nil {
		herr := runtimeErr(err)
		s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerBackupFailed, map[string]any{"server_id": srv.ID, "external_service_id": srv.ExternalServiceID, "error": herr})
		return nil, herr
	}
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.backup", "Backup "+b.Name)
	out := map[string]any{"id": b.ID, "name": b.Name, "bytes": b.Bytes, "created_at": b.CreatedAt.UTC().Format(time.RFC3339)}
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerBackupDone, map[string]any{"server_id": srv.ID, "external_service_id": srv.ExternalServiceID, "backup": out})
	return map[string]any{"backup": out}, nil
}

func (s *Server) hostingRestore(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv, g := env.srv, env.game
	var req struct {
		BackupID string `json:"backup_id"`
	}
	_ = json.Unmarshal(env.task.Request, &req)
	b, _ := s.Store.GetGameBackup(ctx, g.ID, req.BackupID)
	if b == nil || strings.HasPrefix(b.Reason, "pre-") {
		return nil, hosting.Errf(hosting.CodeNotFound, "backup %s does not exist", req.BackupID)
	}
	if srv.Status == appdb.HostingServerSuspended {
		return nil, hosting.Errf(hosting.CodeConflict, "the server is suspended; resume it first")
	}
	wasRunning := g.DesiredPower == "running"
	if herr := s.hostingGamePower(ctx, g, "stop"); herr != nil {
		return nil, herr
	}
	s.createRollback(ctx, *g, "pre-restore")
	s.pruneRollbacks(ctx, g.ID)
	if err := s.gameHost().RestoreBackup(ctx, g.ID, b.ID); err != nil {
		return nil, runtimeErr(err)
	}
	srv.Status = appdb.HostingServerStopped
	if wasRunning {
		if herr := s.hostingGamePower(ctx, g, "start"); herr != nil {
			return nil, herr
		}
		srv.Status = appdb.HostingServerRunning
	}
	s.saveHostingServer(ctx, srv)
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.restored", "Restored "+b.Name)
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerRestored, map[string]any{"server": s.hostingServerView(ctx, *srv, false), "backup_id": b.ID})
	return map[string]any{"restored": b.ID}, nil
}

// hostingDestroy removes the server and releases its reservation only once
// the workload is confirmed gone.
func (s *Server) hostingDestroy(ctx context.Context, env *hostingTaskEnv) (map[string]any, *hosting.Error) {
	srv := env.srv
	if srv.ReleasedAt != nil {
		return map[string]any{"destroyed": true}, nil
	}
	srv.Status = appdb.HostingServerDestroying
	s.saveHostingServer(ctx, srv)
	if gone, why := s.hostingRemoveWorkload(ctx, srv); !gone {
		srv.Status, srv.LastError = appdb.HostingServerFailed, "destroy did not finish: "+why
		s.saveHostingServer(ctx, srv)
		return nil, hosting.Errf(hosting.CodeRuntime, "destroy did not finish: %s; the reservation is kept", why)
	}
	h := s.hostingInit()
	h.mu.Lock()
	now := s.now()
	srv.Status = appdb.HostingServerDestroyed
	srv.ReleasedAt = &now
	srv.LastError = ""
	s.saveHostingServer(ctx, srv)
	h.mu.Unlock()
	s.hostingNote(ctx, srv.ClusterID, srv.IntegrationID, srv.ID, env.actor, "server.destroyed", "Destroyed; reservation released")
	s.hostingEmit(ctx, srv.ClusterID, srv.IntegrationID, hosting.EventServerDestroyed, map[string]any{"server": s.hostingServerView(ctx, *srv, false)})
	return map[string]any{"destroyed": true}, nil
}
