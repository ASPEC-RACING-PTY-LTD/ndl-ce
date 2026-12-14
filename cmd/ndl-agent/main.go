package main

import (
	"context"
	"fmt"
	"github.com/no-dal/ndl-ce/internal/buildinfo"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/no-dal/ndl-ce/internal/agentrpc"
	"github.com/no-dal/ndl-ce/internal/ctbackup"
	"github.com/no-dal/ndl-ce/internal/diskguard"
	"github.com/no-dal/ndl-ce/internal/edge"
	"github.com/no-dal/ndl-ce/internal/identity"
	"github.com/no-dal/ndl-ce/internal/lxc"
	"github.com/no-dal/ndl-ce/internal/metrics"
	"github.com/no-dal/ndl-ce/internal/ndnet"
	"github.com/no-dal/ndl-ce/internal/oci"
	"github.com/no-dal/ndl-ce/internal/qemu"
	"github.com/no-dal/ndl-ce/internal/shield"
	"github.com/no-dal/ndl-ce/internal/storage"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("ndl-agent", buildinfo.Version, buildinfo.ID())
		return
	}
	// The Claude Agent container runs this binary as its filter
	// filesystem (claudeagent.ServeHidden); nothing else of the agent runs.
	if len(os.Args) > 1 && os.Args[1] == "claude-fs" {
		if err := claudeFS(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "claude-fs:", err)
			os.Exit(1)
		}
		return
	}
	dir := os.Getenv("NODAL_DATA_DIR")
	if dir == "" {
		dir = "/var/lib/ndl"
	}
	ms, err := metrics.Open(filepath.Join(dir, "agent", "metrics.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer ms.Close()
	h := &agentrpc.Handler{
		Ident:     identity.Files{Dir: dir},
		Metrics:   ms,
		Workloads: &lxc.Engine{DataDir: dir},
		QEMU:      &qemu.Engine{DataDir: dir},
		OCI:       &oci.Engine{DataDir: dir},
		GameRoot:  dir,
		Shield:    agentrpc.ShieldEngine(dir),
		Edge:      agentrpc.EdgeEngine(dir),
		Disk: diskguard.New(filepath.Join(dir, "reserve", "ballast"),
			diskguard.Watch{Path: "/", Role: "root"},
			diskguard.Watch{Path: dir, Role: "data"},
			diskguard.Watch{Path: "/var/lib/postgresql", Role: "postgresql"},
		),
	}
	recoverStaleNetwork(dir)
	restoreDirectoryRoots(dir)
	ctbackup.RecoverOwnedFreezes()
	go ctbackup.WatchOwnedFreezes(nil)
	lxc.EnsureHostKeyringQuota()
	// Guest reconcile attaches into every running container and probes its
	// network. It must never delay serving the agent socket: while it ran
	// here, control could not poll the agent and the node showed stale.
	go reconcileRuntimeLXC(h.Workloads)
	go watchGuestNet(h.Workloads)
	go watchForward(dir)
	go watchShield(h.Shield)
	go watchEdge(h.Edge)
	go disableOrphanUnits(dir)
	go retireControl()
	go scrapeMetrics(ms, dir)
	go watchDisk(h.Disk)
	go watchFDs()
	go h.RefreshLoop(30 * time.Second)
	go h.SessionLoop(dir, 30*time.Second)
	go reattachQEMU(h.QEMU)
	// Game servers on secondary nodes come back on their own after a
	// reboot or crash, even while the control node is offline.
	go h.RunGameSelfHeal(context.Background())
	if err := agentrpc.Serve(h); err != nil {
		log.Fatal(err)
	}
}

func reattachQEMU(eng *qemu.Engine) {
	if eng == nil {
		return
	}
	_ = eng.ReattachApplied(context.Background())
}

func recoverStaleNetwork(dataDir string) {
	eng := &ndnet.Engine{StateDir: filepath.Join(dataDir, "net")}
	_ = eng.RecoverStale(time.Now().UTC())
	_ = eng.RestoreNAT(context.Background())
}

func restoreDirectoryRoots(dataDir string) {
	d := storage.Directory{Run: storage.LiveRun}
	_ = d.RestoreLoopMounts(context.Background(), filepath.Join(dataDir, "storage"))
}

func reconcileRuntimeLXC(eng *lxc.Engine) {
	if eng == nil {
		return
	}
	eng.ReconcileRuntimeConfigs()
}

// watchGuestNet re-probes guests whose network check failed so the warning
// clears once the network is back.
func watchGuestNet(eng *lxc.Engine) {
	if eng == nil {
		return
	}
	for {
		time.Sleep(2 * time.Minute)
		eng.RecheckGuestNet()
	}
}

// watchForward keeps No-dal bridge traffic accepted ahead of a host
// FORWARD drop policy (host Docker). Docker can start or restart after the
// agent, so the rules are re-asserted on a timer, not only at startup.
func watchForward(dataDir string) {
	eng := &ndnet.Engine{StateDir: filepath.Join(dataDir, "net")}
	blocked := false
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		st, err := eng.EnsureForwardAccept(ctx)
		cancel()
		switch {
		case err != nil:
			log.Printf("bridge forwarding: %v", err)
		case st.Inserted > 0 || st.Removed > 0:
			log.Printf("bridge forwarding: added %d and removed %d DOCKER-USER accept rule(s) for %s", st.Inserted, st.Removed, strings.Join(st.Bridges, ", "))
		}
		if st.Blocked && !blocked {
			log.Printf("bridge forwarding: %s; containers on %s have no network", st.Note, strings.Join(st.Bridges, ", "))
		}
		blocked = st.Blocked
		time.Sleep(30 * time.Second)
	}
}

