import React, { useEffect, useMemo, useState } from 'react';
import {
  Code2,
  Copy,
  Play,
  Plus,
  Save,
  Sliders,
  Terminal,
  Trash2,
  Workflow as WorkflowIcon,
} from 'lucide-react';
import type { ExecResult, Profile, Workflow } from '../types';
import { api } from '../api';
import { CodeBlock, CodeEditor } from '../components/CodeHighlight';

interface WorkflowsViewProps {
  profiles: Profile[];
  draftWorkflow?: { code: string; profile?: string; seq: number } | null;
  onOpenInPlayground?: (code: string, profile?: string) => void;
  onToast: (msg: string) => void;
}

type ParamType = 'string' | 'number' | 'integer' | 'boolean' | 'array' | 'object';

interface ParamRow {
  id: string;
  name: string;
  type: ParamType;
  required: boolean;
  defaultValue: string;
  description: string;
}

function schemaToRows(schema?: Record<string, unknown>): ParamRow[] {
  if (!schema || typeof schema !== 'object') return [];
  const props = (schema.properties || {}) as Record<string, Record<string, unknown>>;
  const reqList = Array.isArray(schema.required) ? (schema.required as string[]) : [];
  return Object.entries(props).map(([name, def], idx) => ({
    id: `${name}-${idx}-${Date.now()}`,
    name,
    type: (['string', 'number', 'integer', 'boolean', 'array', 'object'].includes(String(def?.type))
      ? String(def.type)
      : 'string') as ParamType,
    required: reqList.includes(name),
    defaultValue:
      def?.default !== undefined
        ? typeof def.default === 'string'
          ? def.default
          : JSON.stringify(def.default)
        : '',
    description: typeof def?.description === 'string' ? def.description : '',
  }));
}

function rowsToSchema(rows: ParamRow[]): Record<string, unknown> {
  const properties: Record<string, Record<string, unknown>> = {};
  const required: string[] = [];
  for (const r of rows) {
    const key = r.name.trim();
    if (!key) continue;
    const prop: Record<string, unknown> = { type: r.type };
    if (r.description.trim()) prop.description = r.description.trim();
    if (r.defaultValue.trim() !== '') {
      if (r.type === 'number' || r.type === 'integer') {
        const n = Number(r.defaultValue);
        prop.default = Number.isNaN(n) ? r.defaultValue : n;
      } else if (r.type === 'boolean') {
        prop.default = r.defaultValue.trim().toLowerCase() === 'true';
      } else if (r.type === 'array' || r.type === 'object') {
        try {
          prop.default = JSON.parse(r.defaultValue);
        } catch {
          prop.default = r.defaultValue;
        }
      } else {
        prop.default = r.defaultValue;
      }
    }
    properties[key] = prop;
    if (r.required) required.push(key);
  }
  const out: Record<string, unknown> = { type: 'object', properties };
  if (required.length > 0) out.required = required;
  return out;
}

const DEFAULT_WF_CODE = `// Os parâmetros declarados na aba Propriedades chegam desestruturados automaticamente
// (e o objeto global \`args\` também continua disponível)
return { ok: true, at: new Date().toISOString() };`;

