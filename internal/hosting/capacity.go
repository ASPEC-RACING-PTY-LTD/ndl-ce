package hosting

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/no-dal/ndl-ce/internal/appdb"
)

// Resources is an amount of vCPU, RAM and disk. Managed servers are
// counted by full allocation: a server sold 8 GB counts 8 GB whether it
// uses 1 or 8. VCPU may be a fraction (0.5 is half of one core's time).
type Resources struct {
	VCPU      float64 `json:"vcpu"`
	MemoryMB  int64   `json:"memory_mb"`
	StorageGB int64   `json:"storage_gb"`
}

// milli is a CPU amount in thousandths, so sums and comparisons of
// fractions are exact.
func milli(v float64) int64 { return int64(math.Round(v * 1000)) }

// CPU rounds a CPU amount to the thousandth.
func CPU(v float64) float64 { return float64(milli(v)) / 1000 }

// FmtCPU prints a CPU amount without trailing zeros.
func FmtCPU(v float64) string { return strconv.FormatFloat(CPU(v), 'f', -1, 64) }

// ValidCPU reports whether v is a CPU amount a server or pool can hold: a
// multiple of 0.1.
func ValidCPU(v float64) bool { return milli(v)%100 == 0 }

func (a Resources) Plus(b Resources) Resources {
	return Resources{CPU(a.VCPU + b.VCPU), a.MemoryMB + b.MemoryMB, a.StorageGB + b.StorageGB}
}

func (a Resources) Minus(b Resources) Resources {
	return Resources{CPU(a.VCPU - b.VCPU), a.MemoryMB - b.MemoryMB, a.StorageGB - b.StorageGB}
}

// FloorZero clamps each amount at zero.
func (a Resources) FloorZero() Resources {
	return Resources{max(a.VCPU, 0), max(a.MemoryMB, 0), max(a.StorageGB, 0)}
}

// Exceeds lists the amounts in a that are larger than limit.
func (a Resources) Exceeds(limit Resources) []string {
	var out []string
	if milli(a.VCPU) > milli(limit.VCPU) {
		out = append(out, fmt.Sprintf("vCPU (%s needed, %s available)", FmtCPU(a.VCPU), FmtCPU(max(limit.VCPU, 0))))
	}
	if a.MemoryMB > limit.MemoryMB {
		out = append(out, fmt.Sprintf("memory (%s needed, %s available)", FmtMB(a.MemoryMB), FmtMB(max(limit.MemoryMB, 0))))
	}
	if a.StorageGB > limit.StorageGB {
		out = append(out, fmt.Sprintf("storage (%d GB needed, %d GB available)", a.StorageGB, max(limit.StorageGB, 0)))
	}
	return out
}

// FmtMB prints a memory amount in GB, or MB below 1 GB.
func FmtMB(mb int64) string {
	if mb < 1024 && mb > -1024 {
		return fmt.Sprintf("%d MB", mb)
	}
	return strconv.FormatFloat(math.Round(float64(mb)/1024*10)/10, 'f', -1, 64) + " GB"
}

// FitsIn reports whether every amount of a is within limit.
func (a Resources) FitsIn(limit Resources) bool { return len(a.Exceeds(limit)) == 0 }

// ServerResources is what a managed server reserves.
func ServerResources(s appdb.HostingServer) Resources {
	return Resources{s.VCPU, s.MemoryMB, s.StorageGB}
}

// StorageSource is one place on a node a managed server's disk can live:
// the game server data disk or a storage pool on the node.
type StorageSource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is "game_data", "directory" or "zfs".
	Kind string `json:"kind"`
	// PhysicalGB is the size of the filesystem.
	PhysicalGB int64 `json:"physical_gb"`
	// ExternalGB is what everything except managed servers' disks uses.
	ExternalGB int64 `json:"external_gb"`
	// ReserveGB is kept back on this source for the host.
	ReserveGB int64  `json:"reserve_gb"`
	Usable    bool   `json:"usable"`
	Reason    string `json:"reason,omitempty"`
}

