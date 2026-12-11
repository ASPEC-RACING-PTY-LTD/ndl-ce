package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/no-dal/ndl-ce/internal/agentrpc"
	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/storage"
)

// Game servers on secondary nodes. The control node stays the only place
// they are managed from; each server's operations go to the agent of the
// node it lives on. A secondary keeps its servers running on its own while
// the control node is offline (gameserver/selfheal.go).

// gameNodeState routes game servers to nodes.
type gameNodeState struct {
	mu sync.Mutex
	// nodeOf is each server's node, learnt from its row or set when the
	// server is created on a node (before its row exists).
	nodeOf map[string]string
	// ready caches each secondary's runtime check briefly, so a list or a
	// capacity read does not ask every agent every time.
	ready map[string]gameReady
}

type gameReady struct {
	status gameserver.SetupStatus
	err    error
	at     time.Time
}

const gameReadyTTL = 30 * time.Second

func (s *Server) gameNodes() *gameNodeState {
	s.gameNodeOnce.Do(func() {
		s.gameNodeSt = &gameNodeState{nodeOf: map[string]string{}, ready: map[string]gameReady{}}
	})
	return s.gameNodeSt
}

// assignGameNode records which node a new server goes on, so operations
// made before its row is saved reach that node.
func (s *Server) assignGameNode(id, nodeID string) {
	st := s.gameNodes()
	st.mu.Lock()
	st.nodeOf[id] = nodeID
	st.mu.Unlock()
}

// controlGameHost is the control node's game host: the root agent in
// production, or a LocalHost over Game (tests and development).
func (s *Server) controlGameHost() gameserver.Host {
	if s.GameHost != nil {
		return s.GameHost
	}
	rt := s.gameRuntime()
	s.gameMu.Lock()
	defer s.gameMu.Unlock()
	if s.gameLocal == nil || s.gameLocal.RT != rt {
		s.gameLocal = &gameserver.LocalHost{RT: rt}
	}
	return s.gameLocal
}

// controlNodeID is the control node's ID, or "" before one exists.
func (s *Server) controlNodeID(ctx context.Context, clusterID string) string {
	if n, _ := s.Store.GetNode(ctx, clusterID); n != nil {
		return n.ID
	}
	return ""
}

// isSecondaryNode reports whether a node is a node other than the control
// node.
func (s *Server) isSecondaryNode(ctx context.Context, clusterID, nodeID string) bool {
	nodeID = strings.TrimSpace(nodeID)
	return nodeID != "" && nodeID != s.controlNodeID(ctx, clusterID)
}

// gameHostOn is the game host of one node.
func (s *Server) gameHostOn(ctx context.Context, clusterID, nodeID string) (gameserver.Host, error) {
	if !s.isSecondaryNode(ctx, clusterID, nodeID) {
		return s.controlGameHost(), nil
	}
	if s.NodeGameHosts != nil {
		if h, ok := s.NodeGameHosts[nodeID]; ok {
			return h, nil
		}
		return nil, errors.New("this node's agent is not connected")
	}
	remote, err := s.Store.GetRemoteNode(ctx, clusterID, nodeID)
	if err != nil || remote == nil || strings.TrimSpace(remote.ListenAddr) == "" {
		return nil, errors.New("this node has no agent address")
	}
	return agentrpc.GameHost{Client: s.workerAgent(nodeID, remote.ListenAddr)}, nil
}

