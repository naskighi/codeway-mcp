import React, { useEffect, useMemo, useRef, useState } from 'react';
import { EditorState } from '@codemirror/state';
import { EditorView, keymap, lineNumbers, placeholder as cmPlaceholder } from '@codemirror/view';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { HighlightStyle, bracketMatching, syntaxHighlighting } from '@codemirror/language';
import { autocompletion, type CompletionContext, type CompletionResult } from '@codemirror/autocomplete';
import { javascript, typescriptLanguage } from '@codemirror/lang-javascript';
import { json, jsonLanguage } from '@codemirror/lang-json';
import { highlightTree, tagHighlighter, tags } from '@lezer/highlight';

const tokenRules = [
  {
    tag: [
      tags.keyword,
      tags.controlKeyword,
      tags.operatorKeyword,
      tags.definitionKeyword,
      tags.moduleKeyword,
      tags.modifier,
    ],
    class: 'tok-kw',
  },
  { tag: [tags.string, tags.special(tags.string)], class: 'tok-str' },
  { tag: [tags.number, tags.bool, tags.null, tags.atom], class: 'tok-num' },
  { tag: [tags.propertyName, tags.attributeName], class: 'tok-prop' },
  { tag: [tags.typeName, tags.className, tags.namespace], class: 'tok-type' },
  { tag: [tags.comment, tags.lineComment, tags.blockComment], class: 'tok-cmt' },
  { tag: [tags.operator], class: 'tok-op' },
];

const lezerHighlighter = tagHighlighter(tokenRules);
const cmHighlightStyle = HighlightStyle.define(tokenRules);

const cmBaseTheme = EditorView.theme({
  '&': {
    color: 'var(--text-primary)',
    backgroundColor: 'transparent',
  },
  '.cm-content': {
    caretColor: 'var(--accent)',
    padding: '10px 0',
  },
  '.cm-cursor, .cm-dropCursor': {
    borderLeftColor: 'var(--accent)',
  },
  '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
    backgroundColor: 'rgba(59, 113, 254, 0.24)',
  },
  '.cm-activeLine': {
    backgroundColor: 'rgba(128, 128, 128, 0.06)',
  },
  '.cm-activeLineGutter': {
    backgroundColor: 'transparent',
    color: 'var(--text-primary)',
  },
});

export interface CodeEditorProps {
  value: string;
  onChange: (next: string) => void;
  language?: 'typescript' | 'json';
  minHeight?: string;
  maxHeight?: string;
  placeholder?: string;
  onRun?: () => void;
  lineNums?: boolean;
  completionSource?: (ctx: CompletionContext) => CompletionResult | null;
}

export const CodeEditor: React.FC<CodeEditorProps> = ({
  value,
  onChange,
  language = 'typescript',
  minHeight = '160px',
  maxHeight = '420px',
  placeholder,
  onRun,
  lineNums = true,
  completionSource,
}) => {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const viewRef = useRef<EditorView | null>(null);
  const onChangeRef = useRef(onChange);
  const onRunRef = useRef(onRun);
  const completionRef = useRef(completionSource);
  onChangeRef.current = onChange;
  onRunRef.current = onRun;
  completionRef.current = completionSource;

  useEffect(() => {
    if (!hostRef.current) return;
    const langExt =
      language === 'json' ? json() : javascript({ typescript: true, jsx: false });

    const runKeymap = keymap.of([
      {
        key: 'F5',
        run: () => {
          if (onRunRef.current) {
            onRunRef.current();
            return true;
          }
          return false;
        },
      },
      {
        key: 'Mod-Enter',
        run: () => {
          if (onRunRef.current) {
            onRunRef.current();
            return true;
          }
          return false;
        },
      },
    ]);

    const extensions = [
      runKeymap,
      history(),
      bracketMatching(),
      keymap.of([indentWithTab, ...defaultKeymap, ...historyKeymap]),
      langExt,
      syntaxHighlighting(cmHighlightStyle),
      cmBaseTheme,
      EditorView.lineWrapping,
      EditorView.updateListener.of((u) => {
        if (u.docChanged) {
          onChangeRef.current(u.state.doc.toString());
        }
      }),
    ];
    if (language === 'typescript') {
      extensions.push(
        autocompletion({
          override: [
            (ctx) => (completionRef.current ? completionRef.current(ctx) : null),
          ],
        }),
      );
    }
    if (lineNums) extensions.push(lineNumbers());
    if (placeholder) extensions.push(cmPlaceholder(placeholder));

    const state = EditorState.create({
      doc: value,
      extensions,
    });
    const view = new EditorView({ state, parent: hostRef.current });
    viewRef.current = view;

    return () => {
      view.destroy();
      viewRef.current = null;
    };
    // Recreate only when language or placeholder/lineNums changes
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [language, placeholder, lineNums]);

  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    const current = view.state.doc.toString();
    if (current !== value) {
      view.dispatch({
        changes: { from: 0, to: current.length, insert: value },
      });
    }
  }, [value]);

  return (
    <div
      className="cm-wrap"
      style={{ minHeight, maxHeight, overflowY: 'auto' }}
      ref={hostRef}
    />
  );
};

