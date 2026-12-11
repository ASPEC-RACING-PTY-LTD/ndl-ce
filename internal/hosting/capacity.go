package hosting

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/no-dal/ndl-ce/internal/appdb"
)

// Resources is an amount of vCPU, RAM and disk. Everything is counted by
// full allocation: a server sold 8 GB counts 8 GB whether it uses 1 or 8.
type Resources struct {
	VCPU      int   `json:"vcpu"`
	MemoryMB  int64 `json:"memory_mb"`
	StorageGB int64 `json:"storage_gb"`
}

func (a Resources) Plus(b Resources) Resources {
	return Resources{a.VCPU + b.VCPU, a.MemoryMB + b.MemoryMB, a.StorageGB + b.StorageGB}
}

func (a Resources) Minus(b Resources) Resources {
	return Resources{a.VCPU - b.VCPU, a.MemoryMB - b.MemoryMB, a.StorageGB - b.StorageGB}
}

// FloorZero clamps each amount at zero.
func (a Resources) FloorZero() Resources {
	return Resources{max(a.VCPU, 0), max(a.MemoryMB, 0), max(a.StorageGB, 0)}
}

// Exceeds lists the amounts in a that are larger than limit.
func (a Resources) Exceeds(limit Resources) []string {
	var out []string
	if a.VCPU > limit.VCPU {
		out = append(out, fmt.Sprintf("vCPU (%d needed, %d available)", a.VCPU, max(limit.VCPU, 0)))
	}
	if a.MemoryMB > limit.MemoryMB {
		out = append(out, fmt.Sprintf("memory (%d MB needed, %d MB available)", a.MemoryMB, max(limit.MemoryMB, 0)))
	}
	if a.StorageGB > limit.StorageGB {
		out = append(out, fmt.Sprintf("storage (%d GB needed, %d GB available)", a.StorageGB, max(limit.StorageGB, 0)))
	}
	return out
}

// FitsIn reports whether every amount of a is within limit.
func (a Resources) FitsIn(limit Resources) bool { return len(a.Exceeds(limit)) == 0 }

// ServerResources is what a managed server reserves.
func ServerResources(s appdb.HostingServer) Resources {
	return Resources{s.VCPU, s.MemoryMB, s.StorageGB}
}

// Node is what is known about one node's physical capacity.
type Node struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Physical is CPU threads, RAM (never swap) and the size of the
	// filesystem game server data lives on.
	Physical Resources `json:"physical"`
	// Known is false when the node has not reported its hardware; no
	// capacity on it can be sold then.
	Known bool `json:"known"`
	// External is what workloads outside this feature hold on the node:
	// VMs, containers and unmanaged game servers by allocation, and the
	// disk space everything except managed servers already uses.
	External Resources `json:"external"`
	// GameCapable says managed game servers can be placed here; Reason
	// says why not.
	GameCapable bool   `json:"game_capable"`
	Reason      string `json:"reason,omitempty"`
}

// Snapshot is everything placement and validation look at. Callers build
// it under the reservation lock, so decisions made on it are atomic.
type Snapshot struct {
	Settings appdb.HostingSettings
	Nodes    map[string]Node
	Pools    []appdb.HostingPool
	// Servers are unreleased managed servers; each is a reservation.
	Servers []appdb.HostingServer
}

// HostReserve is what every node keeps back for itself.
func (s *Snapshot) HostReserve() Resources {
	return Resources{s.Settings.HostReserveVCPU, s.Settings.HostReserveMemoryMB, s.Settings.HostReserveStorageGB}
}

func poolNode(p appdb.HostingPool, nodeID string) (appdb.HostingPoolNode, bool) {
	for _, n := range p.Spec.Nodes {
		if n.NodeID == nodeID {
			return n, true
		}
	}
	return appdb.HostingPoolNode{}, false
}

func nodeAlloc(n appdb.HostingPoolNode) Resources { return Resources{n.VCPU, n.MemoryMB, n.StorageGB} }

// PoolAllocated is the sum of a pool's node allocations.
func PoolAllocated(p appdb.HostingPool) Resources {
	var r Resources
	for _, n := range p.Spec.Nodes {
		r = r.Plus(nodeAlloc(n))
	}
	return r
}

