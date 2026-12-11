package gameserver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// CPU classes for game servers sold through a hosting integration.
//
//   - shared: a CPU ceiling (docker --cpus). Other workloads on the node
//     compete for the same cores, so performance can vary.
//   - priority: the same ceiling, in a top-level cgroup (PrioritySlice)
//     whose CPU weight is kept high enough that, with every core busy,
//     these servers together still get at least the CPU they were sold.
//   - dedicated: pinned to whole cores in an exclusive cpuset partition
//     (DedicatedSlice). The kernel removes those cores from every other
//     cgroup: containers, VMs, services and the host's own processes.
const (
	CPUShared    = "shared"
	CPUPriority  = "priority"
	CPUDedicated = "dedicated"

	PrioritySlice  = "ndlpriority.slice"
	DedicatedSlice = "ndldedicated.slice"
)

// ValidCPUClass reports whether c is a CPU class; empty is shared.
func ValidCPUClass(c string) bool {
	switch c {
	case "", CPUShared, CPUPriority, CPUDedicated:
		return true
	}
	return false
}

// CPUHost applies CPU classes on a node. The zero value works on the real
// host; tests point the paths at a fake tree and replace Run.
type CPUHost struct {
	CgroupRoot string // /sys/fs/cgroup
	SysCPU     string // /sys/devices/system/cpu
	UnitDir    string // /etc/systemd/system
	Run        func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (c CPUHost) root() string   { return firstSet(c.CgroupRoot, "/sys/fs/cgroup") }
func (c CPUHost) sysCPU() string { return firstSet(c.SysCPU, "/sys/devices/system/cpu") }
func (c CPUHost) units() string  { return firstSet(c.UnitDir, "/etc/systemd/system") }

func firstSet(v, def string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return def
}

func (c CPUHost) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if c.Run != nil {
		return c.Run(ctx, name, args...)
	}
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// FormatCPUList prints CPUs as the kernel's list format ("3,11,15").
func FormatCPUList(cpus []int) string {
	parts := make([]string, len(cpus))
	for i, c := range cpus {
		parts[i] = strconv.Itoa(c)
	}
	return strings.Join(parts, ",")
}

// ParseCPUList reads the kernel's list format ("0-3,8,10-11").
func ParseCPUList(s string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(strings.TrimSpace(s), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			return nil, fmt.Errorf("bad CPU list %q", s)
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil || b < a {
				return nil, fmt.Errorf("bad CPU list %q", s)
			}
		}
		for i := a; i <= b; i++ {
			out = append(out, i)
		}
	}
	return out, nil
}

// Cores is the node's physical cores, each the logical CPUs that share it,
// in core order.
func (c CPUHost) Cores() ([][]int, error) {
	online, err := os.ReadFile(filepath.Join(c.sysCPU(), "online"))
	if err != nil {
		return nil, err
	}
	cpus, err := ParseCPUList(string(online))
	if err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	var cores [][]int
	for _, cpu := range cpus {
		if seen[cpu] {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(c.sysCPU(), fmt.Sprintf("cpu%d", cpu), "topology", "thread_siblings_list"))
		sib := []int{cpu}
		if err == nil {
			if s, perr := ParseCPUList(string(raw)); perr == nil && len(s) > 0 {
				sib = s
			}
		}
		sort.Ints(sib)
		for _, s := range sib {
			seen[s] = true
		}
		cores = append(cores, sib)
	}
	sort.Slice(cores, func(i, j int) bool { return cores[i][0] < cores[j][0] })
	return cores, nil
}

// PickDedicated chooses whole cores for at least n logical CPUs, from the
// last core down, never the first core (the kernel's housekeeping core).
// The result keeps each core's threads together, so a 2-vCPU server on an
// SMT node gets one physical core.
func (c CPUHost) PickDedicated(n int) ([]int, error) {
	if n <= 0 {
		return nil, nil
	}
	cores, err := c.Cores()
	if err != nil {
		return nil, err
	}
	var out []int
	for i := len(cores) - 1; i >= 1 && len(out) < n; i-- {
		out = append(out, cores[i]...)
	}
	if len(out) < n {
		return nil, fmt.Errorf("the node has %d logical CPUs; at most %d can be dedicated (one core always stays with the host)", totalCPUs(cores), totalCPUs(cores)-len(cores[0]))
	}
	return out, nil
}

