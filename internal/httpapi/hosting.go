package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/features"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
	"github.com/no-dal/ndl-ce/internal/storage"
)

// Hosting provider integration (Add Features > Hosting Provider
// Integration). External platforms use their own keys on /api/hosting/v1;
// admins manage integrations, pools and servers on /api/v1/hosting.

const workloadGameServer = "game_server"

// hostingState is the integration's in-process state.
type hostingState struct {
	// mu is the reservation lock. Every capacity decision is made on a
	// snapshot taken under it and written before it is released, so two
	// requests can never both take the last of something. The control
	// plane holds the cluster's single writer lease, so this process is
	// the only one making these decisions.
	mu      sync.Mutex
	limiter hosting.Limiter

	once    sync.Once
	wake    chan struct{}
	hookOut chan struct{}

	runMu    sync.Mutex
	inflight map[string]string // task id -> server id
	alerts   map[string]time.Time

	memMu sync.Mutex
	mem   map[string]memReading // by node
}

type memReading struct {
	mem gameserver.HostMemory
	err error
	at  time.Time
}

func (s *Server) hostingInit() *hostingState {
	h := &s.hosting
	h.once.Do(func() {
		h.wake = make(chan struct{}, 1)
		h.hookOut = make(chan struct{}, 1)
		h.inflight = map[string]string{}
		h.alerts = map[string]time.Time{}
		h.mem = map[string]memReading{}
	})
	return h
}

func (s *Server) hostingWake() {
	select {
	case s.hostingInit().wake <- struct{}{}:
	default:
	}
}

func (s *Server) hostingWakeHooks() {
	select {
	case s.hostingInit().hookOut <- struct{}{}:
	default:
	}
}

func (s *Server) hostingEnabled(ctx context.Context, clusterID string) bool {
	row, _ := s.Store.GetFeature(ctx, clusterID, features.IDHosting)
	return row != nil && row.Enabled
}

// requireHosting is the admin gate: a permission and the feature on.
func (s *Server) requireHosting(w http.ResponseWriter, r *http.Request, perm string) (*principal, bool) {
	p, err := s.require(w, r, perm)
	if err != nil {
		return nil, false
	}
	if !s.hostingEnabled(r.Context(), p.User.ClusterID) {
		writeErr(w, http.StatusNotFound, "Hosting Provider Integration is not enabled. Enable it from Add Features.")
		return nil, false
	}
	return p, true
}

var hostingExternalID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// hostingSettings fills defaults.
func (s *Server) hostingSettings(ctx context.Context, clusterID string) appdb.HostingSettings {
	st, _ := s.Store.GetHostingSettings(ctx, clusterID)
	st.ClusterID = clusterID
	if st.TaskTimeoutMinutes <= 0 {
		st.TaskTimeoutMinutes = 45
	}
	return st
}

// hostedOps is the game host's hosted-server operations, or nil when the
// host cannot enforce them; hosted servers are then refused.
func (s *Server) hostedOps() gameserver.HostedOps {
	if _, ok := s.controlGameHost().(gameserver.HostedOps); !ok && s.NodeGameHosts == nil {
		return nil
	}
	return gameRouter{s: s}
}

const gib = int64(1) << 30

