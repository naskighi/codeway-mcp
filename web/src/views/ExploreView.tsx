import React, { useEffect, useMemo, useRef, useState } from 'react';
import { AlertTriangle, Compass, ExternalLink, Plus, RefreshCw, Search } from 'lucide-react';
import type { AppSettings, RegistryDetail, RegistryEntry, RegistryInstallOption, RuntimeDiagnostic, ServerConfig } from '../types';
import { api } from '../api';
import { useI18n } from '../i18n';
import { KeyValueEditor, type KVRow, mapToRows, rowsToMap } from '../components/KeyValueEditor';

interface ExploreViewProps {
  settings: AppSettings | null;
  servers: ServerConfig[];
  runtimes: RuntimeDiagnostic[];
  onAdded: (name: string) => Promise<void>;
  onOpenSettings: () => void;
  onOpenAiImport: (url: string) => void;
  onToast: (msg: string) => void;
}

const KINDS = ['remote', 'npm', 'pypi', 'oci'] as const;
const KIND_LABEL: Record<string, string> = { remote: 'Remoto', npm: 'npm', pypi: 'PyPI', oci: 'Docker', mcpb: 'MCPB', link: 'Link', config: 'Config' };
const SLUG_RE = /^[a-zA-Z0-9_-]{1,64}$/;