// PoolReserve is the pool's own safety reserve.
func PoolReserve(p appdb.HostingPool) Resources {
	return Resources{p.Spec.ReserveVCPU, p.Spec.ReserveMemoryMB, p.Spec.ReserveStorageGB}
}

func (s *Snapshot) committed(skip string, keep func(appdb.HostingServer) bool) (Resources, int) {
	var r Resources
	n := 0
	for _, srv := range s.Servers {
		if srv.ReleasedAt != nil || srv.ID == skip || !keep(srv) {
			continue
		}
		r = r.Plus(ServerResources(srv))
		n++
	}
	return r, n
}

// PoolUsage is one pool's accounting.
type PoolUsage struct {
	Allocated   Resources `json:"allocated"`
	Reserve     Resources `json:"reserve"`
	Allocatable Resources `json:"allocatable"`
	Committed   Resources `json:"committed"`
	Pending     Resources `json:"pending"`
	Remaining   Resources `json:"remaining"`
	Servers     int       `json:"servers"`
}

func pendingStatus(status string) bool {
	return status == appdb.HostingServerProvisioning || status == appdb.HostingServerInstalling
}

// PoolUsage reports a pool's allocation, what is committed in it and what
// is left to sell.
func (s *Snapshot) PoolUsage(p appdb.HostingPool) PoolUsage {
	u := PoolUsage{Allocated: PoolAllocated(p), Reserve: PoolReserve(p)}
	u.Allocatable = u.Allocated.Minus(u.Reserve).FloorZero()
	u.Committed, u.Servers = s.committed("", func(srv appdb.HostingServer) bool { return srv.PoolID == p.ID })
	u.Pending, _ = s.committed("", func(srv appdb.HostingServer) bool { return srv.PoolID == p.ID && pendingStatus(srv.Status) })
	u.Remaining = u.Allocatable.Minus(u.Committed).FloorZero()
	return u
}

// NodeUsage is one node's accounting across every pool.
type NodeUsage struct {
	Node           Node      `json:"node"`
	HostReserve    Resources `json:"host_reserve"`
	PoolsAllocated Resources `json:"pools_allocated"`
	Committed      Resources `json:"committed"`
	// Unallocated is what no pool, workload or reserve holds yet.
	Unallocated Resources `json:"unallocated"`
}

// NodeUsage reports what pools hold on a node and what is left.
func (s *Snapshot) NodeUsage(nodeID string) NodeUsage {
	n := s.Nodes[nodeID]
	u := NodeUsage{Node: n, HostReserve: s.HostReserve()}
	for _, p := range s.Pools {
		if pn, ok := poolNode(p, nodeID); ok {
			u.PoolsAllocated = u.PoolsAllocated.Plus(nodeAlloc(pn))
		}
	}
	u.Committed, _ = s.committed("", func(srv appdb.HostingServer) bool { return srv.NodeID == nodeID })
	u.Unallocated = n.Physical.Minus(u.HostReserve).Minus(n.External).Minus(u.PoolsAllocated).FloorZero()
	return u
}

var validNodeStatus = map[string]bool{"active": true, "maintenance": true, "draining": true}

