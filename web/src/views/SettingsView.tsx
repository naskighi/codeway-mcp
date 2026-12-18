import React, { useEffect, useState } from 'react';
import { ArrowUpCircle, Download, Eye, EyeOff, ExternalLink, Power, RefreshCw, RotateCw, Sparkles, Upload } from 'lucide-react';
import type { AppSettings, RuntimeDiagnostic } from '../types';
import { api } from '../api';
import { EN_TEMPLATE, useI18n } from '../i18n';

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

export const SettingsView: React.FC<SettingsViewProps> = ({ settings, runtimes, onRefreshAll, onToast }) => {
  const { lang, available, localesDir, setLang, refreshLocales, t } = useI18n();
  const [draft, setDraft] = useState<AppSettings | null>(settings);
  const [apiKeyInput, setApiKeyInput] = useState('');
  const [showKey, setShowKey] = useState(false);
  const [saving, setSaving] = useState(false);
  const [updateInfo, setUpdateInfo] = useState<UpdateInfo | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [applyingUpdate, setApplyingUpdate] = useState(false);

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

  const exportBackup = async () => {
    const data = await api.exportBackup();
    const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = 'codeway-mcp-backup.json';
    a.click();
    onToast('Backup exportado (API Key não incluída)');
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
        const resp = await api.importBackup(parsed);
        const sCount = resp.serversImported ?? 0;
        const pCount = resp.profilesImported ?? 0;
        onToast(`Importado: ${sCount} servidor(es) e ${pCount} perfil(is)!`);
        await onRefreshAll();
      } catch (err: any) {
        onToast(`Arquivo inválido: ${err?.message}`);
      } finally {
        rawInput.value = '';
      }
    };
    r.readAsText(f);
  };

  const numField = (label: string, value: number, onChange: (n: number) => void) => (
    <label>
      <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{label}</span>
      <input className="input-field mono" type="number" value={value} onChange={(e) => onChange(Number(e.target.value))} />
    </label>
  );

  const toggleRow = (label: string, on: boolean, onToggle: () => void) => (
    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
      <span>{label}</span>
      <button type="button" className={`switch ${on ? 'on' : ''}`} onClick={onToggle} />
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
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px' }}>
          <strong style={{ fontSize: '15px', display: 'flex', alignItems: 'center', gap: '7px' }}>
            <ArrowUpCircle size={15} color="var(--accent)" /> Atualizações
          </strong>
          {updateInfo && (
            <span className={`badge ${updateInfo.updateAvailable ? 'badge-amber' : 'badge-green'}`}>
              {updateInfo.updateAvailable ? `v${updateInfo.latestVersion} disponível` : `v${updateInfo.currentVersion} (atual)`}
            </span>
          )}
        </div>

        {checkingUpdate ? (
          <div style={{ display: 'flex', alignItems: 'center', gap: '8px', color: 'var(--text-secondary)' }}>
            <RefreshCw size={14} className="spin" /> Verificando atualizações...
          </div>
        ) : updateInfo ? (
          <div>
            {updateInfo.updateAvailable ? (
              <>
                <p style={{ fontSize: '13px', margin: '0 0 12px' }}>
                  Nova versão <strong>v{updateInfo.latestVersion}</strong> disponível!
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
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <span style={{ fontSize: '13px', color: 'var(--text-secondary)' }}>Você está na versão mais recente.</span>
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

      <div className="card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '6px', gap: '10px', flexWrap: 'wrap' }}>
          <strong style={{ fontSize: '15px', display: 'flex', alignItems: 'center', gap: '7px' }}>
            <Sparkles size={15} color="var(--accent)" /> API de IA (compatível com OpenAI)
          </strong>
          <span className={`badge ${draft.ai.hasApiKey ? 'badge-green' : 'badge-amber'}`}>{draft.ai.hasApiKey ? 'API Key configurada' : 'Sem API Key'}</span>
        </div>
        <p style={{ fontSize: '12px', color: 'var(--text-secondary)', margin: '0 0 12px' }}>
          Usada para interpretar páginas/repositórios GitHub e montar a configuração do servidor MCP. Endpoints locais (ex.: Ollama/LM Studio em <code className="mono">http://localhost:11434/v1</code>) dispensam API Key. Via CLI: <code className="mono">codeway-mcp ai config --base-url … --api-key … --model …</code>
        </p>
        <div style={{ display: 'grid', gridTemplateColumns: '1.4fr 1fr', gap: '10px', marginBottom: '10px' }}>
          <label>
            <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Base URL</span>
            <input className="input-field mono" value={draft.ai.baseUrl} onChange={(e) => setAI('baseUrl', e.target.value)} />
          </label>
          <label>
            <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Modelo</span>
            <input className="input-field mono" value={draft.ai.model} onChange={(e) => setAI('model', e.target.value)} />
          </label>
        </div>
        <label>
          <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>API Key {draft.ai.hasApiKey && '(deixe vazio para manter a atual)'}</span>
          <div style={{ display: 'flex', gap: '6px' }}>
            <input className="input-field mono" type={showKey ? 'text' : 'password'} placeholder={draft.ai.hasApiKey ? MASK : 'sk-...'} value={apiKeyInput} onChange={(e) => setApiKeyInput(e.target.value)} />
            <button type="button" className="btn" style={{ width: '36px', padding: 0 }} onClick={() => setShowKey(!showKey)}>{showKey ? <EyeOff size={14} /> : <Eye size={14} />}</button>
            {draft.ai.hasApiKey && <button type="button" className="btn btn-danger" onClick={() => save(true)}>Remover</button>}
          </div>
        </label>
      </div>

      <div className="card">
        <strong style={{ fontSize: '15px', display: 'block', marginBottom: '12px' }}>Configurações Globais, Resiliência & Sandbox</strong>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: '12px', marginBottom: '14px' }}>
          {numField('Porta Gateway MCP', draft.gatewayPort, (n) => set('gatewayPort', n))}
          {numField('Porta Admin API', draft.adminPort, (n) => set('adminPort', n))}
          {numField('Hibernação Lazy (min)', draft.defaultIdleMinutes, (n) => set('defaultIdleMinutes', n))}
          {numField('Retenção de Logs (dias)', draft.logRetentionDays, (n) => set('logRetentionDays', n))}
          {numField('Timeout Script (ms)', draft.sandbox.scriptTimeoutMs, (n) => setSandbox('scriptTimeoutMs', n))}
          {numField('Timeout Tool (ms)', draft.sandbox.toolTimeoutMs, (n) => setSandbox('toolTimeoutMs', n))}
          {numField('Memória Sandbox (MB)', draft.sandbox.maxMemoryMb, (n) => setSandbox('maxMemoryMb', n))}
          {numField('Máx. Chamadas / Exec', draft.sandbox.maxToolCalls, (n) => setSandbox('maxToolCalls', n))}
        </div>
        <div style={{ display: 'flex', flexDirection: 'column', gap: '10px', paddingTop: '12px', borderTop: '1px solid var(--border)' }}>
          {toggleRow('Iniciar automaticamente com o sistema', draft.autoStart, () => set('autoStart', !draft.autoStart))}
          {toggleRow('Minimizar para a Bandeja ao fechar', draft.minimizeToTray, () => set('minimizeToTray', !draft.minimizeToTray))}
          {toggleRow('Auto-recuperação com backoff exponencial', draft.autoBackoff, () => set('autoBackoff', !draft.autoBackoff))}
        </div>
        <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: '14px' }}>
          <button type="button" className="btn btn-primary" disabled={saving} onClick={() => save(false)}>{saving ? 'Salvando…' : 'Salvar Alterações'}</button>
        </div>
      </div>

      <div className="card" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '12px' }}>
        <div>
          <strong style={{ fontSize: '14px' }}>Backup & Controle do Daemon</strong>
          <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Exporte/restaure servidores e perfis, ou reinicie o serviço.</div>
        </div>
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
          <button type="button" className="btn" onClick={exportBackup}><Download size={14} /><span>Exportar</span></button>
          <label className="btn" style={{ cursor: 'pointer' }}><Upload size={14} /><span>Restaurar</span><input type="file" accept=".json" style={{ display: 'none' }} onChange={importBackup} /></label>
          <button type="button" className="btn" onClick={() => api.restartDaemon().then(() => onToast('Servidores reiniciados'))}><RotateCw size={14} /><span>Reiniciar</span></button>
          <button type="button" className="btn btn-danger" onClick={() => api.shutdownDaemon().then(() => onToast('Daemon encerrado'))}><Power size={14} /><span>Encerrar</span></button>
        </div>
      </div>
    </div>
  );
};
