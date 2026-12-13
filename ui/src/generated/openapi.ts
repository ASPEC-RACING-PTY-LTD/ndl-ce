/* Generated from api/openapi/nodal.v1.yaml. Do not edit by hand. */

export interface AccountProfile {
  user_id: string;
  username: string;
  display_name: string;
  email: string;
  email_secondary: string;
  email_verified: boolean;
  roles: string[];
  mfa_enabled: boolean;
  created_at?: string;
  last_login_at?: string;
  avatar_updated_at?: string;
  bio?: string;
  avatar_url?: string;
  ip_allowlist: IPAllowlist;
}

export interface AccountProfilePatch {
  display_name?: string;
  email?: string;
  email_secondary?: string;
  bio?: string;
  avatar_url?: string;
  current_password?: string;
}

export interface PasswordChangeRequest {
  current_password: string;
  new_password: string;
  sign_out_others?: boolean;
}

export interface MFADisableRequest {
  password: string;
  code: string;
}

export interface IPAllowEntry {
  cidr: string;
  note?: string;
  added_by?: string;
  added_at?: string;
}

export interface IPAllowlist {
  enabled: boolean;
  entries: IPAllowEntry[];
  current_ip?: string;
  mfa_enabled?: boolean;
  username?: string;
  done?: string[];
  disabled_account?: boolean;
}

export interface IPAllowlistInput {
  enabled: boolean;
  entries: Record<string, unknown>[];
}

export interface ConsoleIPRecoveryRequest {
  username: string;
  add_ip?: string;
  disable_allowlist?: boolean;
  clear_lockout?: boolean;
}

export interface ClientIPInfo {
  ip: string;
  peer: string;
  via_proxy: boolean;
  proxy?: Record<string, unknown>;
}

export interface TrustedProxy {
  id: string;
  cidr: string;
  kind: "cloudflared" | "generic";
  source?: string;
  note?: string;
  enabled: boolean;
}

export interface TrustedProxies {
  detected: TrustedProxy[];
  manual: TrustedProxy[];
  current: Record<string, unknown>;
}

export interface TrustedProxiesInput {
  manual: Record<string, unknown>[];
  detected_off: string[];
}

export interface AutomationProblem {
  path: string;
  message: string;
}

export interface AutomationFlow {
  id: string;
  name: string;
  description?: string;
  enabled?: boolean;
  published_version?: number;
  trigger_kind?: string;
  event_kind?: string;
  draft?: Record<string, unknown>;
  limits?: Record<string, unknown>;
  draft_changed?: boolean;
  dry_run_passed?: boolean;
  destructive?: string[];
  consecutive_failures?: number;
  disabled_reason?: string;
  legacy_policy_id?: string;
  created_by?: string;
  created_at?: string;
  updated_at?: string;
  last_run?: Record<string, unknown>;
  problems?: AutomationProblem[];
  protected_steps?: ProtectedStep[];
  publish_needs_approval?: boolean;
  draft_tainted?: boolean;
  pending_version?: number;
  pending?: AutomationFlowPending;
  last_denied?: AutomationFlowDenied;
  waiting_for_approval?: boolean;
}

export interface AutomationFlowPending {
  version: number;
  requested_by: string;
  created_at: string;
  draft_matches: boolean;
}

export interface AutomationFlowDenied {
  version: number;
  decided_by: string;
  note: string;
}

export interface ProtectedStep {
  node_id: string;
  name: string;
  type: string;
  kind: "harmful" | "security" | "own_api";
  reason: string;
}

export interface Approval {
  flow_id: string;
  flow_name: string;
  version: number;
  status: "pending" | "approved" | "denied" | "superseded";
  hash: string;
  requested_by: string;
  requested_by_id: string;
  note: string;
  created_at: string;
  protected_steps: ProtectedStep[];
  decided_by: string;
  decided_at: string;
  decision_note: string;
  running_version: number;
}

export interface ApprovalDetail {
  flow_id: string;
  flow_name: string;
  version: number;
  status: "pending" | "approved" | "denied" | "superseded";
  hash: string;
  requested_by: string;
  requested_by_id: string;
  note: string;
  created_at: string;
  protected_steps: ProtectedStep[];
  decided_by: string;
  decided_at: string;
  decision_note: string;
  running_version: number;
  definition: Record<string, unknown>;
  base_version: number;
  base_definition: Record<string, unknown>;
  can_decide: boolean;
}

export interface ApprovalList {
  items: Approval[];
  pending: number;
  can_decide: boolean;
  can_manage_access: boolean;
}

export interface ApprovalDecisionRequest {
  note?: string;
}

export interface AutomationCreators {
  min_role: string;
  roles: string[];
  locked: boolean;
  admins_may_edit: boolean;
  can_edit: boolean;
  i_may_create: boolean;
}

export interface AutomationCreatorsRequest {
  min_role?: string;
  roles?: string[];
  admins_may_edit?: boolean;
}

export interface ApprovalsAccessRequest {
  access: Record<string, unknown>;
}

export interface IAMSettings {
  root: Record<string, unknown>;
  automation_creators: AutomationCreators;
  approvals_access?: Record<string, unknown>;
}

export interface ConsoleSetRootRequest {
  username: string;
}

export interface ConsoleSetRootResponse {
  root: string;
}

export interface Notification {
  id: string;
  kind: string;
  title: string;
  body: string;
  link: string;
  created_at: string;
  read: boolean;
  read_at: string;
  subject_id?: string;
  approval?: string;
}

export interface NotificationList {
  items: Notification[];
  unread: number;
}

export interface SearchResult {
  kind: string;
  id: string;
  title: string;
  subtitle?: string;
  link: string;
  status?: string;
  node_id?: string;
}

export interface SearchFilter {
  id: string;
  label: string;
  kinds: string[];
  status?: string;
  query?: string;
}

export interface SearchResults {
  items: SearchResult[];
  counts: Record<string, unknown>;
  filters: SearchFilter[];
}

export interface DeepSearchSettings {
  files: boolean;
  host_files: boolean;
  roots: string[];
  exclude: string[];
  max_depth: number;
  max_files: number;
}

export interface SearchSettings {
  deep: DeepSearchSettings;
  filters: SearchFilter[];
  hidden_kinds?: string[];
}

export interface SearchKind {
  id: string;
  label: string;
}

export interface SearchJob {
  id: string;
  status: "running" | "done" | "failed" | "canceled";
  done: number;
  total: number;
  percent?: number;
  eta_seconds?: number;
  error?: string;
  started_by?: string;
  started_at?: string;
  updated_at?: string;
  finished_at?: string;
}

export interface SearchSettingsView {
  settings: SearchSettings;
  kinds: SearchKind[];
  primary_count: number;
  deep_count: number;
  job?: SearchJob;
  can_index_host: boolean;
  primary_refreshed_at?: string;
}

export interface Appearance {
  theme?: Record<string, unknown>;
  role_themes?: Record<string, unknown>;
  group_themes?: Record<string, unknown>;
  nav_layout?: "modern" | "classic";
  instance_layout?: "instance" | "classic";
  profile_limit?: number;
  can_set_profile_limit?: boolean;
}

export interface AgentTunnel {
  address?: string;
  hostname?: string;
  tunnel_id?: string;
  tunnel_name?: string;
  dns_action?: string;
  warnings?: string[];
  install_command?: string;
  expires_at?: string;
}

export interface NodeNicknames {
  nicknames?: Record<string, unknown>;
  can_edit?: boolean;
}

export interface NodeNicknameBody {
  node_id?: string;
  nickname?: string;
}

export interface MyAppearance {
  theme?: Record<string, unknown>;
  theme_source?: string;
  nav_layout: "modern" | "classic";
  instance_layout: "instance" | "classic";
  profile_limit: number;
  can_manage: boolean;
}

export interface InstanceTemplate {
  id: string;
  kind: string;
  name: string;
  description?: string;
  spec: Record<string, unknown>;
  source_workload_id?: string;
  created_by?: string;
  created_at?: string;
}

export interface InstanceTemplateList {
  items: InstanceTemplate[];
}

export interface InstanceTemplateCreate {
  kind?: string;
  name?: string;
  description?: string;
  spec?: Record<string, unknown>;
  workload_id?: string;
}

export interface PublicProfile {
  user_id: string;
  username: string;
  display_name: string;
  bio: string;
  avatar_url?: string;
  avatar_updated_at?: string;
  roles: string[];
  disabled?: boolean;
  created_at?: string;
}

export interface UpdateImpactNotice {
  id: string;
  audience: string;
  text: string;
  applies: boolean;
  detail?: string;
  version?: string;
}

export interface BulkComponentsRequest {
  workload_ids?: string[];
  extras: string[];
}

export interface BulkComponentsSkip {
  id: string;
  name: string;
  reason: string;
}

export interface BulkComponentsResult {
  started: string[];
  skipped: BulkComponentsSkip[];
  extras: string[];
}

export interface NotificationUnread {
  unread: number;
}

export interface NotificationReadRequest {
  ids?: string[];
}

export interface AutomationFlowList {
  items: AutomationFlow[];
}

export interface AutomationFlowRequest {
  name?: string;
  description?: string;
  definition?: Record<string, unknown>;
  limits?: Record<string, unknown>;
  template?: string;
  inputs?: Record<string, unknown>;
  payload?: Record<string, unknown>;
}

export interface AutomationPublishRequest {
  note?: string;
  skip_dry_run_reason?: string;
}

export interface AutomationDryRunRequest {
  published?: boolean;
  payload?: Record<string, unknown>;
  inputs?: Record<string, unknown>;
  sample?: string;
}

export interface AutomationValidation {
  ok: boolean;
  problems: AutomationProblem[];
  destructive?: string[];
}

export interface AutomationRun {
  id: string;
  flow_id?: string;
  flow_name?: string;
  version?: number;
  mode?: string;
  status: string;
  trigger_kind?: string;
  trigger_payload?: Record<string, unknown>;
  inputs?: Record<string, unknown>;
  idempotency_key?: string;
  correlation_id?: string;
  caused_by_run?: string;
  chain_depth?: number;
  retry_of?: string;
  started_by?: string;
  error?: string;
  wake_at?: string;
  started_at?: string;
  finished_at?: string;
  created_at?: string;
  report?: Record<string, unknown>;
  steps?: number;
  pending_approvals?: Record<string, unknown>[];
  definition?: Record<string, unknown>;
}

export interface AutomationRunList {
  items: AutomationRun[];
}

export interface AutomationRunStart {
  run: AutomationRun;
  existing?: boolean;
}

export interface AutomationDryRunResult {
  run: AutomationRun;
  flow?: AutomationFlow;
}

export interface AutomationApproveRequest {
  node_id?: string;
  approved: boolean;
  note?: string;
}

export interface AutomationItems {
  items: Record<string, unknown>[];
}

export interface AutomationVersionList {
  items: Record<string, unknown>[];
}

export interface AutomationWebhook {
  exists: boolean;
  path_prefix?: string;
  rotated_at?: string;
  deliveries?: Record<string, unknown>[];
}

export interface AutomationWebhookSecret {
  path: string;
  token: string;
  secret: string;
  secret_header?: string;
}

export interface AutomationConnection {
  id: string;
  name: string;
  kind: string;
  config?: Record<string, unknown>;
  secret_fields?: string[];
  created_by?: string;
  created_at?: string;
  updated_at?: string;
}

export interface AutomationConnectionList {
  items: AutomationConnection[];
}

export interface AutomationConnectionRequest {
  name?: string;
  kind?: string;
  config?: Record<string, unknown>;
  secret?: Record<string, unknown>;
}

export interface AutomationConnectionTest {
  ok: boolean;
  status?: number;
  error?: string;
  message?: string;
}

export interface AutomationCatalogue {
  items: Record<string, unknown>[];
  events?: Record<string, unknown>[];
  triggers?: Record<string, unknown>[];
  schedule_presets?: string[];
  condition_ops?: string[];
  limits?: Record<string, unknown>;
  fixed_limits?: Record<string, unknown>;
}

export interface AutomationHookResult {
  run_id?: string;
  status?: string;
  existing?: boolean;
}

export interface DeployCommand {
  run: string;
  continue_on_error?: boolean;
}

export interface DeployProjectConfig {
  commands: DeployCommand[];
  run_as?: string;
  timeout_sec?: number;
  provider?: "auto" | "codehold" | "github" | "git";
  remote?: string;
  branch?: string;
  fallback_remote?: string;
  detect?: boolean;
  detect_interval_sec?: number;
  auto_deploy?: boolean;
  auto_window?: string;
  deploy_during_backup?: boolean;
  webhook?: boolean;
  notify_events?: string[];
  notify_channels?: string[];
  env_keys?: string[];
}

export interface DeployProjectState {
  checked_at?: string;
  check_error?: string;
  check_note?: string;
  provider?: string;
  remote?: string;
  remote_url?: string;
  repo?: string;
  branch?: string;
  local_commit?: string;
  remote_commit?: string;
  behind?: number;
  ahead?: number;
  dirty?: boolean;
  due?: boolean;
  due_since?: string;
  remote_subject?: string;
  remote_author?: string;
  next_check_at?: string;
  last_deploy_id?: string;
  last_deploy_status?: string;
  last_deploy_at?: string;
  last_success_at?: string;
}

export interface DeployStep {
  command: string;
  started_at?: string;
  finished_at?: string;
  exit_code?: number;
  continue_on_error?: boolean;
}

export interface Deployment {
  id: string;
  project_id: string;
  project_name?: string;
  workload_id?: string;
  workload_name?: string;
  batch_id?: string;
  status: "queued" | "waiting" | "starting" | "running" | "succeeded" | "failed" | "cancelled" | "timed-out" | "interrupted";
  trigger: string;
  actor?: string;
  queued_at?: string;
  started_at?: string;
  finished_at?: string;
  duration_sec?: number;
  working_dir?: string;
  run_as?: string;
  commands?: DeployCommand[];
  commit_before?: string;
  commit_after?: string;
  exit_code?: number;
  failed_step?: number;
  error?: string;
  waiting_for?: string;
  force?: boolean;
  log_bytes?: number;
  log_gone?: boolean;
  steps: DeployStep[];
  step_count: number;
  current_step: number;
  health?: string[];
  cancel_requested?: boolean;
}

export interface DeployProject {
  id: string;
  workload_id: string;
  workload_name?: string;
  workload_status?: string;
  workload_missing?: boolean;
  name: string;
  working_dir: string;
  config: DeployProjectConfig;
  state: DeployProjectState;
  active_deployment?: Deployment;
  estimate_sec?: number;
  webhook_path?: string;
  created_at?: string;
  updated_at?: string;
}

export interface DeployDiscovered {
  workload_id: string;
  workload_name?: string;
  name: string;
  working_dir: string;
  services?: number;
  running?: number;
}

export interface DeploySettings {
  max_concurrent?: number;
  per_container?: number;
  log_dir?: string;
  retention_days?: number;
  keep_per_project?: number;
  max_log_gb?: number;
  default_commands?: DeployCommand[];
  detect_interval_sec?: number;
  default_timeout_sec?: number;
  notify_events?: string[];
  updated_at?: string;
}

export interface DeployProjectList {
  projects: DeployProject[];
  discovered: DeployDiscovered[];
  settings: DeploySettings;
  running?: number;
  queued?: number;
  can_configure?: boolean;
  can_deploy?: boolean;
}

export interface DeployProjectInput {
  workload_id?: string;
  working_dir?: string;
  name?: string;
  config?: DeployProjectConfig;
  env?: Record<string, unknown>;
  env_remove?: string[];
}

export interface DeployBulkSkip {
  id: string;
  name?: string;
  reason: string;
}

export interface DeployBulkResult {
  batch_id?: string;
  queued: Deployment[];
  skipped: DeployBulkSkip[];
}

export interface DeployWebhook {
  enabled: boolean;
  secret?: string;
  path: string;
}

export interface DeploymentList {
  deployments: Deployment[];
}

export interface DeploymentLog {
  data: string;
  offset: number;
  next: number;
  size: number;
  done: boolean;
  gone?: boolean;
  error?: string;
}

export interface OpsJob {
  id?: string;
  kind?: string;
  name?: string;
  status?: string;
  started_by?: string;
  started_at?: string;
  finished_at?: string;
  failed?: number;
  valid?: boolean;
  lines?: Record<string, unknown>[];
}

export interface SavedScriptIn {
  kind?: "docker" | "uptime";
  name: string;
  body: string;
}

export interface UptimeMonitorIn {
  name: string;
  target: string;
  expect_status?: string;
  keyword?: string;
  containers?: Record<string, unknown>[];
  auto_restart?: boolean;
  enabled?: boolean;
}

export interface DockerTunnel {
  machine_id?: string;
  machine_name?: string;
  unit?: string;
  active?: boolean;
  state?: string;
  sub_state?: string;
  remote_managed?: boolean;
  config_path?: string;
  ingress_source?: string;
  error_count?: number;
  current_errors?: number;
  last_error_at?: string;
  health?: string;
  reason?: string;
  ingress?: Record<string, unknown>[];
  errors?: Record<string, unknown>[];
  links?: Record<string, unknown>[];
}

export interface DockerPref {
  machine_id?: string;
  scope?: string;
  name?: string;
  ignored?: boolean;
  note?: string;
  updated_by?: string;
  updated_at?: string;
}

export interface DockerPruneStatus {
  enabled: boolean;
  run_at: string;
  timezone: string;
  next_run_at: string;
  running: boolean;
  last_run_at?: string;
  last_result?: DockerPruneRun;
}

export interface DockerPruneRun {
  started_at?: string;
  finished_at?: string;
  trigger?: "schedule" | "manual";
  machines?: DockerPruneMachine[];
  images_deleted?: number;
  bytes_freed?: number;
  failed?: number;
}

export interface DockerPruneMachine {
  id?: string;
  name?: string;
  images_deleted?: number;
  bytes_freed?: number;
  error?: string;
}

