package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"syscall"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
	"github.com/no-dal/ndl-ce/internal/rbac"
)

// gamePlanNode is the placement target as seen by preflight.
type gamePlanNode struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Architecture     string `json:"architecture,omitempty"`
	MemoryTotalBytes uint64 `json:"memory_total_bytes,omitempty"`
	MemoryCommitted  int64  `json:"memory_committed_bytes"`
	CPUs             int    `json:"cpus,omitempty"`
	DiskFreeBytes    uint64 `json:"disk_free_bytes,omitempty"`
}

// gamePlan is the single source of truth for what create will do. Preflight
// returns it; create refuses when Errors is non-empty.
type gamePlan struct {
	OK              bool                     `json:"ok"`
	Errors          []string                 `json:"errors"`
	Warnings        []string                 `json:"warnings"`
	Ports           []gameserver.Port        `json:"ports"`
	EnvUpdates      map[string]string        `json:"env_updates"`
	Image           string                   `json:"image"`
	ImageLabel      string                   `json:"image_label,omitempty"`
	Dependencies    []string                 `json:"dependencies,omitempty"`
	Node            *gamePlanNode            `json:"node"`
	Requirements    []gameserver.Requirement `json:"requirements,omitempty"`
	InstallMethod   string                   `json:"install_method"`
	UpdateProcedure string                   `json:"update_procedure"`

	env    map[string]string
	nodeID string
	cpus   int
	mem    int64
	disk   int64
}

func normalizeArch(a string) string {
	switch strings.ToLower(strings.TrimSpace(a)) {
	case "x86_64", "amd64", "x64":
		return "amd64"
	case "aarch64", "arm64", "armv8":
		return "arm64"
	}
	return strings.ToLower(strings.TrimSpace(a))
}

