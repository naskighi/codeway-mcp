import type { RuntimeDiagnostic } from '../types';

export type RuntimeStatus = 'ok' | 'via_path' | 'missing';

export interface RuntimeRow {
  /** Normalized key (base name without extension, lower case). */
  key: string;
  /** Short label shown in the UI, e.g. "uvx" instead of "C:\\Users\\me\\.local\\bin\\uvx.exe". */
  label: string;
  status: RuntimeStatus;
  /** Full paths / hints, for the hover tooltip. */
  tooltip: string;
}

const hasSeparator = (cmd: string) => /[\\/]/.test(cmd);

/** Last path segment of a command, without directory. */
export function fileName(cmd: string): string {
  const parts = cmd.split(/[\\/]/);
  return parts[parts.length - 1] || cmd;
}

/** "C:\\x\\Node.EXE" -> "node". */
export function runtimeKey(cmd: string): string {
  return fileName(cmd).replace(/\.(exe|cmd|bat|com)$/i, '').toLowerCase();
}

const ORDER: Record<RuntimeStatus, number> = { missing: 0, via_path: 1, ok: 2 };

/**
 * Groups diagnostics by runtime name so that a bare command ("node") and the same
 * runtime registered with an absolute path ("C:\\...\\node.exe") become a single row.
 * Missing runtimes come first.
 */
export function groupRuntimes(list: RuntimeDiagnostic[]): RuntimeRow[] {
  const groups = new Map<string, RuntimeDiagnostic[]>();
  for (const rt of list) {
    const key = runtimeKey(rt.command);
    groups.set(key, [...(groups.get(key) || []), rt]);
  }

  const rows: RuntimeRow[] = [];
  for (const [key, items] of groups) {
    const bare = items.filter((i) => !hasSeparator(i.command));
    const abs = items.filter((i) => hasSeparator(i.command));
    const bareOk = bare.some((i) => i.available);
    const absOk = abs.some((i) => i.available);

    let status: RuntimeStatus;
    if (bareOk) status = 'ok';
    else if (absOk) status = bare.length > 0 ? 'via_path' : 'ok';
    else status = 'missing';

    const lines: string[] = [];
    for (const i of items) {
      const where = i.path || i.command;
      lines.push(i.available ? where : `${i.command}: ${i.hint || 'not found'}`);
    }
    rows.push({ key, label: key, status, tooltip: Array.from(new Set(lines)).join('\n') });
  }

  return rows.sort((a, b) => ORDER[a.status] - ORDER[b.status] || a.label.localeCompare(b.label));
}
