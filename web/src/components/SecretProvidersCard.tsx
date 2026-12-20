import React, { useState } from 'react';
import { KeyRound, Plus, Trash2 } from 'lucide-react';
import type { SecretProviderConfig, SecretProviderType } from '../types';
import { api } from '../api';
import { useI18n } from '../i18n';

const MASK = '••••••••';
const SLUG_RE = /^[a-zA-Z0-9_-]{1,64}$/;
const ENV_REF_RE = /^\$\{([^}:]*)\}$/;

type Providers = Record<string, SecretProviderConfig>;
type TestState = { state: 'idle' | 'testing' | 'ok' | 'error'; message?: string };

interface Props {
  providers: Providers;
  onChange: (next: Providers) => void;
  /** Persists the current settings draft (providers included). Must throw on failure. */
  onSave: (next: Providers) => Promise<void>;
  onToast: (msg: string) => void;
}

interface Editing {
  name: string;
  isNew: boolean;
  cfg: SecretProviderConfig;
}

const emptyConfig = (type: SecretProviderType): SecretProviderConfig =>
  type === 'exec'
    ? { type, command: '', args: ['{ref}'] }
    : { type, siteUrl: 'https://app.infisical.com', projectId: '', environment: 'prod', clientId: '', clientSecret: '' };

/** Credential field: literal value (masked) or ${VAR} OS environment reference. Never a vault reference. */
const CredentialField: React.FC<{
  label: string;
  value: string;
  onChange: (v: string) => void;
}> = ({ label, value, onChange }) => {
  const { t } = useI18n();
  const envMatch = value.match(ENV_REF_RE);
  const [mode, setMode] = useState<'value' | 'var'>(envMatch ? 'var' : 'value');
  const [reveal, setReveal] = useState(false);

  return (
    <label style={{ gridColumn: 'span 2' }}>
      <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{label}</span>
      <div style={{ display: 'flex', gap: '6px', alignItems: 'center' }}>
        {mode === 'var' ? (
          <input
            className="input-field mono"
            placeholder={t('secrets.var_name')}
            value={envMatch ? envMatch[1] : ''}
            onChange={(e) => onChange(e.target.value ? '${' + e.target.value.replace(/[^A-Za-z0-9_]/g, '') + '}' : '')}
          />
        ) : (
          <input
            className="input-field mono"
            type={reveal || value === '' ? 'text' : 'password'}
            value={value}
            onFocus={(e) => {
              if (value === MASK) e.target.select();
            }}
            onChange={(e) => onChange(e.target.value)}
            onDoubleClick={() => setReveal(!reveal)}
          />
        )}
        <div className="tabs-bar" style={{ margin: 0, flexShrink: 0, flexWrap: 'nowrap', border: '1px solid var(--border)', borderRadius: '8px', overflow: 'hidden', gap: 0 }}>
          {(['value', 'var'] as const).map((m) => (
            <button
              key={m}
              type="button"
              className={`tab-btn ${mode === m ? 'active' : ''}`}
              style={{ padding: '6px 10px', fontSize: '11.5px', whiteSpace: 'nowrap', borderBottom: 'none', marginBottom: 0 }}
              onClick={() => {
                if (mode !== m) {
                  setMode(m);
                  onChange('');
                }
              }}
            >
              {m === 'value' ? t('secrets.mode_value') : t('secrets.mode_var')}
            </button>
          ))}
        </div>
      </div>
    </label>
  );
};

const summarize = (cfg: SecretProviderConfig, t: (k: string, v?: Record<string, string | number>) => string) => {
  if (cfg.type === 'exec') return t('secrets.summary_exec', { cmd: cfg.command || '—' });
  let host = cfg.siteUrl || '—';
  try {
    host = new URL(cfg.siteUrl || '').host || host;
  } catch {
    /* keep raw */
  }
  return t('secrets.summary_infisical', { host, env: cfg.environment || 'prod' });
};