export interface CloudflareR2Account {
  account_id: string;
  account_name: string;
  buckets: CloudflareR2Bucket[];
  error?: string;
}

export interface CloudflareR2Bucket {
  name: string;
  creation_date?: string;
  location?: string;
  storage_class?: string;
}

export interface HealthResponse {
  status: "ok" | "starting";
  service: "ndl-control";
  setup_open?: boolean;
  tls_enabled?: boolean;
}

export interface SetupStatusResponse {
  open: boolean;
}

export interface SetupClaimRequest {
  token: string;
  username: string;
  password: string;
}

export interface LoginRequest {
  username: string;
  password: string;
}

export interface MeResponse {
  user_id: string;
  username: string;
  roles: string[];
  edition: string;
  cluster_id?: string;
  grants?: string[];
  display_name?: string;
  avatar_updated_at?: string;
  aal?: number;
  mfa_enabled?: boolean;
  mfa_enforced?: boolean;
  mfa_enrollment_required?: boolean;
  kind?: "person" | "service";
  ux_level: "guided" | "advanced" | "expert";
  expert_ack: boolean;
  expert_ack_at?: string;
  workload_sort?: string;
  workload_order?: string[];
  ui_prefs?: Record<string, unknown>;
  item_access?: Record<string, unknown>;
  item_grants?: ItemGrant[];
}

export interface ItemGrant {
  kind: "workload" | "gameserver" | "docker" | "node";
  id: string;
  permissions: string[];
}

export interface ResourceGrant {
  id: string;
  subject_kind: "user" | "group" | "role";
  subject_id: string;
  subject_name?: string;
  resource_kind: "cluster" | "workload" | "gameserver" | "docker" | "node";
  resource_id: string;
  permissions: string[];
  created_by?: string;
  created_at?: string;
}

export interface ResourceAccess {
  grants: ResourceGrant[];
  suggested: Record<string, unknown>;
  permissions: string[];
}

export interface ResourceGrantBody {
  id?: string;
  subject_kind: "user" | "group" | "role";
  subject_id: string;
  resource_kind: "cluster" | "workload" | "gameserver" | "docker" | "node";
  resource_id: string;
  permissions: string[];
}

export interface MePatchRequest {
  ux_level?: "guided" | "advanced" | "expert";
  expert_ack?: boolean;
  workload_sort?: "" | "name" | "custom";
  workload_order?: string[];
  ui_prefs?: Record<string, unknown>;
}

export interface MFAChallengeResponse {
  mfa_required: true;
  mfa_challenge_id: string;
  mfa_token: string;
}

export interface CreateTokenRequest {
  name: string;
  permissions?: string[];
  preset?: "readonly-debug" | "full-audit";
  ttl_hours?: number;
}

export interface CreateTokenResponse {
  id: string;
  prefix: string;
  token: string;
  name?: string;
  permissions?: string[];
  expires_at?: string;
  preset?: string;
}

export interface TokenListResponse {
  items: TokenListItem[];
}

export interface TokenListItem {
  id: string;
  name: string;
  prefix: string;
  user_id: string;
  username?: string;
  user_kind?: string;
  permissions?: string[];
  created_at?: string;
  expires_at?: string;
  expired?: boolean;
  revoked_at?: string;
  last_used_at?: string;
  disabled: boolean;
}

export interface RevokeTokenRequest {
  id: string;
}

export interface ServicePrincipalReference {
  kind: "token" | "group" | "role";
  id: string;
  label: string;
  blocking: boolean;
}

export interface ServicePrincipalReferences {
  id?: string;
  name?: string;
  error?: string;
  references: ServicePrincipalReference[];
  can_force: boolean;
}

export interface ErrorResponse {
  error: string;
}

export interface IdentityCompletionRefusal {
  error: string;
  status: "not_implemented" | "not_configured" | "unsupported";
}

export interface NodeListResponse {
  items: NodeSummary[];
}

export interface ProvisionRequest {
  kind: "game" | "container";
  name?: string;
  template_id?: string;
  image_pin?: string;
  cpus?: number;
  memory_mb?: number;
  disk_gb?: number;
  env?: Record<string, unknown>;
  pool_id?: string;
  network_id?: string;
  labels?: Record<string, unknown>;
  start?: boolean;
}

export interface ProvisionedService {
  external_id?: string;
  kind?: string;
  resource_id?: string;
  template?: string;
  state?: "provisioning" | "active" | "stopped" | "suspended" | "failed";
  detail?: string;
  error?: string;
  error_detail?: string;
  desired_power?: string;
  suspended?: boolean;
  ipv4?: string;
  labels?: Record<string, unknown>;
}

export interface NodeSummary {
  local?: boolean;
  id: string;
  name: string;
  status: string;
  support_tier?: string;
  host_platform?: string;
  role?: string;
  hostname?: string;
  revoked?: boolean;
  stale?: boolean;
  observed_at?: string;
  host_os?: string;
  host_id?: string;
  host_version_id?: string;
  cpu_model?: string;
  cpu_sockets?: number;
  cpu_cores?: number;
  cpu_threads?: number;
  memory_bytes?: number;
  disk_count?: number;
  disk_bytes?: number;
  nic_count?: number;
  gpu_count?: number;
  gpu_present?: boolean;
}

export interface HardwareResponse {
  node_id?: string;
  observed_at?: string;
  stale?: boolean;
  status: string;
  message?: string;
  inventory?: Record<string, unknown>;
}

export interface CapabilitiesResponse {
  node_id?: string;
  stale?: boolean;
  capabilities: Capability[];
}

export interface Capability {
  id: string;
  status: string;
  detail?: string;
}

export interface MetricsResponse {
  status: string;
  series: MetricSeries[];
}

export interface MetricSeries {
  name: string;
  status: string;
  unit?: string;
  points: MetricPoint[];
}

export interface MetricPoint {
  time: string;
  value: number;
}

export interface TaskListResponse {
  items: TaskItem[];
}

export interface TaskItem {
  id: string;
  kind: string;
  state: string;
  stage?: string;
  message?: string;
  progress?: number;
  created_at?: string;
  updated_at?: string;
}

export interface EventListResponse {
  items: EventItem[];
}

export interface EventItem {
  id: string;
  type: string;
  node_id?: string;
  payload?: Record<string, unknown>;
  created_at: string;
}

export interface StoragePoolListResponse {
  items: StoragePool[];
  default_path?: string;
}

export interface StoragePool {
  id: string;
  name: string;
  backend_type: string;
  status: string;
  locator?: string;
  reason?: string;
  warnings?: string[];
  warning_text?: string[];
  usable_bytes?: number;
  allocated_bytes?: number;
  provisioned_bytes?: number;
  total_bytes?: number;
  metadata_percent?: number;
}

export interface CreateStoragePoolRequest {
  name?: string;
  path?: string;
  create?: boolean;
  backend_type?: string;
}

export interface StorageVolumeListResponse {
  items: StorageVolume[];
}

export interface StorageVolume {
  id: string;
  pool_id: string;
  class: string;
  backend_ref?: string;
  size_bytes?: number;
}

export interface CreateStorageVolumeRequest {
  pool_id: string;
  class: string;
  size_bytes: number;
  format?: string;
}

export interface StorageImageListResponse {
  items: StorageImage[];
}

export interface StorageImage {
  id: string;
  kind: string;
  display_name?: string;
  checksum_sha256?: string;
  size_bytes?: number;
}

export interface StorageImageUploadRequest {
  pool_id?: string;
  kind?: string;
  filename?: string;
  file?: string;
}

export interface NetworkListResponse {
  items: Network[];
  first_run?: boolean;
  nics?: Record<string, unknown>[];
  vlans?: NetworkVLAN[];
  bonds?: NetworkBond[];
  policies?: NetworkPolicy[];
  overlays?: NetworkOverlay[];
}

export interface NetworkVLAN {
  id?: string;
  network_id?: string;
  name?: string;
  vlan_id?: number;
  parent_ifname?: string;
  access_ifname?: string;
  mode?: string;
  locator?: string;
  status?: string;
  reason?: string;
}

export interface NetworkBond {
  id?: string;
  name?: string;
  mode?: string;
  members?: string[];
  locator?: string;
  status?: string;
  reason?: string;
}

export interface NetworkPolicy {
  id?: string;
  name?: string;
  action?: string;
  src_workload_id?: string;
  dst_workload_id?: string;
  src_mac?: string;
  dst_mac?: string;
  status?: string;
  reason?: string;
}

export interface NetworkOverlay {
  id?: string;
  name?: string;
  vni?: number;
  locator?: string;
  status?: string;
  reason?: string;
}

export interface VLANCreateRequest {
  name?: string;
  network_id?: string;
  vlan_id: number;
  parent_ifname?: string;
  access_ifname?: string;
  mode?: string;
  confirm_ifname?: string;
}

export interface BondCreateRequest {
  name: string;
  mode?: string;
  members: string[];
  confirm_ifname?: string;
}

export interface PolicyCreateRequest {
  name: string;
  action?: string;
  src_workload_id: string;
  dst_workload_id: string;
}

export interface OverlayCreateRequest {
  name?: string;
  vni: number;
}

export interface WGPeer {
  id?: string;
  name?: string;
  role?: string;
  public_key?: string;
  listen_port?: number;
  address_cidr?: string;
  endpoint?: string;
  allowed_ips?: string;
  persistent_keepalive?: number;
  locator?: string;
  status?: string;
  reason?: string;
  last_handshake_unix?: number;
}

export interface WGStatusResponse {
  items: WGPeer[];
  nodes?: NodeSummary[];
  join?: string;
}

export interface WGPeerCreateRequest {
  name: string;
  endpoint?: string;
  local_address?: string;
  worker_address?: string;
  listen_port?: number;
}

export interface WGPeerCreateResponse {
  id: string;
  name?: string;
  role?: string;
  local?: WGPeer;
  worker?: WGPeer;
  worker_private_key?: string;
  pairing_token?: string;
  warning?: string;
}

export interface ClusterInventoryResponse {
  id: string;
  name?: string;
  nodes: NodeSummary[];
  writer?: boolean;
  lease_holder?: string;
  lease_expires_at?: string;
}

export interface HAStatus {
  mode: "single-writer";
  writer: boolean;
  replica_status: "not_configured" | "unavailable";
  replica_endpoint?: string;
  fencing_mode: "operator";
  fencing_reason?: string;
  multi_master: boolean;
  reason?: string;
  fenced_holder?: string;
  fenced_at?: string;
  promoted_holder?: string;
  promoted_at?: string;
  lease_holder?: string;
  lease_expires_at?: string;
  lease_fenced?: boolean;
}

export interface ConfigureHAReplicaRequest {
  endpoint?: string;
  dsn?: string;
}

export interface RollingStep {
  id?: string;
  node_id: string;
  name?: string;
  ordinal: number;
  action: "drain" | "update";
  status?: string;
  reason?: string;
  update_operation_id?: string;
}

export interface RollingPlan {
  id: string;
  status: string;
  reason?: string;
  created_at?: string;
  finished_at?: string;
  steps: RollingStep[];
}

export interface RollingUpdatePreview {
  preview: RollingStep[];
  note?: string;
  plan?: RollingPlan;
}

export interface Feature {
  id: "vm" | "ct" | "oci" | "docker" | "gameservers" | "cloudflare" | "caddy" | "nginx" | "codehold" | "gpu" | "k8s" | "distributed_storage" | "ai" | "automation" | "ddos" | "hosting";
  title: string;
  enabled: boolean;
  installed?: boolean;
  core: boolean;
  package?: string;
  package_status: "not_configured" | "unavailable" | "installed" | "removed";
  runtime_status: "not_started" | "installed" | "running";
  starts_runtime: boolean;
  kubelet_started: boolean;
  workload_count: number;
  tiny_node?: boolean;
  confirm?: string;
  reason?: string;
  software_only?: boolean;
}

export interface FeatureList {
  items: Feature[];
  base_install: "light";
  gpu_optional: boolean;
  reason?: string;
}

export interface DockerInventory {
  observed_at?: string;
  summary: DockerSummary;
  machines: DockerMachine[];
  projects: DockerProject[];
  containers: DockerContainer[];
}

export interface DockerSummary {
  machines: number;
  projects: number;
  containers: number;
  running: number;
  stopped: number;
  healthy: number;
  degraded: number;
  critical: number;
  daemons_down: number;
  update_failed: number;
}

export interface DockerMachine {
  id: string;
  name: string;
  kind: string;
  ipv4?: string;
  socket?: string;
  daemon_ok: boolean;
  daemon_error?: string;
  docker_version?: string;
  health: string;
  health_reason?: string;
  project_count?: number;
  container_count?: number;
  projects?: DockerProject[];
}

export interface DockerProject {
  id: string;
  machine_id: string;
  machine_name?: string;
  name: string;
  working_dir?: string;
  config_files?: string;
  standalone?: boolean;
  health: string;
  health_reason?: string;
  status_label: string;
  service_count?: number;
  running?: number;
  stopped?: number;
  update_failed?: boolean;
  containers?: DockerContainer[];
}

export interface DockerContainer {
  id: string;
  machine_id: string;
  machine_name?: string;
  machine_kind?: string;
  machine_ip?: string;
  container_id: string;
  name: string;
  project_id?: string;
  project?: string;
  service?: string;
  working_dir?: string;
  config_files?: string;
  image?: string;
  image_id?: string;
  state: string;
  status?: string;
  health: string;
  health_reason?: string;
  healthcheck?: string;
  status_label: string;
  exit_code?: number;
  oom_killed?: boolean;
  restarting?: boolean;
  dead?: boolean;
  restart_count?: number;
  restart_loop?: boolean;
  update_failed?: boolean;
  update_error?: string;
  error?: string;
  created_at?: string;
  started_at?: string;
  finished_at?: string;
  uptime?: string;
  ports?: DockerPort[];
  mounts?: DockerMount[];
  networks?: string[];
  cpu_percent?: number;
  memory_bytes?: number;
  memory_limit?: number;
  pids?: number;
  recent_events?: DockerEvent[];
  problems?: DockerProblem[];
}

export interface DockerPort {
  ip?: string;
  private_port: number;
  public_port?: number;
  type?: string;
}

export interface DockerMount {
  type: string;
  name?: string;
  source?: string;
  destination: string;
  rw: boolean;
  mode?: string;
}

export interface DockerEvent {
  time: string;
  type: string;
  action: string;
  status?: string;
  actor?: string;
  message: string;
  severe?: boolean;
}

export interface DockerProblem {
  kind: string;
  level: string;
  message: string;
}

export interface DockerLogs {
  logs: string;
}

export interface DockerActionRequest {
  action: "start" | "stop" | "restart" | "pull" | "recreate" | "update" | "remove";
}

export interface DockerActionResult {
  ok: boolean;
  message?: string;
  logs?: string;
}

export interface KubernetesStatus {
  enabled: boolean;
  kubelet_started: boolean;
  kube_process: boolean;
  state?: "absent" | "detected";
  package_status?: string;
  runtime_status?: string;
  reason?: string;
  vm_requires_k8s: boolean;
  ct_requires_k8s: boolean;
}

export interface StoreApp {
  id: string;
  name: string;
  version: string;
  class: "community" | "verified" | "official";
  title?: string;
  summary?: string;
  unsigned?: boolean;
  warning?: string;
  gpu_optional?: boolean;
  deployment_kind?: string;
  image?: string;
  signed?: boolean;
  payload_sha256?: string;
  key_id?: string;
  trust_class?: string;
  verify_status?: string;
  verify_reason?: string;
  hooks?: Record<string, unknown>;
  ai_actions?: Record<string, unknown>[];
}

export interface StoreAppList {
  items: StoreApp[];
}

export interface StoreImportRequest {
  manifest: string;
}

export interface StoreInstallRequest {
  name?: string;
  pool_id?: string;
  network_id?: string;
  node_id?: string;
  cpus?: number;
  memory_bytes?: number;
  gpu_id?: string;
}

export interface StoreInstallation {
  id: string;
  package_id: string;
  status: "queued" | "running" | "installed" | "failed" | "rolled_back";
  stack_id?: string;
  workload_id?: string;
  kubelet_started?: boolean;
  reason?: string;
  warning?: string;
  node_id?: string;
  finished_at?: string;
  name?: string;
  class?: string;
}

export interface StoreInstallationList {
  items: StoreInstallation[];
}

export interface StoreSignRequest {
  key_id: string;
}

export interface StoreSignature {
  id: string;
  package_id: string;
  key_id: string;
  algorithm: string;
  payload_sha256: string;
}

export interface StoreScanCheck {
  kind: string;
  status: "pass" | "fail" | "warn" | "unavailable";
  detail: string;
}

export interface StoreVerifyResult {
  id: string;
  package_id: string;
  status: "pass" | "fail";
  reason?: string;
  trust_class?: string;
  key_id?: string;
  kubelet_started?: boolean;
  checks?: StoreScanCheck[];
}

export interface StoreScanList {
  items: StoreScanCheck[];
  status?: string;
  reason?: string;
  trust_class?: string;
  verification_id?: string;
}

export interface StoreCreateKeyRequest {
  name: string;
  class?: "verified" | "official";
}

export interface StoreSigningKey {
  id: string;
  name: string;
  class: string;
  status: "active" | "revoked";
  public_key: string;
  revoked_at?: string;
}

export interface StoreSigningKeyList {
  items: StoreSigningKey[];
}

export interface StorePolicy {
  install_policy: "community-allowed" | "verified-only";
}

export interface JoinTokenCreateRequest {
  ttl_seconds?: number;
}

export interface JoinTokenCreateResponse {
  id: string;
  token: string;
  expires_at: string;
  join_url?: string;
  control_fingerprint?: string;
  agent_port?: string;
  access_client_id?: string;
  access_client_secret?: string;
  warning?: string;
}

export interface ClusterJoinRequest {
  token: string;
  hostname: string;
  host_platform?: Record<string, unknown>;
  listen_addr?: string;
}