// hostingSnapshot reads everything placement needs. Callers making a
// decision hold s.hosting.mu.
func (s *Server) hostingSnapshot(ctx context.Context, clusterID string) (*hosting.Snapshot, error) {
	snap := &hosting.Snapshot{Settings: s.hostingSettings(ctx, clusterID), Nodes: map[string]hosting.Node{}}
	var err error
	if snap.Pools, err = s.Store.ListHostingPools(ctx, clusterID); err != nil {
		return nil, err
	}
	if snap.Servers, err = s.Store.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: clusterID}); err != nil {
		return nil, err
	}
	hostedGames := map[string]bool{}
	readyGB := map[string]int64{} // GB of hosted disks that already hold their space, by node and source
	for _, srv := range snap.Servers {
		if srv.GameServerID != "" {
			hostedGames[srv.GameServerID] = true
		}
		if srv.Spec.DiskReady {
			readyGB[srv.NodeID+"/"+appdb.HostingStorageSource(srv.Spec.StorageSource)] += srv.StorageGB
		}
	}
	control, _ := s.Store.GetNode(ctx, clusterID)
	controlID := ""
	if control != nil {
		controlID = control.ID
	}
	nodes, _ := s.Store.ListClusterNodes(ctx, clusterID)
	if control != nil && !slices.ContainsFunc(nodes, func(n appdb.Node) bool { return n.ID == control.ID }) {
		nodes = append(nodes, *control)
	}
	pools, _ := s.Store.ListStoragePools(ctx, clusterID)
	for _, n := range nodes {
		if n.RevokedAt != nil {
			continue
		}
		node := hosting.Node{ID: n.ID, Name: firstNonEmptyStr(n.Name, n.Hostname, n.ID), Storage: []hosting.StorageSource{}}
		if inv, _ := s.Store.GetInventory(ctx, n.ID); inv != nil {
			if parsed, ok := decodeInv(inv); ok && parsed.CPU.Threads > 0 && parsed.Memory.TotalBytes > 0 {
				node.Known = true
				node.Physical.VCPU = float64(parsed.CPU.Threads)
				node.Physical.MemoryMB = int64(parsed.Memory.TotalBytes >> 20)
			}
		}
		secondary := n.ID != controlID
		ops, reason := s.nodeHostedOps(ctx, clusterID, n.ID)
		switch {
		case reason != "":
			node.Reason = reason
		default:
			node.GameCapable = node.Known
			if !node.Known {
				node.Reason = "the node has not reported its hardware"
			}
			if mem, merr := s.hostingMemory(ctx, n.ID, ops); merr == nil {
				node.MemoryMeasured = true
				node.Physical.MemoryMB = mem.TotalBytes >> 20
				var hosted int64
				for id, b := range mem.Servers {
					if hostedGames[id] {
						hosted += b
					}
				}
				node.External.MemoryMB = max((mem.TotalBytes-mem.AvailableBytes-hosted)>>20, 0)
			}
			node.Storage = append(node.Storage, s.hostingDefaultSource(ctx, ops, snap.Settings, readyGB[n.ID+"/"+appdb.HostingDefaultStorage]))
			for _, p := range pools {
				if p.NodeID == n.ID {
					if st, ok := hostingPoolSource(p, readyGB[n.ID+"/"+p.ID], secondary); ok {
						node.Storage = append(node.Storage, st)
					}
				}
			}
			for _, st := range node.Storage {
				if st.Usable {
					node.Physical.StorageGB += st.PhysicalGB
					node.External.StorageGB += st.ExternalGB
				}
			}
		}
		snap.Nodes[n.ID] = node
	}
	nodeOf := func(id string) string {
		if id == "" {
			return controlID
		}
		return id
	}
	if wls, err := s.Store.ListWorkloads(ctx, clusterID); err == nil {
		for _, wl := range wls {
			if wl.Status != "running" {
				continue
			}
			id := nodeOf(firstNonEmptyStr(wl.NodeID, wl.OwnerNodeID))
			if node, ok := snap.Nodes[id]; ok {
				node.WorkloadLimits.VCPU += float64(wl.CPUs)
				node.WorkloadLimits.MemoryMB += wl.MemoryBytes >> 20
				snap.Nodes[id] = node
			}
		}
	}
	unmanaged := map[string]hosting.Resources{}
	if games, err := s.Store.ListGameServers(ctx, clusterID); err == nil {
		for _, g := range games {
			if hostedGames[g.ID] {
				continue
			}
			id := nodeOf(g.NodeID)
			if node, ok := snap.Nodes[id]; ok {
				node.WorkloadLimits.VCPU += float64(g.CPUs)
				node.WorkloadLimits.MemoryMB += g.MemoryBytes >> 20
				snap.Nodes[id] = node
				unmanaged[id] = unmanaged[id].Plus(hosting.Resources{VCPU: float64(g.CPUs), MemoryMB: g.MemoryBytes >> 20, StorageGB: g.DiskBytes / gib})
			}
		}
	}
	for id, c := range s.gameNodeSettings(ctx, clusterID) {
		if node, ok := snap.Nodes[id]; ok {
			node = applyGameNodeCaps(node, c, unmanaged[id])
			node.DedicatedCPUs = append([]int(nil), c.DedicatedCPUs...)
			snap.Nodes[id] = node
		}
	}
	return snap, nil
}

