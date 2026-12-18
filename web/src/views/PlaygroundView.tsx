import React, { useEffect, useState } from 'react';
import { Code2, Copy, LayoutGrid, Play, Plus, Search } from 'lucide-react';
import type { ExecResult, Profile, SearchServerGroup, SearchToolItem } from '../types';
import { api } from '../api';
import { CodeBlock, CodeEditor } from '../components/CodeHighlight';

interface PlaygroundViewProps {
  profiles: Profile[];
  onToast: (msg: string) => void;
}

const DEFAULT_CODE = `// Orquestração One-Shot Pipeline: várias chamadas em uma única execução
// Use servidor.tool(args) ou servidor.with("instancia").tool(args)
const status = { ok: true, at: new Date().toISOString() };
console.log("Executando no perfil selecionado...");
return status;`;

export const PlaygroundView: React.FC<PlaygroundViewProps> = ({ profiles, onToast }) => {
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

  useEffect(() => {
    if (!profile && profiles[0]) setProfile(profiles[0].name);
  }, [profiles, profile]);

  useEffect(() => {
    if (!profile) return;
    const t = setTimeout(() => {
      api
        .searchTools(profile, query.trim() || '*')
        .then((r) => {
          setSignatures(r.signatures || '');
          setGroups(r.items || []);
          setMatchInfo(`${r.matchCount} tool(s) em ${r.servers} servidor(es)`);
        })
        .catch((e) => {
          setSignatures('');
          setGroups([]);
          setMatchInfo(e?.message || 'Erro na busca');
        });
    }, 250);
    return () => clearTimeout(t);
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
    onToast('Chamada inserida no editor!');
  };

  const copyText = (text: string, msg = 'Copiado!') => {
    navigator.clipboard?.writeText(text);
    onToast(msg);
  };

  const run = async () => {
    if (!profile) {
      onToast('Crie/selecione um perfil antes de executar.');
      return;
    }
    setRunning(true);
    setErrMsg(null);
    try {
      const r = await api.executeCode(profile, code);
      setResult(r);
      setTab('json');
      onToast(`Script executado (${r.durationMs}ms · ${r.calls} chamada(s))`);
    } catch (e: any) {
      setResult(null);
      setErrMsg(e?.message || 'Falha na execução');
    } finally {
      setRunning(false);
    }
  };

  return (
    <>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '14px', gap: '10px', flexWrap: 'wrap' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
          <span style={{ fontSize: '12.5px', color: 'var(--text-secondary)' }}>Simular perfil:</span>
          <select className="input-field" style={{ width: '220px', height: '32px' }} value={profile} onChange={(e) => setProfile(e.target.value)}>
            {profiles.map((p) => (
              <option key={p.name} value={p.name}>
                {p.name} ({p.selfManagement || 'disabled'})
              </option>
            ))}
          </select>
        </div>
        <button type="button" className="btn btn-primary" disabled={running} onClick={run}>
          <Play size={14} />
          <span>{running ? 'Executando…' : 'Executar (F5)'}</span>
        </button>
      </div>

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
                  <span>Cards</span>
                </button>
                <button
                  type="button"
                  className={`tab-btn ${searchView === 'code' ? 'active' : ''}`}
                  style={{ padding: '4px 9px', fontSize: '11.5px', display: 'inline-flex', alignItems: 'center', gap: '4px' }}
                  onClick={() => setSearchView('code')}
                  title="Visualizar assinaturas TypeScript"
                >
                  <Code2 size={12} />
                  <span>Código</span>
                </button>
              </div>
            </div>
          </div>
          <div style={{ position: 'relative' }}>
            <Search size={14} style={{ position: 'absolute', left: '11px', top: '11px', color: 'var(--text-muted)' }} />
            <input className="input-field mono" style={{ paddingLeft: '32px' }} placeholder="Buscar tools (ex: query, issue)…" value={query} onChange={(e) => setQuery(e.target.value)} />
          </div>
          {searchView === 'code' ? (
            signatures.trim() ? (
              <CodeBlock language="typescript" maxHeight="520px" code={signatures} onCopy={() => onToast('Assinaturas copiadas!')} />
            ) : (
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Nenhuma assinatura disponível para este perfil/filtro.</div>
            )
          ) : groups.length === 0 ? (
            <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Nenhuma tool disponível para este perfil/filtro.</div>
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
                                <span>Inserir</span>
                              </button>
                              <button
                                type="button"
                                className="btn btn-secondary btn-sm"
                                style={{ padding: '2px 7px', fontSize: '11px', height: '24px' }}
                                onClick={() => copyText(snippet, `Copiado: ${tool.safeName}`)}
                                title="Copiar chamada"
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
              Editor JS/TS — <code className="mono">execute</code> (F5 ou Ctrl+Enter para rodar)
            </div>
            <CodeEditor language="typescript" minHeight="260px" maxHeight="440px" value={code} onChange={setCode} onRun={run} />
          </div>

          <div className="card" style={{ padding: '14px' }}>
            <div className="tabs-bar">
              <button type="button" className={`tab-btn ${tab === 'json' ? 'active' : ''}`} onClick={() => setTab('json')}>Retorno JSON</button>
              <button type="button" className={`tab-btn ${tab === 'console' ? 'active' : ''}`} onClick={() => setTab('console')}>Console ({result?.logs?.length || 0})</button>
              <button type="button" className={`tab-btn ${tab === 'traces' ? 'active' : ''}`} onClick={() => setTab('traces')}>Traces ({result?.traces?.length || 0})</button>
              {result && <span className="badge badge-green mono" style={{ marginLeft: 'auto', alignSelf: 'center' }}>{result.durationMs}ms</span>}
            </div>
            {errMsg ? (
              <div className="selectable" style={{ padding: '10px 12px', borderRadius: '10px', background: 'var(--red-soft)', color: 'var(--red)', fontSize: '12px' }}>
                <strong>Erro:</strong> {errMsg}
              </div>
            ) : !result ? (
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Pressione <strong>Executar (F5)</strong> para rodar o script na sandbox isolada.</div>
            ) : tab === 'json' ? (
              <CodeBlock language="json" maxHeight="300px" code={JSON.stringify(result.value ?? null, null, 2)} />
            ) : tab === 'console' ? (
              <CodeBlock language="typescript" maxHeight="300px" code={(result.logs || []).join('\n') || '// sem logs'} />
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                {(result.traces || []).length === 0 && <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Nenhuma sub-chamada MCP.</span>}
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
    </>
  );
};
