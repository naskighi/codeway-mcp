import React, { useEffect, useMemo, useState } from 'react';
import { Activity, Info, Layers, Plus, Sparkles, Terminal, Users, Wrench } from 'lucide-react';
import type {
  ActivityMetrics,
  ActivityRange,
  AppSettings,
  LogEntry,
  Profile,
  RuntimeDiagnostic,
  ServerConfig,
  SessionInfo,
} from '../types';
import { api } from '../api';
import { useI18n } from '../i18n';
import { groupRuntimes } from '../utils/runtimes';

const RUNTIME_PREVIEW = 4;

interface DashboardViewProps {
  servers: ServerConfig[];
  profiles: Profile[];
  sessions: SessionInfo[];
  logs: LogEntry[];
  runtimes: RuntimeDiagnostic[];
  settings: AppSettings | null;
  onNavigate: (route: 'servers' | 'profiles' | 'playground' | 'logs' | 'settings') => void;
  onOpenAddServer: () => void;
}

const DONUT_COLORS = ['#2E64F6', '#10B981', '#F59E0B', '#8B5CF6'];

function formatTokensCompact(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(n);
}

export const DashboardView: React.FC<DashboardViewProps> = ({
  servers,
  profiles,
  sessions,
  logs,
  runtimes,
  settings,
  onNavigate,
  onOpenAddServer,
}) => {
  const { t } = useI18n();
  const [bottomMode, setBottomMode] = useState<'bars' | 'table'>('bars');
  const [range, setRange] = useState<ActivityRange>('day');
  const [showAllRuntimes, setShowAllRuntimes] = useState(false);
  const runtimeRows = useMemo(() => groupRuntimes(runtimes), [runtimes]);
  const visibleRuntimes = showAllRuntimes ? runtimeRows : runtimeRows.slice(0, RUNTIME_PREVIEW);
  const [metrics, setMetrics] = useState<ActivityMetrics | null>(null);
  const [hoverTip, setHoverTip] = useState<{ xPct: number; yPct: number; text: string } | null>(
    null,
  );

  useEffect(() => {
    let cancelled = false;
    api
      .getActivityMetrics(range)
      .then((res) => {
        if (!cancelled) setMetrics(res);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [range, logs.length]);

  const stats = useMemo(() => {
    let totalInst = 0;
    let onlineInst = 0;
    let totalTools = 0;
    for (const s of servers) {
      const statuses = s.instanceStatuses || [];
      if (statuses.length > 0) {
        totalInst += statuses.length;
        onlineInst += statuses.filter((st) => st.state === 'online').length;
        const maxToolsOnSrv = Math.max(0, ...statuses.map((st) => st.toolCount || 0));
        totalTools += maxToolsOnSrv;
      } else {
        const count = s.instances && s.instances.length > 0 ? s.instances.length : 1;
        totalInst += count;
      }
    }
    const execCount = logs.filter((l) => l.type === 'code_exec' || l.type === 'tool_call').length;
    return { totalInst, onlineInst, totalTools, execCount };
  }, [servers, logs]);

  const lineSeries = useMemo(() => {
    const raw =
      metrics?.buckets && metrics.buckets.length > 0
        ? metrics.buckets
        : [{ label: 'agora', oneShot: 0, toolCalls: 0 }];
    const maxVal = Math.max(4, ...raw.map((d) => Math.max(d.oneShot, d.toolCalls))) * 1.18;
    const pts = raw.map((d, idx) => ({
      ...d,
      x: 36 + idx * (520 / Math.max(1, raw.length - 1)),
      yOneShot: 155 - (d.oneShot / maxVal) * 122,
      yTool: 155 - (d.toolCalls / maxVal) * 122,
    }));
    const polyOneShot = pts.map((p) => `${p.x},${p.yOneShot}`).join(' ');
    const areaOneShot = `${pts[0].x},160 ${polyOneShot} ${pts[pts.length - 1].x},160`;
    const polyTool = pts.map((p) => `${p.x},${p.yTool}`).join(' ');
    const areaTool = `${pts[0].x},160 ${polyTool} ${pts[pts.length - 1].x},160`;
    return { pts, polyOneShot, areaOneShot, polyTool, areaTool, maxVal: Math.round(maxVal) };
  }, [metrics]);

  const latencyBars = useMemo(() => {
    const byTarget = new Map<string, { sum: number; count: number }>();
    for (const l of logs) {
      if (!l.server || !l.durationMs) continue;
      const prev = byTarget.get(l.server) || { sum: 0, count: 0 };
      prev.sum += l.durationMs;
      prev.count += 1;
      byTarget.set(l.server, prev);
    }
    const arr = Array.from(byTarget.entries())
      .slice(0, 6)
      .map(([label, v]) => ({
        label: label.length > 12 ? label.slice(0, 11) + '…' : label,
        avgMs: Math.round(v.sum / v.count),
      }));
    if (arr.length === 0) {
      return servers.slice(0, 5).map((s) => ({
        label: s.name.length > 12 ? s.name.slice(0, 11) + '…' : s.name,
        avgMs: 0,
      }));
    }
    return arr;
  }, [logs, servers]);

  const profileUsage = useMemo(() => {
    const counts = profiles.map((p, idx) => {
      const c = logs.filter((l) => l.profile === p.name).length;
      return { name: p.name, count: c, color: DONUT_COLORS[idx % DONUT_COLORS.length] };
    });
    const total = counts.reduce((acc, x) => acc + x.count, 0);
    return { counts, total };
  }, [profiles, logs]);

  const maxBar = Math.max(50, ...latencyBars.map((b) => b.avgMs));

  return (
    <div className="dash-grid">
      {/* MAIN LEFT COLUMN (68%) */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
        <div className="kpi-grid">
          <div className="kpi-card primary" style={{ cursor: 'pointer' }} onClick={() => onNavigate('servers')}>
            <div className="kpi-icon">
              <Layers size={18} />
            </div>
            <div>
              <div className="kpi-label">{t('dash.active_instances')}</div>
              <div className="kpi-value">
                {stats.onlineInst} / {stats.totalInst}
              </div>
            </div>
          </div>

          <div className="kpi-card" style={{ cursor: 'pointer' }} onClick={() => onNavigate('playground')}>
            <div className="kpi-icon">
              <Wrench size={18} />
            </div>
            <div>
              <div className="kpi-label">{t('dash.indexed_tools')}</div>
              <div className="kpi-value">{stats.totalTools}</div>
            </div>
          </div>

          <div className="kpi-card" style={{ cursor: 'pointer' }} onClick={() => onNavigate('logs')}>
            <div className="kpi-icon">
              <Users size={18} />
            </div>
            <div>
              <div className="kpi-label">{t('dash.connected_sessions')}</div>
              <div className="kpi-value">{sessions.length}</div>
            </div>
          </div>

          <div className="kpi-card" style={{ cursor: 'pointer' }} onClick={() => onNavigate('logs')}>
            <div className="kpi-icon">
              <Activity size={18} />
            </div>
            <div>
              <div className="kpi-label">{t('dash.recent_executions')}</div>
              <div className="kpi-value">{stats.execCount}</div>
            </div>
          </div>
        </div>

        {/* Calls & Executions Chart */}
        <div className="card">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px', gap: '10px', flexWrap: 'wrap' }}>
            <strong style={{ fontSize: '15px' }}>{t('dash.chart_title')}</strong>
            <div className="tabs-bar" style={{ marginBottom: 0, padding: '2px', borderRadius: '8px' }}>
              {(
                [
                  { id: 'hour', label: t('dash.range.hour') },
                  { id: 'day', label: t('dash.range.day') },
                  { id: 'week', label: t('dash.range.week') },
                  { id: 'month', label: t('dash.range.month') },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  className={`tab-btn ${range === opt.id ? 'active' : ''}`}
                  style={{ padding: '4px 10px', fontSize: '11.5px' }}
                  onClick={() => setRange(opt.id)}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: '14px', marginBottom: '12px', flexWrap: 'wrap', fontSize: '12px' }}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', color: 'var(--text-secondary)' }}>
              <span style={{ width: '9px', height: '9px', borderRadius: '50%', background: '#2E64F6', display: 'inline-block' }} />
              Code Mode (<code className="mono">code_exec</code>): <strong style={{ color: 'var(--text-primary)' }}>{metrics?.totalOneShot ?? 0}</strong>
            </span>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', color: 'var(--text-secondary)' }}>
              <span style={{ width: '9px', height: '9px', borderRadius: '50%', background: '#10B981', display: 'inline-block' }} />
              Tool Calls (<code className="mono">tool_call</code>): <strong style={{ color: 'var(--text-primary)' }}>{metrics?.totalToolCalls ?? 0}</strong>
            </span>
            {(metrics?.tokenSavings?.totalTokensSaved ?? 0) > 0 && (
              <span
                className="badge"
                style={{
                  background: 'rgba(16, 185, 129, 0.14)',
                  color: '#10B981',
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '5px',
                }}
                title={t('dash.tokens_saved_tooltip')}
              >
                <Sparkles size={12} />
                <strong>~{formatTokensCompact(metrics!.tokenSavings!.totalTokensSaved)}</strong>
                <span>{t('dash.tokens_saved')}</span>
                {metrics!.tokenSavings!.payloadReductionPct > 0 && (
                  <span style={{ opacity: 0.85 }}>
                    • {t('dash.payload_reduced').replace('{pct}', String(metrics!.tokenSavings!.payloadReductionPct))}
                  </span>
                )}
                {metrics!.tokenSavings!.turnsSaved > 0 && (
                  <span style={{ opacity: 0.85 }}>
                    • {t('dash.turns_saved').replace('{n}', String(metrics!.tokenSavings!.turnsSaved))}
                  </span>
                )}
                <Info size={11} style={{ opacity: 0.75 }} />
              </span>
            )}
            {(metrics?.totalOneShot ?? 0) > 0 && (
              <span className="badge badge-blue" style={{ marginLeft: 'auto' }}>
                {metrics?.ratio.toFixed(1)}x tool_call / Code Mode
              </span>
            )}
          </div>

          <div style={{ position: 'relative', width: '100%' }}>
            {hoverTip && (
              <div
                style={{
                  position: 'absolute',
                  left: `${hoverTip.xPct}%`,
                  top: `${hoverTip.yPct}%`,
                  transform: 'translate(-50%, -125%)',
                  background: 'var(--bg-tooltip)',
                  color: '#FFF',
                  padding: '5px 10px',
                  borderRadius: '8px',
                  fontSize: '11.5px',
                  fontWeight: 600,
                  pointerEvents: 'none',
                  whiteSpace: 'nowrap',
                  zIndex: 10,
                }}
              >
                {hoverTip.text}
              </div>
            )}
            <svg viewBox="0 0 600 185" style={{ width: '100%', height: 'auto', display: 'block' }}>
              <defs>
                <linearGradient id="areaOneShot" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="#2E64F6" stopOpacity="0.20" />
                  <stop offset="100%" stopColor="#2E64F6" stopOpacity="0" />
                </linearGradient>
                <linearGradient id="areaToolCalls" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="#10B981" stopOpacity="0.18" />
                  <stop offset="100%" stopColor="#10B981" stopOpacity="0" />
                </linearGradient>
              </defs>
              <line x1="36" y1="40" x2="560" y2="40" stroke="var(--border)" strokeDasharray="3 3" />
              <line x1="36" y1="100" x2="560" y2="100" stroke="var(--border)" strokeDasharray="3 3" />
              <line x1="36" y1="160" x2="560" y2="160" stroke="var(--border)" />
              <polygon points={lineSeries.areaTool} fill="url(#areaToolCalls)" />
              <polygon points={lineSeries.areaOneShot} fill="url(#areaOneShot)" />
              <polyline
                points={lineSeries.polyTool}
                fill="none"
                stroke="#10B981"
                strokeWidth="2.4"
                strokeLinejoin="round"
              />
              <polyline
                points={lineSeries.polyOneShot}
                fill="none"
                stroke="#2E64F6"
                strokeWidth="2.5"
                strokeLinejoin="round"
              />
              {lineSeries.pts.map((p, idx) => (
                <g key={`${p.label}-${idx}`}>
                  <text x={p.x} y="178" textAnchor="middle" fill="var(--text-secondary)" fontSize="10.5">
                    {p.label}
                  </text>
                  <circle
                    cx={p.x}
                    cy={p.yTool}
                    r="4.5"
                    fill="#FFFFFF"
                    stroke="#10B981"
                    strokeWidth="2.2"
                    style={{ cursor: 'pointer' }}
                    onMouseEnter={() =>
                      setHoverTip({
                        xPct: (p.x / 600) * 100,
                        yPct: (Math.min(p.yTool, p.yOneShot) / 185) * 100,
                        text: `${p.label} · ${p.oneShot} Code Mode · ${p.toolCalls} Tool Calls`,
                      })
                    }
                    onMouseLeave={() => setHoverTip(null)}
                  />
                  <circle
                    cx={p.x}
                    cy={p.yOneShot}
                    r="4.5"
                    fill="#FFFFFF"
                    stroke="#2E64F6"
                    strokeWidth="2.2"
                    style={{ cursor: 'pointer' }}
                    onMouseEnter={() =>
                      setHoverTip({
                        xPct: (p.x / 600) * 100,
                        yPct: (Math.min(p.yTool, p.yOneShot) / 185) * 100,
                        text: `${p.label} · ${p.oneShot} Code Mode · ${p.toolCalls} Tool Calls`,
                      })
                    }
                    onMouseLeave={() => setHoverTip(null)}
                  />
                </g>
              ))}
            </svg>
          </div>
        </div>

        {/* Latency / Recent Traces */}
        <div className="card">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px' }}>
            <strong style={{ fontSize: '15px' }}>{t('dash.latency_title')}</strong>
            <div style={{ display: 'flex', gap: '6px' }}>
              <button
                type="button"
                className={`btn btn-sm ${bottomMode === 'bars' ? 'btn-primary' : ''}`}
                onClick={() => setBottomMode('bars')}
              >
                {t('dash.chart_tab')}
              </button>
              <button
                type="button"
                className={`btn btn-sm ${bottomMode === 'table' ? 'btn-primary' : ''}`}
                onClick={() => setBottomMode('table')}
              >
                {t('dash.traces_tab')}
              </button>
            </div>
          </div>

          {bottomMode === 'bars' ? (
            latencyBars.length === 0 ? (
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)', padding: '12px 0' }}>
                {t('dash.no_calls')}
              </div>
            ) : (
              <svg viewBox="0 0 600 155" style={{ width: '100%', height: 'auto', display: 'block' }}>
                {latencyBars.map((b, i) => {
                  const step = 520 / Math.max(1, latencyBars.length);
                  const x = 48 + i * step;
                  const h = Math.max(6, (b.avgMs / maxBar) * 105);
                  const y = 128 - h;
                  return (
                    <g key={b.label + i}>
                      <rect x={x} y={y} width="34" height={h} rx="7" fill="#2E64F6" opacity={b.avgMs > 0 ? 0.9 : 0.25} />
                      <text x={x + 17} y={y - 5} textAnchor="middle" fill="var(--text-secondary)" fontSize="10.5">
                        {b.avgMs}ms
                      </text>
                      <text x={x + 17} y="146" textAnchor="middle" fill="var(--text-secondary)" fontSize="11">
                        {b.label}
                      </text>
                    </g>
                  );
                })}
              </svg>
            )
          ) : (
            <table className="data-table">
              <thead>
                <tr>
                  <th>Hora</th>
                  <th>Tipo</th>
                  <th>Perfil</th>
                  <th>Alvo</th>
                  <th>Latência</th>
                  <th>Status</th>
                </tr>
              </thead>
              <tbody>
                {logs.slice(0, 5).map((l) => (
                  <tr key={l.id} className="clickable" onClick={() => onNavigate('logs')}>
                    <td className="mono">{l.timestamp ? new Date(l.timestamp).toLocaleTimeString() : '—'}</td>
                    <td>
                      <span className="badge badge-blue mono">{l.type}</span>
                    </td>
                    <td>
                      <strong>{l.profile || '—'}</strong>
                    </td>
                    <td className="mono">
                      {l.server || 'gateway'}
                      {l.instance ? `/${l.instance}` : ''}
                    </td>
                    <td className="mono">{l.durationMs ?? 0}ms</td>
                    <td>
                      <span className={`badge ${l.result === 'error' ? 'badge-red' : 'badge-green'}`}>
                        {l.result || l.event || 'ok'}
                      </span>
                    </td>
                  </tr>
                ))}
                {logs.length === 0 && (
                  <tr>
                    <td colSpan={6} style={{ color: 'var(--text-secondary)' }}>
                      {t('dash.no_logs')}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          )}
        </div>
      </div>

      {/* RIGHT COLUMN (32%) */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: '20px' }}>
        {/* Donut: Profile Usage */}
        <div className="card">
          <strong style={{ fontSize: '15px', display: 'block', marginBottom: '14px' }}>
            {t('dash.profile_usage')}
          </strong>
          <div style={{ display: 'flex', alignItems: 'center', gap: '18px' }}>
            <svg width="116" height="116" viewBox="0 0 120 120" style={{ flexShrink: 0 }}>
              <circle cx="60" cy="60" r="46" fill="none" stroke="var(--bg-subtle)" strokeWidth="12" />
              {(() => {
                const circumference = 2 * Math.PI * 46;
                let offset = 0;
                return profileUsage.counts.map((item) => {
                  const pct = profileUsage.total > 0 ? item.count / profileUsage.total : 0;
                  const seg = pct * circumference;
                  const el =
                    seg > 0 ? (
                      <circle
                        key={item.name}
                        cx="60"
                        cy="60"
                        r="46"
                        fill="none"
                        stroke={item.color}
                        strokeWidth="12"
                        strokeDasharray={`${seg} ${circumference}`}
                        strokeDashoffset={-offset}
                        strokeLinecap="round"
                        transform="rotate(-90 60 60)"
                      />
                    ) : null;
                  offset += seg;
                  return el;
                });
              })()}
              <text
                x="60"
                y="65"
                textAnchor="middle"
                fill="var(--text-primary)"
                fontSize="18"
                fontWeight="700"
              >
                {profiles.length}p
              </text>
            </svg>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px', fontSize: '12px', flex: 1 }}>
              {profileUsage.counts.length === 0 ? (
                <span style={{ color: 'var(--text-secondary)' }}>{t('dash.no_profiles')}</span>
              ) : (
                profileUsage.counts.map((item) => (
                  <div key={item.name} style={{ display: 'flex', justifyContent: 'space-between' }}>
                    <span style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                      <span
                        style={{
                          width: '8px',
                          height: '8px',
                          borderRadius: '50%',
                          background: item.color,
                        }}
                      />
                      <span className="mono">{item.name}</span>
                    </span>
                    <strong>{item.count}</strong>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>

        {/* Runtimes & Sandbox */}
        <div className="card">
          <strong style={{ fontSize: '15px', display: 'block', marginBottom: '14px' }}>
            {t('dash.health_runtimes')}
          </strong>
          <div style={{ display: 'flex', flexDirection: 'column', gap: '13px', fontSize: '12px' }}>
            {visibleRuntimes.map((rt) => (
              <div key={rt.key} title={rt.tooltip}>
                <div style={{ display: 'flex', justifyContent: 'space-between', gap: '8px' }}>
                  <span className="mono" style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 }}>{rt.label}</span>
                  <strong style={{ color: rt.status === 'missing' ? 'var(--amber)' : 'var(--green)', whiteSpace: 'nowrap', flexShrink: 0 }}>
                    {rt.status === 'ok' && t('dash.runtime_available')}
                    {rt.status === 'via_path' && t('dash.runtime_via_path')}
                    {rt.status === 'missing' && t('dash.runtime_missing')}
                  </strong>
                </div>
                <div className="prog-track">
                  <div
                    className="prog-fill"
                    style={{
                      width: rt.status === 'missing' ? '35%' : '100%',
                      background: rt.status === 'missing' ? 'var(--amber)' : 'var(--green)',
                    }}
                  />
                </div>
              </div>
            ))}
            {runtimeRows.length > RUNTIME_PREVIEW && (
              <button type="button" className="btn btn-sm" style={{ alignSelf: 'flex-start' }} onClick={() => setShowAllRuntimes(!showAllRuntimes)}>
                {showAllRuntimes ? t('dash.runtime_show_less') : t('dash.runtime_show_all', { n: runtimeRows.length })}
              </button>
            )}
            <div>
              <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                <span>Limite Sandbox</span>
                <strong className="mono">{settings?.sandbox.maxMemoryMb ?? 64} MB · {settings?.sandbox.maxToolCalls ?? 50} calls</strong>
              </div>
              <div className="prog-track">
                <div className="prog-fill" style={{ width: '100%' }} />
              </div>
            </div>
          </div>
        </div>

        {/* Dark CTA Card */}
        <div className="card" style={{ background: '#1E2235', borderColor: 'transparent', color: '#FFFFFF' }}>
          <div style={{ fontSize: '15px', fontWeight: 700, marginBottom: '6px' }}>
            Code Mode Playground
          </div>
          <p style={{ fontSize: '12px', color: '#9CA3AF', margin: '0 0 14px' }}>
            {t('dash.oneshot_card_desc')}
          </p>
          <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
            <button
              type="button"
              className="btn btn-primary"
              style={{ width: '100%' }}
              onClick={() => onNavigate('playground')}
            >
              <Terminal size={14} />
              <span>{t('dash.open_playground')} →</span>
            </button>
            <button
              type="button"
              className="btn"
              style={{
                width: '100%',
                background: 'rgba(255,255,255,0.08)',
                borderColor: 'rgba(255,255,255,0.14)',
                color: '#FFF',
              }}
              onClick={onOpenAddServer}
            >
              <Plus size={14} />
              <span>{t('nav.add_server')}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
