import React, { useEffect, useRef, useState } from 'react';
import { Eye, EyeOff, Lock, Plus, Search, Trash2, Unlock } from 'lucide-react';
import { useI18n } from '../i18n';
import { api } from '../api';

export interface KVRow {
  id: string;
  key: string;
  value: string;
}

const SENSITIVE_KEY_RE = /(key|token|secret|password|passwd|auth|bearer|credential|pwd)/i;

/** Pure ${VAR} environment reference (no colon). */
const ENV_REF_RE = /^\$\{([^}:]*)\}$/;
/** Pure ${provider:ref} vault reference. */
const VAULT_REF_RE = /^\$\{([^}:]+):([^}]*)\}$/;

type Origin = 'value' | 'env' | 'vault';

const deriveOrigin = (value: string): Origin => {
  if (VAULT_REF_RE.test(value)) return 'vault';
  if (value !== '' && ENV_REF_RE.test(value)) return 'env';
  return 'value';
};

export function mapToRows(record?: Record<string, string>): KVRow[] {
  if (!record) return [];
  return Object.entries(record).map(([key, value], idx) => ({
    id: `kv-${idx}-${key}`,
    key,
    value,
  }));
}

export function rowsToMap(rows: KVRow[]): Record<string, string> | undefined {
  const out: Record<string, string> = {};
  let count = 0;
  for (const r of rows) {
    const k = r.key.trim();
    if (k) {
      out[k] = r.value;
      count++;
    }
  }
  return count > 0 ? out : undefined;
}

/** Splits "[env@]/folder/KEY" into its parts (same rules as the backend). */
function parseVaultRef(ref: string): { env: string; path: string; key: string } | null {
  let r = ref.trim();
  let env = '';
  const at = r.indexOf('@');
  if (at > 0) {
    env = r.slice(0, at);
    r = r.slice(at + 1);
  }
  const idx = r.lastIndexOf('/');
  let path = idx < 0 ? '/' : r.slice(0, idx) || '/';
  const key = idx < 0 ? r : r.slice(idx + 1);
  if (!key || !/^[A-Za-z0-9_.-]+$/.test(key)) return null;
  if (!path.startsWith('/')) path = '/' + path;
  return { env, path, key };
}

// Short-lived cache of folder listings so typing in many rows does not hammer the vault.
const listCache = new Map<string, { at: number; keys: string[] | null; error?: string }>();
async function listKeysCached(provider: string, path: string, env: string) {
  const ck = `${provider}\u0000${env}\u0000${path}`;
  const hit = listCache.get(ck);
  if (hit && Date.now() - hit.at < 30_000) return hit;
  let entry: { at: number; keys: string[] | null; error?: string };
  try {
    const res = await api.listSecretKeys(provider, path, env || undefined);
    entry = { at: Date.now(), keys: res.keys };
  } catch (e: any) {
    entry = { at: Date.now(), keys: null, error: e?.code === 'UNSUPPORTED' ? 'unsupported' : e?.message || 'error' };
  }
  listCache.set(ck, entry);
  return entry;
}

