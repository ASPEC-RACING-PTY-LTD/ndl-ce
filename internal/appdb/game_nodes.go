package appdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
)

// GameNode is how game servers may use one node. The control node runs game
// servers as before; a secondary node runs them once its game runtime is
// set up. Caps of 0 mean no limit beyond the node itself.
type GameNode struct {
	MaxVCPU      float64 `json:"max_vcpu"`
	MaxMemoryMB  int64   `json:"max_memory_mb"`
	MaxStorageGB int64   `json:"max_storage_gb"`
	// PublicAddress is the host name or IP players reach servers on this
	// node at; empty uses the node's own address.
	PublicAddress string `json:"public_address"`
	// DedicatedVCPU is how many logical CPUs (rounded up to whole cores)
	// are set aside for dedicated servers; DedicatedCPUs is which, as the
	// node's agent chose and applied them.
	DedicatedVCPU int   `json:"dedicated_vcpu,omitempty"`
	DedicatedCPUs []int `json:"dedicated_cpus,omitempty"`
}

func (m *Memory) GetGameNodes(_ context.Context, clusterID string) (map[string]GameNode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.gameNodes[clusterID]), nil
}

func (m *Memory) PutGameNodes(_ context.Context, clusterID string, nodes map[string]GameNode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gameNodes == nil {
		m.gameNodes = map[string]map[string]GameNode{}
	}
	m.gameNodes[clusterID] = maps.Clone(nodes)
	return nil
}

func (p *Postgres) GetGameNodes(ctx context.Context, clusterID string) (map[string]GameNode, error) {
	var raw []byte
	err := p.DB.QueryRowContext(ctx, `SELECT spec FROM game_node_settings WHERE cluster_id=$1`, clusterID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]GameNode{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]GameNode{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Postgres) PutGameNodes(ctx context.Context, clusterID string, nodes map[string]GameNode) error {
	if nodes == nil {
		nodes = map[string]GameNode{}
	}
	raw, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	_, err = p.DB.ExecContext(ctx, `
INSERT INTO game_node_settings (cluster_id, spec, updated_at) VALUES ($1, $2::jsonb, now())
ON CONFLICT (cluster_id) DO UPDATE SET spec=EXCLUDED.spec, updated_at=now()`, clusterID, string(raw))
	return err
}
