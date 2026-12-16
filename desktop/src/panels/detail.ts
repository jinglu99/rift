import type { Block, Step, ThinkBlock } from '../../../shared/state';

// DetailItem is what the right sidebar's detail slot can show.
export type DetailItem = Step | ThinkBlock;

const editTools = new Set(['Edit', 'Write', 'MultiEdit', 'NotebookEdit']);

// detailOf says where a step's "在右侧栏看详情" goes: the detail slot, the review panel, or nowhere.
export function detailOf(b: DetailItem): 'detail' | 'review' | null {
  if (b.kind === 'think' || b.tool === 'Bash') return 'detail';
  return editTools.has(b.tool) ? 'review' : null;
}

export function findDetail(items: Block[], key: string): DetailItem | null {
  for (const b of items) {
    if (b.kind === 'think' && b.key === key) return b;
    if (b.kind === 'steps') {
      const s = b.steps.find((x) => x.key === key);
      if (s) return s;
    }
    if (b.kind === 'agent') {
      const d = findDetail(b.items, key);
      if (d) return d;
    }
  }
  return null;
}

export const detailName = (d: DetailItem | null) =>
  !d ? '详情' : d.kind === 'think' ? '思考过程' : '命令';
