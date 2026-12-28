import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { ownDevices } from '../../shared/bosspage';
import {
  cleanedRows,
  cleaners,
  cleanRows,
  doneText,
  firstPicked,
  pickedText,
  pickOf,
  recordMeta,
  rowMeta,
  rowNotes,
  spaceText,
} from '../../shared/cleanup';
import type {
  Category,
  CleanItem,
  CleanState,
  Device,
} from '../../shared/types';
import { BossHead } from './Bosses';
import { aTask } from './testtask';

const now = new Date('2026-12-28T12:00:00Z');
const device = (id: string, over: Partial<Device> = {}): Device =>
  ({
    mine: true,
    online: true,
    kind: 'computer',
    info: { device_id: id, name: id },
    ...over,
  }) as Device;
const own = ownDevices(
  [
    device('desk'),
    device('box'),
    device('old'),
    device('off', { online: false }),
  ],
  '',
);
const at = (id: string) => own.find((o) => o.at === id)!;
const work = (clean = true): Category[] => [
  {
    id: 'work',
    ...(clean ? { clean: { on: false, after_hours: 24 } } : {}),
  } as Category,
];
const item = (
  id: string,
  state: CleanState,
  over: Partial<CleanItem> = {},
): CleanItem => ({
  task_id: id,
  title: id,
  finished_at: '2026-12-28T10:00:00Z',
  state,
  why: [],
  loses: [],
  unmerged: [],
  seen: `seen-${id}`,
  ...over,
});

describe('cleaning up', () => {
  it('asks the devices that can, and says why the others are left out', () => {
    const c = cleaners(
      own,
      { desk: work(), box: work(), old: work(false) },
      'work',
    );
    expect(c.ask.map((o) => o.at)).toEqual(['box', 'desk']);
    expect(c.away).toEqual([
      'old 需要更新 Rift 才能清理。',
      'off 离线，它上面的等它上线再清。',
    ]);
    // One that has not answered yet is neither.
    expect(cleaners(own.slice(0, 1), {}, 'work')).toEqual({
      ask: [],
      away: [],
    });
  });

  it('picks only what loses nothing, and what loses something with what was shown', () => {
    const rows = cleanRows([
      {
        own: at('desk'),
        list: {
          items: [
            item('a', 'ready', { finished_at: '2026-12-20T10:00:00Z' }),
            item('b', 'open'),
            item('c', 'careful'),
            item('d', 'busy'),
          ],
          records: [],
        },
      },
      {
        own: at('box'),
        list: { items: [item('a', 'ready')], records: [] },
      },
    ]);
    expect([...firstPicked(rows)].sort()).toEqual(['box/a', 'desk/a']);
    // The latest first, wherever it is.
    expect(rows.at(-1)?.key).toBe('desk/a');
    const row = (id: string) => rows.find((r) => r.item.task_id === id)!;
    expect(pickOf(row('b'))).toEqual({ task_id: 'b' });
    expect(pickOf(row('c'))).toEqual({
      task_id: 'c',
      lose: true,
      seen: 'seen-c',
    });
  });

  it('says what would be gone and what stays', () => {
    expect(
      rowNotes(
        item('c', 'careful', {
          branch: 'fix/login',
          loses: ['没提交的新文件 1 个：草稿.txt'],
          unmerged: ['2 个提交还没合进主线：甲、乙'],
        }),
      ),
    ).toEqual([
      { text: '会找不回来：没提交的新文件 1 个：草稿.txt', lost: true },
      { text: '2 个提交还没合进主线：甲、乙' },
      { text: '分支 fix/login 会留着，里面的提交不会丢' },
    ]);
    const row = {
      key: 'x',
      own: at('box'),
      item: item('a', 'ready', {
        project: '/Users/me/app',
        folder: '/w/a',
        bytes: 3 << 29,
      }),
    };
    expect(rowMeta(row, true, now)).toBe(
      'app · box · 2 小时前做完 · 约 1.5 GB',
    );
    expect(pickedText([row, row])).toBe('已选 2 个，能腾出约 3.0 GB');
    expect(pickedText([])).toBe('还没有勾选');
    expect(spaceText(0)).toBe('大小不详');
  });

  it('tells what came of it and who cleaned what', () => {
    expect(
      doneText([
        { task_id: 'a', title: 'a', done: true, bytes: 5 << 20 },
        { task_id: 'b', title: 'b', done: false, why: '在做' },
      ]),
    ).toMatch(/^清了 1 个，腾出约 5 MB。/);
    expect(doneText([{ task_id: 'b', title: 'b', done: false }])).toBe(
      '一个也没清。',
    );
    const [r] = cleanedRows([
      {
        own: at('desk'),
        list: {
          items: [],
          records: [
            {
              id: '1',
              task_id: 'a',
              category_id: 'work',
              title: 'a',
              branch: 'x',
              branch_kept: true,
              at: '2026-12-28T11:30:00Z',
              by: 'rift',
              folder: '/w/a',
              bytes: 1024,
            },
          ],
        },
      },
    ]);
    expect(recordMeta(r, false, now)).toBe(
      '30 分钟前自动清理 · 约 1 KB · 分支 x 留着',
    );
  });

  it('is offered beside the boss only where a device can', () => {
    const task = {
      ...aTask({ id: 'b', title: '小北', role: 'boss', category_id: 'work' }),
      device: '',
      key: 'b',
    };
    const head = (onClean?: () => void) =>
      renderToStaticMarkup(
        <BossHead
          task={task}
          disabled={false}
          onClean={onClean}
          onSettings={() => {}}
          onTalkAside={() => {}}
        />,
      );
    expect(head(() => {})).toContain('>清理</button>');
    expect(head()).not.toContain('清理');
  });
});