// ValidatePool checks a pool before it is saved: capacity must exist on
// every node without counting any of it twice, and a change may never
// leave existing reservations without room.
func (s *Snapshot) ValidatePool(p appdb.HostingPool) *Error {
	sp := p.Spec
	if strings.TrimSpace(p.Name) == "" {
		return Errf(CodeInvalidConfig, "the pool needs a name")
	}
	switch sp.Placement {
	case "", "balanced", "pack", "preferred":
	default:
		return Errf(CodeInvalidConfig, "placement must be balanced, pack or preferred")
	}
	for _, r := range []struct {
		name string
		rg   appdb.HostingPortRange
	}{{"TCP", sp.TCPPorts}, {"UDP", sp.UDPPorts}} {
		if r.rg.From == 0 && r.rg.To == 0 {
			continue
		}
		if r.rg.From < 1024 || r.rg.To > 65535 || r.rg.From > r.rg.To {
			return Errf(CodeInvalidConfig, "the %s port range must be within 1024-65535 with the start before the end", r.name)
		}
	}
	if sp.MinVCPU < 0 || sp.MinMemoryMB < 0 || sp.MinStorageGB < 0 || sp.MaxVCPU < 0 || sp.MaxMemoryMB < 0 || sp.MaxStorageGB < 0 ||
		sp.ReserveVCPU < 0 || sp.ReserveMemoryMB < 0 || sp.ReserveStorageGB < 0 || sp.MaxServers < 0 || sp.BackupsPerServer < 0 {
		return Errf(CodeInvalidConfig, "limits cannot be negative")
	}
	if (sp.MaxVCPU > 0 && sp.MinVCPU > sp.MaxVCPU) || (sp.MaxMemoryMB > 0 && sp.MinMemoryMB > sp.MaxMemoryMB) ||
		(sp.MaxStorageGB > 0 && sp.MinStorageGB > sp.MaxStorageGB) {
		return Errf(CodeInvalidConfig, "a per-server minimum is larger than its maximum")
	}
	seen := map[string]bool{}
	for _, pn := range sp.Nodes {
		if seen[pn.NodeID] {
			return Errf(CodeInvalidConfig, "node %s is listed twice", pn.NodeID)
		}
		seen[pn.NodeID] = true
		if pn.Status != "" && !validNodeStatus[pn.Status] {
			return Errf(CodeInvalidConfig, "node status must be active, maintenance or draining")
		}
		if pn.VCPU < 0 || pn.MemoryMB < 0 || pn.StorageGB < 0 {
			return Errf(CodeInvalidConfig, "node allocations cannot be negative")
		}
		n, ok := s.Nodes[pn.NodeID]
		if !ok {
			return Errf(CodeInvalidConfig, "node %s is not part of this cluster", pn.NodeID)
		}
		if !n.Known {
			return Errf(CodeInvalidConfig, "node %s has not reported its hardware yet, so none of it can be allocated", firstNonEmpty(n.Name, n.ID))
		}
		if pn.StorageGB > 0 && n.Physical.StorageGB <= 0 {
			return Errf(CodeInvalidConfig, "the game server disk on node %s cannot be measured, so no storage can be allocated there", firstNonEmpty(n.Name, n.ID))
		}
		var others Resources
		for _, op := range s.Pools {
			if op.ID == p.ID {
				continue
			}
			if on, ok := poolNode(op, pn.NodeID); ok {
				others = others.Plus(nodeAlloc(on))
			}
		}
		free := n.Physical.Minus(s.HostReserve()).Minus(n.External).Minus(others)
		if short := nodeAlloc(pn).Exceeds(free); len(short) > 0 {
			return Errf(CodeCapacity, "node %s does not have that much free after the host reserve, other workloads and other pools: %s",
				firstNonEmpty(n.Name, n.ID), strings.Join(short, ", "))
		}
		used, count := s.committed("", func(srv appdb.HostingServer) bool { return srv.PoolID == p.ID && srv.NodeID == pn.NodeID })
		if short := used.Exceeds(nodeAlloc(pn)); len(short) > 0 {
			return Errf(CodeConflict, "%d managed servers on node %s already hold more than the new allocation: %s",
				count, firstNonEmpty(n.Name, n.ID), strings.Join(short, ", "))
		}
	}
	// Removing a node never strands or destroys its servers.
	for _, srv := range s.Servers {
		if srv.PoolID == p.ID && srv.ReleasedAt == nil && !seen[srv.NodeID] && srv.NodeID != "" {
			return Errf(CodeConflict, "node %s still runs managed servers from this pool; destroy or move them before removing the node", srv.NodeID)
		}
	}
	for _, id := range sp.PreferredNodes {
		if !seen[id] {
			return Errf(CodeInvalidConfig, "preferred node %s is not in the pool", id)
		}
	}
	alloc := PoolAllocated(p)
	if short := PoolReserve(p).Exceeds(alloc); len(short) > 0 {
		return Errf(CodeInvalidConfig, "the pool reserve is larger than the pool: %s", strings.Join(short, ", "))
	}
	used, count := s.committed("", func(srv appdb.HostingServer) bool { return srv.PoolID == p.ID })
	if short := used.Exceeds(alloc.Minus(PoolReserve(p))); len(short) > 0 {
		return Errf(CodeConflict, "managed servers already hold more than the pool would have left after its reserve: %s", strings.Join(short, ", "))
	}
	if sp.MaxServers > 0 && count > sp.MaxServers {
		return Errf(CodeConflict, "the pool already has %d servers, more than the new maximum of %d", count, sp.MaxServers)
	}
	return nil
}

