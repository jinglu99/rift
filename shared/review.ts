import type { DiffSide } from './diffblock';
import { type DiffLine, relative } from './state';
import type { Event } from './types';

// One edit tool call on a file, as a line diff.
export type Hunk = { key: string; tool: string; lines: DiffLine[] };
export type ReviewFile = {
  path: string;
  added: number;
  removed: number;
  hunks: Hunk[];
};

// hunkSide is the text one edit found, or left behind.
export const hunkSide = (h: Hunk, side: DiffSide): string =>
  h.lines
    .filter((l) => l.sign !== (side === 'before' ? '+' : '-'))
    .map((l) => l.text)
    .join('\n');

const editTools = new Set(['Edit', 'MultiEdit', 'Write', 'NotebookEdit']);
// Above this many line pairs the diff is shown as all removed then all added, to keep it fast.
const maxCells = 4_000_000;

const splitLines = (s: unknown): string[] => {
  const t = String(s ?? '');
  if (!t) return [];
  const lines = t.split('\n');
  if (lines[lines.length - 1] === '') lines.pop();
  return lines;
};

// lineDiff compares two texts line by line (longest common subsequence), unchanged lines kept as context.
export function lineDiff(before: string, after: string): DiffLine[] {
  const a = splitLines(before);
  const b = splitLines(after);
  if (a.length * b.length > maxCells)
    return [
      ...a.map((text) => ({ sign: '-' as const, text })),
      ...b.map((text) => ({ sign: '+' as const, text })),
    ];
  const w = b.length + 1;
  const lcs = new Uint32Array((a.length + 1) * w);
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--)
      lcs[i * w + j] =
        a[i] === b[j]
          ? lcs[(i + 1) * w + j + 1] + 1
          : Math.max(lcs[(i + 1) * w + j], lcs[i * w + j + 1]);
  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      out.push({ sign: ' ', text: a[i] });
      i++;
      j++;
    } else if (
      j >= b.length ||
      (i < a.length && lcs[(i + 1) * w + j] >= lcs[i * w + j + 1])
    ) {
      out.push({ sign: '-', text: a[i++] });
    } else {
      out.push({ sign: '+', text: b[j++] });
    }
  }
  return out;
}

function hunkLines(tool: string, input: Record<string, unknown>): DiffLine[] {
  switch (tool) {
    case 'Write':
      return lineDiff('', String(input.content ?? ''));
    case 'NotebookEdit':
      return lineDiff('', String(input.new_source ?? ''));
    case 'MultiEdit':
      return Array.isArray(input.edits)
        ? (input.edits as Record<string, unknown>[]).flatMap((e) =>
            lineDiff(String(e.old_string ?? ''), String(e.new_string ?? '')),
          )
        : [];
    default:
      return lineDiff(
        String(input.old_string ?? ''),
        String(input.new_string ?? ''),
      );
  }
}

// reviewFiles lists the files the agent and its sub-agents changed, one hunk per edit that was not denied or failed.
export function reviewFiles(events: Event[], workdir: string): ReviewFile[] {
  const skip = new Set<string>();
  const reqTool = new Map<string, string>();
  for (const e of events) {
    if (e.type === 'permission_request' && e.request_id && e.tool_use_id)
      reqTool.set(e.request_id, e.tool_use_id);
    if (
      e.type === 'permission_resolved' &&
      e.decision === 'deny' &&
      e.request_id
    )
      skip.add(reqTool.get(e.request_id) ?? '');
    if (e.type === 'tool_result' && e.is_error && e.tool_use_id)
      skip.add(e.tool_use_id);
  }
  const byPath = new Map<string, ReviewFile>();
  for (const e of events) {
    const tool = e.tool ?? '';
    if (
      e.type !== 'tool_call' ||
      !editTools.has(tool) ||
      skip.has(e.tool_use_id ?? '')
    )
      continue;
    const input = e.input ?? {};
    const p = String(input.file_path ?? input.notebook_path ?? '');
    if (!p) continue;
    const f = byPath.get(p) ?? {
      path: relative(p, workdir),
      added: 0,
      removed: 0,
      hunks: [],
    };
    byPath.set(p, f);
    const lines = hunkLines(tool, input);
    f.hunks.push({ key: `${e.seq}`, tool, lines });
    for (const l of lines) {
      if (l.sign === '+') f.added++;
      if (l.sign === '-') f.removed++;
    }
  }
  return [...byPath.values()];
}
