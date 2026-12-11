package hosting

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
)

func testSnap(nodes ...Node) *Snapshot {
	s := &Snapshot{Nodes: map[string]Node{}}
	for _, n := range nodes {
		n.Known, n.GameCapable, n.MemoryMeasured = true, true, true
		if len(n.Storage) == 0 {
			n.Storage = []StorageSource{{ID: appdb.HostingDefaultStorage, Name: "data", Usable: true,
				PhysicalGB: n.Physical.StorageGB, ExternalGB: n.External.StorageGB}}
		}
		s.Nodes[n.ID] = n
	}
	return s
}

func integ(pools ...string) appdb.HostingIntegration {
	return appdb.HostingIntegration{ID: "int_a", Spec: appdb.HostingIntegrationSpec{PoolIDs: pools}}
}

func placeAll(t *testing.T, s *Snapshot, in appdb.HostingIntegration, pool appdb.HostingPool, want Resources, n int) int {
	t.Helper()
	ok := 0
	for i := 0; i < n; i++ {
		at, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: want})
		if err != nil {
			continue
		}
		ok++
		s.Servers = append(s.Servers, appdb.HostingServer{ID: string(rune('a' + i)), IntegrationID: in.ID, PoolID: pool.ID, NodeID: at.NodeID,
			Spec:   appdb.HostingServerSpec{StorageSource: at.Storage},
			Status: appdb.HostingServerRunning, VCPU: want.VCPU, MemoryMB: want.MemoryMB, StorageGB: want.StorageGB})
	}
	return ok
}

// The spec's worked example: 64 GB allocatable fits exactly eight 8 GB
// servers; the ninth is refused even though the host has more RAM.
func TestSixtyFourGBFitsExactlyEightServers(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 64, MemoryMB: 128 * 1024, StorageGB: 4000}})
	pool := appdb.HostingPool{ID: "p1", Name: "p1", Spec: appdb.HostingPoolSpec{
		Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 32, MemoryMB: 64 * 1024, StorageGB: 1000, Status: "active"}}}}
	if err := s.ValidatePool(pool); err != nil {
		t.Fatalf("pool should be valid: %v", err)
	}
	s.Pools = []appdb.HostingPool{pool}
	in := integ("p1")
	want := Resources{VCPU: 2, MemoryMB: 8 * 1024, StorageGB: 20}
	if got := placeAll(t, s, in, pool, want, 8); got != 8 {
		t.Fatalf("placed %d of 8", got)
	}
	_, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: want})
	if err == nil || err.Code != CodeCapacity {
		t.Fatalf("ninth server: want capacity_unavailable, got %v", err)
	}
	u := s.PoolUsage(pool)
	if u.Remaining.MemoryMB != 0 || u.Committed.MemoryMB != 64*1024 || u.Servers != 8 {
		t.Fatalf("usage %+v", u)
	}
	// A smaller server still fits in the unused CPU/disk? No: memory is full.
	if _, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{1, 128, 1}}); err == nil {
		t.Fatal("no memory is left, yet a server was placed")
	}
}

func TestPoolReserveAndHostReserve(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 16, MemoryMB: 32768, StorageGB: 500}})
	s.Settings.HostReserveMemoryMB = 4096
	// Physical 32 GB minus 4 GB host reserve leaves 28 GB to allocate.
	big := appdb.HostingPool{ID: "p1", Name: "p1", Spec: appdb.HostingPoolSpec{Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 8, MemoryMB: 30000, StorageGB: 100}}}}
	if err := s.ValidatePool(big); err == nil || err.Code != CodeCapacity {
		t.Fatalf("pool larger than physical-minus-reserve accepted: %v", err)
	}
	pool := appdb.HostingPool{ID: "p1", Name: "p1", Spec: appdb.HostingPoolSpec{ReserveMemoryMB: 4096,
		Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 8, MemoryMB: 16384, StorageGB: 100}}}}
	if err := s.ValidatePool(pool); err != nil {
		t.Fatal(err)
	}
	s.Pools = []appdb.HostingPool{pool}
	if got := placeAll(t, s, integ("p1"), pool, Resources{1, 4096, 10}, 10); got != 3 {
		t.Fatalf("pool reserve of 4 GB leaves 12 GB: want 3 servers of 4 GB, got %d", got)
	}
}

