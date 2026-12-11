package control

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/google/uuid"
	"github.com/no-dal/ndl-ce/internal/agentrpc"
	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/auth"
	"github.com/no-dal/ndl-ce/internal/cluster"
	"github.com/no-dal/ndl-ce/internal/httpapi"
	"github.com/no-dal/ndl-ce/internal/liveupdate"
	"github.com/no-dal/ndl-ce/internal/ndltls"
	"github.com/no-dal/ndl-ce/internal/rbac"
	"github.com/no-dal/ndl-ce/internal/sdnotify"
	"github.com/no-dal/ndl-ce/internal/store"
	"github.com/no-dal/ndl-ce/internal/transport"
	"github.com/no-dal/ndl-ce/migrations"
)

// Config is process configuration.
type Config struct {
	Listen      string
	TLSListen   string
	HTTPListen  string
	CertDir     string
	DSN         string
	UIDir       string
	SetupHash   string
	AgentSock   string
	ControlSock string
	CADir       string
	HolderID    string
	LiveRoot    string
}

// LoadConfig reads environment.
func LoadConfig() Config {
	c := Config{
		Listen:      getenv("NODAL_LISTEN", ":8080"),
		TLSListen:   getenv("NODAL_TLS_LISTEN", ":443"),
		HTTPListen:  getenv("NODAL_HTTP_LISTEN", ":80"),
		CertDir:     getenv("NODAL_CERT_DIR", "/var/lib/ndl/certs"),
		DSN:         first(os.Getenv("NODAL_DSN"), os.Getenv("NODAL_DATABASE_URL")),
		UIDir:       getenv("NODAL_UI_DIR", "/usr/share/ndl/ui"),
		SetupHash:   os.Getenv("NODAL_SETUP_HASH"),
		AgentSock:   os.Getenv("NODAL_AGENT_SOCKET"),
		ControlSock: getenv("NODAL_CONTROL_SOCKET", transport.ControlSocket),
		CADir:       getenv("NODAL_CLUSTER_CA_DIR", "/var/lib/ndl/secrets/cluster-ca"),
		LiveRoot:    getenv("NODAL_LIVE_ROOT", liveupdate.DefaultRoot),
	}
	if c.DSN == "" {
		c.DSN = "postgresql:///nodal?host=/var/run/postgresql"
	}
	if c.SetupHash == "" {
		if h, err := httpapi.LoadSetupHash("/etc/ndl/setup.token.hash"); err == nil {
			c.SetupHash = h
		}
	}
	return c
}

func shutdownSignals() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func newLeaseHolderID() string {
	host, _ := os.Hostname()
	return fmt.Sprintf("%s-%d-%s", host, os.Getpid(), uuid.NewString())
}