export const ExploreView: React.FC<ExploreViewProps> = ({ settings, servers, runtimes, onAdded, onOpenSettings, onOpenAiImport, onToast }) => {
  const { t } = useI18n();
  const registries = useMemo(() => (settings?.registries || []).filter((r) => !r.disabled), [settings]);
  const [regId, setRegId] = useState('');
  const [query, setQuery] = useState('');
  const [debounced, setDebounced] = useState('');
  const [kind, setKind] = useState<string>('');
  const [items, setItems] = useState<RegistryEntry[]>([]);
  const [cursor, setCursor] = useState<string | undefined>();
  const [total, setTotal] = useState<number | undefined>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [selected, setSelected] = useState<string>('');
  const [detail, setDetail] = useState<RegistryDetail | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [optionId, setOptionId] = useState('');
  const [name, setName] = useState('');
  const [envRows, setEnvRows] = useState<KVRow[]>([]);
  const [headerRows, setHeaderRows] = useState<KVRow[]>([]);
  const [saving, setSaving] = useState(false);
  const reqSeq = useRef(0);
  const detailRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!registries.find((r) => r.id === regId)) setRegId(registries[0]?.id || '');
  }, [registries, regId]);

  useEffect(() => {
    const h = setTimeout(() => setDebounced(query.trim()), 400);
    return () => clearTimeout(h);
  }, [query]);

  const load = async (more: boolean) => {
    if (!regId) return;
    const seq = ++reqSeq.current;
    setLoading(true);
    setError('');
    try {
      const page = await api.listRegistryServers(regId, debounced, more ? cursor : undefined);
      if (seq !== reqSeq.current) return;
      setItems((prev) => (more ? [...prev, ...page.items.filter((i) => !prev.some((p) => p.name === i.name))] : page.items));
      setCursor(page.nextCursor || undefined);
      setTotal(page.total);
    } catch (e: any) {
      if (seq !== reqSeq.current) return;
      setError(e?.message || 'error');
      if (!more) setItems([]);
    } finally {
      if (seq === reqSeq.current) setLoading(false);
    }
  };

  useEffect(() => {
    setCursor(undefined);
    load(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [regId, debounced]);

  const visible = kind ? items.filter((i) => i.kinds.includes(kind)) : items;

  const installedBySource = useMemo(() => new Set(servers.map((s) => s.sourceUrl).filter(Boolean)), [servers]);
  const missingRuntime = (cmd?: string) => !!cmd && runtimes.some((r) => r.command === cmd && !r.available);

  const pickOption = (opt: RegistryInstallOption | undefined) => {
    if (!opt) return;
    setOptionId(opt.id);
    setName(opt.config.name);
    setEnvRows(mapToRows(opt.config.env));
    setHeaderRows(mapToRows(opt.config.headers));
  };

  const openDetail = async (entry: RegistryEntry) => {
    setSelected(entry.name);
    setDetail(null);
    setDetailLoading(true);
    try {
      const d = await api.getRegistryServer(regId, entry.name);
      setDetail(d);
      pickOption(d.options.find((o) => o.supported) || d.options[0]);
      setTimeout(() => detailRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' }), 50);
    } catch (e: any) {
      onToast(e?.message || 'error');
    } finally {
      setDetailLoading(false);
    }
  };

  const option = detail?.options.find((o) => o.id === optionId);
  const isRemote = option?.kind === 'remote' || (option?.kind === 'config' && !!option?.config.url);
  const isAi = option?.kind === 'ai';
  const installed = !!option && installedBySource.has(option.config.sourceUrl);
  const nameTaken = servers.some((s) => s.name === name.trim());

  const install = async () => {
    if (!option) return;
    const n = name.trim();
    if (!SLUG_RE.test(n)) return onToast(t('explore.invalid_name'));
    if (nameTaken) return onToast(t('explore.name_taken', { name: n }));
    const env = rowsToMap(envRows);
    const missing = option.inputs.filter((i) => i.required && !(i.header ? rowsToMap(headerRows)?.[i.name] : env?.[i.name]));
    if (missing.length > 0) return onToast(t('explore.missing_required', { names: missing.map((m) => m.name).join(', ') }));
    const cfg: ServerConfig = { ...option.config, name: n, env, headers: isRemote ? rowsToMap(headerRows) : option.config.headers };
    setSaving(true);
    try {
      await api.createServer(cfg);
      onToast(t('explore.added', { name: n }));
      await onAdded(n);
    } catch (e: any) {
      onToast(`Erro: ${e?.message}`);
    } finally {
      setSaving(false);
    }
  };

  if (registries.length === 0) {
    return (
      <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: '10px', alignItems: 'flex-start' }}>
        <strong style={{ fontSize: '15px' }}>{t('explore.no_registries')}</strong>
        <span style={{ fontSize: '13px', color: 'var(--text-secondary)' }}>{t('explore.no_registries_desc')}</span>
        <button type="button" className="btn btn-primary btn-sm" onClick={onOpenSettings}>{t('explore.open_settings')}</button>
      </div>
    );
  }

  return (
    <div className="split-explore">
      <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: '10px', minWidth: 0 }}>
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
          {registries.length > 1 && (
            <select className="input-field" style={{ flex: '0 0 auto', maxWidth: '200px' }} value={regId} onChange={(e) => setRegId(e.target.value)}>
              {registries.map((r) => (
                <option key={r.id} value={r.id}>{r.name}</option>
              ))}
            </select>
          )}
          <div style={{ position: 'relative', flex: 1, minWidth: '180px' }}>
            <Search size={14} style={{ position: 'absolute', left: '10px', top: '50%', transform: 'translateY(-50%)', color: 'var(--text-muted)' }} />
            <input className="input-field" style={{ paddingLeft: '30px' }} placeholder={t('explore.search_placeholder')} value={query} onChange={(e) => setQuery(e.target.value)} />
          </div>
        </div>
        <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
          <button type="button" className={`btn btn-sm ${kind === '' ? 'btn-primary' : ''}`} onClick={() => setKind('')}>{t('explore.kind_all')}</button>
          {KINDS.map((k) => (
            <button key={k} type="button" className={`btn btn-sm ${kind === k ? 'btn-primary' : ''}`} onClick={() => setKind(k)}>{KIND_LABEL[k]}</button>
          ))}
        </div>

        {total !== undefined && !error && (
          <div style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>{t('explore.catalog_total', { n: total })}</div>
        )}

        {error && (
          <div style={{ padding: '10px', borderRadius: '10px', background: 'var(--red-soft)', color: 'var(--red)', fontSize: '12px' }}>{error}</div>
        )}

        <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
          {visible.map((it) => (
            <div key={it.name} className={`list-item ${selected === it.name ? 'active' : ''}`} style={{ display: 'flex', gap: '10px', alignItems: 'flex-start', cursor: 'pointer' }} onClick={() => openDetail(it)}>
              {it.icon ? (
                <img src={it.icon} alt="" style={{ width: '28px', height: '28px', borderRadius: '7px', objectFit: 'cover', flexShrink: 0 }} onError={(e) => ((e.target as HTMLImageElement).style.visibility = 'hidden')} />
              ) : (
                <div style={{ width: '28px', height: '28px', borderRadius: '7px', background: 'var(--bg-subtle)', display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0 }}>
                  <Compass size={15} color="var(--accent)" />
                </div>
              )}
              <div style={{ minWidth: 0, flex: 1 }}>
                <div style={{ display: 'flex', gap: '6px', alignItems: 'baseline', flexWrap: 'wrap' }}>
                  <strong style={{ fontSize: '13px' }}>{it.title || it.name}</strong>
                  {it.version && it.version !== 'latest' && <span className="mono" style={{ fontSize: '11px', color: 'var(--text-muted)' }}>v{it.version}</span>}
                </div>
                {it.title && <div className="mono" style={{ fontSize: '11px', color: 'var(--text-secondary)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{it.name}</div>}
                {it.description && (
                  <div style={{ fontSize: '12px', color: 'var(--text-secondary)', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>{it.description}</div>
                )}
                <div style={{ display: 'flex', gap: '4px', marginTop: '4px', flexWrap: 'wrap' }}>
                  {it.category && <span className="badge badge-blue" style={{ fontSize: '10.5px' }}>{it.category}</span>}
                  {it.kinds.map((k) => (
                    <span key={k} className="badge badge-gray" style={{ fontSize: '10.5px' }}>{KIND_LABEL[k] || k}</span>
                  ))}
                </div>
              </div>
            </div>
          ))}
          {!loading && visible.length === 0 && !error && (
            <div style={{ fontSize: '12px', color: 'var(--text-secondary)', padding: '8px' }}>{t('explore.no_results')}</div>
          )}
        </div>

        {loading ? (
          <div style={{ display: 'flex', alignItems: 'center', gap: '8px', fontSize: '12px', color: 'var(--text-secondary)' }}>
            <RefreshCw size={13} className="spin" /> {t('common.loading')}
          </div>
        ) : (
          cursor && (
            <button type="button" className="btn btn-sm" onClick={() => load(true)}>{t('explore.load_more')}</button>
          )
        )}
      </div>

      <div ref={detailRef} style={{ minWidth: 0 }}>
        {!selected ? (
          <div className="card" style={{ fontSize: '13px', color: 'var(--text-secondary)' }}>{t('explore.pick_one')}</div>
        ) : detailLoading || !detail ? (
          <div className="card" style={{ display: 'flex', alignItems: 'center', gap: '8px', fontSize: '13px', color: 'var(--text-secondary)' }}>
            <RefreshCw size={14} className="spin" /> {t('common.loading')}
          </div>
        ) : (
          <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
            <div>
              <div style={{ display: 'flex', gap: '8px', alignItems: 'baseline', flexWrap: 'wrap' }}>
                <strong style={{ fontSize: '16px' }}>{detail.title || detail.name}</strong>
                {detail.version && detail.version !== 'latest' && <span className="badge badge-blue">v{detail.version}</span>}
                {detail.status && detail.status !== 'active' && <span className="badge badge-amber">{detail.status}</span>}
              </div>
              <div className="mono" style={{ fontSize: '11.5px', color: 'var(--text-secondary)', wordBreak: 'break-all' }}>{detail.name}</div>
              {detail.description && <p style={{ fontSize: '13px', margin: '8px 0 0' }}>{detail.description}</p>}
              <div style={{ display: 'flex', gap: '12px', marginTop: '6px', flexWrap: 'wrap', fontSize: '12px' }}>
                {detail.websiteUrl && <a href={detail.websiteUrl} target="_blank" rel="noopener noreferrer"><ExternalLink size={12} /> {t('explore.website')}</a>}
                {detail.repositoryUrl && <a href={detail.repositoryUrl} target="_blank" rel="noopener noreferrer"><ExternalLink size={12} /> {t('explore.repository')}</a>}
              </div>
            </div>

            {detail.options.length === 0 ? (
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('explore.no_options')}</div>
            ) : (
              <>
                <div>
                  <span style={{ fontSize: '12px', fontWeight: 600, color: 'var(--text-secondary)' }}>{t('explore.how_to_run')}</span>
                  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: '8px', marginTop: '6px' }}>
                    {detail.options.map((o) => (
                      <button key={o.id} type="button" className={`choice-card ${optionId === o.id ? 'active' : ''}`} disabled={!o.supported} style={{ opacity: o.supported ? 1 : 0.55 }} onClick={() => pickOption(o)} title={o.reason}>
                        <strong style={{ fontSize: '12.5px' }}>{o.label}</strong>
                        <span style={{ fontSize: '11px', color: 'var(--text-secondary)' }}>
                          {!o.supported
                            ? o.reason
                            : o.kind === 'ai'
                              ? t('explore.ai_hint')
                              : missingRuntime(o.runtime)
                                ? t('explore.runtime_missing', { cmd: o.runtime || '' })
                                : o.kind === 'remote' || (o.kind === 'config' && o.config.url)
                                  ? t('explore.remote_hint')
                                  : t('explore.local_hint')}
                        </span>
                      </button>
                    ))}
                  </div>
                </div>

                {option && option.supported && isAi && (
                  <>
                    <div style={{ fontSize: '12.5px', color: 'var(--text-secondary)' }}>{t('explore.ai_desc')}</div>
                    <pre className="code-block mono" style={{ margin: 0, padding: '10px', borderRadius: '8px', background: 'var(--bg-subtle)', fontSize: '12px', whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>{option.commandLine}</pre>
                    <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                      <button type="button" className="btn btn-primary" onClick={() => onOpenAiImport(option.config.sourceUrl || option.commandLine || '')}>
                        {t('explore.ai_open')}
                      </button>
                    </div>
                  </>
                )}

                {option && option.supported && !isAi && (
                  <>
                    <div style={{ display: 'flex', gap: '8px', padding: '10px 12px', borderRadius: '10px', background: 'var(--amber-soft)', fontSize: '12px', alignItems: 'flex-start' }}>
                      <AlertTriangle size={15} color="var(--amber)" style={{ flexShrink: 0, marginTop: '1px' }} />
                      <span>{isRemote ? t('explore.warn_remote') : t('explore.warn_local')}</span>
                    </div>
                    <div>
                      <span style={{ fontSize: '12px', fontWeight: 600, color: 'var(--text-secondary)' }}>{isRemote ? t('explore.endpoint') : t('explore.command')}</span>
                      <pre className="code-block mono" style={{ margin: '4px 0 0', padding: '10px', borderRadius: '8px', background: 'var(--bg-subtle)', fontSize: '12px', whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>{option.commandLine}</pre>
                    </div>
                    <label>
                      <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('explore.server_name')}</span>
                      <input className="input-field mono" value={name} onChange={(e) => setName(e.target.value)} />
                      {nameTaken && <span style={{ fontSize: '11.5px', color: 'var(--red)' }}>{t('explore.name_taken', { name: name.trim() })}</span>}
                    </label>
                    {option.inputs.length > 0 && (
                      <div style={{ display: 'flex', flexDirection: 'column', gap: '4px', fontSize: '12px' }}>
                        <span style={{ fontWeight: 600, color: 'var(--text-secondary)' }}>{t('explore.inputs')}</span>
                        {option.inputs.map((i) => (
                          <div key={(i.header ? 'h:' : 'e:') + i.name}>
                            <span className="mono">{i.name}</span>
                            {i.required && <span className="badge badge-red" style={{ marginLeft: '6px', fontSize: '10px' }}>{t('explore.required')}</span>}
                            {i.secret && <span className="badge badge-amber" style={{ marginLeft: '6px', fontSize: '10px' }}>{t('explore.secret')}</span>}
                            {i.description && <span style={{ color: 'var(--text-secondary)' }}> · {i.description}</span>}
                          </div>
                        ))}
                        <span style={{ color: 'var(--text-secondary)' }}>{t('explore.inputs_hint')}</span>
                      </div>
                    )}
                    {isRemote && (
                      <KeyValueEditor label="Headers" keyPlaceholder="Authorization" valuePlaceholder="Bearer ..." rows={headerRows} onChange={setHeaderRows} />
                    )}
                    <KeyValueEditor label="Env" rows={envRows} onChange={setEnvRows} />
                    <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px', alignItems: 'center', flexWrap: 'wrap' }}>
                      {installed && <span className="badge badge-green">{t('explore.installed')}</span>}
                      <button type="button" className="btn btn-primary" disabled={saving || nameTaken} onClick={install}>
                        <Plus size={14} /> {saving ? t('settings.saving') : t('explore.add')}
                      </button>
                    </div>
                  </>
                )}
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
