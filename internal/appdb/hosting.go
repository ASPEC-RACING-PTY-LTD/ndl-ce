package appdb

import (
	"context"
	"errors"
	"time"
)

// Hosting provider integration (migrations/0090). External platforms reach
// NDL-CE through integrations, each with its own keys, pools and limits.

// ErrHostingDuplicate is returned when a unique key (integration name,
// external service id, idempotency key, webhook event id) already exists.
var ErrHostingDuplicate = errors.New("already exists")

// Integration statuses.
const (
	HostingIntegrationActive   = "active"
	HostingIntegrationDisabled = "disabled"
)

// Managed server statuses.
const (
	HostingServerProvisioning = "provisioning"
	HostingServerInstalling   = "installing"
	HostingServerRunning      = "running"
	HostingServerStopped      = "stopped"
	HostingServerSuspended    = "suspended"
	HostingServerFailed       = "failed"
	HostingServerDestroying   = "destroying"
	HostingServerDestroyed    = "destroyed"
)

// Task statuses.
const (
	HostingTaskQueued           = "queued"
	HostingTaskAwaitingApproval = "awaiting_approval"
	HostingTaskRunning          = "running"
	HostingTaskSucceeded        = "succeeded"
	HostingTaskFailed           = "failed"
	HostingTaskRejected         = "rejected"
	HostingTaskCancelled        = "cancelled"
)