// watchShield restores DDoS protection at start, before the control plane
// is up, and re-applies it when the node's addresses or uplink change or
// the tables were flushed.
func watchShield(eng *shield.Engine) {
	failing := ""
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := eng.Ensure(ctx)
		cancel()
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		if msg != failing {
			if msg != "" {
				log.Printf("ddos protection: %s", msg)
			} else if failing != "" {
				log.Printf("ddos protection: rules loaded again")
			}
			failing = msg
		}
		time.Sleep(30 * time.Second)
	}
}

// watchEdge brings edge tunnels back at start, before the control plane is
// up, and puts back anything removed since: a deleted interface, a flushed
// table, or a container that came back with a new address.
func watchEdge(eng *edge.Engine) {
	failing := ""
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := eng.Ensure(ctx)
		cancel()
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		if msg != failing {
			if msg != "" {
				log.Printf("edge forwarding: %s", msg)
			} else if failing != "" {
				log.Printf("edge forwarding: tunnels restored")
			}
			failing = msg
		}
		time.Sleep(15 * time.Second)
	}
}

func scrapeMetrics(ms *metrics.Store, dataDir string) {
	col := &metrics.Collector{FSRoot: "/", Store: ms, StorageRoot: filepath.Join(dataDir, "storage")}
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	_ = col.Scrape(time.Now().UTC())
	for range t.C {
		_ = col.Scrape(time.Now().UTC())
	}
}

// watchDisk refreshes host disk protection: levels, the gate, and the
// emergency reserve PostgreSQL relies on.
func watchDisk(g *diskguard.Guard) {
	last := diskguard.LevelOK
	note := ""
	for {
		st := g.Refresh()
		if st.Level != last {
			for _, fs := range st.Filesystems {
				log.Printf("disk protection: %s is %s (%.1f%% used, %d bytes free)", fs.Mount, fs.Level, fs.UsedPercent, fs.FreeBytes)
			}
			last = st.Level
		}
		if st.ReserveNote != "" && st.ReserveNote != note {
			log.Printf("disk protection: %s", st.ReserveNote)
		}
		note = st.ReserveNote
		time.Sleep(30 * time.Second)
	}
}