export interface ClusterJoinResponse {
  id: string;
  cluster_id: string;
  name?: string;
  hostname?: string;
  role: string;
  token_id?: string;
  ca_cert?: string;
  node_cert?: string;
  node_key?: string;
  listen_addr?: string;
  warning?: string;
}

export interface ClusterJoinSettings {
  join_url: string;
  access_client_id: string;
  access_secret_set: boolean;
}

export interface ClusterJoinSettingsUpdate {
  join_url?: string;
  access_client_id?: string;
  access_client_secret?: string;
  clear_access?: boolean;
}

export interface GameServerSettings {
  curseforge_key_set: boolean;
}

export interface GameServerSettingsUpdate {
  curseforge_key?: string;
  clear_curseforge?: boolean;
}

export interface WorkerLinkCheck {
  reachable: boolean;
  listen_addr: string;
  agent_version?: string;
  error?: string;
  checked_at: string;
}

export interface ClusterNodeRevokeResponse {
  id: string;
  revoked: boolean;
}

export interface PlacementPreviewRequest {
  placement?: string;
  node_id?: string;
  require_gpu?: boolean;
}

export interface PlacementPreviewResponse {
  node_id: string;
  name?: string;
  role?: string;
  apply_local?: boolean;
}

export interface NodeGroupListResponse {
  items: NodeGroup[];
}

export interface NodeGroupCreateRequest {
  name: string;
  node_ids?: string[];
}

export interface NodeGroup {
  id: string;
  name: string;
  members?: string[];
}

export interface NodeMaintainResponse {
  id: string;
  maintenance?: boolean;
  warning?: string;
}

export interface NodeMaintainExitResponse {
  id: string;
  maintenance?: boolean;
}

export interface OpenClusterSessionRequest {
  peer_id: string;
  node_id?: string;
  cluster_id?: string;
  listen_addr?: string;
  wg_public_key?: string;
  handshake_unix?: number;
  pairing_token?: string;
}

export interface OpenClusterSessionResponse {
  session_id?: string;
  accepted?: boolean;
  node_id?: string;
  status?: string;
  reason?: string;
}

export interface Network {
  id: string;
  name: string;
  kind: string;
  status: string;
  danger?: string;
  bridge_name?: string;
  dhcp?: boolean;
}

export interface CreateNetworkRequest {
  name?: string;
  kind?: string;
  ipv4_cidr?: string;
  uplink_ifname?: string;
  confirm_ifname?: string;
  dry_run?: boolean;
}

export interface ApplyNetworkRequest {
  confirm_ifname?: string;
  uplink_ifname?: string;
  dry_run?: boolean;
}

export interface NetworkPreview {
  danger?: string;
  requires_confirm?: boolean;
  typed_ifname?: string;
  dry_run?: boolean;
}

export interface ConfirmationRequired {
  error: string;
  code?: string;
  danger?: string;
  typed_ifname?: string;
  confirm_token?: string;
  message?: string;
}

export interface ReservationListResponse {
  items: Reservation[];
}

export interface Reservation {
  id: string;
  mac: string;
  ipv4: string;
  hostname?: string;
}

export interface CreateReservationRequest {
  mac: string;
  ipv4: string;
  hostname?: string;
}

export interface WorkloadListResponse {
  items: Workload[];
  image_pins?: string[];
}

export interface WorkloadExtraListResponse {
  items: WorkloadExtra[];
}

export interface CodeholdCLISettings {
  url?: string;
  auto_install?: boolean;
  concurrency?: number;
  timeout_seconds?: number;
}

export interface CodeholdCLIRolloutRequest {
  dry_run?: boolean;
  update?: boolean;
  include_stopped?: boolean;
  concurrency?: number;
  timeout_seconds?: number;
  workload_ids?: string[];
}

export interface WorkloadExtra {
  id: string;
  name: string;
  description?: string;
  category?: string;
  requires?: string[];
  needs_nesting?: boolean;
  available: boolean;
  unavailable_reason?: string;
  download?: boolean;
  baseline?: boolean;
  default?: boolean;
}

export interface SetupWorkloadExtrasRequest {
  extras?: string[];
}

export interface Workload {
  id: string;
  name: string;
  kind: string;
  status: string;
  reason?: string;
  desired_power?: string;
  image_pin?: string;
  image_verified?: boolean;
  cpus?: number;
  memory_bytes?: number;
  disk_bytes?: number;
  mac?: string;
  privileged?: boolean;
  pid?: number;
  unit_active?: boolean;
  migrate_ready?: boolean;
  ipv4?: string;
  autostart?: boolean;
  pending_restart?: boolean;
  firmware?: string;
  physical_disks?: PhysicalDiskAssignment[];
  spec?: Record<string, unknown>;
  health?: Record<string, unknown>;
  unit?: string;
}

export interface CreateWorkloadRequest {
  name: string;
  extras?: string[];
  codehold_cli?: boolean;
  kind?: string;
  image_pin?: string;
  cpus?: number;
  memory_bytes?: number;
  disk_bytes?: number;
  mac?: string;
  pool_id?: string;
  network_id?: string;
  ipv4_mode?: "dhcp" | "static" | "disabled";
  ipv4_address?: string;
  ipv4_gateway?: string;
  ipv6_mode?: "dhcp" | "static" | "disabled";
  ipv6_address?: string;
  ipv6_gateway?: string;
  dns?: string[];
  volume_id?: string;
  volume_ids?: string[];
  registry_id?: string;
  ports?: Record<string, unknown>[];
  env?: Record<string, unknown>[];
  health?: Record<string, unknown>;
  privileged?: boolean;
  desired_power?: string;
  firmware?: string;
  autostart?: boolean;
  cloud_image_id?: string;
  iso_library_id?: string;
  nocloud?: NoCloud;
  balloon?: boolean;
  secure_boot?: boolean;
  spec?: Record<string, unknown>;
  secret_refs?: OCISecretRef[];
  volumes?: OCIVolumeMount[];
  placement?: string;
  node_id?: string;
  node_group_id?: string;
  require_gpu?: boolean;
  require_storage_class?: string;
  affinity_workload_id?: string;
  anti_affinity_workload_id?: string;
}

export interface Registry {
  id: string;
  name: string;
  url: string;
  insecure?: boolean;
  has_credentials?: boolean;
  status?: string;
  created_at?: string;
}

export interface RegistryListResponse {
  items: Registry[];
}

export interface CreateRegistryRequest {
  name: string;
  url: string;
  username?: string;
  password?: string;
  insecure?: boolean;
}

export interface Stack {
  id: string;
  name: string;
  status: string;
  created_at?: string;
  updated_at?: string;
  has_source_compose?: boolean;
  desired?: Record<string, unknown>;
  members?: StackMember[];
}

export interface StackMember {
  id: string;
  service_name: string;
  status: string;
  sort_order?: number;
  workload_id?: string;
  reason?: string;
  desired?: Record<string, unknown>;
  workload?: Record<string, unknown>;
}

export interface StackListResponse {
  items: Stack[];
}

export interface CreateStackRequest {
  name: string;
}

export interface ImportStackRequest {
  name: string;
  compose: string;
  pool_id?: string;
  network_id?: string;
  registry_id?: string;
  volume_map?: Record<string, unknown>;
  apply?: boolean;
}

export interface PatchStackRequest {
  name?: string;
}

export interface PatchStackMemberRequest {
  name?: string;
  image_pin?: string;
  env?: Record<string, unknown>[];
  ports?: Record<string, unknown>[];
  volumes?: Record<string, unknown>[];
  privileged?: boolean;
  command?: string[];
  health?: Record<string, unknown>;
  network_id?: string;
  registry_id?: string;
  cpus?: number;
  memory_bytes?: number;
}

export interface NoCloud {
  enable?: boolean;
  hostname?: string;
  username?: string;
  ssh_authorized_keys?: string[];
  password?: string;
  user_data?: string;
  network_config?: string;
}

export interface OCISecretRef {
  name: string;
  secret_id: string;
}

export interface OCIVolumeMount {
  volume_id: string;
  container_path: string;
  read_only?: boolean;
}

export interface UpdateWorkloadRequest {
  network_id?: string;
  name?: string;
  cpus?: number;
  memory_bytes?: number;
  disk_bytes?: number;
  desired_power?: string;
  autostart?: boolean;
  firmware?: string;
  iso_library_id?: string;
  nocloud?: NoCloud;
  ipv4_mode?: "dhcp" | "static" | "disabled";
  ipv4_address?: string;
  ipv4_gateway?: string;
  ipv6_mode?: "dhcp" | "static" | "disabled";
  ipv6_address?: string;
  ipv6_gateway?: string;
  dns?: string[];
}

export interface BulkDeleteWorkloadsRequest {
  ids: string[];
}

export interface BulkDeleteWorkloadResult {
  id: string;
  name?: string;
  ok: boolean;
  error?: string;
}

export interface BulkDeleteWorkloadsResponse {
  results: BulkDeleteWorkloadResult[];
}

export interface CloneWorkloadRequest {
  name?: string;
}

export interface MigrateWorkloadRequest {
  dest_node_id?: string;
  mode?: "live" | "offline";
}

export interface MigrateWorkloadResponse {
  id?: string;
  workload_id?: string;
  operation_id?: string;
  source_node_id?: string;
  dest_node_id?: string;
  mode?: string;
  state?: string;
  source_running?: boolean;
  dest_running?: boolean;
  reason?: string;
  epoch?: number;
}

export interface ImportWorkloadRequest {
  name?: string;
  library_id: string;
  pool_id?: string;
  network_id: string;
  firmware?: string;
  cpus?: number;
  memory_bytes?: number;
}

export interface ExportWorkloadRequest {
  display_name?: string;
}

export interface AttachUSBRequest {
  address: string;
}

export interface AttachPCIRequest {
  pci: string;
}

export interface CreateTemplateRequest {
  workload_id: string;
  name?: string;
}

export interface VMTemplate {
  id: string;
  name: string;
  source_workload_id?: string;
  snapshot_id?: string;
  created_at?: string;
}

export interface TemplateListResponse {
  items: VMTemplate[];
}

export interface USBListResponse {
  items: Record<string, unknown>[];
}

export interface PCIListResponse {
  items: Record<string, unknown>[];
  iommu?: Record<string, unknown>;
}

export interface CreateIOSessionRequest {
  cwd?: string;
  mode?: string;
}

export interface IOSession {
  id: string;
  target_kind: string;
  target_id: string;
  kind: string;
  cwd?: string;
  state: string;
  ticket?: string;
  ws_path?: string;
  node_id?: string;
  jail_root?: string;
  reattached?: boolean;
}

export interface FileEntry {
  name: string;
  type: string;
  size?: number;
  path?: string;
  mode?: number;
  mtime?: string;
  uid?: number;
  gid?: number;
  owner?: string;
  group?: string;
}

export interface FileListResponse {
  path?: string;
  entries: FileEntry[];
}

export interface FileMutationRequest {
  path?: string;
  dest_path?: string;
  mode?: number;
  uid?: number;
  gid?: number;
  expected_mtime?: string;
  expected_sha256?: string;
}

export interface FileUploadRequest {
  path?: string;
  file?: string;
  sha256?: string;
  expected_sha256?: string;
  expected_mtime?: string;
}

export interface FileMutationResponse {
  ok?: boolean;
  path?: string;
}

export interface FileContentResponse {
  name?: string;
  type?: string;
  size?: number;
  path?: string;
  mode?: number;
  mtime?: string;
  uid?: number;
  gid?: number;
  owner?: string;
  group?: string;
  sha256?: string;
  encoding?: string;
  content?: string;
  binary?: boolean;
  too_large?: boolean;
  editable?: boolean;
}

export interface StartLabQemuProtoRequest {
  workload_id?: string;
  pool_id?: string;
  volume_id?: string;
  size_bytes?: number;
  autostart?: boolean;
}

export interface LabQemuLastApplied {
  schema_version?: string;
  volume_id?: string;
  disk_path?: string;
  disk_format?: string;
  machine?: string;
  accel?: string;
  autostart?: boolean;
  memory_bytes?: number;
  cpus?: number;
}

export interface LabQemuProtoResponse {
  id?: string;
  name: string;
  kind: string;
  status: string;
  reason?: string;
  desired_power?: string;
  volume_id?: string;
  disk_path?: string;
  disk_format?: string;
  machine?: string;
  accel?: string;
  autostart?: boolean;
  cpus?: number;
  memory_bytes?: number;
  unit: string;
  unit_status?: string;
  observe_status?: string;
  unit_active?: boolean;
  running_as?: string;
  qmp?: string;
  serial_socket?: string;
  vnc_socket?: string;
  qga_socket?: string;
  last_applied?: LabQemuLastApplied;
}

export interface CertificateStatus {
  enabled: boolean;
  mode: "self_signed" | "imported" | "acme" | "";
  common_name: string;
  sans: string[];
  fingerprint: string;
  not_before?: string;
  not_after?: string;
  acme_directory?: string;
  acme_email?: string;
  acme_status: "not_configured" | "pending" | "issued" | "failed";
  next_renewal_at?: string;
  tls_listen?: string;
  http_listen?: string;
  https_url?: string;
  trust_note?: string;
  restart_required?: boolean;
}

export interface GenerateCertRequest {
  common_name: string;
  sans: string[];
}

export interface ImportCertRequest {
  cert_pem: string;
  key_pem: string;
}

export interface AcmeCertRequest {
  directory: string;
  email: string;
  domain: string;
}

export interface Snapshot {
  id: string;
  workload_id: string;
  volume_id: string;
  name: string;
  purpose_tag: string;
  mechanism: string;
  backend_ref: string;
  parent_id: string;
  chain_depth: number;
  status: string;
  created_at: string;
}

export interface SnapshotCapability {
  supported: boolean;
  mechanism: "qcow2-overlay" | "";
  chain_max: number;
  chain_depth: number;
  reason: string;
}

export interface SnapshotListResponse {
  items: Snapshot[];
  capability: SnapshotCapability;
}

export interface CreateSnapshotRequest {
  name: string;
}

export interface BackupTarget {
  id: string;
  name: string;
  kind: "local" | "nfs" | "smb" | "s3" | "r2" | "aws" | "b2" | "minio";
  locator: string;
  status: "available" | "unavailable" | "not_configured" | "untested" | "authentication_failed" | "permission_denied" | "bucket_unavailable" | "degraded";
  username?: string;
  endpoint?: string;
  region?: string;
  bucket?: string;
  prefix?: string;
  no_check_bucket?: boolean;
  has_encryption_key?: boolean;
}

export interface BackupTargetListResponse {
  items: BackupTarget[];
}

export interface CreateBackupTargetRequest {
  name: string;
  kind: "local" | "nfs" | "smb" | "s3" | "r2" | "aws" | "b2" | "minio";
  locator?: string;
  username?: string;
  password?: string;
  endpoint?: string;
  region?: string;
  bucket?: string;
  prefix?: string;
  no_check_bucket?: boolean;
  encryption_key?: string;
  pool_id?: string;
  allow_root_filesystem?: boolean;
}

export interface BackupPolicy {
  id: string;
  name: string;
  scope: "all" | "selected";
  workload_id?: string;
  workload_ids: string[];
  excluded_workload_ids?: string[];
  target_id: string;
  schedule: "nightly";
  keep_daily: number;
  keep_weekly: number;
  keep_monthly: number;
  last_run_at?: string;
  capture_mode?: "smart" | "custom" | "full";
  paused?: boolean;
  run_queued?: boolean;
  queued_runs?: number;
  scope_json?: Record<string, unknown>;
  offsite_keep_daily?: number;
  offsite_keep_weekly?: number;
  offsite_keep_monthly?: number;
}

export interface BackupPolicyListResponse {
  items: BackupPolicy[];
}

export interface CreateBackupPolicyRequest {
  name: string;
  scope?: "all" | "selected";
  capture_mode?: "smart" | "custom" | "full";
  paused?: boolean;
  scope_json?: Record<string, unknown>;
  offsite_keep_daily?: number;
  offsite_keep_weekly?: number;
  offsite_keep_monthly?: number;
  workload_id?: string;
  workload_ids?: string[];
  excluded_workload_ids?: string[];
  target_id: string;
  schedule: "nightly";
  keep_daily: number;
  keep_weekly: number;
  keep_monthly: number;
}

export interface BackupRun {
  id: string;
  policy_id?: string;
  target_id: string;
  workload_id: string;
  snapshot_id?: string;
  status: "running" | "succeeded" | "succeeded_with_warnings" | "failed" | "interrupted";
  error?: string;
  restored_workload_id?: string;
  started_at: string;
  finished_at?: string;
  transferred_bytes?: number;
  incremental?: boolean;
  plan?: BackupPlan;
}

export interface BackupPlan {
  method?: "directory-archive" | "content-addressed" | "zfs-send" | "qcow2-copy";
  consistency?: "live-copy" | "application" | "cgroup-freezer" | "stopped" | "zfs-snapshot" | "lvm-snapshot" | "qcow2-overlay";
  included?: BackupPlanItem[];
  skipped?: BackupPlanItem[];
  warning?: string;
}

export interface BackupPlanItem {
  kind?: string;
  id?: string;
  role?: string;
  volume_id?: string;
  reason?: string;
}

export interface BackupRunListResponse {
  items: BackupRun[];
  summary?: Record<string, unknown>;
  queued?: boolean;
}

export interface RunBackupRequest {
  workload_id: string;
  target_id: string;
  policy_id?: string;
  capture_mode?: "smart" | "custom" | "full";
  scope_json?: Record<string, unknown>;
}

