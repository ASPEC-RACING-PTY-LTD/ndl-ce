package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
	"github.com/no-dal/ndl-ce/internal/rbac"
)

// Game Servers > Nodes: which nodes run game servers, their runtime, caps
// and public address.

type gameNodeView struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Role          string                 `json:"role"` // "control" or "secondary"
	Online        bool                   `json:"online"`
	Runtime       gameserver.SetupStatus `json:"runtime"`
	RuntimeError  string                 `json:"runtime_error,omitempty"`
	Caps          appdb.GameNode         `json:"settings"`
	Address       string                 `json:"address,omitempty"`
	Hardware      hosting.Resources      `json:"hardware"`
	Servers       int                    `json:"servers"`
	Committed     hosting.Resources      `json:"committed"`
	Architecture  string                 `json:"architecture,omitempty"`
	SelfHealNote  string                 `json:"self_heal_note,omitempty"`
	LastSeenAt    *time.Time             `json:"last_seen_at,omitempty"`
	CannotRunNote string                 `json:"cannot_run,omitempty"`
	// DedicatedCPUs are the node's CPUs set aside for dedicated servers;
	// DedicatedHeld is how many of them servers hold.
	DedicatedCPUs []int `json:"dedicated_cpus"`
	DedicatedHeld int   `json:"dedicated_held"`
}