func TestNoDoubleCountingAcrossPoolsAndWorkloads(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 16, MemoryMB: 32768, StorageGB: 500}, External: Resources{VCPU: 4, MemoryMB: 8192, StorageGB: 100}})
	a := appdb.HostingPool{ID: "a", Name: "a", Spec: appdb.HostingPoolSpec{Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 6, MemoryMB: 12288, StorageGB: 200}}}}
	if err := s.ValidatePool(a); err != nil {
		t.Fatal(err)
	}
	s.Pools = []appdb.HostingPool{a}
	// 32-8 external = 24 GB; pool a holds 12, so pool b can have at most 12.
	b := appdb.HostingPool{ID: "b", Name: "b", Spec: appdb.HostingPoolSpec{Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 6, MemoryMB: 12289, StorageGB: 100}}}}
	if err := s.ValidatePool(b); err == nil {
		t.Fatal("second pool double-counted memory")
	}
	b.Spec.Nodes[0].MemoryMB = 12288
	if err := s.ValidatePool(b); err != nil {
		t.Fatal(err)
	}
	// Grow the unmanaged workloads: placement must notice the node itself is full.
	s.Pools = append(s.Pools, b)
	n := s.Nodes["n1"]
	n.External.MemoryMB = 26000 // 32768-26000 leaves 6768 MB < 8192
	s.Nodes["n1"] = n
	if _, err := s.Place(PlaceInput{Integration: integ("a"), Pool: a, Want: Resources{1, 8192, 10}}); err == nil {
		t.Fatal("placed past the node's physical memory after other workloads grew")
	}
}

func TestShrinkBelowAllocationsRejectedAndNodeRemovalBlocked(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 16, MemoryMB: 32768, StorageGB: 500}}, Node{ID: "n2", Physical: Resources{VCPU: 16, MemoryMB: 32768, StorageGB: 500}})
	pool := appdb.HostingPool{ID: "p", Name: "p", Spec: appdb.HostingPoolSpec{Nodes: []appdb.HostingPoolNode{
		{NodeID: "n1", VCPU: 8, MemoryMB: 16384, StorageGB: 100}, {NodeID: "n2", VCPU: 8, MemoryMB: 16384, StorageGB: 100}}}}
	s.Pools = []appdb.HostingPool{pool}
	s.Servers = []appdb.HostingServer{{ID: "s1", PoolID: "p", NodeID: "n2", Status: appdb.HostingServerRunning, VCPU: 2, MemoryMB: 8192, StorageGB: 50}}
	shrunk := pool
	shrunk.Spec.Nodes = []appdb.HostingPoolNode{pool.Spec.Nodes[0], {NodeID: "n2", VCPU: 8, MemoryMB: 4096, StorageGB: 100}}
	if err := s.ValidatePool(shrunk); err == nil || err.Code != CodeConflict {
		t.Fatalf("shrink below allocations: %v", err)
	}
	removed := pool
	removed.Spec.Nodes = pool.Spec.Nodes[:1]
	if err := s.ValidatePool(removed); err == nil || err.Code != CodeConflict {
		t.Fatalf("removing a node with servers: %v", err)
	}
	drained := pool
	drained.Spec.Nodes = []appdb.HostingPoolNode{pool.Spec.Nodes[0], {NodeID: "n2", VCPU: 8, MemoryMB: 16384, StorageGB: 100, Status: "draining"}}
	if err := s.ValidatePool(drained); err != nil {
		t.Fatal(err)
	}
	s.Pools = []appdb.HostingPool{drained}
	at, err := s.Place(PlaceInput{Integration: integ("p"), Pool: drained, Want: Resources{1, 1024, 5}})
	if node := at.NodeID; err != nil || node != "n1" {
		t.Fatalf("draining node took a new server: %s %v", node, err)
	}
	// A server on a draining node can still be resized in place.
	srv := s.Servers[0]
	if at, err := s.Place(PlaceInput{Integration: integ("p"), Pool: drained, Want: Resources{2, 12288, 50}, Replace: &srv}); err != nil || at.NodeID != "n2" {
		node := at.NodeID
		t.Fatalf("resize on draining node: %s %v", node, err)
	}
}

