import React, { useState } from 'react';
import { Plus, X } from 'lucide-react';
import type { Profile, SelfManagementLevel, ServerConfig, SessionInfo } from '../types';
import { api } from '../api';
import { CodeBlock } from '../components/CodeHighlight';

interface ProfilesViewProps {
  profiles: Profile[];
  servers: ServerConfig[];
  sessions: SessionInfo[];
  gatewayPort: number;
  selectedProfile: string;
  onSelectProfile: (name: string) => void;
  onRefreshAll: () => Promise<void>;
  onToast: (msg: string) => void;
}

function getInstanceNames(srv: ServerConfig): string[] {
  if (srv.instances && srv.instances.length > 0) {
    return srv.instances.map((i) => i.name);
  }
  return ['default'];
}

function profileAllowsInstance(p: Profile, srvName: string, instName: string): boolean {
  const acc = p.access?.[srvName];
  if (!acc || !acc.enabled) return false;
  if (!acc.instances || acc.instances.length === 0) return true;
  return acc.instances.includes(instName);
}

function countProfileBindings(p: Profile, servers: ServerConfig[]): number {
  let count = 0;
  for (const s of servers) {
    for (const inst of getInstanceNames(s)) {
      if (profileAllowsInstance(p, s.name, inst)) count++;
    }
  }
  return count;
}