func (s *Server) gameNodeViews(ctx context.Context, clusterID string, fresh bool) []gameNodeView {
	controlID := s.controlNodeID(ctx, clusterID)
	nodes, _ := s.Store.ListClusterNodes(ctx, clusterID)
	if control, _ := s.Store.GetNode(ctx, clusterID); control != nil {
		found := false
		for _, n := range nodes {
			found = found || n.ID == control.ID
		}
		if !found {
			nodes = append(nodes, *control)
		}
	}
	settings := s.gameNodeSettings(ctx, clusterID)
	rows, _ := s.Store.ListGameServers(ctx, clusterID)
	hosted, _ := s.Store.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: clusterID})
	out := []gameNodeView{}
	for _, n := range nodes {
		if n.RevokedAt != nil {
			continue
		}
		v := gameNodeView{ID: n.ID, Name: firstNonEmptyStr(n.Name, n.Hostname, n.ID), Role: "secondary", Caps: settings[n.ID]}
		if n.ID == controlID {
			v.Role = "control"
			v.Online = true
		} else if remote, _ := s.Store.GetRemoteNode(ctx, clusterID, n.ID); remote != nil {
			v.Online = remote.Status == "Ready"
			v.LastSeenAt = remote.LastSeenAt
			v.SelfHealNote = "Keeps its game servers running, and starts them again after a reboot or crash, while the control node is offline."
		}
		if inv, _ := s.Store.GetInventory(ctx, n.ID); inv != nil {
			if parsed, ok := decodeInv(inv); ok {
				v.Hardware = hosting.Resources{VCPU: float64(parsed.CPU.Threads), MemoryMB: int64(parsed.Memory.TotalBytes >> 20)}
				v.Architecture = normalizeArch(firstNonEmptyStr(parsed.Host.Architecture, parsed.CPU.Architecture))
			}
		}
		if v.Online || v.Role == "control" {
			st, err := s.gameRuntimeStatus(ctx, clusterID, n.ID, fresh)
			v.Runtime = st
			if err != nil {
				v.RuntimeError = err.Error()
			}
		} else {
			v.RuntimeError = "the node is offline"
		}
		v.Address = s.gameNodeAddress(ctx, clusterID, n.ID)
		v.DedicatedCPUs = append([]int{}, v.Caps.DedicatedCPUs...)
		for _, srv := range hosted {
			if srv.NodeID == n.ID && srv.Spec.CPUClass == gameserver.CPUDedicated {
				v.DedicatedHeld += len(srv.Spec.Cores)
			}
		}
		for _, row := range rows {
			if firstNonEmptyStr(row.NodeID, controlID) != n.ID {
				continue
			}
			v.Servers++
			v.Committed = v.Committed.Plus(hosting.Resources{VCPU: float64(row.CPUs), MemoryMB: row.MemoryBytes >> 20, StorageGB: row.DiskBytes / gib})
		}
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Role != out[j].Role {
			return out[i].Role == "control"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (s *Server) listGameNodes(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	fresh := r.URL.Query().Get("fresh") == "1"
	writeJSON(w, http.StatusOK, map[string]any{"items": s.gameNodeViews(r.Context(), p.User.ClusterID, fresh)})
}

func (s *Server) findGameNode(ctx context.Context, clusterID, id string) *gameNodeView {
	for _, v := range s.gameNodeViews(ctx, clusterID, false) {
		if v.ID == id {
			return &v
		}
	}
	return nil
}

func (s *Server) updateGameNode(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerAdmin)
	if !ok {
		return
	}
	id := r.PathValue("id")
	ctx := r.Context()
	if s.findGameNode(ctx, p.User.ClusterID, id) == nil {
		writeErr(w, http.StatusNotFound, "node not found")
		return
	}
	var in struct {
		MaxVCPU       float64 `json:"max_vcpu"`
		MaxMemoryMB   int64   `json:"max_memory_mb"`
		MaxStorageGB  int64   `json:"max_storage_gb"`
		PublicAddress string  `json:"public_address"`
		// DedicatedVCPU, when sent, changes the CPUs set aside for
		// dedicated servers (rounded up to whole cores).
		DedicatedVCPU *int `json:"dedicated_vcpu"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	in.MaxVCPU = hosting.CPU(in.MaxVCPU)
	in.PublicAddress = strings.TrimSpace(in.PublicAddress)
	switch {
	case in.MaxVCPU < 0 || in.MaxMemoryMB < 0 || in.MaxStorageGB < 0:
		writeErr(w, http.StatusUnprocessableEntity, "caps cannot be negative")
		return
	case !hosting.ValidCPU(in.MaxVCPU):
		writeErr(w, http.StatusUnprocessableEntity, "vCPU is set in steps of 0.1")
		return
	case in.PublicAddress != "" && !validHostAddr(in.PublicAddress):
		writeErr(w, http.StatusUnprocessableEntity, "the public address must be a host name or IP address")
		return
	case in.DedicatedVCPU != nil && *in.DedicatedVCPU < 0:
		writeErr(w, http.StatusUnprocessableEntity, "dedicated vCPU cannot be negative")
		return
	}
	all := s.gameNodeSettings(ctx, p.User.ClusterID)
	cur := all[id]
	cur.MaxVCPU, cur.MaxMemoryMB, cur.MaxStorageGB, cur.PublicAddress = in.MaxVCPU, in.MaxMemoryMB, in.MaxStorageGB, in.PublicAddress
	if in.DedicatedVCPU != nil && (*in.DedicatedVCPU != cur.DedicatedVCPU || (*in.DedicatedVCPU > 0 && len(cur.DedicatedCPUs) == 0)) {
		cpus, msg, code := s.dedicateGameNodeCPUs(ctx, p.User.ClusterID, id, *in.DedicatedVCPU, cur.DedicatedVCPU)
		if msg != "" {
			writeErr(w, code, msg)
			return
		}
		cur.DedicatedVCPU, cur.DedicatedCPUs = *in.DedicatedVCPU, cpus
	}
	all[id] = cur
	if err := s.Store.PutGameNodes(ctx, p.User.ClusterID, all); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, p.User.ClusterID, p.User.ID, "gameserver.node.update", "ok", id)
	writeJSON(w, http.StatusOK, s.findGameNode(ctx, p.User.ClusterID, id))
}

// setupGameNode installs the game runtime (Docker) on a secondary node.
func (s *Server) setupGameNode(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerAdmin)
	if !ok {
		return
	}
	id := r.PathValue("id")
	ctx := r.Context()
	v := s.findGameNode(ctx, p.User.ClusterID, id)
	switch {
	case v == nil:
		writeErr(w, http.StatusNotFound, "node not found")
		return
	case v.Role == "control":
		writeErr(w, http.StatusConflict, "the control node's game runtime is installed with No-dal itself; this only sets up secondary nodes")
		return
	case !v.Online:
		writeErr(w, http.StatusConflict, "the node is offline")
		return
	}
	h, err := s.gameHostOn(ctx, p.User.ClusterID, id)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	setup, ok := h.(interface {
		RuntimeSetup(context.Context) (gameserver.SetupStatus, error)
	})
	if !ok {
		writeErr(w, http.StatusConflict, "this node's agent cannot set up game servers; update No-dal on it")
		return
	}
	st, err := setup.RuntimeSetup(ctx)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "unknown") || strings.Contains(msg, "not supported") {
			msg = "this node's No-dal agent is too old to set up game servers. Update No-dal on it first."
		}
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	// Forget the cached check so the next read asks the node again.
	gs := s.gameNodes()
	gs.mu.Lock()
	delete(gs.ready, id)
	gs.mu.Unlock()
	body, _ := json.Marshal(map[string]any{"node": id, "installing": st.Installing, "ready": st.Ready})
	_ = s.Store.InsertAudit(ctx, appdb.AuditEvent{
		ID: uuid.NewString(), ClusterID: p.User.ClusterID, ActorUserID: p.User.ID, Action: "gameserver.node.setup", Result: "ok", Detail: body, CreatedAt: s.now(),
	})
	note := "Docker is already installed and running."
	if st.Installing {
		note = fmt.Sprintf("Installing Docker (%s) on %s. This takes a few minutes.", strings.Join(gameserver.DockerPackages, ", "), v.Name)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"runtime": st, "note": note})
}

// dedicateGameNodeCPUs asks a node's agent to set aside n CPUs for
// dedicated servers. Cores a dedicated server holds are never taken away:
// the change is undone if they would be. It returns the CPUs, or an error
// message and status.
func (s *Server) dedicateGameNodeCPUs(ctx context.Context, clusterID, nodeID string, n, prev int) ([]int, string, int) {
	held := map[int]bool{}
	heldCount := 0
	if rows, err := s.Store.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: clusterID}); err == nil {
		for _, srv := range rows {
			if srv.NodeID == nodeID && srv.Spec.CPUClass == gameserver.CPUDedicated {
				for _, c := range srv.Spec.Cores {
					held[c] = true
					heldCount++
				}
			}
		}
	}
	if n < heldCount {
		return nil, fmt.Sprintf("dedicated servers on this node hold %d CPUs; set at least that many", heldCount), http.StatusConflict
	}
	h, err := s.gameHostOn(ctx, clusterID, nodeID)
	if err != nil {
		return nil, err.Error(), http.StatusBadGateway
	}
	cpu, ok := h.(interface {
		CPUDedicate(context.Context, int) (gameserver.CPUStatus, error)
	})
	if !ok {
		return nil, "this node's agent cannot set up dedicated cores; update No-dal on it", http.StatusConflict
	}
	st, err := cpu.CPUDedicate(ctx, n)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "unknown") || strings.Contains(msg, "not supported") {
			msg = "this node's No-dal agent is too old for dedicated cores. Update No-dal on it first."
		}
		return nil, msg, http.StatusBadGateway
	}
	if n > 0 && !st.Exclusive {
		_, _ = cpu.CPUDedicate(ctx, prev)
		return nil, "the node could not make those CPUs exclusive", http.StatusBadGateway
	}
	in := map[int]bool{}
	for _, c := range st.Dedicated {
		in[c] = true
	}
	for c := range held {
		if !in[c] {
			_, _ = cpu.CPUDedicate(ctx, prev)
			return nil, fmt.Sprintf("CPU %d is held by a dedicated server and would no longer be dedicated", c), http.StatusConflict
		}
	}
	return st.Dedicated, "", 0
}
