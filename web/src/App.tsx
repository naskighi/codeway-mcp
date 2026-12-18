import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Bell,
  FileText,
  LayoutGrid,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  PlusCircle,
  Search,
  Server,
  Settings,
  Terminal,
  Users,
} from 'lucide-react';
import { api } from './api';
import type { AppSettings, LogEntry, Profile, RuntimeDiagnostic, ServerConfig, SessionInfo } from './types';
import { AddServerModal } from './components/AddServerModal';
import { DashboardView } from './views/DashboardView';
import { ServersView } from './views/ServersView';
import { ProfilesView } from './views/ProfilesView';
import { PlaygroundView } from './views/PlaygroundView';
import { LogsView } from './views/LogsView';
import { SettingsView } from './views/SettingsView';

type Route = 'dashboard' | 'servers' | 'profiles' | 'playground' | 'logs' | 'settings';

const TITLES: Record<Route, string> = {
  dashboard: 'Dashboard',
  servers: 'Servidores & Instâncias',
  profiles: 'Perfis & Vínculos',
  playground: 'One-Shot Pipeline Playground',
  logs: 'Logs, Traces & Sessões',
  settings: 'Runtimes & Ajustes',
};

const NAV: Array<{ id: Route; label: string; icon: React.ReactNode }> = [
  { id: 'dashboard', label: 'Dashboard', icon: <LayoutGrid size={17} /> },
  { id: 'servers', label: 'Servidores', icon: <Server size={17} /> },
  { id: 'profiles', label: 'Perfis', icon: <Users size={17} /> },
  { id: 'playground', label: 'Playground', icon: <Terminal size={17} /> },
  { id: 'logs', label: 'Logs e Sessões', icon: <FileText size={17} /> },
];

