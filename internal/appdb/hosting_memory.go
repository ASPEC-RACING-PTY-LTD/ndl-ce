package appdb

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"
)

type hostingMem struct {
	settings     map[string]HostingSettings
	integrations map[string]HostingIntegration
	creds        map[string]HostingCredential
	pools        map[string]HostingPool
	servers      map[string]HostingServer
	tasks        map[string]HostingTask
	webhooks     map[string]HostingWebhook
	deliveries   map[string]HostingDelivery
	events       []HostingEvent
	eventSeq     int64
}

func (m *Memory) hm() *hostingMem {
	if m.hosting == nil {
		m.hosting = &hostingMem{
			settings: map[string]HostingSettings{}, integrations: map[string]HostingIntegration{},
			creds: map[string]HostingCredential{}, pools: map[string]HostingPool{},
			servers: map[string]HostingServer{}, tasks: map[string]HostingTask{},
			webhooks: map[string]HostingWebhook{}, deliveries: map[string]HostingDelivery{},
		}
	}
	return m.hosting
}

func nowOr(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t
}

func (m *Memory) GetHostingSettings(_ context.Context, clusterID string) (HostingSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.hm().settings[clusterID]
	if !ok {
		return HostingSettings{ClusterID: clusterID}, nil
	}
	return s, nil
}

func (m *Memory) PutHostingSettings(_ context.Context, s HostingSettings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.UpdatedAt = time.Now().UTC()
	m.hm().settings[s.ClusterID] = s
	return nil
}

func cloneIntegration(in HostingIntegration) HostingIntegration {
	in.Spec.PoolIDs = slices.Clone(in.Spec.PoolIDs)
	in.Spec.WorkloadTypes = slices.Clone(in.Spec.WorkloadTypes)
	in.Spec.TemplateIDs = slices.Clone(in.Spec.TemplateIDs)
	in.Spec.Permissions = slices.Clone(in.Spec.Permissions)
	in.Spec.AllowedIPs = slices.Clone(in.Spec.AllowedIPs)
	in.Spec.ConsoleCommands = slices.Clone(in.Spec.ConsoleCommands)
	return in
}

func (m *Memory) CreateHostingIntegration(_ context.Context, in HostingIntegration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	if _, ok := h.integrations[in.ID]; ok {
		return ErrHostingDuplicate
	}
	for _, e := range h.integrations {
		if e.ClusterID == in.ClusterID && e.Name == in.Name {
			return ErrHostingDuplicate
		}
	}
	in.CreatedAt = nowOr(in.CreatedAt)
	in.UpdatedAt = in.CreatedAt
	h.integrations[in.ID] = cloneIntegration(in)
	return nil
}

func (m *Memory) GetHostingIntegration(_ context.Context, clusterID, id string) (*HostingIntegration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	in, ok := m.hm().integrations[id]
	if !ok || in.ClusterID != clusterID {
		return nil, nil
	}
	out := cloneIntegration(in)
	return &out, nil
}