// Node is what is known about one node's physical capacity.
type Node struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Physical is CPU threads, RAM (never swap) and the storage of every
	// usable source.
	Physical Resources `json:"physical"`
	// Known is false when the node has not reported its hardware; no
	// capacity on it can be sold then.
	Known bool `json:"known"`
	// External is what is outside this feature: the RAM in use right now by
	// everything except managed servers, and the disk space used on each
	// source. CPU is shared by time, so other workloads hold none of it.
	External Resources `json:"external"`
	// WorkloadLimits is what VMs, containers and unmanaged game servers on
	// the node may use at most. It is shown, not subtracted: those limits
	// add up to more than most nodes have.
	WorkloadLimits Resources `json:"workload_limits"`
	// MemoryMeasured is false when the RAM in use could not be read; no
	// memory on the node can be allocated then.
	MemoryMeasured bool `json:"memory_measured"`
	// Caps are the node's game server caps (0 is no cap), already applied
	// to Physical and External.
	Caps    Resources       `json:"caps"`
	Storage []StorageSource `json:"storage"`
	// DedicatedCPUs are the logical CPUs set aside, exclusively, for
	// dedicated servers. They are not part of the shared CPU.
	DedicatedCPUs []int `json:"dedicated_cpus"`
	// GameCapable says managed game servers can be placed here; Reason
	// says why not.
	GameCapable bool   `json:"game_capable"`
	Reason      string `json:"reason,omitempty"`
}