// applyGameNodeCaps limits what managed servers can have on a node to its
// game server caps, less what unmanaged game servers there are allowed.
func applyGameNodeCaps(node hosting.Node, c appdb.GameNode, unmanaged hosting.Resources) hosting.Node {
	node.Caps = hosting.Resources{VCPU: c.MaxVCPU, MemoryMB: c.MaxMemoryMB, StorageGB: c.MaxStorageGB}
	if c.MaxVCPU > 0 {
		node.Physical.VCPU = hosting.CPU(min(node.Physical.VCPU, max(c.MaxVCPU-unmanaged.VCPU, 0)))
	}
	if c.MaxMemoryMB > 0 {
		limit := max(c.MaxMemoryMB-unmanaged.MemoryMB, 0)
		if node.Physical.MemoryMB-node.External.MemoryMB > limit {
			node.External.MemoryMB = node.Physical.MemoryMB - limit
		}
	}
	if c.MaxStorageGB > 0 {
		left := max(c.MaxStorageGB-unmanaged.StorageGB, 0)
		node.External.StorageGB = 0
		for i, st := range node.Storage {
			if !st.Usable {
				continue
			}
			free := max(st.PhysicalGB-st.ExternalGB, 0)
			if free > left {
				st.ExternalGB = st.PhysicalGB - left
				free = left
			}
			left -= free
			node.Storage[i] = st
			node.External.StorageGB += st.ExternalGB
		}
	}
	return node
}

// hostingMemoryTTL is how long one memory reading is reused. Reading it
// samples every running game server, which takes a moment.
const hostingMemoryTTL = 10 * time.Second

// hostingMemory is a node's RAM and what each game server on it uses,
// read at most once every hostingMemoryTTL.
func (s *Server) hostingMemory(ctx context.Context, nodeID string, ops gameserver.HostedOps) (gameserver.HostMemory, error) {
	h := s.hostingInit()
	h.memMu.Lock()
	defer h.memMu.Unlock()
	if r, ok := h.mem[nodeID]; ok && time.Since(r.at) < hostingMemoryTTL {
		return r.mem, r.err
	}
	mem, err := ops.HostMemory(ctx)
	h.mem[nodeID] = memReading{mem: mem, err: err, at: time.Now()}
	return mem, err
}

// nodeHostedOps is a node's hosted-server operations, or why managed
// servers cannot be placed there.
func (s *Server) nodeHostedOps(ctx context.Context, clusterID, nodeID string) (gameserver.HostedOps, string) {
	st, err := s.gameRuntimeStatus(ctx, clusterID, nodeID, false)
	switch {
	case err != nil:
		return nil, "its agent cannot be reached: " + err.Error()
	case !st.Ready && s.isSecondaryNode(ctx, clusterID, nodeID):
		return nil, "game servers are not set up on it yet (Game Servers > Nodes)"
	case !st.Ready:
		return nil, "the game server runtime is not ready"
	}
	h, err := s.gameHostOn(ctx, clusterID, nodeID)
	if err != nil {
		return nil, "its agent cannot be reached: " + err.Error()
	}
	ops, ok := h.(gameserver.HostedOps)
	if !ok {
		return nil, "this game host cannot enforce disk limits"
	}
	return ops, ""
}

// hostingDefaultSource is the control node's game server data disk.
func (s *Server) hostingDefaultSource(ctx context.Context, ops gameserver.HostedOps, st appdb.HostingSettings, readyGB int64) hosting.StorageSource {
	src := hosting.StorageSource{ID: appdb.HostingDefaultStorage, Name: "Game server data disk", Kind: "game_data", ReserveGB: st.HostReserveStorageGB}
	fs, err := ops.DataFS(ctx, "")
	if err != nil {
		src.Reason = "the game server disk cannot be measured: " + err.Error()
		return src
	}
	src.Usable = true
	src.PhysicalGB = fs.TotalBytes / gib
	// Hosted disks are fully allocated on the filesystem, so what they hold
	// is part of UsedBytes; the rest is everything else on the disk.
	other := int64(math.Ceil(float64(fs.UsedBytes)/float64(gib))) - readyGB
	src.ExternalGB = max(other, 0)
	return src
}

