package agentrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"

	"connectrpc.com/connect"
	agentv1 "github.com/no-dal/ndl-ce/gen/nodal/agent/v1"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/storage"
)

// GameHost is the control plane's gameserver.Host: every operation runs in
// the root agent, so the unprivileged control plane never touches Docker or
// the server folders itself.
type GameHost struct {
	Client Client
	// ProgressEvery is how often a running install is polled for progress.
	ProgressEvery time.Duration
}

var _ gameserver.Host = GameHost{}
var _ gameserver.HostedOps = GameHost{}

func (g GameHost) call(ctx context.Context, action, id string, spec gameSpec, data []byte) (gameResult, error) {
	raw, err := json.Marshal(spec)
	if err != nil {
		return gameResult{}, err
	}
	res, err := g.Client.rpc().Execute(ctx, connect.NewRequest(&agentv1.ExecuteRequest{
		Method: &agentv1.ExecuteRequest_GameServer{GameServer: &agentv1.GameServer{
			Action: action, ServerId: id, SpecJson: raw, Data: data,
		}},
	}))
	if err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) {
			if ce.Code() == connect.CodeNotFound {
				return gameResult{}, fmt.Errorf("%s: %w", ce.Message(), fs.ErrNotExist)
			}
			return gameResult{}, errors.New(ce.Message())
		}
		return gameResult{}, err
	}
	var out gameResult
	if len(res.Msg.GetResultJson()) > 0 {
		if err := json.Unmarshal(res.Msg.GetResultJson(), &out); err != nil {
			return gameResult{}, err
		}
	}
	return out, nil
}

// Ready reports whether the agent's host can run game servers.
func (g GameHost) Ready(ctx context.Context) error {
	_, err := g.call(ctx, gsReady, "", gameSpec{}, nil)
	return err
}

func (g GameHost) EnsureData(ctx context.Context, id string) (string, error) {
	res, err := g.call(ctx, gsEnsureData, id, gameSpec{}, nil)
	return res.Dir, err
}

func (g GameHost) RemoveData(ctx context.Context, id string) error {
	_, err := g.call(ctx, gsRemoveData, id, gameSpec{}, nil)
	return err
}

// SetDiskLimit creates or changes the hard size limit of the server's data
// folder (gameserver.DiskQuota).
func (g GameHost) SetDiskLimit(ctx context.Context, id string, bytes int64, live bool) error {
	_, err := g.call(ctx, gsDiskLimit, id, gameSpec{Bytes: bytes, Live: live}, nil)
	return err
}

// DiskUsage reports the data folder's limit and usage.
func (g GameHost) DiskUsage(ctx context.Context, id string) (storage.SizedDirUsage, error) {
	res, err := g.call(ctx, gsDiskUsage, id, gameSpec{}, nil)
	if err != nil {
		return storage.SizedDirUsage{}, err
	}
	if res.Disk == nil {
		return storage.SizedDirUsage{}, nil
	}
	return *res.Disk, nil
}

// UpdateLimits changes a running server's CPU and memory limits.
func (g GameHost) UpdateLimits(ctx context.Context, id string, cpus float64, memoryBytes int64, noSwap bool, cpuset string) error {
	_, err := g.call(ctx, gsUpdateLimits, id, gameSpec{CPUQuota: cpus, Bytes: memoryBytes, NoSwap: noSwap, CPUSet: cpuset}, nil)
	return err
}

// Usage measures a running server.
func (g GameHost) Usage(ctx context.Context, id string) (gameserver.ServerUsage, error) {
	res, err := g.call(ctx, gsUsage, id, gameSpec{}, nil)
	if err != nil || res.Usage == nil {
		return gameserver.ServerUsage{}, err
	}
	return *res.Usage, nil
}

// PurgeBackups removes a destroyed server's backup folder.
func (g GameHost) PurgeBackups(ctx context.Context, id string) error {
	_, err := g.call(ctx, gsPurgeBackups, id, gameSpec{}, nil)
	return err
}

// DataFS reports the game data filesystem's size and use.
func (g GameHost) DataFS(ctx context.Context, base string) (gameserver.FSTotals, error) {
	res, err := g.call(ctx, gsDataFS, "", gameSpec{Base: base}, nil)
	if err != nil {
		return gameserver.FSTotals{}, err
	}
	if res.FS == nil {
		return gameserver.FSTotals{}, fmt.Errorf("the agent did not report the data filesystem")
	}
	return *res.FS, nil
}

// PlaceData puts a new server's folder on another storage source.
func (g GameHost) PlaceData(ctx context.Context, id, base string) error {
	_, err := g.call(ctx, gsPlaceData, id, gameSpec{Base: base}, nil)
	return err
}

