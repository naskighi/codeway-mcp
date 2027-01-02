import React, { useEffect, useState } from 'react';
import { ArrowUpCircle, Download, Eye, EyeOff, ExternalLink, Lock, Power, RefreshCw, RotateCw, Sparkles, Upload } from 'lucide-react';
import type { AppSettings, RuntimeDiagnostic } from '../types';
import { api } from '../api';
import { EN_TEMPLATE, useI18n } from '../i18n';
import { SecretProvidersCard } from '../components/SecretProvidersCard';
import { RegistriesCard } from '../components/RegistriesCard';

interface SettingsViewProps {
  settings: AppSettings | null;
  runtimes: RuntimeDiagnostic[];
  onRefreshAll: () => Promise<void>;
  onToast: (msg: string) => void;
}

interface UpdateInfo {
  currentVersion: string;
  latestVersion: string;
  updateAvailable: boolean;
  releaseNotes?: string;
  releaseUrl?: string;
  publishedAt?: string;
  assetSize?: number;
}

const MASK = '••••••••';

const fmtVersion = (v?: string) => {
  if (!v) return '—';
  const t = v.trim();
  if (t.toLowerCase() === 'dev' || t.startsWith('v')) return t;
  return `v${t}`;
};

export const SettingsView: React.FC<SettingsViewProps> = ({ settings, runtimes, onRefreshAll, onToast }) => {
  const { lang, available, localesDir, setLang, refreshLocales, t } = useI18n();
  const [draft, setDraft] = useState<AppSettings | null>(settings);
  const [apiKeyInput, setApiKeyInput] = useState('');
  const [showKey, setShowKey] = useState(false);
  const [exportModalOpen, setExportModalOpen] = useState(false);
  const [exportIncludeSecrets, setExportIncludeSecrets] = useState(false);
  const [exportPassword, setExportPassword] = useState('');
  const [pendingEncryptedBackup, setPendingEncryptedBackup] = useState<unknown | null>(null);
  const [importPassword, setImportPassword] = useState('');
  const [saving, setSaving] = useState(false);
  const [tab, setTab] = useState<'general' | 'security' | 'ai' | 'registries' | 'system'>('general');
  const [updateInfo, setUpdateInfo] = useState<UpdateInfo | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [applyingUpdate, setApplyingUpdate] = useState(false);
  const [restartPending, setRestartPending] = useState(false);
  const [restarting, setRestarting] = useState(false);
  const [restartMsg, setRestartMsg] = useState('');

  useEffect(() => {
    setDraft(settings);
    setApiKeyInput('');
  }, [settings]);

  // Check for updates on mount
  useEffect(() => {
    checkUpdate();
  }, []);

  const checkUpdate = async () => {
    setCheckingUpdate(true);
    try {
      const info = await api.checkForUpdate();
      setUpdateInfo(info);
    } catch (e: any) {
      console.error('Update check failed:', e);
    } finally {
      setCheckingUpdate(false);
    }
  };

  const applyUpdate = async () => {
    setApplyingUpdate(true);
    try {
      const result = await api.applyUpdate();
      if (result.updated) {
        onToast(`Atualizado para ${result.newVersion}! Reinicie o codeway-mcp.`);
        setRestartPending(true);
        setUpdateInfo(prev => prev ? { ...prev, updateAvailable: false, currentVersion: result.newVersion || prev.latestVersion } : null);
      } else {
        onToast(result.message);
      }
    } catch (e: any) {
      onToast(`Erro na atualização: ${e?.message}`);
    } finally {
      setApplyingUpdate(false);
    }
  };

  // Restarts the whole process (not just the MCP servers) so the installed update takes effect,
  // then waits for the daemon to come back and reloads the page with the new UI.
  const restartNow = async () => {
    setRestarting(true);
    setRestartMsg(t('settings.restarting'));
    let uptimeBefore = Number.MAX_SAFE_INTEGER;
    try {
      uptimeBefore = (await api.getSystemStatus()).uptimeSec;
      const res = await api.selfRestart();
      if (res.mode === 'exit') setRestartMsg(t('settings.restarting_exit'));
    } catch (e: any) {
      setRestarting(false);
      onToast(t('settings.restart_failed', { error: e?.message || '' }));
      return;
    }
    const startedAt = Date.now();
    let sawDown = false;
    const poll = async () => {
      try {
        const st = await api.getSystemStatus();
        // Back online: either we saw it go down, or it is a fresh process (smaller uptime).
        if (sawDown || st.uptimeSec < uptimeBefore) {
          window.location.reload();
          return;
        }
      } catch {
        sawDown = true;
      }
      if (Date.now() - startedAt > 45000) {
        setRestarting(false);
        onToast(t('settings.restart_timeout'));
        return;
      }
      setTimeout(poll, 800);
    };
    setTimeout(poll, 1200);
  };

  if (!draft) return <div className="card">Carregando configurações…</div>;

  const set = <K extends keyof AppSettings>(k: K, v: AppSettings[K]) => setDraft({ ...draft, [k]: v });
  const setSandbox = (k: keyof AppSettings['sandbox'], v: number) => setDraft({ ...draft, sandbox: { ...draft.sandbox, [k]: v } });
  const setAI = (k: 'baseUrl' | 'model', v: string) => setDraft({ ...draft, ai: { ...draft.ai, [k]: v } });

  const save = async (clearKey = false) => {
    setSaving(true);
    try {
      const payload: AppSettings = {
        ...draft,
        ai: { ...draft.ai, apiKey: clearKey ? '__CLEAR__' : apiKeyInput.trim() || MASK },
      };
      await api.saveSettings(payload);
      onToast(clearKey ? 'API Key removida' : 'Configurações salvas!');
      await onRefreshAll();
    } catch (e: any) {
      onToast(`Erro: ${e?.message}`);
    } finally {
      setSaving(false);
    }
  };

  // Persists the draft with a new provider map (used by the secret providers card). Throws on failure.
  const saveProviders = async (next: NonNullable<AppSettings['secretProviders']>) => {
    const payload: AppSettings = {
      ...draft,
      secretProviders: next,
      ai: { ...draft.ai, apiKey: apiKeyInput.trim() || MASK },
    };
    await api.saveSettings(payload);
    await onRefreshAll();
  };

  // Persists the draft with a new registry list. Throws on failure.
  const saveRegistries = async (next: NonNullable<AppSettings['registries']>) => {
    const payload: AppSettings = {
      ...draft,
      registries: next,
      ai: { ...draft.ai, apiKey: apiKeyInput.trim() || MASK },
    };
    await api.saveSettings(payload);
    setDraft({ ...draft, registries: next });
    await onRefreshAll();
  };

  const exportBackup = async () => {
    try {
      if (exportIncludeSecrets && !exportPassword.trim()) {
        onToast('Informe uma senha para criptografar o backup com segredos.');
        return;
      }
      const data = await api.exportBackup(
        exportIncludeSecrets ? { includeSecrets: true, password: exportPassword } : undefined,
      );
      const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = exportIncludeSecrets ? 'codeway-mcp-backup.enc.json' : 'codeway-mcp-backup.json';
      a.click();
      setExportModalOpen(false);
      setExportPassword('');
      onToast(
        exportIncludeSecrets
          ? 'Backup criptografado exportado (AES-256-GCM, inclui segredos)!'
          : 'Backup exportado (segredos mascarados)',
      );
    } catch (err: any) {
      onToast(`Erro ao exportar: ${err?.message}`);
    }
  };

  const runImportBackup = async (payload: unknown, password?: string) => {
    const resp = await api.importBackup(payload, password);
    const sCount = resp.serversImported ?? 0;
    const pCount = resp.profilesImported ?? 0;
    onToast(`Importado: ${sCount} servidor(es) e ${pCount} perfil(is)!`);
    await onRefreshAll();
  };

  const importBackup = (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    if (!f) return;
    const rawInput = e.target;
    const r = new FileReader();
    r.onload = async () => {
      try {
        const rawText = String(r.result || '');
        const parsed = JSON.parse(rawText);
        if (parsed?.encrypted === true && parsed?.format === 'codeway-mcp-backup-v1') {
          setPendingEncryptedBackup(parsed);
          setImportPassword('');
          return;
        }
        await runImportBackup(parsed);
      } catch (err: any) {
        onToast(`Arquivo inválido: ${err?.message}`);
      } finally {
        rawInput.value = '';
      }
    };
    r.readAsText(f);
  };

  const confirmEncryptedImport = async () => {
    if (!pendingEncryptedBackup) return;
    if (!importPassword.trim()) {
      onToast('Informe a senha do backup criptografado.');
      return;
    }
    try {
      await runImportBackup(pendingEncryptedBackup, importPassword);
      setPendingEncryptedBackup(null);
      setImportPassword('');
    } catch (err: any) {
      onToast(`Falha ao importar: ${err?.message}`);
    }
  };

  const numField = (label: string, value: number, onChange: (n: number) => void) => (
    <label>
      <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{label}</span>
      <input className="input-field mono" type="number" value={value} onChange={(e) => onChange(Number(e.target.value))} />
    </label>
  );

  const toggleRow = (label: string, on: boolean, onToggle: () => void, desc?: string) => (
    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '16px' }}>
      <div>
        <div style={{ fontWeight: 500 }}>{label}</div>
        {desc && <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginTop: '2px' }}>{desc}</div>}
      </div>
      <button type="button" className={`switch ${on ? 'on' : ''}`} style={{ flexShrink: 0 }} onClick={onToggle} />
    </div>
  );

  const exportLocaleTemplate = () => {
    const blob = new Blob([JSON.stringify(EN_TEMPLATE, null, 2)], { type: 'application/json' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = 'en.json';
    a.click();
    onToast('Template en.json exportado!');
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '18px', maxWidth: '900px' }}>
      {restarting && (
        <div className="modal-backdrop" style={{ zIndex: 200 }}>
          <div className="card" style={{ display: 'flex', alignItems: 'center', gap: '12px', maxWidth: '420px' }}>
            <RefreshCw size={18} className="spin" />
            <span style={{ fontSize: '14px' }}>{restartMsg}</span>
          </div>
        </div>
      )}
      <div className="tabs-bar">
        {([
          ['general', 'settings.tab_general'],
          ['security', 'settings.tab_security'],
          ['ai', 'settings.tab_ai'],
          ['registries', 'settings.tab_registries'],
          ['system', 'settings.tab_system'],
        ] as const).map(([id, key]) => (
          <button key={id} type="button" className={`tab-btn ${tab === id ? 'active' : ''}`} onClick={() => setTab(id)}>
            {t(key)}
          </button>
        ))}
      </div>
      {tab === 'general' && (
        <>
      {/* Idioma / Language */}
      <div className="card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px', gap: '8px', flexWrap: 'wrap' }}>
          <strong style={{ fontSize: '15px' }}>{t('settings.language')}</strong>
          <div style={{ display: 'flex', gap: '8px' }}>
            <button type="button" className="btn btn-sm" onClick={() => refreshLocales().then(() => onToast('Locales reloaded'))}>
              <RefreshCw size={13} /><span>{t('common.refresh')}</span>
            </button>
            <button type="button" className="btn btn-sm" onClick={exportLocaleTemplate}>
              <Download size={13} /><span>{t('settings.export_locale')}</span>
            </button>
          </div>
        </div>
        <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
          <select
            className="input-field"
            style={{ maxWidth: '320px' }}
            value={draft.language || lang}
            onChange={async (e) => {
              const next = e.target.value;
              const updated: AppSettings = {
                ...draft,
                language: next,
                ai: { ...draft.ai, apiKey: apiKeyInput.trim() || MASK },
              };
              setDraft(updated);
              await setLang(next);
              try {
                await api.saveSettings(updated);
                await onRefreshAll();
                onToast(t('settings.saved'));
              } catch (err: any) {
                onToast(`Erro: ${err?.message}`);
              }
            }}
          >
            {available.map((loc) => (
              <option key={loc.code} value={loc.code}>
                {loc.name} ({loc.code}){loc.custom ? ' [custom]' : ''}
              </option>
            ))}
          </select>
          <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
            {t('settings.language_hint')}
            {localesDir && <div className="mono selectable" style={{ marginTop: '4px', fontSize: '11.5px', color: 'var(--text-primary)' }}>{localesDir}</div>}
          </div>
        </div>
      </div>

      <div className="card">
        <strong style={{ fontSize: '15px', display: 'block', marginBottom: '12px' }}>{t('settings.global_title')}</strong>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: '12px', marginBottom: '14px' }}>
          {numField(t('settings.gateway_port'), draft.gatewayPort, (n) => set('gatewayPort', n))}
          {numField(t('settings.admin_port'), draft.adminPort, (n) => set('adminPort', n))}
          {numField(t('settings.idle_minutes'), draft.defaultIdleMinutes, (n) => set('defaultIdleMinutes', n))}
          {numField(t('settings.log_retention'), draft.logRetentionDays, (n) => set('logRetentionDays', n))}
          {numField(t('settings.script_timeout'), draft.sandbox.scriptTimeoutMs, (n) => setSandbox('scriptTimeoutMs', n))}
          {numField(t('settings.tool_timeout'), draft.sandbox.toolTimeoutMs, (n) => setSandbox('toolTimeoutMs', n))}
          {numField(t('settings.sandbox_mem'), draft.sandbox.maxMemoryMb, (n) => setSandbox('maxMemoryMb', n))}
          {numField(t('settings.max_calls'), draft.sandbox.maxToolCalls, (n) => setSandbox('maxToolCalls', n))}
        </div>
        <div style={{ display: 'flex', flexDirection: 'column', gap: '12px', paddingTop: '12px', borderTop: '1px solid var(--border)' }}>
          {toggleRow(
            t('settings.autostart'),
            draft.autoStart,
            () => set('autoStart', !draft.autoStart),
            'Inicia o CodewayMCP automaticamente ao fazer login no sistema.',
          )}
          {toggleRow(
            t('settings.minimize_tray'),
            draft.minimizeToTray,
            () => set('minimizeToTray', !draft.minimizeToTray),
            'Mantém o gateway ativo em segundo plano na bandeja ao fechar a janela.',
          )}
          {toggleRow(
            t('settings.auto_backoff'),
            draft.autoBackoff,
            () => set('autoBackoff', !draft.autoBackoff),
            'Reinicia automaticamente servidores que caírem, com atraso progressivo entre tentativas.',
          )}
          {toggleRow(
            'Habilitar Hub Central de Skills (SKILL.md)',
            !draft.skillsDisabled,
            () => set('skillsDisabled', !draft.skillsDisabled),
            'Ativa o menu Skills, recursos skill://, prompts skill/ e ferramentas de Skills nos agentes.',
          )}
        </div>
        <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: '14px' }}>
          <button type="button" className="btn btn-primary" disabled={saving} onClick={() => save(false)}>{saving ? t('settings.saving') : t('settings.save')}</button>
        </div>
      </div>

        </>
      )}
      {tab === 'security' && (
      <SecretProvidersCard
        providers={draft.secretProviders || {}}
        onChange={(next) => setDraft({ ...draft, secretProviders: next })}
        onSave={saveProviders}
        onToast={onToast}
      />
      )}
      {tab === 'ai' && (
        <>
      <div className="card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '6px', gap: '10px', flexWrap: 'wrap' }}>
          <strong style={{ fontSize: '15px', display: 'flex', alignItems: 'center', gap: '7px' }}>
            <Sparkles size={15} color="var(--accent)" /> {t('settings.ai_title')}
          </strong>
          <span className={`badge ${draft.ai.hasApiKey ? 'badge-green' : 'badge-amber'}`}>{draft.ai.hasApiKey ? 'OK' : '—'}</span>
        </div>
        <p style={{ fontSize: '12px', color: 'var(--text-secondary)', margin: '0 0 12px' }}>
          {t('settings.ai_desc')}
        </p>
        <div style={{ display: 'grid', gridTemplateColumns: '1.4fr 1fr', gap: '10px', marginBottom: '10px' }}>
          <label>
            <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('settings.ai_base_url')}</span>
            <input className="input-field mono" value={draft.ai.baseUrl} onChange={(e) => setAI('baseUrl', e.target.value)} />
          </label>
          <label>
            <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('settings.ai_model')}</span>
            <input className="input-field mono" value={draft.ai.model} onChange={(e) => setAI('model', e.target.value)} />
          </label>
        </div>
        <label>
          <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('settings.ai_apikey')}</span>
          <div style={{ display: 'flex', gap: '6px' }}>
            <input className="input-field mono" type={showKey ? 'text' : 'password'} placeholder={draft.ai.hasApiKey ? (draft.ai.apiKey && draft.ai.apiKey !== MASK ? draft.ai.apiKey : MASK) : 'sk-... | ${VAR} | ${infisical:/apis/OPENAI_API_KEY}'} value={apiKeyInput} onChange={(e) => setApiKeyInput(e.target.value)} />
            <button type="button" className="btn" style={{ width: '36px', padding: 0 }} onClick={() => setShowKey(!showKey)}>{showKey ? <EyeOff size={14} /> : <Eye size={14} />}</button>
            {draft.ai.hasApiKey && <button type="button" className="btn btn-danger" onClick={() => save(true)}>{t('settings.ai_clear_key')}</button>}
          </div>
          <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>{t('settings.ai_apikey_hint')}</span>
        </label>
      </div>

      <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
        <button type="button" className="btn btn-primary" disabled={saving} onClick={() => save(false)}>{saving ? t('settings.saving') : t('settings.save')}</button>
      </div>
        </>
      )}
      {tab === 'registries' && (
        <RegistriesCard registries={draft.registries || []} onSave={saveRegistries} onToast={onToast} />
      )}
      {tab === 'system' && (
        <>
      <div className="card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px' }}>
          <strong style={{ fontSize: '15px' }}>Diagnóstico de Runtimes no PATH</strong>
          <button type="button" className="btn btn-sm" onClick={() => onRefreshAll().then(() => onToast('PATH revalidado'))}>
            <RefreshCw size={13} /><span>Revalidar</span>
          </button>
        </div>
        <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
          {runtimes.map((r) => (
            <div key={r.command} style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '10px 12px', borderRadius: '10px', background: 'var(--bg-subtle)', gap: '10px' }}>
              <div style={{ minWidth: 0 }}>
                <strong className="mono">{r.command}</strong>
                {r.usedBy.length > 0 && <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}> — usado por {r.usedBy.join(', ')}</span>}
                <div className="mono" style={{ fontSize: '11.5px', color: 'var(--text-secondary)', marginTop: '2px', wordBreak: 'break-all' }}>{r.available ? r.path : r.hint}</div>
              </div>
              <span className={`badge ${r.available ? 'badge-green' : 'badge-amber'}`}>{r.available ? 'Disponível' : 'Ausente'}</span>
            </div>
          ))}
        </div>
      </div>

      {/* Update Section */}
      <div className="card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px', gap: '8px', flexWrap: 'wrap' }}>
          <strong style={{ fontSize: '15px', display: 'flex', alignItems: 'center', gap: '7px' }}>
            <ArrowUpCircle size={15} color="var(--accent)" /> Atualizações
          </strong>
          {updateInfo && (
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
              <span className="mono" style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                Atual: <strong style={{ color: 'var(--text-primary)' }}>{fmtVersion(updateInfo.currentVersion)}</strong>
              </span>
              <span className={`badge ${updateInfo.updateAvailable ? 'badge-amber' : 'badge-green'}`}>
                {updateInfo.updateAvailable ? `${fmtVersion(updateInfo.latestVersion)} disponível` : 'Atualizado'}
              </span>
            </div>
          )}
        </div>

        {restartPending && (
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '10px', flexWrap: 'wrap', padding: '10px 12px', marginBottom: '12px', borderRadius: '10px', background: 'var(--green-soft)', color: 'var(--text-primary)' }}>
            <span style={{ fontSize: '13px' }}>{t('settings.update_restart_msg')}</span>
            <div style={{ display: 'flex', gap: '8px' }}>
              <button type="button" className="btn btn-primary btn-sm" onClick={restartNow}>
                <RotateCw size={13} /><span>{t('settings.restart_now')}</span>
              </button>
              <button type="button" className="btn btn-sm" onClick={() => setRestartPending(false)}>{t('settings.restart_later')}</button>
            </div>
          </div>
        )}

        {checkingUpdate ? (
          <div style={{ display: 'flex', alignItems: 'center', gap: '8px', color: 'var(--text-secondary)' }}>
            <RefreshCw size={14} className="spin" /> Verificando atualizações...
          </div>
        ) : updateInfo ? (
          <div>
            {updateInfo.updateAvailable ? (
              <>
                <p style={{ fontSize: '13px', margin: '0 0 12px' }}>
                  Nova versão <strong>{fmtVersion(updateInfo.latestVersion)}</strong> disponível!
                  <span style={{ color: 'var(--text-secondary)' }}> (instalada: <span className="mono">{fmtVersion(updateInfo.currentVersion)}</span>)</span>
                  {updateInfo.publishedAt && <span style={{ color: 'var(--text-secondary)' }}> — Publicada em {new Date(updateInfo.publishedAt).toLocaleDateString('pt-BR')}</span>}
                  {updateInfo.assetSize && <span style={{ color: 'var(--text-secondary)' }}> ({(updateInfo.assetSize / 1024 / 1024).toFixed(1)} MB)</span>}
                </p>
                <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
                  <button type="button" className="btn btn-primary" disabled={applyingUpdate} onClick={applyUpdate}>
                    {applyingUpdate ? <><RefreshCw size={14} className="spin" /> Atualizando...</> : <><Download size={14} /> Atualizar Agora</>}
                  </button>
                  {updateInfo.releaseUrl && (
                    <a href={updateInfo.releaseUrl} target="_blank" rel="noopener noreferrer" className="btn">
                      <ExternalLink size={14} /> Ver Release Notes
                    </a>
                  )}
                  <button type="button" className="btn" onClick={checkUpdate}>
                    <RefreshCw size={14} /> Verificar Novamente
                  </button>
                </div>
              </>
            ) : (
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
                <span style={{ fontSize: '13px', color: 'var(--text-secondary)' }}>
                  Você está na versão mais recente (<strong className="mono" style={{ color: 'var(--text-primary)' }}>{fmtVersion(updateInfo.currentVersion)}</strong>).
                </span>
                <button type="button" className="btn btn-sm" onClick={checkUpdate}>
                  <RefreshCw size={13} /> Verificar
                </button>
              </div>
            )}
          </div>
        ) : (
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span style={{ fontSize: '13px', color: 'var(--text-secondary)' }}>Clique para verificar atualizações.</span>
            <button type="button" className="btn btn-sm" onClick={checkUpdate}>
              <RefreshCw size={13} /> Verificar
            </button>
          </div>
        )}
      </div>

      <div className="card" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '12px' }}>
        <div>
          <strong style={{ fontSize: '14px' }}>{t('settings.backup_title')}</strong>
          <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('settings.backup_desc')}</div>
        </div>
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
          <button type="button" className="btn" onClick={() => setExportModalOpen(true)}><Download size={14} /><span>{t('settings.export_backup')}</span></button>
          <label className="btn" style={{ cursor: 'pointer' }}><Upload size={14} /><span>{t('settings.import_backup')}</span><input type="file" accept=".json" style={{ display: 'none' }} onChange={importBackup} /></label>
          <button type="button" className="btn" onClick={() => api.restartDaemon().then(() => onToast(t('settings.restarted_toast')))}><RotateCw size={14} /><span>{t('settings.restart_daemon')}</span></button>
          <button type="button" className="btn btn-danger" onClick={() => api.shutdownDaemon().then(() => onToast('OK'))}><Power size={14} /><span>{t('tray.quit')}</span></button>
        </div>
      </div>

        </>
      )}
      {exportModalOpen && (
        <div style={{ position: 'fixed', inset: 0, background: 'rgba(15, 23, 42, 0.55)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 50, padding: '16px' }}>
          <div className="card" style={{ width: '100%', maxWidth: '460px', display: 'flex', flexDirection: 'column', gap: '12px' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <Lock size={16} />
              <strong style={{ fontSize: '15px' }}>Exportar Backup</strong>
            </div>
            <label style={{ display: 'flex', alignItems: 'flex-start', gap: '8px', cursor: 'pointer', fontSize: '13px' }}>
              <input
                type="checkbox"
                checked={exportIncludeSecrets}
                onChange={(e) => setExportIncludeSecrets(e.target.checked)}
                style={{ marginTop: '3px' }}
              />
              <span>Incluir segredos (Env, Headers, OAuth e API Key) protegidos por senha (AES-256-GCM)</span>
            </label>
            {exportIncludeSecrets && (
              <label style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Senha de criptografia</span>
                <input
                  type="password"
                  className="input-field"
                  placeholder="Digite uma senha forte..."
                  value={exportPassword}
                  onChange={(e) => setExportPassword(e.target.value)}
                />
              </label>
            )}
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px', marginTop: '4px' }}>
              <button type="button" className="btn" onClick={() => { setExportModalOpen(false); setExportPassword(''); }}>Cancelar</button>
              <button type="button" className="btn btn-primary" onClick={exportBackup}>
                <Download size={14} /><span>Baixar Backup</span>
              </button>
            </div>
          </div>
        </div>
      )}

      {pendingEncryptedBackup !== null && (
        <div style={{ position: 'fixed', inset: 0, background: 'rgba(15, 23, 42, 0.55)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 50, padding: '16px' }}>
          <div className="card" style={{ width: '100%', maxWidth: '420px', display: 'flex', flexDirection: 'column', gap: '12px' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <Lock size={16} />
              <strong style={{ fontSize: '15px' }}>Backup Criptografado</strong>
            </div>
            <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
              Este arquivo está protegido com AES-256-GCM. Informe a senha para descriptografar e restaurar.
            </div>
            <input
              type="password"
              className="input-field"
              placeholder="Senha do backup..."
              value={importPassword}
              onChange={(e) => setImportPassword(e.target.value)}
              onKeyDown={(e) => { if (e.key === 'Enter') void confirmEncryptedImport(); }}
            />
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px' }}>
              <button type="button" className="btn" onClick={() => { setPendingEncryptedBackup(null); setImportPassword(''); }}>Cancelar</button>
              <button type="button" className="btn btn-primary" onClick={confirmEncryptedImport}>
                <Upload size={14} /><span>Descriptografar e Importar</span>
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
