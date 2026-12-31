import type { OwnDevice } from './bosspage';
import { projectName, spaceText } from './cleanup';
import type { CleanJob, CleanJobItem } from './types';

// What the user has cleaned goes on in the background, on each device by itself (decision 0289). Here what was begun
// together is one.

export type JobAt = { own: OwnDevice; job: CleanJob };
export type JobRow = { key: string; own: OwnDevice; item: CleanJobItem };

// Clocks of devices differ a little, and they do not begin at the same moment.
const APART = 60_000;

// batchOf is what was cleaned last: all that was under way at the same time as the latest of them.
export function batchOf(jobs: JobAt[]): JobAt[] {
  const from = (j: JobAt) => Date.parse(j.job.at);
  const to = (j: JobAt) =>
    j.job.ended ? Date.parse(j.job.ended_at || j.job.at) : Infinity;
  const list = [...jobs].sort((a, b) => from(b) - from(a));
  const out = list.slice(0, 1);
  for (const j of list.slice(1))
    if (to(j) + APART >= Math.min(...out.map(from))) out.push(j);
  return out.sort((a, b) => (a.own.at < b.own.at ? -1 : 1));
}

export const jobGoing = (batch: JobAt[]): boolean =>
  batch.some((j) => !j.job.ended);

export const jobRows = (batch: JobAt[]): JobRow[] =>
  batch.flatMap(({ own, job }) =>
    job.items.map((item) => ({
      key: `${own.at}/${item.task_id}`,
      own,
      item,
    })),
  );

const over = (r: JobRow) =>
  r.item.state !== 'waiting' && r.item.state !== 'cleaning';
const bytesOf = (rows: JobRow[]) =>
  rows.reduce((n, r) => n + (r.item.bytes ?? 0), 0);

// jobAt is which one it is at, of how many.
export function jobAt(batch: JobAt[]): { at: number; of: number } {
  const rows = jobRows(batch);
  return {
    at: Math.min(rows.filter(over).length + 1, rows.length),
    of: rows.length,
  };
}

export function freedText(batch: JobAt[]): string {
  const bytes = bytesOf(jobRows(batch));
  return bytes ? `，已经腾出${spaceText(bytes)}` : '';
}

export const jobMeta = (r: JobRow, several: boolean): string =>
  [projectName(r.item.project), several && r.own.name]
    .filter(Boolean)
    .join(' · ');

export function stepText(i: CleanJobItem): string {
  switch (i.state) {
    case 'waiting':
      return '等着清';
    case 'cleaning':
      return '正在清';
    case 'cleaned':
      return `清好了${i.bytes ? ` · ${spaceText(i.bytes)}` : ''}`;
    case 'untouched':
      return '没轮到';
    default:
      return '没清';
  }
}

// jobResult says what came of it: how many went, and of each that did not, why.
export function jobResult(batch: JobAt[]): {
  title: string;
  left: { key: string; text: string }[];
  next: string;
} {
  const rows = jobRows(batch);
  const cleaned = rows.filter((r) => r.item.state === 'cleaned');
  const untouched = rows.filter((r) => r.item.state === 'untouched').length;
  const left = rows.filter((r) => r.item.state === 'left');
  const bytes = bytesOf(cleaned);
  const cut = batch.some((j) => j.job.ended === 'cut');
  const stopped = batch.some((j) => j.job.ended === 'stopped');
  const lead = cut ? '清到一半 Rift 重启了：' : stopped ? '你停下了：' : '';
  return {
    title: [
      cleaned.length
        ? `${lead}清了 ${cleaned.length} 个${bytes ? `，腾出${spaceText(bytes)}` : ''}。`
        : `${lead}一个也没清。`,
      untouched ? `还有 ${untouched} 个没轮到，都没动。` : '',
      left.length ? `${left.length} 个没清，都留着：` : '',
    ].join(''),
    left: left.map((r) => ({
      key: r.key,
      text: `「${r.item.title}」：${r.item.why || '没清成'}`,
    })),
    next:
      cut && untouched
        ? '要接着清，勾上再点一次“清理”。'
        : cleaned.length
          ? '清掉的会话在“已归档”里，也能在“清理记录”里找回。'
          : '',
  };
}

export const jobKeys = (batch: JobAt[]): string[] => batch.map((j) => j.job.id);
