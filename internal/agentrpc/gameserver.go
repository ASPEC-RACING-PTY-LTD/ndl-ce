package agentrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	agentv1 "github.com/no-dal/ndl-ce/gen/nodal/agent/v1"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/storage"
)

// Game server actions. The control plane is unprivileged; these are the
// only game server operations it can ask the agent for. Each one is scoped
// to server_id and its folder under the agent data dir.
const (
	gsEnsureData      = "ensure-data"
	gsRemoveData      = "remove-data"
	gsInstall         = "install"
	gsInstallProgress = "install-progress"
	gsLogTail         = "log-tail"
	gsStart           = "start"
	gsStop            = "stop"
	gsStopGraceful    = "stop-graceful"
	gsKill            = "kill"
	gsRunning         = "running"
	gsSend            = "send"
	gsLogs            = "logs"
	gsListDir         = "list-dir"
	gsReadFile        = "read-file"
	gsWriteFile       = "write-file"
	gsMkdir           = "mkdir"
	gsRemove          = "remove"
	gsRename          = "rename"
	gsExtract         = "extract"
	gsBackup          = "backup"
	gsRestoreBackup   = "restore-backup"
	gsDeleteBackup    = "delete-backup"
	gsReady           = "runtime-ready"
	gsWorkshopSync    = "workshop-sync"
	gsBackupScope     = "backup-scope"
	gsDatabase        = "database"
	gsDiskLimit       = "disk-limit"
	gsDiskUsage       = "disk-usage"
	gsUpdateLimits    = "update-limits"
	gsUsage           = "usage"
	gsDataFS          = "data-fs"
	gsPurgeBackups    = "purge-backups"
	gsPlaceData       = "place-data"
	gsHostMemory      = "host-memory"
	gsRuntimeSetup    = "runtime-setup"
	gsRuntimeStatus   = "runtime-status"
	gsHealList        = "heal-list"
	gsCPUStatus       = "cpu-status"
	gsCPUDedicate     = "cpu-dedicate"
)

// gameSpec carries the typed arguments for every game server action.
type gameSpec struct {
	Rel       string               `json:"rel,omitempty"`
	To        string               `json:"to,omitempty"`
	Max       int64                `json:"max,omitempty"`
	Tail      int                  `json:"tail,omitempty"`
	Line      string               `json:"line,omitempty"`
	StopCmd   string               `json:"stop_cmd,omitempty"`
	TimeoutMS int64                `json:"timeout_ms,omitempty"`
	BackupID  string               `json:"backup_id,omitempty"`
	Name      string               `json:"name,omitempty"`
	Server    *gameserver.Server   `json:"server,omitempty"`
	Template  *gameserver.Template `json:"template,omitempty"`
	Run       *gameserver.RunSpec  `json:"run,omitempty"`
	Sync      *gameserver.SyncCall `json:"sync,omitempty"`
	// Scope, when set, replaces the backup scope; absent, it is read.
	Scope *gameserver.BackupScope `json:"scope,omitempty"`
	DB    *gameserver.DBCall      `json:"db,omitempty"`
	// Bytes and Live are the disk-limit arguments.
	Bytes int64 `json:"bytes,omitempty"`
	Live  bool  `json:"live,omitempty"`
	// CPUs and NoSwap are the update-limits arguments (with Bytes).
	// CPUQuota, when set, is a fractional CPU limit and wins over CPUs.
	CPUs     int     `json:"cpus,omitempty"`
	CPUQuota float64 `json:"cpu_quota,omitempty"`
	NoSwap   bool    `json:"no_swap,omitempty"`
	// Base is a storage source folder (data-fs, place-data).
	Base string `json:"base,omitempty"`
	// CPUSet pins a dedicated server (update-limits); Count asks for that
	// many dedicated CPUs (cpu-dedicate).
	CPUSet string `json:"cpu_set,omitempty"`
	Count  int    `json:"count,omitempty"`
}

// gameResult is the JSON result of a game server action.
type gameResult struct {
	Dir      string                  `json:"dir,omitempty"`
	ID       string                  `json:"id,omitempty"`
	Text     string                  `json:"text,omitempty"`
	Running  bool                    `json:"running,omitempty"`
	Phase    string                  `json:"phase,omitempty"`
	Message  string                  `json:"message,omitempty"`
	Data     []byte                  `json:"data,omitempty"`
	Listing  *gameserver.DirListing  `json:"listing,omitempty"`
	Backup   *gameserver.BackupFile  `json:"backup,omitempty"`
	NotFound bool                    `json:"not_found,omitempty"`
	Sync     *gameserver.SyncReply   `json:"sync,omitempty"`
	Scope    *gameserver.BackupScope `json:"scope,omitempty"`
	DB       *gameserver.DBReply     `json:"db,omitempty"`
	Disk     *storage.SizedDirUsage  `json:"disk,omitempty"`
	Usage    *gameserver.ServerUsage `json:"usage,omitempty"`
	Memory   *gameserver.HostMemory  `json:"memory,omitempty"`
	Setup    *gameserver.SetupStatus `json:"setup,omitempty"`
	Healing  []string                `json:"healing,omitempty"`
	CPU      *gameserver.CPUStatus   `json:"cpu,omitempty"`
	FS       *gameserver.FSTotals    `json:"fs,omitempty"`
}

