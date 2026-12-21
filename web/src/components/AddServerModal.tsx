import React, { useState } from 'react';
import { FileJson, PencilLine, Sparkles, Upload, X } from 'lucide-react';
import type { LifecycleMode, ServerConfig, TransportType } from '../types';
import { api } from '../api';
import { CodeEditor } from './CodeHighlight';
import { KeyValueEditor, type KVRow, mapToRows, rowsToMap } from './KeyValueEditor';
import { useI18n } from '../i18n';

interface AddServerModalProps {
  open: boolean;
  initialMode?: 'ai' | 'json' | 'manual';
  initialUrl?: string;
  hasAiConfigured: boolean;
  onClose: () => void;
  onCreated: (createdServerName?: string) => void;
  onOpenAiSettings: () => void;
  onToast: (msg: string) => void;
}

export const AddServerModal: React.FC<AddServerModalProps> = ({
  open,
  initialMode = 'ai',
  initialUrl = '',
  hasAiConfigured,
  onClose,
  onCreated,
  onOpenAiSettings,
  onToast,
}) => {
  const { t } = useI18n();
  const [mode, setMode] = useState<'ai' | 'json' | 'manual'>(initialMode);
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState<string | null>(null);

  // Mode 1: AI URL
  const [aiUrl, setAiUrl] = useState(initialUrl);

  // Mode 2: Paste JSON
  const [rawJson, setRawJson] = useState('');
  const [singleName, setSingleName] = useState('');

  // Mode 3: Manual (also populated by AI extraction for review!)
  const [manualTab, setManualTab] = useState<'form' | 'json'>('form');
  const [name, setName] = useState('');
  const [transport, setTransport] = useState<TransportType>('stdio');
  const [command, setCommand] = useState('npx');
  const [argsText, setArgsText] = useState('');
  const [remoteUrl, setRemoteUrl] = useState('');
  const [description, setDescription] = useState('');
  const [sourceUrl, setSourceUrl] = useState('');
  const [lifecycle, setLifecycle] = useState<LifecycleMode>('lazy');
  const [envRows, setEnvRows] = useState<KVRow[]>([]);
  const [publicEnv, setPublicEnv] = useState<string[]>([]);
  const [headerRows, setHeaderRows] = useState<KVRow[]>([]);
  const [syncedJson, setSyncedJson] = useState('');

  if (!open) return null;

  const buildServerFromForm = (): ServerConfig => {
    const parsedArgs = argsText
      .split(/\s+/)
      .map((s) => s.trim())
      .filter(Boolean);

    return {
      name: name.trim(),
      description: description.trim() || undefined,
      sourceUrl: sourceUrl.trim() || undefined,
      type: transport,
      command: transport === 'stdio' ? command.trim() : undefined,
      args: transport === 'stdio' && parsedArgs.length > 0 ? parsedArgs : undefined,
      url: transport !== 'stdio' ? remoteUrl.trim() : undefined,
      env: transport === 'stdio' ? rowsToMap(envRows) : undefined,
      publicEnv: transport === 'stdio' && publicEnv.length > 0 ? publicEnv : undefined,
      headers: transport !== 'stdio' ? rowsToMap(headerRows) : undefined,
      lifecycle,
    };
  };

  const applyServerToForm = (srv: ServerConfig) => {
    setName(srv.name || '');
    setTransport((srv.type as TransportType) || (srv.url ? 'streamable-http' : 'stdio'));
    setCommand(srv.command || '');
    setArgsText((srv.args || []).join(' '));
    setRemoteUrl(srv.url || '');
    setDescription(srv.description || '');
    setSourceUrl(srv.sourceUrl || '');
    setLifecycle(srv.lifecycle || 'lazy');
    setEnvRows(mapToRows(srv.env));
    setPublicEnv(srv.publicEnv || []);
    setHeaderRows(mapToRows(srv.headers));
  };

  const switchManualSubTab = (target: 'form' | 'json') => {
    setErrMsg(null);
    if (target === 'json') {
      setSyncedJson(JSON.stringify(buildServerFromForm(), null, 2));
      setManualTab('json');
    } else {
      try {
        if (syncedJson.trim()) {
          const parsed = JSON.parse(syncedJson) as ServerConfig;
          applyServerToForm(parsed);
        }
        setManualTab('form');
      } catch {
        setErrMsg(t('add.manual_json_err'));
      }
    }
  };

  const handleAnalyzeAi = async () => {
    if (!aiUrl.trim()) {
      setErrMsg(t('add.ai_err_empty'));
      return;
    }
    setErrMsg(null);
    setBusy(true);
    try {
      const resp = await api.extractServerFromUrl(aiUrl.trim(), false);
      applyServerToForm(resp.server);
      setMode('manual');
      setManualTab('form');
      onToast(t('add.ai_extracted_toast', { name: resp.server.name }));
    } catch (err: any) {
      setErrMsg(err?.message || t('add.ai_err_fail'));
    } finally {
      setBusy(false);
    }
  };

  const handleImportJson = async () => {
    if (!rawJson.trim()) {
      setErrMsg(t('add.json_err_empty'));
      return;
    }
    setErrMsg(null);
    setBusy(true);
    try {
      const resp = await api.importServersJson(rawJson, singleName.trim() || undefined);
      const okItems = resp.results.filter((r) => r.ok);
      const failItems = resp.results.filter((r) => !r.ok);
      if (okItems.length === 0 && failItems.length > 0) {
        setErrMsg(`${failItems.map((f) => `${f.name} (${f.error})`).join(', ')}`);
        return;
      }
      onToast(t('add.json_imported_toast', { count: okItems.length }));
      onCreated(okItems[0]?.name);
      onClose();
    } catch (err: any) {
      setErrMsg(err?.message || t('add.json_err_invalid'));
    } finally {
      setBusy(false);
    }
  };

  const handleSaveManual = async () => {
    setErrMsg(null);
    let payload: ServerConfig;
    if (manualTab === 'json') {
      try {
        payload = JSON.parse(syncedJson) as ServerConfig;
      } catch {
        setErrMsg('JSON inválido.');
        return;
      }
    } else {
      payload = buildServerFromForm();
    }

    if (!payload.name) {
      setErrMsg(t('add.err_name'));
      return;
    }
    if ((payload.type || 'stdio') === 'stdio' && !payload.command) {
      setErrMsg(t('add.err_cmd'));
      return;
    }
    if (payload.type && payload.type !== 'stdio' && !payload.url) {
      setErrMsg(t('add.err_url'));
      return;
    }

    setBusy(true);
    try {
      const created = await api.createServer(payload);
      onToast(t('add.saved_toast', { name: created.name }));
      onCreated(created.name);
      onClose();
    } catch (err: any) {
      setErrMsg(err?.message || t('add.err_save'));
    } finally {
      setBusy(false);
    }
  };

  const handleFileUpload = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => setRawJson(String(reader.result || ''));
    reader.readAsText(file);
  };

  return (
    <div className="modal-backdrop" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal-box">
        <div
          style={{
            padding: '15px 20px',
            borderBottom: '1px solid var(--border)',
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
          }}
        >
          <strong style={{ fontSize: '15px' }}>{t('add.title')}</strong>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            <X size={14} />
          </button>
        </div>

        {/* 3 Choice Cards */}
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(3, 1fr)',
            gap: '10px',
            padding: '14px 20px',
            borderBottom: '1px solid var(--border)',
            background: 'var(--bg-subtle)',
          }}
        >
          <button
            type="button"
            className={`choice-card ${mode === 'ai' ? 'active' : ''}`}
            onClick={() => {
              setErrMsg(null);
              setMode('ai');
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', color: 'var(--accent)', fontWeight: 600 }}>
              <Sparkles size={14} />
              <span>{t('add.mode_url')}</span>
            </div>
            <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
              {t('add.mode_url_sub')}
            </span>
          </button>

          <button
            type="button"
            className={`choice-card ${mode === 'json' ? 'active' : ''}`}
            onClick={() => {
              setErrMsg(null);
              setMode('json');
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', color: 'var(--accent)', fontWeight: 600 }}>
              <FileJson size={14} />
              <span>{t('add.mode_json')}</span>
            </div>
            <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
              {t('add.mode_json_sub')}
            </span>
          </button>

          <button
            type="button"
            className={`choice-card ${mode === 'manual' ? 'active' : ''}`}
            onClick={() => {
              setErrMsg(null);
              setMode('manual');
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', color: 'var(--accent)', fontWeight: 600 }}>
              <PencilLine size={14} />
              <span>{t('add.mode_manual')}</span>
            </div>
            <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
              {t('add.mode_manual_sub')}
            </span>
          </button>
        </div>

        <div style={{ padding: '16px 20px', overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: '12px' }}>
          {errMsg && (
            <div
              className="selectable"
              style={{
                padding: '10px 12px',
                borderRadius: '9px',
                background: 'var(--red-soft)',
                color: 'var(--red)',
                fontSize: '12px',
              }}
            >
              {errMsg}
            </div>
          )}

          {mode === 'ai' && (
            <>
              {!hasAiConfigured && (
                <div
                  style={{
                    padding: '10px 12px',
                    borderRadius: '10px',
                    background: 'var(--amber-soft)',
                    color: 'var(--amber)',
                    fontSize: '12px',
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    gap: '10px',
                    flexWrap: 'wrap',
                  }}
                >
                  <span>
                    {t('add.ai_warning')}
                  </span>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => {
                      onClose();
                      onOpenAiSettings();
                    }}
                  >
                    {t('add.ai_configure_btn')}
                  </button>
                </div>
              )}

              <label style={{ display: 'flex', flexDirection: 'column', gap: '5px' }}>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)', fontWeight: 500 }}>
                  {t('add.ai_url_label')}
                </span>
                <div style={{ display: 'flex', gap: '8px' }}>
                  <input
                    className="input-field mono"
                    placeholder="https://github.com/modelcontextprotocol/servers/tree/main/src/postgres"
                    value={aiUrl}
                    onChange={(e) => setAiUrl(e.target.value)}
                  />
                  <button
                    type="button"
                    className="btn btn-primary"
                    disabled={busy}
                    onClick={handleAnalyzeAi}
                  >
                    <Sparkles size={14} />
                    <span>{busy ? t('add.ai_analyzing') : t('add.ai_analyze_btn')}</span>
                  </button>
                </div>
              </label>

              <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                {t('add.ai_hint')}
              </div>
            </>
          )}

          {mode === 'json' && (
            <>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                  {t('add.json_hint')}
                </span>
                <label className="btn btn-sm" style={{ cursor: 'pointer' }}>
                  <Upload size={13} />
                  <span>{t('add.json_pick_file')}</span>
                  <input type="file" accept=".json,.md,.txt" style={{ display: 'none' }} onChange={handleFileUpload} />
                </label>
              </div>

              <CodeEditor
                language="json"
                minHeight="170px"
                maxHeight="280px"
                placeholder='{ "mcpServers": { "memory": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-memory"] } } }'
                value={rawJson}
                onChange={setRawJson}
              />

              <label style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
                <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
                  {t('add.json_single_name')}
                </span>
                <input
                  className="input-field mono"
                  style={{ height: '32px' }}
                  placeholder="ex: meu-servidor"
                  value={singleName}
                  onChange={(e) => setSingleName(e.target.value)}
                />
              </label>

              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px', paddingTop: '4px' }}>
                <button type="button" className="btn" onClick={onClose}>
                  {t('common.cancel')}
                </button>
                <button type="button" className="btn btn-primary" disabled={busy} onClick={handleImportJson}>
                  {busy ? t('add.json_importing') : t('add.json_import_btn')}
                </button>
              </div>
            </>
          )}

          {mode === 'manual' && (
            <>
              <div className="tabs-bar" style={{ marginBottom: '6px' }}>
                <button
                  type="button"
                  className={`tab-btn ${manualTab === 'form' ? 'active' : ''}`}
                  onClick={() => switchManualSubTab('form')}
                >
                  {t('add.manual_tab_form')}
                </button>
                <button
                  type="button"
                  className={`tab-btn ${manualTab === 'json' ? 'active' : ''}`}
                  onClick={() => switchManualSubTab('json')}
                >
                  {t('add.manual_tab_json')}
                </button>
              </div>

              {manualTab === 'form' ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '11px' }}>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: '10px' }}>
                    <label>
                      <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                        {t('add.name_label')}
                      </span>
                      <input
                        className="input-field mono"
                        placeholder="ex: sqlserver-erp"
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                      />
                    </label>
                    <label>
                      <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                        {t('add.transport_label')}
                      </span>
                      <select
                        className="input-field"
                        value={transport}
                        onChange={(e) => setTransport(e.target.value as TransportType)}
                      >
                        <option value="stdio">{t('add.transport_stdio')}</option>
                        <option value="streamable-http">{t('add.transport_http')}</option>
                        <option value="sse">{t('add.transport_sse')}</option>
                      </select>
                    </label>
                    <label>
                      <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                        {t('add.lifecycle_label')}
                      </span>
                      <select
                        className="input-field"
                        value={lifecycle}
                        onChange={(e) => setLifecycle(e.target.value as LifecycleMode)}
                      >
                        <option value="lazy">{t('add.lifecycle_lazy')}</option>
                        <option value="always-on">{t('add.lifecycle_always')}</option>
                      </select>
                    </label>
                  </div>

                  {transport === 'stdio' ? (
                    <div style={{ display: 'grid', gridTemplateColumns: '180px minmax(0, 1fr)', gap: '10px' }}>
                      <label>
                        <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                          {t('add.command_label')}
                        </span>
                        <input
                          className="input-field mono"
                          placeholder="npx / uvx / node"
                          value={command}
                          onChange={(e) => setCommand(e.target.value)}
                        />
                      </label>
                      <label>
                        <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                          {t('add.args_label')}
                        </span>
                        <input
                          className="input-field mono"
                          placeholder="-y @modelcontextprotocol/server-postgres"
                          value={argsText}
                          onChange={(e) => setArgsText(e.target.value)}
                        />
                      </label>
                    </div>
                  ) : (
                    <label>
                      <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                        {t('add.url_label')}
                      </span>
                      <input
                        className="input-field mono"
                        placeholder="https://api.exemplo.com/mcp"
                        value={remoteUrl}
                        onChange={(e) => setRemoteUrl(e.target.value)}
                      />
                    </label>
                  )}

                  <label>
                    <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                      {t('add.desc_label')}
                    </span>
                    <input
                      className="input-field"
                      placeholder={t('add.desc_placeholder')}
                      value={description}
                      onChange={(e) => setDescription(e.target.value)}
                    />
                  </label>

                  {transport === 'stdio' ? (
                    <KeyValueEditor
                      label={t('add.env_label')}
                      keyPlaceholder="DATABASE_URL"
                      valuePlaceholder="Value"
                      rows={envRows}
                      onChange={setEnvRows}
                      publicKeys={publicEnv}
                      onPublicKeysChange={setPublicEnv}
                      emptyHint={t('add.env_empty')}
                    />
                  ) : (
                    <KeyValueEditor
                      label={t('add.headers_label')}
                      keyPlaceholder="Authorization"
                      valuePlaceholder="Bearer ..."
                      rows={headerRows}
                      onChange={setHeaderRows}
                      emptyHint={t('add.headers_empty')}
                    />
                  )}
                </div>
              ) : (
                <CodeEditor
                  language="json"
                  minHeight="220px"
                  maxHeight="320px"
                  value={syncedJson}
                  onChange={setSyncedJson}
                />
              )}

              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px', paddingTop: '6px' }}>
                <button type="button" className="btn" onClick={onClose}>
                  {t('common.cancel')}
                </button>
                <button type="button" className="btn btn-primary" disabled={busy} onClick={handleSaveManual}>
                  {busy ? t('add.saving') : t('add.save_btn')}
                </button>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
};