// HostingSettings are cluster-wide limits that apply to every pool.
type HostingSettings struct {
	ClusterID string `json:"-"`
	// Host reserves are kept back on every node for the host itself and
	// are never sold, on top of what other workloads already use.
	HostReserveVCPU      float64 `json:"host_reserve_vcpu"`
	HostReserveMemoryMB  int64   `json:"host_reserve_memory_mb"`
	HostReserveStorageGB int64   `json:"host_reserve_storage_gb"`
	// PublicAddress is the address given to integrations in connection
	// details when a pool does not set its own.
	PublicAddress string `json:"public_address"`
	// TaskTimeoutMinutes bounds one provisioning step.
	TaskTimeoutMinutes int `json:"task_timeout_minutes"`
	// Alerts fire (as notifications) when a pool's committed share of an
	// allocatable resource passes this percentage. 0 turns them off.
	AlertCommittedPercent int `json:"alert_committed_percent"`
	// WebhookAllowPrivate lets webhooks reach private addresses (a
	// platform on the same LAN). Off by default.
	WebhookAllowPrivate bool      `json:"webhook_allow_private"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// HostingIntegration is one connected external platform.
type HostingIntegration struct {
	ID        string
	ClusterID string
	Name      string
	Status    string
	Spec      HostingIntegrationSpec
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// HostingIntegrationSpec is an integration's configuration. Zero limits mean
// "no limit at this level"; the pool and physical limits still apply.
type HostingIntegrationSpec struct {
	Description string   `json:"description"`
	PoolIDs     []string `json:"pool_ids"`
	// WorkloadTypes the integration may create. Only "game_server" exists.
	WorkloadTypes []string `json:"workload_types"`
	MaxServers    int      `json:"max_servers"`
	MaxVCPU       float64  `json:"max_vcpu"`
	MaxMemoryMB   int64    `json:"max_memory_mb"`
	MaxStorageGB  int64    `json:"max_storage_gb"`
	// Permissions are the operations the integration may use at all; a
	// key's scopes are a subset of these.
	Permissions        []string `json:"permissions"`
	RateLimitPerMinute int      `json:"rate_limit_per_minute"`
	// AllowedIPs are addresses or CIDRs keys may be used from; empty
	// allows any address.
	AllowedIPs            []string `json:"allowed_ips"`
	RequireResizeApproval bool     `json:"require_resize_approval"`
	// ConsoleCommands are the console commands (first word) the
	// integration may send; empty allows none.
	ConsoleCommands []string `json:"console_commands"`
	// OnCapacityShortage is "reject" (default) or "queue".
	OnCapacityShortage string `json:"on_capacity_shortage"`
	Contact            string `json:"contact"`
}

// HostingCredential is an integration API key. Only its hash is stored.
type HostingCredential struct {
	ID            string
	ClusterID     string
	IntegrationID string
	Name          string
	Prefix        string
	SecretHash    string
	Scopes        []string
	ExpiresAt     *time.Time
	RevokedAt     *time.Time
	LastUsedAt    *time.Time
	LastUsedIP    string
	CreatedBy     string
	CreatedAt     time.Time
}

// HostingPool is a slice of node capacity sold through integrations.
type HostingPool struct {
	ID        string
	ClusterID string
	Name      string
	Spec      HostingPoolSpec
	CreatedAt time.Time
	UpdatedAt time.Time
}

// HostingPoolNode is the capacity a pool holds on one node. The sum over
// every pool on a node can never exceed what the node has free.
type HostingPoolNode struct {
	NodeID   string  `json:"node_id"`
	VCPU     float64 `json:"vcpu"`
	MemoryMB int64   `json:"memory_mb"`
	// StorageGB is the total of Storage.
	StorageGB int64 `json:"storage_gb"`
	// Storage is where on the node the disk comes from: the game server
	// data disk (HostingDefaultStorage) and storage pools on the node.
	Storage []HostingPoolStorage `json:"storage"`
	// Status is "active", "maintenance" (no new servers) or "draining"
	// (no new servers; existing ones stay until moved or destroyed).
	Status string `json:"status"`
}

// HostingDefaultStorage is the storage source ID of a node's game server
// data disk. Every other source is a storage pool ID.
const HostingDefaultStorage = "game-data"

// HostingStorageSource is a server's source, with "" read as the default.
func HostingStorageSource(src string) string {
	if src == "" {
		return HostingDefaultStorage
	}
	return src
}

// HostingPoolStorage is disk a pool holds on one storage source of a node.
type HostingPoolStorage struct {
	Source    string `json:"source"`
	StorageGB int64  `json:"storage_gb"`
}

// NormalizeStorage fills Storage from StorageGB for a node that names no
// sources, merges repeated sources and sets StorageGB to the total.
func (n *HostingPoolNode) NormalizeStorage() {
	if len(n.Storage) == 0 && n.StorageGB > 0 {
		n.Storage = []HostingPoolStorage{{StorageGB: n.StorageGB}}
	}
	var out []HostingPoolStorage
	var total int64
	for _, st := range n.Storage {
		st.Source = HostingStorageSource(st.Source)
		if st.StorageGB == 0 {
			continue
		}
		merged := false
		for i := range out {
			if out[i].Source == st.Source {
				out[i].StorageGB += st.StorageGB
				merged = true
			}
		}
		if !merged {
			out = append(out, st)
		}
		total += st.StorageGB
	}
	n.Storage, n.StorageGB = out, total
}

// Sources is the node's storage by source. A node saved before sources
// existed has all of its storage on the game server data disk.
func (n HostingPoolNode) Sources() []HostingPoolStorage {
	if len(n.Storage) == 0 && n.StorageGB > 0 {
		return []HostingPoolStorage{{Source: HostingDefaultStorage, StorageGB: n.StorageGB}}
	}
	return n.Storage
}

// SourceGB is what the node holds on one storage source.
func (n HostingPoolNode) SourceGB(source string) int64 {
	var gb int64
	for _, st := range n.Sources() {
		if HostingStorageSource(st.Source) == HostingStorageSource(source) {
			gb += st.StorageGB
		}
	}
	return gb
}

// HostingPortRange is an inclusive host port range.
type HostingPortRange struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// HostingPoolSpec is a pool's configuration.
type HostingPoolSpec struct {
	Description string            `json:"description"`
	Nodes       []HostingPoolNode `json:"nodes"`
	MaxServers  int               `json:"max_servers"`
	// BackupsPerServer is how many backups each server may keep.
	BackupsPerServer int              `json:"backups_per_server"`
	TCPPorts         HostingPortRange `json:"tcp_ports"`
	UDPPorts         HostingPortRange `json:"udp_ports"`
	// PublicAddress is the address servers are reached on.
	PublicAddress string  `json:"public_address"`
	MinVCPU       float64 `json:"min_vcpu"`
	MaxVCPU       float64 `json:"max_vcpu"`
	MinMemoryMB   int64   `json:"min_memory_mb"`
	MaxMemoryMB   int64   `json:"max_memory_mb"`
	MinStorageGB  int64   `json:"min_storage_gb"`
	MaxStorageGB  int64   `json:"max_storage_gb"`
	// Reserves are held back from the pool's own allocation.
	ReserveVCPU      float64 `json:"reserve_vcpu"`
	ReserveMemoryMB  int64   `json:"reserve_memory_mb"`
	ReserveStorageGB int64   `json:"reserve_storage_gb"`
	// Placement is "balanced", "pack" or "preferred".
	Placement      string   `json:"placement"`
	PreferredNodes []string `json:"preferred_nodes"`
	Maintenance    bool     `json:"maintenance"`
}

// HostingServer is a managed server and its capacity reservation.
type HostingServer struct {
	ID                string
	ClusterID         string
	IntegrationID     string
	PoolID            string
	ExternalServiceID string
	NodeID            string
	GameServerID      string
	TemplateID        string
	Status            string
	VCPU              float64
	MemoryMB          int64
	StorageGB         int64
	Spec              HostingServerSpec
	LastError         string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	ReleasedAt        *time.Time
}

// HostingServerSpec is a managed server's requested state.
type HostingServerSpec struct {
	Name          string            `json:"name"`
	Configuration map[string]string `json:"configuration"`
	// SuspendedPower remembers whether it ran before suspension.
	SuspendedPower string `json:"suspended_power,omitempty"`
	// PendingRestart is set when a resize changed limits that only apply
	// at the next start.
	PendingRestart bool `json:"pending_restart,omitempty"`
	// DiskReady is set once the server's disk image exists and holds its
	// full allocation on the node's filesystem.
	DiskReady bool `json:"disk_ready,omitempty"`
	// StorageSource is where the disk lives: HostingDefaultStorage (or "")
	// for the node's game server data disk, otherwise a storage pool ID.
	StorageSource string `json:"storage_source,omitempty"`
	// CPUClass is shared (empty), priority or dedicated; Cores are a
	// dedicated server's own logical CPUs on its node.
	CPUClass string `json:"cpu_class,omitempty"`
	Cores    []int  `json:"cores,omitempty"`
}

// HostingServerFilter narrows ListHostingServers.
type HostingServerFilter struct {
	ClusterID       string
	IntegrationID   string
	PoolID          string
	IncludeReleased bool
}

// HostingTask is one asynchronous operation, kept until it finishes and
// after, so a restart resumes or reports it.
type HostingTask struct {
	ID             string
	ClusterID      string
	IntegrationID  string
	ServerID       string
	Kind           string
	Status         string
	IdempotencyKey string
	Request        []byte
	Result         []byte
	ErrorCode      string
	Error          string
	Attempts       int
	DecidedBy      string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	StartedAt      *time.Time
	FinishedAt     *time.Time
}

// HostingTaskFilter narrows ListHostingTasks.
type HostingTaskFilter struct {
	ClusterID     string
	IntegrationID string
	ServerID      string
	Statuses      []string
	Limit         int
}

// HostingWebhook is an integration's event endpoint.
type HostingWebhook struct {
	ID            string
	ClusterID     string
	IntegrationID string
	URL           string
	Events        []string
	SecretSealed  string
	Active        bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// HostingDelivery is one event sent (or still to send) to one webhook.
type HostingDelivery struct {
	ID            string
	ClusterID     string
	IntegrationID string
	WebhookID     string
	EventID       string
	Event         string
	Payload       []byte
	Status        string // pending, delivered, failed
	Attempts      int
	NextAttemptAt time.Time
	LastStatus    int
	LastError     string
	CreatedAt     time.Time
	DeliveredAt   *time.Time
}

// HostingEvent is one activity log line.
type HostingEvent struct {
	ID            int64
	ClusterID     string
	IntegrationID string
	ServerID      string
	Actor         string
	Kind          string
	Detail        string
	CreatedAt     time.Time
}

// HostingStore is the hosting integration's state.
type HostingStore interface {
	GetHostingSettings(ctx context.Context, clusterID string) (HostingSettings, error)
	PutHostingSettings(ctx context.Context, s HostingSettings) error

	CreateHostingIntegration(ctx context.Context, in HostingIntegration) error
	GetHostingIntegration(ctx context.Context, clusterID, id string) (*HostingIntegration, error)
	ListHostingIntegrations(ctx context.Context, clusterID string) ([]HostingIntegration, error)
	UpdateHostingIntegration(ctx context.Context, in HostingIntegration) error
	DeleteHostingIntegration(ctx context.Context, clusterID, id string) error

	CreateHostingCredential(ctx context.Context, c HostingCredential) error
	GetHostingCredentialByPrefix(ctx context.Context, prefix string) (*HostingCredential, error)
	ListHostingCredentials(ctx context.Context, clusterID, integrationID string) ([]HostingCredential, error)
	UpdateHostingCredential(ctx context.Context, c HostingCredential) error
	TouchHostingCredential(ctx context.Context, id string, at time.Time, ip string) error

	CreateHostingPool(ctx context.Context, p HostingPool) error
	GetHostingPool(ctx context.Context, clusterID, id string) (*HostingPool, error)
	ListHostingPools(ctx context.Context, clusterID string) ([]HostingPool, error)
	UpdateHostingPool(ctx context.Context, p HostingPool) error
	DeleteHostingPool(ctx context.Context, clusterID, id string) error

	// CreateHostingServer fails with ErrHostingDuplicate when the
	// integration already has an unreleased server for the external id.
	CreateHostingServer(ctx context.Context, s HostingServer) error
	GetHostingServer(ctx context.Context, clusterID, id string) (*HostingServer, error)
	GetHostingServerByExternal(ctx context.Context, integrationID, externalID string) (*HostingServer, error)
	ListHostingServers(ctx context.Context, f HostingServerFilter) ([]HostingServer, error)
	UpdateHostingServer(ctx context.Context, s HostingServer) error

	// CreateHostingTask fails with ErrHostingDuplicate when the
	// integration already used the idempotency key.
	CreateHostingTask(ctx context.Context, t HostingTask) error
	GetHostingTask(ctx context.Context, clusterID, id string) (*HostingTask, error)
	GetHostingTaskByKey(ctx context.Context, integrationID, key string) (*HostingTask, error)
	ListHostingTasks(ctx context.Context, f HostingTaskFilter) ([]HostingTask, error)
	UpdateHostingTask(ctx context.Context, t HostingTask) error

	CreateHostingWebhook(ctx context.Context, w HostingWebhook) error
	GetHostingWebhook(ctx context.Context, clusterID, id string) (*HostingWebhook, error)
	ListHostingWebhooks(ctx context.Context, clusterID, integrationID string) ([]HostingWebhook, error)
	UpdateHostingWebhook(ctx context.Context, w HostingWebhook) error
	DeleteHostingWebhook(ctx context.Context, clusterID, id string) error

	// CreateHostingDelivery fails with ErrHostingDuplicate when the
	// webhook already has the event id.
	CreateHostingDelivery(ctx context.Context, d HostingDelivery) error
	ListDueHostingDeliveries(ctx context.Context, now time.Time, limit int) ([]HostingDelivery, error)
	ListHostingDeliveries(ctx context.Context, clusterID, integrationID string, limit int) ([]HostingDelivery, error)
	UpdateHostingDelivery(ctx context.Context, d HostingDelivery) error

	AddHostingEvent(ctx context.Context, e HostingEvent) error
	ListHostingEvents(ctx context.Context, clusterID, integrationID, serverID string, limit int) ([]HostingEvent, error)
}
