package appdb

import (
	"context"
	"encoding/json"
	"time"
)

// Store is the Phase 1 control-plane state.
type Store interface {
	GetCluster(ctx context.Context) (*Cluster, error)
	CreateCluster(ctx context.Context, c Cluster) error
	CompleteSetup(ctx context.Context, clusterID string) error

	GetSetup(ctx context.Context) (*SetupToken, error)
	PutSetup(ctx context.Context, clusterID, tokenHash string) error
	ConsumeSetup(ctx context.Context, clusterID string) error

	CreateUser(ctx context.Context, u User) error
	GetUserByName(ctx context.Context, clusterID, username string) (*User, error)
	GetUser(ctx context.Context, id string) (*User, error)
	ListUsers(ctx context.Context, clusterID string) ([]User, error)
	UpdateUser(ctx context.Context, u User) error
	DeleteUser(ctx context.Context, clusterID, userID string) error
	UpdatePassword(ctx context.Context, userID, passwordHash string) error
	TouchLastLogin(ctx context.Context, userID string, at time.Time) error
	CountAdmins(ctx context.Context, clusterID string) (int, error)
	CountEnabledAdmins(ctx context.Context, clusterID string) (int, error)
	DeleteUserMFA(ctx context.Context, userID string) error
	RevokeUserTokens(ctx context.Context, userID string) error
	TouchTokenLastUsed(ctx context.Context, tokenID string, at time.Time) error
	SetClusterMFARequired(ctx context.Context, clusterID string, required bool) error

	EnsureRoles(ctx context.Context, clusterID string, roles map[string][]string) error
	BindRole(ctx context.Context, clusterID, userID, roleName string) error
	UnbindRole(ctx context.Context, clusterID, userID, roleName string) error
	UserRoles(ctx context.Context, userID string) ([]string, error)

	CreateSession(ctx context.Context, s Session) error
	GetSessionByHash(ctx context.Context, hash string) (*Session, error)
	RevokeSession(ctx context.Context, id string) error
	RevokeUserSessions(ctx context.Context, userID string) error

	CreateToken(ctx context.Context, t APIToken) error
	GetTokenByHash(ctx context.Context, hash string) (*APIToken, error)
	GetToken(ctx context.Context, id string) (*APIToken, error)
	ListTokens(ctx context.Context, clusterID string) ([]APIToken, error)
	RevokeToken(ctx context.Context, id, userID string) error
	RevokeClusterToken(ctx context.Context, clusterID, id string) error
	// ListExpiredTokens lists tokens past their expiry, for the sweeper to
	// audit and then delete.
	ListExpiredTokens(ctx context.Context, now time.Time) ([]APIToken, error)
	TouchTokenUsage(ctx context.Context, tokenID, ip string, at time.Time) error
	ListTokenUsage(ctx context.Context, tokenID string) ([]TokenUsage, error)
	RollToken(ctx context.Context, clusterID, id, hash, prefix string) error
	UpdateToken(ctx context.Context, clusterID, id, name string, expires *time.Time) error

	UpsertNode(ctx context.Context, n Node) error
	GetNode(ctx context.Context, clusterID string) (*Node, error)
	GetNodeByID(ctx context.Context, clusterID, id string) (*Node, error)
	ListClusterNodes(ctx context.Context, clusterID string) ([]Node, error)
	RevokeNode(ctx context.Context, clusterID, id string, at time.Time) error
	DeleteNode(ctx context.Context, clusterID, id string) error
	ClearAuditEvents(ctx context.Context, clusterID string, before time.Time) (int, error)
	OldestAuditEvent(ctx context.Context, clusterID string) (time.Time, error)
	ClearOperations(ctx context.Context, clusterID string, before time.Time) (int, error)

	GetProvisionedService(ctx context.Context, clusterID, externalID string) (*ProvisionedService, error)
	UpsertProvisionedService(ctx context.Context, ps ProvisionedService) error
	DeleteProvisionedService(ctx context.Context, clusterID, externalID string) error
	ListProvisionedServices(ctx context.Context, clusterID string) ([]ProvisionedService, error)

	CreateJoinToken(ctx context.Context, t JoinToken) error
	ConsumeJoinToken(ctx context.Context, tokenHash string, nodeID string, at time.Time) (*JoinToken, error)
	GetJoinTokenByHash(ctx context.Context, tokenHash string) (*JoinToken, error)

	AcquireLease(ctx context.Context, clusterID, holderID string, expiresAt time.Time) error
	ReleaseLease(ctx context.Context, clusterID, holderID string) error
	GetClusterLease(ctx context.Context, clusterID string) (*ClusterLease, error)
	FenceLease(ctx context.Context, clusterID string, at time.Time) error

	GetHAState(ctx context.Context, clusterID string) (*HAState, error)
	UpsertHAState(ctx context.Context, h HAState) error
	SetHAReplicaDSN(ctx context.Context, clusterID, dsn string) error
	GetHAReplicaDSN(ctx context.Context, clusterID string) (string, error)

	CreateRollingPlan(ctx context.Context, p RollingPlan) error
	GetRollingPlan(ctx context.Context, clusterID, id string) (*RollingPlan, error)
	LatestRollingPlan(ctx context.Context, clusterID string) (*RollingPlan, error)
	UpdateRollingPlan(ctx context.Context, p RollingPlan) error
	CreateRollingStep(ctx context.Context, s RollingStep) error
	ListRollingSteps(ctx context.Context, clusterID, planID string) ([]RollingStep, error)
	UpdateRollingStep(ctx context.Context, s RollingStep) error

	InsertAudit(ctx context.Context, e AuditEvent) error
	ListAuditEvents(ctx context.Context, clusterID string, limit int) ([]AuditEvent, error)

	UpsertInventory(ctx context.Context, row HardwareInventory) error
	GetInventory(ctx context.Context, nodeID string) (*HardwareInventory, error)
	MarkInventoryStale(ctx context.Context, nodeID string) error

	InsertObservation(ctx context.Context, o NodeObservation) error

	UpsertOperation(ctx context.Context, op Operation) error
	ListOperations(ctx context.Context, clusterID string, limit int) ([]Operation, error)

	InsertEvent(ctx context.Context, e Event) error
	ListEvents(ctx context.Context, clusterID string, limit int) ([]Event, error)

	CreateStoragePool(ctx context.Context, p StoragePool) error
	ListStoragePools(ctx context.Context, clusterID string) ([]StoragePool, error)
	GetStoragePool(ctx context.Context, clusterID, id string) (*StoragePool, error)
	UpdateStoragePoolObserved(ctx context.Context, p StoragePool) error

	CreateVolume(ctx context.Context, v Volume) error
	ListVolumes(ctx context.Context, clusterID, poolID string) ([]Volume, error)
	GetVolume(ctx context.Context, clusterID, id string) (*Volume, error)
	UpdateVolumeObserved(ctx context.Context, v Volume) error
	UpdateVolumeOwner(ctx context.Context, v Volume) error
	UpdateVolumeSize(ctx context.Context, clusterID, id string, sizeBytes int64) error

	CreateLibraryItem(ctx context.Context, item LibraryItem) error
	ListLibraryItems(ctx context.Context, clusterID, poolID string) ([]LibraryItem, error)
	GetLibraryItem(ctx context.Context, clusterID, id string) (*LibraryItem, error)
	GetLibraryByChecksum(ctx context.Context, poolID, checksum string) (*LibraryItem, error)
	UpdateLibraryObserved(ctx context.Context, item LibraryItem) error

	CreateNetwork(ctx context.Context, n Network) error
	ListNetworks(ctx context.Context, clusterID string) ([]Network, error)
	GetNetwork(ctx context.Context, clusterID, id string) (*Network, error)
	UpdateNetworkObserved(ctx context.Context, n Network) error
	DeleteNetwork(ctx context.Context, clusterID, id string) error

	CreateNetworkVLAN(ctx context.Context, v NetworkVLAN) error
	ListNetworkVLANs(ctx context.Context, clusterID string) ([]NetworkVLAN, error)
	CreateNetworkBond(ctx context.Context, b NetworkBond) error
	ListNetworkBonds(ctx context.Context, clusterID string) ([]NetworkBond, error)
	CreateNetworkPolicy(ctx context.Context, p NetworkPolicy) error
	ListNetworkPolicies(ctx context.Context, clusterID string) ([]NetworkPolicy, error)
	GetNetworkPolicy(ctx context.Context, clusterID, id string) (*NetworkPolicy, error)
	UpdateNetworkPolicyStatus(ctx context.Context, clusterID, id, status, reason string) error
	CreateNetworkOverlay(ctx context.Context, o NetworkOverlay) error
	ListNetworkOverlays(ctx context.Context, clusterID string) ([]NetworkOverlay, error)

	CreateAddress(ctx context.Context, a Address) error
	ListAddresses(ctx context.Context, clusterID, networkID string) ([]Address, error)

	CreateReservation(ctx context.Context, r DHCPReservation) error
	ListReservations(ctx context.Context, clusterID, networkID string) ([]DHCPReservation, error)

	GetOperationByIdempotency(ctx context.Context, clusterID, key string) (*Operation, error)

	CreateWorkload(ctx context.Context, w Workload) error
	ListWorkloads(ctx context.Context, clusterID string) ([]Workload, error)
	GetWorkload(ctx context.Context, clusterID, id string) (*Workload, error)
	GetWorkloadByName(ctx context.Context, clusterID, name string) (*Workload, error)
	GetWorkloadByIdempotency(ctx context.Context, clusterID, key string) (*Workload, error)
	UpdateWorkloadObserved(ctx context.Context, w Workload) error
	UpdateWorkloadSpec(ctx context.Context, w Workload) error
	// SetWorkloadAutostart records whether the host starts the workload
	// at boot, as the node reports it.
	SetWorkloadAutostart(ctx context.Context, clusterID, id string, on bool) error
	UpdateWorkloadImage(ctx context.Context, clusterID, id, image string, privileged bool) error
	DeleteWorkloadDisk(ctx context.Context, clusterID, workloadID, volumeID string) error

	CreateWorkloadDisk(ctx context.Context, d WorkloadDisk) error
	ListWorkloadDisks(ctx context.Context, clusterID, workloadID string) ([]WorkloadDisk, error)

	CreatePhysicalDiskAssignment(ctx context.Context, a PhysicalDiskAssignment) error
	ListPhysicalDiskAssignments(ctx context.Context, clusterID, workloadID string) ([]PhysicalDiskAssignment, error)
	GetPhysicalDiskAssignment(ctx context.Context, clusterID, deviceID string) (*PhysicalDiskAssignment, error)
	DeletePhysicalDiskAssignment(ctx context.Context, clusterID, deviceID string) error

	CreateWorkloadNIC(ctx context.Context, n WorkloadNIC) error
	ListWorkloadNICs(ctx context.Context, clusterID, workloadID string) ([]WorkloadNIC, error)
	UpdateWorkloadNIC(ctx context.Context, n WorkloadNIC) error

	DeleteWorkload(ctx context.Context, clusterID, id string) error

	UpsertVMCidata(ctx context.Context, row VMCidata) error
	GetVMCidata(ctx context.Context, clusterID, workloadID string) (*VMCidata, error)
	UpsertVMFirmware(ctx context.Context, row VMFirmware) error
	GetVMFirmware(ctx context.Context, clusterID, workloadID string) (*VMFirmware, error)

	CreateIOSession(ctx context.Context, s IOSession) error
	GetIOSession(ctx context.Context, clusterID, id string) (*IOSession, error)
	GetIOSessionByTicketHash(ctx context.Context, ticketHash string) (*IOSession, error)
	ListIOSessions(ctx context.Context, clusterID, userID string) ([]IOSession, error)
	UpdateIOSession(ctx context.Context, s IOSession) error

	GetCertificate(ctx context.Context, clusterID string) (*Certificate, error)
	UpsertCertificate(ctx context.Context, c Certificate) error

	CreateSnapshot(ctx context.Context, s Snapshot) error
	ListSnapshots(ctx context.Context, clusterID, workloadID string) ([]Snapshot, error)
	GetSnapshot(ctx context.Context, clusterID, id string) (*Snapshot, error)
	// DeleteSnapshot removes one snapshot record after its data was merged.
	DeleteSnapshot(ctx context.Context, clusterID, id string) error
	UpdateVolumeLocator(ctx context.Context, clusterID, id, backendRef string) error

	CreateBackupTarget(ctx context.Context, t BackupTarget, password, encryptionKey string) error
	ListBackupTargets(ctx context.Context, clusterID string) ([]BackupTarget, error)
	GetBackupTarget(ctx context.Context, clusterID, id string) (*BackupTarget, error)
	UpdateBackupTargetStatus(ctx context.Context, clusterID, id, status string) error
	BackupCredentials(ctx context.Context, clusterID, id string) (password, encryptionKey string, err error)

	CreateBackupPolicy(ctx context.Context, p BackupPolicy) error
	ListBackupPolicies(ctx context.Context, clusterID string) ([]BackupPolicy, error)
	GetBackupPolicy(ctx context.Context, clusterID, id string) (*BackupPolicy, error)
	UpdateBackupPolicy(ctx context.Context, p BackupPolicy) error
	DeleteBackupPolicy(ctx context.Context, clusterID, id string) error
	UpdateBackupPolicyLastRun(ctx context.Context, clusterID, id string, at time.Time) error
	// DeleteBackupRunsWithoutArtifacts clears a policy's run history, keeping
	// runs a restore point still refers to. It returns removed and kept.
	DeleteBackupRunsWithoutArtifacts(ctx context.Context, clusterID, policyID string) (int, int, error)
	// ResetBackupRecords deletes every backup run, restore point and upload
	// record; policies, targets and settings stay.
	ResetBackupRecords(ctx context.Context, clusterID string) error
	// BackupApprovals lists every workload asked about for "All workloads"
	// backup policies, keyed by workload ID.
	BackupApprovals(ctx context.Context, clusterID string) (map[string]BackupApproval, error)
	// PutBackupApproval adds or replaces one workload's approval.
	PutBackupApproval(ctx context.Context, a BackupApproval) error
	// DeleteBackupApproval forgets a workload's approval.
	DeleteBackupApproval(ctx context.Context, clusterID, workloadID string) error
	// DDoSConfig returns the DDoS protection document; nil when never saved.
	DDoSConfig(ctx context.Context, clusterID string) ([]byte, error)
	// PutDDoSConfig replaces the DDoS protection document.
	PutDDoSConfig(ctx context.Context, clusterID string, body []byte, by string) error
	// PutDDoSEvent adds or updates one detected attack.
	PutDDoSEvent(ctx context.Context, ev DDoSEvent) error
	// ListDDoSEvents returns the newest attacks first.
	ListDDoSEvents(ctx context.Context, clusterID string, limit int) ([]DDoSEvent, error)
	// ResourceAccess returns the per-item grants document; nil when never saved.
	ResourceAccess(ctx context.Context, clusterID string) ([]byte, error)
	// PutResourceAccess replaces the per-item grants document.
	PutResourceAccess(ctx context.Context, clusterID string, body []byte, by string) error
	// EdgeConfig returns the edge forwarding document; nil when never saved.
	EdgeConfig(ctx context.Context, clusterID string) ([]byte, error)
	// PutEdgeConfig replaces the edge forwarding document.
	PutEdgeConfig(ctx context.Context, clusterID string, body []byte, by string) error
	// ClaudeAgentConfig returns the Claude Agent document; nil when never saved.
	ClaudeAgentConfig(ctx context.Context, clusterID string) ([]byte, error)
	// PutClaudeAgentConfig replaces the Claude Agent document.
	PutClaudeAgentConfig(ctx context.Context, clusterID string, body []byte, by string) error
	// HelixConfig returns the Helix integration document; nil when never saved.
	HelixConfig(ctx context.Context, clusterID string) ([]byte, error)
	// PutHelixConfig replaces the Helix integration document.
	PutHelixConfig(ctx context.Context, clusterID string, body []byte, by string) error
	// InsertHelixEvent appends to the Helix event feed and returns its seq.
	InsertHelixEvent(ctx context.Context, e HelixEvent) (int64, error)
	// ListHelixEvents returns feed entries after seq, oldest first.
	ListHelixEvents(ctx context.Context, clusterID string, after int64, limit int) ([]HelixEvent, error)
	// LatestHelixEventSeq is the newest seq, or 0.
	LatestHelixEventSeq(ctx context.Context, clusterID string) (int64, error)
	// PruneHelixEvents drops feed entries older than before.
	PruneHelixEvents(ctx context.Context, clusterID string, before time.Time) error
	// SetBackupPolicyRunQueued records or drops a Run now queued while paused.
	SetBackupPolicyRunQueued(ctx context.Context, clusterID, id string, queued bool) error

	CreateBackupRun(ctx context.Context, r BackupRun) error
	ListBackupRuns(ctx context.Context, clusterID string) ([]BackupRun, error)
	GetBackupRun(ctx context.Context, clusterID, id string) (*BackupRun, error)
	UpdateBackupRun(ctx context.Context, r BackupRun) error

	CreateBackupArtifact(ctx context.Context, a BackupArtifact) error
	ListBackupArtifacts(ctx context.Context, clusterID string) ([]BackupArtifact, error)
	ListBackupArtifactsForWorkload(ctx context.Context, clusterID, workloadID, targetID string) ([]BackupArtifact, error)
	GetBackupArtifact(ctx context.Context, clusterID, id string) (*BackupArtifact, error)
	UpdateBackupArtifactVerify(ctx context.Context, a BackupArtifact) error
	UpdateBackupArtifact(ctx context.Context, a BackupArtifact) error
	DeleteBackupArtifact(ctx context.Context, clusterID, id string) error
	// CompactBackupArtifactStats rewrites, one row at a time, the stored
	// statistics of artifacts whose stats and blueprint exceed minBytes.
	CompactBackupArtifactStats(ctx context.Context, clusterID string, minBytes int, compact func(stats, blueprint string) (string, string)) (int, error)
	// Protected backups are skipped by retention.
	SetBackupArtifactProtected(ctx context.Context, clusterID, id string, protected bool) error
	ListProtectedBackupArtifacts(ctx context.Context, clusterID string) (map[string]bool, error)
	// Offsite retention of a policy; a zero value follows local retention.
	GetBackupPolicyOffsite(ctx context.Context, clusterID, policyID string) (BackupOffsite, error)
	UpsertBackupPolicyOffsite(ctx context.Context, clusterID, policyID string, o BackupOffsite) error

	GetBackupWorkspaceSettings(ctx context.Context, clusterID string) (*BackupWorkspaceSettings, error)
	UpsertBackupWorkspaceSettings(ctx context.Context, s BackupWorkspaceSettings) error
	// Platform backup state (no secrets) and its snapshot keys (secret),
	// each one JSON document per cluster; "" when unset.
	GetPlatformBackupState(ctx context.Context, clusterID string) (string, error)
	PutPlatformBackupState(ctx context.Context, clusterID, stateJSON string) error
	GetPlatformBackupKeys(ctx context.Context, clusterID string) (string, error)
	PutPlatformBackupKeys(ctx context.Context, clusterID, keysJSON string) error
	// Recovery: move a restored cluster onto this host, and point a target
	// at new credentials.
	RemapRecoveredHost(ctx context.Context, clusterID string, m HostRemap) (map[string]string, error)
	ReplaceBackupTargetConnection(ctx context.Context, clusterID, id, endpoint, region, username, password string) error
	// Per-workload backup options, by workload id.
	ListBackupWorkloadOptions(ctx context.Context, clusterID string) (map[string]BackupWorkloadOptions, error)
	SetBackupWorkloadOptions(ctx context.Context, o BackupWorkloadOptions) error
	// Workloads whose backup waits on uncommitted Git work.
	UpsertBackupGitHold(ctx context.Context, h BackupGitHold) error
	ListBackupGitHolds(ctx context.Context, clusterID string) ([]BackupGitHold, error)
	DeleteBackupGitHold(ctx context.Context, clusterID, workloadID string) error
	UpsertBackupRepository(ctx context.Context, r BackupRepository) error
	GetBackupRepository(ctx context.Context, clusterID string) (*BackupRepository, error)
	UpsertBackupRestorePoint(ctx context.Context, p BackupRestorePoint) error
	ListBackupRestorePoints(ctx context.Context, clusterID string) ([]BackupRestorePoint, error)
	GetBackupRestorePoint(ctx context.Context, clusterID, id string) (*BackupRestorePoint, error)
	ReplaceBackupUploadJobs(ctx context.Context, clusterID string, jobs []BackupUploadJob) error
	ListBackupUploadJobs(ctx context.Context, clusterID string) ([]BackupUploadJob, error)

	CreateUpdateOperation(ctx context.Context, op UpdateOperation) error
	ListUpdateOperations(ctx context.Context, clusterID string, limit int) ([]UpdateOperation, error)
	GetLatestUpdateOperation(ctx context.Context, clusterID string) (*UpdateOperation, error)
	GetLatestCheckUpdateOperation(ctx context.Context, clusterID string) (*UpdateOperation, error)
	GetLatestUpdateOperationByAction(ctx context.Context, clusterID, action string) (*UpdateOperation, error)
	UpdateUpdateOperation(ctx context.Context, op UpdateOperation) error

	CreateGroup(ctx context.Context, g Group) error
	ListGroups(ctx context.Context, clusterID string) ([]Group, error)
	GetGroup(ctx context.Context, clusterID, id string) (*Group, error)
	AddGroupMember(ctx context.Context, clusterID, groupID, userID string) error
	ListGroupMembers(ctx context.Context, clusterID, groupID string) ([]string, error)
	ListGroupRoles(ctx context.Context, clusterID, groupID string) ([]string, error)
	BindGroupRole(ctx context.Context, clusterID, groupID, roleName string) error
	// SetGroup renames a group and, when members or roles is non-nil,
	// replaces that list.
	SetGroup(ctx context.Context, clusterID, groupID, name, description string, members, roles []string) error

	ListRoleDefs(ctx context.Context, clusterID string) ([]RoleDef, error)
	SaveRoleDef(ctx context.Context, d RoleDef) error
	DeleteRoleDef(ctx context.Context, clusterID, name string) error
	SetRoleOrder(ctx context.Context, clusterID string, names []string) error

	UpsertMFAMethod(ctx context.Context, m MFAMethod, totpSecret string, recoveryHashes []string) error
	GetMFAMethod(ctx context.Context, userID string) (*MFAMethod, string, []string, error)
	EnableMFAMethod(ctx context.Context, userID string) error
	ConsumeRecoveryHash(ctx context.Context, userID, hash string) error

	CreateMFAChallenge(ctx context.Context, c MFAChallenge) error
	GetMFAChallengeByHash(ctx context.Context, hash string) (*MFAChallenge, error)
	ConsumeMFAChallenge(ctx context.Context, id string) error

	CreateServicePrincipal(ctx context.Context, sp ServicePrincipal) error
	ListServicePrincipals(ctx context.Context, clusterID string) ([]ServicePrincipal, error)

	GetVolumeEncryption(ctx context.Context, clusterID, volumeID string) (*VolumeEncryption, error)
	UpsertVolumeEncryption(ctx context.Context, e VolumeEncryption) error

	CreateGPUAssignment(ctx context.Context, a GPUAssignment) error
	ListGPUAssignments(ctx context.Context, clusterID string) ([]GPUAssignment, error)
	ListGPUAssignmentsForGPU(ctx context.Context, clusterID, gpuID string) ([]GPUAssignment, error)
	GetGPUAssignment(ctx context.Context, clusterID, id string) (*GPUAssignment, error)
	DeleteGPUAssignment(ctx context.Context, clusterID, id string) error
	UpdateGPUAssignmentDeviceNodes(ctx context.Context, clusterID, id string, nodes []string) error

	UpsertZFSPool(ctx context.Context, p ZFSPool) error
	GetZFSPool(ctx context.Context, poolID string) (*ZFSPool, error)
	GetZFSPoolByGUID(ctx context.Context, guid string) (*ZFSPool, error)
	UpsertZFSDataset(ctx context.Context, d ZFSDataset) error
	GetZFSDataset(ctx context.Context, volumeID string) (*ZFSDataset, error)

	UpsertLVMVG(ctx context.Context, v LVMVG) error
	GetLVMVG(ctx context.Context, poolID string) (*LVMVG, error)
	GetLVMVGByUUID(ctx context.Context, vgUUID string) (*LVMVG, error)
	UpsertLVMLV(ctx context.Context, lv LVMLV) error
	GetLVMLV(ctx context.Context, volumeID string) (*LVMLV, error)

	UpsertDatastore(ctx context.Context, d Datastore) error
	GetDatastore(ctx context.Context, poolID string) (*Datastore, error)
	UpsertDatastoreSecret(ctx context.Context, poolID, username, password string) error
	DatastoreSecret(ctx context.Context, poolID string) (username, password string, err error)

	UpsertDistributedPool(ctx context.Context, d DistributedPool) error
	GetDistributedPool(ctx context.Context, poolID string) (*DistributedPool, error)
	UpsertDistributedSecret(ctx context.Context, poolID, cephxKey string) error
	DistributedSecret(ctx context.Context, poolID string) (string, error)
	CreateDistributedOSD(ctx context.Context, o DistributedOSD) error
	ListDistributedOSDs(ctx context.Context, clusterID string) ([]DistributedOSD, error)
	UpdateDistributedOSD(ctx context.Context, o DistributedOSD) error

	CreateAlertRule(ctx context.Context, r AlertRule) error
	ListAlertRules(ctx context.Context, clusterID string) ([]AlertRule, error)
	GetAlertRule(ctx context.Context, clusterID, id string) (*AlertRule, error)
	UpdateAlertRuleFired(ctx context.Context, clusterID, id string, at time.Time) error

	CreateNotificationChannel(ctx context.Context, c NotificationChannel, webhookURL, smtpPassword string) error
	ListNotificationChannels(ctx context.Context, clusterID string) ([]NotificationChannel, error)
	GetNotificationChannel(ctx context.Context, clusterID, id string) (*NotificationChannel, error)
	NotificationSecrets(ctx context.Context, clusterID, id string) (webhookURL, smtpPassword string, err error)

	GetUserPrefs(ctx context.Context, userID string) (*UserPrefs, error)
	UpsertUserPrefs(ctx context.Context, p UserPrefs) error
	// MergeUserUIPrefs sets and removes interface preference keys without
	// touching the others, creating the row when missing.
	MergeUserUIPrefs(ctx context.Context, userID, clusterID string, set map[string]json.RawMessage, remove []string) error

	DeleteVolume(ctx context.Context, clusterID, volumeID string) error
	// DeleteConfig removes one configuration record (see ConfigKind).
	DeleteConfig(ctx context.Context, kind ConfigKind, clusterID, id string) error

	CreateVMTemplate(ctx context.Context, t VMTemplate) error
	ListVMTemplates(ctx context.Context, clusterID string) ([]VMTemplate, error)
	GetVMTemplate(ctx context.Context, clusterID, id string) (*VMTemplate, error)

	CreateUSBAttachment(ctx context.Context, a USBAttachment) error
	ListUSBAttachments(ctx context.Context, clusterID, workloadID string) ([]USBAttachment, error)
	DeleteUSBAttachment(ctx context.Context, clusterID, id string) error

	UpsertGuestObservation(ctx context.Context, g GuestObservation) error
	GetGuestObservation(ctx context.Context, clusterID, workloadID string) (*GuestObservation, error)

	CreateRegistry(ctx context.Context, r Registry, username, password string) error
	ListRegistries(ctx context.Context, clusterID string) ([]Registry, error)
	GetRegistry(ctx context.Context, clusterID, id string) (*Registry, error)
	RegistrySecrets(ctx context.Context, clusterID, id string) (username, password string, err error)

	CreateStack(ctx context.Context, s Stack) error
	ListStacks(ctx context.Context, clusterID string) ([]Stack, error)
	GetStack(ctx context.Context, clusterID, id string) (*Stack, error)
	UpdateStack(ctx context.Context, s Stack) error
	DeleteStack(ctx context.Context, clusterID, id string) error
	CreateStackMember(ctx context.Context, m StackMember) error
	ListStackMembers(ctx context.Context, clusterID, stackID string) ([]StackMember, error)
	GetStackMember(ctx context.Context, clusterID, id string) (*StackMember, error)
	GetStackMemberByService(ctx context.Context, clusterID, stackID, service string) (*StackMember, error)
	UpdateStackMember(ctx context.Context, m StackMember) error
	DeleteStackMember(ctx context.Context, clusterID, id string) error

	ListDockerPrefs(ctx context.Context, clusterID string) ([]DockerPref, error)
	PutDockerPref(ctx context.Context, p DockerPref) error
	DeleteDockerPref(ctx context.Context, clusterID, machineID, scope, name string) error

	// ListDeployProjects with an empty clusterID lists every cluster's projects (for the worker).
	ListDeployProjects(ctx context.Context, clusterID string) ([]DeployProject, error)
	GetDeployProject(ctx context.Context, clusterID, id string) (*DeployProject, error)
	PutDeployProject(ctx context.Context, p DeployProject) error
	UpdateDeployProjectState(ctx context.Context, clusterID, id string, st DeployProjectState) error
	DeleteDeployProject(ctx context.Context, clusterID, id string) error
	DeployProjectSecrets(ctx context.Context, clusterID, id string) (env map[string]string, webhookSecret string, err error)
	PutDeployProjectSecrets(ctx context.Context, clusterID, id string, env map[string]string, webhookSecret string) error
	ListDeployments(ctx context.Context, clusterID string, f DeploymentFilter) ([]Deployment, error)
	GetDeployment(ctx context.Context, clusterID, id string) (*Deployment, error)
	PutDeployment(ctx context.Context, d Deployment) error
	DeleteDeployments(ctx context.Context, clusterID string, ids []string) error
	GetDeploySettings(ctx context.Context, clusterID string) (*DeploySettings, error)
	PutDeploySettings(ctx context.Context, s DeploySettings) error

	ListSavedScripts(ctx context.Context, clusterID, kind string) ([]SavedScript, error)
	GetSavedScript(ctx context.Context, clusterID, id string) (*SavedScript, error)
	PutSavedScript(ctx context.Context, s SavedScript) error
	DeleteSavedScript(ctx context.Context, clusterID, id string) error

	// ListUptimeMonitors with an empty clusterID lists every cluster's monitors (for the worker).
	ListUptimeMonitors(ctx context.Context, clusterID string) ([]UptimeMonitor, error)
	GetUptimeMonitor(ctx context.Context, clusterID, id string) (*UptimeMonitor, error)
	PutUptimeMonitor(ctx context.Context, u UptimeMonitor) error
	DeleteUptimeMonitor(ctx context.Context, clusterID, id string) error
	AddUptimeEvent(ctx context.Context, e UptimeEvent) error

	ListWorkloadExtensions(ctx context.Context, clusterID, workloadID string) ([]WorkloadExtension, error)
	PutWorkloadExtension(ctx context.Context, x WorkloadExtension) error

	// CodeHold runners.
	GetDockerPruneSettings(ctx context.Context, clusterID string) (*DockerPruneSettings, error)
	PutDockerPruneSettings(ctx context.Context, st DockerPruneSettings) error
	GetCodeholdCLISettings(ctx context.Context, clusterID string) (*CodeholdCLISettings, error)
	PutCodeholdCLISettings(ctx context.Context, st CodeholdCLISettings) error
	GetClusterJoinSettings(ctx context.Context, clusterID string) (*ClusterJoinSettings, error)
	PutClusterJoinSettings(ctx context.Context, st ClusterJoinSettings) error
	GetGameServerSettings(ctx context.Context, clusterID string) (*GameServerSettings, error)
	PutGameServerSettings(ctx context.Context, st GameServerSettings) error
	GetCodeholdController(ctx context.Context, clusterID string) (*CodeholdController, error)
	PutCodeholdController(ctx context.Context, c CodeholdController) error
	DeleteCodeholdController(ctx context.Context, clusterID string) error
	PutCodeholdSecret(ctx context.Context, clusterID, name, sealed string) error
	GetCodeholdSecret(ctx context.Context, clusterID, name string) (string, error)
	ListCodeholdRunners(ctx context.Context, clusterID string) ([]CodeholdRunner, error)
	PutCodeholdRunner(ctx context.Context, r CodeholdRunner) error
	DeleteCodeholdRunner(ctx context.Context, clusterID, runnerID string) error
	// Cloudflare. ListCloudflareCredentials with an empty clusterID lists every cluster's.
	ListCloudflareCredentials(ctx context.Context, clusterID string) ([]CloudflareCredential, error)
	GetCloudflareCredential(ctx context.Context, clusterID, id string) (*CloudflareCredential, error)
	PutCloudflareCredential(ctx context.Context, c CloudflareCredential) error
	DeleteCloudflareCredential(ctx context.Context, clusterID, id string) error
	PutCloudflareToken(ctx context.Context, clusterID, credentialID, sealed string) error
	GetCloudflareToken(ctx context.Context, clusterID, credentialID string) (string, error)
	ListCloudflareRoutes(ctx context.Context, clusterID string) ([]CloudflareRoute, error)
	PutCloudflareRoute(ctx context.Context, r CloudflareRoute) error
	DeleteCloudflareRoute(ctx context.Context, clusterID, id string) error
	GetCloudflareWorkloadPref(ctx context.Context, clusterID, workloadID string) (*CloudflareWorkloadPref, error)
	PutCloudflareWorkloadPref(ctx context.Context, p CloudflareWorkloadPref) error
	ListCloudflareConnectors(ctx context.Context, clusterID string) ([]CloudflareConnector, error)
	PutCloudflareConnector(ctx context.Context, c CloudflareConnector) error
	DeleteCloudflareConnector(ctx context.Context, clusterID, id string) error
	ListUptimeEvents(ctx context.Context, monitorID string, limit int) ([]UptimeEvent, error)

	CreateWGPeer(ctx context.Context, p WGPeer) error
	ListWGPeers(ctx context.Context, clusterID string) ([]WGPeer, error)
	GetWGPeer(ctx context.Context, clusterID, id string) (*WGPeer, error)
	UpdateWGPeerObserved(ctx context.Context, p WGPeer) error
	// BindWGPeerNode records which joined node paired a worker peer, once.
	// Later check-ins without the pairing token must come from that node.
	BindWGPeerNode(ctx context.Context, clusterID, peerID, nodeID string) error

	CreateRemoteNode(ctx context.Context, n RemoteNode) error
	ListRemoteNodes(ctx context.Context, clusterID string) ([]RemoteNode, error)
	GetRemoteNode(ctx context.Context, clusterID, id string) (*RemoteNode, error)
	DeleteRemoteNode(ctx context.Context, clusterID, id string) error
	GetRemoteNodeByPeer(ctx context.Context, clusterID, peerID string) (*RemoteNode, error)
	UpdateRemoteNodeSession(ctx context.Context, n RemoteNode) error

	CreateRemoteSession(ctx context.Context, s RemoteSession) error

	CreateNodeGroup(ctx context.Context, g NodeGroup) error
	ListNodeGroups(ctx context.Context, clusterID string) ([]NodeGroup, error)
	GetNodeGroup(ctx context.Context, clusterID, id string) (*NodeGroup, error)
	AddNodeGroupMember(ctx context.Context, clusterID, groupID, nodeID string) error
	ListNodeGroupMembers(ctx context.Context, clusterID, groupID string) ([]string, error)

	SetNodeMaintenance(ctx context.Context, m NodeMaintenance) error
	ClearNodeMaintenance(ctx context.Context, clusterID, nodeID string) error
	GetNodeMaintenance(ctx context.Context, clusterID, nodeID string) (*NodeMaintenance, error)
	ListNodeMaintenance(ctx context.Context, clusterID string) ([]NodeMaintenance, error)

	UpsertWorkloadPlacement(ctx context.Context, p WorkloadPlacement) error
	GetWorkloadPlacement(ctx context.Context, clusterID, workloadID string) (*WorkloadPlacement, error)

	SetWorkloadDesiredNode(ctx context.Context, clusterID, workloadID, destNodeID string) error
	TransferWorkloadOwnership(ctx context.Context, clusterID, workloadID, destNodeID string, expectedEpoch int) (int, error)
	CreateMigrateJob(ctx context.Context, j MigrateJob) error
	GetMigrateJob(ctx context.Context, clusterID, id string) (*MigrateJob, error)
	GetLatestMigrateJob(ctx context.Context, clusterID, workloadID string) (*MigrateJob, error)
	UpdateMigrateJob(ctx context.Context, j MigrateJob) error
	ListMigrateJobs(ctx context.Context, clusterID string, limit int) ([]MigrateJob, error)

	CreatePolicy(ctx context.Context, p Policy) error
	ListPolicies(ctx context.Context, clusterID string) ([]Policy, error)
	GetPolicy(ctx context.Context, clusterID, id string) (*Policy, error)
	CreatePolicyRun(ctx context.Context, r PolicyRun) error
	ListPolicyRuns(ctx context.Context, clusterID string, limit int) ([]PolicyRun, error)

	ListFeatures(ctx context.Context, clusterID string) ([]Feature, error)
	GetFeature(ctx context.Context, clusterID, id string) (*Feature, error)
	UpsertFeature(ctx context.Context, f Feature) error

	UpsertStorePackage(ctx context.Context, p StorePackage) error
	ListStorePackages(ctx context.Context, clusterID string) ([]StorePackage, error)
	GetStorePackage(ctx context.Context, clusterID, id string) (*StorePackage, error)
	GetStorePackageByName(ctx context.Context, clusterID, name, version string) (*StorePackage, error)
	CreateStoreInstallation(ctx context.Context, in StoreInstallation) error
	GetStoreInstallation(ctx context.Context, clusterID, id string) (*StoreInstallation, error)
	ListStoreInstallations(ctx context.Context, clusterID string) ([]StoreInstallation, error)
	UpdateStoreInstallation(ctx context.Context, in StoreInstallation) error

	CreateSigningKey(ctx context.Context, k SigningKey, privateB64 string) error
	GetSigningKey(ctx context.Context, clusterID, id string) (*SigningKey, error)
	GetSigningKeyByName(ctx context.Context, clusterID, name string) (*SigningKey, error)
	ListSigningKeys(ctx context.Context, clusterID string) ([]SigningKey, error)
	RevokeSigningKey(ctx context.Context, clusterID, id string, at time.Time) error
	SigningPrivate(ctx context.Context, clusterID, id string) (string, error)
	CreatePackageSignature(ctx context.Context, s PackageSignature) error
	LatestPackageSignature(ctx context.Context, clusterID, packageID string) (*PackageSignature, error)
	CreateStoreVerification(ctx context.Context, v StoreVerification) error
	LatestStoreVerification(ctx context.Context, clusterID, packageID string) (*StoreVerification, error)
	CreateScanResults(ctx context.Context, rows []ScanResult) error
	ListScanResults(ctx context.Context, clusterID, verificationID string) ([]ScanResult, error)
	GetStorePolicy(ctx context.Context, clusterID string) (*StorePolicy, error)
	SetStorePolicy(ctx context.Context, p StorePolicy) error

	CreateAIProvider(ctx context.Context, p AIProvider, apiKey string) error
	ListAIProviders(ctx context.Context, clusterID string) ([]AIProvider, error)
	GetAIProvider(ctx context.Context, clusterID, id string) (*AIProvider, error)
	AIProviderKey(ctx context.Context, clusterID, id string) (string, error)
	CreateAIProfile(ctx context.Context, p AIProfile) error
	ListAIProfiles(ctx context.Context, clusterID string) ([]AIProfile, error)
	GetAIProfile(ctx context.Context, clusterID, id string) (*AIProfile, error)

	CreateAIPlan(ctx context.Context, p AIPlan, steps []AIPlanStep) error
	GetAIPlan(ctx context.Context, clusterID, id string) (*AIPlan, error)
	ListAIPlans(ctx context.Context, clusterID string, limit int) ([]AIPlan, error)
	UpdateAIPlan(ctx context.Context, p AIPlan) error
	ListAIPlanSteps(ctx context.Context, clusterID, planID string) ([]AIPlanStep, error)
	UpdateAIPlanStep(ctx context.Context, st AIPlanStep) error

	GetLicenseState(ctx context.Context, clusterID string) (*LicenseState, string, error)
	PutLicenseState(ctx context.Context, st LicenseState, key string) error
	ClearLicense(ctx context.Context, clusterID string) error

	CreateMigrationSource(ctx context.Context, src MigrationSource, token, username string, extra []byte) error
	ListMigrationSources(ctx context.Context, clusterID string) ([]MigrationSource, error)
	GetMigrationSource(ctx context.Context, clusterID, id string) (*MigrationSource, string, string, []byte, error)
	DeleteMigrationSource(ctx context.Context, clusterID, id string) error

	CreateMigrationJob(ctx context.Context, j MigrationJob) error
	ListMigrationJobs(ctx context.Context, clusterID string, limit int) ([]MigrationJob, error)
	GetMigrationJob(ctx context.Context, clusterID, id string) (*MigrationJob, error)
	UpdateMigrationJob(ctx context.Context, j MigrationJob) error

	CreateGameServer(ctx context.Context, s GameServer) error
	GetGameServer(ctx context.Context, clusterID, id string) (*GameServer, error)
	ListGameServers(ctx context.Context, clusterID string) ([]GameServer, error)
	// GetGameNodes and PutGameNodes hold per-node game server settings
	// (caps and public address), keyed by node ID.
	GetGameNodes(ctx context.Context, clusterID string) (map[string]GameNode, error)
	PutGameNodes(ctx context.Context, clusterID string, nodes map[string]GameNode) error
	UpdateGameServer(ctx context.Context, s GameServer) error
	DeleteGameServer(ctx context.Context, clusterID, id string) error

	UpsertGameTemplate(ctx context.Context, t GameTemplate) error
	GetGameTemplate(ctx context.Context, clusterID, id string) (*GameTemplate, error)
	ListGameTemplates(ctx context.Context, clusterID string) ([]GameTemplate, error)

	UpsertGameSource(ctx context.Context, s GameSource) error
	ListGameSources(ctx context.Context, clusterID string) ([]GameSource, error)
	DeleteGameSource(ctx context.Context, clusterID, id string) error

	UpsertGameACL(ctx context.Context, a GameACL) error
	ListGameACL(ctx context.Context, serverID string) ([]GameACL, error)
	GetGameACL(ctx context.Context, serverID, userID string) (*GameACL, error)
	DeleteGameACL(ctx context.Context, serverID, userID string) error

	InsertGameEvent(ctx context.Context, e GameEvent) error
	ListGameEvents(ctx context.Context, clusterID, serverID string, limit int) ([]GameEvent, error)

	CreateGameSchedule(ctx context.Context, s GameSchedule) error
	ListGameSchedules(ctx context.Context, serverID string) ([]GameSchedule, error)
	DeleteGameSchedule(ctx context.Context, serverID, id string) error
	UpdateGameSchedule(ctx context.Context, s GameSchedule) error

	CreateGameBackup(ctx context.Context, b GameBackup) error
	ListGameBackups(ctx context.Context, serverID string) ([]GameBackup, error)
	GetGameBackup(ctx context.Context, serverID, id string) (*GameBackup, error)
	DeleteGameBackup(ctx context.Context, serverID, id string) error

	UpsertGameContent(ctx context.Context, c GameContent) error
	ListGameContent(ctx context.Context, serverID string) ([]GameContent, error)
	GetGameContent(ctx context.Context, serverID, id string) (*GameContent, error)
	DeleteGameContent(ctx context.Context, serverID, id string) error

	UpsertGameContentProfile(ctx context.Context, p GameContentProfile) error
	ListGameContentProfiles(ctx context.Context, serverID string) ([]GameContentProfile, error)

	UpsertGameConsoleFav(ctx context.Context, f GameConsoleFav) error
	ListGameConsoleFavs(ctx context.Context, serverID string) ([]GameConsoleFav, error)
	DeleteGameConsoleFav(ctx context.Context, serverID, id string) error

	AppendGameConsoleHist(ctx context.Context, serverID, command string) error
	ListGameConsoleHist(ctx context.Context, serverID string, limit int) ([]string, error)

	GetGameUserPref(ctx context.Context, clusterID, userID, key string) (string, error)
	SetGameUserPref(ctx context.Context, clusterID, userID, key, value string) error

	// Account profile, avatar and IP allowlist (account.go).
	GetAccountProfile(ctx context.Context, userID string) (*AccountProfile, error)
	UpsertAccountProfile(ctx context.Context, p AccountProfile) error
	GetUserAvatar(ctx context.Context, userID string) (*UserAvatar, error)
	SetUserAvatar(ctx context.Context, a UserAvatar) error
	DeleteUserAvatar(ctx context.Context, userID string) error
	RenameUser(ctx context.Context, clusterID, userID, username string) error
	ListTrustedProxies(ctx context.Context, clusterID string) ([]TrustedProxy, error)
	ReplaceTrustedProxies(ctx context.Context, clusterID string, items []TrustedProxy) error

	// IAM settings and notifications (iam_settings.go).
	GetIAMSettings(ctx context.Context, clusterID string) (IAMSettings, error)
	PutIAMSettings(ctx context.Context, s IAMSettings) error
	CreateNotification(ctx context.Context, n Notification) error
	ListNotifications(ctx context.Context, clusterID, userID string, unreadOnly bool, limit int) ([]Notification, error)
	CountUnreadNotifications(ctx context.Context, clusterID, userID string) (int, error)
	// MarkNotificationsRead marks ids read, or every unread one when ids is empty.
	MarkNotificationsRead(ctx context.Context, clusterID, userID string, ids []string, at time.Time) error

	// Appearance and search settings, update notices, rollback window and
	// the search index (ui_settings.go).
	GetUISettings(ctx context.Context, clusterID string) (UISettings, error)
	PutUISettings(ctx context.Context, s UISettings) error
	UpdateNoticeDelivered(ctx context.Context, clusterID, noticeID string) (bool, error)
	MarkUpdateNoticeDelivered(ctx context.Context, clusterID, noticeID string) error
	CheckpointWiped(ctx context.Context, opID string) (*time.Time, error)
	MarkCheckpointWiped(ctx context.Context, opID, by string, at time.Time) error
	ListInstanceTemplates(ctx context.Context, clusterID string) ([]InstanceTemplate, error)
	GetInstanceTemplate(ctx context.Context, clusterID, id string) (*InstanceTemplate, error)
	CreateInstanceTemplate(ctx context.Context, t InstanceTemplate) error
	DeleteInstanceTemplate(ctx context.Context, clusterID, id string) (bool, error)
	UpsertSearchDocs(ctx context.Context, docs []SearchDoc) error
	DeleteStaleSearchDocs(ctx context.Context, clusterID, scope string, kinds []string, before time.Time) error
	DeleteSearchDocs(ctx context.Context, clusterID, scope string) error
	SearchDocs(ctx context.Context, q SearchQuery) ([]SearchDoc, error)
	CountSearchDocs(ctx context.Context, clusterID string) (map[string]int, error)
	CreateSearchJob(ctx context.Context, j SearchJob) error
	UpdateSearchJob(ctx context.Context, j SearchJob) error
	LatestSearchJob(ctx context.Context, clusterID string) (*SearchJob, error)

	AutomationStore
	HostingStore
}