// gameRuntimeStatus is whether a node can run game servers now, asked of
// its agent at most every gameReadyTTL.
func (s *Server) gameRuntimeStatus(ctx context.Context, clusterID, nodeID string, fresh bool) (gameserver.SetupStatus, error) {
	if !s.isSecondaryNode(ctx, clusterID, nodeID) {
		if err := s.gameRuntimeReady(ctx); err != nil {
			return gameserver.SetupStatus{Reason: gameserver.HumanError(err.Error())}, nil
		}
		return gameserver.SetupStatus{Ready: true}, nil
	}
	st := s.gameNodes()
	st.mu.Lock()
	cached, ok := st.ready[nodeID]
	st.mu.Unlock()
	if ok && !fresh && time.Since(cached.at) < gameReadyTTL {
		return cached.status, cached.err
	}
	h, err := s.gameHostOn(ctx, clusterID, nodeID)
	var out gameserver.SetupStatus
	if err == nil {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		if rs, ok := h.(interface {
			RuntimeStatus(context.Context) (gameserver.SetupStatus, error)
		}); ok {
			out, err = rs.RuntimeStatus(cctx)
		} else if r, ok := h.(interface{ Ready(context.Context) error }); ok {
			if rerr := r.Ready(cctx); rerr != nil {
				out.Reason = gameserver.HumanError(rerr.Error())
			} else {
				out.Ready = true
			}
		}
		cancel()
	}
	if err != nil && strings.Contains(err.Error(), "unknown") {
		err = errors.New("this node's No-dal agent is too old to run game servers. Update No-dal on it")
	}
	st.mu.Lock()
	st.ready[nodeID] = gameReady{status: out, err: err, at: time.Now()}
	st.mu.Unlock()
	return out, err
}

// gameServerNodeReady is nil when the node a server lives on can run it
// now, or says why not.
func (s *Server) gameServerNodeReady(ctx context.Context, row *appdb.GameServer) error {
	if !s.isSecondaryNode(ctx, row.ClusterID, row.NodeID) {
		return s.gameRuntimeReady(ctx)
	}
	st, err := s.gameRuntimeStatus(ctx, row.ClusterID, row.NodeID, false)
	if err != nil {
		return errNodeOffline(err)
	}
	if !st.Ready {
		return fmt.Errorf("the game runtime on this server's node is not ready: %s", firstNonEmptyStr(st.Reason, "Docker is not running"))
	}
	return nil
}

// gameNodeOf is the node a server lives on; "" is the control node.
func (s *Server) gameNodeOf(ctx context.Context, id string) string {
	st := s.gameNodes()
	st.mu.Lock()
	n, ok := st.nodeOf[id]
	st.mu.Unlock()
	if ok {
		return n
	}
	cl, err := s.Store.GetCluster(ctx)
	if err != nil || cl == nil {
		return ""
	}
	row, _ := s.Store.GetGameServer(ctx, cl.ID, id)
	if row == nil {
		return ""
	}
	node := row.NodeID
	if !s.isSecondaryNode(ctx, cl.ID, node) {
		node = ""
	}
	st.mu.Lock()
	st.nodeOf[id] = node
	st.mu.Unlock()
	return node
}

// gameRouter is the game host the rest of the control plane uses. It sends
// each server's operations to its node; node-independent questions
// (Ready, DataFS, HostMemory) go to the control node.
type gameRouter struct{ s *Server }

var (
	_ gameserver.Host      = gameRouter{}
	_ gameserver.HostedOps = gameRouter{}
)

// errNodeOffline says a secondary node's agent cannot be reached.
func errNodeOffline(err error) error {
	return fmt.Errorf("the node this game server runs on cannot be reached: %w", err)
}

func (g gameRouter) host(ctx context.Context, id string) (gameserver.Host, error) {
	node := g.s.gameNodeOf(ctx, id)
	if node == "" {
		return g.s.controlGameHost(), nil
	}
	cl, err := g.s.Store.GetCluster(ctx)
	if err != nil || cl == nil {
		return nil, errors.New("the cluster is not set up")
	}
	h, err := g.s.gameHostOn(ctx, cl.ID, node)
	if err != nil {
		return nil, errNodeOffline(err)
	}
	return h, nil
}

func (g gameRouter) hosted(ctx context.Context, id string) (gameserver.HostedOps, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return nil, err
	}
	ops, ok := h.(gameserver.HostedOps)
	if !ok {
		return nil, errors.New("this node's game host cannot enforce disk limits")
	}
	return ops, nil
}

func (g gameRouter) Ready(ctx context.Context) error {
	if r, ok := g.s.controlGameHost().(interface{ Ready(context.Context) error }); ok {
		return r.Ready(ctx)
	}
	return nil
}

