export type TransportType = 'stdio' | 'sse' | 'streamable-http';
export type LifecycleMode = 'lazy' | 'always-on';
export type SelfManagementLevel = 'disabled' | 'readonly' | 'admin';
export type InstanceState = 'online' | 'hibernated' | 'starting' | 'stopping' | 'offline';

export interface InstanceConfig {
  name: string;
  description?: string;
  cwd?: string;
  args?: string[];
  env?: Record<string, string>;
  publicEnv?: string[];
  url?: string;
  headers?: Record<string, string>;
  disabled?: boolean;
  lifecycle?: LifecycleMode;
  idleTimeoutSec?: number;
  startupTimeoutSec?: number;
}

export interface InstanceStatus {
  serverName: string;
  instanceName: string;
  state: InstanceState;
  pid?: number;
  uptimeMs?: number;
  restartCount: number;
  lastError?: string;
  missingRuntime?: string;
  lastUsedAt?: string;
  toolCount: number;
}

export interface ServerConfig {
  name: string;
  description?: string;
  sourceUrl?: string;
  type?: TransportType;
  command?: string;
  cwd?: string;
  args?: string[];
  env?: Record<string, string>;
  publicEnv?: string[];
  url?: string;
  headers?: Record<string, string>;
  disabled?: boolean;
  lifecycle?: LifecycleMode;
  idleTimeoutSec?: number;
  startupTimeoutSec?: number;
  instances?: InstanceConfig[];
  instanceStatuses?: InstanceStatus[];
}

export interface ProfileServerAccess {
  enabled: boolean;
  instances?: string[];
}

export interface SandboxLimits {
  scriptTimeoutMs: number;
  toolTimeoutMs: number;
  maxMemoryMb: number;
  maxToolCalls: number;
  maxOutputBytes: number;
}

export interface Profile {
  name: string;
  description?: string;
  access: Record<string, ProfileServerAccess>;
  selfManagement?: SelfManagementLevel;
  allowWorkflowWrite?: boolean;
  allowSkillWrite?: boolean;
  sandboxLimits?: SandboxLimits;
  allowedProfiles?: string[];
  hasToken?: boolean;
}

export interface ClientTarget {
  id: string;
  name: string;
  configPath: string;
  rootKey: string;
  defaultMode: 'http' | 'stdio';
  detected: boolean;
  connected: boolean;
}

export interface Workflow {
  name: string;
  description?: string;
  code: string;
  inputSchema?: Record<string, unknown>;
  profiles?: string[];
  tags?: string[];
  disabled?: boolean;
  updatedAt?: string;
}

export interface Skill {
  name: string;
  description?: string;
  sourceUrl?: string;
  content: string;
  raw?: string;
  profiles?: string[];
  tags?: string[];
  status?: 'active' | 'draft';
  hasPrev?: boolean;
  updatedAt?: string;
}

export interface SkillExportTarget {
  id: string;
  name: string;
  baseDir: string;
  detected: boolean;
}

export interface AIProviderConfig {
  baseUrl: string;
  apiKey?: string;
  hasApiKey?: boolean;
  model: string;
}

export type SecretProviderType = 'infisical' | 'exec';

export interface SecretProviderConfig {
  type: SecretProviderType;
  siteUrl?: string;
  projectId?: string;
  environment?: string;
  clientId?: string;
  clientSecret?: string;
  cacheTtlSec?: number;
  command?: string;
  args?: string[];
}

export interface RegistryConfig {
  id: string;
  name: string;
  type?: 'registry' | 'catalog';
  baseUrl: string;
  disabled?: boolean;
  headers?: Record<string, string>;
}

export interface RegistryEntry {
  name: string;
  title?: string;
  description?: string;
  version: string;
  websiteUrl?: string;
  repositoryUrl?: string;
  icon?: string;
  kinds: string[];
  status?: string;
  publishedAt?: string;
  category?: string;
}

export interface RegistryPage {
  items: RegistryEntry[];
  nextCursor?: string;
  total?: number;
  format?: string;
}

export interface RegistryInput {
  name: string;
  description?: string;
  placeholder?: string;
  required: boolean;
  secret: boolean;
  header?: boolean;
}