// Cluster is the appliance cluster of one.
type Cluster struct {
	ID               string
	Name             string
	SetupCompletedAt *time.Time
	MFARequired      bool
}

// SetupToken is the hashed one-time claim secret.
type SetupToken struct {
	ClusterID  string
	TokenHash  string
	ConsumedAt *time.Time
}

// User is a local account.
type User struct {
	ID           string
	ClusterID    string
	Username     string
	PasswordHash string
	Kind         string
	DisplayName  string
	CreatedAt    time.Time
	DisabledAt   *time.Time
	MFARequired  bool
	LastLoginAt  *time.Time
}

// Session is a cookie session.
type Session struct {
	ID        string
	ClusterID string
	UserID    string
	TokenHash string
	ExpiresAt time.Time
	RevokedAt *time.Time
	AAL       int
}

// APIToken is a hashed bearer token.
type APIToken struct {
	ID          string
	ClusterID   string
	UserID      string
	Name        string
	TokenHash   string
	Prefix      string
	Permissions []string
	CreatedAt   time.Time
	ExpiresAt   *time.Time
	RevokedAt   *time.Time
	LastUsedAt  *time.Time
}

// Node is a cluster member. ID is identity. Hostname is a locator only.
type Node struct {
	ID           string
	ClusterID    string
	Name         string
	Hostname     string
	Role         string
	HostPlatform json.RawMessage
	RevokedAt    *time.Time
}