func (g gameRouter) EnsureData(ctx context.Context, id string) (string, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return "", err
	}
	return h.EnsureData(ctx, id)
}

func (g gameRouter) RemoveData(ctx context.Context, id string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.RemoveData(ctx, id)
}

func (g gameRouter) Install(ctx context.Context, srv gameserver.Server, tmpl gameserver.Template, progress gameserver.ProgressFunc) error {
	h, err := g.host(ctx, srv.ID)
	if err != nil {
		return err
	}
	return h.Install(ctx, srv, tmpl, progress)
}

func (g gameRouter) LogTail(ctx context.Context, id string, max int) string {
	h, err := g.host(ctx, id)
	if err != nil {
		return err.Error()
	}
	return h.LogTail(ctx, id, max)
}

func (g gameRouter) Start(ctx context.Context, spec gameserver.RunSpec) (string, error) {
	h, err := g.host(ctx, spec.ID)
	if err != nil {
		return "", err
	}
	return h.Start(ctx, spec)
}

func (g gameRouter) Stop(ctx context.Context, id string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.Stop(ctx, id)
}

func (g gameRouter) StopGraceful(ctx context.Context, id, stopCmd string, timeout time.Duration) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.StopGraceful(ctx, id, stopCmd, timeout)
}

func (g gameRouter) Kill(ctx context.Context, id string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.Kill(ctx, id)
}

func (g gameRouter) Running(ctx context.Context, id string) bool {
	h, err := g.host(ctx, id)
	if err != nil {
		return false
	}
	return h.Running(ctx, id)
}

func (g gameRouter) Send(ctx context.Context, id, line string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.Send(ctx, id, line)
}

func (g gameRouter) Logs(ctx context.Context, id string, tail int) (string, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return "", err
	}
	return h.Logs(ctx, id, tail)
}

func (g gameRouter) ListDir(ctx context.Context, id, rel string) (gameserver.DirListing, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return gameserver.DirListing{}, err
	}
	return h.ListDir(ctx, id, rel)
}

func (g gameRouter) ReadFile(ctx context.Context, id, rel string, max int64) ([]byte, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return nil, err
	}
	return h.ReadFile(ctx, id, rel, max)
}

func (g gameRouter) WriteFile(ctx context.Context, id, rel string, body []byte) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.WriteFile(ctx, id, rel, body)
}

func (g gameRouter) WriteFileFrom(ctx context.Context, id, rel string, r io.Reader, max int64) (int64, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return 0, err
	}
	return h.WriteFileFrom(ctx, id, rel, r, max)
}

func (g gameRouter) Mkdir(ctx context.Context, id, rel string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.Mkdir(ctx, id, rel)
}

func (g gameRouter) Remove(ctx context.Context, id, rel string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.Remove(ctx, id, rel)
}

func (g gameRouter) Rename(ctx context.Context, id, from, to string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.Rename(ctx, id, from, to)
}

func (g gameRouter) Extract(ctx context.Context, id, destRel string, raw []byte, name string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.Extract(ctx, id, destRel, raw, name)
}

func (g gameRouter) Backup(ctx context.Context, id, backupID string) (gameserver.BackupFile, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return gameserver.BackupFile{}, err
	}
	return h.Backup(ctx, id, backupID)
}

func (g gameRouter) RestoreBackup(ctx context.Context, id, backupID string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.RestoreBackup(ctx, id, backupID)
}

func (g gameRouter) DeleteBackup(ctx context.Context, id, backupID string) error {
	h, err := g.host(ctx, id)
	if err != nil {
		return err
	}
	return h.DeleteBackup(ctx, id, backupID)
}

func (g gameRouter) BackupScope(ctx context.Context, id string) (gameserver.BackupScope, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return gameserver.BackupScope{}, err
	}
	return h.BackupScope(ctx, id)
}

func (g gameRouter) SetBackupScope(ctx context.Context, id string, scope gameserver.BackupScope) (gameserver.BackupScope, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return gameserver.BackupScope{}, err
	}
	return h.SetBackupScope(ctx, id, scope)
}

