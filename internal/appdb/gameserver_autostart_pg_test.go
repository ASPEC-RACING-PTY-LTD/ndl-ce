package appdb

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/no-dal/ndl-ce/internal/store"
	"github.com/no-dal/ndl-ce/migrations"
)

// Run with NODAL_TEST_PG_EMPTY pointing at an empty database: it applies
// the migrations before 0089, adds a running and a stopped server, then
// checks 0089 turns autostart off only for the stopped one, and that the
// store reads and writes the setting.
func TestGameServerAutostartOnPostgres(t *testing.T) {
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
	var before, after []store.File
	for _, f := range files {
		if f.Name < "0089" {
			before = append(before, f)
		} else {
			after = append(after, f)
		}
	}
	if len(after) == 0 || !strings.HasPrefix(after[0].Name, "0089") {
		t.Fatalf("migration 0089 not found: %v", after)
	}
	if err := store.Apply(ctx, store.SQLDB{DB: db}, before); err != nil {
		t.Fatal(err)
	}
	cluster := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO clusters (id, name) VALUES ($1, $2)`, cluster, "gs-autostart"); err != nil {
		t.Fatal(err)
	}
	running, stopped := uuid.NewString(), uuid.NewString()
	for id, power := range map[string]string{running: "running", stopped: "stopped"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO game_servers (id, cluster_id, name, template_id, status, desired_power) VALUES ($1, $2, $3, 't', $4, $4)`, id, cluster, power, power); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Apply(ctx, store.SQLDB{DB: db}, after); err != nil {
		t.Fatal(err)
	}
	p := &Postgres{DB: db}
	got := func(id string) *GameServer {
		t.Helper()
		row, err := p.GetGameServer(ctx, cluster, id)
		if err != nil || row == nil {
			t.Fatalf("read %s: %v", id, err)
		}
		return row
	}
	if !got(running).Autostart {
		t.Fatal("a running server must keep autostart on")
	}
	if got(stopped).Autostart {
		t.Fatal("a stopped server must get autostart off")
	}

	fresh := GameServer{ID: uuid.NewString(), ClusterID: cluster, Name: "fresh", Status: "ready", DesiredPower: "stopped", Autostart: true, CreatedAt: time.Now().UTC()}
	if err := p.CreateGameServer(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if !got(fresh.ID).Autostart {
		t.Fatal("create lost autostart")
	}
	row := got(fresh.ID)
	row.Autostart = false
	if err := p.UpdateGameServer(ctx, *row); err != nil {
		t.Fatal(err)
	}
	if got(fresh.ID).Autostart {
		t.Fatal("update lost autostart off")
	}
}
