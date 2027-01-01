import React, { useEffect, useMemo, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  Code2,
  ExternalLink,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
  Square,
  Trash2,
  X,
} from 'lucide-react';
import type {
  CatalogResponse,
  InstanceConfig,
  LifecycleMode,
  Profile,
  ServerConfig,
  ToolInfo,
  TransportType,
} from '../types';
import { api } from '../api';
import { CodeBlock, CodeEditor } from '../components/CodeHighlight';
import { KeyValueEditor, type KVRow, mapToRows, rowsToMap } from '../components/KeyValueEditor';
import { useI18n } from '../i18n';
import { RunToolPanel } from '../components/RunToolPanel';

interface ServersViewProps {
  servers: ServerConfig[];
  profiles: Profile[];
  idleMinutes: number;
  selectedServer: string;
  selectedInstance: string;
  onSelect: (server: string, instance: string) => void;
  onRefreshAll: () => Promise<void>;
  onOpenAddServer: () => void;
  onToast: (msg: string) => void;
}

export const ServersView: React.FC<ServersViewProps> = ({
  servers,
  profiles,
  idleMinutes,
  selectedServer,
  selectedInstance,
  onSelect,
  onRefreshAll,
  onOpenAddServer,
  onToast,
}) => {
  const { t } = useI18n();
  const [filterText, setFilterText] = useState('');
  const [filterStatus, setFilterStatus] = useState<'all' | 'active' | 'error' | 'disabled'>('all');
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [activeTab, setActiveTab] = useState<'config' | 'ts' | 'caps' | 'console' | 'profiles' | 'json'>('config');
  const [capSubTab, setCapSubTab] = useState<'tools' | 'resources' | 'prompts'>('tools');
  const [stderrLines, setStderrLines] = useState<string[]>([]);
  const [loadingStderr, setLoadingStderr] = useState(false);

  const [catalogData, setCatalogData] = useState<CatalogResponse | null>(null);
  const [loadingCatalog, setLoadingCatalog] = useState(false);
  const [openSchemaTool, setOpenSchemaTool] = useState<string | null>(null);
  const [runningTool, setRunningTool] = useState<ToolInfo | null>(null);

  // Base server editable state
  const [baseCmd, setBaseCmd] = useState('');
  const [baseCwd, setBaseCwd] = useState('');
  const [baseArgs, setBaseArgs] = useState('');
  const [baseUrl, setBaseUrl] = useState('');
  const [baseDesc, setBaseDesc] = useState('');
  const [baseKV, setBaseKV] = useState<KVRow[]>([]);
  const [basePublicEnv, setBasePublicEnv] = useState<string[]>([]);

  // Instance editable state
  const [instDesc, setInstDesc] = useState('');
  const [instCwd, setInstCwd] = useState('');
  const [instArgs, setInstArgs] = useState('');
  const [instUrl, setInstUrl] = useState('');
  const [instKV, setInstKV] = useState<KVRow[]>([]);
  const [instPublicEnv, setInstPublicEnv] = useState<string[]>([]);

  // Raw JSON & Rename
  const [rawServerJson, setRawServerJson] = useState('');
  const [renameVal, setRenameVal] = useState('');

  // Add Instance Modal
  const [addInstOpen, setAddInstOpen] = useState(false);
  const [newInstName, setNewInstName] = useState('');
  const [newInstDesc, setNewInstDesc] = useState('');
  const [newInstLifecycle, setNewInstLifecycle] = useState<LifecycleMode>('lazy');
  const [newInstKV, setNewInstKV] = useState<KVRow[]>([]);
  const [newInstPublicEnv, setNewInstPublicEnv] = useState<string[]>([]);

  const filteredServers = useMemo(() => {
    const q = filterText.trim().toLowerCase();
    return servers.filter((s) => {
      const matchesText =
        !q ||
        s.name.toLowerCase().includes(q) ||
        (s.description || '').toLowerCase().includes(q) ||
        (s.command || '').toLowerCase().includes(q) ||
        (s.url || '').toLowerCase().includes(q);
      if (!matchesText) return false;
      const sts = s.instanceStatuses || [];
      if (filterStatus === 'active') return !s.disabled && sts.some((x) => x.state === 'online');
      if (filterStatus === 'error') return sts.some((x) => Boolean(x.lastError));
      if (filterStatus === 'disabled') return Boolean(s.disabled);
      return true;
    });
  }, [servers, filterText, filterStatus]);

  const srv = useMemo(
    () => servers.find((s) => s.name === selectedServer) || servers[0],
    [servers, selectedServer],
  );

  const effectiveInstances = useMemo(() => {
    if (!srv) return [];
    if (srv.instances && srv.instances.length > 0) return srv.instances;
    return [
      {
        name: 'default',
        description: srv.description || 'Instância padrão',
        lifecycle: srv.lifecycle || 'lazy',
      } as InstanceConfig,
    ];
  }, [srv]);

  const inst = useMemo(
    () => effectiveInstances.find((i) => i.name === selectedInstance) || effectiveInstances[0],
    [effectiveInstances, selectedInstance],
  );

  const instStatus = useMemo(
    () => srv?.instanceStatuses?.find((st) => st.instanceName === inst?.name),
    [srv, inst],
  );

  const isNamedMulti = Boolean(srv?.instances && srv.instances.length > 0);
  const transport: TransportType = (srv?.type as TransportType) || (srv?.url ? 'streamable-http' : 'stdio');

  // Sync local form fields when selected server/instance changes
  useEffect(() => {
    if (!srv || !inst) return;
    setRunningTool(null);
    setOpenSchemaTool(null);
    setBaseCmd(srv.command || '');
    setBaseCwd(srv.cwd || '');
    setBaseArgs((srv.args || []).join(' '));
    setBaseUrl(srv.url || '');
    setBaseDesc(srv.description || '');
    setBaseKV(mapToRows(transport === 'stdio' ? srv.env : srv.headers));
    setBasePublicEnv(srv.publicEnv || []);

    setInstDesc(inst.description || '');
    setInstCwd(inst.cwd || '');
    setInstArgs((inst.args || []).join(' '));
    setInstUrl(inst.url || '');
    setInstKV(mapToRows(transport === 'stdio' ? inst.env : inst.headers));
    setInstPublicEnv(inst.publicEnv || []);

    const { instanceStatuses: _st, ...cleanSrv } = srv;
    setRawServerJson(JSON.stringify(cleanSrv, null, 2));
    setRenameVal(srv.name);
  }, [srv?.name, inst?.name, srv, inst, transport]);

  // Fetch catalog & TS signature for selected server/instance
  useEffect(() => {
    if (!srv || !inst) {
      setCatalogData(null);
      return;
    }
    let cancelled = false;
    setLoadingCatalog(true);
    api
      .getCatalog(srv.name, inst.name, false)
      .then((res) => {
        if (!cancelled) setCatalogData(res);
      })
      .catch(() => {
        if (!cancelled) setCatalogData(null);
      })
      .finally(() => {
        if (!cancelled) setLoadingCatalog(false);
      });
    return () => {
      cancelled = true;
    };
  }, [srv?.name, inst?.name, instStatus?.toolCount]);

  // Poll live stderr console when Console tab is active
  useEffect(() => {
    if (!srv || !inst || activeTab !== 'console') return;
    let cancelled = false;
    const load = (showSpinner: boolean) => {
      if (showSpinner) setLoadingStderr(true);
      api
        .getInstanceLogs(srv.name, inst.name)
        .then((res) => {
          if (!cancelled) setStderrLines(res.lines || []);
        })
        .catch(() => {
          if (!cancelled) setStderrLines([]);
        })
        .finally(() => {
          if (!cancelled && showSpinner) setLoadingStderr(false);
        });
    };
    load(true);
    const id = setInterval(() => load(false), 2000);
    return () => {
      cancelled = true;
      clearInterval(id);
    };
  }, [srv?.name, inst?.name, activeTab]);

  if (!srv || !inst) {
    return (
      <div className="card" style={{ textAlign: 'center', padding: '40px 20px' }}>
        <strong style={{ fontSize: '16px', display: 'block', marginBottom: '6px' }}>
          Nenhum servidor MCP cadastrado ainda
        </strong>
        <p style={{ color: 'var(--text-secondary)', marginBottom: '16px' }}>
          Adicione seu primeiro servidor via URL/GitHub com IA, colando um JSON ou manualmente.
        </p>
        <button type="button" className="btn btn-primary" onClick={onOpenAddServer}>
          <Plus size={15} />
          <span>Adicionar Servidor</span>
        </button>
      </div>
    );
  }

  const handleToggleServerEnabled = async () => {
    const { instanceStatuses: _st, ...clean } = srv;
    await api.updateServer(srv.name, { ...clean, disabled: !srv.disabled });
    onToast(`Servidor "${srv.name}" ${srv.disabled ? 'habilitado' : 'desabilitado'}`);
    await onRefreshAll();
  };

  const handleStartStop = async () => {
    try {
      if (instStatus?.state === 'online') {
        await api.stopInstance(srv.name, inst.name);
        onToast(`Instância ${srv.name}/${inst.name} parada/hibernada`);
      } else {
        await api.startInstance(srv.name, inst.name);
        onToast(`Instância ${srv.name}/${inst.name} iniciada`);
      }
      await onRefreshAll();
      const freshCat = await api.getCatalog(srv.name, inst.name, false);
      setCatalogData(freshCat);
    } catch (err: any) {
      onToast(`Erro: ${err?.message || 'falha ao alternar instância'}`);
    }
  };

  const handleStartOAuth = async () => {
    try {
      const res = await api.startServerOAuth(srv.name, inst.name);
      window.open(res.authUrl, '_blank', 'noopener,noreferrer');
      onToast(t('srv.oauth_opened', { server: srv.name, instance: inst.name }));
    } catch (err: any) {
      onToast(t('srv.oauth_error', { error: err?.message || '' }));
    }
  };

  const handleRefreshCatalog = async () => {
    try {
      setLoadingCatalog(true);
      await api.refreshCatalog(srv.name, inst.name);
      const fresh = await api.getCatalog(srv.name, inst.name, false);
      setCatalogData(fresh);
      await onRefreshAll();
      onToast(t('srv.catalog_updated', { server: srv.name, instance: inst.name, count: fresh.catalog.tools.length }));
    } catch (err: any) {
      onToast(t('srv.catalog_error', { error: err?.message || '' }));
    } finally {
      setLoadingCatalog(false);
    }
  };

  const handleToggleLifecycle = async () => {
    const nextMode: LifecycleMode =
      (inst.lifecycle || srv.lifecycle || 'lazy') === 'always-on' ? 'lazy' : 'always-on';
    const { instanceStatuses: _st, ...clean } = srv;
    if (!isNamedMulti) {
      await api.updateServer(srv.name, { ...clean, lifecycle: nextMode });
    } else {
      await api.updateInstance(srv.name, inst.name, { ...inst, lifecycle: nextMode });
    }
    onToast(`Ciclo de vida alterado para ${nextMode === 'always-on' ? 'Sempre Ativo' : 'Lazy Start'}`);
    await onRefreshAll();
  };

  const handleSaveBase = async () => {
    const { instanceStatuses: _st, ...clean } = srv;
    const argsArr = baseArgs.split(/\s+/).map((x) => x.trim()).filter(Boolean);
    await api.updateServer(srv.name, {
      ...clean,
      description: baseDesc.trim() || undefined,
      command: transport === 'stdio' ? baseCmd.trim() : undefined,
      cwd: transport === 'stdio' ? (baseCwd.trim() || undefined) : undefined,
      args: transport === 'stdio' && argsArr.length > 0 ? argsArr : undefined,
      url: transport !== 'stdio' ? baseUrl.trim() : undefined,
      env: transport === 'stdio' ? rowsToMap(baseKV) : clean.env,
      publicEnv: transport === 'stdio' ? (basePublicEnv.length > 0 ? basePublicEnv : undefined) : clean.publicEnv,
      headers: transport !== 'stdio' ? rowsToMap(baseKV) : clean.headers,
    });
    onToast(`Configuração base de "${srv.name}" salva!`);
    await onRefreshAll();
  };

  const handleSaveInstance = async () => {
    const argsArr = instArgs.split(/\s+/).map((x) => x.trim()).filter(Boolean);
    await api.updateInstance(srv.name, inst.name, {
      ...inst,
      description: instDesc.trim() || undefined,
      cwd: transport === 'stdio' ? (instCwd.trim() || undefined) : undefined,
      args: transport === 'stdio' && argsArr.length > 0 ? argsArr : undefined,
      url: transport !== 'stdio' ? instUrl.trim() || undefined : undefined,
      env: transport === 'stdio' ? rowsToMap(instKV) : inst.env,
      publicEnv: transport === 'stdio' ? (instPublicEnv.length > 0 ? instPublicEnv : undefined) : inst.publicEnv,
      headers: transport !== 'stdio' ? rowsToMap(instKV) : inst.headers,
    });
    onToast(`Overrides da instância "${srv.name}/${inst.name}" salvos!`);
    await onRefreshAll();
  };

  const handleDeleteInstance = async () => {
    await api.deleteInstance(srv.name, inst.name);
    onToast(`Instância "${inst.name}" removida`);
    await onRefreshAll();
    onSelect(srv.name, 'default');
  };

  const handleCreateInstance = async () => {
    if (!newInstName.trim()) return;
    try {
      // If server currently had 0 named instances, optionally seed "default" or add directly
      await api.addInstance(srv.name, {
        name: newInstName.trim(),
        description: newInstDesc.trim() || undefined,
        lifecycle: newInstLifecycle,
        env: transport === 'stdio' ? rowsToMap(newInstKV) : undefined,
        publicEnv: transport === 'stdio' && newInstPublicEnv.length > 0 ? newInstPublicEnv : undefined,
        headers: transport !== 'stdio' ? rowsToMap(newInstKV) : undefined,
      });
      setAddInstOpen(false);
      onToast(`Instância "${newInstName.trim()}" adicionada em ${srv.name}!`);
      await onRefreshAll();
      setExpanded((prev) => ({ ...prev, [srv.name]: true }));
      onSelect(srv.name, newInstName.trim());
    } catch (err: any) {
      onToast(`Erro: ${err?.message}`);
    }
  };

  const handleApplyRawJson = async () => {
    try {
      const parsed = JSON.parse(rawServerJson) as ServerConfig;
      await api.updateServer(srv.name, parsed);
      onToast(`JSON aplicado em "${srv.name}"!`);
      await onRefreshAll();
    } catch (err: any) {
      onToast(`Erro ao aplicar JSON: ${err?.message}`);
    }
  };

  const handleRename = async () => {
    const target = renameVal.trim();
    if (!target || target === srv.name) return;
    try {
      await api.renameServer(srv.name, target);
      onToast(`Servidor renomeado para "${target}" (perfis atualizados)`);
      await onRefreshAll();
      onSelect(target, inst.name);
    } catch (err: any) {
      onToast(`Erro ao renomear: ${err?.message}`);
    }
  };

  const handleDeleteServer = async () => {
    if (!window.confirm(t('srv.confirm_delete', { name: srv.name }))) {
      return;
    }
    try {
      const deletedName = srv.name;
      await api.deleteServer(deletedName);
      onToast(t('srv.deleted_toast', { name: deletedName }));
      await onRefreshAll();
    } catch (err: any) {
      onToast(`Erro: ${err?.message}`);
    }
  };

  const toggleProfileInstanceAccess = async (prof: Profile) => {
    const allInstNames = effectiveInstances.map((i) => i.name);
    const curAcc = prof.access?.[srv.name];
    const currentlyAllowed =
      curAcc?.enabled &&
      (!curAcc.instances || curAcc.instances.length === 0 || curAcc.instances.includes(inst.name));

    const nextAccess = { ...(prof.access || {}) };
    if (!isNamedMulti || effectiveInstances.length === 1) {
      nextAccess[srv.name] = { enabled: !currentlyAllowed };
    } else {
      const curList =
        !curAcc?.enabled
          ? []
          : !curAcc.instances || curAcc.instances.length === 0
            ? [...allInstNames]
            : [...curAcc.instances];
      const nextList = currentlyAllowed
        ? curList.filter((x) => x !== inst.name)
        : Array.from(new Set([...curList, inst.name]));
      if (nextList.length === 0) {
        nextAccess[srv.name] = { enabled: false };
      } else if (nextList.length === allInstNames.length) {
        nextAccess[srv.name] = { enabled: true };
      } else {
        nextAccess[srv.name] = { enabled: true, instances: nextList };
      }
    }
    await api.updateProfile(prof.name, { ...prof, access: nextAccess });
    await onRefreshAll();
  };

  const tools = catalogData?.catalog?.tools || [];
  const resources = catalogData?.catalog?.resources || [];
  const prompts = catalogData?.catalog?.prompts || [];
  const effectiveLifecycle = inst.lifecycle || srv.lifecycle || 'lazy';

  return (
    <>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '10px', marginBottom: '16px', flexWrap: 'wrap' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
          <input
            className="input-field"
            style={{ width: '240px', height: '34px' }}
            placeholder="Filtrar servidor ou comando…"
            value={filterText}
            onChange={(e) => setFilterText(e.target.value)}
          />
          {(
            [
              ['all', 'Todos'],
              ['active', 'Ativos'],
              ['error', 'Com Erro'],
              ['disabled', 'Desabilitados'],
            ] as const
          ).map(([id, lbl]) => (
            <button
              key={id}
              type="button"
              className={`btn btn-sm ${filterStatus === id ? 'btn-primary' : ''}`}
              onClick={() => setFilterStatus(id)}
            >
              {lbl}
            </button>
          ))}
        </div>

        <button type="button" className="btn btn-primary" onClick={onOpenAddServer}>
          <Plus size={15} />
          <span>Adicionar Servidor</span>
        </button>
      </div>

      <div className="split-2">
        {/* LEFT TREE */}
        <div className="card" style={{ padding: '12px' }}>
          <div style={{ fontSize: '11.5px', fontWeight: 600, color: 'var(--text-secondary)', textTransform: 'uppercase', padding: '4px 8px 10px' }}>
            Servidores ({filteredServers.length})
          </div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
            {filteredServers.map((s) => {
              const hasNamed = Boolean(s.instances && s.instances.length > 0);
              const isOpen = expanded[s.name] ?? hasNamed;
              const firstInst = hasNamed ? s.instances![0].name : 'default';
              const toolTotal = Math.max(0, ...(s.instanceStatuses || []).map((x) => x.toolCount || 0));

              return (
                <div key={s.name}>
                  <div
                    className={`list-item ${srv.name === s.name && !hasNamed ? 'active' : ''}`}
                    onClick={() => onSelect(s.name, firstInst)}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: '7px', minWidth: 0 }}>
                      {hasNamed ? (
                        <span
                          onClick={(e) => {
                            e.stopPropagation();
                            setExpanded((p) => ({ ...p, [s.name]: !isOpen }));
                          }}
                          style={{ display: 'flex', alignItems: 'center', color: 'var(--text-secondary)' }}
                        >
                          {isOpen ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                        </span>
                      ) : (
                        <span style={{ width: '14px' }} />
                      )}
                      <strong className="mono" style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>
                        {s.name}
                      </strong>
                      {s.disabled && <span className="badge badge-gray">Off</span>}
                    </div>
                    <span className="badge badge-gray">{toolTotal}t</span>
                  </div>

                  {hasNamed && isOpen && (
                    <div style={{ paddingLeft: '22px', display: 'flex', flexDirection: 'column', gap: '3px', marginTop: '3px' }}>
                      {s.instances!.map((i) => {
                        const st = s.instanceStatuses?.find((x) => x.instanceName === i.name);
                        const stBadge =
                          st?.state === 'online'
                            ? { cls: 'badge-green', txt: 'Ativo' }
                            : st?.lastError
                              ? { cls: 'badge-red', txt: 'Erro' }
                              : { cls: 'badge-amber', txt: 'Lazy' };
                        return (
                          <div
                            key={i.name}
                            className={`list-item ${srv.name === s.name && inst.name === i.name ? 'active' : ''}`}
                            style={{ padding: '7px 10px' }}
                            onClick={() => onSelect(s.name, i.name)}
                          >
                            <span className="mono" style={{ fontSize: '12px' }}>
                              {i.name}
                            </span>
                            <span className={`badge ${stBadge.cls}`}>{stBadge.txt}</span>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>

        {/* RIGHT INSPECTOR */}
        <div className="card">
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'flex-start',
              flexWrap: 'wrap',
              gap: '12px',
              paddingBottom: '15px',
              borderBottom: '1px solid var(--border)',
              marginBottom: '14px',
            }}
          >
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
                <strong className="mono" style={{ fontSize: '17px' }}>
                  {srv.name} / {inst.name}
                </strong>
                <span
                  className={`badge ${
                    instStatus?.state === 'online'
                      ? 'badge-green'
                      : instStatus?.lastError
                        ? 'badge-red'
                        : 'badge-amber'
                  }`}
                >
                  {instStatus?.state === 'online'
                    ? 'Online'
                    : instStatus?.lastError
                      ? 'Com Erro'
                      : 'Hibernado (Lazy)'}
                </span>
                <span className="badge badge-gray mono">{transport}</span>
                {srv.sourceUrl && (
                  <a
                    href={srv.sourceUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="badge badge-blue"
                    style={{ textDecoration: 'none' }}
                  >
                    <span>Repositório</span>
                    <ExternalLink size={11} />
                  </a>
                )}
              </div>
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginTop: '4px' }}>
                {inst.description || srv.description || 'Sem descrição configurada'}
                {instStatus?.pid ? ` · PID ${instStatus.pid}` : ''}
              </div>
            </div>

            <div style={{ display: 'flex', gap: '7px', alignItems: 'center', flexWrap: 'wrap' }}>
              <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                {srv.disabled ? 'Desabilitado' : 'Habilitado'}
              </span>
              <button
                type="button"
                className={`switch ${!srv.disabled ? 'on' : ''}`}
                onClick={handleToggleServerEnabled}
              />
              <button type="button" className="btn btn-sm btn-primary" onClick={handleStartStop}>
                {instStatus?.state === 'online' ? <Square size={12} /> : <Play size={12} />}
                <span>{instStatus?.state === 'online' ? 'Hibernar' : 'Acordar'}</span>
              </button>
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => api.startInstance(srv.name, inst.name).then(onRefreshAll)}
                title="Reiniciar instância"
              >
                <RotateCw size={13} />
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={loadingCatalog}
                onClick={handleRefreshCatalog}
              >
                <RefreshCw size={13} />
                <span>{t('srv.catalog')}</span>
              </button>
              {(srv.type === 'streamable-http' || srv.type === 'sse') && (
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={handleStartOAuth}
                  title="OAuth 2.1 (PKCE)"
                >
                  <span>{t('srv.oauth')}</span>
                </button>
              )}
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => {
                  setNewInstName('');
                  setNewInstDesc('');
                  setNewInstKV([]);
                  setAddInstOpen(true);
                }}
              >
                <Plus size={13} />
                <span>{t('srv.new_instance')}</span>
              </button>
              <button
                type="button"
                className="btn btn-sm btn-danger"
                onClick={handleDeleteServer}
                title={t('common.delete')}
              >
                <Trash2 size={13} />
              </button>
            </div>
          </div>

          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              padding: '10px 14px',
              borderRadius: '10px',
              background: 'var(--bg-subtle)',
              marginBottom: '16px',
            }}
          >
            <strong style={{ fontSize: '12.5px' }}>
              Ciclo de Vida:{' '}
              {effectiveLifecycle === 'always-on'
                ? 'Sempre Ativo (Always-On)'
                : `Lazy Start (hiberna após ${idleMinutes} min ocioso)`}
            </strong>
            <button
              type="button"
              className={`switch ${effectiveLifecycle === 'always-on' ? 'on' : ''}`}
              onClick={handleToggleLifecycle}
            />
          </div>

          <div className="tabs-bar">
            <button
              type="button"
              className={`tab-btn ${activeTab === 'config' ? 'active' : ''}`}
              onClick={() => setActiveTab('config')}
            >
              Configuração & Herança
            </button>
            <button
              type="button"
              className={`tab-btn ${activeTab === 'ts' ? 'active' : ''}`}
              onClick={() => setActiveTab('ts')}
            >
              Assinatura TS
            </button>
            <button
              type="button"
              className={`tab-btn ${activeTab === 'caps' ? 'active' : ''}`}
              onClick={() => setActiveTab('caps')}
            >
              Capacidades ({tools.length})
            </button>
            {transport === 'stdio' && (
              <button
                type="button"
                className={`tab-btn ${activeTab === 'console' ? 'active' : ''}`}
                onClick={() => setActiveTab('console')}
              >
                Console (stderr)
              </button>
            )}
            <button
              type="button"
              className={`tab-btn ${activeTab === 'profiles' ? 'active' : ''}`}
              onClick={() => setActiveTab('profiles')}
            >
              Perfis Vinculados
            </button>
            <button
              type="button"
              className={`tab-btn ${activeTab === 'json' ? 'active' : ''}`}
              onClick={() => setActiveTab('json')}
            >
              JSON & Ações
            </button>
          </div>

          {/* TAB 1: CONFIG & INHERITANCE */}
          {activeTab === 'config' && (
            <div style={{ display: 'grid', gridTemplateColumns: isNamedMulti ? '1fr 1fr' : '1fr', gap: '14px' }}>
              <div
                style={{
                  padding: '14px',
                  borderRadius: '12px',
                  background: 'var(--bg-subtle)',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: '10px',
                }}
              >
                <div style={{ fontSize: '11.5px', fontWeight: 700, textTransform: 'uppercase', color: 'var(--text-secondary)' }}>
                  Servidor Base ({isNamedMulti ? 'Herdado pelas Instâncias' : 'Instância Padrão'})
                </div>
                {transport === 'stdio' ? (
                  <>
                    <div style={{ display: 'grid', gridTemplateColumns: '140px minmax(0, 1fr)', gap: '8px' }}>
                      <input
                        className="input-field mono"
                        placeholder="Comando"
                        value={baseCmd}
                        onChange={(e) => setBaseCmd(e.target.value)}
                      />
                      <input
                        className="input-field mono"
                        placeholder="Argumentos"
                        value={baseArgs}
                        onChange={(e) => setBaseArgs(e.target.value)}
                      />
                    </div>
                    <input
                      className="input-field mono"
                      placeholder="Diretório de trabalho (cwd, opcional)"
                      value={baseCwd}
                      onChange={(e) => setBaseCwd(e.target.value)}
                    />
                  </>
                ) : (
                  <input
                    className="input-field mono"
                    placeholder="URL remota"
                    value={baseUrl}
                    onChange={(e) => setBaseUrl(e.target.value)}
                  />
                )}
                <input
                  className="input-field"
                  placeholder="Descrição base"
                  value={baseDesc}
                  onChange={(e) => setBaseDesc(e.target.value)}
                />
                <KeyValueEditor
                  label={transport === 'stdio' ? 'Variáveis Base (Env)' : 'Headers Base'}
                  rows={baseKV}
                  onChange={setBaseKV}
                  publicKeys={transport === 'stdio' ? basePublicEnv : undefined}
                  onPublicKeysChange={transport === 'stdio' ? setBasePublicEnv : undefined}
                />
                <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                  <button type="button" className="btn btn-sm btn-primary" onClick={handleSaveBase}>
                    Salvar Servidor Base
                  </button>
                </div>
              </div>

              {isNamedMulti && (
                <div
                  style={{
                    padding: '14px',
                    borderRadius: '12px',
                    background: 'var(--bg-subtle)',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: '10px',
                  }}
                >
                  <div style={{ fontSize: '11.5px', fontWeight: 700, textTransform: 'uppercase', color: 'var(--accent)' }}>
                    Overrides da Instância ({inst.name})
                  </div>
                  <input
                    className="input-field"
                    placeholder="Descrição específica (ex: Financeiro — Leitura)"
                    value={instDesc}
                    onChange={(e) => setInstDesc(e.target.value)}
                  />
                  {transport === 'stdio' ? (
                    <>
                      <input
                        className="input-field mono"
                        placeholder="Argumentos extras desta instância (opcional)"
                        value={instArgs}
                        onChange={(e) => setInstArgs(e.target.value)}
                      />
                      <input
                        className="input-field mono"
                        placeholder="Override de cwd desta instância (opcional)"
                        value={instCwd}
                        onChange={(e) => setInstCwd(e.target.value)}
                      />
                    </>
                  ) : (
                    <input
                      className="input-field mono"
                      placeholder="Override de URL desta instância (opcional)"
                      value={instUrl}
                      onChange={(e) => setInstUrl(e.target.value)}
                    />
                  )}
                  <KeyValueEditor
                    label={transport === 'stdio' ? 'Overrides de Env' : 'Overrides de Headers'}
                    rows={instKV}
                    onChange={setInstKV}
                    publicKeys={transport === 'stdio' ? instPublicEnv : undefined}
                    onPublicKeysChange={transport === 'stdio' ? setInstPublicEnv : undefined}
                  />
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <button type="button" className="btn btn-sm btn-danger" onClick={handleDeleteInstance}>
                      Remover Instância
                    </button>
                    <button type="button" className="btn btn-sm btn-primary" onClick={handleSaveInstance}>
                      Salvar Instância
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* TAB 2: TYPESCRIPT SIGNATURE */}
          {activeTab === 'ts' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
              {catalogData?.signature ? (
                <CodeBlock
                  language="typescript"
                  maxHeight="420px"
                  code={catalogData.signature}
                  onCopy={() => onToast('Assinatura TypeScript copiada!')}
                />
              ) : (
                <div style={{ padding: '18px', borderRadius: '12px', background: 'var(--bg-subtle)', color: 'var(--text-secondary)' }}>
                  Catálogo ainda não carregado para esta instância. Clique em <strong>Catálogo</strong> ou <strong>Acordar</strong> acima para indexar as ferramentas e gerar a assinatura TypeScript.
                </div>
              )}
            </div>
          )}

          {/* TAB 3: CAPABILITIES + VIEW SCHEMA + RUN TOOL */}
          {activeTab === 'caps' && (
            <div>
              {runningTool ? (
                <RunToolPanel
                  serverName={srv.name}
                  instanceName={inst.name}
                  tool={runningTool}
                  onClose={() => setRunningTool(null)}
                  onToast={onToast}
                />
              ) : (
                <>
                  <div style={{ display: 'flex', gap: '6px', marginBottom: '12px' }}>
                    <button
                      type="button"
                      className={`btn btn-sm ${capSubTab === 'tools' ? 'btn-primary' : ''}`}
                      onClick={() => setCapSubTab('tools')}
                    >
                      Tools ({tools.length})
                    </button>
                    <button
                      type="button"
                      className={`btn btn-sm ${capSubTab === 'resources' ? 'btn-primary' : ''}`}
                      onClick={() => setCapSubTab('resources')}
                    >
                      Resources ({resources.length})
                    </button>
                    <button
                      type="button"
                      className={`btn btn-sm ${capSubTab === 'prompts' ? 'btn-primary' : ''}`}
                      onClick={() => setCapSubTab('prompts')}
                    >
                      Prompts ({prompts.length})
                    </button>
                  </div>

                  {capSubTab === 'tools' && (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
                      {tools.length === 0 ? (
                        <div style={{ color: 'var(--text-secondary)', fontSize: '12px' }}>
                          Nenhuma tool indexada ainda. Clique em <strong>Catálogo</strong> para sincronizar.
                        </div>
                      ) : (
                        tools.map((t) => {
                          const schemaExpanded = openSchemaTool === t.name;
                          return (
                            <div
                              key={t.name}
                              style={{
                                padding: '12px 14px',
                                borderRadius: '12px',
                                background: 'var(--bg-subtle)',
                                border: '1px solid var(--border)',
                                display: 'flex',
                                flexDirection: 'column',
                                gap: '10px',
                              }}
                            >
                              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: '12px', flexWrap: 'wrap' }}>
                                <div style={{ minWidth: 0, flex: 1 }}>
                                  <strong className="mono" style={{ fontSize: '13px', color: 'var(--accent)' }}>
                                    {t.name}
                                  </strong>
                                  {t.description && (
                                    <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginTop: '3px' }}>
                                      {t.description}
                                    </div>
                                  )}
                                </div>
                                <div style={{ display: 'flex', gap: '6px', flexShrink: 0 }}>
                                  <button
                                    type="button"
                                    className={`btn btn-sm ${schemaExpanded ? 'btn-primary' : ''}`}
                                    onClick={() => setOpenSchemaTool(schemaExpanded ? null : t.name)}
                                  >
                                    <Code2 size={13} />
                                    <span>{schemaExpanded ? 'Ocultar Schema' : 'Ver Schema'}</span>
                                  </button>
                                  <button
                                    type="button"
                                    className="btn btn-sm btn-primary"
                                    onClick={() => setRunningTool(t)}
                                  >
                                    <Play size={12} />
                                    <span>Executar</span>
                                  </button>
                                </div>
                              </div>

                              {schemaExpanded && (
                                <CodeBlock
                                  language="json"
                                  maxHeight="240px"
                                  code={JSON.stringify(t.inputSchema || {}, null, 2)}
                                  onCopy={() => onToast(`Schema de ${t.name} copiado!`)}
                                />
                              )}
                            </div>
                          );
                        })
                      )}
                    </div>
                  )}

                  {capSubTab === 'resources' && (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                      {resources.length === 0 ? (
                        <span style={{ color: 'var(--text-secondary)', fontSize: '12px' }}>Nenhum resource exposto.</span>
                      ) : (
                        resources.map((r) => (
                          <div key={r.uri} style={{ padding: '10px 12px', borderRadius: '10px', background: 'var(--bg-subtle)' }}>
                            <strong className="mono">{r.name}</strong>
                            <div className="mono" style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                              {r.uri} {r.mimeType ? `(${r.mimeType})` : ''}
                            </div>
                          </div>
                        ))
                      )}
                    </div>
                  )}

                  {capSubTab === 'prompts' && (
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                      {prompts.length === 0 ? (
                        <span style={{ color: 'var(--text-secondary)', fontSize: '12px' }}>Nenhum prompt exposto.</span>
                      ) : (
                        prompts.map((p) => (
                          <div key={p.name} style={{ padding: '10px 12px', borderRadius: '10px', background: 'var(--bg-subtle)' }}>
                            <strong className="mono">{p.name}</strong>
                            {p.description && <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{p.description}</div>}
                          </div>
                        ))
                      )}
                    </div>
                  )}
                </>
              )}
            </div>
          )}

          {/* TAB 3.5: LIVE STDERR CONSOLE */}
          {activeTab === 'console' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                  Saída <code className="mono">stderr</code> em tempo real (últimas 200 linhas, atualização automática)
                </span>
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => {
                    navigator.clipboard?.writeText(stderrLines.join('\n'));
                    onToast('Console stderr copiado!');
                  }}
                  disabled={stderrLines.length === 0}
                >
                  Copiar Logs
                </button>
              </div>
              {loadingStderr && stderrLines.length === 0 ? (
                <div style={{ padding: '16px', borderRadius: '12px', background: 'var(--bg-subtle)', color: 'var(--text-secondary)', fontSize: '12.5px' }}>
                  Carregando logs...
                </div>
              ) : stderrLines.length === 0 ? (
                <div style={{ padding: '18px', borderRadius: '12px', background: 'var(--bg-subtle)', color: 'var(--text-secondary)', fontSize: '12.5px' }}>
                  Nenhuma saída em <code className="mono">stderr</code> registrada para esta instância ainda.
                </div>
              ) : (
                <CodeBlock
                  language="cli"
                  maxHeight="420px"
                  code={stderrLines.join('\n')}
                  onCopy={() => onToast('Console stderr copiado!')}
                />
              )}
            </div>
          )}

          {/* TAB 4: LINKED PROFILES */}
          {activeTab === 'profiles' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              {profiles.length === 0 ? (
                <span style={{ color: 'var(--text-secondary)', fontSize: '12px' }}>Nenhum perfil cadastrado.</span>
              ) : (
                profiles.map((p) => {
                  const acc = p.access?.[srv.name];
                  const allowed =
                    Boolean(acc?.enabled) &&
                    (!acc?.instances || acc.instances.length === 0 || acc.instances.includes(inst.name));
                  return (
                    <div
                      key={p.name}
                      style={{
                        display: 'flex',
                        justifyContent: 'space-between',
                        alignItems: 'center',
                        padding: '10px 12px',
                        borderRadius: '10px',
                        background: 'var(--bg-subtle)',
                      }}
                    >
                      <div>
                        <strong className="mono">{p.name}</strong>
                        <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                          {p.description || 'Sem descrição'} — acesso a <code className="mono">{srv.name}/{inst.name}</code>
                        </div>
                      </div>
                      <button
                        type="button"
                        className={`switch ${allowed ? 'on' : ''}`}
                        onClick={() => toggleProfileInstanceAccess(p)}
                      />
                    </div>
                  );
                })
              )}
            </div>
          )}

          {/* TAB 5: JSON & DANGER ACTIONS */}
          {activeTab === 'json' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
              {(instStatus?.lastError || instStatus?.missingRuntime) && (
                <div
                  className="selectable"
                  style={{
                    padding: '10px 12px',
                    borderRadius: '10px',
                    background: 'var(--red-soft)',
                    color: 'var(--red)',
                    fontSize: '12px',
                  }}
                >
                  <strong>Diagnóstico / Último erro:</strong>{' '}
                  {instStatus.lastError || `Runtime ausente: ${instStatus.missingRuntime}`}
                </div>
              )}

              <CodeEditor
                language="json"
                minHeight="190px"
                maxHeight="320px"
                value={rawServerJson}
                onChange={setRawServerJson}
              />

              <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                <button type="button" className="btn btn-sm btn-primary" onClick={handleApplyRawJson}>
                  Aplicar JSON no Servidor
                </button>
              </div>

              <div
                style={{
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  gap: '10px',
                  flexWrap: 'wrap',
                  paddingTop: '12px',
                  borderTop: '1px solid var(--border)',
                }}
              >
                <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
                  <input
                    className="input-field mono"
                    style={{ width: '190px', height: '32px' }}
                    value={renameVal}
                    onChange={(e) => setRenameVal(e.target.value)}
                  />
                  <button type="button" className="btn btn-sm" onClick={handleRename}>
                    Renomear (cascata)
                  </button>
                </div>
                <button type="button" className="btn btn-sm btn-danger" onClick={handleDeleteServer}>
                  Excluir Servidor
                </button>
              </div>
            </div>
          )}
        </div>
      </div>

      {/* MODAL: ADD NAMED INSTANCE */}
      {addInstOpen && (
        <div className="modal-backdrop" onClick={(e) => e.target === e.currentTarget && setAddInstOpen(false)}>
          <div className="modal-box" style={{ maxWidth: '520px' }}>
            <div style={{ padding: '15px 20px', borderBottom: '1px solid var(--border)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <strong style={{ fontSize: '15px' }}>Nova Instância em {srv.name}</strong>
              <button type="button" className="btn btn-sm" onClick={() => setAddInstOpen(false)}>
                <X size={14} />
              </button>
            </div>
            <div style={{ padding: '16px 20px', display: 'flex', flexDirection: 'column', gap: '12px', overflowY: 'auto' }}>
              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '10px' }}>
                <label>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                    Nome da Instância (slug) *
                  </span>
                  <input
                    className="input-field mono"
                    placeholder="ex: banco-b"
                    value={newInstName}
                    onChange={(e) => setNewInstName(e.target.value)}
                  />
                </label>
                <label>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                    Ciclo de Vida
                  </span>
                  <select
                    className="input-field"
                    value={newInstLifecycle}
                    onChange={(e) => setNewInstLifecycle(e.target.value as LifecycleMode)}
                  >
                    <option value="lazy">Lazy Start</option>
                    <option value="always-on">Sempre Ativo</option>
                  </select>
                </label>
              </div>
              <label>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                  Descrição de Contexto
                </span>
                <input
                  className="input-field"
                  placeholder="ex: Analytics — Data Warehouse"
                  value={newInstDesc}
                  onChange={(e) => setNewInstDesc(e.target.value)}
                />
              </label>
              <KeyValueEditor
                label={transport === 'stdio' ? 'Overrides de Env desta Instância' : 'Overrides de Headers'}
                rows={newInstKV}
                onChange={setNewInstKV}
                publicKeys={transport === 'stdio' ? newInstPublicEnv : undefined}
                onPublicKeysChange={transport === 'stdio' ? setNewInstPublicEnv : undefined}
              />
            </div>
            <div style={{ padding: '12px 20px', borderTop: '1px solid var(--border)', display: 'flex', justifyContent: 'flex-end', gap: '8px', background: 'var(--bg-subtle)' }}>
              <button type="button" className="btn" onClick={() => setAddInstOpen(false)}>
                Cancelar
              </button>
              <button type="button" className="btn btn-primary" onClick={handleCreateInstance}>
                Criar Instância
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
};