func (g gameRouter) WorkshopSync(ctx context.Context, id string, call gameserver.SyncCall) (gameserver.SyncReply, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return gameserver.SyncReply{}, err
	}
	return h.WorkshopSync(ctx, id, call)
}

func (g gameRouter) Database(ctx context.Context, id string, call gameserver.DBCall) (gameserver.DBReply, error) {
	h, err := g.host(ctx, id)
	if err != nil {
		return gameserver.DBReply{}, err
	}
	return h.Database(ctx, id, call)
}

// HostedOps, per server.

func (g gameRouter) SetDiskLimit(ctx context.Context, id string, bytes int64, live bool) error {
	ops, err := g.hosted(ctx, id)
	if err != nil {
		return err
	}
	return ops.SetDiskLimit(ctx, id, bytes, live)
}

func (g gameRouter) DiskUsage(ctx context.Context, id string) (storage.SizedDirUsage, error) {
	ops, err := g.hosted(ctx, id)
	if err != nil {
		return storage.SizedDirUsage{}, err
	}
	return ops.DiskUsage(ctx, id)
}

func (g gameRouter) UpdateLimits(ctx context.Context, id string, cpus float64, memoryBytes int64, noSwap bool, cpuset string) error {
	ops, err := g.hosted(ctx, id)
	if err != nil {
		return err
	}
	return ops.UpdateLimits(ctx, id, cpus, memoryBytes, noSwap, cpuset)
}

func (g gameRouter) Usage(ctx context.Context, id string) (gameserver.ServerUsage, error) {
	ops, err := g.hosted(ctx, id)
	if err != nil {
		return gameserver.ServerUsage{}, err
	}
	return ops.Usage(ctx, id)
}

func (g gameRouter) PlaceData(ctx context.Context, id, base string) error {
	ops, err := g.hosted(ctx, id)
	if err != nil {
		return err
	}
	return ops.PlaceData(ctx, id, base)
}

func (g gameRouter) PurgeBackups(ctx context.Context, id string) error {
	ops, err := g.hosted(ctx, id)
	if err != nil {
		return err
	}
	return ops.PurgeBackups(ctx, id)
}

// DataFS and HostMemory describe the control node; ask gameHostOn for
// another node's.
func (g gameRouter) DataFS(ctx context.Context, base string) (gameserver.FSTotals, error) {
	ops, ok := g.s.controlGameHost().(gameserver.HostedOps)
	if !ok {
		return gameserver.FSTotals{}, errors.New("this game host cannot measure its disk")
	}
	return ops.DataFS(ctx, base)
}

func (g gameRouter) HostMemory(ctx context.Context) (gameserver.HostMemory, error) {
	ops, ok := g.s.controlGameHost().(gameserver.HostedOps)
	if !ok {
		return gameserver.HostMemory{}, errors.New("this game host cannot measure its memory")
	}
	return ops.HostMemory(ctx)
}

// gameNodeAddress is where players reach servers on a secondary node: its
// set public address, else the host of its agent address when that is a
// plain address. "" for the control node, or when nothing is known.
func (s *Server) gameNodeAddress(ctx context.Context, clusterID, nodeID string) string {
	if !s.isSecondaryNode(ctx, clusterID, nodeID) {
		return ""
	}
	if a := strings.TrimSpace(s.gameNodeSettings(ctx, clusterID)[nodeID].PublicAddress); a != "" {
		return a
	}
	remote, _ := s.Store.GetRemoteNode(ctx, clusterID, nodeID)
	if remote == nil || strings.Contains(remote.ListenAddr, "cloudflare:") {
		return ""
	}
	host, _, err := net.SplitHostPort(remote.ListenAddr)
	if err != nil {
		return ""
	}
	return host
}

// gameNodeSettings is the stored per-node settings.
func (s *Server) gameNodeSettings(ctx context.Context, clusterID string) map[string]appdb.GameNode {
	m, _ := s.Store.GetGameNodes(ctx, clusterID)
	if m == nil {
		m = map[string]appdb.GameNode{}
	}
	return m
}
