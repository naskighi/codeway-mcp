import React, { useCallback, useEffect, useState } from 'react';
import { Code2, Copy, LayoutGrid, Play, Plus, Save, Search, Trash2, Workflow as WorkflowIcon, X } from 'lucide-react';
import type { CompletionContext, CompletionResult } from '@codemirror/autocomplete';
import type { ExecResult, Profile, SearchServerGroup, SearchToolItem, Workflow } from '../types';
import { api } from '../api';
import { CodeBlock, CodeEditor } from '../components/CodeHighlight';
import { useI18n } from '../i18n';

interface PlaygroundViewProps {
  profiles: Profile[];
  replay?: { profile?: string; code: string; seq: number } | null;
  initialMode?: 'editor' | 'workflows';
  onToast: (msg: string) => void;
}

const DEFAULT_CODE = `// Orquestração Code Mode: várias chamadas em uma única execução
// Use servidor.tool(args) ou servidor.with("instancia").tool(args)
const status = { ok: true, at: new Date().toISOString() };
console.log("Executando no perfil selecionado...");
return status;`;

export const PlaygroundView: React.FC<PlaygroundViewProps> = ({ profiles, replay, initialMode = 'editor', onToast }) => {
  const { t } = useI18n();
  const [profile, setProfile] = useState(profiles[0]?.name || '');
  const [query, setQuery] = useState('');
  const [signatures, setSignatures] = useState('');
  const [groups, setGroups] = useState<SearchServerGroup[]>([]);
  const [searchView, setSearchView] = useState<'code' | 'cards'>('cards');
  const [matchInfo, setMatchInfo] = useState('');
  const [code, setCode] = useState(DEFAULT_CODE);
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<ExecResult | null>(null);
  const [errMsg, setErrMsg] = useState<string | null>(null);
  const [tab, setTab] = useState<'json' | 'console' | 'traces'>('json');
  const [pgMode, setPgMode] = useState<'editor' | 'workflows'>(initialMode);
  const [workflows, setWorkflows] = useState<Workflow[]>([]);
  const [saveOpen, setSaveOpen] = useState(false);
  const [wfName, setWfName] = useState('');
  const [wfDesc, setWfDesc] = useState('');
  const [wfSchema, setWfSchema] = useState('{\n  "type": "object",\n  "properties": {}\n}');
  const [wfProfiles, setWfProfiles] = useState<string[]>([]);
  const [runArgsMap, setRunArgsMap] = useState<Record<string, string>>({});

  const loadWorkflows = () => {
    api
      .getWorkflows()
      .then((res) => setWorkflows(res || []))
      .catch(() => setWorkflows([]));
  };

  useEffect(() => {
    loadWorkflows();
  }, []);

  useEffect(() => {
    setPgMode(initialMode);
  }, [initialMode]);

  useEffect(() => {
    if (!replay) return;
    if (replay.profile && profiles.some((p) => p.name === replay.profile)) {
      setProfile(replay.profile);
    }
    setCode(replay.code);
    setPgMode('editor');
    setResult(null);
    setErrMsg(null);
    onToast('Script carregado do log para replay!');
  }, [replay?.seq]);

  const completionSource = useCallback(
    (ctx: CompletionContext): CompletionResult | null => {
      // Match `<namespace>.<partial>` (e.g. `github.list` or `workflows.`)
      const member = ctx.matchBefore(/([a-zA-Z0-9_]+)\.([a-zA-Z0-9_$]*)/);
      if (member) {
        const dotIdx = member.text.indexOf('.');
        const ns = member.text.slice(0, dotIdx);
        const from = member.from + dotIdx + 1;

        if (ns === 'mcp') {
          return {
            from,
            options: [
              { label: 'call', type: 'function', detail: '(server, tool, args?, instance?)', apply: 'call(' },
              { label: 'readResource', type: 'function', detail: '(server, uri, instance?)', apply: 'readResource(' },
              { label: 'getPrompt', type: 'function', detail: '(server, name, args?, instance?)', apply: 'getPrompt(' },
              { label: 'retry', type: 'function', detail: '(fn, { attempts, backoffMs })', apply: 'retry(' },
              { label: 'parallel', type: 'function', detail: '(items, concurrency, fn)', apply: 'parallel(' },
            ],
          };
        }

        const grp = groups.find((g) => g.namespace === ns);
        if (grp) {
          const opts = grp.tools.map((tool) => ({
            label: tool.safeName,
            type: 'function',
            detail: tool.argsType || '()',
            info: tool.description || undefined,
            apply: `${tool.safeName}(${tool.optional ? '' : '{}'})`,
          }));
          if (grp.server !== 'codeway_mcp' && grp.server !== 'workflows') {
            opts.push(
              { label: '$readResource', type: 'method', detail: '(uri: string)', info: 'Read an MCP resource', apply: '$readResource(' },
              { label: '$getPrompt', type: 'method', detail: '(name: string, args?)', info: 'Get an MCP prompt', apply: '$getPrompt(' },
            );
          }
          if (grp.instances.length > 1 || (grp.instances.length === 1 && grp.instances[0].name !== 'default')) {
            opts.push({
              label: 'with',
              type: 'method',
              detail: `(${grp.instances.map((i) => `"${i.name}"`).join(' | ')})`,
              info: 'Select a specific server instance',
              apply: `with("${grp.instances[0].name}")`,
            });
          }
          return { from, options: opts };
        }
        return null;
      }

      // Top-level identifier completion
      const word = ctx.matchBefore(/\w+/);
      if (!word && !ctx.explicit) return null;
      const topOpts = [
        ...groups.map((g) => ({
          label: g.namespace,
          type: 'namespace',
          detail: `${g.tools.length} tool(s)`,
          info: g.description || undefined,
        })),
        { label: 'mcp', type: 'namespace', detail: 'Code Mode helpers' },
        { label: 'console', type: 'namespace', detail: 'log / info / warn / error' },
        { label: 'sleep', type: 'function', detail: '(ms: number)' },
      ];
      return { from: word ? word.from : ctx.pos, options: topOpts };
    },
    [groups],
  );

  const handleSaveWorkflow = async () => {
    const cleanName = wfName.trim();
    if (!cleanName) {
      onToast('Informe um nome válido (slug) para o workflow.');
      return;
    }
    let parsedSchema: Record<string, unknown> | undefined;
    if (wfSchema.trim()) {
      try {
        parsedSchema = JSON.parse(wfSchema);
      } catch {
        onToast('InputSchema JSON inválido.');
        return;
      }
    }
    try {
      await api.saveWorkflow({
        name: cleanName,
        description: wfDesc.trim() || undefined,
        code,
        inputSchema: parsedSchema,
        profiles: wfProfiles.length > 0 ? wfProfiles : undefined,
      });
      setSaveOpen(false);
      loadWorkflows();
      onToast(`Workflow "${cleanName}" salvo! Disponível em workflows.${cleanName}`);
    } catch (e: any) {
      onToast(`Erro ao salvar workflow: ${e?.message}`);
    }
  };

  const handleToggleWorkflow = async (wf: Workflow) => {
    try {
      await api.updateWorkflow(wf.name, { ...wf, disabled: !wf.disabled });
      loadWorkflows();
      onToast(`Workflow "${wf.name}" ${wf.disabled ? 'ativado' : 'desativado'}`);
    } catch (e: any) {
      onToast(`Erro: ${e?.message}`);
    }
  };

  const handleDeleteWorkflow = async (name: string) => {
    try {
      await api.deleteWorkflow(name);
      loadWorkflows();
      onToast(`Workflow "${name}" excluído`);
    } catch (e: any) {
      onToast(`Erro: ${e?.message}`);
    }
  };

  const handleRunSavedWorkflow = async (wf: Workflow) => {
    if (!profile) {
      onToast(t('pg.no_profile_toast'));
      return;
    }
    let parsedArgs: Record<string, unknown> = {};
    const raw = (runArgsMap[wf.name] || '').trim();
    if (raw) {
      try {
        parsedArgs = JSON.parse(raw);
      } catch {
        onToast('Args JSON inválido.');
        return;
      }
    }
    setRunning(true);
    setErrMsg(null);
    try {
      const r = await api.runWorkflow(wf.name, profile, parsedArgs);
      setCode(wf.code);
      setResult(r);
      setTab('json');
      setPgMode('editor');
      onToast(t('pg.executed_toast', { ms: r.durationMs, calls: r.calls }));
    } catch (e: any) {
      setCode(wf.code);
      setResult((e?.result as ExecResult) || null);
      setErrMsg(e?.message || t('pg.exec_failed'));
      setPgMode('editor');
    } finally {
      setRunning(false);
    }
  };

  useEffect(() => {
    if (!profile && profiles[0]) setProfile(profiles[0].name);
  }, [profiles, profile]);

  useEffect(() => {
    if (!profile) return;
    const timer = setTimeout(() => {
      api
        .searchTools(profile, query.trim() || '*')
        .then((r) => {
          setSignatures(r.signatures || '');
          setGroups(r.items || []);
          setMatchInfo(t('pg.match_info', { count: r.matchCount, servers: r.servers }));
        })
        .catch((e) => {
          setSignatures('');
          setGroups([]);
          setMatchInfo(e?.message || t('pg.search_error'));
        });
    }, 250);
    return () => clearTimeout(timer);
  }, [profile, query]);

  const buildCallSnippet = (grp: SearchServerGroup, tool: SearchToolItem) => {
    const instPrefix =
      grp.instances.length > 1
        ? `${grp.namespace}.with(${JSON.stringify(grp.instances[0].name)})`
        : grp.namespace;
    const argPlaceholder = tool.optional ? '' : '{}';
    return `const res_${tool.safeName} = await ${instPrefix}.${tool.safeName}(${argPlaceholder});`;
  };

  const insertSnippet = (snippet: string) => {
    setCode((prev) => (prev.trim() ? `${prev.replace(/\s+$/, '')}\n${snippet}` : snippet));
    onToast(t('pg.inserted_toast'));
  };

  const copyText = (text: string, msg?: string) => {
    navigator.clipboard?.writeText(text);
    onToast(msg || t('pg.copied_toast'));
  };

  const run = async () => {
    if (!profile) {
      onToast(t('pg.no_profile_toast'));
      return;
    }
    setRunning(true);
    setErrMsg(null);
    try {
      const r = await api.executeCode(profile, code);
      setResult(r);
      setTab('json');
      onToast(t('pg.executed_toast', { ms: r.durationMs, calls: r.calls }));
    } catch (e: any) {
      setResult((e?.result as ExecResult) || null);
      setErrMsg(e?.message || t('pg.exec_failed'));
    } finally {
      setRunning(false);
    }
  };

  return (
    <>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px', gap: '10px', flexWrap: 'wrap' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', gap: '6px' }}>
            <button type="button" className={`btn btn-sm ${pgMode === 'editor' ? 'btn-primary' : ''}`} onClick={() => setPgMode('editor')}>
              <Code2 size={14} />
              <span>Editor</span>
            </button>
            <button type="button" className={`btn btn-sm ${pgMode === 'workflows' ? 'btn-primary' : ''}`} onClick={() => { setPgMode('workflows'); loadWorkflows(); }}>
              <WorkflowIcon size={14} />
              <span>Workflows ({workflows.length})</span>
            </button>
          </div>
          <span style={{ fontSize: '12.5px', color: 'var(--text-secondary)' }}>{t('pg.simulate_profile')}</span>
          <select className="input-field" style={{ width: '220px', height: '32px' }} value={profile} onChange={(e) => setProfile(e.target.value)}>
            {profiles.map((p) => (
              <option key={p.name} value={p.name}>
                {p.name} ({p.selfManagement || 'disabled'})
              </option>
            ))}
          </select>
        </div>
        <div style={{ display: 'flex', gap: '8px' }}>
          <button type="button" className="btn" onClick={() => setSaveOpen(true)}>
            <Save size={14} />
            <span>Salvar como Workflow</span>
          </button>
          <button type="button" className="btn btn-primary" disabled={running} onClick={run}>
            <Play size={14} />
            <span>{running ? t('pg.running') : t('pg.run')}</span>
          </button>
        </div>
      </div>

      {pgMode === 'workflows' ? (
        <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
          <div style={{ fontSize: '12.5px', color: 'var(--text-secondary)' }}>
            Workflows salvos são expostos automaticamente como ferramentas virtuais no <code className="mono">search_tools</code> sob <code className="mono">workflows.*</code> (executados em VM isolada com limite de recursão).
          </div>
          {workflows.length === 0 ? (
            <div style={{ padding: '24px', textAlign: 'center', color: 'var(--text-secondary)' }}>
              Nenhum workflow salvo ainda. Escreva um script no <strong>Editor</strong> e clique em <strong>Salvar como Workflow</strong>.
            </div>
          ) : (
            workflows.map((wf) => (
              <div
                key={wf.name}
                style={{
                  padding: '12px 14px',
                  borderRadius: '12px',
                  background: 'var(--bg-subtle)',
                  border: '1px solid var(--border)',
                  display: 'flex',
                  flexDirection: 'column',
                  gap: '8px',
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
                    <strong className="mono" style={{ fontSize: '13.5px', color: 'var(--accent)' }}>workflows.{wf.name}</strong>
                    <span className={`badge ${wf.disabled ? 'badge-gray' : 'badge-green'}`}>
                      {wf.disabled ? 'Desativado' : 'Ativo'}
                    </span>
                    <span className="badge badge-blue">
                      {wf.profiles && wf.profiles.length > 0 ? wf.profiles.join(', ') : 'Todos os perfis'}
                    </span>
                  </div>
                  <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => {
                        navigator.clipboard?.writeText(`await workflows.${wf.name}({});`);
                        onToast('Snippet de chamada copiado!');
                      }}
                    >
                      <Copy size={12} />
                      <span>Copiar</span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => {
                        setCode(wf.code);
                        setWfName(wf.name);
                        setWfDesc(wf.description || '');
                        setWfSchema(JSON.stringify(wf.inputSchema || { type: 'object', properties: {} }, null, 2));
                        setWfProfiles(wf.profiles || []);
                        setPgMode('editor');
                        onToast(`Workflow "${wf.name}" carregado no Editor`);
                      }}
                    >
                      <Code2 size={12} />
                      <span>Editar</span>
                    </button>
                    <button type="button" className="btn btn-sm" onClick={() => handleToggleWorkflow(wf)}>
                      {wf.disabled ? 'Ativar' : 'Desativar'}
                    </button>
                    <button type="button" className="btn btn-sm btn-danger" onClick={() => handleDeleteWorkflow(wf.name)}>
                      <Trash2 size={12} />
                    </button>
                  </div>
                </div>
                {wf.description && (
                  <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{wf.description}</div>
                )}
                <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
                  <input
                    className="input-field mono"
                    style={{ flex: 1, height: '32px', fontSize: '12px' }}
                    placeholder='Args JSON opcional, ex: {"team": "core"}'
                    value={runArgsMap[wf.name] || ''}
                    onChange={(e) => setRunArgsMap((prev) => ({ ...prev, [wf.name]: e.target.value }))}
                  />
                  <button type="button" className="btn btn-sm btn-primary" disabled={running || wf.disabled} onClick={() => handleRunSavedWorkflow(wf)}>
                    <Play size={12} />
                    <span>Testar</span>
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      ) : (
      <div className="split-pg">
        <div className="card" style={{ padding: '14px', display: 'flex', flexDirection: 'column', gap: '10px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
            <strong style={{ fontSize: '13px' }}>search_tools</strong>
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <span className="badge badge-gray">{matchInfo}</span>
              <div className="tabs-bar" style={{ marginBottom: 0, padding: '2px', borderRadius: '8px' }}>
                <button
                  type="button"
                  className={`tab-btn ${searchView === 'cards' ? 'active' : ''}`}
                  style={{ padding: '4px 9px', fontSize: '11.5px', display: 'inline-flex', alignItems: 'center', gap: '4px' }}
                  onClick={() => setSearchView('cards')}
                  title="Visualizar em cards interativos"
                >
                  <LayoutGrid size={12} />
                  <span>{t('pg.view_cards')}</span>
                </button>
                <button
                  type="button"
                  className={`tab-btn ${searchView === 'code' ? 'active' : ''}`}
                  style={{ padding: '4px 9px', fontSize: '11.5px', display: 'inline-flex', alignItems: 'center', gap: '4px' }}
                  onClick={() => setSearchView('code')}
                  title="TypeScript"
                >
                  <Code2 size={12} />
                  <span>{t('pg.view_code')}</span>
                </button>
              </div>
            </div>
          </div>
          <div style={{ position: 'relative' }}>
            <Search size={14} style={{ position: 'absolute', left: '11px', top: '11px', color: 'var(--text-muted)' }} />
            <input className="input-field mono" style={{ paddingLeft: '32px' }} placeholder={t('pg.search_placeholder')} value={query} onChange={(e) => setQuery(e.target.value)} />
          </div>
          {searchView === 'code' ? (
            signatures.trim() ? (
              <CodeBlock language="typescript" maxHeight="520px" code={signatures} onCopy={() => onToast(t('pg.copied_sigs'))} />
            ) : (
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('pg.no_signatures')}</div>
            )
          ) : groups.length === 0 ? (
            <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('pg.no_tools')}</div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '12px', maxHeight: '520px', overflowY: 'auto', paddingRight: '4px' }}>
              {groups.map((grp) => (
                <div key={grp.server} style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '6px', flexWrap: 'wrap', paddingBottom: '4px', borderBottom: '1px solid var(--border-subtle)' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                      <strong className="mono" style={{ fontSize: '12.5px', color: 'var(--text-primary)' }}>{grp.namespace}</strong>
                      {grp.server !== grp.namespace && (
                        <span style={{ fontSize: '11px', color: 'var(--text-muted)' }}>({grp.server})</span>
                      )}
                    </div>
                    <div style={{ display: 'flex', gap: '4px', flexWrap: 'wrap' }}>
                      {grp.instances.map((inst) => (
                        <span
                          key={inst.name}
                          className={`badge ${inst.state === 'online' ? 'badge-green' : 'badge-gray'}`}
                          style={{ fontSize: '10.5px', padding: '1px 7px' }}
                          title={inst.description || inst.state}
                        >
                          {inst.name} · {inst.state}
                        </span>
                      ))}
                    </div>
                  </div>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                    {grp.tools.map((tool) => {
                      const snippet = buildCallSnippet(grp, tool);
                      return (
                        <div
                          key={`${grp.server}-${tool.name}`}
                          style={{
                            padding: '10px 12px',
                            borderRadius: '10px',
                            background: 'var(--bg-subtle)',
                            border: '1px solid var(--border-subtle)',
                            display: 'flex',
                            flexDirection: 'column',
                            gap: '5px',
                          }}
                        >
                          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
                            <code className="mono" style={{ fontSize: '12.5px', fontWeight: 600, color: 'var(--accent)' }}>
                              {tool.safeName}
                            </code>
                            <div style={{ display: 'flex', gap: '4px', flexShrink: 0 }}>
                              <button
                                type="button"
                                className="btn btn-secondary btn-sm"
                                style={{ padding: '2px 7px', fontSize: '11px', height: '24px' }}
                                onClick={() => insertSnippet(snippet)}
                                title="Inserir chamada no editor"
                              >
                                <Plus size={11} />
                                <span>{t('common.insert')}</span>
                              </button>
                              <button
                                type="button"
                                className="btn btn-secondary btn-sm"
                                style={{ padding: '2px 7px', fontSize: '11px', height: '24px' }}
                                onClick={() => copyText(snippet, t('pg.copied_toast'))}
                                title={t('common.copy')}
                              >
                                <Copy size={11} />
                              </button>
                            </div>
                          </div>
                          {tool.description && (
                            <div style={{ fontSize: '11.5px', color: 'var(--text-secondary)', lineHeight: 1.4 }}>
                              {tool.description}
                            </div>
                          )}
                          <div
                            className="mono selectable"
                            style={{
                              fontSize: '11px',
                              color: 'var(--text-muted)',
                              background: 'var(--bg-card)',
                              padding: '5px 8px',
                              borderRadius: '6px',
                              overflowX: 'auto',
                              whiteSpace: 'nowrap',
                            }}
                            title={`args${tool.optional ? '?' : ''}: ${tool.argsType}`}
                          >
                            args{tool.optional ? '?' : ''}: {tool.argsType}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
          <div className="card" style={{ padding: '14px' }}>
            <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '8px' }}>
              {t('pg.editor_hint')}
            </div>
            <CodeEditor
              language="typescript"
              minHeight="260px"
              maxHeight="440px"
              value={code}
              onChange={setCode}
              onRun={run}
              completionSource={completionSource}
            />
          </div>

          <div className="card" style={{ padding: '14px' }}>
            <div className="tabs-bar">
              <button type="button" className={`tab-btn ${tab === 'json' ? 'active' : ''}`} onClick={() => setTab('json')}>{t('pg.tab_json')}</button>
              <button type="button" className={`tab-btn ${tab === 'console' ? 'active' : ''}`} onClick={() => setTab('console')}>{t('pg.tab_console', { count: result?.logs?.length || 0 })}</button>
              <button type="button" className={`tab-btn ${tab === 'traces' ? 'active' : ''}`} onClick={() => setTab('traces')}>{t('pg.tab_traces', { count: result?.traces?.length || 0 })}</button>
              {result && <span className="badge badge-green mono" style={{ marginLeft: 'auto', alignSelf: 'center' }}>{result.durationMs}ms</span>}
            </div>
            {errMsg ? (
              <div className="selectable" style={{ padding: '10px 12px', borderRadius: '10px', background: 'var(--red-soft)', color: 'var(--red)', fontSize: '12px' }}>
                <strong>{t('pg.error_label')}</strong> {errMsg}
              </div>
            ) : !result ? (
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('pg.press_run')}</div>
            ) : tab === 'json' ? (
              <CodeBlock language="json" maxHeight="300px" code={JSON.stringify(result.value ?? null, null, 2)} />
            ) : tab === 'console' ? (
              <CodeBlock language="typescript" maxHeight="300px" code={(result.logs || []).join('\n') || '// empty'} />
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                {(result.traces || []).length === 0 && <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{t('pg.no_traces')}</span>}
                {(result.traces || []).map((t, i) => (
                  <div key={i} className="mono" style={{ display: 'flex', justifyContent: 'space-between', padding: '8px 12px', borderRadius: '8px', background: 'var(--bg-subtle)' }}>
                    <span>{t.server}/{t.instance}.{t.tool}{t.error ? ` — ${t.error}` : ''}</span>
                    <strong style={{ color: t.success ? 'var(--accent)' : 'var(--red)' }}>{t.durationMs}ms</strong>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      </div>
      )}

      {saveOpen && (
        <div
          style={{
            position: 'fixed',
            inset: 0,
            background: 'rgba(15, 23, 42, 0.55)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            zIndex: 50,
            padding: '16px',
          }}
        >
          <div className="card" style={{ width: '100%', maxWidth: '520px', display: 'flex', flexDirection: 'column', gap: '12px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <strong style={{ fontSize: '15px' }}>Salvar como Workflow (Virtual Tool)</strong>
              <button type="button" className="btn btn-sm" onClick={() => setSaveOpen(false)}>
                <X size={14} />
              </button>
            </div>
            <input
              className="input-field mono"
              placeholder="Nome (slug), ex: resumo_sprint"
              value={wfName}
              onChange={(e) => setWfName(e.target.value)}
            />
            <input
              className="input-field"
              placeholder="Descrição (exibida para a LLM no search_tools)"
              value={wfDesc}
              onChange={(e) => setWfDesc(e.target.value)}
            />
            <div>
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '4px' }}>
                Perfis permitidos (vazio = todos os perfis)
              </div>
              <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
                {profiles.map((pr) => {
                  const checked = wfProfiles.includes(pr.name);
                  return (
                    <label key={pr.name} style={{ display: 'inline-flex', alignItems: 'center', gap: '5px', fontSize: '12px', cursor: 'pointer' }}>
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() =>
                          setWfProfiles((prev) =>
                            checked ? prev.filter((x) => x !== pr.name) : [...prev, pr.name],
                          )
                        }
                      />
                      <span className="mono">{pr.name}</span>
                    </label>
                  );
                })}
              </div>
            </div>
            <div>
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '4px' }}>
                InputSchema JSON (descreve o objeto <code className="mono">args</code>)
              </div>
              <CodeEditor language="json" minHeight="110px" maxHeight="180px" value={wfSchema} onChange={setWfSchema} />
            </div>
            <div style={{ fontSize: '11.5px', color: 'var(--amber)' }}>
              Não inclua tokens ou senhas no código do workflow — use os cofres/env dos servidores MCP.
            </div>
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px' }}>
              <button type="button" className="btn" onClick={() => setSaveOpen(false)}>Cancelar</button>
              <button type="button" className="btn btn-primary" onClick={handleSaveWorkflow}>
                <Save size={14} />
                <span>Salvar Workflow</span>
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
};