func (m *Memory) ListHostingIntegrations(_ context.Context, clusterID string) ([]HostingIntegration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingIntegration
	for _, in := range m.hm().integrations {
		if in.ClusterID == clusterID {
			out = append(out, cloneIntegration(in))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Memory) UpdateHostingIntegration(_ context.Context, in HostingIntegration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	old, ok := h.integrations[in.ID]
	if !ok || old.ClusterID != in.ClusterID {
		return fmt.Errorf("integration not found")
	}
	for _, e := range h.integrations {
		if e.ID != in.ID && e.ClusterID == in.ClusterID && e.Name == in.Name {
			return ErrHostingDuplicate
		}
	}
	in.CreatedAt = old.CreatedAt
	in.UpdatedAt = time.Now().UTC()
	h.integrations[in.ID] = cloneIntegration(in)
	return nil
}

func (m *Memory) DeleteHostingIntegration(_ context.Context, clusterID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	in, ok := h.integrations[id]
	if !ok || in.ClusterID != clusterID {
		return nil
	}
	for _, s := range h.servers {
		if s.IntegrationID == id {
			return fmt.Errorf("the integration still has managed servers on record")
		}
	}
	delete(h.integrations, id)
	for k, c := range h.creds {
		if c.IntegrationID == id {
			delete(h.creds, k)
		}
	}
	for k, w := range h.webhooks {
		if w.IntegrationID == id {
			delete(h.webhooks, k)
		}
	}
	return nil
}

func (m *Memory) CreateHostingCredential(_ context.Context, c HostingCredential) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	for _, e := range h.creds {
		if e.Prefix == c.Prefix || e.ID == c.ID {
			return ErrHostingDuplicate
		}
	}
	c.CreatedAt = nowOr(c.CreatedAt)
	c.Scopes = slices.Clone(c.Scopes)
	h.creds[c.ID] = c
	return nil
}

func (m *Memory) GetHostingCredentialByPrefix(_ context.Context, prefix string) (*HostingCredential, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.hm().creds {
		if c.Prefix == prefix {
			c.Scopes = slices.Clone(c.Scopes)
			return &c, nil
		}
	}
	return nil, nil
}

func (m *Memory) ListHostingCredentials(_ context.Context, clusterID, integrationID string) ([]HostingCredential, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingCredential
	for _, c := range m.hm().creds {
		if c.ClusterID == clusterID && (integrationID == "" || c.IntegrationID == integrationID) {
			c.Scopes = slices.Clone(c.Scopes)
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) UpdateHostingCredential(_ context.Context, c HostingCredential) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	old, ok := h.creds[c.ID]
	if !ok || old.ClusterID != c.ClusterID {
		return fmt.Errorf("credential not found")
	}
	old.Name, old.Scopes, old.ExpiresAt, old.RevokedAt = c.Name, slices.Clone(c.Scopes), c.ExpiresAt, c.RevokedAt
	h.creds[c.ID] = old
	return nil
}

func (m *Memory) TouchHostingCredential(_ context.Context, id string, at time.Time, ip string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	if c, ok := h.creds[id]; ok {
		c.LastUsedAt = &at
		c.LastUsedIP = ip
		h.creds[id] = c
	}
	return nil
}

func clonePool(p HostingPool) HostingPool {
	p.Spec.Nodes = slices.Clone(p.Spec.Nodes)
	p.Spec.TemplateIDs = slices.Clone(p.Spec.TemplateIDs)
	p.Spec.PreferredNodes = slices.Clone(p.Spec.PreferredNodes)
	return p
}

func (m *Memory) CreateHostingPool(_ context.Context, p HostingPool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	for _, e := range h.pools {
		if e.ID == p.ID || (e.ClusterID == p.ClusterID && e.Name == p.Name) {
			return ErrHostingDuplicate
		}
	}
	p.CreatedAt = nowOr(p.CreatedAt)
	p.UpdatedAt = p.CreatedAt
	h.pools[p.ID] = clonePool(p)
	return nil
}

func (m *Memory) GetHostingPool(_ context.Context, clusterID, id string) (*HostingPool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.hm().pools[id]
	if !ok || p.ClusterID != clusterID {
		return nil, nil
	}
	out := clonePool(p)
	return &out, nil
}

func (m *Memory) ListHostingPools(_ context.Context, clusterID string) ([]HostingPool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingPool
	for _, p := range m.hm().pools {
		if p.ClusterID == clusterID {
			out = append(out, clonePool(p))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Memory) UpdateHostingPool(_ context.Context, p HostingPool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	old, ok := h.pools[p.ID]
	if !ok || old.ClusterID != p.ClusterID {
		return fmt.Errorf("pool not found")
	}
	for _, e := range h.pools {
		if e.ID != p.ID && e.ClusterID == p.ClusterID && e.Name == p.Name {
			return ErrHostingDuplicate
		}
	}
	p.CreatedAt = old.CreatedAt
	p.UpdatedAt = time.Now().UTC()
	h.pools[p.ID] = clonePool(p)
	return nil
}

func (m *Memory) DeleteHostingPool(_ context.Context, clusterID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	p, ok := h.pools[id]
	if !ok || p.ClusterID != clusterID {
		return nil
	}
	for _, s := range h.servers {
		if s.PoolID == id {
			return fmt.Errorf("the pool still has managed servers on record")
		}
	}
	delete(h.pools, id)
	return nil
}

func cloneServer(s HostingServer) HostingServer {
	if s.Spec.Configuration != nil {
		cfg := make(map[string]string, len(s.Spec.Configuration))
		for k, v := range s.Spec.Configuration {
			cfg[k] = v
		}
		s.Spec.Configuration = cfg
	}
	return s
}

func (m *Memory) CreateHostingServer(_ context.Context, s HostingServer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	for _, e := range h.servers {
		if e.ID == s.ID {
			return ErrHostingDuplicate
		}
		if e.ReleasedAt == nil && e.IntegrationID == s.IntegrationID && e.ExternalServiceID == s.ExternalServiceID {
			return ErrHostingDuplicate
		}
	}
	s.CreatedAt = nowOr(s.CreatedAt)
	s.UpdatedAt = s.CreatedAt
	h.servers[s.ID] = cloneServer(s)
	return nil
}

func (m *Memory) GetHostingServer(_ context.Context, clusterID, id string) (*HostingServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.hm().servers[id]
	if !ok || s.ClusterID != clusterID {
		return nil, nil
	}
	out := cloneServer(s)
	return &out, nil
}

func (m *Memory) GetHostingServerByExternal(_ context.Context, integrationID, externalID string) (*HostingServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.hm().servers {
		if s.ReleasedAt == nil && s.IntegrationID == integrationID && s.ExternalServiceID == externalID {
			out := cloneServer(s)
			return &out, nil
		}
	}
	return nil, nil
}

func (m *Memory) ListHostingServers(_ context.Context, f HostingServerFilter) ([]HostingServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingServer
	for _, s := range m.hm().servers {
		if s.ClusterID != f.ClusterID || (f.IntegrationID != "" && s.IntegrationID != f.IntegrationID) ||
			(f.PoolID != "" && s.PoolID != f.PoolID) || (!f.IncludeReleased && s.ReleasedAt != nil) {
			continue
		}
		out = append(out, cloneServer(s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) UpdateHostingServer(_ context.Context, s HostingServer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	old, ok := h.servers[s.ID]
	if !ok || old.ClusterID != s.ClusterID {
		return fmt.Errorf("managed server not found")
	}
	s.CreatedAt = old.CreatedAt
	s.UpdatedAt = time.Now().UTC()
	h.servers[s.ID] = cloneServer(s)
	return nil
}

func (m *Memory) CreateHostingTask(_ context.Context, t HostingTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	for _, e := range h.tasks {
		if e.ID == t.ID || (t.IdempotencyKey != "" && e.IntegrationID == t.IntegrationID && e.IdempotencyKey == t.IdempotencyKey) {
			return ErrHostingDuplicate
		}
	}
	t.CreatedAt = nowOr(t.CreatedAt)
	t.UpdatedAt = t.CreatedAt
	h.tasks[t.ID] = t
	return nil
}

func (m *Memory) GetHostingTask(_ context.Context, clusterID, id string) (*HostingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.hm().tasks[id]
	if !ok || t.ClusterID != clusterID {
		return nil, nil
	}
	return &t, nil
}

func (m *Memory) GetHostingTaskByKey(_ context.Context, integrationID, key string) (*HostingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.hm().tasks {
		if key != "" && t.IntegrationID == integrationID && t.IdempotencyKey == key {
			return &t, nil
		}
	}
	return nil, nil
}

func (m *Memory) ListHostingTasks(_ context.Context, f HostingTaskFilter) ([]HostingTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingTask
	for _, t := range m.hm().tasks {
		if (f.ClusterID != "" && t.ClusterID != f.ClusterID) || (f.IntegrationID != "" && t.IntegrationID != f.IntegrationID) ||
			(f.ServerID != "" && t.ServerID != f.ServerID) || (len(f.Statuses) > 0 && !slices.Contains(f.Statuses, t.Status)) {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (m *Memory) UpdateHostingTask(_ context.Context, t HostingTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	old, ok := h.tasks[t.ID]
	if !ok {
		return fmt.Errorf("task not found")
	}
	t.CreatedAt = old.CreatedAt
	t.UpdatedAt = time.Now().UTC()
	h.tasks[t.ID] = t
	return nil
}

func (m *Memory) CreateHostingWebhook(_ context.Context, w HostingWebhook) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	if _, ok := h.webhooks[w.ID]; ok {
		return ErrHostingDuplicate
	}
	w.CreatedAt = nowOr(w.CreatedAt)
	w.UpdatedAt = w.CreatedAt
	w.Events = slices.Clone(w.Events)
	h.webhooks[w.ID] = w
	return nil
}

func (m *Memory) GetHostingWebhook(_ context.Context, clusterID, id string) (*HostingWebhook, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.hm().webhooks[id]
	if !ok || w.ClusterID != clusterID {
		return nil, nil
	}
	w.Events = slices.Clone(w.Events)
	return &w, nil
}

func (m *Memory) ListHostingWebhooks(_ context.Context, clusterID, integrationID string) ([]HostingWebhook, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingWebhook
	for _, w := range m.hm().webhooks {
		if w.ClusterID == clusterID && (integrationID == "" || w.IntegrationID == integrationID) {
			w.Events = slices.Clone(w.Events)
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) UpdateHostingWebhook(_ context.Context, w HostingWebhook) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	old, ok := h.webhooks[w.ID]
	if !ok || old.ClusterID != w.ClusterID {
		return fmt.Errorf("webhook not found")
	}
	w.CreatedAt = old.CreatedAt
	w.UpdatedAt = time.Now().UTC()
	w.Events = slices.Clone(w.Events)
	h.webhooks[w.ID] = w
	return nil
}

func (m *Memory) DeleteHostingWebhook(_ context.Context, clusterID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	if w, ok := h.webhooks[id]; ok && w.ClusterID == clusterID {
		delete(h.webhooks, id)
		for k, d := range h.deliveries {
			if d.WebhookID == id {
				delete(h.deliveries, k)
			}
		}
	}
	return nil
}

func (m *Memory) CreateHostingDelivery(_ context.Context, d HostingDelivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	for _, e := range h.deliveries {
		if e.ID == d.ID || (e.WebhookID == d.WebhookID && e.EventID == d.EventID) {
			return ErrHostingDuplicate
		}
	}
	d.CreatedAt = nowOr(d.CreatedAt)
	h.deliveries[d.ID] = d
	return nil
}

func (m *Memory) ListDueHostingDeliveries(_ context.Context, now time.Time, limit int) ([]HostingDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingDelivery
	for _, d := range m.hm().deliveries {
		if d.Status == "pending" && !d.NextAttemptAt.After(now) {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NextAttemptAt.Before(out[j].NextAttemptAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) ListHostingDeliveries(_ context.Context, clusterID, integrationID string, limit int) ([]HostingDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingDelivery
	for _, d := range m.hm().deliveries {
		if d.ClusterID == clusterID && (integrationID == "" || d.IntegrationID == integrationID) {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) UpdateHostingDelivery(_ context.Context, d HostingDelivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	old, ok := h.deliveries[d.ID]
	if !ok {
		return fmt.Errorf("delivery not found")
	}
	d.CreatedAt = old.CreatedAt
	h.deliveries[d.ID] = d
	return nil
}

func (m *Memory) AddHostingEvent(_ context.Context, e HostingEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hm()
	h.eventSeq++
	e.ID = h.eventSeq
	e.CreatedAt = nowOr(e.CreatedAt)
	h.events = append(h.events, e)
	if len(h.events) > 5000 {
		h.events = h.events[len(h.events)-5000:]
	}
	return nil
}

func (m *Memory) ListHostingEvents(_ context.Context, clusterID, integrationID, serverID string, limit int) ([]HostingEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HostingEvent
	ev := m.hm().events
	for i := len(ev) - 1; i >= 0; i-- {
		e := ev[i]
		if e.ClusterID != clusterID || (integrationID != "" && e.IntegrationID != integrationID) || (serverID != "" && e.ServerID != serverID) {
			continue
		}
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}