export const SecretProvidersCard: React.FC<Props> = ({ providers, onChange, onSave, onToast }) => {
  const { t } = useI18n();
  const [editing, setEditing] = useState<Editing | null>(null);
  const [status, setStatus] = useState<Record<string, TestState>>({});
  const [busy, setBusy] = useState(false);

  const names = Object.keys(providers).sort();

  const runTest = async (name: string) => {
    setStatus((s) => ({ ...s, [name]: { state: 'testing' } }));
    try {
      const res = await api.testSecretProvider(name);
      setStatus((s) => ({ ...s, [name]: res.ok ? { state: 'ok' } : { state: 'error', message: res.error } }));
    } catch (e: any) {
      setStatus((s) => ({ ...s, [name]: { state: 'error', message: e?.message } }));
    }
  };

  const startNew = () => setEditing({ name: '', isNew: true, cfg: emptyConfig('infisical') });
  const startEdit = (name: string) =>
    setEditing({ name, isNew: false, cfg: { ...providers[name], args: [...(providers[name].args || [])] } });

  const patch = (p: Partial<SecretProviderConfig>) => editing && setEditing({ ...editing, cfg: { ...editing.cfg, ...p } });

  const saveEditing = async () => {
    if (!editing) return;
    const name = editing.name.trim();
    if (!SLUG_RE.test(name)) {
      onToast(t('secrets.invalid_name'));
      return;
    }
    if (editing.isNew && providers[name]) {
      onToast(t('secrets.exists'));
      return;
    }
    const cfg: SecretProviderConfig = { ...editing.cfg };
    if (cfg.type === 'exec') {
      cfg.args = (cfg.args || []).map((a) => a.trimEnd()).filter((a) => a !== '');
    }
    const next = { ...providers, [name]: cfg };
    setBusy(true);
    try {
      onChange(next);
      await onSave(next);
      onToast(t('secrets.saved'));
      setEditing(null);
      await runTest(name);
    } catch (e: any) {
      onToast(`Erro: ${e?.message}`);
    } finally {
      setBusy(false);
    }
  };

  const remove = async (name: string) => {
    const next = { ...providers };
    delete next[name];
    setBusy(true);
    try {
      onChange(next);
      await onSave(next);
      onToast(t('secrets.removed'));
    } catch (e: any) {
      onToast(`Erro: ${e?.message}`);
    } finally {
      setBusy(false);
    }
  };

  const badge = (name: string) => {
    const st = status[name]?.state ?? 'idle';
    if (st === 'ok') return <span className="badge badge-green">● {t('secrets.connected')}</span>;
    if (st === 'error')
      return (
        <span className="badge badge-red" title={status[name]?.message}>
          ● {t('secrets.error')}
          {status[name]?.message ? `: ${status[name]?.message?.slice(0, 60)}` : ''}
        </span>
      );
    if (st === 'testing') return <span className="badge">{t('secrets.testing')}</span>;
    return <span className="badge badge-amber">{t('secrets.not_tested')}</span>;
  };

  return (
    <>
      <div className="card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '6px', gap: '10px', flexWrap: 'wrap' }}>
          <strong style={{ fontSize: '15px', display: 'flex', alignItems: 'center', gap: '7px' }}>
            <KeyRound size={15} color="var(--accent)" /> {t('secrets.title')}
          </strong>
          <button type="button" className="btn btn-primary btn-sm" onClick={startNew} disabled={busy}>
            <Plus size={13} />
            <span>{t('secrets.add')}</span>
          </button>
        </div>
        <p style={{ fontSize: '12px', color: 'var(--text-secondary)', margin: '0 0 12px' }}>{t('secrets.desc')}</p>

        {names.length === 0 ? (
          <div style={{ padding: '10px 12px', borderRadius: '9px', border: '1px dashed var(--border-strong)', background: 'var(--bg-subtle)', fontSize: '12px', color: 'var(--text-secondary)' }}>
            {t('secrets.empty')}
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
            {names.map((name) => (
              <div
                key={name}
                style={{ display: 'flex', alignItems: 'center', gap: '12px', padding: '10px 12px', border: '1px solid var(--border)', borderRadius: '10px', background: 'var(--bg-subtle)', flexWrap: 'wrap' }}
              >
                <strong className="mono" style={{ minWidth: '90px' }}>{name}</strong>
                <span style={{ flex: 1, fontSize: '12px', color: 'var(--text-secondary)', minWidth: '180px' }}>{summarize(providers[name], t)}</span>
                {badge(name)}
                <button type="button" className="btn btn-sm" disabled={busy || status[name]?.state === 'testing'} onClick={() => runTest(name)}>
                  {t('secrets.test')}
                </button>
                <button type="button" className="btn btn-sm" disabled={busy} onClick={() => startEdit(name)}>
                  {t('secrets.edit')}
                </button>
                <button type="button" className="btn btn-sm btn-danger" style={{ width: '30px', padding: 0 }} title={t('secrets.remove')} disabled={busy} onClick={() => remove(name)}>
                  <Trash2 size={13} />
                </button>
              </div>
            ))}
          </div>
        )}
      </div>

      {editing && (
        <div className="card">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '12px', gap: '8px', flexWrap: 'wrap' }}>
            <strong style={{ fontSize: '15px' }}>
              {editing.isNew ? t('secrets.new_title') : t('secrets.edit_title', { name: editing.name })}
            </strong>
            {editing.cfg.type === 'infisical' && <span className="badge badge-amber">{t('secrets.no_vault_ref')}</span>}
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))', gap: '12px' }}>
            <label>
              <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.name')}</span>
              <input
                className="input-field mono"
                disabled={!editing.isNew}
                value={editing.name}
                placeholder="infisical"
                onChange={(e) => setEditing({ ...editing, name: e.target.value })}
              />
            </label>
            <label>
              <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.type')}</span>
              <select
                className="input-field"
                disabled={!editing.isNew}
                value={editing.cfg.type}
                onChange={(e) => setEditing({ ...editing, cfg: emptyConfig(e.target.value as SecretProviderType) })}
              >
                <option value="infisical">{t('secrets.type_infisical')}</option>
                <option value="exec">{t('secrets.type_exec')}</option>
              </select>
            </label>

            {editing.cfg.type === 'infisical' ? (
              <>
                <label>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.site_url')}</span>
                  <input className="input-field mono" value={editing.cfg.siteUrl || ''} onChange={(e) => patch({ siteUrl: e.target.value })} />
                </label>
                <label>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.project_id')}</span>
                  <input className="input-field mono" value={editing.cfg.projectId || ''} onChange={(e) => patch({ projectId: e.target.value })} />
                </label>
                <label>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.environment')}</span>
                  <input className="input-field mono" value={editing.cfg.environment || ''} placeholder="prod" onChange={(e) => patch({ environment: e.target.value })} />
                </label>
                <label>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.cache_ttl')}</span>
                  <input
                    className="input-field mono"
                    type="number"
                    min={0}
                    placeholder="300"
                    value={editing.cfg.cacheTtlSec ?? ''}
                    onChange={(e) => patch({ cacheTtlSec: e.target.value === '' ? undefined : Number(e.target.value) })}
                  />
                </label>
                <CredentialField label={t('secrets.client_id')} value={editing.cfg.clientId || ''} onChange={(v) => patch({ clientId: v })} />
                <CredentialField label={t('secrets.client_secret')} value={editing.cfg.clientSecret || ''} onChange={(v) => patch({ clientSecret: v })} />
              </>
            ) : (
              <>
                <label>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.command')}</span>
                  <input className="input-field mono" value={editing.cfg.command || ''} placeholder="op" onChange={(e) => patch({ command: e.target.value })} />
                </label>
                <label>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.cache_ttl')}</span>
                  <input
                    className="input-field mono"
                    type="number"
                    min={0}
                    placeholder="300"
                    value={editing.cfg.cacheTtlSec ?? ''}
                    onChange={(e) => patch({ cacheTtlSec: e.target.value === '' ? undefined : Number(e.target.value) })}
                  />
                </label>
                <label style={{ gridColumn: '1 / -1' }}>
                  <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('secrets.args')}</span>
                  <textarea
                    className="input-field mono"
                    rows={3}
                    value={(editing.cfg.args || []).join('\n')}
                    onChange={(e) => patch({ args: e.target.value.split('\n') })}
                  />
                  <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>{t('secrets.args_hint')}</span>
                </label>
              </>
            )}
          </div>

          <div style={{ display: 'flex', gap: '8px', marginTop: '14px', justifyContent: 'flex-end' }}>
            <button type="button" className="btn" disabled={busy} onClick={() => setEditing(null)}>
              {t('common.cancel')}
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={saveEditing}>
              {t('secrets.save')}
            </button>
          </div>
        </div>
      )}
    </>
  );
};