interface Segment {
  text: string;
  cls?: string;
}

function tokenizeCode(code: string, language: 'typescript' | 'json' | 'cli'): Segment[] {
  if (!code) return [{ text: '' }];

  if (language === 'cli') {
    const parts: Segment[] = [];
    const tokens = code.split(/(\s+)/);
    tokens.forEach((tok, idx) => {
      if (!tok) return;
      if (/^\s+$/.test(tok)) {
        parts.push({ text: tok });
      } else if (idx === 0) {
        parts.push({ text: tok, cls: 'tok-kw' });
      } else if (tok.startsWith('--') || tok.startsWith('-')) {
        parts.push({ text: tok, cls: 'tok-prop' });
      } else if (/^["'].*["']$/.test(tok) || tok.startsWith('http')) {
        parts.push({ text: tok, cls: 'tok-str' });
      } else {
        parts.push({ text: tok });
      }
    });
    return parts;
  }

  const parser = language === 'json' ? jsonLanguage.parser : typescriptLanguage.parser;
  const tree = parser.parse(code);
  const segs: Segment[] = [];
  let pos = 0;

  highlightTree(tree, lezerHighlighter, (from, to, classes) => {
    if (from > pos) {
      segs.push({ text: code.slice(pos, from) });
    }
    segs.push({ text: code.slice(from, to), cls: classes });
    pos = to;
  });
  if (pos < code.length) {
    segs.push({ text: code.slice(pos) });
  }
  return segs;
}

export interface CodeBlockProps {
  code: string;
  language?: 'typescript' | 'json' | 'cli';
  maxHeight?: string;
  copyable?: boolean;
  onCopy?: () => void;
}

export const CodeBlock: React.FC<CodeBlockProps> = ({
  code,
  language = 'typescript',
  maxHeight,
  copyable = true,
  onCopy,
}) => {
  const [copied, setCopied] = useState(false);
  const segments = useMemo(() => tokenizeCode(code, language), [code, language]);

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation();
    navigator.clipboard?.writeText(code);
    setCopied(true);
    onCopy?.();
    setTimeout(() => setCopied(false), 1600);
  };

  return (
    <div className="code-block-wrap">
      {copyable && code.trim().length > 0 && (
        <button type="button" className="code-copy-btn" onClick={handleCopy}>
          {copied ? '✓ Copiado' : 'Copiar'}
        </button>
      )}
      <pre
        className="code-block-pre selectable"
        style={maxHeight ? { maxHeight, overflowY: 'auto' } : undefined}
      >
        {segments.map((s, i) =>
          s.cls ? (
            <span key={i} className={s.cls}>
              {s.text}
            </span>
          ) : (
            <React.Fragment key={i}>{s.text}</React.Fragment>
          ),
        )}
      </pre>
    </div>
  );
};
