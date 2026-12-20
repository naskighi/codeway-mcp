import React, { useState } from 'react';
import { Library, Plus, Trash2 } from 'lucide-react';
import type { RegistryConfig } from '../types';
import { api } from '../api';
import { useI18n } from '../i18n';
import { KeyValueEditor, type KVRow, mapToRows, rowsToMap } from './KeyValueEditor';

const SLUG_RE = /^[a-zA-Z0-9_-]{1,64}$/;
const OFFICIAL_URL = 'https://registry.modelcontextprotocol.io';

type TestState = { state: 'idle' | 'testing' | 'ok' | 'error'; message?: string };

interface Props {
  registries: RegistryConfig[];
  /** Persists the new list. Must throw on failure. */
  onSave: (next: RegistryConfig[]) => Promise<void>;
  onToast: (msg: string) => void;
}

interface Editing {
  isNew: boolean;
  index: number;
  cfg: RegistryConfig;
  headers: KVRow[];
}

const slugFrom = (name: string) =>
  name
    .toLowerCase()
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9_-]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 64);

export const RegistriesCard: React.FC<Props> = ({ registries, onSave, onToast }) => {
  const { t } = useI18n();
  const [editing, setEditing] = useState<Editing | null>(null);
  const [status, setStatus] = useState<Record<string, TestState>>({});
  const [busy, setBusy] = useState(false);

  const runTest = async (id: string) => {
    setStatus((s) => ({ ...s, [id]: { state: 'testing' } }));
    try {
      const res = await api.testRegistry(id);
      setStatus((s) => ({ ...s, [id]: res.ok ? { state: 'ok' } : { state: 'error', message: res.error } }));
    } catch (e: any) {
      setStatus((s) => ({ ...s, [id]: { state: 'error', message: e?.message } }));
    }
  };

  const persist = async (next: RegistryConfig[], okMsg: string) => {
    setBusy(true);
    try {
      await onSave(next);
      onToast(okMsg);
      return true;
    } catch (e: any) {
      onToast(`Erro: ${e?.message}`);
      return false;
    } finally {
      setBusy(false);
    }
  };

  const saveEditing = async () => {
    if (!editing) return;
    const cfg: RegistryConfig = {
      ...editing.cfg,
      id: (editing.cfg.id || slugFrom(editing.cfg.name)).trim(),
      name: editing.cfg.name.trim(),
      baseUrl: editing.cfg.type === 'catalog' ? editing.cfg.baseUrl.trim() : editing.cfg.baseUrl.trim().replace(/\/+$/, ''),
      headers: rowsToMap(editing.headers),
    };
    if (!cfg.name) return onToast(t('registries.name_required'));
    if (!SLUG_RE.test(cfg.id)) return onToast(t('registries.invalid_id'));
    if (!/^https?:\/\/[^/]+/i.test(cfg.baseUrl)) return onToast(t('registries.invalid_url'));
    if (registries.some((r, i) => r.id === cfg.id && i !== editing.index)) return onToast(t('registries.exists'));
    const next = [...registries];
    if (editing.isNew) next.push(cfg);
    else next[editing.index] = cfg;
    if (await persist(next, t('registries.saved'))) {
      setEditing(null);
      runTest(cfg.id);
    }
  };

  const toggle = (i: number) => {
    const next = registries.map((r, idx) => (idx === i ? { ...r, disabled: !r.disabled } : r));
    persist(next, t('registries.saved'));
  };

  const remove = (i: number) => persist(registries.filter((_, idx) => idx !== i), t('registries.removed'));

  const restoreOfficial = () =>
    persist([...registries, { id: 'official', name: 'MCP Registry (oficial)', baseUrl: OFFICIAL_URL }], t('registries.saved'));

  const badge = (id: string) => {
    const st = status[id]?.state ?? 'idle';
    if (st === 'ok') return <span className="badge badge-green">● {t('secrets.connected')}</span>;
    if (st === 'error')
      return (
        <span className="badge badge-red" title={status[id]?.message}>
          ● {t('secrets.error')}
          {status[id]?.message ? `: ${status[id]?.message?.slice(0, 60)}` : ''}
        </span>
      );
    if (st === 'testing') return <span className="badge">{t('secrets.testing')}</span>;
    return null;
  };

  return (
    <>
      <div className="card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '6px', gap: '10px', flexWrap: 'wrap' }}>
          <strong style={{ fontSize: '15px', display: 'flex', alignItems: 'center', gap: '7px' }}>
            <Library size={15} color="var(--accent)" /> {t('registries.title')}
          </strong>
          <button
            type="button"
            className="btn btn-primary btn-sm"
            disabled={busy}
            onClick={() => setEditing({ isNew: true, index: -1, cfg: { id: '', name: '', baseUrl: 'https://' }, headers: [] })}
          >
            <Plus size={13} />
            <span>{t('registries.add')}</span>
          </button>
        </div>
        <p style={{ fontSize: '12px', color: 'var(--text-secondary)', margin: '0 0 12px' }}>{t('registries.desc')}</p>

        {registries.length === 0 ? (
          <div style={{ padding: '10px 12px', borderRadius: '9px', border: '1px dashed var(--border-strong)', background: 'var(--bg-subtle)', fontSize: '12px', color: 'var(--text-secondary)', display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
            <span>{t('registries.empty')}</span>
            <button type="button" className="btn btn-sm" disabled={busy} onClick={restoreOfficial}>
              {t('registries.restore_official')}
            </button>
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
            {registries.map((r, i) => (
              <div
                key={r.id}
                style={{ display: 'flex', alignItems: 'center', gap: '12px', padding: '10px 12px', border: '1px solid var(--border)', borderRadius: '10px', background: 'var(--bg-subtle)', flexWrap: 'wrap', opacity: r.disabled ? 0.6 : 1 }}
              >
                <div style={{ flex: 1, minWidth: '180px' }}>
                  <strong>{r.name}</strong>{' '}
                  <span className="badge badge-gray" style={{ fontSize: '10.5px' }}>
                    {r.type === 'catalog' ? t('registries.type_catalog_short') : t('registries.type_registry_short')}
                  </span>
                  <div className="mono" style={{ fontSize: '11.5px', color: 'var(--text-secondary)', wordBreak: 'break-all' }}>{r.baseUrl}</div>
                </div>
                {badge(r.id)}
                <button type="button" className={`switch ${r.disabled ? '' : 'on'}`} title={t('registries.enabled')} disabled={busy} onClick={() => toggle(i)} />
                <button type="button" className="btn btn-sm" disabled={busy || status[r.id]?.state === 'testing'} onClick={() => runTest(r.id)}>
                  {t('secrets.test')}
                </button>
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={busy}
                  onClick={() => setEditing({ isNew: false, index: i, cfg: { ...r }, headers: mapToRows(r.headers) })}
                >
                  {t('secrets.edit')}
                </button>
                <button type="button" className="btn btn-sm btn-danger" style={{ width: '30px', padding: 0 }} title={t('secrets.remove')} disabled={busy} onClick={() => remove(i)}>
                  <Trash2 size={13} />
                </button>
              </div>
            ))}
          </div>
        )}
      </div>

      {editing && (
        <div className="card">
          <strong style={{ fontSize: '15px', display: 'block', marginBottom: '12px' }}>
            {editing.isNew ? t('registries.new_title') : t('registries.edit_title', { name: editing.cfg.name })}
          </strong>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 1fr))', gap: '12px', marginBottom: '12px' }}>
            <label>
              <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('registries.name')}</span>
              <input className="input-field" value={editing.cfg.name} onChange={(e) => setEditing({ ...editing, cfg: { ...editing.cfg, name: e.target.value } })} />
            </label>
            <label>
              <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('registries.id')}</span>
              <input
                className="input-field mono"
                disabled={!editing.isNew}
                placeholder={slugFrom(editing.cfg.name) || 'meu-registry'}
                value={editing.cfg.id}
                onChange={(e) => setEditing({ ...editing, cfg: { ...editing.cfg, id: e.target.value } })}
              />
            </label>
            <label style={{ gridColumn: '1 / -1' }}>
              <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('registries.type')}</span>
              <select
                className="input-field"
                value={editing.cfg.type || 'registry'}
                onChange={(e) => setEditing({ ...editing, cfg: { ...editing.cfg, type: e.target.value as RegistryConfig['type'] } })}
              >
                <option value="registry">{t('registries.type_registry')}</option>
                <option value="catalog">{t('registries.type_catalog')}</option>
              </select>
            </label>
            <label style={{ gridColumn: '1 / -1' }}>
              <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                {editing.cfg.type === 'catalog' ? t('registries.catalog_url') : t('registries.base_url')}
              </span>
              <input className="input-field mono" value={editing.cfg.baseUrl} onChange={(e) => setEditing({ ...editing, cfg: { ...editing.cfg, baseUrl: e.target.value } })} />
              <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
                {editing.cfg.type === 'catalog' ? t('registries.catalog_url_hint') : t('registries.base_url_hint')}
              </span>
            </label>
          </div>
          <KeyValueEditor
            label={t('registries.headers')}
            keyPlaceholder="Authorization"
            valuePlaceholder="Bearer ..."
            rows={editing.headers}
            onChange={(rows) => setEditing({ ...editing, headers: rows })}
            emptyHint={t('registries.headers_empty')}
          />
          <div style={{ display: 'flex', gap: '8px', marginTop: '14px', justifyContent: 'flex-end' }}>
            <button type="button" className="btn" disabled={busy} onClick={() => setEditing(null)}>
              {t('common.cancel')}
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={saveEditing}>
              {t('common.save')}
            </button>
          </div>
        </div>
      )}
    </>
  );
};
