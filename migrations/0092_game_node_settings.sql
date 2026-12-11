-- Game servers on secondary nodes: per-node caps and public address,
-- one document per cluster keyed by node ID.
CREATE TABLE IF NOT EXISTS game_node_settings (
    cluster_id uuid PRIMARY KEY REFERENCES clusters (id) ON DELETE CASCADE,
    spec jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_at timestamptz NOT NULL DEFAULT now()
);
