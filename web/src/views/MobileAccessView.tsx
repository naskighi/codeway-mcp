import React, { useCallback, useEffect, useState } from 'react';
import { Copy, Check, RefreshCw, ShieldCheck, Smartphone, Wifi, WifiOff } from 'lucide-react';
import { api } from '../api';
import { QrCodeSvg } from '../components/QrCodeSvg';
import { useI18n } from '../i18n';
import type { MobileAccessStatus } from '../types';

interface Props {
  onToast: (msg: string) => void;
}

export const MobileAccessView: React.FC<Props> = ({ onToast }) => {
  const { t } = useI18n();
  const [status, setStatus] = useState<MobileAccessStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [selectedIp, setSelectedIp] = useState('');
  const [copied, setCopied] = useState(false);

  const loadStatus = useCallback(async () => {
    try {
      setError('');
      const st = await api.getMobileAccess();
      setStatus(st);
      if (st.ip) {
        setSelectedIp(st.ip);
      } else if (st.availableIps?.length > 0) {
        setSelectedIp(st.availableIps[0]);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : t('mobile.load_error'));
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    loadStatus();
  }, [loadStatus]);

  const handleEnable = async (ipOverride?: string) => {
    setBusy(true);
    setError('');
    try {
      const st = await api.enableMobileAccess(ipOverride || selectedIp || undefined);
      setStatus(st);
      if (st.ip) setSelectedIp(st.ip);
      onToast(t('mobile.enabled_toast'));
    } catch (err) {
      setError(err instanceof Error ? err.message : t('mobile.enable_error'));
    } finally {
      setBusy(false);
    }
  };

  const handleDisable = async () => {
    setBusy(true);
    setError('');
    try {
      const st = await api.disableMobileAccess();
      setStatus(st);
      onToast(t('mobile.disabled_toast'));
    } catch (err) {
      setError(err instanceof Error ? err.message : t('mobile.disable_error'));
    } finally {
      setBusy(false);
    }
  };

  const handleRefreshToken = async () => {
    setBusy(true);
    setError('');
    try {
      const st = await api.refreshMobileAccessToken();
      setStatus(st);
      onToast(t('mobile.token_refreshed_toast'));
    } catch (err) {
      setError(err instanceof Error ? err.message : t('mobile.refresh_error'));
    } finally {
      setBusy(false);
    }
  };

  const handleCopy = async () => {
    if (!status?.url) return;
    try {
      await navigator.clipboard.writeText(status.url);
      setCopied(true);
      onToast(t('mobile.copied_toast'));
      setTimeout(() => setCopied(false), 2000);
    } catch {
      onToast(t('mobile.copy_failed'));
    }
  };

  if (loading) {
    return (
      <div className="card" style={{ padding: '24px' }}>
        <span style={{ color: 'var(--text-secondary)', fontSize: '13px' }}>{t('mobile.loading')}</span>
      </div>
    );
  }

  const isEnabled = Boolean(status?.enabled);
  const hasPairToken = Boolean(status?.pairToken);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '16px', maxWidth: '880px' }}>
      <div className="card" style={{ padding: '20px' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: '16px', flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', gap: '12px', alignItems: 'flex-start' }}>
            <div
              style={{
                width: '40px',
                height: '40px',
                borderRadius: '11px',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                background: isEnabled ? 'var(--green-soft)' : 'var(--bg-subtle)',
                color: isEnabled ? 'var(--green)' : 'var(--text-secondary)',
                flexShrink: 0,
              }}
            >
              {isEnabled ? <Wifi size={20} /> : <WifiOff size={20} />}
            </div>
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
                <h2 style={{ margin: 0, fontSize: '16px' }}>{t('mobile.heading')}</h2>
                <span className={`badge ${isEnabled ? 'badge-green' : 'badge-amber'}`}>
                  {isEnabled ? t('mobile.status_active') : t('mobile.status_inactive')}
                </span>
              </div>
              <p style={{ margin: '6px 0 0', fontSize: '13px', color: 'var(--text-secondary)', lineHeight: 1.5 }}>
                {t('mobile.subtitle')}
              </p>
            </div>
          </div>

          <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
            {!status?.allowRemote && (
              isEnabled ? (
                <button type="button" className="btn btn-secondary" disabled={busy} onClick={handleDisable}>
                  {t('mobile.btn_disable')}
                </button>
              ) : (
                <button type="button" className="btn btn-primary" disabled={busy} onClick={() => handleEnable()}>
                  <Smartphone size={15} />
                  <span>{t('mobile.btn_enable')}</span>
                </button>
              )
            )}
          </div>
        </div>

        {error && (
          <div
            style={{
              marginTop: '14px',
              padding: '10px 12px',
              borderRadius: '10px',
              background: 'var(--red-soft)',
              color: 'var(--red)',
              fontSize: '12px',
            }}
          >
            {error}
          </div>
        )}

        {status && status.availableIps && status.availableIps.length > 0 && !status.allowRemote && (
          <div style={{ marginTop: '16px', display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
            <label htmlFor="lan-ip-select" style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
              {t('mobile.ip_label')}
            </label>
            <select
              id="lan-ip-select"
              className="input-field"
              style={{ width: 'auto', minWidth: '180px' }}
              value={selectedIp}
              disabled={busy}
              onChange={(e) => {
                const next = e.target.value;
                setSelectedIp(next);
                if (isEnabled) {
                  handleEnable(next);
                }
              }}
            >
              {status.availableIps.map((ip) => (
                <option key={ip} value={ip}>
                  {ip}
                </option>
              ))}
            </select>
            {isEnabled && (
              <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                {t('mobile.sessions_active', { count: status.activeSessions })}
              </span>
            )}
          </div>
        )}
      </div>

      {isEnabled && status?.url && (
        <div className="card" style={{ padding: '22px' }}>
          <div style={{ display: 'flex', gap: '24px', alignItems: 'center', flexWrap: 'wrap' }}>
            <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: '8px' }}>
              <QrCodeSvg value={status.url} size={210} />
              <span style={{ fontSize: '11px', color: 'var(--text-secondary)' }}>
                {hasPairToken ? t('mobile.qr_single_use') : t('mobile.qr_no_token')}
              </span>
            </div>

            <div style={{ flex: 1, minWidth: '240px', display: 'flex', flexDirection: 'column', gap: '12px' }}>
              <div>
                <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '6px' }}>
                  {t('mobile.url_label')}
                </div>
                <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
                  <input
                    type="text"
                    readOnly
                    className="input-field mono"
                    value={status.url}
                    onClick={(e) => (e.target as HTMLInputElement).select()}
                    style={{ fontSize: '12px' }}
                  />
                  <button type="button" className="btn btn-secondary" onClick={handleCopy} title={t('mobile.copy_url')}>
                    {copied ? <Check size={15} /> : <Copy size={15} />}
                  </button>
                </div>
              </div>

              <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
                <button type="button" className="btn btn-secondary" disabled={busy} onClick={handleRefreshToken}>
                  <RefreshCw size={14} />
                  <span>{t('mobile.btn_new_qr')}</span>
                </button>
              </div>

              <div
                style={{
                  padding: '10px 12px',
                  borderRadius: '10px',
                  background: 'var(--bg-subtle)',
                  fontSize: '12px',
                  color: 'var(--text-secondary)',
                  display: 'flex',
                  gap: '8px',
                  alignItems: 'flex-start',
                  lineHeight: 1.45,
                }}
              >
                <ShieldCheck size={16} style={{ flexShrink: 0, marginTop: '1px', color: 'var(--green)' }} />
                <span>{t('mobile.security_note')}</span>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