export default function App() {
  const [route, setRoute] = useState<Route>('dashboard');
  const [collapsed, setCollapsed] = useState(false);
  const [dark, setDark] = useState(() => localStorage.getItem('mmcp-theme') === 'dark');

  const [servers, setServers] = useState<ServerConfig[]>([]);
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [sessions, setSessions] = useState<SessionInfo[]>([]);
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [runtimes, setRuntimes] = useState<RuntimeDiagnostic[]>([]);
  const [settings, setSettings] = useState<AppSettings | null>(null);
  const [systemStatus, setSystemStatus] = useState<{ gatewayPort: number; adminPort: number } | null>(null);
  const [online, setOnline] = useState(true);

  const [selServer, setSelServer] = useState('');
  const [selInstance, setSelInstance] = useState('default');
  const [selProfile, setSelProfile] = useState('');

  const [addOpen, setAddOpen] = useState(false);
  const [alertsOpen, setAlertsOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [searchOpen, setSearchOpen] = useState(false);
  const [ssePaused, setSsePaused] = useState(false);
  const pausedRef = useRef(false);
  pausedRef.current = ssePaused;

  const [toasts, setToasts] = useState<Array<{ id: number; msg: string }>>([]);
  const toast = useCallback((msg: string) => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t, { id, msg }]);
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 3200);
  }, []);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
    localStorage.setItem('mmcp-theme', dark ? 'dark' : 'light');
  }, [dark]);

  const refreshAll = useCallback(async () => {
    try {
      const [srv, prof, conn, lg, rt, st, status] = await Promise.all([
        api.getServers(),
        api.getProfiles(),
        api.getConnections(),
        api.getLogs({ limit: 150 }),
        api.getRuntimes(),
        api.getSettings(),
        api.getSystemStatus(),
      ]);
      setServers(srv || []);
      setProfiles(prof || []);
      setSessions(conn || []);
      setLogs(lg || []);
      setRuntimes(rt || []);
      setSettings(st);
      setSystemStatus(status ? { gatewayPort: status.gatewayPort, adminPort: status.adminPort } : null);
      setOnline(true);
    } catch {
      setOnline(false);
    }
  }, []);

  useEffect(() => {
    refreshAll();
    const poll = setInterval(() => {
      api.getConnections().then(setSessions).catch(() => setOnline(false));
    }, 10000);
    return () => clearInterval(poll);
  }, [refreshAll]);

  // Real-time SSE: server lifecycle events + live logs
  useEffect(() => {
    let debounce: ReturnType<typeof setTimeout> | null = null;
    const evSrc = new EventSource('/api/events');
    evSrc.onmessage = () => {
      if (debounce) clearTimeout(debounce);
      debounce = setTimeout(() => api.getServers().then(setServers).catch(() => { }), 300);
    };
    const logSrc = new EventSource('/api/logs/stream');
    logSrc.onmessage = (e) => {
      if (pausedRef.current) return;
      try {
        const entry = JSON.parse(e.data) as LogEntry;
        setLogs((prev) => [entry, ...prev].slice(0, 300));
      } catch {
        /* ignore */
      }
    };
    return () => {
      evSrc.close();
      logSrc.close();
      if (debounce) clearTimeout(debounce);
    };
  }, []);

  useEffect(() => {
    if (!selServer && servers[0]) {
      setSelServer(servers[0].name);
      setSelInstance(servers[0].instances?.[0]?.name || 'default');
    } else if (selServer && !servers.find((s) => s.name === selServer) && servers[0]) {
      setSelServer(servers[0].name);
      setSelInstance(servers[0].instances?.[0]?.name || 'default');
    }
  }, [servers, selServer]);

  useEffect(() => {
    if ((!selProfile || !profiles.find((p) => p.name === selProfile)) && profiles[0]) setSelProfile(profiles[0].name);
  }, [profiles, selProfile]);

  const navigate = (r: Route) => {
    setRoute(r);
    setSearchOpen(false);
    // Playground: sidebar starts collapsed (icons only); user can expand manually
    setCollapsed(r === 'playground');
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        document.getElementById('global-search')?.focus();
      } else if (e.key === 'Escape') {
        setSearchOpen(false);
        setAlertsOpen(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const searchHits = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return [];
    const hits: Array<{ label: string; run: () => void }> = [];
    servers.forEach((s) => {
      if (s.name.toLowerCase().includes(q)) hits.push({ label: `Servidor: ${s.name}`, run: () => { setSelServer(s.name); setSelInstance(s.instances?.[0]?.name || 'default'); navigate('servers'); } });
      (s.instances || []).forEach((i) => {
        if (i.name.toLowerCase().includes(q)) hits.push({ label: `Instância: ${s.name}/${i.name}`, run: () => { setSelServer(s.name); setSelInstance(i.name); navigate('servers'); } });
      });
    });
    profiles.forEach((p) => {
      if (p.name.toLowerCase().includes(q)) hits.push({ label: `Perfil: ${p.name}`, run: () => { setSelProfile(p.name); navigate('profiles'); } });
    });
    (Object.keys(TITLES) as Route[]).forEach((r) => {
      if (TITLES[r].toLowerCase().includes(q)) hits.push({ label: `Tela: ${TITLES[r]}`, run: () => navigate(r) });
    });
    if ('adicionar servidor'.includes(q)) hits.push({ label: 'Ação: Adicionar Servidor', run: () => setAddOpen(true) });
    return hits.slice(0, 12);
  }, [search, servers, profiles]);

  const missingRuntimes = runtimes.filter((r) => !r.available && r.usedBy.length > 0);
  const errorInstances = servers.flatMap((s) => (s.instanceStatuses || []).filter((st) => st.lastError));
  const alertCount = missingRuntimes.length + errorInstances.length;
  const hasAi = Boolean(settings?.ai?.hasApiKey) || /localhost|127\.0\.0\.1/.test(settings?.ai?.baseUrl || '');

  return (
    <div className="app-shell" onClick={() => { setAlertsOpen(false); setSearchOpen(false); }}>
      <aside className={`sidebar ${collapsed ? 'collapsed' : ''}`}>
        <div className="brand">
          {!collapsed && (
            <div style={{ display: 'flex', alignItems: 'center', gap: '9px' }}>
              <img src="/icon.png" alt="CodewayMCP" style={{ width: '28px', height: '28px', borderRadius: '7px', flexShrink: 0 }} />
              <div>
                <div className="brand-title">Codeway<span>MCP</span></div>
                <div className="daemon-pill">
                  <span className="dot-online" style={online ? undefined : { background: 'var(--red)', boxShadow: 'none' }} />
                  <span>127.0.0.1:{systemStatus?.adminPort ?? settings?.adminPort ?? 3848}</span>
                </div>
              </div>
            </div>
          )}
          <button type="button" className="collapse-btn" title={collapsed ? 'Expandir menu' : 'Recolher menu'} onClick={(e) => { e.stopPropagation(); setCollapsed(!collapsed); }}>
            {collapsed ? <PanelLeftOpen size={15} /> : <PanelLeftClose size={15} />}
          </button>
        </div>

        {!collapsed && <div className="nav-section-label">Gerenciar</div>}
        {NAV.map((n) => (
          <button key={n.id} type="button" title={n.label} className={`nav-btn ${route === n.id ? 'active' : ''}`} onClick={() => navigate(n.id)}>
            {n.icon}
            {!collapsed && <span>{n.label}</span>}
          </button>
        ))}
        <button type="button" title="Adicionar Servidor" className="nav-btn" onClick={() => setAddOpen(true)}>
          <PlusCircle size={17} color="#60A5FA" />
          {!collapsed && <span>Adicionar Servidor</span>}
        </button>

        {!collapsed && <div className="nav-section-label">Outros</div>}
        <div className="theme-row" title="Tema Escuro" onClick={() => setDark(!dark)}>
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
            <Moon size={16} />
            {!collapsed && <span>Tema Escuro</span>}
          </div>
          {!collapsed && <button type="button" className={`switch ${dark ? 'on' : ''}`} />}
        </div>
        <button type="button" title="Runtimes & Ajustes" className={`nav-btn ${route === 'settings' ? 'active' : ''}`} onClick={() => navigate('settings')}>
          <Settings size={17} />
          {!collapsed && <span>Runtimes & Ajustes</span>}
        </button>
      </aside>

      <div className="main-area">
        <header className="topbar">
          <h1 className="page-title">{TITLES[route]}</h1>
          <div className="topbar-right" onClick={(e) => e.stopPropagation()}>
            <div className="search-wrap">
              <Search size={15} className="search-icon" />
              <input
                id="global-search"
                className="search-input"
                placeholder="Pesquisar… Ctrl+K"
                value={search}
                onChange={(e) => { setSearch(e.target.value); setSearchOpen(true); }}
                onFocus={() => setSearchOpen(true)}
              />
              {searchOpen && search.trim() && (
                <div className="search-dropdown">
                  {searchHits.length === 0 ? (
                    <div style={{ padding: '10px', fontSize: '12px', color: 'var(--text-secondary)' }}>Nenhum resultado.</div>
                  ) : (
                    searchHits.map((h, i) => (
                      <div key={i} className="list-item" onClick={() => { h.run(); setSearch(''); setSearchOpen(false); }}>{h.label}</div>
                    ))
                  )}
                </div>
              )}
            </div>

            <button type="button" className="icon-circle-btn" title="Alertas e Sessões" onClick={() => setAlertsOpen(!alertsOpen)}>
              <Bell size={17} />
              {alertCount > 0 && <span className="badge-red-dot">{alertCount}</span>}
            </button>

            <div className="gateway-chip" title="Gateway MCP" onClick={() => navigate('logs')}>
              <span className="dot-online" style={online ? undefined : { background: 'var(--red)', boxShadow: 'none' }} />
              <span>{online ? `Gateway :${systemStatus?.gatewayPort ?? settings?.gatewayPort ?? 3847}` : 'Daemon offline'}</span>
            </div>
          </div>
        </header>

        <main className="content-scroll">
          {!online && (
            <div className="card" style={{ marginBottom: '14px', background: 'var(--red-soft)', color: 'var(--red)', borderColor: 'transparent' }}>
              Não foi possível conectar ao daemon. Inicie com <code className="mono">codeway-mcp serve</code> ou <code className="mono">codeway-mcp desktop</code>.
            </div>
          )}
          {route === 'dashboard' && (
            <DashboardView servers={servers} profiles={profiles} sessions={sessions} logs={logs} runtimes={runtimes} settings={settings} onNavigate={navigate} onOpenAddServer={() => setAddOpen(true)} />
          )}
          {route === 'servers' && (
            <ServersView
              servers={servers}
              profiles={profiles}
              idleMinutes={settings?.defaultIdleMinutes ?? 15}
              selectedServer={selServer}
              selectedInstance={selInstance}
              onSelect={(s, i) => { setSelServer(s); setSelInstance(i); }}
              onRefreshAll={refreshAll}
              onOpenAddServer={() => setAddOpen(true)}
              onToast={toast}
            />
          )}
          {route === 'profiles' && (
            <ProfilesView profiles={profiles} servers={servers} sessions={sessions} gatewayPort={systemStatus?.gatewayPort ?? settings?.gatewayPort ?? 3847} selectedProfile={selProfile} onSelectProfile={setSelProfile} onRefreshAll={refreshAll} onToast={toast} />
          )}
          {route === 'playground' && <PlaygroundView profiles={profiles} onToast={toast} />}
          {route === 'logs' && (
            <LogsView logs={logs} sessions={sessions} profiles={profiles} servers={servers} paused={ssePaused} onTogglePause={() => setSsePaused(!ssePaused)} />
          )}
          {route === 'settings' && <SettingsView settings={settings} runtimes={runtimes} onRefreshAll={refreshAll} onToast={toast} />}
        </main>
      </div>

      {alertsOpen && (
        <div className="popover" onClick={(e) => e.stopPropagation()}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px' }}>
            <strong style={{ fontSize: '13px' }}>Alertas & Sessões</strong>
            <span className="badge badge-blue">{alertCount} aviso(s)</span>
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: '8px', fontSize: '12px' }}>
            {missingRuntimes.map((r) => (
              <div key={r.command} style={{ padding: '9px', borderRadius: '10px', background: 'var(--amber-soft)', color: 'var(--amber)' }}>
                <strong>Runtime ausente:</strong> <span className="mono">{r.command}</span> (usado por {r.usedBy.join(', ')})
              </div>
            ))}
            {errorInstances.map((st) => (
              <div key={`${st.serverName}/${st.instanceName}`} style={{ padding: '9px', borderRadius: '10px', background: 'var(--red-soft)', color: 'var(--red)' }}>
                <strong className="mono">{st.serverName}/{st.instanceName}:</strong> {st.lastError}
              </div>
            ))}
            <div style={{ padding: '9px', borderRadius: '10px', background: 'var(--bg-subtle)' }}>
              <strong>{sessions.length} cliente(s) conectado(s)</strong>
              {sessions.length > 0 && <>: {sessions.map((s) => s.profileName).join(', ')}</>}
            </div>
          </div>
        </div>
      )}

      <AddServerModal
        key={addOpen ? 'open' : 'closed'}
        open={addOpen}
        hasAiConfigured={hasAi}
        onClose={() => setAddOpen(false)}
        onCreated={async (name) => {
          await refreshAll();
          if (name) { setSelServer(name); setSelInstance('default'); }
          navigate('servers');
        }}
        onOpenAiSettings={() => navigate('settings')}
        onToast={toast}
      />

      <div className="toast-wrap">
        {toasts.map((t) => (
          <div key={t.id} className="toast"><span className="dot-online" /><span>{t.msg}</span></div>
        ))}
      </div>
    </div>
  );
}