export const WorkflowsView: React.FC<WorkflowsViewProps> = ({
  profiles,
  draftWorkflow,
  onOpenInPlayground,
  onToast,
}) => {
  const [workflows, setWorkflows] = useState<Workflow[]>([]);
  const [selected, setSelected] = useState<string>('');
  const [isNew, setIsNew] = useState(true);
  const [activeTab, setActiveTab] = useState<'code' | 'props' | 'test'>('code');
  const [saving, setSaving] = useState(false);

  // Editable state
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [tagsText, setTagsText] = useState('');
  const [wfProfiles, setWfProfiles] = useState<string[]>([]);
  const [disabled, setDisabled] = useState(false);
  const [code, setCode] = useState(DEFAULT_WF_CODE);
  const [params, setParams] = useState<ParamRow[]>([]);
  const [rawSchemaMode, setRawSchemaMode] = useState(false);
  const [rawSchemaText, setRawSchemaText] = useState('{\n  "type": "object",\n  "properties": {}\n}');

  // Test runner state
  const [testProfile, setTestProfile] = useState(profiles[0]?.name || '');
  const [testValues, setTestValues] = useState<Record<string, string>>({});
  const [testRawArgs, setTestRawArgs] = useState('{}');
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<ExecResult | null>(null);
  const [errMsg, setErrMsg] = useState<string | null>(null);
  const [resTab, setResTab] = useState<'json' | 'console' | 'traces'>('json');

  useEffect(() => {
    if (!testProfile && profiles[0]) setTestProfile(profiles[0].name);
  }, [profiles, testProfile]);

  const loadAll = async () => {
    try {
      const list = await api.getWorkflows();
      setWorkflows(list || []);
      return list || [];
    } catch (e: any) {
      onToast(`Erro ao carregar workflows: ${e?.message}`);
      return [];
    }
  };

  useEffect(() => {
    loadAll().then((list) => {
      if (!draftWorkflow && list.length > 0) selectWorkflow(list[0]);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!draftWorkflow) return;
    startNew();
    setCode(draftWorkflow.code);
    if (draftWorkflow.profile && profiles.some((p) => p.name === draftWorkflow.profile)) {
      setWfProfiles([draftWorkflow.profile]);
      setTestProfile(draftWorkflow.profile);
    }
    setActiveTab('props');
    onToast('Script do Playground carregado! Preencha o nome e salve.');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [draftWorkflow?.seq]);

  const selectWorkflow = (wf: Workflow) => {
    setSelected(wf.name);
    setIsNew(false);
    setName(wf.name);
    setDescription(wf.description || '');
    setTagsText((wf.tags || []).join(', '));
    setWfProfiles(wf.profiles || []);
    setDisabled(Boolean(wf.disabled));
    setCode(wf.code || '');
    const rows = schemaToRows(wf.inputSchema);
    setParams(rows);
    setRawSchemaText(JSON.stringify(wf.inputSchema || { type: 'object', properties: {} }, null, 2));
    setRawSchemaMode(false);
    setTestValues({});
    setResult(null);
    setErrMsg(null);
  };

  const startNew = () => {
    setSelected('');
    setIsNew(true);
    setName('');
    setDescription('');
    setTagsText('');
    setWfProfiles([]);
    setDisabled(false);
    setCode(DEFAULT_WF_CODE);
    setParams([]);
    setRawSchemaText('{\n  "type": "object",\n  "properties": {}\n}');
    setRawSchemaMode(false);
    setTestValues({});
    setResult(null);
    setErrMsg(null);
    setActiveTab('props');
  };

  const effectiveSchema = useMemo(() => {
    if (rawSchemaMode) {
      try {
        return JSON.parse(rawSchemaText) as Record<string, unknown>;
      } catch {
        return null;
      }
    }
    return rowsToSchema(params);
  }, [rawSchemaMode, rawSchemaText, params]);

  const destructureHint = useMemo(() => {
    const valid = params.filter((p) => /^[a-zA-Z_$][a-zA-Z0-9_$]*$/.test(p.name.trim()));
    if (valid.length === 0) return '';
    const inner = valid
      .map((p) => (p.defaultValue.trim() !== '' ? `${p.name.trim()} = ${p.type === 'string' ? JSON.stringify(p.defaultValue) : p.defaultValue}` : p.name.trim()))
      .join(', ');
    return `const { ${inner} } = args;`;
  }, [params]);

  const handleSave = async () => {
    const cleanName = name.trim();
    if (!cleanName) {
      onToast('Informe um slug válido para o workflow.');
      setActiveTab('props');
      return;
    }
    if (!code.trim()) {
      onToast('O código do workflow não pode ficar vazio.');
      setActiveTab('code');
      return;
    }
    if (!effectiveSchema) {
      onToast('JSON Schema inválido.');
      setActiveTab('props');
      return;
    }
    const tags = tagsText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const payload: Workflow = {
      name: cleanName,
      description: description.trim() || undefined,
      code,
      inputSchema: effectiveSchema,
      profiles: wfProfiles.length > 0 ? wfProfiles : undefined,
      tags: tags.length > 0 ? tags : undefined,
      disabled,
    };
    setSaving(true);
    try {
      const saved = isNew
        ? await api.saveWorkflow(payload)
        : await api.updateWorkflow(cleanName, payload);
      await loadAll();
      selectWorkflow(saved);
      onToast(`Workflow "${saved.name}" salvo! Disponível em workflows.${saved.name}`);
    } catch (e: any) {
      onToast(`Erro ao salvar: ${e?.message}`);
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (isNew || !selected) return;
    try {
      await api.deleteWorkflow(selected);
      const list = await loadAll();
      if (list.length > 0) selectWorkflow(list[0]);
      else startNew();
      onToast(`Workflow "${selected}" excluído.`);
    } catch (e: any) {
      onToast(`Erro ao excluir: ${e?.message}`);
    }
  };

  const handleRunTest = async () => {
    if (!testProfile) {
      onToast('Selecione um perfil para testar.');
      return;
    }
    let argsObj: Record<string, unknown> = {};
    if (params.length > 0 && !rawSchemaMode) {
      for (const p of params) {
        const key = p.name.trim();
        if (!key) continue;
        const raw = testValues[key];
        if (raw === undefined || raw === '') continue;
        if (p.type === 'number' || p.type === 'integer') {
          argsObj[key] = Number(raw);
        } else if (p.type === 'boolean') {
          argsObj[key] = raw.toLowerCase() === 'true';
        } else if (p.type === 'array' || p.type === 'object') {
          try {
            argsObj[key] = JSON.parse(raw);
          } catch {
            onToast(`JSON inválido no parâmetro "${key}".`);
            return;
          }
        } else {
          argsObj[key] = raw;
        }
      }
    } else if (testRawArgs.trim()) {
      try {
        argsObj = JSON.parse(testRawArgs);
      } catch {
        onToast('Args JSON inválido.');
        return;
      }
    }

    setRunning(true);
    setErrMsg(null);
    try {
      const r = isNew
        ? await api.executeCode(testProfile, code)
        : await api.runWorkflow(selected, testProfile, argsObj);
      setResult(r);
      setResTab('json');
      onToast(`Executado em ${r.durationMs}ms (${r.calls} chamada(s))`);
    } catch (e: any) {
      setResult((e?.result as ExecResult) || null);
      setErrMsg(e?.message || 'Falha na execução');
    } finally {
      setRunning(false);
    }
  };

  const addParam = () => {
    setParams((prev) => [
      ...prev,
      { id: `p-${Date.now()}-${Math.random()}`, name: '', type: 'string', required: false, defaultValue: '', description: '' },
    ]);
  };

  const updateParam = (id: string, patch: Partial<ParamRow>) => {
    setParams((prev) => prev.map((r) => (r.id === id ? { ...r, ...patch } : r)));
  };

  const removeParam = (id: string) => {
    setParams((prev) => prev.filter((r) => r.id !== id));
  };

  const toggleRawSchema = () => {
    if (!rawSchemaMode) {
      setRawSchemaText(JSON.stringify(rowsToSchema(params), null, 2));
      setRawSchemaMode(true);
    } else {
      try {
        const parsed = JSON.parse(rawSchemaText) as Record<string, unknown>;
        setParams(schemaToRows(parsed));
        setRawSchemaMode(false);
      } catch {
        onToast('Corrija o JSON Schema antes de voltar para o formulário.');
      }
    }
  };

  return (
    <div className="split-2">
      {/* LEFT LIST */}
      <div className="card" style={{ padding: '12px', display: 'flex', flexDirection: 'column', gap: '8px' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '4px 4px 8px' }}>
          <strong style={{ fontSize: '13px', display: 'inline-flex', alignItems: 'center', gap: '6px' }}>
            <WorkflowIcon size={15} />
            <span>Workflows ({workflows.length})</span>
          </strong>
          <button type="button" className="btn btn-sm btn-primary" onClick={startNew}>
            <Plus size={13} />
            <span>Novo</span>
          </button>
        </div>

        {workflows.length === 0 ? (
          <div style={{ fontSize: '12px', color: 'var(--text-secondary)', padding: '12px 6px' }}>
            Nenhum workflow salvo ainda. Crie um novo ou salve direto pelo Playground.
          </div>
        ) : (
          workflows.map((wf) => {
            const paramCount = Object.keys(((wf.inputSchema?.properties as Record<string, unknown>) || {})).length;
            return (
              <div
                key={wf.name}
                className={`list-item ${selected === wf.name && !isNew ? 'active' : ''}`}
                onClick={() => selectWorkflow(wf)}
              >
                <div style={{ minWidth: 0 }}>
                  <div className="mono" style={{ fontWeight: 600, fontSize: '12.5px', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                    {wf.name}
                  </div>
                  <div style={{ fontSize: '11px', color: 'var(--text-secondary)' }}>
                    {paramCount} param · {wf.profiles && wf.profiles.length > 0 ? wf.profiles.join(', ') : 'Todos os perfis'}
                  </div>
                </div>
                <span className={`badge ${wf.disabled ? 'badge-gray' : 'badge-green'}`}>
                  {wf.disabled ? 'Off' : 'Ativo'}
                </span>
              </div>
            );
          })
        )}
      </div>

      {/* RIGHT EDITOR */}
      <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '8px' }}>
          <div>
            <strong className="mono" style={{ fontSize: '16px', color: 'var(--accent)' }}>
              {isNew ? 'Novo Workflow' : `workflows.${name}`}
            </strong>
            {description && !isNew && (
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginTop: '2px' }}>{description}</div>
            )}
          </div>
          <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
            {!isNew && (
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => {
                  navigator.clipboard?.writeText(`await workflows.${name}({});`);
                  onToast('Snippet de chamada copiado!');
                }}
              >
                <Copy size={12} />
                <span>Copiar</span>
              </button>
            )}
            {onOpenInPlayground && (
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => onOpenInPlayground(code, wfProfiles[0] || testProfile)}
              >
                <Terminal size={12} />
                <span>Abrir no Playground</span>
              </button>
            )}
            {!isNew && (
              <button type="button" className="btn btn-sm btn-danger" onClick={handleDelete}>
                <Trash2 size={12} />
                <span>Excluir</span>
              </button>
            )}
            <button type="button" className="btn btn-sm btn-primary" disabled={saving} onClick={handleSave}>
              <Save size={12} />
              <span>{saving ? 'Salvando...' : 'Salvar'}</span>
            </button>
          </div>
        </div>

        {/* TABS */}
        <div className="tabs-bar" style={{ marginBottom: 0 }}>
          <button type="button" className={`tab-btn ${activeTab === 'code' ? 'active' : ''}`} onClick={() => setActiveTab('code')}>
            <Code2 size={13} style={{ marginRight: '5px', verticalAlign: '-2px' }} />
            Código
          </button>
          <button type="button" className={`tab-btn ${activeTab === 'props' ? 'active' : ''}`} onClick={() => setActiveTab('props')}>
            <Sliders size={13} style={{ marginRight: '5px', verticalAlign: '-2px' }} />
            Propriedades & Parâmetros ({params.length})
          </button>
          <button type="button" className={`tab-btn ${activeTab === 'test' ? 'active' : ''}`} onClick={() => setActiveTab('test')}>
            <Play size={13} style={{ marginRight: '5px', verticalAlign: '-2px' }} />
            Testar
          </button>
        </div>

        {/* TAB: CODE */}
        {activeTab === 'code' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
            {destructureHint && (
              <div style={{ padding: '7px 10px', borderRadius: '8px', background: 'var(--bg-subtle)', fontSize: '11.5px', color: 'var(--text-secondary)' }}>
                Parâmetros injetados automaticamente: <code className="mono" style={{ color: 'var(--accent)' }}>{destructureHint}</code>
              </div>
            )}
            <CodeEditor
              language="typescript"
              minHeight="320px"
              maxHeight="520px"
              value={code}
              onChange={setCode}
              onRun={() => {
                setActiveTab('test');
                handleRunTest();
              }}
            />
          </div>
        )}

        {/* TAB: PROPERTIES & PARAMETER BUILDER */}
        {activeTab === 'props' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '10px' }}>
              <input
                className="input-field mono"
                placeholder="slug-do-workflow (ex: resumo_sprint)"
                disabled={!isNew}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
              <input
                className="input-field"
                placeholder="Tags separadas por vírgula (ex: jira, sprint)"
                value={tagsText}
                onChange={(e) => setTagsText(e.target.value)}
              />
            </div>

            <input
              className="input-field"
              placeholder="Descrição (exibida para a LLM no search_tools)"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '10px', padding: '10px 12px', borderRadius: '10px', background: 'var(--bg-subtle)' }}>
              <div>
                <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '4px' }}>
                  Perfis com acesso (nenhum selecionado = todos os perfis)
                </div>
                <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap' }}>
                  {profiles.map((p) => {
                    const checked = wfProfiles.includes(p.name);
                    return (
                      <label key={p.name} style={{ display: 'inline-flex', alignItems: 'center', gap: '5px', fontSize: '12px', cursor: 'pointer' }}>
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() =>
                            setWfProfiles((prev) =>
                              checked ? prev.filter((x) => x !== p.name) : [...prev, p.name],
                            )
                          }
                        />
                        <span className="mono">{p.name}</span>
                      </label>
                    );
                  })}
                </div>
              </div>
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px', cursor: 'pointer' }}>
                <input type="checkbox" checked={!disabled} onChange={(e) => setDisabled(!e.target.checked)} />
                <span>Workflow ativo</span>
              </label>
            </div>

            <div style={{ paddingTop: '6px', borderTop: '1px solid var(--border)' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '8px', flexWrap: 'wrap', gap: '8px' }}>
                <strong style={{ fontSize: '13px' }}>Parâmetros de Entrada (`inputSchema`)</strong>
                <div style={{ display: 'flex', gap: '6px' }}>
                  <button type="button" className="btn btn-sm" onClick={toggleRawSchema}>
                    {rawSchemaMode ? 'Usar Formulário' : 'Editar JSON bruto'}
                  </button>
                  {!rawSchemaMode && (
                    <button type="button" className="btn btn-sm btn-primary" onClick={addParam}>
                      <Plus size={12} />
                      <span>Parâmetro</span>
                    </button>
                  )}
                </div>
              </div>

              {rawSchemaMode ? (
                <CodeEditor language="json" minHeight="180px" maxHeight="320px" value={rawSchemaText} onChange={setRawSchemaText} />
              ) : params.length === 0 ? (
                <div style={{ padding: '14px', borderRadius: '10px', background: 'var(--bg-subtle)', fontSize: '12px', color: 'var(--text-secondary)' }}>
                  Nenhum parâmetro declarado. Clique em <strong>+ Parâmetro</strong> para definir entradas tipadas (com valor padrão opcional).
                </div>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  {params.map((r) => (
                    <div
                      key={r.id}
                      style={{
                        display: 'grid',
                        gridTemplateColumns: 'minmax(110px, 1fr) 100px 90px minmax(120px, 1.4fr) auto auto',
                        gap: '6px',
                        alignItems: 'center',
                        padding: '8px',
                        borderRadius: '10px',
                        background: 'var(--bg-subtle)',
                      }}
                    >
                      <input
                        className="input-field mono"
                        style={{ height: '30px', fontSize: '12px' }}
                        placeholder="nome"
                        value={r.name}
                        onChange={(e) => updateParam(r.id, { name: e.target.value })}
                      />
                      <select
                        className="input-field"
                        style={{ height: '30px', fontSize: '12px', padding: '0 6px' }}
                        value={r.type}
                        onChange={(e) => updateParam(r.id, { type: e.target.value as ParamType })}
                      >
                        <option value="string">string</option>
                        <option value="number">number</option>
                        <option value="integer">integer</option>
                        <option value="boolean">boolean</option>
                        <option value="array">array</option>
                        <option value="object">object</option>
                      </select>
                      <input
                        className="input-field mono"
                        style={{ height: '30px', fontSize: '12px' }}
                        placeholder="default"
                        value={r.defaultValue}
                        onChange={(e) => updateParam(r.id, { defaultValue: e.target.value })}
                      />
                      <input
                        className="input-field"
                        style={{ height: '30px', fontSize: '12px' }}
                        placeholder="descrição"
                        value={r.description}
                        onChange={(e) => updateParam(r.id, { description: e.target.value })}
                      />
                      <label style={{ display: 'inline-flex', alignItems: 'center', gap: '4px', fontSize: '11.5px', cursor: 'pointer', whiteSpace: 'nowrap' }} title="Obrigatório">
                        <input
                          type="checkbox"
                          checked={r.required}
                          onChange={(e) => updateParam(r.id, { required: e.target.checked })}
                        />
                        <span>Req</span>
                      </label>
                      <button type="button" className="btn btn-sm btn-danger" style={{ padding: '4px 6px' }} onClick={() => removeParam(r.id)}>
                        <Trash2 size={12} />
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}

        {/* TAB: TEST RUNNER */}
        {activeTab === 'test' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
            <div style={{ display: 'flex', gap: '10px', alignItems: 'center', flexWrap: 'wrap' }}>
              <span style={{ fontSize: '12.5px', color: 'var(--text-secondary)' }}>Perfil:</span>
              <select
                className="input-field"
                style={{ width: '220px', height: '32px' }}
                value={testProfile}
                onChange={(e) => setTestProfile(e.target.value)}
              >
                {profiles.map((p) => (
                  <option key={p.name} value={p.name}>{p.name}</option>
                ))}
              </select>
              <button type="button" className="btn btn-sm btn-primary" disabled={running} onClick={handleRunTest} style={{ marginLeft: 'auto' }}>
                <Play size={13} />
                <span>{running ? 'Executando...' : 'Executar Teste'}</span>
              </button>
            </div>

            {params.length > 0 && !rawSchemaMode ? (
              <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: '8px', padding: '12px', borderRadius: '10px', background: 'var(--bg-subtle)' }}>
                {params.map((p) => (
                  <div key={p.id} style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
                    <label className="mono" style={{ fontSize: '11.5px', color: 'var(--text-secondary)' }}>
                      {p.name || '(sem nome)'} <span style={{ opacity: 0.7 }}>({p.type}{p.required ? '*' : ''})</span>
                    </label>
                    <input
                      className="input-field mono"
                      style={{ height: '30px', fontSize: '12px' }}
                      placeholder={p.defaultValue ? `default: ${p.defaultValue}` : p.description || p.type}
                      value={testValues[p.name] || ''}
                      onChange={(e) => setTestValues((prev) => ({ ...prev, [p.name]: e.target.value }))}
                    />
                  </div>
                ))}
              </div>
            ) : (
              <div>
                <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '4px' }}>Args JSON</div>
                <CodeEditor language="json" minHeight="90px" maxHeight="160px" value={testRawArgs} onChange={setTestRawArgs} />
              </div>
            )}

            <div className="tabs-bar" style={{ marginBottom: 0 }}>
              <button type="button" className={`tab-btn ${resTab === 'json' ? 'active' : ''}`} onClick={() => setResTab('json')}>JSON</button>
              <button type="button" className={`tab-btn ${resTab === 'console' ? 'active' : ''}`} onClick={() => setResTab('console')}>Console ({result?.logs?.length || 0})</button>
              <button type="button" className={`tab-btn ${resTab === 'traces' ? 'active' : ''}`} onClick={() => setResTab('traces')}>Traces ({result?.traces?.length || 0})</button>
              {result && <span className="badge badge-green mono" style={{ marginLeft: 'auto', alignSelf: 'center' }}>{result.durationMs}ms</span>}
            </div>
            {errMsg ? (
              <div className="selectable" style={{ padding: '10px 12px', borderRadius: '10px', background: 'var(--red-soft)', color: 'var(--red)', fontSize: '12px' }}>
                <strong>Erro:</strong> {errMsg}
              </div>
            ) : !result ? (
              <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Clique em <strong>Executar Teste</strong> para validar o workflow.</div>
            ) : resTab === 'json' ? (
              <CodeBlock language="json" maxHeight="280px" code={JSON.stringify(result.value ?? null, null, 2)} />
            ) : resTab === 'console' ? (
              <CodeBlock language="typescript" maxHeight="280px" code={(result.logs || []).join('\n') || '// empty'} />
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
                {(result.traces || []).length === 0 && <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>Sem traces.</span>}
                {(result.traces || []).map((tr, i) => (
                  <div key={i} className="mono" style={{ display: 'flex', justifyContent: 'space-between', padding: '8px 12px', borderRadius: '8px', background: 'var(--bg-subtle)' }}>
                    <span>{tr.server}/{tr.instance}.{tr.tool}{tr.error ? ` — ${tr.error}` : ''}</span>
                    <strong style={{ color: tr.success ? 'var(--accent)' : 'var(--red)' }}>{tr.durationMs}ms</strong>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