/** Names of the configured secret providers (empty when none). */
function useSecretProviderNames(): string[] {
  const [names, setNames] = useState<string[]>([]);
  useEffect(() => {
    let alive = true;
    api
      .getSettings()
      .then((s) => {
        if (alive) setNames(Object.keys(s.secretProviders || {}).sort());
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);
  return names;
}

interface ValueCellProps {
  rowId: string;
  value: string;
  showPlain: boolean;
  placeholder: string;
  providers: string[];
  origin: Origin;
  onChange: (v: string) => void;
}

const ValueCell: React.FC<ValueCellProps> = ({ value, showPlain, placeholder, providers, origin, onChange }) => {
  const { t } = useI18n();
  const inputStyle = { height: '32px', fontSize: '12px' } as const;

  // Vault pieces are kept locally so a half-filled reference is not lost while typing.
  const vm = value.match(VAULT_REF_RE);
  const [prov, setProv] = useState(vm ? vm[1] : providers[0] || '');
  const [ref, setRef] = useState(vm ? vm[2] : '');
  const [browseOpen, setBrowseOpen] = useState(false);
  const [browsePath, setBrowsePath] = useState('/');
  const [browseKeys, setBrowseKeys] = useState<string[] | null>(null);
  const [browseMsg, setBrowseMsg] = useState('');
  const [check, setCheck] = useState<'idle' | 'ok' | 'missing' | 'unknown'>('idle');
  const lastEmitted = useRef(value);

  useEffect(() => {
    if (origin !== 'vault') return;
    if (!prov && providers[0]) setProv(providers[0]);
  }, [providers, origin, prov]);

  // Re-sync when the value changes from outside (e.g. paste of a whole .env block).
  useEffect(() => {
    if (origin !== 'vault' || value === lastEmitted.current) return;
    const m = value.match(VAULT_REF_RE);
    if (m) {
      setProv(m[1]);
      setRef(m[2]);
    }
    lastEmitted.current = value;
  }, [value, origin]);

  const emitVault = (p: string, r: string) => {
    const next = p && r ? '${' + p + ':' + r + '}' : '';
    lastEmitted.current = next;
    onChange(next);
  };

  // Light existence check: lists the folder (names only) and looks for the key.
  useEffect(() => {
    if (origin !== 'vault' || !prov || !ref) {
      setCheck('idle');
      return;
    }
    const parsed = parseVaultRef(ref);
    if (!parsed) {
      setCheck('missing');
      return;
    }
    let alive = true;
    const timer = setTimeout(async () => {
      const res = await listKeysCached(prov, parsed.path, parsed.env);
      if (!alive) return;
      if (res.keys === null) setCheck('unknown');
      else setCheck(res.keys.includes(parsed.key) ? 'ok' : 'missing');
    }, 600);
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [origin, prov, ref]);

  if (origin === 'env') {
    const m = value.match(ENV_REF_RE);
    return (
      <input
        className="input-field mono"
        style={inputStyle}
        placeholder={t('secrets.var_name')}
        value={m ? m[1] : ''}
        onChange={(e) => {
          const name = e.target.value.replace(/[^A-Za-z0-9_]/g, '');
          onChange(name ? '${' + name + '}' : '');
        }}
      />
    );
  }

  if (origin === 'vault') {
    const providerOptions = prov && !providers.includes(prov) ? [prov, ...providers] : providers;
    const loadKeys = async () => {
      setBrowseMsg('');
      setBrowseKeys(null);
      const res = await listKeysCached(prov, browsePath || '/', '');
      if (res.keys === null) {
        setBrowseMsg(res.error === 'unsupported' ? t('kv.browse_unsupported') : res.error || 'error');
      } else {
        setBrowseKeys(res.keys);
        if (res.keys.length === 0) setBrowseMsg(t('kv.no_keys'));
      }
    };
    return (
      <div style={{ position: 'relative', display: 'flex', gap: '6px', alignItems: 'center' }}>
        <select
          className="input-field"
          style={{ ...inputStyle, width: '96px', flexShrink: 0 }}
          title={t('kv.provider')}
          value={prov}
          onChange={(e) => {
            setProv(e.target.value);
            emitVault(e.target.value, ref);
          }}
        >
          {providerOptions.map((p) => (
            <option key={p} value={p}>
              {p}
            </option>
          ))}
        </select>
        <input
          className="input-field mono"
          style={inputStyle}
          placeholder={t('kv.ref_placeholder')}
          value={ref}
          onChange={(e) => {
            setRef(e.target.value);
            emitVault(prov, e.target.value);
          }}
        />
        {(check === 'ok' || check === 'missing') && (
          <span
            title={check === 'ok' ? t('kv.ref_ok') : t('kv.ref_missing')}
            aria-label={check === 'ok' ? t('kv.ref_ok') : t('kv.ref_missing')}
            style={{
              width: '10px',
              height: '10px',
              borderRadius: '50%',
              flexShrink: 0,
              background: check === 'ok' ? 'var(--green)' : 'var(--red)',
            }}
          />
        )}
        <button
          type="button"
          className="btn btn-sm"
          style={{ width: '32px', padding: 0, flexShrink: 0 }}
          title={t('kv.browse')}
          onClick={() => setBrowseOpen(!browseOpen)}
        >
          <Search size={13} />
        </button>
        {browseOpen && (
          <div
            className="card"
            style={{ position: 'absolute', top: '36px', right: 0, zIndex: 20, width: '320px', padding: '10px', boxShadow: 'var(--shadow-float, 0 12px 32px rgba(17,24,39,.14))' }}
          >
            <div style={{ display: 'flex', gap: '6px', marginBottom: '8px' }}>
              <input
                className="input-field mono"
                style={inputStyle}
                placeholder={t('kv.browse_path')}
                value={browsePath}
                onChange={(e) => setBrowsePath(e.target.value)}
                onKeyDown={(e) => e.key === 'Enter' && loadKeys()}
              />
              <button type="button" className="btn btn-sm" onClick={loadKeys}>
                {t('kv.browse_load')}
              </button>
            </div>
            {browseMsg && <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{browseMsg}</div>}
            <div style={{ maxHeight: '180px', overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: '2px' }}>
              {(browseKeys || []).map((k) => (
                <button
                  key={k}
                  type="button"
                  className="btn btn-sm mono"
                  style={{ justifyContent: 'flex-start', border: 'none', background: 'transparent' }}
                  onClick={() => {
                    const base = (browsePath || '/').replace(/\/+$/, '');
                    const next = `${base}/${k}`;
                    setRef(next);
                    emitVault(prov, next);
                    setBrowseOpen(false);
                  }}
                >
                  {k}
                </button>
              ))}
            </div>
          </div>
        )}
      </div>
    );
  }

  return (
    <input
      className="input-field mono"
      style={inputStyle}
      type={showPlain ? 'text' : 'password'}
      placeholder={placeholder}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  );
};

interface KeyValueEditorProps {
  label: string;
  keyPlaceholder?: string;
  valuePlaceholder?: string;
  rows: KVRow[];
  onChange: (next: KVRow[]) => void;
  publicKeys?: string[];
  onPublicKeysChange?: (next: string[]) => void;
  emptyHint?: string;
}

export const KeyValueEditor: React.FC<KeyValueEditorProps> = ({
  label,
  keyPlaceholder = 'CHAVE',
  valuePlaceholder = 'Valor',
  rows,
  onChange,
  publicKeys,
  onPublicKeysChange,
  emptyHint,
}) => {
  const { t } = useI18n();
  const effectiveEmptyHint = emptyHint ?? t('kv.empty');
  const [revealedIds, setRevealedIds] = useState<Record<string, boolean>>({});
  // Tracks rows whose lock state was explicitly toggled by the user.
  const [manualLockIds, setManualLockIds] = useState<Record<string, boolean>>({});
  // Explicit origin chosen by the user; otherwise derived from the stored value.
  const [origins, setOrigins] = useState<Record<string, Origin>>({});
  const providers = useSecretProviderNames();

  const addRow = () => {
    onChange([
      ...rows,
      { id: `kv-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`, key: '', value: '' },
    ]);
  };

  const updateRow = (id: string, field: 'key' | 'value', val: string) => {
    const prevRow = rows.find((r) => r.id === id);
    onChange(rows.map((r) => (r.id === id ? { ...r, [field]: val } : r)));

    if (field === 'key' && onPublicKeysChange && prevRow) {
      const oldKey = prevRow.key.trim();
      const newKey = val.trim();
      const list = publicKeys ?? [];
      const wasPublic = oldKey !== '' && list.includes(oldKey);
      let next = oldKey !== '' ? list.filter((x) => x !== oldKey) : [...list];

      if (newKey !== '') {
        if (manualLockIds[id]) {
          if (wasPublic && !next.includes(newKey)) next.push(newKey);
        } else if (prevRow.value !== '••••••••') {
          if (!SENSITIVE_KEY_RE.test(newKey) && !next.includes(newKey)) {
            next.push(newKey);
          }
        } else if (wasPublic && !next.includes(newKey)) {
          next.push(newKey);
        }
      }
      if (next.length !== list.length || next.some((x, i) => x !== list[i])) {
        onPublicKeysChange(next);
      }
    }
  };

  const removeRow = (id: string) => {
    const target = rows.find((r) => r.id === id);
    onChange(rows.filter((r) => r.id !== id));
    if (target && onPublicKeysChange && publicKeys) {
      const k = target.key.trim();
      if (k && publicKeys.includes(k)) {
        onPublicKeysChange(publicKeys.filter((x) => x !== k));
      }
    }
  };

  const togglePublicKey = (row: KVRow) => {
    if (!onPublicKeysChange) return;
    const k = row.key.trim();
    if (!k) return;
    setManualLockIds((prev) => ({ ...prev, [row.id]: true }));
    const list = publicKeys ?? [];
    if (list.includes(k)) {
      onPublicKeysChange(list.filter((x) => x !== k));
    } else {
      onPublicKeysChange([...list, k]);
    }
  };

  const handlePasteKey = (id: string, e: React.ClipboardEvent<HTMLInputElement>) => {
    const text = e.clipboardData.getData('text');
    if (!text.includes('=') && !text.includes(':')) return;
    const lines = text
      .split(/\r?\n/)
      .map((l) => l.trim())
      .filter((l) => l && !l.startsWith('#'));
    if (lines.length < 1 || (!text.includes('\n') && !text.includes('='))) return;

    const parsed: KVRow[] = [];
    for (const ln of lines) {
      const sepIdx = ln.indexOf('=') >= 0 ? ln.indexOf('=') : ln.indexOf(':');
      if (sepIdx > 0) {
        parsed.push({
          id: `kv-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
          key: ln.slice(0, sepIdx).trim(),
          value: ln.slice(sepIdx + 1).trim(),
        });
      }
    }
    if (parsed.length > 0) {
      e.preventDefault();
      const idx = rows.findIndex((r) => r.id === id);
      const next = [...rows];
      next.splice(idx, 1, ...parsed);
      onChange(next);
      if (onPublicKeysChange) {
        const pub = new Set(publicKeys ?? []);
        for (const p of parsed) {
          if (!SENSITIVE_KEY_RE.test(p.key)) {
            pub.add(p.key);
          } else {
            pub.delete(p.key);
          }
        }
        onPublicKeysChange(Array.from(pub));
      }
    }
  };

  const toggleReveal = (id: string) => {
    setRevealedIds((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const changeOrigin = (row: KVRow, next: Origin) => {
    const current = origins[row.id] ?? deriveOrigin(row.value);
    if (current === next) return;
    setOrigins((prev) => ({ ...prev, [row.id]: next }));
    // A reference of another kind is meaningless in the new mode; start clean.
    updateRow(row.id, 'value', '');
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
        <span style={{ fontSize: '12px', fontWeight: 600, color: 'var(--text-secondary)' }}>
          {label} ({rows.filter((r) => r.key.trim()).length})
        </span>
        <button type="button" className="btn btn-sm" onClick={addRow}>
          <Plus size={13} />
          <span>{t('kv.add')}</span>
        </button>
      </div>

      {rows.length === 0 ? (
        <div
          style={{
            padding: '10px 12px',
            borderRadius: '9px',
            border: '1px dashed var(--border-strong)',
            background: 'var(--bg-subtle)',
            fontSize: '12px',
            color: 'var(--text-secondary)',
          }}
        >
          {effectiveEmptyHint}
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
          {rows.map((r) => {
            const origin = origins[r.id] ?? deriveOrigin(r.value);
            const isSensitive = SENSITIVE_KEY_RE.test(r.key);
            const keyTrimmed = r.key.trim();
            const isPublic = !!onPublicKeysChange && keyTrimmed !== '' && (publicKeys ?? []).includes(keyTrimmed);
            const showPlain = onPublicKeysChange ? isPublic : (!isSensitive || !!revealedIds[r.id]);
            return (
              <div
                key={r.id}
                className="kv-row"
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'minmax(105px, 24%) 122px minmax(0, 1fr) auto auto',
                  gap: '6px',
                  alignItems: 'center',
                }}
              >
                <input
                  className="input-field mono kv-key"
                  style={{ height: '32px', fontSize: '12px' }}
                  placeholder={keyPlaceholder}
                  value={r.key}
                  onPaste={(e) => handlePasteKey(r.id, e)}
                  onChange={(e) => updateRow(r.id, 'key', e.target.value)}
                />
                <select
                  className="input-field kv-origin"
                  style={{ height: '32px', fontSize: '12px', padding: '0 6px' }}
                  title={t('kv.origin')}
                  value={origin}
                  onChange={(e) => changeOrigin(r, e.target.value as Origin)}
                >
                  <option value="value">{t('kv.origin_value')}</option>
                  <option value="env">{t('kv.origin_env')}</option>
                  {(providers.length > 0 || origin === 'vault') && <option value="vault">{t('kv.origin_vault')}</option>}
                </select>
                <div className="kv-value" style={{ gridColumn: origin === 'value' ? undefined : 'span 2', minWidth: 0 }}>
                  <ValueCell
                    rowId={r.id}
                    value={r.value}
                    showPlain={showPlain}
                    placeholder={valuePlaceholder}
                    providers={providers}
                    origin={origin}
                    onChange={(v) => updateRow(r.id, 'value', v)}
                  />
                </div>
                {origin === 'value' ? (
                  onPublicKeysChange ? (
                    <button
                      type="button"
                      className={`btn btn-sm ${isPublic ? '' : 'btn-primary'}`}
                      style={{ width: '32px', padding: 0 }}
                      disabled={!keyTrimmed}
                      title={
                        isPublic
                          ? 'Visível (não ofuscada) — clique no cadeado para ofuscar'
                          : 'Ofuscada — clique no cadeado para deixar visível'
                      }
                      onClick={() => togglePublicKey(r)}
                    >
                      {isPublic ? <Unlock size={13} /> : <Lock size={13} />}
                    </button>
                  ) : (
                    <button
                      type="button"
                      className="btn btn-sm kv-eye"
                      style={{ width: '32px', padding: 0 }}
                      title={showPlain ? 'Ocultar valor' : 'Mostrar valor'}
                      onClick={() => toggleReveal(r.id)}
                    >
                      {showPlain ? <EyeOff size={13} /> : <Eye size={13} />}
                    </button>
                  )
                ) : null}
                <button
                  type="button"
                  className="btn btn-sm btn-danger kv-del"
                  style={{ width: '32px', padding: 0 }}
                  title="Remover linha"
                  onClick={() => removeRow(r.id)}
                >
                  <Trash2 size={13} />
                </button>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