export interface BackupArtifact {
  id: string;
  run_id: string;
  workload_id: string;
  checksum_sha256: string;
  size_bytes: number;
  locator: string;
  protected?: boolean;
  format: string;
  created_at: string;
  encrypted?: boolean;
  transferred_bytes?: number;
  object_key?: string;
  parent_artifact_id?: string;
  verify_status?: "unverified" | "verified" | "failed";
  verify_error?: string;
  last_tested_at?: string;
  throwaway_workload_id?: string;
  locality?: "local" | "object" | "pull";
  pull_url?: string;
  engine_version?: string;
  backup_id?: string;
  namespace?: string;
  local_complete?: boolean;
  remote_state?: "local-only" | "queued" | "uploading" | "verifying" | "protected" | "failed";
  logical_bytes?: number;
  physical_new_data?: number;
  new_raw_bytes?: number;
  uploaded_bytes?: number;
  upload_total_bytes?: number;
  remote_error?: string;
  chunks_new?: number;
  chunks_reused?: number;
  capture_duration_ns?: number;
  upload_duration_ns?: number;
  consistency?: string;
  stats?: Record<string, unknown>;
  blueprint?: Record<string, unknown>;
  capture_mode?: string;
  capture_mode_label?: string;
  protection?: string;
}

export interface BackupArtifactListResponse {
  items: BackupArtifact[];
}

export interface PlatformBackupUpdate {
  enabled?: boolean;
  target_id?: string;
}

export interface PlatformBackupVerify {
  deep?: boolean;
}

export interface PlatformBackupRotate {
  password: string;
}

export interface PlatformSnapshotRef {
  key?: string;
  created_at?: string;
  sha256?: string;
  size?: number;
  key_id?: string;
  schema_level?: number;
  workloads?: number;
}

export interface PlatformWorkloadRecovery {
  workload_id?: string;
  name?: string;
  status?: string;
  backup_id?: string;
  target_id?: string;
  latest_at?: string;
  deep?: boolean;
  error?: string;
}

export interface PlatformRecoveryHealth {
  checked_at?: string;
  deep_at?: string;
  total?: number;
  recoverable?: number;
  stale?: number;
  missing?: number;
  error?: string;
  items?: PlatformWorkloadRecovery[];
}

export interface PlatformEnvelopeState {
  key?: string;
  key_id?: string;
  owners?: number;
  published_at?: string;
  error?: string;
  dirty?: boolean;
}

export interface PlatformSnapshotState {
  last?: PlatformSnapshotRef;
  published?: PlatformSnapshotRef[];
  last_attempt_at?: string;
  error?: string;
}

export interface PlatformBackupTarget {
  id?: string;
  name?: string;
  kind?: string;
  bucket?: string;
}

export interface WorkloadBackupRules {
  skip?: string[];
  keep?: string[];
  path?: string;
  updated_at?: string;
  updated_by?: string;
}

export interface WorkloadFileEntry {
  name: string;
  path: string;
  dir: boolean;
  symlink?: boolean;
  size: number;
  files?: number;
  mtime: number;
  partial?: boolean;
  label: string;
  rule?: string;
  effective?: string;
}

export interface WorkloadFileListing {
  path: string;
  entries: WorkloadFileEntry[];
  rules?: WorkloadBackupRules;
}

export interface LiveUpdateEntry {
  id: string;
  version?: string;
  action: string;
  result: string;
  message?: string;
  components?: string[];
  at: string;
  rolled_back?: boolean;
}

export interface LiveUpdatePending {
  id?: string;
  version?: string;
  phase?: string;
  components?: string[];
  started_at?: string;
}

export interface LiveUpdateStatus {
  enabled: boolean;
  current?: string;
  pending?: LiveUpdatePending;
  waiting?: string;
  queued?: string[];
  history: LiveUpdateEntry[];
  trusted_keys?: string[];
  busy: string[];
  applied_migrations?: string[];
  package_version?: string;
  version?: string;
  build?: string;
}

export interface LiveUpdateQueued {
  id?: string;
  version?: string;
  components?: string[];
  enabled?: boolean;
}

export interface PlatformBackupStatus {
  enabled?: boolean;
  target_id?: string;
  target?: PlatformBackupTarget;
  owners_ready?: string[];
  owners_waiting?: string[];
  envelope?: PlatformEnvelopeState;
  snapshot?: PlatformSnapshotState;
  health?: PlatformRecoveryHealth;
  rotated_at?: string;
  schema_level?: number;
  error?: string;
}

export interface RecoveryStatus {
  available?: boolean;
  locked?: boolean;
  schema_level?: number;
}

export interface RecoveryConnectRequest {
  token: string;
  kind?: string;
  account_id?: string;
  endpoint?: string;
  bucket: string;
  api_token?: string;
  access_key_id?: string;
  secret_access_key?: string;
}

export interface RecoveryConnectResponse {
  session_id?: string;
  snapshots?: number;
  newest?: string;
  schema_level?: number;
  local_schema_level?: number;
  workloads?: number;
}

export interface RecoveryUnlockRequest {
  token: string;
  session_id: string;
  username: string;
  password: string;
}

export interface RecoveryWorkload {
  id?: string;
  name?: string;
  kind?: string;
  protected?: boolean;
  offsite_points?: number;
}

export interface RecoveryTarget {
  id?: string;
  name?: string;
  kind?: string;
  bucket?: string;
  this_bucket?: boolean;
}

export interface RecoveryPool {
  id?: string;
  name?: string;
  backend?: string;
  path?: string;
}

export interface RecoveryNetwork {
  id?: string;
  name?: string;
  bridge?: string;
  cidr?: string;
}

export interface RecoveryPlan {
  created_at?: string;
  hostname?: string;
  schema_level?: number;
  local_schema_level?: number;
  workloads?: RecoveryWorkload[];
  pools?: RecoveryPool[];
  networks?: RecoveryNetwork[];
  targets?: RecoveryTarget[];
}

export interface RecoveryRestoreRequest {
  token: string;
  session_id: string;
  pools?: Record<string, unknown>;
  networks?: Record<string, unknown>;
}

export interface RecoveryRestoreResponse {
  restored?: boolean;
  cluster_id?: string;
  target_id?: string;
  superseded?: string[];
  connection_verified?: boolean;
  connection_error?: string;
  workloads?: number;
  restart?: boolean;
  error?: string;
}

export interface BackupWorkloadOptions {
  workload_id?: string;
  keep_images?: boolean;
}

export interface BackupWorkloadOptionsList {
  items?: BackupWorkloadOptions[];
}

export interface RecoveryApprovals {
  use_tags?: string[];
  repo_tokens?: Record<string, unknown>;
}

export interface RecoveryRepoResult {
  path?: string;
  status?: string;
  commit?: string;
  wanted?: string;
  branch?: string;
  via?: string;
  warning?: string;
  not_backed_up?: string[];
  unpushed_commits?: number;
  error?: string;
}

export interface RecoveryImageResult {
  ref?: string;
  digest?: string;
  status?: string;
  error?: string;
}

export interface RecoveryComposeResult {
  dir?: string;
  status?: string;
  error?: string;
}

export interface RecoveryRehydrate {
  repos?: RecoveryRepoResult[];
  images?: RecoveryImageResult[];
  compose?: RecoveryComposeResult[];
  needs_attention?: boolean;
}

export interface RecoveryWorkloadRestore {
  status?: string;
  step?: string;
  backup_id?: string;
  capture_mode?: string;
  backed_up_at?: string;
  started_at?: string;
  finished_at?: string;
  error?: string;
  rehydrate?: RecoveryRehydrate;
}

export interface RecoveryLostRepo {
  path?: string;
  not_backed_up?: string[];
  unpushed?: boolean;
  unpushed_commits?: number;
}

export interface RecoveryWorkloadItem {
  workload_id?: string;
  name?: string;
  kind?: string;
  power_before?: string;
  backed_up_at?: string;
  capture_mode?: string;
  no_offsite_point?: boolean;
  not_backed_up?: RecoveryLostRepo[];
  restore?: RecoveryWorkloadRestore;
}

export interface RecoveryRecord {
  at?: string;
  owner?: string;
  hostname?: string;
  snapshot_created_at?: string;
  target_id?: string;
  connection_verified?: boolean;
  connection_error?: string;
}

export interface RecoveryWorkloads {
  recovered?: boolean;
  recovery?: RecoveryRecord;
  workloads?: RecoveryWorkloadItem[];
}

export interface BackupGitHoldRepo {
  path?: string;
  branch?: string;
  commit?: string;
  remotes?: string[];
  unpushed?: boolean;
  unsaved?: string[];
  more_changes?: boolean;
}

export interface BackupGitHold {
  workload_id?: string;
  workload_name?: string;
  policy_id?: string;
  target_id?: string;
  repos?: BackupGitHoldRepo[];
  last_action?: string;
  last_error?: string;
  held_since?: string;
  updated_at?: string;
}

export interface BackupGitHoldListResponse {
  items?: BackupGitHold[];
}

export interface BackupGitHoldAction {
  action: "retry" | "save";
}

export interface BackupGitSaveResult {
  path?: string;
  committed?: boolean;
  pushed?: boolean;
  commit?: string;
  skipped?: string[];
  error?: string;
}

export interface BackupGitHoldResult {
  workload_id?: string;
  held?: boolean;
  error?: string;
  saved?: BackupGitSaveResult[];
  run?: BackupRun;
}

export interface BackupWorkspace {
  max_local_bytes?: number;
  min_host_free_bytes?: number;
  capture_concurrency?: number;
  upload_workers?: number;
  bandwidth_limit_bps?: number;
  repo_bytes?: number;
  pending_uploads?: number;
  protected_workloads?: number;
  host_free_bytes?: number;
  capture_busy?: boolean;
  capture_active?: number;
  cache_retention_hours?: number;
  logical_bytes?: number;
  compression_level?: number;
  ignore_uncommitted_git?: boolean;
  physical_bytes?: number;
  pending_bytes?: number;
  root?: string;
  host_total_bytes?: number;
  effective_reserve_bytes?: number;
  failed_uploads?: number;
  usage?: BackupRepoUsage;
  recovery?: Record<string, unknown>;
  last_gc?: BackupGCReport;
  gc_pending?: boolean;
  pending_remote_sweep?: number;
  warnings?: string[];
  key_exported?: boolean;
}

export interface BackupRepoUsage {
  total_bytes?: number;
  pack_bytes?: number;
  pack_count?: number;
  snapshot_bytes?: number;
  cache_bytes?: number;
  state_bytes?: number;
  temp_bytes?: number;
  other_bytes?: number;
  restore_points?: number;
  recovered_points?: number;
}

export interface BackupGCReport {
  reason?: string;
  started_at?: string;
  finished_at?: string;
  local?: BackupGCStats;
  error?: string;
  remote?: Record<string, unknown>;
  remote_errors?: Record<string, unknown>;
}

export interface BackupGCStats {
  referenced_chunks?: number;
  packs_scanned?: number;
  packs_deleted?: number;
  bytes_freed?: number;
  packs_repacked?: number;
  bytes_repacked?: number;
  dead_bytes?: number;
  caches_removed?: number;
  repack_skipped?: string;
}

export interface BackupRemoteSweep {
  candidates?: number;
  packs_deleted?: number;
  bytes_freed?: number;
  still_in_use?: number;
  foreign_points?: number;
  unsupported?: string;
}

export interface BackupStorageEvent {
  at: string;
  kind: string;
  ok: boolean;
  workload_id?: string;
  message: string;
}

export interface BackupStoragePool {
  id?: string;
  name?: string;
  backend_type?: string;
  status?: string;
  root_path?: string;
  warnings?: string[];
  total_bytes?: number;
  usable_bytes?: number;
  allocated_bytes?: number;
  provisioned_bytes?: number;
  root_filesystem?: boolean;
}

export interface BackupStorageWorkload {
  workload_id?: string;
  workload_name?: string;
  artifacts?: number;
  logical_bytes?: number;
  newest?: string;
}

export interface BackupUnmanagedPoint {
  backup_id?: string;
  namespace?: string;
  workload_id?: string;
  workload_name?: string;
  created_at_ns?: number;
  logical_bytes?: number;
  recovered?: boolean;
}

export interface BackupStorageReport {
  repository_move?: BackupRepositoryMove;
  workspace: BackupWorkspace;
  pools: BackupStoragePool[];
  warnings: string[];
  events: BackupStorageEvent[];
  retention: BackupStorageWorkload[];
  unmanaged_restore_points: BackupUnmanagedPoint[];
  deleted_workload_backups: BackupStorageWorkload[];
}

export interface BackupMaintenanceResponse {
  gc?: BackupGCReport;
}

export interface BackupRelocateRequest {
  path?: string;
  pool_id?: string;
  allow_root_filesystem?: boolean;
}

export interface BackupLocation {
  pool_id: string;
  name: string;
  backend_type: string;
  target_path?: string;
  repo_path?: string;
  total_bytes?: number;
  usable_bytes?: number;
  root_filesystem: boolean;
  recommended: boolean;
  usable: boolean;
  reason?: string;
}

export interface BackupLocationListResponse {
  items: BackupLocation[];
}

export interface BackupKeyExportResponse {
  key: string;
  format: string;
  note?: string;
}

export interface BackupProtectRequest {
  protected: boolean;
}

export interface BackupProtectResponse {
  id?: string;
  protected?: boolean;
}

export interface BackupWipeRequest {
  confirm_name: string;
}

export interface BackupWipeResponse {
  target_id?: string;
  objects_deleted?: number;
  bytes_deleted?: number;
  records_removed?: number;
  records_local_only?: number;
}

export interface BackupVerifyResponse {
  verified?: number;
}

export interface BackupRelocateResponse {
  root?: string;
  moving?: boolean;
  to?: string;
}

export interface BackupRepositoryMove {
  to?: string;
  started_at?: string;
  finished_at?: string;
  running?: boolean;
  error?: string;
}

export interface BackupRemoteUsage {
  total_bytes?: number;
  objects?: number;
  pack_bytes?: number;
  pack_count?: number;
  manifest_bytes?: number;
  restore_points?: number;
  foreign_points?: number;
  unreferenced_pack_bytes?: number;
  unreferenced_packs?: number;
  other_bytes?: number;
  other_objects?: number;
  other_prefixes?: Record<string, unknown>;
  pending_sweep?: number;
}

export interface BackupTargetUsageResponse {
  target_id: string;
  usage?: BackupRemoteUsage;
}

export interface BackupRestorePoint {
  id?: string;
  artifact_id?: string;
  run_id?: string;
  workload_id?: string;
  backup_id?: string;
  namespace?: string;
  capture_mode?: string;
  local_complete?: boolean;
  remote_state?: string;
  logical_bytes?: number;
  physical_new_data?: number;
  created_at?: string;
  protection?: string;
  consistency?: string;
}

export interface BackupRestorePointListResponse {
  items: BackupRestorePoint[];
}

export interface BackupScopePreviewRequest {
  workload_ids: string[];
  capture_mode?: "smart" | "custom" | "full";
  scope_json?: Record<string, unknown>;
}

export interface BackupScopePreviewItem {
  workload_id?: string;
  workload_name?: string;
  mode?: string;
  items?: Record<string, unknown>[];
  warnings?: Record<string, unknown>[];
  protected_bytes?: number;
  excluded_bytes?: number;
  full_bytes?: number;
}

export interface BackupScopePreviewResponse {
  items?: BackupScopePreviewItem[];
  protected_bytes?: number;
  excluded_bytes?: number;
  full_bytes?: number;
  capture_mode?: string;
}

export interface RestoreBackupRequest {
  mode: "new" | "replace";
  target_node_id?: string;
}

export interface DRExportNode {
  id: string;
  name: string;
  role: string;
  hostname?: string;
  revoked?: boolean;
  revoked_at?: string;
}

export interface DRExportWorkload {
  id: string;
  name: string;
  kind: string;
  node_id: string;
  owner_node_id?: string;
  desired_node_id?: string;
  status?: string;
}

export interface DRExportTarget {
  id: string;
  name: string;
  kind: string;
  status: string;
  locator?: string;
  endpoint?: string;
  region?: string;
  bucket?: string;
  prefix?: string;
}

export interface DRExportResponse {
  cluster_id: string;
  exported_at: string;
  nodes: DRExportNode[];
  workloads: DRExportWorkload[];
  artifacts: BackupArtifact[];
  targets: DRExportTarget[];
}

export interface VerifyBackupRequest {
  mode?: "open" | "throwaway";
}

export interface RestoreBackupFileRequest {
  path: string;
}

export interface RestoreBackupFileResponse {
  artifact_id: string;
  path: string;
  size_bytes: number;
  sha256: string;
  content_base64: string;
}

export interface UpdatePackage {
  name: "ndl-control" | "ndl-agent" | "ndl-ui" | "nodal" | "nodalctl";
  version: string;
  status: "current" | "update_available" | "unsupported" | "not_configured" | "not_reported";
}

export interface UpdateCandidate {
  name: "ndl-control" | "ndl-agent" | "ndl-ui" | "nodal" | "nodalctl";
  current_version: string;
  candidate_version: string;
}

export interface UpdateOperation {
  id: string;
  action: "check" | "preflight" | "checkpoint" | "apply" | "rollback" | "undo-rollback" | "repository-enable";
  status: "running" | "succeeded" | "failed" | "unsupported";
  dry_run: boolean;
  error?: string;
  version?: string;
  release_url?: string;
  started_at: string;
  finished_at?: string;
  packages?: ("ndl-control" | "ndl-agent" | "ndl-ui" | "nodal" | "nodalctl")[];
  candidates?: UpdateCandidate[];
}

export interface UpdateStatus {
  channel: "stable";
  host_supported: boolean;
  host_reason: string;
  repository_configured?: boolean;
  packages: UpdatePackage[];
  last_operation?: UpdateOperation;
  last_check?: UpdateOperation;
  stage?: string;
  paused_backups?: number;
  backups_paused?: string;
  rollback?: UpdateRollback;
  undo_rollback?: UpdateRollback;
  previous_version_kept?: boolean;
  can_wipe_previous?: boolean;
  impact_notices?: UpdateImpactNotice[];
  impact_version?: string;
}

export interface UpdateRollback {
  available: boolean;
  reason?: string;
  version?: string;
  restores_database?: boolean;
  window_ends_at?: string;
}

export interface UpdatePreviewItem {
  name: "ndl-control" | "ndl-agent" | "ndl-ui" | "nodal" | "nodalctl";
  current_version: string;
  candidate_version: string;
  action: "hold" | "upgrade" | "unsupported";
}