// HostMemory reports the node's RAM and each game server's use.
func (g GameHost) HostMemory(ctx context.Context) (gameserver.HostMemory, error) {
	res, err := g.call(ctx, gsHostMemory, "", gameSpec{}, nil)
	if err != nil {
		return gameserver.HostMemory{}, err
	}
	if res.Memory == nil {
		return gameserver.HostMemory{}, fmt.Errorf("the agent did not report memory")
	}
	return *res.Memory, nil
}

// Install runs the install in the agent and polls its progress while it
// runs, so the UI sees each phase as it happens.
func (g GameHost) Install(ctx context.Context, srv gameserver.Server, tmpl gameserver.Template, progress gameserver.ProgressFunc) error {
	done := make(chan struct{})
	if progress != nil {
		every := g.ProgressEvery
		if every <= 0 {
			every = 2 * time.Second
		}
		go func() {
			tick := time.NewTicker(every)
			defer tick.Stop()
			last := ""
			for {
				select {
				case <-done:
					return
				case <-ctx.Done():
					return
				case <-tick.C:
					res, err := g.call(ctx, gsInstallProgress, srv.ID, gameSpec{}, nil)
					if err != nil || !res.Running {
						continue
					}
					if key := res.Phase + "\x00" + res.Text; key != last {
						last = key
						progress(res.Phase, res.Message, res.Text)
					}
				}
			}
		}()
	}
	_, err := g.call(ctx, gsInstall, srv.ID, gameSpec{Server: &srv, Template: &tmpl}, nil)
	close(done)
	return err
}

func (g GameHost) LogTail(ctx context.Context, id string, max int) string {
	res, _ := g.call(ctx, gsLogTail, id, gameSpec{Tail: max}, nil)
	return res.Text
}

func (g GameHost) Start(ctx context.Context, spec gameserver.RunSpec) (string, error) {
	res, err := g.call(ctx, gsStart, spec.ID, gameSpec{Run: &spec}, nil)
	return res.ID, err
}

func (g GameHost) Stop(ctx context.Context, id string) error {
	_, err := g.call(ctx, gsStop, id, gameSpec{}, nil)
	return err
}

func (g GameHost) StopGraceful(ctx context.Context, id, stopCmd string, timeout time.Duration) error {
	_, err := g.call(ctx, gsStopGraceful, id, gameSpec{StopCmd: stopCmd, TimeoutMS: timeout.Milliseconds()}, nil)
	return err
}

func (g GameHost) Kill(ctx context.Context, id string) error {
	_, err := g.call(ctx, gsKill, id, gameSpec{}, nil)
	return err
}

func (g GameHost) Running(ctx context.Context, id string) bool {
	res, err := g.call(ctx, gsRunning, id, gameSpec{}, nil)
	return err == nil && res.Running
}

func (g GameHost) Send(ctx context.Context, id, line string) error {
	_, err := g.call(ctx, gsSend, id, gameSpec{Line: line}, nil)
	return err
}

func (g GameHost) WorkshopSync(ctx context.Context, id string, call gameserver.SyncCall) (gameserver.SyncReply, error) {
	res, err := g.call(ctx, gsWorkshopSync, id, gameSpec{Sync: &call}, nil)
	if err != nil || res.Sync == nil {
		return gameserver.SyncReply{}, err
	}
	return *res.Sync, nil
}

func (g GameHost) Database(ctx context.Context, id string, call gameserver.DBCall) (gameserver.DBReply, error) {
	res, err := g.call(ctx, gsDatabase, id, gameSpec{DB: &call}, nil)
	if err != nil || res.DB == nil {
		return gameserver.DBReply{}, err
	}
	return *res.DB, nil
}

func (g GameHost) BackupScope(ctx context.Context, id string) (gameserver.BackupScope, error) {
	res, err := g.call(ctx, gsBackupScope, id, gameSpec{}, nil)
	if err != nil || res.Scope == nil {
		return gameserver.BackupScope{}, err
	}
	return *res.Scope, nil
}

func (g GameHost) SetBackupScope(ctx context.Context, id string, scope gameserver.BackupScope) (gameserver.BackupScope, error) {
	res, err := g.call(ctx, gsBackupScope, id, gameSpec{Scope: &scope}, nil)
	if err != nil || res.Scope == nil {
		return gameserver.BackupScope{}, err
	}
	return *res.Scope, nil
}

func (g GameHost) Logs(ctx context.Context, id string, tail int) (string, error) {
	res, err := g.call(ctx, gsLogs, id, gameSpec{Tail: tail}, nil)
	return res.Text, err
}

func (g GameHost) ListDir(ctx context.Context, id, rel string) (gameserver.DirListing, error) {
	res, err := g.call(ctx, gsListDir, id, gameSpec{Rel: rel}, nil)
	if err != nil {
		return gameserver.DirListing{}, err
	}
	if res.Listing == nil {
		return gameserver.DirListing{Path: rel, Items: []gameserver.DirEntry{}}, nil
	}
	return *res.Listing, nil
}

func (g GameHost) ReadFile(ctx context.Context, id, rel string, max int64) ([]byte, error) {
	res, err := g.call(ctx, gsReadFile, id, gameSpec{Rel: rel, Max: max}, nil)
	return res.Data, err
}