// JoinToken is a single-use cluster join secret. The plaintext is never stored.
type JoinToken struct {
	ID             string
	ClusterID      string
	TokenHash      string
	ExpiresAt      time.Time
	ConsumedAt     *time.Time
	ConsumedNodeID string
	CreatedAt      time.Time
}

// ClusterLease is the single Postgres writer lock.
type ClusterLease struct {
	ClusterID string
	HolderID  string
	ExpiresAt time.Time
	Fenced    bool
}

// HardwareInventory is cached observed hardware. Not desired state.
type HardwareInventory struct {
	NodeID     string
	ClusterID  string
	Payload    json.RawMessage
	ObservedAt time.Time
	Stale      bool
}

// NodeObservation records that a scrape completed.
type NodeObservation struct {
	ID         string
	ClusterID  string
	NodeID     string
	Kind       string
	ObservedAt time.Time
	Stale      bool
}

// Operation is a job/task with optional honest progress.
type Operation struct {
	ID             string
	ClusterID      string
	NodeID         string
	Kind           string
	State          string
	IdempotencyKey string
	Progress       *int
	Stage          string
	Message        string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Event is a platform occurrence. It is not an audit event.
type Event struct {
	ID        string
	ClusterID string
	NodeID    string
	Type      string
	Payload   json.RawMessage
	CreatedAt time.Time
}

// AuditEvent is a security audit row.
type AuditEvent struct {
	ID            string
	ClusterID     string
	ActorUserID   string
	ActorUsername string
	Action        string
	Result        string
	RemoteAddr    string
	Detail        json.RawMessage
	CreatedAt     time.Time
}