export interface UpdatePreview {
  channel: "stable";
  items: UpdatePreviewItem[];
  changelog: string;
  dry_run: true;
  version?: string;
  release_url?: string;
  impact_notices?: UpdateImpactNotice[];
}

export interface UpdatePreflightCheck {
  name: string;
  status: "ok" | "warning" | "failed" | "unsupported";
  detail: string;
}

export interface UpdatePreflight {
  ok: boolean;
  checks: UpdatePreflightCheck[];
  kernel_ok: boolean;
  zfs_ok: boolean;
  nvidia_ok: boolean;
  version?: string;
}

export interface UpdateCheckpoint {
  id: string;
  locator: string;
  postgres_dump: boolean;
  status: "succeeded" | "failed" | "unsupported";
}

export interface MFAVerifyRequest {
  mfa_challenge_id: string;
  mfa_token: string;
  code: string;
}

export interface MFAConfirmRequest {
  code: string;
}

export interface MFAStatus {
  enabled: boolean;
  kind: string;
}

export interface MFAEnrollResponse {
  kind: string;
  secret: string;
  otpauth_url: string;
  recovery_codes: string[];
  enabled: boolean;
}

export interface AuditListResponse {
  items: AuditEvent[];
}

export interface AuditEvent {
  id: string;
  action: string;
  result: string;
  created_at: string;
  actor_user_id?: string;
  actor_username?: string;
  actor_kind?: string;
  actor_label?: string;
  resource_kind?: string;
  resource_name?: string;
  resource_id?: string;
  remote_addr?: string;
  detail?: Record<string, unknown>;
}

export interface GroupListResponse {
  items: Group[];
}

export interface Group {
  id: string;
  name: string;
  member_ids?: string[];
}

export interface CreateGroupRequest {
  name: string;
}

export interface AddGroupMemberRequest {
  user_id: string;
}

export interface BindGroupRoleRequest {
  role: string;
}

export interface ServicePrincipalListResponse {
  items: ServicePrincipal[];
}

export interface ServicePrincipal {
  id: string;
  name: string;
  user_id: string;
  kind: "service";
}

export interface CreateServicePrincipalRequest {
  name: string;
  permissions?: string[];
  preset?: "readonly-debug" | "full-audit";
  ttl_hours?: number;
}

export interface ServicePrincipalCreated {
  id: string;
  name: string;
  user_id: string;
  token: string;
  kind: "service";
  permissions?: string[];
  expires_at?: string;
  preset?: string;
}

export interface GPUListResponse {
  items: GPU[];
  orphaned_assignments?: GPUAssignment[];
  iommu?: Record<string, unknown>;
  runtime?: GPURuntime;
  acs_override: string;
  default_devices: string[];
  note: string;
}

export interface GPU {
  id: string;
  vendor?: string;
  model?: string;
  pci: string;
  driver?: string;
  iommu_group?: string;
  hint?: string;
  group_members?: GPUGroupMember[];
  assignments?: GPUAssignment[];
}

export interface GPUGroupMember {
  pci: string;
  class?: string;
  kind: string;
  driver?: string;
}

export interface GPUAssignment {
  id: string;
  gpu_id: string;
  workload_id: string;
  mode: string;
  exclusive: boolean;
  iommu_group?: string;
  pci_devices?: string[];
  device_nodes?: string[];
  status: string;
  reason?: string;
}

export interface GPUAssignmentListResponse {
  items: GPUAssignment[];
}

export interface GPUDiagnosisAssignment {
  id: string;
  gpu_id: string;
  mode: string;
  saved_nodes: string[];
  expected_nodes: string[];
  current: boolean;
  error?: string;
}

export interface GPUNodeDiagnosis {
  path: string;
  canonical?: boolean;
  optional?: boolean;
  host_rule?: string;
  mounted: boolean;
  allowed: boolean;
  guest: "present" | "missing" | "mismatch" | "not_running" | "unknown";
}

export interface GPUDiagnosis {
  saved: string[];
  nodes: GPUNodeDiagnosis[];
  running: boolean;
  pid?: number;
  config_present: boolean;
  config_current: boolean;
  restart_required: boolean;
  devices_missing: boolean;
  issues: string[];
}

export interface GPUUnassignResponse {
  ok: boolean;
  device_nodes?: string[];
  restart_required?: boolean;
  message?: string;
}

export interface HostDiskFilesystem {
  mount: string;
  paths: string[];
  roles: string[];
  total_bytes: number;
  free_bytes: number;
  used_percent: number;
  level: "ok" | "warning" | "critical" | "emergency";
  warn_below_bytes?: number;
  critical_below_bytes?: number;
  emergency_below_bytes?: number;
}

export interface HostDiskStatus {
  level: "ok" | "warning" | "critical" | "emergency";
  filesystems: HostDiskFilesystem[];
  reserve_path?: string;
  reserve_bytes: number;
  reserve_target_bytes?: number;
  reserve_held: boolean;
  reserve_note?: string;
  reserve_released_at?: string;
  checked_at?: string;
}

export interface HostDiskCategory {
  id: string;
  label: string;
  dir: string;
  cleanup?: string;
  bytes: number;
  partial?: boolean;
}

export interface HostDiskUsage {
  data_dir: string;
  categories: HostDiskCategory[];
  other_bytes: number;
  outside_bytes: number;
  filesystem?: HostDiskFilesystem;
  measured_at?: string;
}

export interface HostDiskCleanResult {
  category: string;
  removed_bytes: number;
  removed?: string[];
  kept: number;
}

export interface HostDiskResult {
  status: HostDiskStatus;
  usage?: HostDiskUsage;
  clean?: HostDiskCleanResult;
}

export interface HostDiskCleanupRequest {
  category: "update-checkpoints" | "backup-staging" | "migration-staging" | "restore-staging" | "image-cache";
}

export interface WorkloadMount {
  source: string;
  target: string;
  read_only: boolean;
  label?: string;
  pool_id?: string;
  pool_name?: string;
  volume_id?: string;
  size_bytes?: number;
}

export interface WorkloadMountResizeRequest {
  target: string;
  size_bytes: number;
}

export interface WorkloadMountInput {
  source?: string;
  target: string;
  read_only?: boolean;
  pool_id?: string;
  size_bytes?: number;
  label?: string;
}

export interface WorkloadMountsRequest {
  mounts: WorkloadMountInput[];
}

export interface WorkloadStorage {
  mounts: WorkloadMount[];
  pools: StoragePool[];
  mapped_root_uid: number;
  restart_required: boolean;
  tun?: boolean;
}

export interface WorkloadGPUDiagnostics {
  workload_id: string;
  supported: boolean;
  reason?: string;
  assignments?: GPUDiagnosisAssignment[];
  diagnosis?: GPUDiagnosis;
  diagnosis_error?: string;
  applied_matches_saved?: boolean;
}

export interface GPUReapplyResponse {
  status: "applied" | "restart_required" | "failed";
  message?: string;
  error?: string;
  assignments?: GPUDiagnosisAssignment[];
  diagnosis?: GPUDiagnosis;
}

export interface GPUAssignRequest {
  gpu_id: string;
  workload_id: string;
  mode: string;
  exclusive?: boolean;
  acs_override?: boolean;
}

export interface GPUUnassignRequest {
  id: string;
}

export interface GPUInstallRequest {
  dry_run?: boolean;
}

export interface PhysicalDiskPartition {
  kernel?: string;
  number?: number;
  size_bytes?: number;
  fs_type?: string;
  label?: string;
  part_type?: string;
  mount_point?: string;
  swap?: boolean;
}

export interface PhysicalDisk {
  id: string;
  by_id_path?: string;
  kernel_name?: string;
  kernel_path?: string;
  model?: string;
  vendor?: string;
  serial?: string;
  size_bytes?: number;
  transport?: string;
  rotational?: boolean;
  removable?: boolean;
  partitions?: PhysicalDiskPartition[];
  fs_signatures?: string[];
  mounted?: string[];
  swap?: boolean;
  host_disk: boolean;
  pool_kind?: string;
  pool_name?: string;
  assigned_workload_id?: string;
  assigned_workload_name?: string;
  assigned_running?: boolean;
  existing_data: boolean;
  eligible: boolean;
  reasons?: string[];
  display_name?: string;
}

export interface PhysicalDiskListResponse {
  items: PhysicalDisk[];
}

export interface PhysicalDiskAssignment {
  id: string;
  workload_id: string;
  device_id: string;
  by_id_path: string;
  kernel_name?: string;
  model?: string;
  serial?: string;
  size_bytes?: number;
  role?: string;
  slot?: number;
  bus?: string;
  device?: PhysicalDisk;
}

export interface PhysicalDiskAssignmentListResponse {
  items: PhysicalDiskAssignment[];
}

export interface PhysicalDiskAssignRequest {
  workload_id: string;
  device_id: string;
  role?: string;
  bus?: string;
  boot?: boolean;
}

export interface PhysicalDiskUnassignRequest {
  workload_id?: string;
  device_id: string;
}

export interface PhysicalDiskWorkloadAssignRequest {
  device_id: string;
  role?: string;
  bus?: string;
  boot?: boolean;
}

export interface GPURuntime {
  host_supported: boolean;
  status: string;
  reason?: string;
  cuda: string;
  rocm: string;
  packages?: string[];
  argv?: string[];
  flags?: Record<string, unknown>;
}

export interface GPUAssignResult {
  status?: string;
  reason?: string;
  pci_devices?: string[];
  device_nodes?: string[];
  argv?: string[];
  cuda?: string;
  rocm?: string;
  host_supported?: boolean;
  packages?: string[];
}

export interface ZFSRuntime {
  backend?: string;
  incremental_send?: boolean;
  snapshots?: boolean;
  directory_default?: boolean;
  force_import?: string;
  host_supported?: boolean;
  status?: string;
  reason?: string;
  packages?: string[];
  argv?: string[];
}

export interface ZFSImportRequest {
  guid: string;
  name?: string;
  force?: boolean;
}

export interface ZFSCreateRequest {
  name: string;
  disks: string[];
  force?: boolean;
}

export interface LVMRuntime {
  backend?: string;
  incremental_send?: boolean;
  snapshots?: boolean;
  directory_default?: boolean;
  vgexport?: string;
  host_supported?: boolean;
  status?: string;
  reason?: string;
  packages?: string[];
  argv?: string[];
}

export interface LVMCreateRequest {
  name: string;
  disks: string[];
}

export interface DatastoreRuntime {
  nfs?: boolean;
  smb?: boolean;
  iscsi?: boolean;
  incremental_send?: boolean;
  directory_default?: boolean;
  passwords_in_unit_files?: boolean;
  host_supported?: boolean;
  status?: string;
  reason?: string;
  packages?: string[];
}

export interface NFSCreateRequest {
  name: string;
  locator: string;
}

export interface SMBCreateRequest {
  name: string;
  locator: string;
  username?: string;
  password?: string;
}

export interface ISCSICreateRequest {
  name: string;
  iqn: string;
  locator?: string;
  portal: string;
}

export interface DistributedRuntime {
  backend?: string;
  incremental_send?: boolean;
  directory_default?: boolean;
  keys_in_list_json?: boolean;
  feature_enabled?: boolean;
  osd_process?: boolean;
  osd_started?: boolean;
  host_supported?: boolean;
  status?: string;
  reason?: string;
  vm_disk_rbd?: boolean;
  osds?: DistributedOSD[];
}

export interface DistributedAttachRequest {
  name: string;
  locator: string;
  user?: string;
  cephx_key: string;
}

export interface DistributedOSDRequest {
  disk: string;
  pool_id?: string;
}

export interface DistributedOSD {
  id?: string;
  disk?: string;
  status?: string;
  reason?: string;
  pool_id?: string;
  osd_started?: boolean;
}

export interface LogsResponse {
  status: string;
  unit?: string;
  lines: string[];
  message?: string;
}

export interface SmartResponse {
  status: string;
  stale?: boolean;
  items: Record<string, unknown>[];
}

export interface CapacityResponse {
  status: string;
  message?: string;
  samples?: number;
  last_bytes?: number;
  hours_to_zero?: number;
}

export interface TimelineResponse {
  items: Record<string, unknown>[];
  from?: string;
  to?: string;
}

export interface AlertListResponse {
  items: AlertRule[];
}

export interface AlertRule {
  id: string;
  name: string;
  metric: string;
  op: string;
  threshold: number;
  for_minutes?: number;
  enabled: boolean;
  last_fired_at?: string;
  created_at?: string;
}

export interface AlertCreateRequest {
  name: string;
  metric: string;
  op: string;
  threshold: number;
  for_minutes?: number;
}

export interface ChannelListResponse {
  items: NotificationChannel[];
}

export interface NotificationChannel {
  id: string;
  name: string;
  kind: string;
  status: string;
  webhook_configured?: boolean;
  smtp_host?: string;
  smtp_port?: number;
  created_at?: string;
}

export interface ChannelCreateRequest {
  name: string;
  kind: string;
  url?: string;
  smtp_host?: string;
  smtp_port?: number;
  smtp_from?: string;
  smtp_username?: string;
  smtp_password?: string;
}

export interface WorkloadGuestResponse {
  workload_id: string;
  qemu_ga: GuestChannelState;
  nodal_ga: GuestChannelState;
  guest_os?: string;
  guest_arch?: string;
  ipv4?: string[];
  observed_at: string;
  install?: GuestInstallHints;
}

export interface GuestChannelState {
  state: "ok" | "not_installed" | "stale" | "unavailable";
  version?: string;
  reason?: string;
}

export interface GuestInstallHints {
  linux?: string;
  windows?: string;
}

export interface AutomationPolicy {
  id?: string;
  name?: string;
  kind?: "storage_pressure" | "uptime_check" | "docker_fix" | "docker_script";
  action?: "enqueue_migrate_low_priority" | "check_and_recover" | "fix_unhealthy" | "run_saved_script";
  threshold_percent?: number;
  require_approval?: boolean;
  enabled?: boolean;
  target?: string;
}

export interface AutomationPolicyList {
  items: AutomationPolicy[];
}

export interface AutomationPolicyCreateRequest {
  name: string;
  kind?: string;
  action?: string;
  threshold_percent?: number;
  require_approval?: boolean;
  target?: string;
  yaml?: string;
}

export interface AutomationPolicyRun {
  id?: string;
  policy_id?: string;
  actor_id?: string;
  status?: "pending" | "succeeded" | "skipped" | "denied";
  reason?: string;
  operation_ids?: string[];
  service_identity?: string;
}

export interface AutomationPolicyRunList {
  items: AutomationPolicyRun[];
}

export interface AIProvider {
  id?: string;
  name?: string;
  kind?: "openai" | "anthropic" | "gemini" | "ollama" | "local" | "openai_compatible" | "private";
  endpoint?: string;
  model?: string;
  enabled?: boolean;
  has_credentials?: boolean;
}

export interface AIProviderList {
  items: AIProvider[];
}

export interface AIProviderCreateRequest {
  name: string;
  kind?: string;
  endpoint?: string;
  model?: string;
  api_key?: string;
}

export interface AIProfile {
  id?: string;
  name?: string;
  provider_id?: string;
  mode?: "ask" | "operate";
  grants?: string[];
}

export interface AIProfileList {
  items: AIProfile[];
}

export interface AIProfileCreateRequest {
  name: string;
  provider_id?: string;
  mode?: string;
  grants?: string[];
}

export interface AICitation {
  kind?: string;
  ref?: string;
  summary?: string;
}

export interface AIAskRequest {
  prompt: string;
  profile_id?: string;
}

export interface AIAskResponse {
  answer?: string;
  citations?: AICitation[];
  provider_status?: string;
  provider_kind?: string;
  mode?: string;
  mutate?: boolean;
  service_identity?: string;
}

export interface AIPlanStep {
  id?: string;
  ordinal?: number;
  action?: string;
  permission?: string;
  method?: string;
  path?: string;
  title?: string;
  body?: Record<string, unknown>;
  status?: string;
  reason?: string;
  operation_id?: string;
}

export interface AIPlan {
  id?: string;
  prompt?: string;
  status?: string;
  actor_type?: string;
  reason?: string;
  profile_id?: string;
  steps?: AIPlanStep[];
}

export interface AIPlanList {
  items: AIPlan[];
}

export interface AIPlanCreateRequest {
  prompt: string;
  profile_id?: string;
}

export interface LicenseStatus {
  edition: "ce";
  status: "absent" | "grace" | "unreachable" | "active";
  reason: string;
  has_key: boolean;
  key_suffix?: string;
  workloads_stopped: boolean;
  ee_blobs: boolean;
  contacts_api: boolean;
  last_checked?: string;
}

export interface LicenseActivateRequest {
  key: string;
}

export interface MigrationAdapter {
  id?: string;
  label?: string;
  role?: string;
  discovery?: boolean;
  import?: boolean;
  export?: boolean;
  export_kind?: string;
  modes?: string[];
  notes?: string;
  credential?: string;
}

export interface MigrationMode {
  id?: string;
  label?: string;
  consistency?: string;
  source_safety?: string;
  summary?: string;
  requires_ack?: boolean;
  available?: boolean;
  unavailable_reason?: string;
}

export interface MigrationSource {
  id?: string;
  adapter?: string;
  label?: string;
  endpoint?: string;
  insecure?: boolean;
  has_credentials?: boolean;
}

export interface CreateMigrationSourceRequest {
  adapter: string;
  label?: string;
  endpoint?: string;
  token?: string;
  username?: string;
  insecure?: boolean;
}

export interface MigrationSourceList {
  items: MigrationSource[];
}

export interface MigrationJob {
  id?: string;
  adapter?: string;
  direction?: string;
  state?: string;
  stage?: string;
  source_id?: string;
  operation_id?: string;
  source_untouched?: boolean;
  cancel_requested?: boolean;
  status?: Record<string, unknown>;
  plan?: Record<string, unknown>;
}

