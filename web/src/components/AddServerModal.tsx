import React, { useState } from 'react';
import { FileJson, PencilLine, Sparkles, Upload, X } from 'lucide-react';
import type { LifecycleMode, ServerConfig, TransportType } from '../types';
import { api } from '../api';
import { CodeEditor } from './CodeHighlight';
import { KeyValueEditor, type KVRow, mapToRows, rowsToMap } from './KeyValueEditor';

interface AddServerModalProps {
  open: boolean;
  initialMode?: 'ai' | 'json' | 'manual';
  hasAiConfigured: boolean;
  onClose: () => void;
  onCreated: (createdServerName?: string) => void;
  onOpenAiSettings: () => void;
  onToast: (msg: string) => void;
}

export const AddServerModal: React.FC<AddServerModalProps> = ({
  open,
  initialMode = 'ai',
  hasAiConfigured,
  onClose,
  onCreated,
  onOpenAiSettings,
  onToast,
}) => {
  const [mode, setMode] = useState<'ai' | 'json' | 'manual'>(initialMode);
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState<string | null>(null);

  // Mode 1: AI URL
  const [aiUrl, setAiUrl] = useState('');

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
        setErrMsg('O JSON editado possui erro de sintaxe. Corrija antes de voltar ao formulário.');
      }
    }
  };

  const handleAnalyzeAi = async () => {
    if (!aiUrl.trim()) {
      setErrMsg('Informe a URL do repositório GitHub ou página de instruções.');
      return;
    }
    setErrMsg(null);
    setBusy(true);
    try {
      const resp = await api.extractServerFromUrl(aiUrl.trim(), false);
      applyServerToForm(resp.server);
      setMode('manual');
      setManualTab('form');
      onToast(`Configuração de "${resp.server.name}" extraída pela IA! Revise os campos e salve.`);
    } catch (err: any) {
      setErrMsg(err?.message || 'Falha ao extrair configuração via IA.');
    } finally {
      setBusy(false);
    }
  };

  const handleImportJson = async () => {
    if (!rawJson.trim()) {
      setErrMsg('Cole um JSON ou selecione um arquivo .json.');
      return;
    }
    setErrMsg(null);
    setBusy(true);
    try {
      const resp = await api.importServersJson(rawJson, singleName.trim() || undefined);
      const okItems = resp.results.filter((r) => r.ok);
      const failItems = resp.results.filter((r) => !r.ok);
      if (okItems.length === 0 && failItems.length > 0) {
        setErrMsg(`Nenhum servidor importado: ${failItems.map((f) => `${f.name} (${f.error})`).join(', ')}`);
        return;
      }
      onToast(`${okItems.length} servidor(es) importado(s) com sucesso!`);
      onCreated(okItems[0]?.name);
      onClose();
    } catch (err: any) {
      setErrMsg(err?.message || 'JSON inválido ou formato não reconhecido.');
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
      setErrMsg('Informe o nome (slug) do servidor.');
      return;
    }
    if ((payload.type || 'stdio') === 'stdio' && !payload.command) {
      setErrMsg('Informe o comando para transporte stdio.');
      return;
    }
    if (payload.type && payload.type !== 'stdio' && !payload.url) {
      setErrMsg('Informe a URL do servidor remoto.');
      return;
    }

    setBusy(true);
    try {
      const created = await api.createServer(payload);
      onToast(`Servidor "${created.name}" cadastrado!`);
      onCreated(created.name);
      onClose();
    } catch (err: any) {
      setErrMsg(err?.message || 'Erro ao salvar servidor.');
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
          <strong style={{ fontSize: '15px' }}>Adicionar Servidor MCP</strong>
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
              <span>Página / GitHub (IA)</span>
            </div>
            <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
              Interpreta instruções de uma URL via IA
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
              <span>Colagem de JSON</span>
            </div>
            <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
              Cole snippets mcpServers ou arquivo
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
              <span>Cadastro Manual</span>
            </div>
            <span style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
              Env & Headers estruturados ↔ JSON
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
                    Configure uma API compatível com OpenAI (ou endpoint local) para interpretar páginas automaticamente.
                  </span>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => {
                      onClose();
                      onOpenAiSettings();
                    }}
                  >
                    Configurar API de IA →
                  </button>
                </div>
              )}

              <label style={{ display: 'flex', flexDirection: 'column', gap: '5px' }}>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)', fontWeight: 500 }}>
                  URL do Repositório GitHub ou Página com Instruções do MCP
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
                    <span>{busy ? 'Analisando…' : 'Interpretar com IA'}</span>
                  </button>
                </div>
              </label>

              <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                A IA lê o README/página, monta o JSON e abre os campos estruturados (incluindo variáveis de ambiente e headers) para você revisar antes de salvar. Também disponível via CLI: <code className="mono">codeway-mcp server add-url &lt;url&gt;</code>.
              </div>
            </>
          )}

          {mode === 'json' && (
            <>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
                <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                  Suporta <code className="mono">mcpServers</code>, <code className="mono">serverUrl</code>, servidor avulso ou blocos Markdown:
                </span>
                <label className="btn btn-sm" style={{ cursor: 'pointer' }}>
                  <Upload size={13} />
                  <span>Selecionar arquivo…</span>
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
                  Nome opcional (apenas se o JSON colado for um único servidor sem chave de nome)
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
                  Cancelar
                </button>
                <button type="button" className="btn btn-primary" disabled={busy} onClick={handleImportJson}>
                  {busy ? 'Importando…' : 'Importar Servidores'}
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
                  Formulário Estruturado
                </button>
                <button
                  type="button"
                  className={`tab-btn ${manualTab === 'json' ? 'active' : ''}`}
                  onClick={() => switchManualSubTab('json')}
                >
                  JSON Sincronizado
                </button>
              </div>

              {manualTab === 'form' ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '11px' }}>
                  <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: '10px' }}>
                    <label>
                      <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                        Nome (slug) *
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
                        Transporte
                      </span>
                      <select
                        className="input-field"
                        value={transport}
                        onChange={(e) => setTransport(e.target.value as TransportType)}
                      >
                        <option value="stdio">stdio (Processo Local)</option>
                        <option value="streamable-http">Streamable HTTP</option>
                        <option value="sse">SSE (Remoto)</option>
                      </select>
                    </label>
                    <label>
                      <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                        Ciclo de Vida
                      </span>
                      <select
                        className="input-field"
                        value={lifecycle}
                        onChange={(e) => setLifecycle(e.target.value as LifecycleMode)}
                      >
                        <option value="lazy">Lazy Start (Sob Demanda)</option>
                        <option value="always-on">Sempre Ativo (Always-On)</option>
                      </select>
                    </label>
                  </div>

                  {transport === 'stdio' ? (
                    <div style={{ display: 'grid', gridTemplateColumns: '180px minmax(0, 1fr)', gap: '10px' }}>
                      <label>
                        <span style={{ fontSize: '12px', color: 'var(--text-secondary)', display: 'block', marginBottom: '4px' }}>
                          Executável *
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
                          Argumentos (separados por espaço)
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
                        URL do Endpoint MCP *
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
                      Descrição de Contexto
                    </span>
                    <input
                      className="input-field"
                      placeholder="Resumo exibido nas buscas do One-Shot Pipeline"
                      value={description}
                      onChange={(e) => setDescription(e.target.value)}
                    />
                  </label>

                  {transport === 'stdio' ? (
                    <KeyValueEditor
                      label="Variáveis de Ambiente (Env)"
                      keyPlaceholder="EX: DATABASE_URL"
                      valuePlaceholder="Valor (cole múltiplas linhas KEY=VALUE se desejar)"
                      rows={envRows}
                      onChange={setEnvRows}
                      emptyHint="Nenhuma variável de ambiente configurada. Clique em Adicionar."
                    />
                  ) : (
                    <KeyValueEditor
                      label="Headers HTTP"
                      keyPlaceholder="EX: Authorization"
                      valuePlaceholder="Bearer ..."
                      rows={headerRows}
                      onChange={setHeaderRows}
                      emptyHint="Nenhum header HTTP configurado. Clique em Adicionar."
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
                  Cancelar
                </button>
                <button type="button" className="btn btn-primary" disabled={busy} onClick={handleSaveManual}>
                  {busy ? 'Salvando…' : 'Salvar Servidor'}
                </button>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
};