func (g GameHost) WriteFile(ctx context.Context, id, rel string, body []byte) error {
	_, err := g.call(ctx, gsWriteFile, id, gameSpec{Rel: rel}, body)
	return err
}

func (g GameHost) WriteFileFrom(ctx context.Context, id, rel string, r io.Reader, max int64) (int64, error) {
	if !gameserver.ValidHostID(id) {
		return 0, fmt.Errorf("game server id is invalid")
	}
	if parent := path.Dir(path.Clean("/" + rel)); parent != "/" {
		cur := ""
		for _, dir := range strings.Split(strings.TrimPrefix(parent, "/"), "/") {
			cur = path.Join(cur, dir)
			if err := g.Mkdir(ctx, id, cur); err != nil {
				return 0, err
			}
		}
	}
	cr := &countReader{r: r}
	_, err := g.Client.FilesPut(ctx, FilesPutCall{
		TargetKind: TargetGameServerFiles, TargetID: id, Path: rel, MaxBytes: max, Mode: 0o640,
	}, cr, "")
	return cr.n, err
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (g GameHost) Mkdir(ctx context.Context, id, rel string) error {
	_, err := g.call(ctx, gsMkdir, id, gameSpec{Rel: rel}, nil)
	return err
}

func (g GameHost) Remove(ctx context.Context, id, rel string) error {
	_, err := g.call(ctx, gsRemove, id, gameSpec{Rel: rel}, nil)
	return err
}

func (g GameHost) Rename(ctx context.Context, id, from, to string) error {
	_, err := g.call(ctx, gsRename, id, gameSpec{Rel: from, To: to}, nil)
	return err
}

func (g GameHost) Extract(ctx context.Context, id, destRel string, raw []byte, name string) error {
	_, err := g.call(ctx, gsExtract, id, gameSpec{Rel: destRel, Name: name}, raw)
	return err
}

func (g GameHost) Backup(ctx context.Context, id, backupID string) (gameserver.BackupFile, error) {
	res, err := g.call(ctx, gsBackup, id, gameSpec{BackupID: backupID}, nil)
	if err != nil || res.Backup == nil {
		return gameserver.BackupFile{}, err
	}
	return *res.Backup, nil
}

func (g GameHost) RestoreBackup(ctx context.Context, id, backupID string) error {
	_, err := g.call(ctx, gsRestoreBackup, id, gameSpec{BackupID: backupID}, nil)
	return err
}

func (g GameHost) DeleteBackup(ctx context.Context, id, backupID string) error {
	_, err := g.call(ctx, gsDeleteBackup, id, gameSpec{BackupID: backupID}, nil)
	return err
}

// RuntimeStatus reports whether the node can run game servers and how a
// runtime setup went.
func (g GameHost) RuntimeStatus(ctx context.Context) (gameserver.SetupStatus, error) {
	return g.setupCall(ctx, gsRuntimeStatus)
}

// RuntimeSetup starts installing Docker on the node if it is missing.
func (g GameHost) RuntimeSetup(ctx context.Context) (gameserver.SetupStatus, error) {
	return g.setupCall(ctx, gsRuntimeSetup)
}

func (g GameHost) setupCall(ctx context.Context, action string) (gameserver.SetupStatus, error) {
	res, err := g.call(ctx, action, "", gameSpec{}, nil)
	if err != nil {
		return gameserver.SetupStatus{}, err
	}
	if res.Setup == nil {
		return gameserver.SetupStatus{}, fmt.Errorf("the agent did not report its game runtime")
	}
	return *res.Setup, nil
}

// HealList is the servers the node keeps running on its own.
func (g GameHost) HealList(ctx context.Context) ([]string, error) {
	res, err := g.call(ctx, gsHealList, "", gameSpec{}, nil)
	if err != nil {
		return nil, err
	}
	return res.Healing, nil
}

// CPUStatus reports the node's CPUs and dedicated cores.
func (g GameHost) CPUStatus(ctx context.Context) (gameserver.CPUStatus, error) {
	return g.cpuCall(ctx, gsCPUStatus, 0)
}

// CPUDedicate sets aside at least n logical CPUs (whole cores) for
// dedicated servers; 0 gives them back.
func (g GameHost) CPUDedicate(ctx context.Context, n int) (gameserver.CPUStatus, error) {
	return g.cpuCall(ctx, gsCPUDedicate, n)
}

func (g GameHost) cpuCall(ctx context.Context, action string, n int) (gameserver.CPUStatus, error) {
	res, err := g.call(ctx, action, "", gameSpec{Count: n}, nil)
	if err != nil {
		return gameserver.CPUStatus{}, err
	}
	if res.CPU == nil {
		return gameserver.CPUStatus{}, fmt.Errorf("the agent did not report its CPUs")
	}
	return *res.CPU, nil
}