export interface MigrationStartRequest {
  adapter?: string;
  direction?: string;
  source_id?: string;
  mode?: string;
  strategy?: string;
  path?: string;
  xml_path?: string;
  format?: string;
  modes?: Record<string, unknown>;
  overrides?: Record<string, unknown>;
  identity_conflict_ack?: Record<string, unknown>;
  name?: string;
  kind?: string;
  pool_id?: string;
  network_id?: string;
  cpus?: number;
  memory_bytes?: number;
  firmware?: string;
  start_after?: boolean;
  live_ack?: Record<string, unknown>;
  mapping?: Record<string, unknown>;
  selected?: string[];
  workload_id?: string;
  export_kind?: string;
}

export interface MigrationDiagnosticsBundle {
  job?: MigrationJob;
  plan?: Record<string, unknown>;
  status?: Record<string, unknown>;
  stages?: Record<string, unknown>[];
  logs?: Record<string, unknown>[];
  events?: Record<string, unknown>[];
  mappings?: Record<string, unknown>;
  source?: Record<string, unknown>;
  destinations?: Workload[];
  health_checks?: Record<string, unknown>[];
  operation?: Record<string, unknown>;
  health?: Record<string, unknown>;
}

export interface GameBackupScope {
  include?: string[];
  exclude?: string[];
  newest?: string[];
}

export interface GameServerEnvelope {

}

export interface GameServerRequest {

}

export interface GameServerList {

}

export type GetHealthPath = "/api/v1/health";

export type GetSetupStatusPath = "/api/v1/setup/status";

export type ClaimSetupPath = "/api/v1/setup/claim";

export type LoginPath = "/api/v1/auth/login";

export type LogoutPath = "/api/v1/auth/logout";

export type GetMePath = "/api/v1/me";

export type GetMyProfilePath = "/api/v1/me/profile";

export type ChangeMyPasswordPath = "/api/v1/me/password";

export type SignOutOtherSessionsPath = "/api/v1/me/sessions/revoke-others";

export type PutMyAvatarPath = "/api/v1/me/avatar";

export type DisableMyMFAPath = "/api/v1/me/mfa/disable";

export type GetMyIPPath = "/api/v1/me/ip";

export type GetMyAllowlistPath = "/api/v1/me/ip-allowlist";

export type GetUserAvatarPath = "/api/v1/users/{id}/avatar";

export type GetUserAllowlistPath = "/api/v1/users/{id}/ip-allowlist";

export type UnlockUserPath = "/api/v1/users/{id}/unlock";

export type ResetUserMFAPath = "/api/v1/users/{id}/mfa/reset";

export type ConsoleIPRecoveryPath = "/api/v1/console/ip-recovery";

export type ConsoleSetRootPath = "/api/v1/console/set-root";

export type GetIAMSettingsPath = "/api/v1/iam/settings";

export type PutAutomationCreatorsPath = "/api/v1/iam/settings/automation-creators";

export type PutApprovalsAccessPath = "/api/v1/iam/settings/approvals-access";

export type ListApprovalsPath = "/api/v1/approvals";

export type GetApprovalPath = "/api/v1/approvals/{flow}/{version}";

export type ApproveApprovalPath = "/api/v1/approvals/{flow}/{version}/approve";

export type DenyApprovalPath = "/api/v1/approvals/{flow}/{version}/deny";

export type ListNotificationsPath = "/api/v1/notifications";

export type NotificationsUnreadCountPath = "/api/v1/notifications/unread-count";

export type MarkNotificationsReadPath = "/api/v1/notifications/read";

export type ListInstanceTemplatesPath = "/api/v1/instance-templates";

export type GetInstanceTemplatePath = "/api/v1/instance-templates/{id}";

export type SearchPath = "/api/v1/search";

export type GetSearchSettingsPath = "/api/v1/search/settings";

export type StartSearchIndexPath = "/api/v1/search/index";

export type CancelSearchIndexPath = "/api/v1/search/index/cancel";

export type ClearDeepSearchIndexPath = "/api/v1/search/index/deep";

export type CreateAgentTunnelPath = "/api/v1/cluster/agent-tunnels";

export type AgentTunnelInstallPath = "/api/v1/agent-tunnel-install/{ticket}";

export type ListResourceAccessPath = "/api/v1/iam/resource-access";

export type DeleteResourceAccessPath = "/api/v1/iam/resource-access/{id}";

export type MyResourceAccessPath = "/api/v1/me/resource-access";

export type GetNodeNicknamesPath = "/api/v1/node-nicknames";

export type GetAppearancePath = "/api/v1/settings/appearance";

export type GetMyAppearancePath = "/api/v1/me/appearance";

export type GetUserProfilePath = "/api/v1/users/{id}/profile";

export type UndoUpdateRollbackPath = "/api/v1/updates/rollback/undo";

export type WipeUpdateRollbackPath = "/api/v1/updates/rollback/wipe";

export type BulkWorkloadComponentsPath = "/api/v1/workload-extras/bulk";

export type GetTrustedProxiesPath = "/api/v1/settings/trusted-proxies";

export type ListUsersPath = "/api/v1/users";

export type GetUserPath = "/api/v1/users/{id}";

export type ResetUserPasswordPath = "/api/v1/users/{id}/password";

export type RevokeUserSessionsPath = "/api/v1/users/{id}/sessions/revoke";

export type RevokeUserTokensPath = "/api/v1/users/{id}/tokens/revoke";

export type ListRolesPath = "/api/v1/roles";

export type GetSecuritySettingsPath = "/api/v1/settings/security";

export type IamAccessPath = "/api/v1/iam/access";

export type ReorderRolesPath = "/api/v1/iam/roles/order";

export type PutIAMRolePath = "/api/v1/iam/roles/{name}";

export type PutIAMGroupPath = "/api/v1/iam/groups/{id}";

export type PatchTokenPath = "/api/v1/tokens/{id}";

export type TokenUsagePath = "/api/v1/tokens/{id}/usage";

export type RollTokenPath = "/api/v1/tokens/{id}/roll";

export type ListTokensPath = "/api/v1/tokens";

export type RevokeTokenPath = "/api/v1/tokens/revoke";

export type ListNodesPath = "/api/v1/nodes";

export type GetNodePath = "/api/v1/nodes/{id}";

export type SetDestListenPath = "/api/v1/nodes/{id}/dest-listen";

export type CheckNodePath = "/api/v1/nodes/{id}/check";

export type GetNodeUpdatePath = "/api/v1/nodes/{id}/update";

export type GetNodeHardwarePath = "/api/v1/nodes/{id}/hardware";

export type GetNodeCapabilitiesPath = "/api/v1/nodes/{id}/capabilities";

export type GetNodeMetricsPath = "/api/v1/nodes/{id}/metrics";

export type GetNodeLogsPath = "/api/v1/nodes/{id}/logs";

export type GetNodeSmartPath = "/api/v1/nodes/{id}/smart";

export type GetNodeCapacityPath = "/api/v1/nodes/{id}/capacity";

export type GetWorkloadMetricsPath = "/api/v1/workloads/{id}/metrics";

export type GetWorkloadLogsPath = "/api/v1/workloads/{id}/logs";

export type GetTimelinePath = "/api/v1/timeline";

export type ListAlertsPath = "/api/v1/alerts";

export type ListAlertChannelsPath = "/api/v1/alerts/channels";

export type ListTasksPath = "/api/v1/tasks";

export type ListEventsPath = "/api/v1/events";

export type StreamEventsPath = "/api/v1/events/stream";

export type ListStoragePoolsPath = "/api/v1/storage/pools";

export type GetStoragePoolPath = "/api/v1/storage/pools/{id}";

export type ListStorageVolumesPath = "/api/v1/storage/volumes";

export type GetStorageVolumePath = "/api/v1/storage/volumes/{id}";

export type UnlockVolumePath = "/api/v1/storage/volumes/{id}/unlock";

export type ListStorageImagesPath = "/api/v1/storage/images";

export type GetStorageImagePath = "/api/v1/storage/images/{id}";

export type ListNetworksPath = "/api/v1/networks";

export type GetNetworkPath = "/api/v1/networks/{id}";

export type ApplyNetworkPath = "/api/v1/networks/{id}/apply";

export type ListNetworkReservationsPath = "/api/v1/networks/{id}/reservations";

export type CreateNetworkVlanPath = "/api/v1/networks/vlans";

export type CreateNetworkBondPath = "/api/v1/networks/bonds";

export type CreateNetworkPolicyPath = "/api/v1/networks/policies";

export type ApplyNetworkPolicyPath = "/api/v1/networks/policies/{id}/apply";

export type CreateNetworkOverlayPath = "/api/v1/networks/overlays";

export type ListWireGuardPath = "/api/v1/cluster/wg";

export type CreateWireGuardPeerPath = "/api/v1/cluster/wg/peers";

export type OpenClusterSessionPath = "/api/v1/cluster/sessions";

export type GetClusterPath = "/api/v1/cluster";

export type DestroyClusterPath = "/api/v1/cluster/destroy";

export type GetClusterHAPath = "/api/v1/cluster/ha";

export type ConfigureHAReplicaPath = "/api/v1/cluster/ha/replica";

export type FenceClusterHAPath = "/api/v1/cluster/ha/fence";

export type PromoteClusterHAPath = "/api/v1/cluster/ha/promote";

export type GetClusterUpdatePath = "/api/v1/cluster/update";

export type ListFeaturesPath = "/api/v1/features";

export type EnableFeaturePath = "/api/v1/features/{id}/enable";

export type DisableFeaturePath = "/api/v1/features/{id}/disable";

export type ListGameServersPath = "/api/v1/game-servers";

export type GetProvisioningCapacityPath = "/api/v1/provisioning/capacity";

export type ListProvisionedServicesPath = "/api/v1/provisioning/services";

export type GetProvisionedServicePath = "/api/v1/provisioning/services/{external_id}";

export type SuspendProvisionedServicePath = "/api/v1/provisioning/services/{external_id}/suspend";

export type ResumeProvisionedServicePath = "/api/v1/provisioning/services/{external_id}/resume";

export type ReplaceProvisionedServicePath = "/api/v1/provisioning/services/{external_id}/replace";

export type ListGameNodesPath = "/api/v1/game-nodes";

export type UpdateGameNodePath = "/api/v1/game-nodes/{id}";

export type SetupGameNodePath = "/api/v1/game-nodes/{id}/setup";

export type GetGameServerRuntimePath = "/api/v1/game-servers/runtime";

export type GameServerCataloguePath = "/api/v1/game-servers/catalogue";

export type RefreshGameCataloguePath = "/api/v1/game-servers/catalogue/refresh";

export type ImportGameTemplatePath = "/api/v1/game-servers/catalogue/import";

export type ListGameSourcesPath = "/api/v1/game-servers/catalogue/sources";

export type DeleteGameSourcePath = "/api/v1/game-servers/catalogue/sources/{id}";

export type ListGameTemplatesPath = "/api/v1/game-servers/templates";

export type PreflightGameServerPath = "/api/v1/game-servers/preflight";

export type SearchGameServersPath = "/api/v1/game-servers/search";

export type GameServerFleetPath = "/api/v1/game-servers/fleet";

export type GetGameServerSettingsPath = "/api/v1/game-servers/settings";

export type SearchModpacksPath = "/api/v1/game-servers/modpacks";

export type ModpackVersionsPath = "/api/v1/game-servers/modpacks/{provider}/{id}/versions";

export type GetGameServerPrefsPath = "/api/v1/game-servers/prefs";

export type GetGameServerPath = "/api/v1/game-servers/{id}";

export type GameServerStartPath = "/api/v1/game-servers/{id}/start";

export type GameServerStopPath = "/api/v1/game-servers/{id}/stop";

export type GameServerRestartPath = "/api/v1/game-servers/{id}/restart";

export type GameServerKillPath = "/api/v1/game-servers/{id}/kill";

export type GameServerReinstallPath = "/api/v1/game-servers/{id}/reinstall";

export type GameServerDeletePath = "/api/v1/game-servers/{id}/delete";

export type GameServerFavoritePath = "/api/v1/game-servers/{id}/favorite";

export type GameServerConsolePath = "/api/v1/game-servers/{id}/console";

export type GameServerConsoleSessionPath = "/api/v1/game-servers/{id}/console/sessions";

export type GameServerTerminalSessionPath = "/api/v1/game-servers/{id}/terminal/sessions";

export type GameServerConsoleHistoryPath = "/api/v1/game-servers/{id}/console/history";

export type GameServerConsoleFavCreatePath = "/api/v1/game-servers/{id}/console/favorites";

export type GameServerConsoleFavDeletePath = "/api/v1/game-servers/{id}/console/favorites/{fid}";

export type GameServerFilesListPath = "/api/v1/game-servers/{id}/files";

export type GameServerFilesReadPath = "/api/v1/game-servers/{id}/files/content";

export type GameServerFilesMkdirPath = "/api/v1/game-servers/{id}/files/mkdir";

export type GameServerFilesDeletePath = "/api/v1/game-servers/{id}/files/delete";

export type GameServerFilesMovePath = "/api/v1/game-servers/{id}/files/move";

export type GameServerFilesDownloadPath = "/api/v1/game-servers/{id}/files/download";

export type ExtractGameServerFilePath = "/api/v1/game-servers/{id}/files/extract";

export type CompressGameServerFilesPath = "/api/v1/game-servers/{id}/files/compress";

export type ListCTLeftoversPath = "/api/v1/workloads/leftovers";

export type RemoveCTLeftoversPath = "/api/v1/workloads/leftovers/remove";

export type GetHelixPath = "/api/v1/helix";

export type PutHelixSettingsPath = "/api/v1/helix/settings";

export type PutHelixMachinesPath = "/api/v1/helix/machines";

export type CreateHelixCredentialPath = "/api/v1/helix/credentials";

export type RevokeHelixCredentialPath = "/api/v1/helix/credentials/{id}/revoke";

export type DecideHelixApprovalPath = "/api/v1/helix/approvals/{id}/{decision}";

export type GetHelixKillPath = "/api/v1/helix/kill";

export type ReleaseHelixKillPath = "/api/v1/helix/kill/release";

export type HelixActivityPath = "/api/v1/helix/activity";

export type HelixWhoamiPath = "/api/v1/helix/v1/whoami";

export type HelixMachinesPath = "/api/v1/helix/v1/machines";

export type HelixMachineGetPath = "/api/v1/helix/v1/machines/{id}";

export type HelixMachineMetricsPath = "/api/v1/helix/v1/machines/{id}/metrics";

export type HelixMachineNetworkPath = "/api/v1/helix/v1/machines/{id}/network";

export type HelixContainersPath = "/api/v1/helix/v1/machines/{id}/containers";

export type HelixContainerLogsPath = "/api/v1/helix/v1/machines/{id}/containers/{cid}/logs";

export type HelixContainerActionPath = "/api/v1/helix/v1/machines/{id}/containers/{cid}/{action}";

export type HelixServicesPath = "/api/v1/helix/v1/machines/{id}/services";

export type HelixServiceLogsPath = "/api/v1/helix/v1/machines/{id}/services/{unit}/logs";

export type HelixServiceActionPath = "/api/v1/helix/v1/machines/{id}/services/{unit}/{action}";

export type HelixExecPath = "/api/v1/helix/v1/machines/{id}/exec";

export type HelixPowerPath = "/api/v1/helix/v1/machines/{id}/power/{action}";

export type HelixProjectsPath = "/api/v1/helix/v1/projects";

export type HelixDeployPath = "/api/v1/helix/v1/projects/{id}/deploy";

export type HelixRollbackPath = "/api/v1/helix/v1/projects/{id}/rollback";

export type HelixDeploymentPath = "/api/v1/helix/v1/deployments/{id}";

export type HelixDeploymentLogPath = "/api/v1/helix/v1/deployments/{id}/log";

export type HelixApprovalGetPath = "/api/v1/helix/v1/approvals/{id}";

export type HelixEventsPath = "/api/v1/helix/v1/events";

export type GetWorkshopSyncPath = "/api/v1/game-servers/{id}/workshop-sync";

export type CheckWorkshopSyncPath = "/api/v1/game-servers/{id}/workshop-sync/check";

export type GetClaudeAgentPath = "/api/v1/claude-agent";

export type SetupClaudeAgentPath = "/api/v1/claude-agent/setup";

export type ClaudeAgentLoginPath = "/api/v1/claude-agent/login";

export type PutClaudeAgentSettingsPath = "/api/v1/claude-agent/settings";

export type PutClaudeAgentGrantsPath = "/api/v1/claude-agent/grants";

export type RestartClaudeAgentPath = "/api/v1/claude-agent/restart";

export type StartClaudeAgentPath = "/api/v1/claude-agent/start";

export type RemoveClaudeAgentPath = "/api/v1/claude-agent/remove";

export type ClaudeAgentAPIServersPath = "/api/v1/claude-agent/api/servers";

export type ClaudeAgentAPILogPath = "/api/v1/claude-agent/api/servers/{server}/log";

export type ClaudeAgentAPIConsolePath = "/api/v1/claude-agent/api/servers/{server}/console";

export type ClaudeAgentAPIRestartPath = "/api/v1/claude-agent/api/servers/{server}/restart";

export type CreateClaudeConnectionPath = "/api/v1/claude-agent/connections";

export type PutClaudeConnectionPath = "/api/v1/claude-agent/connections/{id}";

export type ClaudeConnectionLoginPath = "/api/v1/claude-agent/connections/{id}/login";

export type RestartClaudeConnectionPath = "/api/v1/claude-agent/connections/{id}/restart";

export type PairCodexConnectionPath = "/api/v1/claude-agent/connections/{id}/pair";

export type RemoveClaudeConnectionPath = "/api/v1/claude-agent/connections/{id}/remove";

export type ClaudeAgentAPIContainersPath = "/api/v1/claude-agent/api/containers";

export type ClaudeAgentAPIExecPath = "/api/v1/claude-agent/api/containers/{container}/exec";

