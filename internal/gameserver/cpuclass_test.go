package gameserver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeCPUTree is a node with 12 cores and 2 threads each (CPU n and n+12
// share a core, like the control node), a cgroup root and a unit folder.
func fakeCPUTree(t *testing.T) (CPUHost, *[]string) {
	t.Helper()
	base := t.TempDir()
	sys := filepath.Join(base, "sys")
	cg := filepath.Join(base, "cgroup")
	units := filepath.Join(base, "units")
	for _, d := range []string{sys, cg, units} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, v string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(sys, "online"), "0-23\n")
	for cpu := 0; cpu < 24; cpu++ {
		core := cpu % 12
		write(filepath.Join(sys, fmt.Sprintf("cpu%d", cpu), "topology", "thread_siblings_list"), fmt.Sprintf("%d,%d\n", core, core+12))
	}
	// Other top-level cgroups: system.slice and two containers.
	for _, name := range []string{"system.slice", "user.slice", "lxc.payload.a", "lxc.payload.b"} {
		write(filepath.Join(cg, name, "cpu.weight"), "100\n")
	}
	var calls []string
	host := CPUHost{CgroupRoot: cg, SysCPU: sys, UnitDir: units, Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		// systemd creates the slice's cgroup when it starts.
		if name == "systemctl" && len(args) == 2 && args[0] == "start" {
			_ = os.MkdirAll(filepath.Join(cg, args[1]), 0o755)
		}
		return nil, nil
	}}
	return host, &calls
}

func TestDedicatedCoresAreWholeAndExclusive(t *testing.T) {
	ctx := context.Background()
	host, calls := fakeCPUTree(t)
	cores, err := host.Cores()
	if err != nil || len(cores) != 12 || fmt.Sprint(cores[11]) != "[11 23]" {
		t.Fatalf("cores %v %v", cores, err)
	}
	// 3 vCPU rounds up to two whole cores, from the last core down.
	got, err := host.PickDedicated(3)
	if err != nil || FormatCPUList(got) != "11,23,10,22" {
		t.Fatalf("pick %v %v", got, err)
	}
	// The first core always stays with the host.
	if _, err := host.PickDedicated(23); err == nil || !strings.Contains(err.Error(), "at most 22") {
		t.Fatalf("all but one core: %v", err)
	}
	st, err := host.Dedicate(ctx, 4)
	if err != nil || FormatCPUList(st.Dedicated) != "11,23,10,22" || !st.Exclusive || st.CPUs != 24 || st.Cores != 12 {
		t.Fatalf("dedicate %+v %v", st, err)
	}
	unit, _ := os.ReadFile(filepath.Join(host.UnitDir, DedicatedSlice))
	if !strings.Contains(string(unit), "AllowedCPUs=11,23,10,22") {
		t.Fatalf("unit %s", unit)
	}
	part, _ := os.ReadFile(filepath.Join(host.CgroupRoot, DedicatedSlice, "cpuset.cpus.partition"))
	if strings.TrimSpace(string(part)) != "root" {
		t.Fatalf("partition %q", part)
	}
	// After a reboot the kernel forgets the partition; the unit brings it back.
	_ = os.WriteFile(filepath.Join(host.CgroupRoot, DedicatedSlice, "cpuset.cpus.partition"), []byte("member"), 0o644)
	if err := host.RestoreDedicated(ctx); err != nil {
		t.Fatal(err)
	}
	if cpus, ok := host.DedicatedCPUs(); !ok || FormatCPUList(cpus) != "11,23,10,22" {
		t.Fatalf("restored %v %v", cpus, ok)
	}
	// Giving them back removes the unit and the partition.
	if st, err := host.Dedicate(ctx, 0); err != nil || st.Exclusive {
		t.Fatalf("release %+v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(host.UnitDir, DedicatedSlice)); !os.IsNotExist(err) {
		t.Fatal("unit left behind")
	}
	if !strings.Contains(strings.Join(*calls, "\n"), "systemctl start "+DedicatedSlice) {
		t.Fatalf("calls %v", *calls)
	}
}

func TestPriorityWeightGivesSoldCPUUnderContention(t *testing.T) {
	// 4 priority vCPU on 24 CPUs against others weighing 400: under full
	// load the slice must get at least 4/24 of the CPU.
	w := PriorityWeight(4, 24, 400)
	if share := float64(w) / float64(w+400); share < 4.0/24 {
		t.Fatalf("weight %d gives %.3f, below %.3f", w, share, 4.0/24)
	}
	if PriorityWeight(0, 24, 400) != 100 || PriorityWeight(30, 24, 400) != 10000 {
		t.Fatal("bounds")
	}
	// Rebalance reads the slice's servers' ceilings and the others' weights.
	ctx := context.Background()
	host, calls := fakeCPUTree(t)
	dir := filepath.Join(host.CgroupRoot, PrioritySlice)
	for i, q := range []string{"150000 100000", "250000 100000"} { // 1.5 + 2.5 vCPU
		p := filepath.Join(dir, fmt.Sprintf("docker-%d.scope", i))
		_ = os.MkdirAll(p, 0o755)
		_ = os.WriteFile(filepath.Join(p, "cpu.max"), []byte(q+"\n"), 0o644)
	}
	if err := host.RebalancePriority(ctx); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("systemctl set-property --runtime %s CPUWeight=%d", PrioritySlice, PriorityWeight(4, 24, 400))
	if !strings.Contains(strings.Join(*calls, "\n"), want) {
		t.Fatalf("calls %v, want %s", *calls, want)
	}
}

func TestStartArgsByCPUClass(t *testing.T) {
	ctx := context.Background()
	var runs [][]string
	rt := NewRuntime(t.TempDir())
	rt.Run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "run" {
			runs = append(runs, args)
		}
		return []byte("ok\n"), nil
	}
	h := &LocalHost{RT: rt}
	start := func(spec RunSpec) string {
		runs = nil
		if _, err := h.Start(ctx, spec); err != nil {
			t.Fatal(err)
		}
		return strings.Join(runs[len(runs)-1], " ")
	}
	id := "0d1e2f30-0000-4000-8000-000000000001"
	shared := start(RunSpec{ID: id, Image: "img", CPUQuota: 0.5})
	if !strings.Contains(shared, "--cpus 0.5") || strings.Contains(shared, "--cgroup-parent") {
		t.Fatalf("shared: %s", shared)
	}
	prio := start(RunSpec{ID: id, Image: "img", CPUQuota: 2, CPUClass: CPUPriority})
	if !strings.Contains(prio, "--cgroup-parent "+PrioritySlice) || !strings.Contains(prio, "--cpus 2") {
		t.Fatalf("priority: %s", prio)
	}
	ded := start(RunSpec{ID: id, Image: "img", CPUQuota: 2, CPUClass: CPUDedicated, CPUSet: "11,23", DedicatedCPUs: "11,23,10,22"})
	if !strings.Contains(ded, "--cgroup-parent "+DedicatedSlice+" --cpuset-cpus 11,23") || strings.Contains(ded, "--cpus ") {
		t.Fatalf("dedicated: %s", ded)
	}
	if _, err := h.Start(ctx, RunSpec{ID: id, Image: "img", CPUClass: CPUDedicated, DedicatedCPUs: "11,23"}); err == nil {
		t.Fatal("dedicated without cores started")
	}
	if _, err := h.Start(ctx, RunSpec{ID: id, Image: "img", CPUClass: CPUDedicated, CPUSet: "11"}); err == nil {
		t.Fatal("dedicated on a node without dedicated cores started")
	}
}