// hostingPoolSource offers a storage pool on the control node as a place
// for managed servers' disks. Pools on the host's own root filesystem are
// the game server data disk already, so they are left out.
func hostingPoolSource(p appdb.StoragePool, readyGB int64, secondary bool) (hosting.StorageSource, bool) {
	var backing storage.BackingIdentity
	_ = json.Unmarshal(p.Backing, &backing)
	if backing.RootBacked {
		return hosting.StorageSource{}, false
	}
	src := hosting.StorageSource{ID: p.ID, Name: p.Name, Kind: p.BackendType}
	switch {
	case p.BackendType != storage.BackendDirectory && p.BackendType != storage.BackendZFS:
		src.Reason = "this pool holds block volumes only"
	case p.BackendType == storage.BackendZFS && secondary:
		src.Reason = "ZFS pools on secondary nodes cannot hold managed servers' disks yet"
	case !poolUsable(p):
		src.Reason = firstNonEmptyStr(p.Reason, "the pool is "+p.Status)
	case strings.TrimSpace(p.RootPath) == "" || !filepath.IsAbs(p.RootPath):
		src.Reason = "the pool has no folder on the host"
	case p.TotalBytes == nil || p.UsableBytes == nil || *p.TotalBytes <= 0:
		src.Reason = "the pool's size is not known yet"
	default:
		src.Usable = true
		src.PhysicalGB = *p.TotalBytes / gib
		used := int64(math.Ceil(float64(*p.TotalBytes-*p.UsableBytes) / float64(gib)))
		src.ExternalGB = max(used-readyGB, 0)
	}
	return src, true
}

// hostingSourceBase prepares where a server's folder goes on a storage
// source and returns it; "" is the default data disk. A ZFS pool gets its
// own mounted dataset, since a ZFS pool's folder is on the root disk.
func (s *Server) hostingSourceBase(ctx context.Context, clusterID, source string) (string, error) {
	source = appdb.HostingStorageSource(source)
	if source == appdb.HostingDefaultStorage {
		return "", nil
	}
	pools, err := s.Store.ListStoragePools(ctx, clusterID)
	if err != nil {
		return "", err
	}
	for _, p := range pools {
		if p.ID != source {
			continue
		}
		if p.BackendType == storage.BackendZFS {
			return s.zfsBackupDataset(ctx, p, "ndl-hosting", filepath.Join(p.RootPath, "hosting"))
		}
		return filepath.Join(p.RootPath, "hosting"), nil
	}
	return "", fmt.Errorf("storage pool %s no longer exists", source)
}

// hostingNote records an activity line and an audit entry.
func (s *Server) hostingNote(ctx context.Context, clusterID, integrationID, serverID, actor, kind, detail string) {
	_ = s.Store.AddHostingEvent(ctx, appdb.HostingEvent{
		ClusterID: clusterID, IntegrationID: integrationID, ServerID: serverID, Actor: actor, Kind: kind, Detail: clip(detail, 2000),
	})
	auditActor := actor
	if strings.HasPrefix(actor, "integration:") || strings.HasPrefix(actor, "system") {
		auditActor = ""
	}
	body, _ := json.Marshal(map[string]string{"detail": clip(detail, 500), "integration": integrationID, "server": serverID, "actor": actor})
	_ = s.Store.InsertAudit(ctx, appdb.AuditEvent{
		ID: uuid.NewString(), ClusterID: clusterID, ActorUserID: auditActor, Action: "hosting." + kind, Result: "ok", Detail: body, CreatedAt: s.now(),
	})
}

func clip(v string, n int) string {
	if len(v) <= n {
		return v
	}
	return v[:n]
}