export type ListGameServerPlayersPath = "/api/v1/game-servers/{id}/players";

export type GameServerPlayerActionPath = "/api/v1/game-servers/{id}/players/action";

export type GameServerFilesUploadPath = "/api/v1/game-servers/{id}/files/upload";

export type GameServerStartupPath = "/api/v1/game-servers/{id}/startup";

export type GameServerConfigPath = "/api/v1/game-servers/{id}/config";

export type GameServerConfigDiffPath = "/api/v1/game-servers/{id}/config/diff";

export type GameServerConfigRevertPath = "/api/v1/game-servers/{id}/config/revert";

export type GameServerNetworkPath = "/api/v1/game-servers/{id}/network";

export type GameServerResourcesPath = "/api/v1/game-servers/{id}/resources";

export type ListGameBackupsPath = "/api/v1/game-servers/{id}/backups";

export type RestoreGameBackupPath = "/api/v1/game-servers/{id}/backups/{bid}/restore";

export type GetGameBuildPath = "/api/v1/game-servers/{id}/build";

export type GetGameDatabasePath = "/api/v1/game-servers/{id}/database";

export type GetGameDatabaseCredentialsPath = "/api/v1/game-servers/{id}/database/credentials";

export type InstallGameDatabasePath = "/api/v1/game-servers/{id}/database/install";

export type StartGameDatabasePath = "/api/v1/game-servers/{id}/database/start";

export type StopGameDatabasePath = "/api/v1/game-servers/{id}/database/stop";

export type RemoveGameDatabasePath = "/api/v1/game-servers/{id}/database/remove";

export type QueryGameDatabasePath = "/api/v1/game-servers/{id}/database/query";

export type GetGameDatabaseSchemaPath = "/api/v1/game-servers/{id}/database/schema";

export type GetGameDatabaseTablePath = "/api/v1/game-servers/{id}/database/table";

export type ListGameDatabaseUsersPath = "/api/v1/game-servers/{id}/database/users";

export type DropGameDatabaseUserPath = "/api/v1/game-servers/{id}/database/users/drop";

export type SetGameDatabaseUserPasswordPath = "/api/v1/game-servers/{id}/database/users/password";

export type PutGameDatabaseGrantsPath = "/api/v1/game-servers/{id}/database/grants";

export type ListDatabasesPath = "/api/v1/databases";

export type BulkDatabasesPath = "/api/v1/databases/bulk";

export type GetGameDatabaseResourcesPath = "/api/v1/game-servers/{id}/database/resources";

export type RestartGameDatabasePath = "/api/v1/game-servers/{id}/database/restart";

export type ListGameDatabaseIndexesPath = "/api/v1/game-servers/{id}/database/indexes";

export type DropGameDatabaseIndexPath = "/api/v1/game-servers/{id}/database/indexes/drop";

export type GetGameBackupScopePath = "/api/v1/game-servers/{id}/backup-scope";

export type DeleteGameBackupPath = "/api/v1/game-servers/{id}/backups/{bid}";

export type ListGameSchedulesPath = "/api/v1/game-servers/{id}/schedules";

export type DeleteGameSchedulePath = "/api/v1/game-servers/{id}/schedules/{sid}";

export type ListGameContentPath = "/api/v1/game-servers/{id}/content";

export type SearchGameContentPath = "/api/v1/game-servers/{id}/content/search";

export type InstallGameContentPath = "/api/v1/game-servers/{id}/content/install";

export type UploadGameContentPath = "/api/v1/game-servers/{id}/content/upload";

export type BulkGameContentPath = "/api/v1/game-servers/{id}/content/bulk";

export type EnableGameContentPath = "/api/v1/game-servers/{id}/content/{cid}/enable";

export type DisableGameContentPath = "/api/v1/game-servers/{id}/content/{cid}/disable";

export type UpdateGameContentPath = "/api/v1/game-servers/{id}/content/{cid}/update";

export type UninstallGameContentPath = "/api/v1/game-servers/{id}/content/{cid}/uninstall";

export type ListGameContentProfilesPath = "/api/v1/game-servers/{id}/content/profiles";

export type ListGameUsersPath = "/api/v1/game-servers/{id}/users";

export type DeleteGameUserPath = "/api/v1/game-servers/{id}/users/{uid}";

export type GameServerActivityPath = "/api/v1/game-servers/{id}/activity";

export type GameServerTimelinePath = "/api/v1/game-servers/{id}/timeline";

export type GetGameNotesPath = "/api/v1/game-servers/{id}/notes";

export type GameServerDiagnosticsPath = "/api/v1/game-servers/{id}/diagnostics";

export type GameServerTuningPath = "/api/v1/game-servers/{id}/tuning";

export type GetDockerPath = "/api/v1/docker";

export type ListDockerPrefsPath = "/api/v1/docker/prefs";

export type GetDockerTunnelsPath = "/api/v1/docker/tunnels";

export type DockerTunnelActionPath = "/api/v1/docker/tunnels/action";

export type DockerBulkPath = "/api/v1/docker/bulk";

export type RunDockerScriptPath = "/api/v1/docker/script";

export type ListOpsJobsPath = "/api/v1/ops/jobs";

export type GetOpsJobPath = "/api/v1/ops/jobs/{id}";

export type ListSavedScriptsPath = "/api/v1/scripts";

export type UpdateSavedScriptPath = "/api/v1/scripts/{id}";

export type GetDeploySettingsPath = "/api/v1/docker/deploy/settings";

export type ListDeployProjectsPath = "/api/v1/docker/deploy/projects";

export type GetDeployProjectPath = "/api/v1/docker/deploy/projects/{id}";

export type DeployProjectPath = "/api/v1/docker/deploy/projects/{id}/deploy";

export type ListProjectDeploymentsPath = "/api/v1/docker/deploy/projects/{id}/deployments";

export type CheckDeployProjectPath = "/api/v1/docker/deploy/projects/{id}/check";

export type CheckAllDeployProjectsPath = "/api/v1/docker/deploy/check";

export type BulkDeployPath = "/api/v1/docker/deploy/bulk";

export type SetDeployWebhookPath = "/api/v1/docker/deploy/projects/{id}/webhook";

export type ListDeploymentsPath = "/api/v1/docker/deployments";

export type GetDeploymentPath = "/api/v1/docker/deployments/{id}";

export type GetDeploymentLogPath = "/api/v1/docker/deployments/{id}/log";

export type DownloadDeploymentLogPath = "/api/v1/docker/deployments/{id}/log/download";

export type CancelDeploymentPath = "/api/v1/docker/deployments/{id}/cancel";

export type ForceDeploymentPath = "/api/v1/docker/deployments/{id}/force";

export type DeployWebhookPath = "/api/v1/hooks/deploy/{id}";

export type ListUptimeMonitorsPath = "/api/v1/uptime/monitors";

export type UpdateUptimeMonitorPath = "/api/v1/uptime/monitors/{id}";

export type CheckUptimeMonitorPath = "/api/v1/uptime/monitors/{id}/check";

export type CheckAllUptimePath = "/api/v1/uptime/check";

export type ImportUptimePath = "/api/v1/uptime/import";

export type GetDockerPrunePath = "/api/v1/docker/prune";

export type PutDockerPruneSettingsPath = "/api/v1/docker/prune/settings";

export type GetDockerContainerPath = "/api/v1/docker/machines/{machine_id}/containers/{container_id}";

export type GetDockerContainerLogsPath = "/api/v1/docker/machines/{machine_id}/containers/{container_id}/logs";

export type DockerContainerActionPath = "/api/v1/docker/machines/{machine_id}/containers/{container_id}/actions";

export type CreateDockerTerminalSessionPath = "/api/v1/docker/machines/{machine_id}/containers/{container_id}/terminal/sessions";

export type GetKubernetesPath = "/api/v1/kubernetes";

export type StartKubernetesPath = "/api/v1/kubernetes/start";

export type StopKubernetesPath = "/api/v1/kubernetes/stop";

export type ListStoreAppsPath = "/api/v1/store/apps";

export type ImportStoreAppPath = "/api/v1/store/apps/import";

export type GetStoreAppPath = "/api/v1/store/apps/{id}";

export type InstallStoreAppPath = "/api/v1/store/apps/{id}/install";

export type SignStoreAppPath = "/api/v1/store/apps/{id}/sign";

export type VerifyStoreAppPath = "/api/v1/store/apps/{id}/verify";

export type GetStoreAppScansPath = "/api/v1/store/apps/{id}/scans";

export type ListStoreInstallationsPath = "/api/v1/store/installations";

export type ListStoreKeysPath = "/api/v1/store/keys";

export type RevokeStoreKeyPath = "/api/v1/store/keys/{id}/revoke";

export type GetStorePolicyPath = "/api/v1/store/policy";

export type ListAutomationPoliciesPath = "/api/v1/policies";

export type ApplyAutomationPolicyPath = "/api/v1/policies/{id}/apply";

export type ListAutomationPolicyRunsPath = "/api/v1/policy-runs";

export type ListAIProvidersPath = "/api/v1/ai/providers";

export type ListAIProfilesPath = "/api/v1/ai/profiles";

export type AskAIPath = "/api/v1/ai/ask";

export type ListAIPlansPath = "/api/v1/ai/plans";

export type GetAIPlanPath = "/api/v1/ai/plans/{id}";

export type ApproveAIPlanPath = "/api/v1/ai/plans/{id}/approve";

export type GetLicenseAliasPath = "/api/v1/license";

export type GetLicensePath = "/api/v1/settings/license";

export type ClearLicensePath = "/api/v1/settings/license/clear";

export type ListMigrationAdaptersPath = "/api/v1/migration/adapters";

export type ListMigrationModesPath = "/api/v1/migration/modes";

export type ListMigrationSourcesPath = "/api/v1/migration/sources";

export type GetMigrationSourcePath = "/api/v1/migration/sources/{id}";

export type DiscoverMigrationSourcePath = "/api/v1/migration/sources/{id}/discover";

export type AnalyzeMigrationCompatibilityPath = "/api/v1/migration/compatibility";

export type CreateMigrationPlanPath = "/api/v1/migration/plans";

export type ListMigrationJobsPath = "/api/v1/migration/jobs";

export type GetMigrationJobPath = "/api/v1/migration/jobs/{id}";

export type CancelMigrationJobPath = "/api/v1/migration/jobs/{id}/cancel";

export type RetryMigrationJobPath = "/api/v1/migration/jobs/{id}/retry";

export type GetMigrationJobDiagnosticsPath = "/api/v1/migration/jobs/{id}/diagnostics";

export type CleanupMigrationStagingPath = "/api/v1/migration/jobs/{id}/cleanup";

export type ImportMigrationDiskPath = "/api/v1/migration/import/disk";

export type ImportMigrationBundlePath = "/api/v1/migration/import/bundle";

export type ExportMigrationPath = "/api/v1/migration/export";

export type CreateJoinTokenPath = "/api/v1/cluster/join-tokens";

export type GetJoinSettingsPath = "/api/v1/cluster/join-settings";

export type JoinClusterPath = "/api/v1/cluster/join";

export type RevokeClusterNodePath = "/api/v1/cluster/nodes/{id}/revoke";

export type PreviewPlacementPath = "/api/v1/placement/preview";

export type ListNodeGroupsPath = "/api/v1/node-groups";

export type MaintainNodePath = "/api/v1/nodes/{id}/maintain";

export type ExitNodeMaintenancePath = "/api/v1/nodes/{id}/maintain/exit";

export type ListWorkloadsPath = "/api/v1/workloads";

export type ListWorkloadExtrasPath = "/api/v1/workload-extras";

export type SetupWorkloadExtrasPath = "/api/v1/workloads/{id}/setup-extras";

export type BulkDeleteWorkloadsPath = "/api/v1/workloads/bulk-delete";

export type GetWorkloadPath = "/api/v1/workloads/{id}";

export type GetWorkloadGuestPath = "/api/v1/workloads/{id}/guest";

export type StartWorkloadPath = "/api/v1/workloads/{id}/start";

export type StopWorkloadPath = "/api/v1/workloads/{id}/stop";

export type RestartWorkloadPath = "/api/v1/workloads/{id}/restart";

export type ForceStopWorkloadPath = "/api/v1/workloads/{id}/force-stop";

export type DeleteWorkloadPath = "/api/v1/workloads/{id}/delete";

export type GetWorkloadMigratePath = "/api/v1/workloads/{id}/migrate";

export type GetWorkloadMigrationDiagnosticsPath = "/api/v1/workloads/{id}/migration-diagnostics";

export type CloneWorkloadPath = "/api/v1/workloads/{id}/clone";

export type ImportWorkloadPath = "/api/v1/workloads/import";

export type ExportWorkloadPath = "/api/v1/workloads/{id}/export";

export type AttachWorkloadUSBPath = "/api/v1/workloads/{id}/usb";

export type AttachWorkloadPCIPath = "/api/v1/workloads/{id}/pci";

export type ListTemplatesPath = "/api/v1/templates";

export type DeployTemplatePath = "/api/v1/templates/{id}/deploy";

export type ListNodeUSBPath = "/api/v1/nodes/{id}/usb";

export type ListNodePCIPath = "/api/v1/nodes/{id}/pci";

export type CreateNodeTerminalSessionPath = "/api/v1/nodes/{id}/terminal/sessions";

export type CreateWorkloadConsoleSessionPath = "/api/v1/workloads/{id}/console/sessions";

export type CreateWorkloadTerminalSessionPath = "/api/v1/workloads/{id}/terminal/sessions";

export type ListIOSessionsPath = "/api/v1/io/sessions";

export type GetIOSessionPath = "/api/v1/io/sessions/{id}";

export type ConnectIOSessionPath = "/api/v1/io/sessions/{id}/ws";

export type AttachIOSessionPath = "/api/v1/io/sessions/{id}/attach";

export type EndIOSessionPath = "/api/v1/io/sessions/{id}/end";

export type ListNodeFilesPath = "/api/v1/nodes/{id}/files";

export type StatNodeFilePath = "/api/v1/nodes/{id}/files/stat";

export type DownloadNodeFilePath = "/api/v1/nodes/{id}/files/download";

export type UploadNodeFilePath = "/api/v1/nodes/{id}/files/upload";

export type MkdirNodeFilePath = "/api/v1/nodes/{id}/files/mkdir";

export type DeleteNodeFilePath = "/api/v1/nodes/{id}/files/delete";

export type MoveNodeFilePath = "/api/v1/nodes/{id}/files/move";

export type CopyNodeFilePath = "/api/v1/nodes/{id}/files/copy";

export type ChmodNodeFilePath = "/api/v1/nodes/{id}/files/chmod";

export type ChownNodeFilePath = "/api/v1/nodes/{id}/files/chown";

export type ContentNodeFilePath = "/api/v1/nodes/{id}/files/content";

export type ListWorkloadFilesPath = "/api/v1/workloads/{id}/files";

export type StatWorkloadFilePath = "/api/v1/workloads/{id}/files/stat";

export type DownloadWorkloadFilePath = "/api/v1/workloads/{id}/files/download";

export type UploadWorkloadFilePath = "/api/v1/workloads/{id}/files/upload";

export type MkdirWorkloadFilePath = "/api/v1/workloads/{id}/files/mkdir";

export type DeleteWorkloadFilePath = "/api/v1/workloads/{id}/files/delete";

export type MoveWorkloadFilePath = "/api/v1/workloads/{id}/files/move";

export type CopyWorkloadFilePath = "/api/v1/workloads/{id}/files/copy";

export type ChmodWorkloadFilePath = "/api/v1/workloads/{id}/files/chmod";

export type ChownWorkloadFilePath = "/api/v1/workloads/{id}/files/chown";

export type ContentWorkloadFilePath = "/api/v1/workloads/{id}/files/content";

export type GetLabQemuProtoPath = "/api/v1/lab/qemu-proto";

export type StopLabQemuProtoPath = "/api/v1/lab/qemu-proto/stop";

export type KillLabQemuProtoPath = "/api/v1/lab/qemu-proto/kill";

export type ListWorkloadSnapshotsPath = "/api/v1/workloads/{id}/snapshots";

export type FlattenWorkloadSnapshotsPath = "/api/v1/workloads/{id}/snapshots/flatten";

export type DeleteSnapshotPath = "/api/v1/snapshots/{id}";

export type RollbackSnapshotPath = "/api/v1/snapshots/{id}/rollback";

export type ListBackupTargetsPath = "/api/v1/backups/targets";

export type TestBackupTargetPath = "/api/v1/backups/targets/{id}/test";

export type ListBackupPoliciesPath = "/api/v1/backups/policies";

export type UpdateBackupPolicyPath = "/api/v1/backups/policies/{id}";

export type RunBackupPolicyPath = "/api/v1/backups/policies/{id}/run";

export type DeleteBackupPolicyHistoryPath = "/api/v1/backups/policies/{id}/runs";

export type ResetBackupsPath = "/api/v1/backups/reset";

export type ClearBackupPolicyQueuePath = "/api/v1/backups/policies/{id}/queue/clear";

export type DecideBackupApprovalPath = "/api/v1/backups/approvals/{id}";

export type ListBackupRunsPath = "/api/v1/backups/runs";

export type ListBackupArtifactsPath = "/api/v1/backups/artifacts";

export type GetBackupWorkspacePath = "/api/v1/backups/workspace";

export type GetBackupStoragePath = "/api/v1/backups/storage";

export type RunBackupMaintenancePath = "/api/v1/backups/workspace/maintenance";

export type RelocateBackupRepositoryPath = "/api/v1/backups/workspace/relocate";

export type GetBackupTargetUsagePath = "/api/v1/backups/targets/{id}/usage";

export type ListBackupLocationsPath = "/api/v1/backups/locations";

export type ExportBackupKeyPath = "/api/v1/backups/key/export";

export type RunBackupVerifyPath = "/api/v1/backups/workspace/verify";

export type ProtectBackupArtifactPath = "/api/v1/backups/artifacts/{id}/protect";

