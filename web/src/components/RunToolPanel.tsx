import React, { useMemo, useState } from 'react';
import { ArrowLeft, Code2, Play } from 'lucide-react';
import type { ToolInfo } from '../types';
import { api } from '../api';
import { CodeBlock, CodeEditor } from './CodeHighlight';
import { useI18n } from '../i18n';

interface SchemaProperty {
  type?: string | string[];
  description?: string;
  enum?: Array<string | number | boolean>;
  default?: unknown;
}

interface RunToolPanelProps {
  serverName: string;
  instanceName: string;
  tool: ToolInfo;
  onClose: () => void;
  onToast: (msg: string) => void;
}

export const RunToolPanel: React.FC<RunToolPanelProps> = ({
  serverName,
  instanceName,
  tool,
  onClose,
  onToast,
}) => {
  const { t } = useI18n();
  const [showSchema, setShowSchema] = useState(false);
  const [running, setRunning] = useState(false);
  const [resultJson, setResultJson] = useState<string | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [durationMs, setDurationMs] = useState<number | null>(null);

  const schemaObj = (tool.inputSchema || { type: 'object', properties: {} }) as {
    properties?: Record<string, SchemaProperty>;
    required?: string[];
  };

  const fields = useMemo(() => {
    const props = schemaObj.properties || {};
    const reqSet = new Set(schemaObj.required || []);
    return Object.entries(props).map(([name, prop]) => {
      const rawType = Array.isArray(prop.type)
        ? prop.type.find((t) => t !== 'null') || prop.type[0]
        : prop.type || (prop.enum ? 'string' : 'string');
      return {
        name,
        type: rawType,
        required: reqSet.has(name),
        description: prop.description || '',
        enumValues: prop.enum,
        defaultValue: prop.default,
      };
    });
  }, [schemaObj]);

  const [values, setValues] = useState<Record<string, any>>(() => {
    const init: Record<string, any> = {};
    for (const f of fields) {
      if (f.defaultValue !== undefined) {
        init[f.name] =
          f.type === 'object' || f.type === 'array'
            ? JSON.stringify(f.defaultValue, null, 2)
            : f.defaultValue;
      } else if (f.type === 'boolean') {
        init[f.name] = false;
      } else if (f.type === 'object') {
        init[f.name] = '{}';
      } else if (f.type === 'array') {
        init[f.name] = '[]';
      } else {
        init[f.name] = '';
      }
    }
    return init;
  });

  const [rawArgsFallback, setRawArgsFallback] = useState('{}');

  const handleExecute = async () => {
    setErrorMsg(null);
    setResultJson(null);
    let argsPayload: Record<string, unknown> = {};

    try {
      if (fields.length === 0) {
        argsPayload = rawArgsFallback.trim() ? JSON.parse(rawArgsFallback) : {};
      } else {
        for (const f of fields) {
          const val = values[f.name];
          if (f.type === 'boolean') {
            argsPayload[f.name] = Boolean(val);
            continue;
          }
          if (f.type === 'number' || f.type === 'integer') {
            if (val === '' || val === undefined) {
              if (f.required) throw new Error(`O parâmetro obrigatório "${f.name}" deve ser informado.`);
              continue;
            }
            const num = Number(val);
            if (Number.isNaN(num)) throw new Error(`O parâmetro "${f.name}" exige um número válido.`);
            argsPayload[f.name] = num;
            continue;
          }
          if (f.type === 'object' || f.type === 'array') {
            const str = String(val ?? '').trim();
            if (!str) {
              if (f.required) throw new Error(`O parâmetro obrigatório "${f.name}" deve ser informado.`);
              continue;
            }
            argsPayload[f.name] = JSON.parse(str);
            continue;
          }
          const strVal = String(val ?? '');
          if (strVal === '' && !f.required) continue;
          if (strVal === '' && f.required) {
            throw new Error(`O parâmetro obrigatório "${f.name}" deve ser informado.`);
          }
          argsPayload[f.name] = strVal;
        }
      }
    } catch (err: any) {
      setErrorMsg(err?.message || 'Erro de validação nos parâmetros');
      return;
    }

    setRunning(true);
    try {
      const resp = await api.runTool(serverName, tool.name, instanceName, argsPayload);
      setDurationMs(resp.durationMs);
      setResultJson(JSON.stringify(resp.result, null, 2));
      onToast(`Tool ${tool.name} executada (${resp.durationMs}ms)`);
    } catch (err: any) {
      setErrorMsg(err?.message || 'Falha ao executar tool');
    } finally {
      setRunning(false);
    }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
      {/* Header: <- Run Tool */}
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          gap: '10px',
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            <ArrowLeft size={14} />
            <span>{t('run.back')}</span>
          </button>
          <strong style={{ fontSize: '15px' }}>{t('run.title')}</strong>
        </div>

        <button
          type="button"
          className={`btn btn-sm ${showSchema ? 'btn-primary' : ''}`}
          onClick={() => setShowSchema((s) => !s)}
        >
          <Code2 size={14} />
          <span>{showSchema ? t('run.hide_schema') : t('run.show_schema')}</span>
        </button>
      </div>

      {/* Target Pill: server / instance -> tool_name */}
      <div
        style={{
          padding: '12px 14px',
          borderRadius: '12px',
          background: 'var(--bg-subtle)',
          border: '1px solid var(--border)',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
          <span className="mono" style={{ color: 'var(--text-secondary)', fontWeight: 600 }}>
            {serverName} / {instanceName}
          </span>
          <span style={{ color: 'var(--text-muted)' }}>→</span>
          <span className="badge badge-blue mono" style={{ fontSize: '12.5px', padding: '4px 10px' }}>
            {tool.name}
          </span>
        </div>
        {tool.description && (
          <div style={{ fontSize: '12.5px', color: 'var(--text-secondary)', marginTop: '6px' }}>
            {tool.description}
          </div>
        )}
      </div>

      {showSchema && (
        <div>
          <div
            style={{
              fontSize: '12px',
              fontWeight: 600,
              color: 'var(--text-secondary)',
              marginBottom: '6px',
            }}
          >
            {t('run.schema_label')}
          </div>
          <CodeBlock
            language="json"
            maxHeight="220px"
            code={JSON.stringify(tool.inputSchema || {}, null, 2)}
          />
        </div>
      )}

      {/* Dynamic Parameters Form */}
      <div
        style={{
          padding: '16px',
          borderRadius: '12px',
          border: '1px solid var(--border)',
          background: 'var(--bg-card)',
          display: 'flex',
          flexDirection: 'column',
          gap: '14px',
        }}
      >
        <strong style={{ fontSize: '13.5px' }}>{t('run.params')}</strong>

        {fields.length === 0 ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
            <span style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
              {t('run.no_params')}
            </span>
            <CodeEditor
              language="json"
              minHeight="84px"
              maxHeight="180px"
              value={rawArgsFallback}
              onChange={setRawArgsFallback}
            />
          </div>
        ) : (
          fields.map((f) => (
            <div key={f.name} style={{ display: 'flex', flexDirection: 'column', gap: '5px' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: '7px' }}>
                <span className="mono" style={{ fontWeight: 600, fontSize: '12.5px' }}>
                  {f.name}
                </span>
                {f.required && (
                  <span style={{ color: 'var(--red)', fontWeight: 700 }} title={t('run.required')}>
                    *
                  </span>
                )}
                <span className="badge badge-gray mono" style={{ fontSize: '11px', padding: '1px 7px' }}>
                  {f.enumValues ? 'enum' : f.type}
                </span>
              </div>

              {f.description && (
                <div style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>{f.description}</div>
              )}

              {f.enumValues ? (
                <select
                  className="input-field mono"
                  value={String(values[f.name] ?? '')}
                  onChange={(e) => setValues({ ...values, [f.name]: e.target.value })}
                >
                  <option value="">{t('run.select')}</option>
                  {f.enumValues.map((ev) => (
                    <option key={String(ev)} value={String(ev)}>
                      {String(ev)}
                    </option>
                  ))}
                </select>
              ) : f.type === 'boolean' ? (
                <div style={{ display: 'flex', alignItems: 'center', gap: '10px', paddingTop: '2px' }}>
                  <button
                    type="button"
                    className={`switch ${values[f.name] ? 'on' : ''}`}
                    onClick={() => setValues({ ...values, [f.name]: !values[f.name] })}
                  />
                  <span className="mono" style={{ fontSize: '12px', color: 'var(--text-secondary)' }}>
                    {values[f.name] ? 'true' : 'false'}
                  </span>
                </div>
              ) : f.type === 'object' || f.type === 'array' ? (
                <CodeEditor
                  language="json"
                  minHeight="85px"
                  maxHeight="190px"
                  value={String(values[f.name] ?? '')}
                  onChange={(next) => setValues({ ...values, [f.name]: next })}
                />
              ) : (
                <input
                  className="input-field mono"
                  type={f.type === 'number' || f.type === 'integer' ? 'number' : 'text'}
                  value={values[f.name] ?? ''}
                  placeholder={f.required ? t('run.required') : t('run.optional')}
                  onChange={(e) => setValues({ ...values, [f.name]: e.target.value })}
                />
              )}
            </div>
          ))
        )}

        <div style={{ display: 'flex', gap: '8px', paddingTop: '4px' }}>
          <button
            type="button"
            className="btn btn-primary"
            disabled={running}
            onClick={handleExecute}
          >
            <Play size={14} />
            <span>{running ? t('run.executing') : t('run.execute')}</span>
          </button>
          <button type="button" className="btn" onClick={onClose}>
            {t('run.close')}
          </button>
        </div>
      </div>

      {errorMsg && (
        <div
          className="selectable"
          style={{
            padding: '12px 14px',
            borderRadius: '10px',
            background: 'var(--red-soft)',
            color: 'var(--red)',
            fontSize: '12px',
          }}
        >
          <strong>{t('run.error')}</strong> {errorMsg}
        </div>
      )}

      {resultJson !== null && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <strong style={{ fontSize: '13px' }}>{t('run.result')}</strong>
            {durationMs !== null && <span className="badge badge-green mono">{durationMs}ms</span>}
          </div>
          <CodeBlock language="json" maxHeight="300px" code={resultJson} />
        </div>
      )}
    </div>
  );
};
