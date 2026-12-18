import React, { useState } from 'react';
import { Eye, EyeOff, Plus, Trash2 } from 'lucide-react';
import { useI18n } from '../i18n';

export interface KVRow {
  id: string;
  key: string;
  value: string;
}

const SENSITIVE_KEY_RE = /(key|token|secret|password|passwd|auth|bearer|credential|pwd)/i;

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

interface KeyValueEditorProps {
  label: string;
  keyPlaceholder?: string;
  valuePlaceholder?: string;
  rows: KVRow[];
  onChange: (next: KVRow[]) => void;
  emptyHint?: string;
}

export const KeyValueEditor: React.FC<KeyValueEditorProps> = ({
  label,
  keyPlaceholder = 'CHAVE',
  valuePlaceholder = 'Valor',
  rows,
  onChange,
  emptyHint,
}) => {
  const { t } = useI18n();
  const effectiveEmptyHint = emptyHint ?? t('kv.empty');
  const [revealedIds, setRevealedIds] = useState<Record<string, boolean>>({});

  const addRow = () => {
    onChange([
      ...rows,
      { id: `kv-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`, key: '', value: '' },
    ]);
  };

  const updateRow = (id: string, field: 'key' | 'value', val: string) => {
    onChange(rows.map((r) => (r.id === id ? { ...r, [field]: val } : r)));
  };

  const removeRow = (id: string) => {
    onChange(rows.filter((r) => r.id !== id));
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
    }
  };

  const toggleReveal = (id: string) => {
    setRevealedIds((prev) => ({ ...prev, [id]: !prev[id] }));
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
            const isSensitive = SENSITIVE_KEY_RE.test(r.key);
            const showPlain = !isSensitive || !!revealedIds[r.id];
            return (
              <div
                key={r.id}
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'minmax(115px, 38%) minmax(0, 1fr) auto auto',
                  gap: '6px',
                  alignItems: 'center',
                }}
              >
                <input
                  className="input-field mono"
                  style={{ height: '32px', fontSize: '12px' }}
                  placeholder={keyPlaceholder}
                  value={r.key}
                  onPaste={(e) => handlePasteKey(r.id, e)}
                  onChange={(e) => updateRow(r.id, 'key', e.target.value)}
                />
                <input
                  className="input-field mono"
                  style={{ height: '32px', fontSize: '12px' }}
                  type={showPlain ? 'text' : 'password'}
                  placeholder={valuePlaceholder}
                  value={r.value}
                  onChange={(e) => updateRow(r.id, 'value', e.target.value)}
                />
                <button
                  type="button"
                  className="btn btn-sm"
                  style={{ width: '32px', padding: 0 }}
                  title={showPlain ? 'Ocultar valor' : 'Mostrar valor'}
                  onClick={() => toggleReveal(r.id)}
                >
                  {showPlain ? <EyeOff size={13} /> : <Eye size={13} />}
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-danger"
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