func totalCPUs(cores [][]int) int {
	n := 0
	for _, c := range cores {
		n += len(c)
	}
	return n
}

func (c CPUHost) sliceDir(slice string) string { return filepath.Join(c.root(), slice) }

// DedicatedCPUs is the partition's CPUs and whether it is an active
// exclusive partition.
func (c CPUHost) DedicatedCPUs() ([]int, bool) {
	raw, err := os.ReadFile(filepath.Join(c.sliceDir(DedicatedSlice), "cpuset.cpus"))
	if err != nil {
		return nil, false
	}
	cpus, _ := ParseCPUList(string(raw))
	part, _ := os.ReadFile(filepath.Join(c.sliceDir(DedicatedSlice), "cpuset.cpus.partition"))
	return cpus, strings.TrimSpace(string(part)) == "root"
}

// ApplyDedicated makes cpus an exclusive partition for dedicated servers,
// kept across reboots by a systemd slice unit. An empty list removes it and
// gives the cores back to everything else.
func (c CPUHost) ApplyDedicated(ctx context.Context, cpus []int) error {
	unit := filepath.Join(c.units(), DedicatedSlice)
	dir := c.sliceDir(DedicatedSlice)
	if len(cpus) == 0 {
		_ = os.WriteFile(filepath.Join(dir, "cpuset.cpus.partition"), []byte("member"), 0o644)
		if err := os.Remove(unit); err != nil && !os.IsNotExist(err) {
			return err
		}
		_, _ = c.run(ctx, "systemctl", "daemon-reload")
		return nil
	}
	list := FormatCPUList(cpus)
	body := "[Unit]\nDescription=No-dal dedicated CPU cores for game servers\n\n[Slice]\nAllowedCPUs=" + list + "\n"
	if err := os.WriteFile(unit, []byte(body), 0o644); err != nil {
		return err
	}
	if out, err := c.run(ctx, "systemctl", "daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := c.run(ctx, "systemctl", "start", DedicatedSlice); err != nil {
		return fmt.Errorf("systemctl start %s: %v: %s", DedicatedSlice, err, strings.TrimSpace(string(out)))
	}
	return c.EnsureDedicated(cpus)
}

// EnsureDedicated (re)asserts the exclusive partition, as after a reboot.
func (c CPUHost) EnsureDedicated(cpus []int) error {
	dir := c.sliceDir(DedicatedSlice)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("the dedicated CPU slice is not running: %w", err)
	}
	list := FormatCPUList(cpus)
	if err := os.WriteFile(filepath.Join(dir, "cpuset.cpus"), []byte(list), 0o644); err != nil {
		return fmt.Errorf("set dedicated CPUs: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cpuset.cpus.partition"), []byte("root"), 0o644); err != nil {
		return fmt.Errorf("make the dedicated CPUs exclusive: %w", err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "cpuset.cpus.partition"))
	if state := strings.TrimSpace(string(got)); state != "root" {
		_ = os.WriteFile(filepath.Join(dir, "cpuset.cpus.partition"), []byte("member"), 0o644)
		return fmt.Errorf("the kernel did not make the CPUs exclusive (%s); another cgroup may pin them", state)
	}
	return nil
}