// planGameServer validates a create request against the template, the
// target node and the servers already placed there, and allocates ports.
func (s *Server) planGameServer(ctx context.Context, clusterID string, tmpl gameserver.Template, req createGameReq) *gamePlan {
	plan := &gamePlan{
		Errors: []string{}, Warnings: []string{}, EnvUpdates: map[string]string{},
		Requirements: tmpl.Requirements, InstallMethod: tmpl.InstallMethod(), UpdateProcedure: tmpl.UpdateProcedure(),
		Dependencies: tmpl.Dependencies,
	}
	fail := func(format string, args ...any) { plan.Errors = append(plan.Errors, fmt.Sprintf(format, args...)) }
	warn := func(format string, args ...any) { plan.Warnings = append(plan.Warnings, fmt.Sprintf(format, args...)) }

	// Environment: defaults, generated secrets, operator values.
	env := gameserver.MergeEnv(tmpl, req.Env)
	// Credentials the operator must supply are reported once, by the
	// requirement check below, with the reason they are needed.
	envForShape := map[string]string{}
	for k, v := range env {
		envForShape[k] = v
	}
	for _, r := range tmpl.RequirementsAt(gameserver.StageInstall) {
		if r.Env != "" && strings.TrimSpace(envForShape[r.Env]) == "" {
			envForShape[r.Env] = "pending"
		}
	}
	if err := gameserver.ValidateEnv(tmpl, envForShape); err != nil {
		fail("%s", err.Error())
	}
	for _, v := range tmpl.Variables {
		if v.FieldType == "select" && len(v.Options) > 0 && env[v.Env] != "" {
			ok := false
			for _, o := range v.Options {
				if o == env[v.Env] {
					ok = true
				}
			}
			if !ok {
				fail("%s must be one of %s", v.Name, strings.Join(v.Options, ", "))
			}
		}
	}
	if err := gameserver.CheckInstallRequirements(tmpl, env); err != nil {
		fail("%s", err.Error())
	}
	if err := gameserver.CheckStartRequirements(tmpl, env); err != nil {
		warn("The server can install, but it will not start until this is resolved: %s", err.Error())
	}
	for _, r := range tmpl.RequirementsAt(gameserver.StageOptional) {
		if r.Env != "" && strings.TrimSpace(env[r.Env]) == "" {
			warn("Optional: %s", r.Label)
		}
	}

	// Runtime image.
	label := strings.TrimSpace(req.ImageLabel)
	if label != "" {
		if _, ok := tmpl.Images[label]; !ok {
			fail("runtime %q is not offered by %s", label, tmpl.Name)
		}
	}
	plan.Image = tmpl.ImageFor(label)
	plan.ImageLabel = label
	if plan.Image == "" {
		fail("%s has no runtime image", tmpl.Name)
	}

	// Resources: keep what the operator asked for, fall back to template.
	plan.cpus = req.CPUs
	if plan.cpus <= 0 {
		plan.cpus = tmpl.DefaultCPUs
	}
	plan.mem = req.MemoryBytes
	if plan.mem <= 0 {
		plan.mem = int64(tmpl.DefaultMemoryMB) << 20
	}
	plan.disk = req.DiskBytes
	if plan.disk <= 0 {
		plan.disk = int64(tmpl.DefaultDiskMB) << 20
	}
	memMB := int(plan.mem >> 20)
	if tmpl.MinMemoryMB > 0 && memMB < tmpl.MinMemoryMB {
		warn("%d MiB RAM is below the %d MiB minimum for %s; expect crashes or out-of-memory kills.", memMB, tmpl.MinMemoryMB, tmpl.Name)
	} else if tmpl.DefaultMemoryMB > 0 && memMB < tmpl.DefaultMemoryMB {
		warn("%d MiB RAM is below the recommended %d MiB.", memMB, tmpl.DefaultMemoryMB)
	}
	if heap, err := parsePositiveInt(env["SERVER_MEMORY"]); err == nil && heap > memMB {
		fail("Java heap (SERVER_MEMORY %d MiB) is larger than the RAM limit (%d MiB).", heap, memMB)
	}

	// Placement: the control node, or a secondary node whose game runtime
	// is set up. The control node manages every server either way.
	control, _ := s.Store.GetNode(ctx, clusterID)
	nodeID := strings.TrimSpace(req.NodeID)
	controlID := ""
	if control != nil {
		controlID = control.ID
		if nodeID == "" {
			nodeID = control.ID
		}
		var target *appdb.Node
		if nodeID == control.ID {
			target = control
		} else if nodes, err := s.Store.ListClusterNodes(ctx, clusterID); err == nil {
			for i := range nodes {
				if nodes[i].ID == nodeID && nodes[i].RevokedAt == nil {
					target = &nodes[i]
				}
			}
		}
		switch {
		case target == nil:
			fail("Node %s is not part of this cluster.", nodeID)
		case target.ID != control.ID:
			st, err := s.gameRuntimeStatus(ctx, clusterID, target.ID, false)
			name := firstNonEmptyStr(target.Name, target.Hostname, target.ID)
			if err != nil {
				fail("Node %s cannot be reached: %s", name, err.Error())
			} else if !st.Ready {
				fail("Game servers are not set up on node %s yet (%s). Set them up from Game Servers > Nodes.", name, firstNonEmptyStr(st.Reason, "Docker is not running"))
			}
		}
		if target != nil {
			node := &gamePlanNode{ID: target.ID, Name: firstNonEmptyStr(target.Name, target.Hostname, target.ID)}
			var hp struct {
				Architecture string `json:"architecture"`
			}
			if len(target.HostPlatform) > 0 && json.Unmarshal(target.HostPlatform, &hp) == nil {
				node.Architecture = normalizeArch(hp.Architecture)
			}
			if inv, _ := s.Store.GetInventory(ctx, target.ID); inv != nil {
				if parsed, ok := decodeInv(inv); ok {
					node.MemoryTotalBytes = parsed.Memory.TotalBytes
					node.CPUs = parsed.CPU.Threads
					if node.Architecture == "" {
						node.Architecture = normalizeArch(firstNonEmptyStr(parsed.Host.Architecture, parsed.CPU.Architecture))
					}
				}
			}
			plan.Node = node
		}
	}
	plan.nodeID = nodeID

	if plan.Node != nil && plan.Node.Architecture != "" {
		supported := false
		for _, a := range tmpl.Arches() {
			if a == plan.Node.Architecture {
				supported = true
			}
		}
		if !supported {
			fail("%s runs on %s only; node %s is %s.", tmpl.Name, strings.Join(tmpl.Arches(), ", "), plan.Node.Name, plan.Node.Architecture)
		}
	}

	// Ports and memory already committed to servers on this node.
	used := map[string]string{}
	var committed, committedDisk int64
	committedCPU := 0
	rows, _ := s.Store.ListGameServers(ctx, clusterID)
	for _, row := range rows {
		rowNode := firstNonEmptyStr(row.NodeID, controlID)
		if rowNode != "" && nodeID != "" && rowNode != nodeID {
			continue
		}
		committed += row.MemoryBytes
		committedDisk += row.DiskBytes
		committedCPU += row.CPUs
		var ports []gameserver.Port
		_ = json.Unmarshal(row.PortsJSON, &ports)
		for _, p := range ports {
			used[gameserver.PortKey(gameserver.HostPortOf(p), p.Protocol)] = row.Name
		}
	}
	if plan.Node != nil {
		plan.Node.MemoryCommitted = committed
		if total := plan.Node.MemoryTotalBytes; total > 0 {
			if uint64(plan.mem) > total {
				fail("%d MiB RAM is more than node %s has (%d MiB).", memMB, plan.Node.Name, total>>20)
			} else if uint64(plan.mem+committed) > total {
				warn("Game servers on %s would reserve %d MiB of %d MiB RAM; running them all at once will overcommit memory.", plan.Node.Name, (plan.mem+committed)>>20, total>>20)
			}
		}
		if plan.Node.CPUs > 0 && plan.cpus > plan.Node.CPUs {
			fail("%d CPUs requested but node %s has %d.", plan.cpus, plan.Node.Name, plan.Node.CPUs)
		}
		// The node's game server caps (Game Servers > Nodes).
		if c, ok := s.gameNodeSettings(ctx, clusterID)[nodeID]; ok {
			if c.MaxVCPU > 0 && float64(committedCPU+plan.cpus) > c.MaxVCPU {
				fail("Node %s allows game servers %s vCPU in all; %d are taken and %d were asked for.", plan.Node.Name, hosting.FmtCPU(c.MaxVCPU), committedCPU, plan.cpus)
			}
			if c.MaxMemoryMB > 0 && (committed+plan.mem)>>20 > c.MaxMemoryMB {
				fail("Node %s allows game servers %s of RAM in all; %s is taken.", plan.Node.Name, hosting.FmtMB(c.MaxMemoryMB), hosting.FmtMB(committed>>20))
			}
			if c.MaxStorageGB > 0 && (committedDisk+plan.disk)/gib > c.MaxStorageGB {
				fail("Node %s allows game servers %d GB of disk in all; %d GB is taken.", plan.Node.Name, c.MaxStorageGB, committedDisk/gib)
			}
		}
		if free := s.gameNodeDiskFree(ctx, clusterID, nodeID); free > 0 {
			plan.Node.DiskFreeBytes = free
			if uint64(plan.disk) > free {
				warn("Only %d MiB disk is free on the game server volume; the install needs about %d MiB.", free>>20, plan.disk>>20)
			}
		}
	}

	rt := s.gameRuntime()
	hostNet := rt.NetworkMode == "host"
	probe := gameserver.PortProbe(gameserver.LocalPortFree)
	if rt.Run != nil || (controlID != "" && nodeID != controlID) {
		probe = nil // a fake runtime in tests, or another node's ports
	}
	if len(req.Ports) > 0 {
		if err := gameserver.CheckExplicitPorts(req.Ports, used, probe); err != nil {
			fail("%s", err.Error())
		}
		plan.Ports = req.Ports
	} else {
		alloc, err := gameserver.AllocatePorts(tmpl, used, probe, hostNet)
		if err != nil {
			fail("%s", err.Error())
		} else {
			plan.Ports = alloc.Ports
			plan.Warnings = append(plan.Warnings, alloc.Notes...)
			for k, v := range alloc.Env {
				if env[k] != v {
					plan.EnvUpdates[k] = v
				}
				env[k] = v
			}
		}
	}
	plan.env = env
	plan.OK = len(plan.Errors) == 0
	return plan
}