export type DeleteBackupArtifactPath = "/api/v1/backups/artifacts/{id}";

export type PurgeDeletedWorkloadBackupsPath = "/api/v1/backups/deleted-workloads/purge";

export type WipeBackupTargetPath = "/api/v1/backups/targets/{id}/wipe";

export type ListBackupGitHoldsPath = "/api/v1/backups/git-holds";

export type ResolveBackupGitHoldPath = "/api/v1/backups/git-holds/{workload}";

export type GetPlatformBackupPath = "/api/v1/platform-backup";

export type ListWorkloadBackupFilesPath = "/api/v1/workloads/{id}/backup-files";

export type GetWorkloadBackupRulesPath = "/api/v1/workloads/{id}/backup-rules";

export type DeleteWorkloadBackupsPath = "/api/v1/backups/workloads/{id}/delete";

export type GetLiveUpdatesPath = "/api/v1/live-updates";

export type UploadLiveUpdateBundlePath = "/api/v1/live-updates/bundles";

export type RollbackLiveUpdatePath = "/api/v1/live-updates/rollback";

export type RunPlatformBackupPath = "/api/v1/platform-backup/run";

export type VerifyPlatformBackupPath = "/api/v1/platform-backup/verify";

export type RotatePlatformBackupKeyPath = "/api/v1/platform-backup/rotate";

export type GetRecoveryStatusPath = "/api/v1/setup/recover";

export type RecoverConnectPath = "/api/v1/setup/recover/connect";

export type RecoverUnlockPath = "/api/v1/setup/recover/unlock";

export type RecoverRestorePath = "/api/v1/setup/recover/restore";

export type GetRecoveryPath = "/api/v1/recovery";

export type RestoreRecoveredWorkloadPath = "/api/v1/recovery/workloads/{id}/restore";

export type ListBackupWorkloadOptionsPath = "/api/v1/backups/workload-options";

export type SetBackupWorkloadOptionsPath = "/api/v1/backups/workload-options/{id}";

export type ListBackupRestorePointsPath = "/api/v1/backups/restore-points";

export type PreviewBackupScopePath = "/api/v1/backups/scope-preview";

export type ExportBackupDRPath = "/api/v1/backups/dr-export";

export type RunBackupPath = "/api/v1/backups/run";

export type RestoreBackupArtifactPath = "/api/v1/backups/artifacts/{id}/restore";

export type VerifyBackupArtifactPath = "/api/v1/backups/artifacts/{id}/verify";

export type RestoreBackupFilePath = "/api/v1/backups/artifacts/{id}/restore-file";

export type GetCertsPath = "/api/v1/certs";

export type GenerateCertPath = "/api/v1/certs/generate";

export type ImportCertPath = "/api/v1/certs/import";

export type AcmeCertPath = "/api/v1/certs/acme";

export type GetUpdatesPath = "/api/v1/updates";

export type CheckUpdatesPath = "/api/v1/updates/check";

export type PreflightUpdatesPath = "/api/v1/updates/preflight";

export type CheckpointUpdatesPath = "/api/v1/updates/checkpoint";

export type ApplyUpdatesPath = "/api/v1/updates/apply";

export type RollbackUpdatesPath = "/api/v1/updates/rollback";

export type EnableUpdateRepositoryPath = "/api/v1/updates/repository";

export type VerifyMfaPath = "/api/v1/auth/mfa/verify";

export type GetMfaPath = "/api/v1/mfa";

export type EnrollMfaPath = "/api/v1/mfa/enroll";

export type ConfirmMfaPath = "/api/v1/mfa/confirm";

export type ClearActivityLogPath = "/api/v1/audit/clear";

export type ListAuditPath = "/api/v1/audit";

export type ListGroupsPath = "/api/v1/groups";

export type AddGroupMemberPath = "/api/v1/groups/{id}/members";

export type BindGroupRolePath = "/api/v1/groups/{id}/roles";

export type ListServicePrincipalsPath = "/api/v1/service-principals";

export type DeleteServicePrincipalPath = "/api/v1/service-principals/{id}";

export type GetServicePrincipalReferencesPath = "/api/v1/service-principals/{id}/references";

export type RevealSecretPath = "/api/v1/secrets/reveal";

export type GetZfsRuntimePath = "/api/v1/storage/zfs";

export type ImportZfsPath = "/api/v1/storage/zfs/import";

export type CreateZfsPath = "/api/v1/storage/zfs/create";

export type GetLvmRuntimePath = "/api/v1/storage/lvm";

export type CreateLvmPath = "/api/v1/storage/lvm/create";

export type GetDatastoreRuntimePath = "/api/v1/storage/datastores";

export type CreateNfsPath = "/api/v1/storage/nfs";

export type CreateSmbPath = "/api/v1/storage/smb";

export type CreateIscsiPath = "/api/v1/storage/iscsi";

export type GetDistributedRuntimePath = "/api/v1/storage/distributed";

export type CreateDistributedOsdPath = "/api/v1/storage/distributed/osds";

export type StartDistributedOsdPath = "/api/v1/storage/distributed/osds/start";

export type StopDistributedOsdPath = "/api/v1/storage/distributed/osds/stop";

export type ListRegistriesPath = "/api/v1/registries";

export type ListStacksPath = "/api/v1/stacks";

export type ImportStackComposePath = "/api/v1/stacks/import";

export type GetStackPath = "/api/v1/stacks/{id}";

export type ApplyStackPath = "/api/v1/stacks/{id}/apply";

export type PatchStackMemberPath = "/api/v1/stacks/{id}/members/{memberId}";

export type AddOCIGroupMemberPath = "/api/v1/stacks/{id}/members";

export type OciGroupPowerPath = "/api/v1/stacks/{id}/power";

export type UpdateOCIConfigPath = "/api/v1/workloads/{id}/oci";

export type ListGpusPath = "/api/v1/gpus";

export type GetGpuRuntimePath = "/api/v1/gpus/runtime";

export type InstallGpuRuntimePath = "/api/v1/gpus/runtime/install";

export type AssignGpuPath = "/api/v1/gpus/assign";

export type UnassignGpuPath = "/api/v1/gpus/unassign";

export type ListWorkloadGpusPath = "/api/v1/workloads/{id}/gpus";

export type GetHostDiskPath = "/api/v1/host/disk";

export type GetHostDiskUsagePath = "/api/v1/host/disk/usage";

export type CleanupHostDiskPath = "/api/v1/host/disk/cleanup";

export type ReleaseHostDiskReservePath = "/api/v1/host/disk/reserve/release";

export type GetWorkloadStoragePath = "/api/v1/workloads/{id}/storage";

export type SetWorkloadMountsPath = "/api/v1/workloads/{id}/storage/mounts";

export type ResizeWorkloadMountPath = "/api/v1/workloads/{id}/storage/mounts/size";

export type WorkloadGpuDiagnosticsPath = "/api/v1/workloads/{id}/diagnostics/gpu";

export type ReapplyWorkloadGpusPath = "/api/v1/workloads/{id}/gpus/reapply";

export type ListPhysicalDisksPath = "/api/v1/physical-disks";

export type ListNodePhysicalDisksPath = "/api/v1/nodes/{id}/physical-disks";

export type AssignPhysicalDiskPath = "/api/v1/physical-disks/assign";

export type UnassignPhysicalDiskPath = "/api/v1/physical-disks/unassign";

export type ListWorkloadPhysicalDisksPath = "/api/v1/workloads/{id}/physical-disks";

export type RemoveWorkloadPhysicalDiskPath = "/api/v1/workloads/{id}/physical-disks/{device_id}/remove";

export type DeleteBackupTargetPath = "/api/v1/backups/targets/{id}";

export type DeleteTemplatePath = "/api/v1/templates/{id}";

export type DeleteGroupPath = "/api/v1/groups/{id}";

export type DeleteAlertRulePath = "/api/v1/alerts/{id}";

export type DeleteAlertChannelPath = "/api/v1/alerts/channels/{id}";

export type DeleteRegistryPath = "/api/v1/registries/{id}";

export type DeleteNodeGroupPath = "/api/v1/node-groups/{id}";

export type DeleteAutomationPolicyPath = "/api/v1/policies/{id}";

export type DeleteAIProviderPath = "/api/v1/ai/providers/{id}";

export type DeleteAIProfilePath = "/api/v1/ai/profiles/{id}";

export type DeleteNetworkVLANPath = "/api/v1/networks/vlans/{id}";

export type DeleteNetworkBondPath = "/api/v1/networks/bonds/{id}";

export type DeleteNetworkOverlayPath = "/api/v1/networks/overlays/{id}";

export type DeleteNetworkPolicyPath = "/api/v1/networks/policies/{id}";

export type DeleteWGPeerPath = "/api/v1/cluster/wg/peers/{id}";

export type ListCloudflareCredentialsPath = "/api/v1/cloudflare/credentials";

export type UpdateCloudflareCredentialPath = "/api/v1/cloudflare/credentials/{id}";

export type ValidateCloudflareCredentialPath = "/api/v1/cloudflare/credentials/{id}/validate";

export type GetCloudflareInventoryPath = "/api/v1/cloudflare/inventory";

export type ListCloudflareMachinesPath = "/api/v1/cloudflare/machines";

export type GetCloudflarePermissionsGuidePath = "/api/v1/cloudflare/permissions";

export type CreateCloudflareTunnelPath = "/api/v1/cloudflare/tunnels";

export type RenameCloudflareTunnelPath = "/api/v1/cloudflare/tunnels/{id}";

export type DeleteCloudflareTunnelPath = "/api/v1/cloudflare/tunnels/{id}/delete";

export type CloudflareConnectorPath = "/api/v1/cloudflare/tunnels/{id}/connectors";

export type UpsertCloudflareRoutePath = "/api/v1/cloudflare/routes";

export type PlanCloudflareRoutePath = "/api/v1/cloudflare/routes/plan";

export type SetCloudflareRouteEnabledPath = "/api/v1/cloudflare/routes/enabled";

export type DeleteCloudflareRoutePath = "/api/v1/cloudflare/routes/delete";

export type SyncCloudflareRouteIPPath = "/api/v1/cloudflare/routes/sync-ip";

export type DiagnoseCloudflareRoutePath = "/api/v1/cloudflare/routes/diagnose";

export type PreviewCloudflareMovePath = "/api/v1/cloudflare/move/preview";

export type MoveCloudflareRoutesPath = "/api/v1/cloudflare/move";

export type ListCloudflareR2BucketsPath = "/api/v1/cloudflare/r2/buckets";

export type DeleteCloudflareR2BucketPath = "/api/v1/cloudflare/r2/buckets/delete";

export type GetWorkloadCloudflarePath = "/api/v1/workloads/{id}/cloudflare";

export type PublishWorkloadPath = "/api/v1/workloads/{id}/cloudflare/publish";

export type ListWorkloadExtensionsPath = "/api/v1/workloads/{id}/extensions";

export type ListStorageScanTargetsPath = "/api/v1/storage/scan/targets";

export type StartStorageScanPath = "/api/v1/storage/scan";

export type GetStorageScanPath = "/api/v1/storage/scan/{id}";

export type CancelStorageScanPath = "/api/v1/storage/scan/{id}/cancel";

export type DeleteStorageScanItemsPath = "/api/v1/storage/scan/{id}/delete";

export type HostingOverviewPath = "/api/v1/hosting/overview";

export type HostingMetaPath = "/api/v1/hosting/meta";

export type HostingGetSettingsPath = "/api/v1/hosting/settings";

export type HostingNodesPath = "/api/v1/hosting/nodes";

export type HostingAdminTemplatesPath = "/api/v1/hosting/templates";

export type HostingListIntegrationsPath = "/api/v1/hosting/integrations";

export type HostingGetIntegrationPath = "/api/v1/hosting/integrations/{id}";

export type HostingSetIntegrationStatusPath = "/api/v1/hosting/integrations/{id}/status";

export type HostingTestIntegrationPath = "/api/v1/hosting/integrations/{id}/test";

export type HostingDocsPath = "/api/v1/hosting/integrations/{id}/docs";

export type HostingDocsExportPath = "/api/v1/hosting/integrations/{id}/docs/export";

export type HostingListCredentialsPath = "/api/v1/hosting/integrations/{id}/credentials";

export type HostingRotateCredentialPath = "/api/v1/hosting/credentials/{cid}/rotate";

export type HostingRevokeCredentialPath = "/api/v1/hosting/credentials/{cid}/revoke";

export type HostingListWebhooksPath = "/api/v1/hosting/integrations/{id}/webhooks";

export type HostingUpdateWebhookPath = "/api/v1/hosting/webhooks/{wid}";

export type HostingTestWebhookPath = "/api/v1/hosting/webhooks/{wid}/test";

export type HostingListDeliveriesPath = "/api/v1/hosting/deliveries";

export type HostingRetryDeliveryPath = "/api/v1/hosting/deliveries/{did}/retry";

export type HostingListPoolsPath = "/api/v1/hosting/pools";

export type HostingGetPoolPath = "/api/v1/hosting/pools/{id}";

export type HostingAdminServersPath = "/api/v1/hosting/servers";

export type HostingAdminServerPath = "/api/v1/hosting/servers/{id}";

export type HostingAdminResizePath = "/api/v1/hosting/servers/{id}/resize";

export type HostingAdminActionPath = "/api/v1/hosting/servers/{id}/{action}";

export type HostingListTasksPath = "/api/v1/hosting/tasks";

export type HostingApproveTaskPath = "/api/v1/hosting/tasks/{id}/approve";

export type HostingRejectTaskPath = "/api/v1/hosting/tasks/{id}/reject";

export type HostingListEventsPath = "/api/v1/hosting/events";

export type GetDDoSPath = "/api/v1/ddos";

export type PutDDoSSettingsPath = "/api/v1/ddos/settings";

export type CreateDDoSTargetPath = "/api/v1/ddos/targets";

export type UpdateDDoSTargetPath = "/api/v1/ddos/targets/{id}";

export type BanDDoSPath = "/api/v1/ddos/bans";

export type UnbanDDoSPath = "/api/v1/ddos/bans/{addr}";

export type ListDDoSEventsPath = "/api/v1/ddos/events";

export type ApplyDDoSPath = "/api/v1/ddos/apply";

export type GetEdgePath = "/api/v1/edge";

export type CreateEdgeForwardPath = "/api/v1/edge/forwards";

export type UpdateEdgeForwardPath = "/api/v1/edge/forwards/{id}";

export type PutEdgeNodePath = "/api/v1/edge/nodes/{id}";

export type ApplyEdgePath = "/api/v1/edge/apply";

export type GetProxiesPath = "/api/v1/proxies/{kind}";

export type UpsertProxySitePath = "/api/v1/proxies/{kind}/sites";

export type DeleteProxySitePath = "/api/v1/proxies/{kind}/sites/delete";

export type ProxyServicePath = "/api/v1/proxies/{kind}/service";

export type GetCodeholdCLIPath = "/api/v1/codehold-cli";

export type SaveCodeholdCLISettingsPath = "/api/v1/codehold-cli/settings";

export type GetCodeholdCLIRolloutPath = "/api/v1/codehold-cli/rollout";

export type GetCodeholdPath = "/api/v1/codehold";

export type DetectCodeholdPath = "/api/v1/codehold/detect";

export type ConnectCodeholdPath = "/api/v1/codehold/connect";

export type DisconnectCodeholdPath = "/api/v1/codehold/disconnect";

export type SaveCodeholdSettingsPath = "/api/v1/codehold/settings";

export type RetryCodeholdRunnerPath = "/api/v1/codehold/runners/{id}/retry";

export type DisableCodeholdPath = "/api/v1/codehold/disable";

export type GetCodeholdPendingPath = "/api/v1/codehold/pending";

export type ListAutomationFlowsPath = "/api/v1/automations/flows";

export type GetAutomationFlowPath = "/api/v1/automations/flows/{id}";

export type ValidateAutomationFlowPath = "/api/v1/automations/flows/{id}/validate";

export type PublishAutomationFlowPath = "/api/v1/automations/flows/{id}/publish";

export type EnableAutomationFlowPath = "/api/v1/automations/flows/{id}/enable";

export type DisableAutomationFlowPath = "/api/v1/automations/flows/{id}/disable";

export type CloneAutomationFlowPath = "/api/v1/automations/flows/{id}/clone";

export type ExecuteAutomationFlowPath = "/api/v1/automations/flows/{id}/execute";

export type DryRunAutomationFlowPath = "/api/v1/automations/flows/{id}/dry-run";

export type ListAutomationFlowVersionsPath = "/api/v1/automations/flows/{id}/versions";

export type ListAutomationFlowRunsPath = "/api/v1/automations/flows/{id}/runs";

export type GetAutomationWebhookPath = "/api/v1/automations/flows/{id}/webhook";

export type RotateAutomationWebhookPath = "/api/v1/automations/flows/{id}/webhook/rotate";

export type ListAutomationRunsPath = "/api/v1/automations/runs";

export type GetAutomationRunPath = "/api/v1/automations/runs/{id}";

export type CancelAutomationRunPath = "/api/v1/automations/runs/{id}/cancel";

export type RetryAutomationRunPath = "/api/v1/automations/runs/{id}/retry";

export type ApproveAutomationRunPath = "/api/v1/automations/runs/{id}/approve";

export type ListAutomationRunNodesPath = "/api/v1/automations/runs/{id}/nodes";

export type ListAutomationRunLogsPath = "/api/v1/automations/runs/{id}/logs";

export type ListAutomationConnectionsPath = "/api/v1/automations/connections";

export type PatchAutomationConnectionPath = "/api/v1/automations/connections/{id}";

export type TestAutomationConnectionPath = "/api/v1/automations/connections/{id}/test";

export type ListAutomationTargetsPath = "/api/v1/automations/targets";

export type GetAutomationCataloguePath = "/api/v1/automations/nodes";

export type ListAutomationTemplatesPath = "/api/v1/automations/templates";

export type AutomationWebhookInPath = "/api/v1/hooks/flows/{token}";
