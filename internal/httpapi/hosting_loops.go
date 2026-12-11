package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/hosting"
	"github.com/no-dal/ndl-ce/internal/rbac"
)

func hostingHookAAD(clusterID, id string) string { return "hosting-webhook:" + clusterID + ":" + id }

// RunHostingWebhooks delivers queued webhook events until ctx ends.
// Deliveries are stored first, so none is lost to a restart; failures are
// retried with backoff.
func (s *Server) RunHostingWebhooks(ctx context.Context) {
	h := s.hostingInit()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		s.deliverHostingWebhooks(ctx)
		select {
		case <-ctx.Done():
			return
		case <-h.hookOut:
		case <-tick.C:
		}
	}
}

func (s *Server) deliverHostingWebhooks(ctx context.Context) {
	cl, err := s.Store.GetCluster(ctx)
	if err != nil || cl == nil || !s.hostingEnabled(ctx, cl.ID) {
		return
	}
	due, err := s.Store.ListDueHostingDeliveries(ctx, s.now(), 50)
	if err != nil {
		return
	}
	for _, d := range due {
		s.deliverHostingWebhook(ctx, d)
	}
}

// deliverHostingWebhook sends one delivery and records the outcome.
func (s *Server) deliverHostingWebhook(ctx context.Context, d appdb.HostingDelivery) appdb.HostingDelivery {
	hook, _ := s.Store.GetHostingWebhook(ctx, d.ClusterID, d.WebhookID)
	d.Attempts++
	fail := func(status int, msg string) appdb.HostingDelivery {
		d.LastStatus, d.LastError = status, clip(msg, 500)
		if d.Attempts >= hosting.MaxAttempts {
			d.Status = "failed"
		} else {
			d.NextAttemptAt = s.now().Add(hosting.RetryDelay(d.Attempts))
		}
		_ = s.Store.UpdateHostingDelivery(ctx, d)
		return d
	}
	if hook == nil || !hook.Active {
		d.Status = "failed"
		d.LastError = "the webhook was removed or turned off"
		_ = s.Store.UpdateHostingDelivery(ctx, d)
		return d
	}
	secret, err := s.cfSealer().Open(hostingHookAAD(hook.ClusterID, hook.ID), hook.SecretSealed)
	if err != nil {
		return fail(0, "the signing secret cannot be read")
	}
	allowPrivate := s.hostingSettings(ctx, d.ClusterID).WebhookAllowPrivate
	u, err := hosting.ValidateWebhookURL(hook.URL, allowPrivate)
	if err != nil {
		return fail(0, err.Error())
	}
	now := s.now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(d.Payload))
	if err != nil {
		return fail(0, err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "NDL-CE-Hosting-Webhooks/1")
	req.Header.Set(hosting.HeaderEvent, d.Event)
	req.Header.Set(hosting.HeaderEventID, d.EventID)
	req.Header.Set(hosting.HeaderDelivery, d.ID)
	req.Header.Set(hosting.HeaderTimestamp, fmt.Sprint(now.Unix()))
	req.Header.Set(hosting.HeaderSignature, hosting.Sign(secret, now, d.Payload))
	client := s.HostingHTTP
	if client == nil {
		client = hosting.SafeClient(allowPrivate, 15*time.Second)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fail(0, err.Error())
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fail(resp.StatusCode, fmt.Sprintf("the endpoint answered %d", resp.StatusCode))
	}
	at := s.now()
	d.Status, d.LastStatus, d.LastError, d.DeliveredAt = "delivered", resp.StatusCode, "", &at
	_ = s.Store.UpdateHostingDelivery(ctx, d)
	return d
}

// RunHostingReconcile keeps managed servers in step with what really runs:
// a server whose game server was removed outside the integration has its
// reservation released once it is confirmed gone, statuses follow the game
// servers, and pools crossing the alert threshold notify admins. It only
// reads capacity; it never changes anyone's entitlements.
func (s *Server) RunHostingReconcile(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s.ReconcileHosting(ctx)
	}
}