func TestPlacementStrategies(t *testing.T) {
	phys := Resources{VCPU: 32, MemoryMB: 65536, StorageGB: 1000}
	s := testSnap(Node{ID: "n1", Name: "n1", Physical: phys}, Node{ID: "n2", Name: "n2", Physical: phys})
	nodes := []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 16, MemoryMB: 32768, StorageGB: 500}, {NodeID: "n2", VCPU: 16, MemoryMB: 32768, StorageGB: 500}}
	s.Servers = []appdb.HostingServer{{ID: "x", PoolID: "p", NodeID: "n1", Status: appdb.HostingServerRunning, VCPU: 1, MemoryMB: 4096, StorageGB: 10}}
	want := Resources{1, 2048, 10}
	for strategy, expect := range map[string]string{"balanced": "n2", "pack": "n1", "preferred": "n2"} {
		pool := appdb.HostingPool{ID: "p", Name: "p", Spec: appdb.HostingPoolSpec{Placement: strategy, Nodes: nodes, PreferredNodes: []string{"n2"}}}
		s.Pools = []appdb.HostingPool{pool}
		at, err := s.Place(PlaceInput{Integration: integ("p"), Pool: pool, Want: want})
		if got := at.NodeID; err != nil || got != expect {
			t.Errorf("%s: got %s %v, want %s", strategy, got, err, expect)
		}
	}
}

func TestIntegrationQuotaAndIsolation(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 64, MemoryMB: 131072, StorageGB: 2000}})
	pool := appdb.HostingPool{ID: "p", Name: "p", Spec: appdb.HostingPoolSpec{Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 32, MemoryMB: 65536, StorageGB: 1000}}}}
	s.Pools = []appdb.HostingPool{pool}
	a := appdb.HostingIntegration{ID: "a", Spec: appdb.HostingIntegrationSpec{PoolIDs: []string{"p"}, MaxServers: 2, MaxMemoryMB: 6000}}
	b := appdb.HostingIntegration{ID: "b", Spec: appdb.HostingIntegrationSpec{PoolIDs: []string{"other"}}}
	if _, err := s.Place(PlaceInput{Integration: b, Pool: pool, Want: Resources{1, 1024, 5}}); err == nil || err.Code != CodePermission {
		t.Fatalf("integration without the pool placed a server: %v", err)
	}
	if got := placeAll(t, s, a, pool, Resources{1, 2048, 5}, 5); got != 2 {
		t.Fatalf("max_servers 2: placed %d", got)
	}
	s.Servers = s.Servers[:1]
	if _, err := s.Place(PlaceInput{Integration: a, Pool: pool, Want: Resources{1, 4096, 5}}); err == nil || err.Code != CodeLimitExceeded {
		t.Fatalf("memory quota: %v", err)
	}
}

func TestResizeReplacesOwnReservation(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 64, MemoryMB: 131072, StorageGB: 2000}})
	pool := appdb.HostingPool{ID: "p", Name: "p", Spec: appdb.HostingPoolSpec{Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 8, MemoryMB: 16384, StorageGB: 100}}}}
	s.Pools = []appdb.HostingPool{pool}
	srv := appdb.HostingServer{ID: "s", IntegrationID: "int_a", PoolID: "p", NodeID: "n1", Status: appdb.HostingServerRunning, VCPU: 4, MemoryMB: 8192, StorageGB: 50}
	s.Servers = []appdb.HostingServer{srv, {ID: "t", IntegrationID: "int_a", PoolID: "p", NodeID: "n1", Status: appdb.HostingServerRunning, VCPU: 2, MemoryMB: 4096, StorageGB: 20}}
	if _, err := s.Place(PlaceInput{Integration: integ("p"), Pool: pool, Want: Resources{6, 12288, 80}, Replace: &srv}); err != nil {
		t.Fatalf("grow to exactly fill: %v", err)
	}
	if _, err := s.Place(PlaceInput{Integration: integ("p"), Pool: pool, Want: Resources{6, 12289, 80}, Replace: &srv}); err == nil {
		t.Fatal("grow past the pool accepted")
	}
}