// Run starts the control plane.
func Run(cfg Config) error {
	if err := RefuseRoot(); err != nil {
		return err
	}
	db, err := sql.Open("pgx", cfg.DSN)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := waitForDB(db, dbWaitTimeout); err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	bootCtx, bootCancel := context.WithTimeout(context.Background(), 30*time.Second)
	files, err := store.List(migrations.FS, ".")
	if err != nil {
		bootCancel()
		return err
	}
	if err := store.Apply(bootCtx, store.SQLDB{DB: db}, files); err != nil {
		bootCancel()
		return err
	}
	st := &appdb.Postgres{DB: db}
	if err := ensureReady(bootCtx, st, cfg.SetupHash); err != nil {
		bootCancel()
		return err
	}
	bootCancel()
	var ui fs.FS
	if cfg.UIDir != "" {
		if info, err := os.Stat(cfg.UIDir); err == nil && info.IsDir() {
			ui = os.DirFS(cfg.UIDir)
		}
	}
	// A live update can replace the packaged UI without a restart.
	if _, err := os.Lstat(filepath.Join(cfg.LiveRoot, "ui")); ui != nil || err == nil {
		ui = newLiveUI(cfg.LiveRoot, ui)
	}
	holder := cfg.HolderID
	if holder == "" {
		holder = newLeaseHolderID()
	}
	ca := cluster.CA{Dir: cfg.CADir}
	runCtx, stop := shutdownSignals()
	defer stop()
	lease := newWriterLease(st, holder, ca)
	leaseCtx, leaseCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err := lease.acquire(leaseCtx); err != nil {
		leaseCancel()
		return fmt.Errorf("another control plane holds the writer lease: %w", err)
	}
	leaseCancel()
	if lease.getClusterID() != "" {
		_ = ca.Ensure(time.Now().UTC())
	}
	lease.startRenewal()
	defer func() {
		relinquishCtx, relinquishCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer relinquishCancel()
		if err := lease.relinquish(relinquishCtx); err != nil {
			log.Printf("writer lease release: %v", err)
		}
	}()
	hub := &httpapi.EventHub{}
	agent := agentrpc.Client{Socket: cfg.AgentSock}
	challenges := &ndltls.ChallengeMem{}
	srv := &httpapi.Server{
		Store:     st,
		Lockout:   auth.NewLockout(),
		Agent:     agent,
		Observer:  agent,
		Logs:      agent,
		Storage:   agent,
		Network:   agent,
		Workloads: agent,
		IO:        agent,
		QEMU:      httpapi.AdaptQEMU(agent),
		VM:        httpapi.AdaptVM(agent),
		Migrate:   httpapi.AdaptMigrate(agent),
		OCI:       httpapi.AdaptOCI(agent),
		Docker:    httpapi.AdaptDocker(agent),
		Backup:    httpapi.AdaptBackup(agent),
		Object:    httpapi.AdaptObject(agent),
		Verify:    httpapi.AdaptVerify(agent),
		Update:    httpapi.AdaptUpdate(agent),
		GPU:       httpapi.AdaptGPU(agent),
		ZFS:       httpapi.AdaptZFS(agent),
		LVM:       httpapi.AdaptLVM(agent),
		Datastore: httpapi.AdaptDatastore(agent),
		// Host disk protection (status, usage, clean-up) lives in the agent.
		Disk: agent,
		Scan: agent,
		// Game servers run as root in the agent; the control plane only asks.
		GameHost: agentrpc.GameHost{Client: agent},
		// DDoS protection loads nftables rules on the node through the agent.
		Shield:      agent,
		EdgeAgent:   agent,
		Hub:         hub,
		UI:          ui,
		SetupHash:   cfg.SetupHash,
		DSN:         cfg.DSN,
		Listen:      cfg.Listen,
		TLSListen:   cfg.TLSListen,
		HTTPListen:  cfg.HTTPListen,
		CertDir:     ndltls.Dir{Root: cfg.CertDir},
		ClusterCA:   ca,
		LeaseHolder: holder,
		LiveUpdates: httpapi.LiveUpdatePaths{Root: cfg.LiveRoot},
		Challenges:  challenges,
	}
	recCtx, recCancel := context.WithTimeout(context.Background(), 20*time.Second)
	if n := srv.ReconcileInterruptedBackupRuns(recCtx); n > 0 {
		log.Printf("backup: marked %d interrupted run(s) after control restart", n)
	}
	if n := srv.ReconcileInterruptedGameInstalls(recCtx); n > 0 {
		log.Printf("game servers: marked %d interrupted install(s) after control restart", n)
	}
	recCancel()
	if n, b := httpapi.SweepStaleTempDirs(os.TempDir()); n > 0 {
		log.Printf("backup: removed %d interrupted staging folder(s), %d bytes", n, b)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if n := srv.CompactStoredBackupStats(ctx); n > 0 {
			log.Printf("backup: compacted stored statistics of %d backup(s)", n)
		}
	}()
	enabled, err := readCertificateEnabled(st)
	if err != nil {
		return fmt.Errorf("tls state is unreadable; refusing to start: %w", err)
	}
	if enabled {
		srv.TLSRequired = true
	}
	go srv.RunUptime(runCtx)
	go srv.RunCodehold(runCtx)
	go srv.RunAuditRetention(runCtx)
	go srv.RunTokenSweeper(runCtx)
	go srv.RunDockerPrune(runCtx)
	go srv.RunDeployments(runCtx)
	go srv.RunAutomations(runCtx)
	go srv.RunDDoS(runCtx)
	go srv.RunEdge(runCtx)
	go srv.RunUpdateHousekeeping(runCtx)
	go srv.RunGameSchedules(runCtx)
	go srv.RunGameAutostart(runCtx)
	go srv.RunHostingTasks(runCtx)
	go srv.RunHostingWebhooks(runCtx)
	go srv.RunHostingReconcile(runCtx)
	go srv.RunSearchIndexer(runCtx)
	go srv.RunWorkshopSync(runCtx)
	go srv.RunHelix(runCtx)
	go observer{
		Store: st, Agent: agent, Hub: hub, Nightly: srv.TickNightlyBackups,
		Alerts: srv.TickAlerts, Workers: srv.ObserveWorkers, UpdateCheck: srv.TickUpdateCheck,
		lastHealth: map[string]time.Time{}, dockerFP: map[string]string{},
	}.run(runCtx)
	handler := srv.Handler()
	instances, err := controlHTTPInstances(cfg, srv, handler, challenges)
	if err != nil {
		return err
	}
	// The database is migrated and the control socket is open, so API
	// callers queue on it rather than see connection refused.
	if err := sdnotify.Ready(); err != nil {
		log.Printf("sd_notify READY: %v", err)
	}
	return serveHTTPServers(runCtx, instances)
}