// ReconcileHosting runs one reconcile pass.
func (s *Server) ReconcileHosting(ctx context.Context) {
	cl, err := s.Store.GetCluster(ctx)
	if err != nil || cl == nil || !s.hostingEnabled(ctx, cl.ID) {
		return
	}
	servers, err := s.Store.ListHostingServers(ctx, appdb.HostingServerFilter{ClusterID: cl.ID})
	if err != nil {
		return
	}
	busy := map[string]bool{}
	h := s.hostingInit()
	h.runMu.Lock()
	for _, sid := range h.inflight {
		busy[sid] = true
	}
	h.runMu.Unlock()
	if pending, err := s.Store.ListHostingTasks(ctx, appdb.HostingTaskFilter{ClusterID: cl.ID, Statuses: []string{appdb.HostingTaskQueued, appdb.HostingTaskRunning}, Limit: 1000}); err == nil {
		for _, t := range pending {
			busy[t.ServerID] = true
		}
	}
	host := s.gameHost()
	for i := range servers {
		srv := servers[i]
		if busy[srv.ID] || srv.GameServerID == "" {
			continue
		}
		switch srv.Status {
		case appdb.HostingServerProvisioning, appdb.HostingServerDestroying:
			continue
		}
		g, err := s.Store.GetGameServer(ctx, cl.ID, srv.GameServerID)
		if err != nil {
			continue
		}
		if g == nil {
			if host.Running(ctx, srv.GameServerID) {
				if srv.Status != appdb.HostingServerFailed {
					srv.Status, srv.LastError = appdb.HostingServerFailed, "the game server record is gone but its container still runs"
					s.saveHostingServer(ctx, &srv)
				}
				continue
			}
			h.mu.Lock()
			now := s.now()
			srv.Status, srv.ReleasedAt = appdb.HostingServerDestroyed, &now
			srv.LastError = "removed outside the integration"
			s.saveHostingServer(ctx, &srv)
			h.mu.Unlock()
			s.hostingNote(ctx, cl.ID, srv.IntegrationID, srv.ID, "system", "server.missing", "The game server was removed outside the integration; reservation released")
			s.hostingEmit(ctx, cl.ID, srv.IntegrationID, hosting.EventServerMissing, map[string]any{"server": s.hostingServerView(ctx, srv, false)})
			continue
		}
		if srv.Status == appdb.HostingServerSuspended {
			continue
		}
		want := srv.Status
		switch g.Status {
		case gameserver.StatusRunning:
			want = appdb.HostingServerRunning
		case gameserver.StatusStopped, gameserver.StatusReady:
			want = appdb.HostingServerStopped
		case gameserver.StatusFailed:
			want = appdb.HostingServerFailed
		}
		if want != srv.Status {
			prev := srv.Status
			srv.Status = want
			if want == appdb.HostingServerFailed {
				srv.LastError = firstNonEmptyStr(g.ErrorHuman, "the server failed")
			}
			s.saveHostingServer(ctx, &srv)
			if want == appdb.HostingServerFailed && prev != appdb.HostingServerFailed {
				s.hostingEmit(ctx, cl.ID, srv.IntegrationID, hosting.EventServerFailed, map[string]any{"server": s.hostingServerView(ctx, srv, false)})
			}
		}
	}
	s.hostingCapacityAlerts(ctx, cl.ID)
}

func (s *Server) hostingCapacityAlerts(ctx context.Context, clusterID string) {
	st := s.hostingSettings(ctx, clusterID)
	if st.AlertCommittedPercent <= 0 {
		return
	}
	snap, err := s.hostingSnapshot(ctx, clusterID)
	if err != nil {
		return
	}
	h := s.hostingInit()
	for _, p := range snap.Pools {
		u := snap.PoolUsage(p)
		pct := func(used, total int64) int64 {
			if total <= 0 {
				return 0
			}
			return used * 100 / total
		}
		worst := max(pct(int64(u.Committed.VCPU), int64(u.Allocatable.VCPU)), pct(u.Committed.MemoryMB, u.Allocatable.MemoryMB), pct(u.Committed.StorageGB, u.Allocatable.StorageGB))
		if worst < int64(st.AlertCommittedPercent) {
			continue
		}
		h.runMu.Lock()
		last := h.alerts[p.ID]
		fresh := s.now().Sub(last) > 6*time.Hour
		if fresh {
			h.alerts[p.ID] = s.now()
		}
		h.runMu.Unlock()
		if !fresh {
			continue
		}
		msg := fmt.Sprintf("Pool %s is %d%% committed (remaining %s).", p.Name, worst, fmtRes(u.Remaining))
		s.notifyWithPermission(ctx, clusterID, rbac.HostingManage, "", "hosting.capacity", "Hosting pool nearly full", msg, "/hosting?tab=pools")
		s.hostingNote(ctx, clusterID, "", "", "system", "pool.capacity_low", msg)
		integs, _ := s.Store.ListHostingIntegrations(ctx, clusterID)
		for _, in := range integs {
			for _, id := range in.Spec.PoolIDs {
				if id == p.ID {
					s.hostingEmit(ctx, clusterID, in.ID, hosting.EventCapacityLow, map[string]any{"pool_id": p.ID, "committed_percent": worst, "remaining": u.Remaining})
				}
			}
		}
	}
}

func logHosting(format string, args ...any) { log.Printf("hosting: "+format, args...) }