// gameProgress is the latest install phase per server, read by the
// control plane while an install RPC is running.
type gameProgress struct {
	phase, message, log string
}

var (
	gameHostOnce sync.Once
	gameHostInst *gameserver.LocalHost
	gameProgMu   sync.Mutex
	gameProgMap  = map[string]gameProgress{}
)

func (h *Handler) gameHost() *gameserver.LocalHost {
	if h.Games != nil {
		return h.Games
	}
	gameHostOnce.Do(func() {
		root := strings.TrimSpace(h.GameRoot)
		if root == "" {
			root = "/var/lib/ndl"
		}
		gameHostInst = gameserver.NewLocalHost(root)
	})
	return gameHostInst
}

var (
	gameSetupOnce sync.Once
	gameSetupInst *gameserver.Setup
)

// gameSetup installs the game runtime on this node when asked.
func (h *Handler) gameSetup() *gameserver.Setup {
	gameSetupOnce.Do(func() { gameSetupInst = &gameserver.Setup{RT: h.gameHost().RT} })
	return gameSetupInst
}

// RunGameSelfHeal keeps this node's self-healing game servers running
// (gameserver/selfheal.go), even while the control node is offline.
func (h *Handler) RunGameSelfHeal(ctx context.Context) {
	// Dedicated cores are an exclusive partition the kernel forgets at
	// reboot; put it back before anything starts on it.
	if err := h.gameHost().CPU.RestoreDedicated(ctx); err != nil {
		log.Printf("dedicated CPU cores: %v", err)
	}
	// Hosted (untrusted) servers' network isolation survives firewall
	// reloads and reboots.
	go h.gameHost().RunHostedFirewall(ctx, 30*time.Second)
	h.gameHost().RunSelfHeal(ctx, 90*time.Second, 30*time.Second)
}

func gameErr(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewError(connect.CodeFailedPrecondition, err)
}

