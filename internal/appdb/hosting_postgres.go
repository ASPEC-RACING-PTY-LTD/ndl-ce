package appdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

func hostingDup(err error) error {
	if err != nil && (strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "23505")) {
		return ErrHostingDuplicate
	}
	return err
}

func jsonText(v any) string {
	raw, err := json.Marshal(v)
	if err != nil || string(raw) == "null" {
		return "{}"
	}
	return string(raw)
}

func jsonList(v []string) string {
	if v == nil {
		v = []string{}
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

func rawJSON(b []byte) string {
	if len(b) == 0 {
		return "{}"
	}
	return string(b)
}

func (p *Postgres) GetHostingSettings(ctx context.Context, clusterID string) (HostingSettings, error) {
	var raw []byte
	var at time.Time
	err := p.DB.QueryRowContext(ctx, `SELECT spec, updated_at FROM hosting_settings WHERE cluster_id=$1`, clusterID).Scan(&raw, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return HostingSettings{ClusterID: clusterID}, nil
	}
	if err != nil {
		return HostingSettings{}, err
	}
	var s HostingSettings
	if err := json.Unmarshal(raw, &s); err != nil {
		return HostingSettings{}, err
	}
	s.ClusterID, s.UpdatedAt = clusterID, at
	return s, nil
}

func (p *Postgres) PutHostingSettings(ctx context.Context, s HostingSettings) error {
	_, err := p.DB.ExecContext(ctx, `
INSERT INTO hosting_settings (cluster_id, spec, updated_at) VALUES ($1, $2::jsonb, now())
ON CONFLICT (cluster_id) DO UPDATE SET spec=EXCLUDED.spec, updated_at=now()`, s.ClusterID, jsonText(s))
	return err
}

// --- integrations ---

const hostingIntegrationCols = `id, cluster_id::text, name, status, spec, created_by, created_at, updated_at`

func scanHostingIntegration(row interface{ Scan(...any) error }) (HostingIntegration, error) {
	var in HostingIntegration
	var spec []byte
	if err := row.Scan(&in.ID, &in.ClusterID, &in.Name, &in.Status, &spec, &in.CreatedBy, &in.CreatedAt, &in.UpdatedAt); err != nil {
		return in, err
	}
	if err := json.Unmarshal(spec, &in.Spec); err != nil {
		return in, err
	}
	return in, nil
}

func (p *Postgres) CreateHostingIntegration(ctx context.Context, in HostingIntegration) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO hosting_integrations (id, cluster_id, name, status, spec, created_by)
VALUES ($1,$2,$3,$4,$5::jsonb,$6)`, in.ID, in.ClusterID, in.Name, in.Status, jsonText(in.Spec), in.CreatedBy)
	return hostingDup(err)
}

func (p *Postgres) GetHostingIntegration(ctx context.Context, clusterID, id string) (*HostingIntegration, error) {
	in, err := scanHostingIntegration(p.DB.QueryRowContext(ctx, `SELECT `+hostingIntegrationCols+` FROM hosting_integrations WHERE cluster_id=$1 AND id=$2`, clusterID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &in, nil
}

func (p *Postgres) ListHostingIntegrations(ctx context.Context, clusterID string) ([]HostingIntegration, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT `+hostingIntegrationCols+` FROM hosting_integrations WHERE cluster_id=$1 ORDER BY name`, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostingIntegration
	for rows.Next() {
		in, err := scanHostingIntegration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateHostingIntegration(ctx context.Context, in HostingIntegration) error {
	res, err := p.DB.ExecContext(ctx, `UPDATE hosting_integrations SET name=$3, status=$4, spec=$5::jsonb, updated_at=now()
WHERE cluster_id=$1 AND id=$2`, in.ClusterID, in.ID, in.Name, in.Status, jsonText(in.Spec))
	if err != nil {
		return hostingDup(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("integration not found")
	}
	return nil
}

func (p *Postgres) DeleteHostingIntegration(ctx context.Context, clusterID, id string) error {
	var n int
	if err := p.DB.QueryRowContext(ctx, `SELECT count(*) FROM hosting_servers WHERE integration_id=$1`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("the integration still has managed servers on record")
	}
	_, err := p.DB.ExecContext(ctx, `DELETE FROM hosting_integrations WHERE cluster_id=$1 AND id=$2`, clusterID, id)
	return err
}

// --- credentials ---

const hostingCredCols = `id, cluster_id::text, integration_id, name, prefix, secret_hash, scopes, expires_at, revoked_at,
last_used_at, last_used_ip, created_by, created_at`

func scanHostingCred(row interface{ Scan(...any) error }) (HostingCredential, error) {
	var c HostingCredential
	var scopes []byte
	var exp, rev, used sql.NullTime
	if err := row.Scan(&c.ID, &c.ClusterID, &c.IntegrationID, &c.Name, &c.Prefix, &c.SecretHash, &scopes, &exp, &rev,
		&used, &c.LastUsedIP, &c.CreatedBy, &c.CreatedAt); err != nil {
		return c, err
	}
	_ = json.Unmarshal(scopes, &c.Scopes)
	c.ExpiresAt, c.RevokedAt, c.LastUsedAt = nullTimePtr(exp), nullTimePtr(rev), nullTimePtr(used)
	return c, nil
}

func (p *Postgres) CreateHostingCredential(ctx context.Context, c HostingCredential) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO hosting_credentials (id, cluster_id, integration_id, name, prefix, secret_hash, scopes, expires_at, created_by)
VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9)`, c.ID, c.ClusterID, c.IntegrationID, c.Name, c.Prefix, c.SecretHash, jsonList(c.Scopes),
		nullTime(c.ExpiresAt), c.CreatedBy)
	return hostingDup(err)
}

func (p *Postgres) GetHostingCredentialByPrefix(ctx context.Context, prefix string) (*HostingCredential, error) {
	c, err := scanHostingCred(p.DB.QueryRowContext(ctx, `SELECT `+hostingCredCols+` FROM hosting_credentials WHERE prefix=$1`, prefix))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (p *Postgres) ListHostingCredentials(ctx context.Context, clusterID, integrationID string) ([]HostingCredential, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT `+hostingCredCols+` FROM hosting_credentials
WHERE cluster_id=$1 AND ($2='' OR integration_id=$2) ORDER BY created_at`, clusterID, integrationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostingCredential
	for rows.Next() {
		c, err := scanHostingCred(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateHostingCredential(ctx context.Context, c HostingCredential) error {
	res, err := p.DB.ExecContext(ctx, `UPDATE hosting_credentials SET name=$3, scopes=$4::jsonb, expires_at=$5, revoked_at=$6
WHERE cluster_id=$1 AND id=$2`, c.ClusterID, c.ID, c.Name, jsonList(c.Scopes), nullTime(c.ExpiresAt), nullTime(c.RevokedAt))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("credential not found")
	}
	return nil
}

func (p *Postgres) TouchHostingCredential(ctx context.Context, id string, at time.Time, ip string) error {
	_, err := p.DB.ExecContext(ctx, `UPDATE hosting_credentials SET last_used_at=$2, last_used_ip=$3 WHERE id=$1`, id, at, ip)
	return err
}

// --- pools ---

const hostingPoolCols = `id, cluster_id::text, name, spec, created_at, updated_at`

func scanHostingPool(row interface{ Scan(...any) error }) (HostingPool, error) {
	var pl HostingPool
	var spec []byte
	if err := row.Scan(&pl.ID, &pl.ClusterID, &pl.Name, &spec, &pl.CreatedAt, &pl.UpdatedAt); err != nil {
		return pl, err
	}
	return pl, json.Unmarshal(spec, &pl.Spec)
}

func (p *Postgres) CreateHostingPool(ctx context.Context, pl HostingPool) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO hosting_pools (id, cluster_id, name, spec) VALUES ($1,$2,$3,$4::jsonb)`,
		pl.ID, pl.ClusterID, pl.Name, jsonText(pl.Spec))
	return hostingDup(err)
}

func (p *Postgres) GetHostingPool(ctx context.Context, clusterID, id string) (*HostingPool, error) {
	pl, err := scanHostingPool(p.DB.QueryRowContext(ctx, `SELECT `+hostingPoolCols+` FROM hosting_pools WHERE cluster_id=$1 AND id=$2`, clusterID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pl, nil
}

func (p *Postgres) ListHostingPools(ctx context.Context, clusterID string) ([]HostingPool, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT `+hostingPoolCols+` FROM hosting_pools WHERE cluster_id=$1 ORDER BY name`, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostingPool
	for rows.Next() {
		pl, err := scanHostingPool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, pl)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateHostingPool(ctx context.Context, pl HostingPool) error {
	res, err := p.DB.ExecContext(ctx, `UPDATE hosting_pools SET name=$3, spec=$4::jsonb, updated_at=now() WHERE cluster_id=$1 AND id=$2`,
		pl.ClusterID, pl.ID, pl.Name, jsonText(pl.Spec))
	if err != nil {
		return hostingDup(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("pool not found")
	}
	return nil
}

func (p *Postgres) DeleteHostingPool(ctx context.Context, clusterID, id string) error {
	var n int
	if err := p.DB.QueryRowContext(ctx, `SELECT count(*) FROM hosting_servers WHERE pool_id=$1`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("the pool still has managed servers on record")
	}
	_, err := p.DB.ExecContext(ctx, `DELETE FROM hosting_pools WHERE cluster_id=$1 AND id=$2`, clusterID, id)
	return err
}

// --- servers ---

const hostingServerCols = `id, cluster_id::text, integration_id, pool_id, external_service_id, node_id, game_server_id, template_id,
status, vcpu, memory_mb, storage_gb, spec, last_error, created_at, updated_at, released_at`

func scanHostingServer(row interface{ Scan(...any) error }) (HostingServer, error) {
	var s HostingServer
	var spec []byte
	var rel sql.NullTime
	if err := row.Scan(&s.ID, &s.ClusterID, &s.IntegrationID, &s.PoolID, &s.ExternalServiceID, &s.NodeID, &s.GameServerID, &s.TemplateID,
		&s.Status, &s.VCPU, &s.MemoryMB, &s.StorageGB, &spec, &s.LastError, &s.CreatedAt, &s.UpdatedAt, &rel); err != nil {
		return s, err
	}
	s.ReleasedAt = nullTimePtr(rel)
	return s, json.Unmarshal(spec, &s.Spec)
}

func (p *Postgres) CreateHostingServer(ctx context.Context, s HostingServer) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO hosting_servers (id, cluster_id, integration_id, pool_id, external_service_id, node_id,
game_server_id, template_id, status, vcpu, memory_mb, storage_gb, spec, last_error)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14)`, s.ID, s.ClusterID, s.IntegrationID, s.PoolID, s.ExternalServiceID,
		s.NodeID, s.GameServerID, s.TemplateID, s.Status, s.VCPU, s.MemoryMB, s.StorageGB, jsonText(s.Spec), s.LastError)
	return hostingDup(err)
}

func (p *Postgres) GetHostingServer(ctx context.Context, clusterID, id string) (*HostingServer, error) {
	s, err := scanHostingServer(p.DB.QueryRowContext(ctx, `SELECT `+hostingServerCols+` FROM hosting_servers WHERE cluster_id=$1 AND id=$2`, clusterID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (p *Postgres) GetHostingServerByExternal(ctx context.Context, integrationID, externalID string) (*HostingServer, error) {
	s, err := scanHostingServer(p.DB.QueryRowContext(ctx, `SELECT `+hostingServerCols+` FROM hosting_servers
WHERE integration_id=$1 AND external_service_id=$2 AND released_at IS NULL`, integrationID, externalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (p *Postgres) ListHostingServers(ctx context.Context, f HostingServerFilter) ([]HostingServer, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT `+hostingServerCols+` FROM hosting_servers
WHERE cluster_id=$1 AND ($2='' OR integration_id=$2) AND ($3='' OR pool_id=$3) AND ($4 OR released_at IS NULL)
ORDER BY created_at`, f.ClusterID, f.IntegrationID, f.PoolID, f.IncludeReleased)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostingServer
	for rows.Next() {
		s, err := scanHostingServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateHostingServer(ctx context.Context, s HostingServer) error {
	res, err := p.DB.ExecContext(ctx, `UPDATE hosting_servers SET node_id=$3, game_server_id=$4, template_id=$5, status=$6, vcpu=$7,
memory_mb=$8, storage_gb=$9, spec=$10::jsonb, last_error=$11, released_at=$12, updated_at=now() WHERE cluster_id=$1 AND id=$2`,
		s.ClusterID, s.ID, s.NodeID, s.GameServerID, s.TemplateID, s.Status, s.VCPU, s.MemoryMB, s.StorageGB, jsonText(s.Spec),
		s.LastError, nullTime(s.ReleasedAt))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("managed server not found")
	}
	return nil
}

// --- tasks ---

const hostingTaskCols = `id, cluster_id::text, integration_id, server_id, kind, status, idempotency_key, request, result, error_code,
error, attempts, decided_by, created_at, updated_at, started_at, finished_at`

func scanHostingTask(row interface{ Scan(...any) error }) (HostingTask, error) {
	var t HostingTask
	var st, fin sql.NullTime
	if err := row.Scan(&t.ID, &t.ClusterID, &t.IntegrationID, &t.ServerID, &t.Kind, &t.Status, &t.IdempotencyKey, &t.Request, &t.Result,
		&t.ErrorCode, &t.Error, &t.Attempts, &t.DecidedBy, &t.CreatedAt, &t.UpdatedAt, &st, &fin); err != nil {
		return t, err
	}
	t.StartedAt, t.FinishedAt = nullTimePtr(st), nullTimePtr(fin)
	return t, nil
}

func (p *Postgres) CreateHostingTask(ctx context.Context, t HostingTask) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO hosting_tasks (id, cluster_id, integration_id, server_id, kind, status, idempotency_key,
request, result, error_code, error, attempts, decided_by)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9::jsonb,$10,$11,$12,$13)`, t.ID, t.ClusterID, t.IntegrationID, t.ServerID, t.Kind, t.Status,
		t.IdempotencyKey, rawJSON(t.Request), rawJSON(t.Result), t.ErrorCode, t.Error, t.Attempts, t.DecidedBy)
	return hostingDup(err)
}

func (p *Postgres) GetHostingTask(ctx context.Context, clusterID, id string) (*HostingTask, error) {
	t, err := scanHostingTask(p.DB.QueryRowContext(ctx, `SELECT `+hostingTaskCols+` FROM hosting_tasks WHERE cluster_id=$1 AND id=$2`, clusterID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (p *Postgres) GetHostingTaskByKey(ctx context.Context, integrationID, key string) (*HostingTask, error) {
	if key == "" {
		return nil, nil
	}
	t, err := scanHostingTask(p.DB.QueryRowContext(ctx, `SELECT `+hostingTaskCols+` FROM hosting_tasks WHERE integration_id=$1 AND idempotency_key=$2`, integrationID, key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (p *Postgres) ListHostingTasks(ctx context.Context, f HostingTaskFilter) ([]HostingTask, error) {
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	statuses := f.Statuses
	if statuses == nil {
		statuses = []string{}
	}
	rows, err := p.DB.QueryContext(ctx, `SELECT `+hostingTaskCols+` FROM hosting_tasks
WHERE ($1='' OR cluster_id::text=$1) AND ($2='' OR integration_id=$2) AND ($3='' OR server_id=$3)
  AND (jsonb_array_length($4::jsonb)=0 OR status IN (SELECT jsonb_array_elements_text($4::jsonb)))
ORDER BY created_at DESC LIMIT $5`, f.ClusterID, f.IntegrationID, f.ServerID, jsonList(statuses), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostingTask
	for rows.Next() {
		t, err := scanHostingTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateHostingTask(ctx context.Context, t HostingTask) error {
	_, err := p.DB.ExecContext(ctx, `UPDATE hosting_tasks SET server_id=$2, status=$3, request=$4::jsonb, result=$5::jsonb, error_code=$6,
error=$7, attempts=$8, decided_by=$9, started_at=$10, finished_at=$11, updated_at=now() WHERE id=$1`, t.ID, t.ServerID, t.Status,
		rawJSON(t.Request), rawJSON(t.Result), t.ErrorCode, t.Error, t.Attempts, t.DecidedBy, nullTime(t.StartedAt), nullTime(t.FinishedAt))
	return err
}

// --- webhooks ---

const hostingWebhookCols = `id, cluster_id::text, integration_id, url, events, secret_sealed, active, created_at, updated_at`

func scanHostingWebhook(row interface{ Scan(...any) error }) (HostingWebhook, error) {
	var w HostingWebhook
	var events []byte
	if err := row.Scan(&w.ID, &w.ClusterID, &w.IntegrationID, &w.URL, &events, &w.SecretSealed, &w.Active, &w.CreatedAt, &w.UpdatedAt); err != nil {
		return w, err
	}
	_ = json.Unmarshal(events, &w.Events)
	return w, nil
}

func (p *Postgres) CreateHostingWebhook(ctx context.Context, w HostingWebhook) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO hosting_webhooks (id, cluster_id, integration_id, url, events, secret_sealed, active)
VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7)`, w.ID, w.ClusterID, w.IntegrationID, w.URL, jsonList(w.Events), w.SecretSealed, w.Active)
	return hostingDup(err)
}