// Source finds a storage source on the node.
func (n Node) Source(id string) (StorageSource, bool) {
	id = appdb.HostingStorageSource(id)
	for _, st := range n.Storage {
		if st.ID == id {
			return st, true
		}
	}
	return StorageSource{}, false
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

// HostReserve is what every node keeps back for itself. The storage part
// applies to the game server data disk, which shares the host's own disk.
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

// committedGB is the disk managed servers hold on one source of a node,
// optionally only those of one pool.
func (s *Snapshot) committedGB(skip, poolID, nodeID, source string) int64 {
	source = appdb.HostingStorageSource(source)
	var gb int64
	for _, srv := range s.Servers {
		if srv.ReleasedAt != nil || srv.ID == skip || srv.NodeID != nodeID || (poolID != "" && srv.PoolID != poolID) {
			continue
		}
		if appdb.HostingStorageSource(srv.Spec.StorageSource) == source {
			gb += srv.StorageGB
		}
	}
	return gb
}

// CommittedGB is the disk a pool's managed servers hold on one source of a
// node.
func (s *Snapshot) CommittedGB(poolID, nodeID, source string) int64 {
	return s.committedGB("", poolID, nodeID, source)
}

// sourceFree is what a source has for pools: its size less what everything
// else uses, and less the host reserve on the game server data disk.
func (s *Snapshot) sourceFree(st StorageSource) int64 {
	free := st.PhysicalGB - st.ExternalGB
	if st.ID == appdb.HostingDefaultStorage {
		free -= s.Settings.HostReserveStorageGB
	}
	return free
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

// SourceUsage is one storage source's accounting across every pool.
type SourceUsage struct {
	Source         StorageSource `json:"source"`
	PoolsAllocated int64         `json:"pools_allocated_gb"`
	CommittedGB    int64         `json:"committed_gb"`
	UnallocatedGB  int64         `json:"unallocated_gb"`
}

// NodeUsage is one node's accounting across every pool.
type NodeUsage struct {
	Node           Node      `json:"node"`
	HostReserve    Resources `json:"host_reserve"`
	PoolsAllocated Resources `json:"pools_allocated"`
	Committed      Resources `json:"committed"`
	// Unallocated is what no pool, other use or reserve holds yet.
	Unallocated Resources     `json:"unallocated"`
	Storage     []SourceUsage `json:"storage"`
}

// nodeFree is what a node has for pools before any pool takes its share:
// CPU threads and RAM less the host reserve and RAM in use elsewhere.
// Dedicated cores are part of it: a pool's vCPU can be sold as either.
func (s *Snapshot) nodeFree(n Node) Resources {
	r := s.HostReserve()
	return Resources{CPU(n.Physical.VCPU - r.VCPU), n.Physical.MemoryMB - r.MemoryMB - n.External.MemoryMB, 0}
}

// sharedCPU is what a node has for shared and priority servers: its CPUs
// less the host reserve and the dedicated cores.
func (s *Snapshot) sharedCPU(n Node) float64 {
	return CPU(n.Physical.VCPU - s.HostReserve().VCPU - float64(len(n.DedicatedCPUs)))
}

// isDedicated reports a server's CPU class.
func isDedicated(srv appdb.HostingServer) bool { return srv.Spec.CPUClass == "dedicated" }

// freeCores is a node's dedicated CPUs no server holds, in the node's
// order (whole cores together).
func (s *Snapshot) freeCores(n Node, skip string) []int {
	held := map[int]bool{}
	for _, srv := range s.Servers {
		if srv.ReleasedAt != nil || srv.ID == skip || srv.NodeID != n.ID || !isDedicated(srv) {
			continue
		}
		for _, c := range srv.Spec.Cores {
			held[c] = true
		}
	}
	var out []int
	for _, c := range n.DedicatedCPUs {
		if !held[c] {
			out = append(out, c)
		}
	}
	return out
}

// NodeUsage reports what pools hold on a node and what is left.
func (s *Snapshot) NodeUsage(nodeID string) NodeUsage {
	n := s.Nodes[nodeID]
	u := NodeUsage{Node: n, HostReserve: s.HostReserve(), Storage: []SourceUsage{}}
	for _, p := range s.Pools {
		if pn, ok := poolNode(p, nodeID); ok {
			u.PoolsAllocated = u.PoolsAllocated.Plus(nodeAlloc(pn))
		}
	}
	u.Committed, _ = s.committed("", func(srv appdb.HostingServer) bool { return srv.NodeID == nodeID })
	free := s.nodeFree(n)
	u.Unallocated = Resources{CPU(free.VCPU - u.PoolsAllocated.VCPU), free.MemoryMB - u.PoolsAllocated.MemoryMB, 0}
	for _, st := range n.Storage {
		su := SourceUsage{Source: st, CommittedGB: s.committedGB("", "", nodeID, st.ID)}
		for _, p := range s.Pools {
			if pn, ok := poolNode(p, nodeID); ok {
				su.PoolsAllocated += pn.SourceGB(st.ID)
			}
		}
		if st.Usable {
			su.UnallocatedGB = max(s.sourceFree(st)-su.PoolsAllocated, 0)
			u.Unallocated.StorageGB += su.UnallocatedGB
		}
		u.Storage = append(u.Storage, su)
	}
	u.Unallocated = u.Unallocated.FloorZero()
	return u
}

var validNodeStatus = map[string]bool{"active": true, "maintenance": true, "draining": true}

// ValidatePool checks a pool before it is saved: capacity must exist on
// every node and storage source without counting any of it twice, and a
// change may never leave existing reservations without room.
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
	for _, v := range []float64{sp.MinVCPU, sp.MaxVCPU, sp.ReserveVCPU} {
		if !ValidCPU(v) {
			return Errf(CodeInvalidConfig, "vCPU amounts are steps of 0.1 (for example 0.5, 1 or 2.5)")
		}
	}
	if (sp.MaxVCPU > 0 && milli(sp.MinVCPU) > milli(sp.MaxVCPU)) || (sp.MaxMemoryMB > 0 && sp.MinMemoryMB > sp.MaxMemoryMB) ||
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
		if !ValidCPU(pn.VCPU) {
			return Errf(CodeInvalidConfig, "vCPU amounts are steps of 0.1 (for example 0.5, 1 or 2.5)")
		}
		n, ok := s.Nodes[pn.NodeID]
		if !ok {
			return Errf(CodeInvalidConfig, "node %s is not part of this cluster", pn.NodeID)
		}
		label := firstNonEmpty(n.Name, n.ID)
		if !n.Known {
			return Errf(CodeInvalidConfig, "node %s has not reported its hardware yet, so none of it can be allocated", label)
		}
		if !n.GameCapable {
			return Errf(CodeInvalidConfig, "node %s cannot run managed game servers: %s", label, firstNonEmpty(n.Reason, "it is not set up for them"))
		}
		if pn.MemoryMB > 0 && !n.MemoryMeasured {
			return Errf(CodeInvalidConfig, "the memory in use on node %s cannot be read, so none of it can be allocated", label)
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
		free := s.nodeFree(n).Minus(others)
		free.StorageGB = pn.StorageGB
		if short := nodeAlloc(pn).Exceeds(free); len(short) > 0 {
			return Errf(CodeCapacity, "node %s does not have that much free after the host reserve, the RAM in use now and other pools: %s",
				label, strings.Join(short, ", "))
		}
		for _, alloc := range pn.Sources() {
			st, ok := n.Source(alloc.Source)
			switch {
			case !ok:
				return Errf(CodeInvalidConfig, "storage %s is not on node %s", alloc.Source, label)
			case !st.Usable:
				return Errf(CodeInvalidConfig, "storage %s on node %s cannot hold game server disks: %s", st.Name, label, firstNonEmpty(st.Reason, "it is not available"))
			}
			var otherGB int64
			for _, op := range s.Pools {
				if op.ID == p.ID {
					continue
				}
				if on, ok := poolNode(op, pn.NodeID); ok {
					otherGB += on.SourceGB(st.ID)
				}
			}
			if left := s.sourceFree(st) - otherGB; alloc.StorageGB > left {
				return Errf(CodeCapacity, "storage %s on node %s has %d GB free after what is already on it and other pools; %d GB was asked for",
					st.Name, label, max(left, 0), alloc.StorageGB)
			}
		}
		used, count := s.committed("", func(srv appdb.HostingServer) bool { return srv.PoolID == p.ID && srv.NodeID == pn.NodeID })
		if short := used.Exceeds(nodeAlloc(pn)); len(short) > 0 {
			return Errf(CodeConflict, "%d managed servers on node %s already hold more than the new allocation: %s",
				count, label, strings.Join(short, ", "))
		}
		for _, st := range n.Storage {
			if gb := s.committedGB("", p.ID, pn.NodeID, st.ID); gb > pn.SourceGB(st.ID) {
				return Errf(CodeConflict, "managed servers on node %s already hold %d GB on storage %s, more than the new %d GB",
					label, gb, st.Name, pn.SourceGB(st.ID))
			}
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
	// Storage asks for one storage source; empty picks the first in the
	// pool's order with room.
	Storage string
	// CPUClass is "shared" (empty), "priority" or "dedicated".
	CPUClass string
	// Replace, for a resize, is the server whose current reservation is
	// swapped for Want. It stays on its node and storage.
	Replace *appdb.HostingServer
}

// Placement is where a server goes. Cores are a dedicated server's own
// logical CPUs.
type Placement struct {
	NodeID  string
	Storage string
	Cores   []int
}

// CheckServerBounds applies the pool's per-server minimum and maximum.
func CheckServerBounds(p appdb.HostingPool, want Resources) *Error {
	sp := p.Spec
	if milli(want.VCPU) < 100 || want.MemoryMB < 128 || want.StorageGB < 1 {
		return Errf(CodeInvalidRequest, "a server needs at least 0.1 vCPU, 128 MB of memory and 1 GB of storage")
	}
	if !ValidCPU(want.VCPU) {
		return Errf(CodeInvalidRequest, "vCPU is set in steps of 0.1 (for example 0.5, 1 or 2.5)")
	}
	if sp.MinVCPU > 0 && milli(want.VCPU) < milli(sp.MinVCPU) {
		return Errf(CodeInvalidRequest, "vCPU %s is below this pool's per-server minimum of %s", FmtCPU(want.VCPU), FmtCPU(sp.MinVCPU))
	}
	if sp.MaxVCPU > 0 && milli(want.VCPU) > milli(sp.MaxVCPU) {
		return Errf(CodeInvalidRequest, "vCPU %s is above this pool's per-server maximum of %s", FmtCPU(want.VCPU), FmtCPU(sp.MaxVCPU))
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
	if e := check("memory", want.MemoryMB, sp.MinMemoryMB, sp.MaxMemoryMB, " MB"); e != nil {
		return e
	}
	return check("storage", want.StorageGB, sp.MinStorageGB, sp.MaxStorageGB, " GB")
}

// Place picks a node and storage for a new server, or checks that a
// resized server still fits where it is. Every level is checked: the
// server's own bounds, the integration's quota, the pool, the node's share
// of the pool, the node's own capacity and the storage source's.
func (s *Snapshot) Place(in PlaceInput) (Placement, *Error) {
	pool, integ, want := in.Pool, in.Integration, in.Want
	skip := ""
	if in.Replace != nil {
		skip = in.Replace.ID
	}
	if !slices.Contains(integ.Spec.PoolIDs, pool.ID) {
		return Placement{}, Errf(CodePermission, "this integration cannot use pool %s", pool.ID)
	}
	if pool.Spec.Maintenance && in.Replace == nil {
		return Placement{}, Errf(CodeCapacity, "pool %s is in maintenance and takes no new servers", pool.Name)
	}
	if e := CheckServerBounds(pool, want); e != nil {
		return Placement{}, e
	}
	dedicated := in.CPUClass == "dedicated"
	switch in.CPUClass {
	case "", "shared", "priority":
	case "dedicated":
		if milli(want.VCPU)%1000 != 0 {
			return Placement{}, Errf(CodeInvalidRequest, "a dedicated server gets whole CPUs; ask for a whole number of vCPU")
		}
	default:
		return Placement{}, Errf(CodeInvalidRequest, "cpu_class must be shared, priority or dedicated")
	}
	// Integration quota.
	icommit, icount := s.committed(skip, func(srv appdb.HostingServer) bool { return srv.IntegrationID == integ.ID })
	if in.Replace == nil && integ.Spec.MaxServers > 0 && icount+1 > integ.Spec.MaxServers {
		return Placement{}, Errf(CodeLimitExceeded, "the integration already has its maximum of %d servers", integ.Spec.MaxServers)
	}
	ilimit := Resources{integ.Spec.MaxVCPU, integ.Spec.MaxMemoryMB, integ.Spec.MaxStorageGB}
	total := icommit.Plus(want)
	if ilimit.VCPU > 0 && milli(total.VCPU) > milli(ilimit.VCPU) || ilimit.MemoryMB > 0 && total.MemoryMB > ilimit.MemoryMB ||
		ilimit.StorageGB > 0 && total.StorageGB > ilimit.StorageGB {
		return Placement{}, Errf(CodeLimitExceeded, "the integration's quota would be exceeded (it holds %s vCPU, %s, %d GB of %s)",
			FmtCPU(icommit.VCPU), FmtMB(icommit.MemoryMB), icommit.StorageGB, quotaText(ilimit))
	}
	// Pool.
	pcommit, pcount := s.committed(skip, func(srv appdb.HostingServer) bool { return srv.PoolID == pool.ID })
	if in.Replace == nil && pool.Spec.MaxServers > 0 && pcount+1 > pool.Spec.MaxServers {
		return Placement{}, Errf(CodeCapacity, "pool %s already holds its maximum of %d servers", pool.Name, pool.Spec.MaxServers)
	}
	allocatable := PoolAllocated(pool).Minus(PoolReserve(pool))
	if short := pcommit.Plus(want).Exceeds(allocatable); len(short) > 0 {
		return Placement{}, Errf(CodeCapacity, "pool %s is out of %s", pool.Name, strings.Join(short, ", "))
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
		at   Placement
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
		case !n.MemoryMeasured:
			reasons = append(reasons, label+": the memory in use cannot be read")
			continue
		}
		onNode, _ := s.committed(skip, func(srv appdb.HostingServer) bool { return srv.PoolID == pool.ID && srv.NodeID == id })
		poolLeft := nodeAlloc(pn).Minus(onNode)
		poolLeft.StorageGB = 0 // storage is checked per source below
		cpuMem := Resources{want.VCPU, want.MemoryMB, 0}
		if short := cpuMem.Exceeds(poolLeft); len(short) > 0 {
			reasons = append(reasons, label+": pool share is out of "+strings.Join(short, ", "))
			continue
		}
		allHosted, _ := s.committed(skip, func(srv appdb.HostingServer) bool { return srv.NodeID == id })
		physLeft := s.nodeFree(n).Minus(Resources{allHosted.VCPU, allHosted.MemoryMB, 0})
		if short := cpuMem.Exceeds(physLeft); len(short) > 0 {
			reasons = append(reasons, label+": the node itself is out of "+strings.Join(short, ", "))
			continue
		}
		// CPU by class: dedicated servers take whole free dedicated CPUs;
		// shared and priority servers share what is not dedicated.
		var cores []int
		if dedicated {
			free := s.freeCores(n, skip)
			need := int(milli(want.VCPU) / 1000)
			// A resized server keeps the cores it has first.
			if in.Replace != nil {
				mine := append([]int(nil), in.Replace.Spec.Cores...)
				free = append(mine, removeInts(free, mine)...)
			}
			if len(free) < need {
				reasons = append(reasons, fmt.Sprintf("%s: %d dedicated CPUs free, %d needed", label, len(free), need))
				continue
			}
			cores = append([]int(nil), free[:need]...)
		} else {
			var sharedUsed float64
			for _, srv := range s.Servers {
				if srv.ReleasedAt == nil && srv.ID != skip && srv.NodeID == id && !isDedicated(srv) {
					sharedUsed += srv.VCPU
				}
			}
			if left := CPU(s.sharedCPU(n) - sharedUsed); milli(want.VCPU) > milli(left) {
				reasons = append(reasons, fmt.Sprintf("%s: %s shared vCPU left outside the dedicated cores", label, FmtCPU(max(left, 0))))
				continue
			}
		}
		src, why := s.pickSource(pool, pn, n, want.StorageGB, skip, in)
		if src == "" {
			reasons = append(reasons, label+": "+why)
			continue
		}
		fits = append(fits, fit{Placement{id, src, cores}, poolLeft.Minus(cpuMem)})
	}
	if len(fits) == 0 {
		if len(reasons) == 0 {
			reasons = append(reasons, "the pool has no active nodes")
		}
		return Placement{}, Errf(CodeCapacity, "no node in pool %s can take this server: %s", pool.Name, strings.Join(reasons, "; "))
	}
	if in.Replace != nil {
		return fits[0].at, nil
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
			ri, rj := rank(fits[i].at.NodeID), rank(fits[j].at.NodeID)
			if ri != rj {
				return ri < rj
			}
			return fits[i].left.MemoryMB > fits[j].left.MemoryMB
		})
	default:
		sort.SliceStable(fits, func(i, j int) bool { return fits[i].left.MemoryMB > fits[j].left.MemoryMB })
	}
	return fits[0].at, nil
}

// pickSource finds a storage source on a node with room for gb: in the
// pool's share of it and on the source itself. A resized server keeps its
// source; a request may name one. It returns "" and why when none fits.
func (s *Snapshot) pickSource(pool appdb.HostingPool, pn appdb.HostingPoolNode, n Node, gb int64, skip string, in PlaceInput) (string, string) {
	var order []string
	switch {
	case in.Replace != nil:
		order = []string{appdb.HostingStorageSource(in.Replace.Spec.StorageSource)}
	case in.Storage != "":
		order = []string{appdb.HostingStorageSource(in.Storage)}
	default:
		for _, st := range pn.Sources() {
			order = append(order, appdb.HostingStorageSource(st.Source))
		}
	}
	var why []string
	for _, id := range order {
		st, ok := n.Source(id)
		share := pn.SourceGB(id)
		switch {
		case share <= 0:
			why = append(why, "the pool has no storage on "+id)
			continue
		case !ok || !st.Usable:
			why = append(why, "storage "+firstNonEmpty(st.Name, id)+" is not available")
			continue
		}
		poolLeft := share - s.committedGB(skip, pool.ID, n.ID, id)
		srcLeft := s.sourceFree(st) - s.committedGB(skip, "", n.ID, id)
		switch {
		case gb > poolLeft:
			why = append(why, fmt.Sprintf("pool share of %s has %d GB left", st.Name, max(poolLeft, 0)))
		case gb > srcLeft:
			why = append(why, fmt.Sprintf("%s itself has %d GB left", st.Name, max(srcLeft, 0)))
		default:
			return id, ""
		}
	}
	if len(why) == 0 {
		why = append(why, "the pool has no storage on this node")
	}
	return "", "storage: " + strings.Join(why, ", ")
}

func quotaText(r Resources) string {
	part := func(set bool, v, unit string) string {
		if !set {
			return "unlimited " + unit
		}
		return v + " " + unit
	}
	return part(r.VCPU > 0, FmtCPU(r.VCPU), "vCPU") + ", " + part(r.MemoryMB > 0, FmtMB(r.MemoryMB), "memory") + ", " +
		part(r.StorageGB > 0, strconv.FormatInt(r.StorageGB, 10), "GB")
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func removeInts(from, drop []int) []int {
	d := map[int]bool{}
	for _, v := range drop {
		d[v] = true
	}
	var out []int
	for _, v := range from {
		if !d[v] {
			out = append(out, v)
		}
	}
	return out
}