func (h *Handler) execGameServer(ctx context.Context, m *agentv1.GameServer) (*connect.Response[agentv1.ExecuteResponse], error) {
	action := strings.TrimSpace(m.GetAction())
	id := strings.TrimSpace(m.GetServerId())
	if action == gsReady {
		if err := h.gameHost().Ready(ctx); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return connect.NewResponse(&agentv1.ExecuteResponse{Ok: true, Message: action, ResultJson: mustJSON(gameResult{})}), nil
	}
	if action == gsDataFS {
		var spec gameSpec
		if len(m.GetSpecJson()) > 0 {
			if err := json.Unmarshal(m.GetSpecJson(), &spec); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("game server spec is invalid"))
			}
		}
		fs, err := h.gameHost().DataFS(ctx, spec.Base)
		if err != nil {
			return nil, gameErr(err)
		}
		return connect.NewResponse(&agentv1.ExecuteResponse{Ok: true, Message: action, ResultJson: mustJSON(gameResult{FS: &fs})}), nil
	}
	if action == gsRuntimeSetup || action == gsRuntimeStatus {
		var st gameserver.SetupStatus
		if action == gsRuntimeSetup {
			st = h.gameSetup().Begin(ctx)
		} else {
			st = h.gameSetup().Status(ctx)
		}
		return connect.NewResponse(&agentv1.ExecuteResponse{Ok: true, Message: action, ResultJson: mustJSON(gameResult{Setup: &st})}), nil
	}
	if action == gsCPUStatus || action == gsCPUDedicate {
		var spec gameSpec
		if len(m.GetSpecJson()) > 0 {
			if err := json.Unmarshal(m.GetSpecJson(), &spec); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("game server spec is invalid"))
			}
		}
		cpu := h.gameHost().CPU
		var st gameserver.CPUStatus
		var err error
		if action == gsCPUDedicate {
			st, err = cpu.Dedicate(ctx, spec.Count)
		} else {
			st, err = cpu.Status()
		}
		if err != nil {
			return nil, gameErr(err)
		}
		return connect.NewResponse(&agentv1.ExecuteResponse{Ok: true, Message: action, ResultJson: mustJSON(gameResult{CPU: &st})}), nil
	}
	if action == gsHealList {
		ids := []string{}
		for _, spec := range h.gameHost().HealList() {
			ids = append(ids, spec.ID)
		}
		return connect.NewResponse(&agentv1.ExecuteResponse{Ok: true, Message: action, ResultJson: mustJSON(gameResult{Healing: ids})}), nil
	}
	if action == gsHostMemory {
		mem, err := h.gameHost().HostMemory(ctx)
		if err != nil {
			return nil, gameErr(err)
		}
		return connect.NewResponse(&agentv1.ExecuteResponse{Ok: true, Message: action, ResultJson: mustJSON(gameResult{Memory: &mem})}), nil
	}
	if !gameserver.ValidHostID(id) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("game server id is invalid"))
	}
	var spec gameSpec
	if len(m.GetSpecJson()) > 0 {
		if err := json.Unmarshal(m.GetSpecJson(), &spec); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("game server spec is invalid"))
		}
	}
	host := h.gameHost()
	var res gameResult
	var err error
	switch action {
	case gsEnsureData:
		res.Dir, err = host.EnsureData(ctx, id)
	case gsRemoveData:
		err = host.RemoveData(ctx, id)
	case gsPurgeBackups:
		err = host.PurgeBackups(ctx, id)
	case gsPlaceData:
		err = host.PlaceData(ctx, id, spec.Base)
	case gsDiskLimit:
		err = host.SetDiskLimit(ctx, id, spec.Bytes, spec.Live)
	case gsDiskUsage:
		var u storage.SizedDirUsage
		u, err = host.DiskUsage(ctx, id)
		res.Disk = &u
	case gsUpdateLimits:
		cpus := spec.CPUQuota
		if cpus <= 0 {
			cpus = float64(spec.CPUs)
		}
		err = host.UpdateLimits(ctx, id, cpus, spec.Bytes, spec.NoSwap, spec.CPUSet)
	case gsUsage:
		var u gameserver.ServerUsage
		u, err = host.Usage(ctx, id)
		res.Usage = &u
	case gsInstall:
		if spec.Server == nil || spec.Template == nil || spec.Server.ID != id {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("install needs the server and template"))
		}
		setGameProgress(id, gameProgress{phase: "downloading"})
		err = host.Install(ctx, *spec.Server, *spec.Template, func(phase, message, logTail string) {
			setGameProgress(id, gameProgress{phase: phase, message: message, log: logTail})
		})
		clearGameProgress(id)
	case gsInstallProgress:
		gameProgMu.Lock()
		p, ok := gameProgMap[id]
		gameProgMu.Unlock()
		res.Running = ok
		res.Phase, res.Message, res.Text = p.phase, p.message, p.log
	case gsLogTail:
		res.Text = host.LogTail(ctx, id, spec.Tail)
	case gsStart:
		if spec.Run == nil || spec.Run.ID != id {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("start needs a run spec for this server"))
		}
		res.ID, err = host.Start(ctx, *spec.Run)
	case gsStop:
		err = host.Stop(ctx, id)
	case gsStopGraceful:
		err = host.StopGraceful(ctx, id, spec.StopCmd, time.Duration(spec.TimeoutMS)*time.Millisecond)
	case gsKill:
		err = host.Kill(ctx, id)
	case gsRunning:
		res.Running = host.Running(ctx, id)
	case gsSend:
		err = host.Send(ctx, id, spec.Line)
	case gsWorkshopSync:
		if spec.Sync == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("workshop sync needs an operation"))
		}
		var reply gameserver.SyncReply
		reply, err = host.WorkshopSync(ctx, id, *spec.Sync)
		res.Sync = &reply
	case gsDatabase:
		if spec.DB == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("database needs an operation"))
		}
		var reply gameserver.DBReply
		reply, err = host.Database(ctx, id, *spec.DB)
		res.DB = &reply
	case gsBackupScope:
		var scope gameserver.BackupScope
		if spec.Scope != nil {
			scope, err = host.SetBackupScope(ctx, id, *spec.Scope)
		} else {
			scope, err = host.BackupScope(ctx, id)
		}
		res.Scope = &scope
	case gsLogs:
		res.Text, err = host.Logs(ctx, id, spec.Tail)
	case gsListDir:
		var listing gameserver.DirListing
		listing, err = host.ListDir(ctx, id, spec.Rel)
		res.Listing = &listing
	case gsReadFile:
		res.Data, err = host.ReadFile(ctx, id, spec.Rel, spec.Max)
	case gsWriteFile:
		err = host.WriteFile(ctx, id, spec.Rel, m.GetData())
	case gsMkdir:
		err = host.Mkdir(ctx, id, spec.Rel)
	case gsRemove:
		err = host.Remove(ctx, id, spec.Rel)
	case gsRename:
		err = host.Rename(ctx, id, spec.Rel, spec.To)
	case gsExtract:
		err = host.Extract(ctx, id, spec.Rel, m.GetData(), filepath.Base(spec.Name))
	case gsBackup:
		var b gameserver.BackupFile
		b, err = host.Backup(ctx, id, spec.BackupID)
		res.Backup = &b
	case gsRestoreBackup:
		err = host.RestoreBackup(ctx, id, spec.BackupID)
	case gsDeleteBackup:
		err = host.DeleteBackup(ctx, id, spec.BackupID)
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("game server action %q is not supported", action))
	}
	if err != nil {
		return nil, gameErr(err)
	}
	return connect.NewResponse(&agentv1.ExecuteResponse{Ok: true, Message: action, ResultJson: mustJSON(res)}), nil
}

func setGameProgress(id string, p gameProgress) {
	gameProgMu.Lock()
	gameProgMap[id] = p
	gameProgMu.Unlock()
}

func clearGameProgress(id string) {
	gameProgMu.Lock()
	delete(gameProgMap, id)
	gameProgMu.Unlock()
}
