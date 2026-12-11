package appdb

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/no-dal/ndl-ce/internal/store"
	"github.com/no-dal/ndl-ce/migrations"
)

// hostingConformance checks the behaviour both stores must share: the
// uniqueness rules the reservation and idempotency logic rely on, released
// servers dropping out of lookups, and specs surviving a round trip.
func hostingConformance(t *testing.T, s HostingStore, cluster string) {
	t.Helper()
	ctx := context.Background()
	in := HostingIntegration{ID: "int_" + uuid.NewString()[:8], ClusterID: cluster, Name: "Panel", Status: HostingIntegrationActive,
		Spec: HostingIntegrationSpec{PoolIDs: []string{"p1"}, Permissions: []string{"servers.read"}, AllowedIPs: []string{"203.0.113.0/24"}}}
	if err := s.CreateHostingIntegration(ctx, in); err != nil {
		t.Fatal(err)
	}
	dup := in
	dup.ID = "int_other"
	if err := s.CreateHostingIntegration(ctx, dup); !errors.Is(err, ErrHostingDuplicate) {
		t.Fatalf("duplicate integration name: %v", err)
	}
	got, err := s.GetHostingIntegration(ctx, cluster, in.ID)
	if err != nil || got == nil || got.Spec.AllowedIPs[0] != "203.0.113.0/24" {
		t.Fatalf("integration round trip: %+v %v", got, err)
	}
	if other, _ := s.GetHostingIntegration(ctx, uuid.NewString(), in.ID); other != nil {
		t.Fatal("integration visible from another cluster")
	}
	pool := HostingPool{ID: "pool_" + uuid.NewString()[:8], ClusterID: cluster, Name: "P", Spec: HostingPoolSpec{
		Nodes: []HostingPoolNode{{NodeID: "n1", VCPU: 4.5, MemoryMB: 8192, StorageGB: 100, Status: "active",
			Storage: []HostingPoolStorage{{Source: HostingDefaultStorage, StorageGB: 20}, {Source: "sp1", StorageGB: 80}}}},
		UDPPorts: HostingPortRange{From: 30000, To: 30100}}}
	if err := s.CreateHostingPool(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.GetHostingPool(ctx, cluster, pool.ID); p == nil || p.Spec.Nodes[0].MemoryMB != 8192 || p.Spec.UDPPorts.To != 30100 ||
		p.Spec.Nodes[0].VCPU != 4.5 || p.Spec.Nodes[0].SourceGB("sp1") != 80 {
		t.Fatalf("pool round trip %+v", p)
	}

	exp := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	cred := HostingCredential{ID: "key_" + uuid.NewString()[:8], ClusterID: cluster, IntegrationID: in.ID, Name: "k", Prefix: uuid.NewString()[:12],
		SecretHash: "h", Scopes: []string{"servers.read"}, ExpiresAt: &exp, CreatedAt: time.Now()}
	if err := s.CreateHostingCredential(ctx, cred); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.GetHostingCredentialByPrefix(ctx, cred.Prefix); c == nil || c.SecretHash != "h" || c.ExpiresAt == nil || !c.ExpiresAt.Equal(exp) {
		t.Fatalf("credential round trip %+v", c)
	}
	if err := s.TouchHostingCredential(ctx, cred.ID, time.Now(), "203.0.113.4"); err != nil {
		t.Fatal(err)
	}

	srv := HostingServer{ID: "srv_" + uuid.NewString()[:8], ClusterID: cluster, IntegrationID: in.ID, PoolID: pool.ID, ExternalServiceID: "svc-1",
		NodeID: "n1", TemplateID: "t", Status: HostingServerProvisioning, VCPU: 0.5, MemoryMB: 1024, StorageGB: 10,
		Spec: HostingServerSpec{Name: "x", Configuration: map[string]string{"A": "b"}, StorageSource: "sp1"}}
	if err := s.CreateHostingServer(ctx, srv); err != nil {
		t.Fatal(err)
	}
	// Half a core and the storage source survive the round trip.
	if got, _ := s.GetHostingServerByExternal(ctx, in.ID, "svc-1"); got == nil || got.VCPU != 0.5 || got.Spec.StorageSource != "sp1" {
		t.Fatalf("server round trip %+v", got)
	}
	twin := srv
	twin.ID = "srv_twin"
	if err := s.CreateHostingServer(ctx, twin); !errors.Is(err, ErrHostingDuplicate) {
		t.Fatalf("second live server for one external id: %v", err)
	}
	if err := s.DeleteHostingPool(ctx, cluster, pool.ID); err == nil {
		t.Fatal("pool with a server deleted")
	}
	if err := s.DeleteHostingIntegration(ctx, cluster, in.ID); err == nil {
		t.Fatal("integration with a server deleted")
	}
	now := time.Now()
	srv.ReleasedAt, srv.Status = &now, HostingServerDestroyed
	if err := s.UpdateHostingServer(ctx, srv); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.GetHostingServerByExternal(ctx, in.ID, "svc-1"); g != nil {
		t.Fatal("released server still found by external id")
	}
	if list, _ := s.ListHostingServers(ctx, HostingServerFilter{ClusterID: cluster}); len(list) != 0 {
		t.Fatalf("released server listed: %d", len(list))
	}
	if list, _ := s.ListHostingServers(ctx, HostingServerFilter{ClusterID: cluster, IncludeReleased: true}); len(list) != 1 || list[0].Spec.Configuration["A"] != "b" {
		t.Fatalf("history %+v", list)
	}
	// The external id is free again once released.
	if err := s.CreateHostingServer(ctx, twin); err != nil {
		t.Fatalf("reuse after release: %v", err)
	}

	task := HostingTask{ID: "tsk_1" + uuid.NewString()[:6], ClusterID: cluster, IntegrationID: in.ID, ServerID: twin.ID, Kind: "create",
		Status: HostingTaskQueued, IdempotencyKey: "abc", Request: []byte(`{"a":1}`)}
	if err := s.CreateHostingTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	again := task
	again.ID = "tsk_2" + uuid.NewString()[:6]
	if err := s.CreateHostingTask(ctx, again); !errors.Is(err, ErrHostingDuplicate) {
		t.Fatalf("reused idempotency key: %v", err)
	}
	again.IdempotencyKey = ""
	if err := s.CreateHostingTask(ctx, again); err != nil {
		t.Fatal(err)
	}
	third := again
	third.ID = "tsk_3" + uuid.NewString()[:6]
	if err := s.CreateHostingTask(ctx, third); err != nil {
		t.Fatalf("two tasks without keys: %v", err)
	}
	if k, _ := s.GetHostingTaskByKey(ctx, in.ID, "abc"); k == nil || k.ID != task.ID {
		t.Fatal("task by key")
	}
	if q, _ := s.ListHostingTasks(ctx, HostingTaskFilter{ClusterID: cluster, Statuses: []string{HostingTaskQueued}, Limit: 10}); len(q) != 3 {
		t.Fatalf("queued tasks %d", len(q))
	}

	hook := HostingWebhook{ID: "whk_" + uuid.NewString()[:8], ClusterID: cluster, IntegrationID: in.ID, URL: "https://example.com/h", Events: []string{"server.provisioned"}, SecretSealed: "sealed", Active: true}
	if err := s.CreateHostingWebhook(ctx, hook); err != nil {
		t.Fatal(err)
	}
	d := HostingDelivery{ID: "dlv_" + uuid.NewString()[:8], ClusterID: cluster, IntegrationID: in.ID, WebhookID: hook.ID, EventID: "evt_1", Event: "server.provisioned",
		Payload: []byte(`{}`), Status: "pending", NextAttemptAt: time.Now().Add(-time.Second)}
	if err := s.CreateHostingDelivery(ctx, d); err != nil {
		t.Fatal(err)
	}
	d2 := d
	d2.ID = "dlv_x"
	if err := s.CreateHostingDelivery(ctx, d2); !errors.Is(err, ErrHostingDuplicate) {
		t.Fatalf("event delivered twice to one webhook: %v", err)
	}
	if due, _ := s.ListDueHostingDeliveries(ctx, time.Now(), 10); len(due) != 1 {
		t.Fatalf("due deliveries %d", len(due))
	}
	d.Status = "delivered"
	_ = s.UpdateHostingDelivery(ctx, d)
	if due, _ := s.ListDueHostingDeliveries(ctx, time.Now(), 10); len(due) != 0 {
		t.Fatalf("delivered still due %d", len(due))
	}

	for i := 0; i < 3; i++ {
		if err := s.AddHostingEvent(ctx, HostingEvent{ClusterID: cluster, IntegrationID: in.ID, Kind: "k", Detail: "d"}); err != nil {
			t.Fatal(err)
		}
	}
	if ev, _ := s.ListHostingEvents(ctx, cluster, in.ID, "", 2); len(ev) != 2 {
		t.Fatalf("events %d", len(ev))
	}
	st := HostingSettings{ClusterID: cluster, HostReserveMemoryMB: 2048, PublicAddress: "play.example.com"}
	if err := s.PutHostingSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.GetHostingSettings(ctx, cluster); g.HostReserveMemoryMB != 2048 || g.PublicAddress != "play.example.com" {
		t.Fatalf("settings %+v", g)
	}

	// Game server node settings (caps and public address per node).
	gn, ok := s.(interface {
		GetGameNodes(context.Context, string) (map[string]GameNode, error)
		PutGameNodes(context.Context, string, map[string]GameNode) error
	})
	if !ok {
		t.Fatal("store has no game node settings")
	}
	if m, err := gn.GetGameNodes(ctx, cluster); err != nil || len(m) != 0 {
		t.Fatalf("empty game nodes %v %v", m, err)
	}
	if err := gn.PutGameNodes(ctx, cluster, map[string]GameNode{"n2": {MaxVCPU: 6.5, MaxMemoryMB: 12288, PublicAddress: "play2.example.com"}}); err != nil {
		t.Fatal(err)
	}
	if m, _ := gn.GetGameNodes(ctx, cluster); m["n2"].MaxVCPU != 6.5 || m["n2"].MaxMemoryMB != 12288 || m["n2"].PublicAddress != "play2.example.com" {
		t.Fatalf("game nodes round trip %+v", m)
	}
	if err := gn.PutGameNodes(ctx, cluster, map[string]GameNode{}); err != nil {
		t.Fatal(err)
	}
	if m, _ := gn.GetGameNodes(ctx, cluster); len(m) != 0 {
		t.Fatalf("cleared game nodes %+v", m)
	}
}

func TestHostingStoreMemory(t *testing.T) {
	hostingConformance(t, NewMemory(), uuid.NewString())
}

// Run with NODAL_TEST_PG_EMPTY pointing at an empty database: it applies
// every migration, then runs the same checks as the in-memory store.
func TestHostingStorePostgres(t *testing.T) {
	dsn := os.Getenv("NODAL_TEST_PG_EMPTY")
	if dsn == "" {
		t.Skip("NODAL_TEST_PG_EMPTY not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	files, err := store.List(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Apply(ctx, store.SQLDB{DB: db}, files); err != nil {
		t.Fatal(err)
	}
	cluster := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO clusters (id, name) VALUES ($1, $2)`, cluster, "hosting"); err != nil {
		t.Fatal(err)
	}
	hostingConformance(t, &Postgres{DB: db}, cluster)
}
