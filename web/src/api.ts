import type {
  AppSettings,
  RegistryDetail,
  RegistryPage,
  CatalogResponse,
  ExecResult,
  InstanceConfig,
  LogEntry,
  MobileAccessStatus,
  Profile,
  RuntimeDiagnostic,
  SearchResult,
  ServerConfig,
  SessionInfo,
  SystemStatus,
  ToolRunResponse,
} from './types';

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...(init?.headers || {}),
    },
  });
  if (res.status === 204) {
    return undefined as T;
  }
  const text = await res.text();
  let parsed: any = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = text;
    }
  }
  if (!res.ok) {
    const msg = parsed?.error?.message || (typeof parsed === 'string' ? parsed : `HTTP ${res.status}`);
    const err = new Error(msg) as Error & { code?: string; result?: unknown };
    err.code = parsed?.error?.code;
    if (parsed?.result !== undefined) {
      err.result = parsed.result;
    }
    throw err;
  }
  return parsed as T;
}

export const api = {
  getAuthStatus: () => request<{ authRequired: boolean; authenticated: boolean }>('/api/auth/status'),
  login: (password: string) =>
    request<{ ok: boolean }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),
  pair: (token: string) =>
    request<{ ok: boolean }>('/api/auth/pair', {
      method: 'POST',
      body: JSON.stringify({ token }),
    }),
  logout: () => request<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),

  getMobileAccess: () => request<MobileAccessStatus>('/api/mobile-access'),
  enableMobileAccess: (ip?: string) =>
    request<MobileAccessStatus>('/api/mobile-access/enable', {
      method: 'POST',
      body: JSON.stringify(ip ? { ip } : {}),
    }),
  disableMobileAccess: () =>
    request<MobileAccessStatus>('/api/mobile-access/disable', { method: 'POST' }),
  refreshMobileAccessToken: () =>
    request<MobileAccessStatus>('/api/mobile-access/refresh-token', { method: 'POST' }),

  getSystemStatus: () => request<SystemStatus>('/api/system/status'),
  getRuntimes: () => request<RuntimeDiagnostic[]>('/api/system/runtimes'),
  restartDaemon: () => request<{ ok: boolean }>('/api/system/restart', { method: 'POST' }),
  selfRestart: () => request<{ ok: boolean; mode: 'respawn' | 'exit' }>('/api/system/self-restart', { method: 'POST' }),
  shutdownDaemon: () => request<{ ok: boolean }>('/api/system/shutdown', { method: 'POST' }),

  getServers: () => request<ServerConfig[]>('/api/servers'),
  createServer: (srv: ServerConfig) =>
    request<ServerConfig>('/api/servers', { method: 'POST', body: JSON.stringify(srv) }),
  updateServer: (name: string, srv: ServerConfig) =>
    request<ServerConfig>(`/api/servers/${encodeURIComponent(name)}`, {
      method: 'PUT',
      body: JSON.stringify(srv),
    }),
  renameServer: (name: string, newName: string) =>
    request<ServerConfig>(`/api/servers/${encodeURIComponent(name)}/rename`, {
      method: 'POST',
      body: JSON.stringify({ newName }),
    }),
  deleteServer: (name: string) =>
    request<void>(`/api/servers/${encodeURIComponent(name)}`, { method: 'DELETE' }),

  importServersJson: (rawJson: string, name?: string) =>
    request<{ results: Array<{ name: string; ok: boolean; error?: string }> }>('/api/servers/import', {
      method: 'POST',
      body: JSON.stringify({ rawJson, name: name || '' }),
    }),
  extractServerFromUrl: (url: string, install = false, name?: string) =>
    request<{ server: ServerConfig; installed: boolean }>('/api/servers/extract-url', {
      method: 'POST',
      body: JSON.stringify({ url, install, name: name || '' }),
    }),

  addInstance: (server: string, inst: InstanceConfig) =>
    request<InstanceConfig>(`/api/servers/${encodeURIComponent(server)}/instances`, {
      method: 'POST',
      body: JSON.stringify(inst),
    }),
  updateInstance: (server: string, instName: string, inst: InstanceConfig) =>
    request<InstanceConfig>(
      `/api/servers/${encodeURIComponent(server)}/instances/${encodeURIComponent(instName)}`,
      { method: 'PUT', body: JSON.stringify(inst) },
    ),
  deleteInstance: (server: string, instName: string) =>
    request<void>(
      `/api/servers/${encodeURIComponent(server)}/instances/${encodeURIComponent(instName)}`,
      { method: 'DELETE' },
    ),

  startInstance: (server: string, instance = 'default') =>
    request<{ ok: boolean }>(
      `/api/servers/${encodeURIComponent(server)}/start?instance=${encodeURIComponent(instance)}`,
      { method: 'POST' },
    ),
  stopInstance: (server: string, instance = 'default') =>
    request<{ ok: boolean }>(
      `/api/servers/${encodeURIComponent(server)}/stop?instance=${encodeURIComponent(instance)}`,
      { method: 'POST' },
    ),
  refreshCatalog: (server: string, instance = 'default') =>
    request<unknown>(
      `/api/servers/${encodeURIComponent(server)}/refresh?instance=${encodeURIComponent(instance)}`,
      { method: 'POST' },
    ),
  getCatalog: (server: string, instance = 'default', refresh = false) =>
    request<CatalogResponse>(
      `/api/servers/${encodeURIComponent(server)}/catalog?instance=${encodeURIComponent(instance)}${refresh ? '&refresh=1' : ''}`,
    ),
  getInstanceLogs: (server: string, instance = 'default') =>
    request<{ lines: string[] }>(
      `/api/servers/${encodeURIComponent(server)}/logs?instance=${encodeURIComponent(instance)}`,
    ),
  runTool: (server: string, tool: string, instance: string, args: Record<string, unknown>) =>
    request<ToolRunResponse>(
      `/api/servers/${encodeURIComponent(server)}/tools/${encodeURIComponent(tool)}/run?instance=${encodeURIComponent(instance)}`,
      { method: 'POST', body: JSON.stringify({ arguments: args }) },
    ),

  getProfiles: () => request<Profile[]>('/api/profiles'),
  createProfile: (prof: Profile) =>
    request<Profile>('/api/profiles', { method: 'POST', body: JSON.stringify(prof) }),
  updateProfile: (name: string, prof: Profile) =>
    request<Profile>(`/api/profiles/${encodeURIComponent(name)}`, {
      method: 'PUT',
      body: JSON.stringify(prof),
    }),
  deleteProfile: (name: string) =>
    request<void>(`/api/profiles/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  generateProfileToken: (name: string) =>
    request<{ profile: string; token: string }>(`/api/profiles/${encodeURIComponent(name)}/token`, {
      method: 'POST',
    }),
  revokeProfileToken: (name: string) =>
    request<void>(`/api/profiles/${encodeURIComponent(name)}/token`, { method: 'DELETE' }),
  getProfileClients: (name: string) =>
    request<import('./types').ClientTarget[]>(`/api/profiles/${encodeURIComponent(name)}/clients`),
  connectProfileClient: (name: string, clientId: string, mode?: 'http' | 'stdio') =>
    request<{ ok: boolean; clientId: string; mode: string; configPath: string; backupPath?: string }>(
      `/api/profiles/${encodeURIComponent(name)}/connect-client`,
      {
        method: 'POST',
        body: JSON.stringify({ clientId, mode }),
      },
    ),

  getWorkflows: () => request<import('./types').Workflow[]>('/api/workflows'),
  saveWorkflow: (wf: import('./types').Workflow) =>
    request<import('./types').Workflow>('/api/workflows', {
      method: 'POST',
      body: JSON.stringify(wf),
    }),
  updateWorkflow: (name: string, wf: import('./types').Workflow) =>
    request<import('./types').Workflow>(`/api/workflows/${encodeURIComponent(name)}`, {
      method: 'PUT',
      body: JSON.stringify(wf),
    }),
  deleteWorkflow: (name: string) =>
    request<void>(`/api/workflows/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  runWorkflow: (name: string, profile: string, args: Record<string, unknown> = {}) =>
    request<ExecResult>(`/api/workflows/${encodeURIComponent(name)}/run`, {
      method: 'POST',
      body: JSON.stringify({ profile, args }),
    }),

  getSkills: () => request<import('./types').Skill[]>('/api/skills'),
  saveSkill: (sk: import('./types').Skill) =>
    request<import('./types').Skill>('/api/skills', {
      method: 'POST',
      body: JSON.stringify(sk),
    }),
  updateSkill: (name: string, sk: import('./types').Skill) =>
    request<import('./types').Skill>(`/api/skills/${encodeURIComponent(name)}`, {
      method: 'PUT',
      body: JSON.stringify(sk),
    }),
  deleteSkill: (name: string) =>
    request<void>(`/api/skills/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  restoreSkill: (name: string) =>
    request<import('./types').Skill>(`/api/skills/${encodeURIComponent(name)}/restore`, {
      method: 'POST',
    }),
  getSkillExportTargets: () =>
    request<import('./types').SkillExportTarget[]>('/api/skills/export-targets'),
  exportSkill: (name: string, targetId: string) =>
    request<{ ok: boolean; targetId: string; destPath: string; backupPath?: string }>(
      `/api/skills/${encodeURIComponent(name)}/export`,
      { method: 'POST', body: JSON.stringify({ targetId }) },
    ),
  extractSkillFromUrl: (url: string, install = false, name?: string) =>
    request<{ skill: import('./types').Skill; installed: boolean }>('/api/skills/extract-url', {
      method: 'POST',
      body: JSON.stringify({ url, install, name: name || '' }),
    }),

  getConnections: () => request<SessionInfo[]>('/api/connections'),

  searchTools: (profile: string, query: string, server = '', limit = 40) =>
    request<SearchResult>('/api/codemode/search', {
      method: 'POST',
      body: JSON.stringify({ profile, query, server, limit }),
    }),
  executeCode: (profile: string, code: string, timeoutMs?: number) =>
    request<ExecResult>('/api/codemode/execute', {
      method: 'POST',
      body: JSON.stringify({ profile, code, timeoutMs: timeoutMs || 0 }),
    }),

  getLogs: (params?: {
    profile?: string;
    server?: string;
    type?: string;
    result?: string;
    limit?: number;
  }) => {
    const qs = new URLSearchParams();
    if (params?.profile) qs.set('profile', params.profile);
    if (params?.server) qs.set('server', params.server);
    if (params?.type) qs.set('type', params.type);
    if (params?.result) qs.set('result', params.result);
    qs.set('limit', String(params?.limit || 100));
    return request<LogEntry[]>(`/api/logs?${qs.toString()}`);
  },

  getActivityMetrics: (range: 'hour' | 'day' | 'week' | 'month') =>
    request<import('./types').ActivityMetrics>(`/api/metrics/activity?range=${encodeURIComponent(range)}`),

  startServerOAuth: (name: string, instance?: string) =>
    request<{ authUrl: string; server: string; instance: string }>(
      `/api/servers/${encodeURIComponent(name)}/oauth/start`,
      {
        method: 'POST',
        body: JSON.stringify({ instance: instance || 'default' }),
      },
    ),

  getSettings: () => request<AppSettings>('/api/settings'),
  saveSettings: (cfg: AppSettings) =>
    request<AppSettings>('/api/settings', { method: 'PUT', body: JSON.stringify(cfg) }),
  listRegistryServers: (id: string, search: string, cursor?: string, limit = 30) =>
    request<RegistryPage>(
      `/api/registries/${encodeURIComponent(id)}/servers?limit=${limit}&search=${encodeURIComponent(search)}${
        cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''
      }`,
    ),
  getRegistryServer: (id: string, name: string, version = 'latest') =>
    request<RegistryDetail>(
      `/api/registries/${encodeURIComponent(id)}/server?name=${encodeURIComponent(name)}&version=${encodeURIComponent(version)}`,
    ),
  testRegistry: (id: string) =>
    request<{ ok: boolean; error?: string }>(`/api/registries/${encodeURIComponent(id)}/test`, { method: 'POST', body: '{}' }),
  testSecretProvider: (name: string) =>
    request<{ ok: boolean; error?: string }>(`/api/secret-providers/${encodeURIComponent(name)}/test`, {
      method: 'POST',
      body: '{}',
    }),
  listSecretKeys: (name: string, path: string, env?: string) =>
    request<{ keys: string[]; folders?: string[] }>(
      `/api/secret-providers/${encodeURIComponent(name)}/keys?path=${encodeURIComponent(path || '/')}${
        env ? `&env=${encodeURIComponent(env)}` : ''
      }`,
    ),
  getI18n: (lang?: string) =>
    request<{
      language: string;
      localesDir: string;
      available: Array<{ code: string; name: string; custom: boolean }>;
      messages: Record<string, string>;
    }>(lang ? `/api/i18n?lang=${encodeURIComponent(lang)}` : '/api/i18n'),

  exportBackup: (opts?: { includeSecrets?: boolean; password?: string }) =>
    opts?.includeSecrets
      ? request<unknown>('/api/config/export', {
          method: 'POST',
          body: JSON.stringify({ includeSecrets: true, password: opts.password || '' }),
        })
      : request<{ servers: ServerConfig[]; profiles: Profile[]; settings: AppSettings }>('/api/config/export'),
  importBackup: (payload: unknown, password?: string) =>
    request<{ ok: boolean; serversImported?: number; profilesImported?: number; settingsImported?: boolean }>('/api/config/import', {
      method: 'POST',
      body: JSON.stringify(password !== undefined ? { backup: payload, password } : payload),
    }),

  // Update endpoints
  checkForUpdate: () =>
    request<{
      currentVersion: string;
      latestVersion: string;
      updateAvailable: boolean;
      releaseNotes?: string;
      releaseUrl?: string;
      publishedAt?: string;
      downloadUrl?: string;
      assetName?: string;
      assetSize?: number;
    }>('/api/system/update/check'),

  applyUpdate: (force = false) =>
    request<{
      updated: boolean;
      previousVersion?: string;
      newVersion?: string;
      currentVersion?: string;
      message: string;
    }>('/api/system/update/apply', {
      method: 'POST',
      body: JSON.stringify({ force }),
    }),
};