// RebalancePriority sets the priority slice's CPU weight so that, with
// every core busy, its servers together get at least the CPU their
// ceilings add up to. Weight shares CPU between the cgroups at the top of
// the tree; the others keep their weights.
func (c CPUHost) RebalancePriority(ctx context.Context) error {
	dir := c.sliceDir(PrioritySlice)
	sold, err := c.childCPUQuota(dir)
	if err != nil {
		return nil // no priority servers yet
	}
	entries, err := os.ReadDir(c.root())
	if err != nil {
		return err
	}
	var others float64
	for _, e := range entries {
		if !e.IsDir() || e.Name() == PrioritySlice || e.Name() == DedicatedSlice {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(c.root(), e.Name(), "cpu.weight"))
		if err != nil {
			continue
		}
		if w, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64); err == nil {
			others += w
		}
	}
	total := float64(c.sharedCPUs())
	weight := PriorityWeight(sold, total, others)
	if out, err := c.run(ctx, "systemctl", "set-property", "--runtime", PrioritySlice, fmt.Sprintf("CPUWeight=%d", weight)); err != nil {
		return fmt.Errorf("set priority CPU weight: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// PriorityWeight is the weight a cgroup needs, against others' summed
// weight, to get at least sold of total CPUs under full contention:
// w/(w+others) >= sold/total. It stays within cgroup v2's 1-10000.
func PriorityWeight(sold, total, others float64) int {
	if sold <= 0 {
		return 100
	}
	if total <= sold {
		return 10000
	}
	w := math.Ceil(others * sold / (total - sold) * 1.1) // 10% headroom
	return int(min(max(w, 100), 10000))
}

// childCPUQuota adds the CPU ceilings (cpu.max) of a slice's children.
func (c CPUHost) childCPUQuota(dir string) (float64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var sum float64
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name(), "cpu.max"))
		if err != nil {
			continue
		}
		f := strings.Fields(string(raw))
		if len(f) != 2 || f[0] == "max" {
			continue
		}
		q, qerr := strconv.ParseFloat(f[0], 64)
		p, perr := strconv.ParseFloat(f[1], 64)
		if qerr == nil && perr == nil && p > 0 {
			sum += q / p
		}
	}
	return sum, nil
}

// sharedCPUs is how many CPUs the rest of the node has: all online CPUs
// less the dedicated partition.
func (c CPUHost) sharedCPUs() int {
	cores, err := c.Cores()
	if err != nil {
		return 1
	}
	n := totalCPUs(cores)
	if cpus, ok := c.DedicatedCPUs(); ok {
		n -= len(cpus)
	}
	return max(n, 1)
}

// ErrNoDedicated means a dedicated server was started on a node without
// dedicated cores.
var ErrNoDedicated = errors.New("this node has no dedicated CPU cores set up")

// RestoreDedicated re-asserts the dedicated partition after a reboot from
// the slice unit, if there is one.
func (c CPUHost) RestoreDedicated(ctx context.Context) error {
	raw, err := os.ReadFile(filepath.Join(c.units(), DedicatedSlice))
	if err != nil {
		return nil
	}
	var list string
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "AllowedCPUs="); ok {
			list = v
		}
	}
	cpus, err := ParseCPUList(list)
	if err != nil || len(cpus) == 0 {
		return nil
	}
	if out, err := c.run(ctx, "systemctl", "start", DedicatedSlice); err != nil {
		return fmt.Errorf("systemctl start %s: %v: %s", DedicatedSlice, err, strings.TrimSpace(string(out)))
	}
	return c.EnsureDedicated(cpus)
}

// CPUStatus is a node's CPU layout for the control node.
type CPUStatus struct {
	CPUs      int   `json:"cpus"`
	Cores     int   `json:"cores"`
	Dedicated []int `json:"dedicated"`
	Exclusive bool  `json:"exclusive"`
}

// Status reports the node's CPUs and its dedicated partition.
func (c CPUHost) Status() (CPUStatus, error) {
	cores, err := c.Cores()
	if err != nil {
		return CPUStatus{}, err
	}
	st := CPUStatus{CPUs: totalCPUs(cores), Cores: len(cores), Dedicated: []int{}}
	if cpus, ok := c.DedicatedCPUs(); ok {
		st.Dedicated, st.Exclusive = cpus, true
	}
	return st, nil
}

// Dedicate sets aside at least n logical CPUs (whole cores) for dedicated
// servers, or none for n 0, and reports the result.
func (c CPUHost) Dedicate(ctx context.Context, n int) (CPUStatus, error) {
	cpus, err := c.PickDedicated(n)
	if err != nil {
		return CPUStatus{}, err
	}
	if err := c.ApplyDedicated(ctx, cpus); err != nil {
		return CPUStatus{}, err
	}
	return c.Status()
}

// CPUStatus and CPUDedicate let the control node manage dedicated cores
// on its own node the way it does a secondary's agent.
func (h *LocalHost) CPUStatus(context.Context) (CPUStatus, error) { return h.CPU.Status() }

func (h *LocalHost) CPUDedicate(ctx context.Context, n int) (CPUStatus, error) {
	return h.CPU.Dedicate(ctx, n)
}
