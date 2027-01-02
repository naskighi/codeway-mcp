import React, { useEffect, useState } from 'react';
import { Check, Plug, Plus, X } from 'lucide-react';
import type { ClientTarget, Profile, SelfManagementLevel, ServerConfig, SessionInfo, Skill, Workflow } from '../types';
import { api } from '../api';
import { CodeBlock } from '../components/CodeHighlight';
import { useI18n } from '../i18n';

interface ProfilesViewProps {
  profiles: Profile[];
  servers: ServerConfig[];
  sessions: SessionInfo[];
  gatewayPort: number;
  selectedProfile: string;
  skillsDisabled?: boolean;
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
  skillsDisabled = false,
  onSelectProfile,
  onRefreshAll,
  onToast,
}) => {
  const { t } = useI18n();
  const [viewMode, setViewMode] = useState<'split' | 'matrix'>('split');
  const [matrixTab, setMatrixTab] = useState<'servers' | 'workflows' | 'skills'>('servers');
  const [workflows, setWorkflows] = useState<Workflow[]>([]);
  const [skills, setSkills] = useState<Skill[]>([]);
  const [snippetMode, setSnippetMode] = useState<'http' | 'cli'>('http');
  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState('');
  const [newDesc, setNewDesc] = useState('');
  const [revealedToken, setRevealedToken] = useState<{ profile: string; token: string } | null>(null);
  const [clients, setClients] = useState<ClientTarget[]>([]);
  const [connectingId, setConnectingId] = useState<string | null>(null);

  const p = profiles.find((x) => x.name === selectedProfile) || profiles[0];

  useEffect(() => {
    if (viewMode !== 'matrix') return;
    api.getWorkflows().then((res) => setWorkflows(res || [])).catch(() => setWorkflows([]));
    if (!skillsDisabled) {
      api.getSkills().then((res) => setSkills(res || [])).catch(() => setSkills([]));
    } else {
      setSkills([]);
    }
  }, [viewMode, skillsDisabled]);

  const itemAllowsProfile = (allowedList: string[] | undefined, profName: string) =>
    !allowedList || allowedList.length === 0 || allowedList.includes(profName);

  const toggleNextProfiles = (current: string[] | undefined, profName: string): string[] | undefined => {
    const allNames = profiles.map((x) => x.name);
    const curList = !current || current.length === 0 ? allNames : current;
    const exists = curList.includes(profName);
    const next = exists ? curList.filter((x) => x !== profName) : [...curList, profName];
    if (next.length === allNames.length) return undefined; // empty = all profiles
    return next;
  };

  const handleToggleWorkflowProfile = async (wf: Workflow, profName: string) => {
    const nextProfiles = toggleNextProfiles(wf.profiles, profName);
    if (nextProfiles && nextProfiles.length === 0) {
      onToast('Deixe pelo menos 1 perfil habilitado (ou desative o workflow).');
      return;
    }
    try {
      const updated = await api.updateWorkflow(wf.name, { ...wf, profiles: nextProfiles });
      setWorkflows((prev) => prev.map((x) => (x.name === wf.name ? updated : x)));
    } catch (e: any) {
      onToast(`Erro ao atualizar workflow: ${e?.message}`);
    }
  };

  const handleToggleSkillProfile = async (sk: Skill, profName: string) => {
    const nextProfiles = toggleNextProfiles(sk.profiles, profName);
    if (nextProfiles && nextProfiles.length === 0) {
      onToast('Deixe pelo menos 1 perfil habilitado (ou exclua a skill).');
      return;
    }
    try {
      const updated = await api.updateSkill(sk.name, { ...sk, profiles: nextProfiles });
      setSkills((prev) => prev.map((x) => (x.name === sk.name ? updated : x)));
    } catch (e: any) {
      onToast(`Erro ao atualizar skill: ${e?.message}`);
    }
  };

  useEffect(() => {
    if (!p?.name) {
      setClients([]);
      return;
    }
    let cancelled = false;
    api
      .getProfileClients(p.name)
      .then((res) => {
        if (!cancelled) setClients(res || []);
      })
      .catch(() => {
        if (!cancelled) setClients([]);
      });
    return () => {
      cancelled = true;
    };
  }, [p?.name]);

  const handleConnectClient = async (c: ClientTarget) => {
    if (!p) return;
    setConnectingId(c.id);
    try {
      const res = await api.connectProfileClient(p.name, c.id, c.defaultMode);
      const updated = await api.getProfileClients(p.name);
      setClients(updated || []);
      onToast(
        res.backupPath
          ? `${c.name} conectado! Backup salvo em ${res.backupPath}`
          : `${c.name} conectado em ${res.configPath}`,
      );
    } catch (err: any) {
      onToast(`Erro ao conectar ${c.name}: ${err?.message}`);
    } finally {
      setConnectingId(null);
    }
  };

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
    try {
      await api.updateProfile(prof.name, { ...prof, selfManagement: level });
      onToast(`Governança de "${prof.name}" alterada para ${level}`);
      await onRefreshAll();
    } catch (err: any) {
      onToast(`Erro: ${err?.message}`);
    }
  };

  const selfMgmtRank = (level?: SelfManagementLevel) =>
    level === 'admin' ? 2 : level === 'readonly' ? 1 : 0;

  const handleToggleAllowedProfile = async (prof: Profile, targetName: string) => {
    const cur = prof.allowedProfiles || [];
    const next = cur.includes(targetName)
      ? cur.filter((x) => x !== targetName)
      : [...cur, targetName];
    try {
      await api.updateProfile(prof.name, { ...prof, allowedProfiles: next });
      onToast(`Perfis delegáveis de "${prof.name}" atualizados`);
      await onRefreshAll();
    } catch (err: any) {
      onToast(`Erro: ${err?.message}`);
    }
  };

  const handleGenerateToken = async (profName: string) => {
    try {
      const res = await api.generateProfileToken(profName);
      setRevealedToken(res);
      onToast(`Novo Bearer token gerado para "${profName}"`);
      await onRefreshAll();
    } catch (err: any) {
      onToast(`Erro ao gerar token: ${err?.message}`);
    }
  };

  const handleRevokeToken = async (profName: string) => {
    try {
      await api.revokeProfileToken(profName);
      if (revealedToken?.profile === profName) setRevealedToken(null);
      onToast(`Token revogado para "${profName}"`);
      await onRefreshAll();
    } catch (err: any) {
      onToast(`Erro ao revogar token: ${err?.message}`);
    }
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
            {t('prof.view_by_profile')}
          </button>
          <button
            type="button"
            className={`btn btn-sm ${viewMode === 'matrix' ? 'btn-primary' : ''}`}
            onClick={() => setViewMode('matrix')}
          >
            {t('prof.view_matrix')}
          </button>
        </div>

        <button type="button" className="btn btn-primary" onClick={() => setCreateOpen(true)}>
          <Plus size={15} />
          <span>{t('prof.new_profile')}</span>
        </button>
      </div>

      {profiles.length === 0 || !p ? (
        <div className="card" style={{ textAlign: 'center', padding: '36px 20px' }}>
          <strong style={{ fontSize: '16px', display: 'block', marginBottom: '6px' }}>
            {t('prof.none')}
          </strong>
          <p style={{ color: 'var(--text-secondary)', marginBottom: '14px' }}>
            {t('prof.none')}
          </p>
          <button type="button" className="btn btn-primary" onClick={() => setCreateOpen(true)}>
            <Plus size={15} />
            <span>{t('prof.new_profile')}</span>
          </button>
        </div>
      ) : viewMode === 'matrix' ? (
        <div className="card" style={{ overflowX: 'auto' }}>
          <div style={{ display: 'flex', gap: '6px', marginBottom: '12px', flexWrap: 'wrap' }}>
            <button type="button" className={`btn btn-sm ${matrixTab === 'servers' ? 'btn-primary' : ''}`} onClick={() => setMatrixTab('servers')}>
              Servidores ({servers.length})
            </button>
            <button type="button" className={`btn btn-sm ${matrixTab === 'workflows' ? 'btn-primary' : ''}`} onClick={() => setMatrixTab('workflows')}>
              Workflows ({workflows.length})
            </button>
            {!skillsDisabled && (
              <button type="button" className={`btn btn-sm ${matrixTab === 'skills' ? 'btn-primary' : ''}`} onClick={() => setMatrixTab('skills')}>
                Skills ({skills.length})
              </button>
            )}
          </div>
          <table
            className="data-table"
            style={{
              tableLayout: 'fixed',
              minWidth: `${260 + profiles.length * 140}px`,
            }}
          >
            <colgroup>
              <col style={{ width: 'auto' }} />
              {profiles.map((pr) => (
                <col key={pr.name} style={{ width: '140px' }} />
              ))}
            </colgroup>
            <thead>
              <tr>
                <th>{t('prof.col_server_inst')}</th>
                {profiles.map((pr) => (
                  <th key={pr.name} style={{ textAlign: 'center' }}>
                    <div
                      className="mono"
                      style={{
                        color: 'var(--accent)',
                        fontSize: '13px',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={pr.name}
                    >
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
              {/* Highlighted Self-Management Governance section (codeway_mcp) */}
              <tr style={{ background: 'var(--accent-soft)' }}>
                <td colSpan={profiles.length + 1} style={{ padding: '7px 12px', fontSize: '11.5px', fontWeight: 700, color: 'var(--accent)', textTransform: 'uppercase', letterSpacing: '0.03em' }}>
                  Governança de Auto-Gerenciamento (codeway_mcp)
                </td>
              </tr>
              <tr style={{ background: 'var(--accent-soft)' }}>
                <td style={{ paddingLeft: '16px', fontSize: '12.5px', fontWeight: 600 }}>
                  Nível de acesso (<span className="mono">selfManagement</span>)
                </td>
                {profiles.map((pr) => (
                  <td key={pr.name} style={{ textAlign: 'center' }}>
                    <select
                      className="input-field"
                      style={{ height: '28px', fontSize: '12px', padding: '0 6px', width: '112px', margin: '0 auto' }}
                      value={pr.selfManagement || 'disabled'}
                      onChange={(e) => handleSetGovernance(pr, e.target.value as SelfManagementLevel)}
                    >
                      <option value="disabled">disabled</option>
                      <option value="readonly">readonly</option>
                      <option value="admin">admin</option>
                    </select>
                  </td>
                ))}
              </tr>
              <tr style={{ background: 'var(--accent-soft)' }}>
                <td style={{ paddingLeft: '16px', fontSize: '12.5px' }}>
                  Criar/editar Workflows (<span className="mono">allowWorkflowWrite</span>)
                </td>
                {profiles.map((pr) => {
                  const isAdmin = pr.selfManagement === 'admin';
                  return (
                    <td key={pr.name} style={{ textAlign: 'center' }}>
                      <input
                        type="checkbox"
                        disabled={!isAdmin}
                        checked={isAdmin && Boolean(pr.allowWorkflowWrite)}
                        title={isAdmin ? 'Permitir save_workflow / delete_workflow' : 'Requer selfManagement = admin'}
                        onChange={async (e) => {
                          const checked = e.target.checked;
                          try {
                            await api.updateProfile(pr.name, { ...pr, allowWorkflowWrite: checked });
                            onToast(
                              checked
                                ? `Criação de workflows por LLM habilitada em "${pr.name}"`
                                : `Criação de workflows por LLM desabilitada em "${pr.name}"`,
                            );
                            await onRefreshAll();
                          } catch (err: any) {
                            onToast(`Erro: ${err?.message}`);
                          }
                        }}
                      />
                    </td>
                  );
                })}
              </tr>
              <tr style={{ background: 'var(--accent-soft)', borderBottom: '2px solid var(--border)' }}>
                <td style={{ paddingLeft: '16px', fontSize: '12.5px' }}>
                  Propor/editar Skills (<span className="mono">allowSkillWrite</span>)
                </td>
                {profiles.map((pr) => {
                  const isAdmin = pr.selfManagement === 'admin';
                  return (
                    <td key={pr.name} style={{ textAlign: 'center' }}>
                      <input
                        type="checkbox"
                        disabled={!isAdmin}
                        checked={isAdmin && Boolean(pr.allowSkillWrite)}
                        title={isAdmin ? 'Permitir save_skill / delete_skill (salvas como rascunho)' : 'Requer selfManagement = admin'}
                        onChange={async (e) => {
                          const checked = e.target.checked;
                          try {
                            await api.updateProfile(pr.name, { ...pr, allowSkillWrite: checked });
                            onToast(
                              checked
                                ? `Proposta de skills por LLM habilitada em "${pr.name}"`
                                : `Proposta de skills por LLM desabilitada em "${pr.name}"`,
                            );
                            await onRefreshAll();
                          } catch (err: any) {
                            onToast(`Erro: ${err?.message}`);
                          }
                        }}
                      />
                    </td>
                  );
                })}
              </tr>
              {matrixTab === 'servers' && servers.flatMap((s) =>
                getInstanceNames(s).map((instName) => (
                  <tr key={`${s.name}/${instName}`}>
                    <td
                      className="mono"
                      style={{
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                      title={`${s.name} / ${instName}`}
                    >
                      <strong>{s.name}</strong> / {instName}
                    </td>
                    {profiles.map((pr) => {
                      const on = profileAllowsInstance(pr, s.name, instName);
                      return (
                        <td key={pr.name} style={{ textAlign: 'center' }}>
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
              {matrixTab === 'workflows' && (
                workflows.length === 0 ? (
                  <tr>
                    <td colSpan={profiles.length + 1} style={{ textAlign: 'center', color: 'var(--text-secondary)', padding: '18px' }}>
                      Nenhum workflow salvo ainda.
                    </td>
                  </tr>
                ) : (
                  workflows.map((wf) => (
                    <tr key={`wf-${wf.name}`}>
                      <td className="mono" style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={wf.description || wf.name}>
                        <strong>workflows.{wf.name}</strong>
                        {wf.disabled && <span className="badge badge-gray" style={{ marginLeft: '6px', fontSize: '10px' }}>Off</span>}
                      </td>
                      {profiles.map((pr) => {
                        const on = itemAllowsProfile(wf.profiles, pr.name);
                        return (
                          <td key={pr.name} style={{ textAlign: 'center' }}>
                            <button
                              type="button"
                              className={`switch ${on ? 'on' : ''}`}
                              onClick={() => handleToggleWorkflowProfile(wf, pr.name)}
                            />
                          </td>
                        );
                      })}
                    </tr>
                  ))
                )
              )}
              {matrixTab === 'skills' && !skillsDisabled && (
                skills.length === 0 ? (
                  <tr>
                    <td colSpan={profiles.length + 1} style={{ textAlign: 'center', color: 'var(--text-secondary)', padding: '18px' }}>
                      Nenhuma skill cadastrada ainda.
                    </td>
                  </tr>
                ) : (
                  skills.map((sk) => (
                    <tr key={`sk-${sk.name}`}>
                      <td className="mono" style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={sk.description || sk.name}>
                        <strong>{sk.name}</strong>
                        {sk.status === 'draft' && <span className="badge badge-amber" style={{ marginLeft: '6px', fontSize: '10px' }}>Rascunho</span>}
                      </td>
                      {profiles.map((pr) => {
                        const on = itemAllowsProfile(sk.profiles, pr.name);
                        return (
                          <td key={pr.name} style={{ textAlign: 'center' }}>
                            <button
                              type="button"
                              className={`switch ${on ? 'on' : ''}`}
                              onClick={() => handleToggleSkillProfile(sk, pr.name)}
                            />
                          </td>
                        );
                      })}
                    </tr>
                  ))
                )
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
                    {t('prof.active_sessions', { count: activeSessionCount(p.name) })}
                  </span>
                </div>
                <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginTop: '3px' }}>
                  {p.description || 'Code Mode'}
                </div>
              </div>
              <button
                type="button"
                className="btn btn-sm btn-danger"
                onClick={() => handleDeleteProfile(p.name)}
              >
                {t('prof.delete_profile')}
              </button>
            </div>

            {/* Connection Snippet with Syntax Highlighting */}
            <div className="card">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px', flexWrap: 'wrap', gap: '8px' }}>
                <strong style={{ fontSize: '14px' }}>{t('prof.snippet_title')}</strong>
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
                onCopy={() => onToast(t('prof.snippet_copied'))}
              />

              {clients.length > 0 && (
                <div style={{ marginTop: '14px', paddingTop: '12px', borderTop: '1px solid var(--border)' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '6px', marginBottom: '8px' }}>
                    <Plug size={14} style={{ color: 'var(--accent)' }} />
                    <strong style={{ fontSize: '13px' }}>Conectar em 1 Clique</strong>
                    <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
                      (cria backup <code className="mono">.bak</code> automático antes de alterar)
                    </span>
                  </div>
                  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(230px, 1fr))', gap: '10px' }}>
                    {clients.map((c) => (
                      <div
                        key={c.id}
                        style={{
                          padding: '11px 12px',
                          borderRadius: '10px',
                          background: 'var(--bg-subtle)',
                          border: `1px solid ${c.connected ? 'var(--accent)' : 'var(--border)'}`,
                          display: 'flex',
                          flexDirection: 'column',
                          justifyContent: 'space-between',
                          gap: '10px',
                        }}
                        title={c.configPath}
                      >
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
                          <span style={{ fontWeight: 600, fontSize: '13px', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                            {c.name}
                          </span>
                          {c.connected ? (
                            <span className="badge badge-green" style={{ fontSize: '10px', flexShrink: 0 }}>Conectado</span>
                          ) : c.detected ? (
                            <span className="badge badge-blue" style={{ fontSize: '10px', flexShrink: 0 }}>Detectado</span>
                          ) : (
                            <span className="badge badge-gray" style={{ fontSize: '10px', flexShrink: 0 }}>Não encontrado</span>
                          )}
                        </div>
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
                          <span className="mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                            {c.defaultMode.toUpperCase()}
                          </span>
                          <button
                            type="button"
                            className={`btn btn-sm ${c.connected ? '' : 'btn-primary'}`}
                            style={{ flexShrink: 0 }}
                            disabled={connectingId === c.id}
                            onClick={() => handleConnectClient(c)}
                          >
                            {c.connected ? <Check size={12} /> : <Plug size={12} />}
                            <span>{connectingId === c.id ? '...' : c.connected ? 'Atualizar' : 'Conectar'}</span>
                          </button>
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>

            {/* Governance codeway_mcp */}
            <div className="card">
              <strong style={{ fontSize: '14px', display: 'block', marginBottom: '10px' }}>
                {t('prof.self_mgmt_title')}
              </strong>
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: '8px' }}>
                {(
                  [
                    { id: 'disabled', label: t('prof.gov_disabled'), sub: t('prof.gov_disabled_sub') },
                    { id: 'readonly', label: t('prof.gov_readonly'), sub: t('prof.gov_readonly_sub') },
                    { id: 'admin', label: t('prof.gov_admin'), sub: t('prof.gov_admin_sub') },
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
                <>
                  <label
                    style={{
                      marginTop: '10px',
                      padding: '10px 12px',
                      borderRadius: '9px',
                      background: 'var(--bg-subtle)',
                      border: '1px solid var(--border)',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: '10px',
                      cursor: 'pointer',
                      fontSize: '12.5px',
                    }}
                  >
                    <div>
                      <div style={{ fontWeight: 600 }}>Permitir que a LLM crie/edite/exclua Workflows</div>
                      <div style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
                        Habilita <code className="mono">codeway_mcp.save_workflow</code> e <code className="mono">delete_workflow</code> neste perfil.
                      </div>
                    </div>
                    <input
                      type="checkbox"
                      checked={Boolean(p.allowWorkflowWrite)}
                      onChange={async (e) => {
                        const checked = e.target.checked;
                        try {
                          await api.updateProfile(p.name, { ...p, allowWorkflowWrite: checked });
                          onToast(
                            checked
                              ? `Criação de workflows por LLM habilitada em "${p.name}"`
                              : `Criação de workflows por LLM desabilitada em "${p.name}"`,
                          );
                          await onRefreshAll();
                        } catch (err: any) {
                          onToast(`Erro: ${err?.message}`);
                        }
                      }}
                    />
                  </label>
                  <label
                    style={{
                      marginTop: '8px',
                      padding: '10px 12px',
                      borderRadius: '9px',
                      background: 'var(--bg-subtle)',
                      border: '1px solid var(--border)',
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: '10px',
                      cursor: 'pointer',
                      fontSize: '12.5px',
                    }}
                  >
                    <div>
                      <div style={{ fontWeight: 600 }}>Permitir que a LLM proponha/edite Skills</div>
                      <div style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
                        Habilita <code className="mono">codeway_mcp.save_skill</code> (salvas sempre como rascunho para sua aprovação).
                      </div>
                    </div>
                    <input
                      type="checkbox"
                      checked={Boolean(p.allowSkillWrite)}
                      onChange={async (e) => {
                        const checked = e.target.checked;
                        try {
                          await api.updateProfile(p.name, { ...p, allowSkillWrite: checked });
                          onToast(
                            checked
                              ? `Proposta de skills por LLM habilitada em "${p.name}"`
                              : `Proposta de skills por LLM desabilitada em "${p.name}"`,
                          );
                          await onRefreshAll();
                        } catch (err: any) {
                          onToast(`Erro: ${err?.message}`);
                        }
                      }}
                    />
                  </label>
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
                </>
              )}
            </div>

            {/* Bearer Token (Cloud Mode) */}
            <div className="card">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '10px' }}>
                <div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                    <strong style={{ fontSize: '14px' }}>Bearer Token (Modo Cloud)</strong>
                    <span className={`badge ${p.hasToken ? 'badge-green' : 'badge-gray'}`}>
                      {p.hasToken ? 'Configurado' : 'Sem token'}
                    </span>
                  </div>
                  <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginTop: '2px' }}>
                    Obrigatório no Gateway MCP quando iniciado com <code>--allow-remote</code>.
                  </div>
                </div>
                <div style={{ display: 'flex', gap: '8px' }}>
                  <button type="button" className="btn btn-sm btn-primary" onClick={() => handleGenerateToken(p.name)}>
                    {p.hasToken ? 'Rotacionar Token' : 'Gerar Token'}
                  </button>
                  {p.hasToken && (
                    <button type="button" className="btn btn-sm btn-danger" onClick={() => handleRevokeToken(p.name)}>
                      Revogar
                    </button>
                  )}
                </div>
              </div>
              {revealedToken?.profile === p.name && (
                <div style={{ marginTop: '10px', padding: '10px 12px', borderRadius: '9px', background: 'var(--bg-subtle)', border: '1px solid var(--border)' }}>
                  <div style={{ fontSize: '11.5px', color: 'var(--amber)', marginBottom: '4px', fontWeight: 600 }}>
                    Copie agora — este token não será exibido novamente:
                  </div>
                  <code className="mono" style={{ fontSize: '12.5px', wordBreak: 'break-all' }}>{revealedToken.token}</code>
                </div>
              )}
            </div>

            {/* Delegable Profiles (Dynamic Context Routing) */}
            <div className="card">
              <strong style={{ fontSize: '14px', display: 'block', marginBottom: '4px' }}>
                Perfis Delegáveis (Contexto Dinâmico)
              </strong>
              <p style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '12px' }}>
                Opcional: permita que agentes conectados a este perfil escolham um dos perfis abaixo conforme o contexto (1 perfil por chamada). Deixe vazio para manter isolamento estrito.
              </p>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px' }}>
                {profiles.filter((other) => other.name !== p.name).length === 0 ? (
                  <span style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                    Crie outro perfil para habilitar delegação por contexto.
                  </span>
                ) : (
                  profiles
                    .filter((other) => other.name !== p.name)
                    .map((other) => {
                      const checked = (p.allowedProfiles || []).includes(other.name);
                      const blockedByRank = selfMgmtRank(other.selfManagement) > selfMgmtRank(p.selfManagement);
                      return (
                        <label
                          key={other.name}
                          title={blockedByRank ? `Requer governança >= ${other.selfManagement}` : other.description || other.name}
                          style={{
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: '7px',
                            padding: '7px 12px',
                            borderRadius: '9px',
                            border: `1.5px solid ${checked ? 'var(--accent)' : 'var(--border)'}`,
                            background: checked ? 'var(--accent-soft)' : 'var(--bg-subtle)',
                            opacity: blockedByRank && !checked ? 0.5 : 1,
                            cursor: blockedByRank && !checked ? 'not-allowed' : 'pointer',
                            fontSize: '12.5px',
                          }}
                        >
                          <input
                            type="checkbox"
                            checked={checked}
                            disabled={blockedByRank && !checked}
                            onChange={() => handleToggleAllowedProfile(p, other.name)}
                          />
                          <span className="mono" style={{ fontWeight: 600 }}>{other.name}</span>
                          {other.selfManagement && other.selfManagement !== 'disabled' && (
                            <span className="badge badge-gray" style={{ fontSize: '10px' }}>{other.selfManagement}</span>
                          )}
                        </label>
                      );
                    })
                )}
              </div>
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