export interface RegistryInstallOption {
  id: string;
  kind: string;
  label: string;
  supported: boolean;
  reason?: string;
  runtime?: string;
  config: ServerConfig;
  inputs: RegistryInput[];
  commandLine?: string;
}

export interface RegistryDetail extends RegistryEntry {
  options: RegistryInstallOption[];
}

export interface AppSettings {
  gatewayPort: number;
  adminPort: number;
  autoStart: boolean;
  minimizeToTray: boolean;
  autoBackoff: boolean;
  theme: string;
  language?: string;
  defaultIdleMinutes: number;
  logRetentionDays: number;
  sandbox: SandboxLimits;
  ai: AIProviderConfig;
  secretProviders?: Record<string, SecretProviderConfig>;
  registries?: RegistryConfig[];
  skillsDisabled?: boolean;
}

export interface ToolInfo {
  name: string;
  description?: string;
  inputSchema?: Record<string, unknown>;
}

export interface ResourceInfo {
  uri: string;
  name: string;
  description?: string;
  mimeType?: string;
}

export interface PromptArgument {
  name: string;
  description?: string;
  required?: boolean;
}

export interface PromptInfo {
  name: string;
  description?: string;
  arguments?: PromptArgument[];
}

export interface ServerCatalog {
  tools: ToolInfo[];
  resources?: ResourceInfo[];
  prompts?: PromptInfo[];
  serverName?: string;
  version?: string;
  description?: string;
  updatedAt?: string;
}

export interface CatalogResponse {
  catalog: ServerCatalog;
  signature: string;
}

export interface SessionInfo {
  clientId: string;
  profileName: string;
  connectedAt: string;
  remoteAddr?: string;
}

export interface LogEntry {
  id: string;
  timestamp: string;
  type: string;
  profile?: string;
  server?: string;
  instance?: string;
  tool?: string;
  event?: string;
  result?: string;
  durationMs?: number;
  clientId?: string;
  details?: string;
  requestPayload?: string;
  responsePayload?: string;
}

export interface RuntimeDiagnostic {
  command: string;
  available: boolean;
  path?: string;
  usedBy: string[];
  hint?: string;
}

export interface SystemStatus {
  status: string;
  version: string;
  uptimeSec: number;
  instances: InstanceStatus[];
  connections: number;
  gatewayPort: number;
  adminPort: number;
}

export interface SearchToolItem {
  name: string;
  safeName: string;
  description?: string;
  argsType: string;
  optional?: boolean;
  inputSchema?: Record<string, unknown>;
}

export interface SearchServerGroup {
  server: string;
  namespace: string;
  description?: string;
  instances: { name: string; description?: string; state: string }[];
  tools: SearchToolItem[];
}

export interface SearchResult {
  signatures: string;
  matchCount: number;
  servers: number;
  items?: SearchServerGroup[];
}

export interface SubCallTrace {
  server: string;
  instance: string;
  tool: string;
  durationMs: number;
  success: boolean;
  error?: string;
}

export interface ExecResult {
  value: unknown;
  logs?: string[];
  calls: number;
  traces?: SubCallTrace[];
  durationMs: number;
  truncated?: boolean;
}

export interface ToolRunResponse {
  result: unknown;
  durationMs: number;
}

export type ActivityRange = 'hour' | 'day' | 'week' | 'month';

export interface ActivityBucket {
  label: string;
  oneShot: number;
  toolCalls: number;
}

export interface TokenSavings {
  totalTokensSaved: number;
  payloadTokensSaved: number;
  schemaTokensSaved: number;
  rawPayloadBytes: number;
  returnedPayloadBytes: number;
  payloadReductionPct: number;
  turnsSaved: number;
  indexedTools: number;
}

export interface ActivityMetrics {
  range: ActivityRange;
  totalOneShot: number;
  totalToolCalls: number;
  ratio: number;
  buckets: ActivityBucket[];
  tokenSavings?: TokenSavings;
}

export interface MobileAccessStatus {
  enabled: boolean;
  allowRemote: boolean;
  ip: string;
  port: number;
  baseUrl: string;
  url: string;
  pairToken?: string;
  pairExpiresAt?: string;
  activeSessions: number;
  availableIps: string[];
}