// PlaceInput is one placement or resize decision.
type PlaceInput struct {
	Integration appdb.HostingIntegration
	Pool        appdb.HostingPool
	Want        Resources
	// Replace, for a resize, is the server whose current reservation is
	// swapped for Want. It stays on its node.
	Replace *appdb.HostingServer
}

// CheckServerBounds applies the pool's per-server minimum and maximum.
func CheckServerBounds(p appdb.HostingPool, want Resources) *Error {
	sp := p.Spec
	if want.VCPU < 1 || want.MemoryMB < 128 || want.StorageGB < 1 {
		return Errf(CodeInvalidRequest, "a server needs at least 1 vCPU, 128 MB of memory and 1 GB of storage")
	}
	check := func(name string, v, lo, hi int64, unit string) *Error {
		if lo > 0 && v < lo {
			return Errf(CodeInvalidRequest, "%s %d%s is below this pool's per-server minimum of %d%s", name, v, unit, lo, unit)
		}
		if hi > 0 && v > hi {
			return Errf(CodeInvalidRequest, "%s %d%s is above this pool's per-server maximum of %d%s", name, v, unit, hi, unit)
		}
		return nil
	}
	if e := check("vCPU", int64(want.VCPU), int64(sp.MinVCPU), int64(sp.MaxVCPU), ""); e != nil {
		return e
	}
	if e := check("memory", want.MemoryMB, sp.MinMemoryMB, sp.MaxMemoryMB, " MB"); e != nil {
		return e
	}
	return check("storage", want.StorageGB, sp.MinStorageGB, sp.MaxStorageGB, " GB")
}

