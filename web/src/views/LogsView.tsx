import React, { useMemo, useState } from 'react';
import { Pause, Play, Terminal } from 'lucide-react';
import type { LogEntry, Profile, ServerConfig, SessionInfo } from '../types';
import { CodeBlock } from '../components/CodeHighlight';
import { useI18n } from '../i18n';

interface LogsViewProps {
  logs: LogEntry[];
  sessions: SessionInfo[];
  profiles: Profile[];
  servers: ServerConfig[];
  paused: boolean;
  onTogglePause: () => void;
  onReplay?: (profile: string | undefined, code: string) => void;
}

function prettyPayload(raw?: string): { code: string; lang: 'json' | 'typescript' } {
  if (!raw) return { code: '', lang: 'json' };
  try {
    return { code: JSON.stringify(JSON.parse(raw), null, 2), lang: 'json' };
  } catch {
    return { code: raw, lang: 'typescript' };
  }
}

function uptime(since: string): string {
  const ms = Date.now() - new Date(since).getTime();
  if (Number.isNaN(ms) || ms < 0) return '—';
  const m = Math.floor(ms / 60000);
  return m >= 60 ? `${Math.floor(m / 60)}h ${m % 60}m` : `${m}m`;
}

export const LogsView: React.FC<LogsViewProps> = ({ logs, sessions, profiles, servers, paused, onTogglePause, onReplay }) => {
  const { t } = useI18n();
  const [fProfile, setFProfile] = useState('');
  const [fServer, setFServer] = useState('');
  const [fType, setFType] = useState('');
  const [fResult, setFResult] = useState('');
  const [expanded, setExpanded] = useState<string | null>(null);

  const filtered = useMemo(
    () =>
      logs.filter(
        (l) =>
          (!fProfile || l.profile === fProfile) &&
          (!fServer || l.server === fServer) &&
          (!fType || l.type === fType) &&
          (!fResult || l.result === fResult),
      ),
    [logs, fProfile, fServer, fType, fResult],
  );

  return (
    <>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 1fr))', gap: '12px', marginBottom: '16px' }}>
        {sessions.length === 0 ? (
          <div className="card" style={{ padding: '12px 16px', color: 'var(--text-secondary)', fontSize: '12px' }}>{t('logs.no_clients')}</div>
        ) : (
          sessions.map((s) => (
            <div key={s.clientId} className="card" style={{ padding: '12px 16px', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <div>
                <div style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                  <span className="dot-online" />
                  <strong className="mono">{s.profileName}</strong>
                </div>
                <div className="mono" style={{ fontSize: '11.5px', color: 'var(--text-secondary)', marginTop: '2px' }}>{s.clientId.slice(0, 18)}</div>
              </div>
              <span className="badge badge-blue">uptime {uptime(s.connectedAt)}</span>
            </div>
          ))
        )}
      </div>

      <div className="card">
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px', alignItems: 'center', marginBottom: '14px' }}>
          <select className="input-field" style={{ width: '140px', height: '32px' }} value={fProfile} onChange={(e) => setFProfile(e.target.value)}>
            <option value="">{t('logs.filter_all')}</option>
            <option value="manual-ui">manual-ui</option>
            {profiles.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}
          </select>
          <select className="input-field" style={{ width: '150px', height: '32px' }} value={fServer} onChange={(e) => setFServer(e.target.value)}>
            <option value="">{t('logs.filter_all')}</option>
            {servers.map((s) => <option key={s.name} value={s.name}>{s.name}</option>)}
          </select>
          <select className="input-field" style={{ width: '140px', height: '32px' }} value={fType} onChange={(e) => setFType(e.target.value)}>
            <option value="">{t('logs.filter_type')}: {t('logs.filter_all')}</option>
            {['code_exec', 'workflow_call', 'search_tools', 'tool_call', 'self_admin', 'connection', 'process'].map((tp) => <option key={tp} value={tp}>{tp}</option>)}
          </select>
          <select className="input-field" style={{ width: '130px', height: '32px' }} value={fResult} onChange={(e) => setFResult(e.target.value)}>
            <option value="">{t('logs.col_result')}: {t('logs.filter_all')}</option>
            <option value="success">success</option>
            <option value="error">error</option>
          </select>
          <button type="button" className={`btn btn-sm ${paused ? 'btn-primary' : ''}`} style={{ marginLeft: 'auto' }} onClick={onTogglePause}>
            {paused ? <Play size={13} /> : <Pause size={13} />}
            <span>{paused ? t('logs.resume_stream') : t('logs.pause_stream')}</span>
          </button>
        </div>

        <table className="data-table selectable">
          <thead>
            <tr><th>{t('logs.col_time')}</th><th>{t('logs.col_type')}</th><th>{t('logs.col_profile')}</th><th>{t('logs.col_target')}</th><th>Details</th><th>{t('logs.col_duration')}</th><th>{t('logs.col_result')}</th></tr>
          </thead>
          <tbody>
            {filtered.length === 0 && (
              <tr><td colSpan={7} style={{ color: 'var(--text-secondary)' }}>{t('logs.no_events')}</td></tr>
            )}
            {filtered.map((l) => {
              const open = expanded === l.id;
              const req = prettyPayload(l.requestPayload);
              const resp = prettyPayload(l.responsePayload);
              return (
                <React.Fragment key={l.id}>
                  <tr className="clickable" onClick={() => setExpanded(open ? null : l.id)}>
                    <td className="mono">{l.timestamp ? new Date(l.timestamp).toLocaleTimeString() : '—'}</td>
                    <td><span className="badge badge-blue mono">{l.type}</span></td>
                    <td className="mono">{l.profile || '—'}</td>
                    <td className="mono">{l.server || '—'}{l.instance ? `/${l.instance}` : ''}{l.tool ? `.${l.tool}` : ''}</td>
                    <td>{l.details || l.event || '—'}</td>
                    <td className="mono">{l.durationMs ?? 0}ms</td>
                    <td><span className={`badge ${l.result === 'error' ? 'badge-red' : 'badge-green'}`}>{l.result || 'ok'}</span></td>
                  </tr>
                  {open && (
                    <tr>
                      <td colSpan={7} style={{ background: 'var(--bg-subtle)', padding: '14px' }}>
                        {l.type === 'code_exec' && l.requestPayload && onReplay && (
                          <div style={{ display: 'flex', justifyContent: 'flex-end', marginBottom: '10px' }}>
                            <button
                              type="button"
                              className="btn btn-sm btn-primary"
                              onClick={(e) => {
                                e.stopPropagation();
                                onReplay(l.profile, l.requestPayload || '');
                              }}
                            >
                              <Terminal size={12} />
                              <span>{t('logs.replay_playground')}</span>
                            </button>
                          </div>
                        )}
                        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '12px' }}>
                          <div>
                            <div style={{ fontSize: '11.5px', fontWeight: 700, color: 'var(--text-secondary)', marginBottom: '6px' }}>{t('logs.payload_req')}</div>
                            {req.code ? <CodeBlock language={req.lang} maxHeight="260px" code={req.code} /> : <span style={{ fontSize: '12px', color: 'var(--text-muted)' }}>—</span>}
                          </div>
                          <div>
                            <div style={{ fontSize: '11.5px', fontWeight: 700, color: 'var(--text-secondary)', marginBottom: '6px' }}>{t('logs.payload_res')}</div>
                            {resp.code ? <CodeBlock language={resp.lang} maxHeight="260px" code={resp.code} /> : <span style={{ fontSize: '12px', color: 'var(--text-muted)' }}>—</span>}
                          </div>
                        </div>
                      </td>
                    </tr>
                  )}
                </React.Fragment>
              );
            })}
          </tbody>
        </table>
      </div>
    </>
  );
};