// dbWaitTimeout bounds how long control waits for PostgreSQL at startup.
// At boot postgresql.service reports finished before the cluster accepts
// connections, so a single ping fails and the unit restart-loops.
const dbWaitTimeout = 90 * time.Second

type pinger interface {
	PingContext(ctx context.Context) error
}

// waitForDB pings until the database answers or the timeout passes.
func waitForDB(db pinger, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	delay := 250 * time.Millisecond
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := db.PingContext(ctx)
		cancel()
		if err == nil {
			if attempt > 1 {
				log.Printf("postgres: ready after %d attempt(s)", attempt)
			}
			return nil
		}
		if time.Now().Add(delay).After(deadline) {
			return err
		}
		if attempt == 1 {
			log.Printf("postgres: not ready yet (%v); retrying for up to %s", err, timeout)
		}
		time.Sleep(delay)
		if delay < 4*time.Second {
			delay *= 2
		}
	}
}

func controlHTTPInstances(cfg Config, srv *httpapi.Server, handler http.Handler, challenges *ndltls.ChallengeMem) ([]*httpInstance, error) {
	if !srv.TLSRequired {
		return appendLocalControlSocket(cfg.ControlSock, handler, []*httpInstance{newHTTPInstance("http", cfg.Listen, handler).withInherited(inheritedTCP("http"))}), nil
	}
	mat, err := loadEnabledMaterial(cfg.CertDir)
	if err != nil {
		return nil, fmt.Errorf("tls is enabled; refusing to start without last-good material: %w", err)
	}
	srv.TLSServing = true
	tlsInst, err := newTLSInstance("https", cfg.TLSListen, mat.Certificate, handler)
	if err != nil {
		return nil, fmt.Errorf("tls listen %s: %w", cfg.TLSListen, err)
	}
	redir := redirectHandler("", challenges)
	instances := []*httpInstance{
		newHTTPInstance("http-redirect", cfg.Listen, redir).withInherited(inheritedTCP("http")),
		tlsInst,
	}
	if cfg.HTTPListen != "" && cfg.HTTPListen != cfg.Listen {
		instances = append(instances, newHTTPInstance("http-redirect", cfg.HTTPListen, redir))
	}
	return appendLocalControlSocket(cfg.ControlSock, handler, instances), nil
}

func readCertificateEnabled(st appdb.Store) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return certificateEnabled(ctx, st)
}

func certificateEnabled(ctx context.Context, st appdb.Store) (bool, error) {
	c, err := st.GetCluster(ctx)
	if err != nil {
		return false, err
	}
	if c == nil {
		return false, nil
	}
	cert, err := st.GetCertificate(ctx, c.ID)
	if err != nil {
		return false, err
	}
	return cert != nil && cert.Enabled, nil
}

func ensureReady(ctx context.Context, st appdb.Store, setupHash string) error {
	c, err := st.GetCluster(ctx)
	if err != nil {
		return err
	}
	if c == nil {
		// Cluster is created at first setup claim so replay has a durable row.
		return nil
	}
	return st.EnsureRoles(ctx, c.ID, rbac.SeedRoles())
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func first(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