// Place picks a node for a new server, or checks that a resized server
// still fits on its own node. Every level is checked: the server's own
// bounds, the integration's quota, the pool, the node's share of the pool
// and the node's physical capacity including workloads outside the pool.
func (s *Snapshot) Place(in PlaceInput) (string, *Error) {
	pool, integ, want := in.Pool, in.Integration, in.Want
	skip := ""
	if in.Replace != nil {
		skip = in.Replace.ID
	}
	if !slices.Contains(integ.Spec.PoolIDs, pool.ID) {
		return "", Errf(CodePermission, "this integration cannot use pool %s", pool.ID)
	}
	if pool.Spec.Maintenance && in.Replace == nil {
		return "", Errf(CodeCapacity, "pool %s is in maintenance and takes no new servers", pool.Name)
	}
	if e := CheckServerBounds(pool, want); e != nil {
		return "", e
	}
	// Integration quota.
	icommit, icount := s.committed(skip, func(srv appdb.HostingServer) bool { return srv.IntegrationID == integ.ID })
	if in.Replace == nil && integ.Spec.MaxServers > 0 && icount+1 > integ.Spec.MaxServers {
		return "", Errf(CodeLimitExceeded, "the integration already has its maximum of %d servers", integ.Spec.MaxServers)
	}
	ilimit := Resources{integ.Spec.MaxVCPU, integ.Spec.MaxMemoryMB, integ.Spec.MaxStorageGB}
	total := icommit.Plus(want)
	if ilimit.VCPU > 0 && total.VCPU > ilimit.VCPU || ilimit.MemoryMB > 0 && total.MemoryMB > ilimit.MemoryMB ||
		ilimit.StorageGB > 0 && total.StorageGB > ilimit.StorageGB {
		return "", Errf(CodeLimitExceeded, "the integration's quota would be exceeded (it holds %d vCPU, %d MB, %d GB of %s)",
			icommit.VCPU, icommit.MemoryMB, icommit.StorageGB, quotaText(ilimit))
	}
	// Pool.
	pcommit, pcount := s.committed(skip, func(srv appdb.HostingServer) bool { return srv.PoolID == pool.ID })
	if in.Replace == nil && pool.Spec.MaxServers > 0 && pcount+1 > pool.Spec.MaxServers {
		return "", Errf(CodeCapacity, "pool %s already holds its maximum of %d servers", pool.Name, pool.Spec.MaxServers)
	}
	allocatable := PoolAllocated(pool).Minus(PoolReserve(pool))
	if short := pcommit.Plus(want).Exceeds(allocatable); len(short) > 0 {
		return "", Errf(CodeCapacity, "pool %s is out of %s", pool.Name, strings.Join(short, ", "))
	}
	// Nodes.
	var candidates []string
	if in.Replace != nil {
		candidates = []string{in.Replace.NodeID}
	} else {
		for _, pn := range pool.Spec.Nodes {
			if pn.Status == "" || pn.Status == "active" {
				candidates = append(candidates, pn.NodeID)
			}
		}
	}
	type fit struct {
		id   string
		left Resources
	}
	var fits []fit
	var reasons []string
	for _, id := range candidates {
		n, ok := s.Nodes[id]
		pn, inPool := poolNode(pool, id)
		label := firstNonEmpty(n.Name, id)
		switch {
		case !ok || !inPool:
			reasons = append(reasons, label+": not in the pool")
			continue
		case !n.Known:
			reasons = append(reasons, label+": hardware not reported")
			continue
		case !n.GameCapable:
			reasons = append(reasons, label+": "+firstNonEmpty(n.Reason, "cannot run game servers"))
			continue
		}
		onNode, _ := s.committed(skip, func(srv appdb.HostingServer) bool { return srv.PoolID == pool.ID && srv.NodeID == id })
		poolLeft := nodeAlloc(pn).Minus(onNode)
		if short := want.Exceeds(poolLeft); len(short) > 0 {
			reasons = append(reasons, label+": pool share is out of "+strings.Join(short, ", "))
			continue
		}
		allHosted, _ := s.committed(skip, func(srv appdb.HostingServer) bool { return srv.NodeID == id })
		physLeft := n.Physical.Minus(s.HostReserve()).Minus(n.External).Minus(allHosted)
		if short := want.Exceeds(physLeft); len(short) > 0 {
			reasons = append(reasons, label+": the node itself is out of "+strings.Join(short, ", "))
			continue
		}
		fits = append(fits, fit{id, poolLeft.Minus(want)})
	}
	if len(fits) == 0 {
		if len(reasons) == 0 {
			reasons = append(reasons, "the pool has no active nodes")
		}
		return "", Errf(CodeCapacity, "no node in pool %s can take this server: %s", pool.Name, strings.Join(reasons, "; "))
	}
	if in.Replace != nil {
		return fits[0].id, nil
	}
	switch pool.Spec.Placement {
	case "pack":
		sort.SliceStable(fits, func(i, j int) bool { return fits[i].left.MemoryMB < fits[j].left.MemoryMB })
	case "preferred":
		rank := func(id string) int {
			if i := slices.Index(pool.Spec.PreferredNodes, id); i >= 0 {
				return i
			}
			return len(pool.Spec.PreferredNodes)
		}
		sort.SliceStable(fits, func(i, j int) bool {
			ri, rj := rank(fits[i].id), rank(fits[j].id)
			if ri != rj {
				return ri < rj
			}
			return fits[i].left.MemoryMB > fits[j].left.MemoryMB
		})
	default:
		sort.SliceStable(fits, func(i, j int) bool { return fits[i].left.MemoryMB > fits[j].left.MemoryMB })
	}
	return fits[0].id, nil
}

func quotaText(r Resources) string {
	part := func(v int64, unit string) string {
		if v <= 0 {
			return "unlimited " + unit
		}
		return fmt.Sprintf("%d %s", v, unit)
	}
	return part(int64(r.VCPU), "vCPU") + ", " + part(r.MemoryMB, "MB") + ", " + part(r.StorageGB, "GB")
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
