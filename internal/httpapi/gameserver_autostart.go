package httpapi

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
)

// gameAutostartWait is how long the autostart pass waits for the game
// runtime (Docker) to answer after the control plane starts. At boot the
// control plane can be up before Docker is.
const gameAutostartWait = 10 * time.Minute

// gameAutostartPoll is how often it asks while it waits.
const gameAutostartPoll = 10 * time.Second

// RunGameAutostart brings game servers back after a host reboot or a
// control plane restart. A server that should be running (it was running
// when the host went down) and is not, starts again if autostart is on.
// With autostart off it is marked stopped, so the list does not claim it
// is running. A server stopped on purpose is never started here.
func (s *Server) RunGameAutostart(ctx context.Context) {
	if s.Store == nil {
		return
	}
	deadline := time.Now().Add(gameAutostartWait)
	for {
		err := s.gameRuntimeReady(ctx)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			log.Printf("game servers: autostart skipped, the game runtime is not ready: %v", err)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(gameAutostartPoll):
		}
	}
	started, stopped := s.AutostartGameServers(ctx)
	if started > 0 || stopped > 0 {
		log.Printf("game servers: autostart started %d, marked %d stopped (autostart off)", started, stopped)
	}
}

// AutostartGameServers does one autostart pass and reports how many servers
// it started and how many it marked stopped.
func (s *Server) AutostartGameServers(ctx context.Context) (started, stopped int) {
	cl, err := s.Store.GetCluster(ctx)
	if err != nil || cl == nil {
		return 0, 0
	}
	rows, err := s.Store.ListGameServers(ctx, cl.ID)
	if err != nil {
		return 0, 0
	}
	rt := s.gameHost()
	for i := range rows {
		if ctx.Err() != nil {
			return started, stopped
		}
		row := rows[i]
		if row.DesiredPower != "running" || gameInstalling(&row) {
			continue
		}
		// A secondary node that cannot be reached keeps its servers running
		// on its own (self-heal); nothing here may mark them stopped or
		// failed meanwhile.
		if s.isSecondaryNode(ctx, row.ClusterID, row.NodeID) && s.gameServerNodeReady(ctx, &row) != nil {
			continue
		}
		if rt.Running(ctx, row.ID) {
			continue
		}
		event := appdb.GameEvent{ID: uuid.NewString(), ServerID: row.ID, ClusterID: row.ClusterID, CreatedAt: s.now()}
		if !row.Autostart {
			row.Status = gameserver.StatusStopped
			row.DesiredPower = "stopped"
			row.ContainerID = ""
			if s.Store.UpdateGameServer(ctx, row) == nil {
				event.Kind, event.Summary = "power.stopped", "Not running after a restart; autostart is off"
				_ = s.Store.InsertGameEvent(ctx, event)
				stopped++
			}
			continue
		}
		preparing, err := s.startOrPrepare(ctx, rt, &row)
		if err != nil {
			row.Status = gameserver.StatusFailed
			row.ErrorRaw = err.Error()
			row.ErrorHuman = gameserver.HumanError(err.Error())
			_ = s.Store.UpdateGameServer(ctx, row)
			event.Kind, event.Summary = "power.autostart", "Autostart failed: "+row.ErrorHuman
			_ = s.Store.InsertGameEvent(ctx, event)
			log.Printf("game servers: autostart %s (%s): %v", row.Name, row.ID, err)
			continue
		}
		event.Kind, event.Summary = "power.autostart", "Started again by autostart"
		if preparing {
			event.Summary = "Autostart is downloading the build first"
		} else {
			row.ErrorHuman, row.ErrorRaw = "", ""
			_ = s.Store.UpdateGameServer(ctx, row)
		}
		_ = s.Store.InsertGameEvent(ctx, event)
		started++
	}
	return started, stopped
}
