import React, { useEffect, useState } from 'react';
import { BookOpen, Check, Download, ExternalLink, Plus, RotateCcw, Save, Sparkles, Trash2 } from 'lucide-react';
import type { Profile, Skill, SkillExportTarget } from '../types';
import { api } from '../api';

interface SkillsViewProps {
  profiles: Profile[];
  onToast: (msg: string) => void;
}

export const SkillsView: React.FC<SkillsViewProps> = ({ profiles, onToast }) => {
  const [skills, setSkills] = useState<Skill[]>([]);
  const [targets, setTargets] = useState<SkillExportTarget[]>([]);
  const [selected, setSelected] = useState<string>('');
  const [editing, setEditing] = useState<Skill>({
    name: '',
    description: '',
    content: '',
    profiles: [],
    tags: [],
    status: 'active',
  });
  const [tagsText, setTagsText] = useState('');
  const [isNew, setIsNew] = useState(true);
  const [saving, setSaving] = useState(false);
  const [aiUrlOpen, setAiUrlOpen] = useState(false);
  const [aiUrl, setAiUrl] = useState('');
  const [extracting, setExtracting] = useState(false);

  const handleExtractFromUrl = async () => {
    const targetUrl = aiUrl.trim();
    if (!targetUrl) {
      onToast('Informe uma URL (GitHub, SKILL.md ou documentação).');
      return;
    }
    setExtracting(true);
    try {
      const res = await api.extractSkillFromUrl(targetUrl, false);
      const sk = res.skill;
      setSelected('');
      setIsNew(true);
      setEditing({
        name: sk.name,
        description: sk.description || '',
        sourceUrl: sk.sourceUrl || targetUrl,
        content: sk.content || '',
        profiles: [],
        tags: sk.tags || [],
        status: 'active',
      });
      setTagsText((sk.tags || []).join(', '));
      setAiUrlOpen(false);
      setAiUrl('');
      onToast(`Skill "${sk.name}" extraída com IA! Revise e clique em Salvar.`);
    } catch (e: any) {
      onToast(`Erro na extração com IA: ${e?.message}`);
    } finally {
      setExtracting(false);
    }
  };

  const loadAll = async () => {
    try {
      const [sks, tgts] = await Promise.all([api.getSkills(), api.getSkillExportTargets()]);
      setSkills(sks || []);
      setTargets(tgts || []);
    } catch (e: any) {
      onToast(`Erro ao carregar skills: ${e?.message}`);
    }
  };

  useEffect(() => {
    loadAll();
  }, []);

  const selectSkill = (sk: Skill) => {
    setSelected(sk.name);
    setEditing({ ...sk, profiles: sk.profiles || [], tags: sk.tags || [] });
    setTagsText((sk.tags || []).join(', '));
    setIsNew(false);
  };

  const startNew = () => {
    setSelected('');
    setEditing({
      name: '',
      description: '',
      content: '# Nova Skill\n\nDescreva quando e como o agente deve agir.',
      profiles: [],
      tags: [],
      status: 'active',
    });
    setTagsText('');
    setIsNew(true);
  };

  const handleSave = async (overrideStatus?: 'active' | 'draft') => {
    const cleanName = editing.name.trim();
    if (!cleanName) {
      onToast('Informe um slug válido para a Skill.');
      return;
    }
    if (!editing.content.trim()) {
      onToast('O conteúdo Markdown da Skill não pode ficar vazio.');
      return;
    }
    const tags = tagsText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const payload: Skill = {
      ...editing,
      name: cleanName,
      tags: tags.length > 0 ? tags : undefined,
      profiles: editing.profiles && editing.profiles.length > 0 ? editing.profiles : undefined,
      status: overrideStatus || editing.status || 'active',
    };
    setSaving(true);
    try {
      const saved = isNew ? await api.saveSkill(payload) : await api.updateSkill(cleanName, payload);
      await loadAll();
      selectSkill(saved);
      onToast(
        overrideStatus === 'active'
          ? `Skill "${saved.name}" aprovada e ativada!`
          : `Skill "${saved.name}" salva com sucesso!`,
      );
    } catch (e: any) {
      onToast(`Erro ao salvar skill: ${e?.message}`);
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (name: string) => {
    try {
      await api.deleteSkill(name);
      await loadAll();
      if (selected === name) startNew();
      onToast(`Skill "${name}" excluída.`);
    } catch (e: any) {
      onToast(`Erro ao excluir: ${e?.message}`);
    }
  };

  const handleRestore = async (name: string) => {
    try {
      const restored = await api.restoreSkill(name);
      await loadAll();
      selectSkill(restored);
      onToast(`Versão anterior de "${name}" restaurada.`);
    } catch (e: any) {
      onToast(`Erro ao restaurar: ${e?.message}`);
    }
  };

  const handleExport = async (name: string, target: SkillExportTarget) => {
    try {
      const res = await api.exportSkill(name, target.id);
      onToast(
        res.backupPath
          ? `Exportada para ${target.name}! Backup salvo em ${res.backupPath}`
          : `Exportada para ${res.destPath}`,
      );
    } catch (e: any) {
      onToast(`Erro ao exportar: ${e?.message}`);
    }
  };

  return (
    <div className="split-2">
      <div className="card" style={{ padding: '12px', display: 'flex', flexDirection: 'column', gap: '8px' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '4px 4px 8px' }}>
          <strong style={{ fontSize: '13px', display: 'inline-flex', alignItems: 'center', gap: '6px' }}>
            <BookOpen size={15} />
            <span>Skills ({skills.length})</span>
          </strong>
          <div style={{ display: 'flex', gap: '6px' }}>
            <button type="button" className="btn btn-sm" onClick={() => setAiUrlOpen((v) => !v)} title="Extrair Skill de uma URL com IA">
              <Sparkles size={13} />
              <span>URL (IA)</span>
            </button>
            <button type="button" className="btn btn-sm btn-primary" onClick={startNew}>
              <Plus size={13} />
              <span>Nova</span>
            </button>
          </div>
        </div>

        {aiUrlOpen && (
          <div style={{ padding: '10px', borderRadius: '10px', background: 'var(--bg-subtle)', border: '1px solid var(--border)', display: 'flex', flexDirection: 'column', gap: '8px' }}>
            <div style={{ fontSize: '11.5px', fontWeight: 600, color: 'var(--accent)', display: 'flex', alignItems: 'center', gap: '5px' }}>
              <Sparkles size={12} />
              <span>Extrair Skill via IA</span>
            </div>
            <input
              className="input-field mono"
              style={{ height: '30px', fontSize: '11.5px' }}
              placeholder="https://github.com/... ou URL de docs"
              value={aiUrl}
              onChange={(e) => setAiUrl(e.target.value)}
            />
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '6px' }}>
              <button type="button" className="btn btn-sm" onClick={() => setAiUrlOpen(false)}>Cancelar</button>
              <button type="button" className="btn btn-sm btn-primary" disabled={extracting} onClick={handleExtractFromUrl}>
                <Sparkles size={12} />
                <span>{extracting ? 'Extraindo...' : 'Extrair'}</span>
              </button>
            </div>
          </div>
        )}

        {skills.length === 0 ? (
          <div style={{ fontSize: '12px', color: 'var(--text-secondary)', padding: '12px 6px' }}>
            Nenhuma Skill cadastrada ainda. Crie a primeira ao lado ou habilite <code className="mono">allowSkillWrite</code> em um perfil.
          </div>
        ) : (
          skills.map((sk) => (
            <div
              key={sk.name}
              className={`list-item ${selected === sk.name && !isNew ? 'active' : ''}`}
              onClick={() => selectSkill(sk)}
            >
              <div style={{ minWidth: 0 }}>
                <div className="mono" style={{ fontWeight: 600, fontSize: '12.5px', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                  {sk.name}
                </div>
                <div style={{ fontSize: '11px', color: 'var(--text-secondary)' }}>
                  {sk.profiles && sk.profiles.length > 0 ? sk.profiles.join(', ') : 'Todos os perfis'}
                </div>
              </div>
              <span className={`badge ${sk.status === 'draft' ? 'badge-amber' : 'badge-green'}`}>
                {sk.status === 'draft' ? 'Rascunho' : 'Ativa'}
              </span>
            </div>
          ))
        )}
      </div>

      <div className="card" style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '8px' }}>
          <strong style={{ fontSize: '15px' }}>
            {isNew ? 'Nova Skill (SKILL.md)' : `Skill: ${editing.name}`}
          </strong>
          <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
            {!isNew && editing.status === 'draft' && (
              <button type="button" className="btn btn-sm btn-primary" disabled={saving} onClick={() => handleSave('active')}>
                <Check size={13} />
                <span>Aprovar e Ativar</span>
              </button>
            )}
            {!isNew && editing.hasPrev && (
              <button type="button" className="btn btn-sm" onClick={() => handleRestore(editing.name)}>
                <RotateCcw size={13} />
                <span>Restaurar Anterior</span>
              </button>
            )}
            {!isNew && (
              <button type="button" className="btn btn-sm btn-danger" onClick={() => handleDelete(editing.name)}>
                <Trash2 size={13} />
                <span>Excluir</span>
              </button>
            )}
            <button type="button" className="btn btn-sm btn-primary" disabled={saving} onClick={() => handleSave()}>
              <Save size={13} />
              <span>{saving ? 'Salvando...' : 'Salvar'}</span>
            </button>
          </div>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '10px' }}>
          <input
            className="input-field mono"
            placeholder="slug-da-skill"
            disabled={!isNew}
            value={editing.name}
            onChange={(e) => setEditing((prev) => ({ ...prev, name: e.target.value }))}
          />
          <input
            className="input-field"
            placeholder="Tags separadas por vírgula (ex: sql, cph)"
            value={tagsText}
            onChange={(e) => setTagsText(e.target.value)}
          />
        </div>

        <input
          className="input-field"
          placeholder="Descrição (quando e por que usar esta Skill)"
          value={editing.description || ''}
          onChange={(e) => setEditing((prev) => ({ ...prev, description: e.target.value }))}
        />

        <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
          <input
            className="input-field mono"
            style={{ flex: 1, fontSize: '12px' }}
            placeholder="URL de referência / origem (opcional)"
            value={editing.sourceUrl || ''}
            onChange={(e) => setEditing((prev) => ({ ...prev, sourceUrl: e.target.value }))}
          />
          {editing.sourceUrl && /^https?:\/\//i.test(editing.sourceUrl.trim()) && (
            <a
              href={editing.sourceUrl.trim()}
              target="_blank"
              rel="noreferrer"
              className="btn btn-sm"
              title="Abrir URL de referência"
              style={{ flexShrink: 0, textDecoration: 'none' }}
            >
              <ExternalLink size={13} />
              <span>Abrir</span>
            </a>
          )}
        </div>

        <div>
          <div style={{ fontSize: '12px', color: 'var(--text-secondary)', marginBottom: '4px' }}>
            Perfis com acesso (nenhum selecionado = compartilhada por todos os perfis)
          </div>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap' }}>
            {profiles.map((p) => {
              const cur = editing.profiles || [];
              const checked = cur.includes(p.name);
              return (
                <label key={p.name} style={{ display: 'inline-flex', alignItems: 'center', gap: '5px', fontSize: '12px', cursor: 'pointer' }}>
                  <input
                    type="checkbox"
                    checked={checked}
                    onChange={() =>
                      setEditing((prev) => ({
                        ...prev,
                        profiles: checked ? cur.filter((x) => x !== p.name) : [...cur, p.name],
                      }))
                    }
                  />
                  <span className="mono">{p.name}</span>
                </label>
              );
            })}
          </div>
        </div>

        <textarea
          className="input-field mono"
          style={{ minHeight: '260px', padding: '12px', fontSize: '12.5px', lineHeight: 1.5, resize: 'vertical' }}
          placeholder="# Instruções da Skill (Markdown)..."
          value={editing.content}
          onChange={(e) => setEditing((prev) => ({ ...prev, content: e.target.value }))}
        />

        {!isNew && targets.length > 0 && (
          <div style={{ paddingTop: '10px', borderTop: '1px solid var(--border)' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', marginBottom: '8px', fontSize: '12.5px', fontWeight: 600 }}>
              <Download size={14} style={{ color: 'var(--accent)' }} />
              <span>Exportar SKILL.md em 1 Clique (backup <code className="mono">.bak</code> automático)</span>
            </div>
            <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
              {targets.map((tgt) => (
                <button
                  key={tgt.id}
                  type="button"
                  className={`btn btn-sm ${tgt.detected ? 'btn-primary' : ''}`}
                  title={tgt.baseDir}
                  onClick={() => handleExport(editing.name, tgt)}
                >
                  <Download size={12} />
                  <span>{tgt.name}{tgt.detected ? '' : ' (criar pasta)'}</span>
                </button>
              ))}
            </div>
          </div>
        )}
      </div>
    </div>
  );
};