func (p *Postgres) GetHostingWebhook(ctx context.Context, clusterID, id string) (*HostingWebhook, error) {
	w, err := scanHostingWebhook(p.DB.QueryRowContext(ctx, `SELECT `+hostingWebhookCols+` FROM hosting_webhooks WHERE cluster_id=$1 AND id=$2`, clusterID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func (p *Postgres) ListHostingWebhooks(ctx context.Context, clusterID, integrationID string) ([]HostingWebhook, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT `+hostingWebhookCols+` FROM hosting_webhooks
WHERE cluster_id=$1 AND ($2='' OR integration_id=$2) ORDER BY created_at`, clusterID, integrationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostingWebhook
	for rows.Next() {
		w, err := scanHostingWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateHostingWebhook(ctx context.Context, w HostingWebhook) error {
	res, err := p.DB.ExecContext(ctx, `UPDATE hosting_webhooks SET url=$3, events=$4::jsonb, secret_sealed=$5, active=$6, updated_at=now()
WHERE cluster_id=$1 AND id=$2`, w.ClusterID, w.ID, w.URL, jsonList(w.Events), w.SecretSealed, w.Active)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("webhook not found")
	}
	return nil
}

func (p *Postgres) DeleteHostingWebhook(ctx context.Context, clusterID, id string) error {
	_, err := p.DB.ExecContext(ctx, `DELETE FROM hosting_webhooks WHERE cluster_id=$1 AND id=$2`, clusterID, id)
	return err
}

// --- deliveries ---

const hostingDeliveryCols = `id, cluster_id::text, integration_id, webhook_id, event_id, event, payload, status, attempts, next_attempt_at,
last_status, last_error, created_at, delivered_at`

func scanHostingDelivery(row interface{ Scan(...any) error }) (HostingDelivery, error) {
	var d HostingDelivery
	var del sql.NullTime
	if err := row.Scan(&d.ID, &d.ClusterID, &d.IntegrationID, &d.WebhookID, &d.EventID, &d.Event, &d.Payload, &d.Status, &d.Attempts,
		&d.NextAttemptAt, &d.LastStatus, &d.LastError, &d.CreatedAt, &del); err != nil {
		return d, err
	}
	d.DeliveredAt = nullTimePtr(del)
	return d, nil
}

func (p *Postgres) CreateHostingDelivery(ctx context.Context, d HostingDelivery) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO hosting_webhook_deliveries (id, cluster_id, integration_id, webhook_id, event_id, event,
payload, status, attempts, next_attempt_at) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10)`, d.ID, d.ClusterID, d.IntegrationID,
		d.WebhookID, d.EventID, d.Event, rawJSON(d.Payload), d.Status, d.Attempts, d.NextAttemptAt)
	return hostingDup(err)
}

func (p *Postgres) listDeliveries(ctx context.Context, q string, args ...any) ([]HostingDelivery, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT `+hostingDeliveryCols+` FROM hosting_webhook_deliveries `+q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostingDelivery
	for rows.Next() {
		d, err := scanHostingDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (p *Postgres) ListDueHostingDeliveries(ctx context.Context, now time.Time, limit int) ([]HostingDelivery, error) {
	if limit <= 0 {
		limit = 50
	}
	return p.listDeliveries(ctx, `WHERE status='pending' AND next_attempt_at <= $1 ORDER BY next_attempt_at LIMIT $2`, now, limit)
}

func (p *Postgres) ListHostingDeliveries(ctx context.Context, clusterID, integrationID string, limit int) ([]HostingDelivery, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return p.listDeliveries(ctx, `WHERE cluster_id=$1 AND ($2='' OR integration_id=$2) ORDER BY created_at DESC LIMIT $3`, clusterID, integrationID, limit)
}

func (p *Postgres) UpdateHostingDelivery(ctx context.Context, d HostingDelivery) error {
	_, err := p.DB.ExecContext(ctx, `UPDATE hosting_webhook_deliveries SET status=$2, attempts=$3, next_attempt_at=$4, last_status=$5,
last_error=$6, delivered_at=$7 WHERE id=$1`, d.ID, d.Status, d.Attempts, d.NextAttemptAt, d.LastStatus, d.LastError, nullTime(d.DeliveredAt))
	return err
}

// --- events ---

func (p *Postgres) AddHostingEvent(ctx context.Context, e HostingEvent) error {
	_, err := p.DB.ExecContext(ctx, `INSERT INTO hosting_events (cluster_id, integration_id, server_id, actor, kind, detail)
VALUES ($1,$2,$3,$4,$5,$6)`, e.ClusterID, e.IntegrationID, e.ServerID, e.Actor, e.Kind, e.Detail)
	return err
}

func (p *Postgres) ListHostingEvents(ctx context.Context, clusterID, integrationID, serverID string, limit int) ([]HostingEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := p.DB.QueryContext(ctx, `SELECT id, cluster_id::text, integration_id, server_id, actor, kind, detail, created_at
FROM hosting_events WHERE cluster_id=$1 AND ($2='' OR integration_id=$2) AND ($3='' OR server_id=$3)
ORDER BY created_at DESC, id DESC LIMIT $4`, clusterID, integrationID, serverID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostingEvent
	for rows.Next() {
		var e HostingEvent
		if err := rows.Scan(&e.ID, &e.ClusterID, &e.IntegrationID, &e.ServerID, &e.Actor, &e.Kind, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