func parsePositiveInt(s string) (int, error) {
	var n int
	_, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &n)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("not a positive number")
	}
	return n, nil
}

func firstNonEmptyStr(parts ...string) string {
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			return p
		}
	}
	return ""
}

func diskFree(path string) uint64 {
	var st syscall.Statfs_t
	for p := path; p != "" && p != "/"; {
		if err := syscall.Statfs(p, &st); err == nil {
			return st.Bavail * uint64(st.Bsize)
		}
		idx := strings.LastIndex(p, "/")
		if idx <= 0 {
			break
		}
		p = p[:idx]
	}
	if err := syscall.Statfs("/", &st); err == nil {
		return st.Bavail * uint64(st.Bsize)
	}
	return 0
}

func (s *Server) preflightGameServer(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerCreate)
	if !ok {
		return
	}
	var req createGameReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	tmpl, err := s.resolveTemplate(r.Context(), p.User.ClusterID, req.TemplateID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	plan := s.planGameServer(r.Context(), p.User.ClusterID, tmpl, req)
	writeJSON(w, http.StatusOK, plan)
}

// gameTemplateView is a template plus computed catalogue facts.
type gameTemplateView struct {
	gameserver.Template
	InstallMethod   string                 `json:"install_method"`
	UpdateProcedure string                 `json:"update_procedure"`
	Verification    string                 `json:"verification"`
	LiveTest        *gameserver.LiveResult `json:"live_test,omitempty"`
}

func templateView(t gameserver.Template) gameTemplateView {
	v := gameTemplateView{Template: t, InstallMethod: t.InstallMethod(), UpdateProcedure: t.UpdateProcedure(), Verification: gameserver.VerificationLevel(t)}
	if r, ok := gameserver.LiveVerification(t.ID); ok {
		v.LiveTest = &r
	}
	return v
}

// gameNodeDiskFree is the free space on a node's game server disk, or 0
// when it cannot be read.
func (s *Server) gameNodeDiskFree(ctx context.Context, clusterID, nodeID string) uint64 {
	if !s.isSecondaryNode(ctx, clusterID, nodeID) {
		return diskFree(s.gameRuntime().Root)
	}
	h, err := s.gameHostOn(ctx, clusterID, nodeID)
	if err != nil {
		return 0
	}
	ops, ok := h.(gameserver.HostedOps)
	if !ok {
		return 0
	}
	fs, err := ops.DataFS(ctx, "")
	if err != nil || fs.TotalBytes <= fs.UsedBytes {
		return 0
	}
	return uint64(fs.TotalBytes - fs.UsedBytes)
}