export const ProfilesView: React.FC<ProfilesViewProps> = ({
  profiles,
  servers,
  sessions,
  gatewayPort,
  selectedProfile,
  onSelectProfile,
  onRefreshAll,
  onToast,
}) => {
  const [viewMode, setViewMode] = useState<'split' | 'matrix'>('split');
  const [snippetMode, setSnippetMode] = useState<'http' | 'cli'>('http');
  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState('');
  const [newDesc, setNewDesc] = useState('');

  const p = profiles.find((x) => x.name === selectedProfile) || profiles[0];

  const handleCreateProfile = async () => {
    if (!newName.trim()) return;
    try {
      const created = await api.createProfile({
        name: newName.trim(),
        description: newDesc.trim() || undefined,
        access: {},
        selfManagement: 'disabled',
      });
      setCreateOpen(false);
      setNewName('');
      setNewDesc('');
      await onRefreshAll();
      onSelectProfile(created.name);
      onToast(`Perfil "${created.name}" criado!`);
    } catch (err: any) {
      onToast(`Erro: ${err?.message}`);
    }
  };

  const handleDeleteProfile = async (profName: string) => {
    try {
      await api.deleteProfile(profName);
      onToast(`Perfil "${profName}" excluído`);
      await onRefreshAll();
    } catch (err: any) {
      onToast(`Bloqueado: ${err?.message}`);
    }
  };

  const handleSetGovernance = async (prof: Profile, level: SelfManagementLevel) => {
    await api.updateProfile(prof.name, { ...prof, selfManagement: level });
    onToast(`Governança de "${prof.name}" alterada para ${level}`);
    await onRefreshAll();
  };

  const handleToggleInstance = async (prof: Profile, srv: ServerConfig, instName: string) => {
    const allInsts = getInstanceNames(srv);
    const currentlyOn = profileAllowsInstance(prof, srv.name, instName);
    const nextAccess = { ...(prof.access || {}) };

    if (allInsts.length === 1) {
      nextAccess[srv.name] = { enabled: !currentlyOn };
    } else {
      const curList = allInsts.filter((i) => profileAllowsInstance(prof, srv.name, i));
      const nextList = currentlyOn
        ? curList.filter((i) => i !== instName)
        : [...curList, instName];
      if (nextList.length === 0) {
        nextAccess[srv.name] = { enabled: false };
      } else if (nextList.length === allInsts.length) {
        nextAccess[srv.name] = { enabled: true };
      } else {
        nextAccess[srv.name] = { enabled: true, instances: nextList };
      }
    }
    await api.updateProfile(prof.name, { ...prof, access: nextAccess });
    await onRefreshAll();
  };

  const handleToggleAllServer = async (prof: Profile, srv: ServerConfig) => {
    const allInsts = getInstanceNames(srv);
    const allOn = allInsts.every((i) => profileAllowsInstance(prof, srv.name, i));
    const nextAccess = { ...(prof.access || {}), [srv.name]: { enabled: !allOn } };
    await api.updateProfile(prof.name, { ...prof, access: nextAccess });
    await onRefreshAll();
  };

  const activeSessionCount = (profName: string) =>
    sessions.filter((s) => s.profileName === profName).length;

  const snippetText = p
    ? snippetMode === 'http'
      ? JSON.stringify(
          {
            mcpServers: {
              [`manager-${p.name}`]: {
                type: 'streamable-http',
                url: `http://127.0.0.1:${gatewayPort}/mcp/${p.name}`,
              },
            },
          },
          null,
          2,
        )
      : `codeway-mcp connect --profile ${p.name}`
    : '';

  return (
    <>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '16px', flexWrap: 'wrap', gap: '10px' }}>
        <div style={{ display: 'flex', gap: '6px' }}>
          <button
            type="button"
            className={`btn btn-sm ${viewMode === 'split' ? 'btn-primary' : ''}`}
            onClick={() => setViewMode('split')}
          >
            Visão por Perfil
          </button>
          <button
            type="button"
            className={`btn btn-sm ${viewMode === 'matrix' ? 'btn-primary' : ''}`}
            onClick={() => setViewMode('matrix')}
          >
            Matriz Geral
          </button>
        </div>

        <button type="button" className="btn btn-primary" onClick={() => setCreateOpen(true)}>
          <Plus size={15} />
          <span>Novo Perfil</span>
        </button>
      </div>

      {profiles.length === 0 || !p ? (
        <div className="card" style={{ textAlign: 'center', padding: '36px 20px' }}>
          <strong style={{ fontSize: '16px', display: 'block', marginBottom: '6px' }}>
            Nenhum perfil de acesso configurado
          </strong>
          <p style={{ color: 'var(--text-secondary)', marginBottom: '14px' }}>
            Crie um perfil para controlar quais servidores e instâncias cada agente pode acessar.
          </p>
          <button type="button" className="btn btn-primary" onClick={() => setCreateOpen(true)}>
            <Plus size={15} />
            <span>Criar Primeiro Perfil</span>
          </button>
        </div>
      ) : viewMode === 'matrix' ? (
        <div className="card" style={{ overflowX: 'auto' }}>
          <table className="data-table">
            <thead>
              <tr>
                <th>Servidor / Instância</th>
                {profiles.map((pr) => (
                  <th key={pr.name}>
                    <div className="mono" style={{ color: 'var(--accent)', fontSize: '13px' }}>
                      {pr.name}
                    </div>
                    <div style={{ fontWeight: 400, color: 'var(--text-secondary)' }}>
                      {pr.selfManagement || 'disabled'}
                    </div>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {servers.flatMap((s) =>
                getInstanceNames(s).map((instName) => (
                  <tr key={`${s.name}/${instName}`}>
                    <td className="mono">
                      <strong>{s.name}</strong> / {instName}
                    </td>
                    {profiles.map((pr) => {
                      const on = profileAllowsInstance(pr, s.name, instName);
                      return (
                        <td key={pr.name}>
                          <button
                            type="button"
                            className={`switch ${on ? 'on' : ''}`}
                            onClick={() => handleToggleInstance(pr, s, instName)}
                          />
                        </td>
                      );
                    })}
                  </tr>
                )),
              )}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="split-2">
          {/* LEFT PROFILE LIST */}
          <div className="card" style={{ padding: '12px' }}>
            <div style={{ fontSize: '11.5px', fontWeight: 600, color: 'var(--text-secondary)', textTransform: 'uppercase', padding: '4px 6px 10px' }}>
              Perfis ({profiles.length})
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
              {profiles.map((x) => {
                const sess = activeSessionCount(x.name);
                return (
                  <div
                    key={x.name}
                    className={`list-item ${x.name === p.name ? 'active' : ''}`}
                    onClick={() => onSelectProfile(x.name)}
                  >
                    <div>
                      <strong className="mono">{x.name}</strong>
                      <div style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
                        {countProfileBindings(x, servers)} vínculo(s)
                      </div>
                    </div>
                    {sess > 0 && <span className="badge badge-green">● {sess}</span>}
                  </div>
                );
              })}
            </div>
          </div>

          {/* RIGHT PROFILE INSPECTOR */}
          <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
            <div className="card" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '12px' }}>
              <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                  <strong className="mono" style={{ fontSize: '18px' }}>
                    {p.name}
                  </strong>
                  <span className={`badge ${activeSessionCount(p.name) > 0 ? 'badge-green' : 'badge-gray'}`}>
                    {activeSessionCount(p.name)} sessão(ões) ativa(s)
                  </span>
                </div>
                <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginTop: '3px' }}>
                  {p.description || 'Perfil de acesso One-Shot Pipeline'}
                </div>
              </div>
              <button
                type="button"
                className="btn btn-sm btn-danger"
                onClick={() => handleDeleteProfile(p.name)}
              >
                Excluir Perfil
              </button>
            </div>

            {/* Connection Snippet with Syntax Highlighting */}
            <div className="card">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px', flexWrap: 'wrap', gap: '8px' }}>
                <strong style={{ fontSize: '14px' }}>Snippet de Conexão</strong>
                <div style={{ display: 'flex', gap: '6px' }}>
                  <button
                    type="button"
                    className={`btn btn-sm ${snippetMode === 'http' ? 'btn-primary' : ''}`}
                    onClick={() => setSnippetMode('http')}
                  >
                    HTTP Gateway
                  </button>
                  <button
                    type="button"
                    className={`btn btn-sm ${snippetMode === 'cli' ? 'btn-primary' : ''}`}
                    onClick={() => setSnippetMode('cli')}
                  >
                    CLI (stdio)
                  </button>
                </div>
              </div>
              <CodeBlock
                language={snippetMode === 'http' ? 'json' : 'cli'}
                code={snippetText}
                onCopy={() => onToast('Snippet copiado para a área de transferência!')}
              />
            </div>

            {/* Governance codeway_mcp */}
            <div className="card">
              <strong style={{ fontSize: '14px', display: 'block', marginBottom: '10px' }}>
                Governança de Auto-Gerenciamento (<code className="mono">codeway_mcp</code>)
              </strong>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: '8px' }}>
                {(
                  [
                    { id: 'disabled', label: 'Desabilitado', sub: 'Padrão seguro' },
                    { id: 'readonly', label: 'Somente Leitura', sub: 'Diagnóstico e logs' },
                    { id: 'admin', label: 'Administração Completa', sub: 'Gerencia MCPs e perfis' },
                  ] as const
                ).map((g) => {
                  const active = (p.selfManagement || 'disabled') === g.id;
                  return (
                    <button
                      key={g.id}
                      type="button"
                      onClick={() => handleSetGovernance(p, g.id)}
                      style={{
                        padding: '10px',
                        borderRadius: '10px',
                        textAlign: 'left',
                        cursor: 'pointer',
                        border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border)'}`,
                        background: active ? 'var(--accent-soft)' : 'var(--bg-subtle)',
                      }}
                    >
                      <div style={{ fontWeight: 600, fontSize: '12.5px' }}>{g.label}</div>
                      <div style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>{g.sub}</div>
                    </button>
                  );
                })}
              </div>
              {p.selfManagement === 'admin' && (
                <div
                  style={{
                    marginTop: '10px',
                    padding: '9px 12px',
                    borderRadius: '9px',
                    background: 'var(--amber-soft)',
                    color: 'var(--amber)',
                    fontSize: '12px',
                  }}
                >
                  ⚠️ <strong>Trava de autoproteção ativa:</strong> o agente conectado neste perfil não pode apagar ou rebaixar o próprio perfil em uso.
                </div>
              )}
            </div>

            {/* Server & Instance Bindings */}
            <div className="card">
              <strong style={{ fontSize: '14px', display: 'block', marginBottom: '12px' }}>
                Servidores e Instâncias Vinculados
              </strong>
              <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
                {servers.map((s) => {
                  const instNames = getInstanceNames(s);
                  const allowedCount = instNames.filter((i) => profileAllowsInstance(p, s.name, i)).length;
                  const allOn = allowedCount === instNames.length;
                  const badgeTxt =
                    allowedCount === 0
                      ? 'Desvinculado'
                      : allOn
                        ? 'Todas'
                        : `Parcial (${allowedCount}/${instNames.length})`;
                  const badgeCls =
                    allowedCount === 0 ? 'badge-gray' : allOn ? 'badge-blue' : 'badge-amber';

                  return (
                    <div
                      key={s.name}
                      style={{
                        border: '1px solid var(--border)',
                        borderRadius: '12px',
                        overflow: 'hidden',
                      }}
                    >
                      <div
                        style={{
                          padding: '11px 14px',
                          display: 'flex',
                          justifyContent: 'space-between',
                          alignItems: 'center',
                          background: 'var(--bg-subtle)',
                        }}
                      >
                        <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                          <strong className="mono">{s.name}</strong>
                          <span className={`badge ${badgeCls}`}>{badgeTxt}</span>
                        </div>
                        <button
                          type="button"
                          className={`switch ${allOn ? 'on' : ''}`}
                          onClick={() => handleToggleAllServer(p, s)}
                        />
                      </div>
                      {s.instances && s.instances.length > 0 && (
                        <div
                          style={{
                            padding: '8px 14px 8px 26px',
                            display: 'flex',
                            flexDirection: 'column',
                            gap: '8px',
                            background: 'var(--bg-card)',
                          }}
                        >
                          {s.instances.map((i) => {
                            const on = profileAllowsInstance(p, s.name, i.name);
                            return (
                              <div
                                key={i.name}
                                style={{
                                  display: 'flex',
                                  justifyContent: 'space-between',
                                  alignItems: 'center',
                                }}
                              >
                                <div>
                                  <span className="mono" style={{ fontWeight: 500 }}>
                                    {i.name}
                                  </span>
                                  {i.description && (
                                    <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                                      {' '}
                                      — {i.description}
                                    </span>
                                  )}
                                </div>
                                <button
                                  type="button"
                                  className={`switch ${on ? 'on' : ''}`}
                                  onClick={() => handleToggleInstance(p, s, i.name)}
                                />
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
          </div>
        </div>
      )}

      {createOpen && (
        <div className="modal-backdrop" onClick={(e) => e.target === e.currentTarget && setCreateOpen(false)}>
          <div className="modal-box" style={{ maxWidth: '440px' }}>
            <div style={{ padding: '15px 20px', borderBottom: '1px solid var(--border)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <strong style={{ fontSize: '15px' }}>Novo Perfil de Acesso</strong>
              <button type="button" className="btn btn-sm" onClick={() => setCreateOpen(false)}>
                <X size={14} />
              </button>
            </div>
            <div style={{ padding: '16px 20px', display: 'flex', flexDirection: 'column', gap: '12px' }}>
              <label>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                  Nome do Perfil (slug) *
                </span>
                <input
                  className="input-field mono"
                  placeholder="ex: dev-local"
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                />
              </label>
              <label>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                  Descrição
                </span>
                <input
                  className="input-field"
                  placeholder="Objetivo deste perfil"
                  value={newDesc}
                  onChange={(e) => setNewDesc(e.target.value)}
                />
              </label>
            </div>
            <div style={{ padding: '12px 20px', borderTop: '1px solid var(--border)', display: 'flex', justifyContent: 'flex-end', gap: '8px', background: 'var(--bg-subtle)' }}>
              <button type="button" className="btn" onClick={() => setCreateOpen(false)}>
                Cancelar
              </button>
              <button type="button" className="btn btn-primary" onClick={handleCreateProfile}>
                Criar Perfil
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
};