func TestServerBounds(t *testing.T) {
	pool := appdb.HostingPool{Spec: appdb.HostingPoolSpec{MinMemoryMB: 1024, MaxMemoryMB: 8192, MaxVCPU: 4}}
	if CheckServerBounds(pool, Resources{1, 512, 5}) == nil || CheckServerBounds(pool, Resources{5, 2048, 5}) == nil ||
		CheckServerBounds(pool, Resources{0, 2048, 5}) == nil || CheckServerBounds(pool, Resources{2, 2048, 5}) != nil {
		t.Fatal("bounds")
	}
}

func TestKeys(t *testing.T) {
	full, prefix, hash, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(full, "ndlh_"+prefix+"_") || strings.Contains(hash, full) {
		t.Fatalf("key format %q", full)
	}
	p, secret, ok := SplitKey(full)
	if !ok || p != prefix || !SecretMatches(secret, hash) || SecretMatches(secret+"x", hash) {
		t.Fatal("split/match")
	}
	if _, _, ok := SplitKey("ndlh_bad"); ok {
		t.Fatal("malformed key accepted")
	}
	if MaskKey(prefix) == full || strings.Contains(MaskKey(prefix), secret) {
		t.Fatal("mask leaks the secret")
	}
	if _, err := NormalizeScopes([]string{"servers.read", "root"}); err == nil {
		t.Fatal("unknown scope accepted")
	}
	eff := EffectiveScopes([]string{ScopeServersRead, ScopeServersCreate}, []string{ScopeServersRead, ScopeServersDestroy})
	if len(eff) != 1 || eff[0] != ScopeServersRead {
		t.Fatalf("effective %v", eff)
	}
	ips, err := NormalizeIPs([]string{"203.0.113.5", "198.51.100.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if !IPAllowed(ips, "198.51.100.77") || IPAllowed(ips, "203.0.113.6") || !IPAllowed(nil, "1.2.3.4") {
		t.Fatal("ip allow-list")
	}
	if _, err := NormalizeIPs([]string{"not-an-ip"}); err == nil {
		t.Fatal("bad ip accepted")
	}
}

func TestWebhookSignVerifyAndReplay(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"id":"evt_1"}`)
	h := Sign("whsec_x", now, body)
	if err := Verify("whsec_x", h, body, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if Verify("whsec_y", h, body, now) == nil || Verify("whsec_x", h, []byte(`{"id":"evt_2"}`), now) == nil {
		t.Fatal("bad signature accepted")
	}
	if Verify("whsec_x", h, body, now.Add(6*time.Minute)) == nil {
		t.Fatal("stale delivery accepted")
	}
	if RetryDelay(1) <= 0 || RetryDelay(10) > 2*time.Hour || RetryDelay(2) <= RetryDelay(1) {
		t.Fatal("retry delays")
	}
	if _, err := NormalizeEvents([]string{"server.provisioned", "bogus"}); err == nil {
		t.Fatal("unknown event accepted")
	}
}

func TestWebhookSSRF(t *testing.T) {
	for _, u := range []string{"http://example.com/hook", "ftp://example.com", "https://127.0.0.1/x", "https://10.0.0.5/x", "https://[::1]/x",
		"https://169.254.169.254/latest", "https://user:pw@example.com/x", "https://localhost/x"} {
		if _, err := ValidateWebhookURL(u, false); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
	if _, err := ValidateWebhookURL("https://hooks.example.com/ndl", false); err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "192.168.1.1", "172.16.0.1", "100.64.0.1", "169.254.1.1", "::1", "fc00::1", "0.0.0.0"} {
		if !PrivateIP(net.ParseIP(ip)) {
			t.Errorf("%s not private", ip)
		}
	}
	if PrivateIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("public ip flagged")
	}
	// The client refuses to dial loopback even if a name resolves there.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	if resp, err := SafeClient(false, 2*time.Second).Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Fatal("safe client reached a loopback server")
	}
	if resp, err := SafeClient(true, 2*time.Second).Get(srv.URL); err != nil {
		t.Fatalf("allow-private client: %v", err)
	} else {
		resp.Body.Close()
	}
}

func TestRateLimiter(t *testing.T) {
	var l Limiter
	ok := 0
	for i := 0; i < 20; i++ {
		if a, _ := l.Allow("k", 10); a {
			ok++
		}
	}
	if ok != 10 {
		t.Fatalf("allowed %d of a 10/min budget", ok)
	}
	if a, retry := l.Allow("k", 10); a || retry <= 0 {
		t.Fatal("no retry-after")
	}
	if a, _ := l.Allow("other", 10); !a {
		t.Fatal("keys share a bucket")
	}
}

// Half a core is a real allocation: a 2 vCPU pool holds exactly four 0.5
// vCPU servers, and amounts off the 0.1 grid are refused.
func TestFractionalCPU(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 8, MemoryMB: 32768, StorageGB: 500}})
	pool := appdb.HostingPool{ID: "p", Name: "p", Spec: appdb.HostingPoolSpec{
		Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 2, MemoryMB: 16384, StorageGB: 200, Status: "active"}}}}
	if err := s.ValidatePool(pool); err != nil {
		t.Fatal(err)
	}
	s.Pools = []appdb.HostingPool{pool}
	if got := placeAll(t, s, integ("p"), pool, Resources{0.5, 1024, 5}, 5); got != 4 {
		t.Fatalf("0.5 vCPU servers in a 2 vCPU pool: placed %d, want 4", got)
	}
	if _, err := s.Place(PlaceInput{Integration: integ("p"), Pool: pool, Want: Resources{0.15, 1024, 5}}); err == nil || err.Code != CodeInvalidRequest {
		t.Fatalf("0.15 vCPU: %v", err)
	}
	// Sums of tenths stay exact: 0.1 + 0.2 fills a 0.3 share.
	s2 := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 8, MemoryMB: 32768, StorageGB: 500}})
	small := pool
	small.Spec.Nodes = []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 0.3, MemoryMB: 4096, StorageGB: 20, Status: "active"}}
	s2.Pools = []appdb.HostingPool{small}
	if placeAll(t, s2, integ("p"), small, Resources{0.1, 512, 1}, 1)+placeAll(t, s2, integ("p"), small, Resources{0.2, 512, 1}, 1) != 2 {
		t.Fatal("0.1 + 0.2 did not fit a 0.3 vCPU share")
	}
	if p := (Resources{VCPU: 0.1}).Plus(Resources{VCPU: 0.2}); FmtCPU(p.VCPU) != "0.3" {
		t.Fatalf("0.1 + 0.2 = %v", p.VCPU)
	}
}

// Other workloads count by the RAM they use now, not by their limits, and
// hold no CPU: a node whose containers are allowed more than it has can
// still give a pool what is really free.
func TestMemoryCountsWhatIsInUse(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 24, MemoryMB: 64 * 1024, StorageGB: 800},
		External: Resources{MemoryMB: 24 * 1024}, WorkloadLimits: Resources{VCPU: 79, MemoryMB: 127 * 1024}})
	s.Settings.HostReserveMemoryMB = 2 * 1024
	ok := appdb.HostingPool{ID: "p", Name: "p", Spec: appdb.HostingPoolSpec{
		Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 24, MemoryMB: 38 * 1024, StorageGB: 100}}}}
	if err := s.ValidatePool(ok); err != nil {
		t.Fatalf("38 GB of 64 GB with 24 GB in use and 2 GB reserved: %v", err)
	}
	over := ok
	over.Spec.Nodes = []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 24, MemoryMB: 39 * 1024, StorageGB: 100}}
	if err := s.ValidatePool(over); err == nil || err.Code != CodeCapacity {
		t.Fatalf("39 GB should not fit: %v", err)
	}
	cpu := ok
	cpu.Spec.Nodes = []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 24.5, MemoryMB: 1024, StorageGB: 100}}
	if err := s.ValidatePool(cpu); err == nil || err.Code != CodeCapacity {
		t.Fatalf("more vCPU than threads: %v", err)
	}
	// Memory that cannot be measured is never sold.
	n := s.Nodes["n1"]
	n.MemoryMeasured = false
	s.Nodes["n1"] = n
	if err := s.ValidatePool(ok); err == nil {
		t.Fatal("memory was allocated on a node whose use cannot be read")
	}
}

// A pool can take a little of the fast local disk and a lot of a big
// storage pool on the same node. Each source is accounted on its own.
func TestStorageSources(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 32, MemoryMB: 65536}, Storage: []StorageSource{
		{ID: appdb.HostingDefaultStorage, Name: "local", Usable: true, PhysicalGB: 800, ExternalGB: 500},
		{ID: "hdd", Name: "storage", Kind: "zfs", Usable: true, PhysicalGB: 3700, ExternalGB: 2200},
		{ID: "lvm", Name: "blocks", Kind: "lvm", Reason: "this pool holds block volumes only"},
	}})
	s.Settings.HostReserveStorageGB = 50
	pool := appdb.HostingPool{ID: "p", Name: "p", Spec: appdb.HostingPoolSpec{Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 8, MemoryMB: 16384,
		Storage: []appdb.HostingPoolStorage{{Source: appdb.HostingDefaultStorage, StorageGB: 20}, {Source: "hdd", StorageGB: 1000}}}}}}
	pool.Spec.Nodes[0].NormalizeStorage()
	if pool.Spec.Nodes[0].StorageGB != 1020 {
		t.Fatalf("total storage %d", pool.Spec.Nodes[0].StorageGB)
	}
	if err := s.ValidatePool(pool); err != nil {
		t.Fatal(err)
	}
	big := pool
	big.Spec.Nodes = []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 8, MemoryMB: 16384, Storage: []appdb.HostingPoolStorage{{Source: "hdd", StorageGB: 1600}}}}
	if err := s.ValidatePool(big); err == nil || err.Code != CodeCapacity {
		t.Fatalf("1600 GB on a pool with 1500 GB free: %v", err)
	}
	local := pool
	local.Spec.Nodes = []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 8, MemoryMB: 16384, Storage: []appdb.HostingPoolStorage{{StorageGB: 251}}}}
	if err := s.ValidatePool(local); err == nil || err.Code != CodeCapacity {
		t.Fatalf("251 GB local with 300 free less a 50 GB host reserve: %v", err)
	}
	block := pool
	block.Spec.Nodes = []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 8, MemoryMB: 16384, Storage: []appdb.HostingPoolStorage{{Source: "lvm", StorageGB: 10}}}}
	if err := s.ValidatePool(block); err == nil || err.Code != CodeInvalidConfig {
		t.Fatalf("unusable source: %v", err)
	}
	s.Pools = []appdb.HostingPool{pool}
	in := integ("p")
	// The first source with room is used: two 10 GB servers fill local.
	for i, want := range []string{appdb.HostingDefaultStorage, appdb.HostingDefaultStorage, "hdd"} {
		at, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{1, 1024, 10}})
		if err != nil || at.Storage != want {
			t.Fatalf("server %d: %+v %v, want %s", i, at, err, want)
		}
		s.Servers = append(s.Servers, appdb.HostingServer{ID: "s" + string(rune('0'+i)), IntegrationID: in.ID, PoolID: "p", NodeID: at.NodeID,
			Status: appdb.HostingServerRunning, VCPU: 1, MemoryMB: 1024, StorageGB: 10, Spec: appdb.HostingServerSpec{StorageSource: at.Storage}})
	}
	// A disk never spans sources, and a named source is honoured.
	if _, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{1, 1024, 10}, Storage: appdb.HostingDefaultStorage}); err == nil {
		t.Fatal("full local storage took another server")
	}
	if at, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{1, 1024, 500}, Storage: "hdd"}); err != nil || at.Storage != "hdd" {
		t.Fatalf("named hdd source: %+v %v", at, err)
	}
	// A server keeps its source on resize, and grows only within it.
	srv := s.Servers[0]
	if _, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{1, 1024, 11}, Replace: &srv}); err == nil {
		t.Fatal("resize grew past the local share")
	}
	shrink := pool
	shrink.Spec.Nodes = []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 8, MemoryMB: 16384,
		Storage: []appdb.HostingPoolStorage{{Source: appdb.HostingDefaultStorage, StorageGB: 15}, {Source: "hdd", StorageGB: 1000}}}}
	if err := s.ValidatePool(shrink); err == nil || err.Code != CodeConflict {
		t.Fatalf("shrinking local below what servers hold: %v", err)
	}
}

// Dedicated servers take whole free dedicated CPUs, never shared ones;
// shared and priority servers never get dedicated CPUs.
func TestCPUClasses(t *testing.T) {
	s := testSnap(Node{ID: "n1", Physical: Resources{VCPU: 24, MemoryMB: 65536, StorageGB: 500}, DedicatedCPUs: []int{11, 23, 10, 22}})
	pool := appdb.HostingPool{ID: "p", Name: "p", Spec: appdb.HostingPoolSpec{
		// Wider than the node so the node's own CPU rules are what refuse.
		Nodes: []appdb.HostingPoolNode{{NodeID: "n1", VCPU: 30, MemoryMB: 32768, StorageGB: 400, Status: "active"}}}}
	s.Pools = []appdb.HostingPool{pool}
	in := integ("p")
	add := func(id string, vcpu float64, class string, at Placement) {
		s.Servers = append(s.Servers, appdb.HostingServer{ID: id, IntegrationID: in.ID, PoolID: "p", NodeID: at.NodeID, Status: appdb.HostingServerRunning,
			VCPU: vcpu, MemoryMB: 1024, StorageGB: 5, Spec: appdb.HostingServerSpec{CPUClass: class, Cores: at.Cores}})
	}
	at, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{2, 1024, 5}, CPUClass: "dedicated"})
	if err != nil || fmt.Sprint(at.Cores) != "[11 23]" {
		t.Fatalf("first dedicated: %+v %v", at, err)
	}
	add("d1", 2, "dedicated", at)
	if _, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{1.5, 1024, 5}, CPUClass: "dedicated"}); err == nil || err.Code != CodeInvalidRequest {
		t.Fatalf("fractional dedicated: %v", err)
	}
	if _, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{3, 1024, 5}, CPUClass: "dedicated"}); err == nil || err.Code != CodeCapacity {
		t.Fatalf("3 dedicated with 2 free: %v", err)
	}
	// Shared CPU is 24 less the 4 dedicated: 20, even while 2 dedicated
	// CPUs are still free.
	at, err = s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{16, 1024, 5}, CPUClass: "priority"})
	if err != nil || len(at.Cores) != 0 {
		t.Fatalf("priority: %+v %v", at, err)
	}
	add("p1", 16, "priority", at)
	if _, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{4.5, 1024, 5}}); err == nil || !strings.Contains(err.Message, "shared vCPU left") {
		t.Fatalf("shared past the dedicated cores: %v", err)
	}
	if _, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{4, 1024, 5}}); err != nil {
		t.Fatalf("shared within the rest: %v", err)
	}
	at, err = s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{2, 1024, 5}, CPUClass: "dedicated"})
	if err != nil || fmt.Sprint(at.Cores) != "[10 22]" {
		t.Fatalf("second dedicated: %+v %v", at, err)
	}
	add("d2", 2, "dedicated", at)
	// A dedicated server keeps its cores when resized, and gives back the
	// extra when it shrinks.
	d1 := s.Servers[0]
	if at, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{1, 1024, 5}, CPUClass: "dedicated", Replace: &d1}); err != nil || fmt.Sprint(at.Cores) != "[11]" {
		t.Fatalf("shrink: %+v %v", at, err)
	}
	if _, err := s.Place(PlaceInput{Integration: in, Pool: pool, Want: Resources{2, 1024, 5}, CPUClass: "bogus"}); err == nil {
		t.Fatal("unknown class accepted")
	}
}