// hostingEmit queues an event for every webhook of the integration that
// subscribes to it.
func (s *Server) hostingEmit(ctx context.Context, clusterID, integrationID, event string, data map[string]any) {
	hooks, err := s.Store.ListHostingWebhooks(ctx, clusterID, integrationID)
	if err != nil || len(hooks) == 0 {
		return
	}
	eventID := "evt_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	now := s.now()
	payload, _ := json.Marshal(map[string]any{
		"id": eventID, "type": event, "created_at": now.UTC().Format(time.RFC3339), "integration_id": integrationID, "data": data,
	})
	queued := false
	for _, h := range hooks {
		if !h.Active || !hosting.Subscribed(h.Events, event) {
			continue
		}
		_ = s.Store.CreateHostingDelivery(ctx, appdb.HostingDelivery{
			ID: "dlv_" + strings.ReplaceAll(uuid.NewString(), "-", ""), ClusterID: clusterID, IntegrationID: integrationID,
			WebhookID: h.ID, EventID: eventID, Event: event, Payload: payload, Status: "pending", NextAttemptAt: now,
		})
		queued = true
	}
	if queued {
		s.hostingWakeHooks()
	}
}

// hostingTemplates lists the templates that can be offered (built in and
// added), hidden ones left out.
func (s *Server) hostingTemplates(ctx context.Context, clusterID string) []gameserver.Template {
	var out []gameserver.Template
	seen := map[string]bool{}
	for _, t := range gameserver.BuiltinTemplates() {
		if t.Hidden || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	if stored, err := s.Store.ListGameTemplates(ctx, clusterID); err == nil {
		for _, st := range stored {
			var t gameserver.Template
			if json.Unmarshal(st.Body, &t) != nil || t.ID == "" || t.Hidden || seen[t.ID] {
				continue
			}
			seen[t.ID] = true
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// hostingVariables are the template settings an integration may set:
// editable variables that are not port bindings (ports are allocated).
func hostingVariables(t gameserver.Template) []gameserver.Variable {
	portEnv := map[string]bool{}
	for _, p := range t.DefaultPorts {
		if p.Env != "" {
			portEnv[p.Env] = true
		}
	}
	var out []gameserver.Variable
	for _, v := range t.Variables {
		if v.Editable && v.Env != "" && !portEnv[v.Env] {
			out = append(out, v)
		}
	}
	return out
}

// checkHostingConfig validates configuration values against the template.
func checkHostingConfig(t gameserver.Template, cfg map[string]string) *hosting.Error {
	allowed := map[string]gameserver.Variable{}
	for _, v := range hostingVariables(t) {
		allowed[v.Env] = v
	}
	for k, v := range cfg {
		if _, ok := allowed[k]; !ok {
			return hosting.Errf(hosting.CodeInvalidConfig, "configuration key %q is not a setting this template lets integrations change", k)
		}
		if len(v) > 4096 || strings.ContainsAny(v, "\x00\n\r") {
			return hosting.Errf(hosting.CodeInvalidConfig, "configuration value for %q is too long or has control characters", k)
		}
	}
	return nil
}

// hostingServerView is a managed server as integrations and admins see it.
func (s *Server) hostingServerView(ctx context.Context, srv appdb.HostingServer, admin bool) map[string]any {
	out := map[string]any{
		"id": srv.ID, "external_service_id": srv.ExternalServiceID, "pool_id": srv.PoolID, "template_id": srv.TemplateID,
		"status": srv.Status, "name": srv.Spec.Name,
		"resources":       map[string]any{"vcpu": srv.VCPU, "memory_mb": srv.MemoryMB, "storage_gb": srv.StorageGB},
		"restart_pending": srv.Spec.PendingRestart, "created_at": srv.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at": srv.UpdatedAt.UTC().Format(time.RFC3339), "error": srv.LastError,
	}
	if srv.ReleasedAt != nil {
		out["released_at"] = srv.ReleasedAt.UTC().Format(time.RFC3339)
	}
	out["cpu_class"] = firstNonEmptyStr(srv.Spec.CPUClass, gameserver.CPUShared)
	if admin && len(srv.Spec.Cores) > 0 {
		out["cores"] = srv.Spec.Cores
	}
	cfg := map[string]string{}
	var ports []gameserver.Port
	if srv.GameServerID != "" {
		if g, _ := s.Store.GetGameServer(ctx, srv.ClusterID, srv.GameServerID); g != nil {
			_ = json.Unmarshal(g.PortsJSON, &ports)
			env := map[string]string{}
			_ = json.Unmarshal(g.EnvJSON, &env)
			if tmpl, err := s.resolveTemplate(ctx, srv.ClusterID, g.TemplateID); err == nil {
				for _, v := range hostingVariables(tmpl) {
					if v.Secret {
						if env[v.Env] != "" {
							cfg[v.Env] = "********"
						}
						continue
					}
					if val, ok := env[v.Env]; ok {
						cfg[v.Env] = val
					}
				}
			}
			if admin {
				out["game_server_id"] = g.ID
				out["game_status"] = g.Status
			}
		} else if admin {
			out["game_server_id"] = srv.GameServerID
			out["game_status"] = "missing"
		}
	}
	out["configuration"] = cfg
	// A server on a secondary node is reached at that node's address.
	addr := s.gameNodeAddress(ctx, srv.ClusterID, srv.NodeID)
	if pool, _ := s.Store.GetHostingPool(ctx, srv.ClusterID, srv.PoolID); pool != nil && addr == "" {
		addr = pool.Spec.PublicAddress
	}
	if addr == "" {
		addr = s.hostingSettings(ctx, srv.ClusterID).PublicAddress
	}
	conn := []map[string]any{}
	for _, p := range ports {
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		conn = append(conn, map[string]any{"name": p.Name, "port": gameserver.HostPortOf(p), "protocol": proto})
	}
	out["connection"] = map[string]any{"address": addr, "ports": conn}
	if admin {
		out["integration_id"] = srv.IntegrationID
		out["node_id"] = srv.NodeID
		out["disk_ready"] = srv.Spec.DiskReady
	}
	return out
}

func taskView(t appdb.HostingTask) map[string]any {
	out := map[string]any{
		"id": t.ID, "kind": t.Kind, "status": t.Status, "server_id": t.ServerID, "attempts": t.Attempts,
		"created_at": t.CreatedAt.UTC().Format(time.RFC3339), "updated_at": t.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if t.ErrorCode != "" || t.Error != "" {
		out["error"] = map[string]any{"code": t.ErrorCode, "message": t.Error}
	}
	if len(t.Result) > 0 && string(t.Result) != "{}" {
		out["result"] = json.RawMessage(t.Result)
	}
	if len(t.Request) > 0 && string(t.Request) != "{}" {
		out["request"] = json.RawMessage(t.Request)
	}
	if t.StartedAt != nil {
		out["started_at"] = t.StartedAt.UTC().Format(time.RFC3339)
	}
	if t.FinishedAt != nil {
		out["finished_at"] = t.FinishedAt.UTC().Format(time.RFC3339)
	}
	if t.DecidedBy != "" {
		out["decided_by"] = t.DecidedBy
	}
	return out
}

// hostedGame returns the managed server that owns a game server, if any.
func (s *Server) hostedGame(ctx context.Context, clusterID, gameID string) *appdb.HostingServer {
	rows, err := s.Store.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: clusterID})
	if err != nil {
		return nil
	}
	for i := range rows {
		if rows[i].GameServerID == gameID {
			return &rows[i]
		}
	}
	return nil
}

func newHostingID(prefix string) string {
	return prefix + strings.ReplaceAll(uuid.NewString(), "-", "")[:20]
}

func writeHostingErr(w http.ResponseWriter, e *hosting.Error) {
	status := e.Status
	if status == 0 {
		status = hosting.HTTPStatus(e.Code)
	}
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": e.Code, "message": e.Message}})
}

func mbBytes(mb int64) int64 { return mb << 20 }

func fmtRes(r hosting.Resources) string {
	return fmt.Sprintf("%s vCPU, %s RAM, %d GB disk", hosting.FmtCPU(r.VCPU), hosting.FmtMB(r.MemoryMB), r.StorageGB)
}

// refuseHostedChange stops a change to a managed server's game server that
// would bypass its reservation; it goes through Hosting instead.
func (s *Server) refuseHostedChange(w http.ResponseWriter, ctx context.Context, row *appdb.GameServer, what string) bool {
	hs := s.hostedGame(ctx, row.ClusterID, row.ID)
	if hs == nil {
		return false
	}
	writeErr(w, http.StatusConflict, "This server is managed by a hosting integration (external service "+hs.ExternalServiceID+"), so it can only be "+what+" from Hosting > Managed servers, where its reserved capacity is kept in step.")
	return true
}
