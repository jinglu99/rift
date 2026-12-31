import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { ownDevices } from '../../shared/bosspage';
import {
  askRows,
  askText,
  checked,
  cleanedRows,
  cleaners,
  type CleanRow,
  cleanRows,
  decided,
  dropping,
  firstPicked,
  moreClean,
  moreDesc,
  olderText,
  pickedText,
  pickOf,
  recordMeta,
  recordNotes,
  rowMeta,
  rowNotes,
  spaceText,
  pickedAfter,
  stillPicked,
} from '../../shared/cleanup';
import type {
  Category,
  CleanItem,
  CleanMore,
  CleanRecord,
  CleanState,
  Device,
} from '../../shared/types';
import { BossHead } from './Bosses';
import { CleanRules } from './BossSettings';
import { Sure } from './Cleanup';
import { loadOut, saveOut } from './cleanout';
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
      more: [],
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
    expect(pickOf(row('b'))).toEqual({ task_id: 'b', seen: 'seen-b' });
    expect(pickOf(row('c'))).toEqual({
      task_id: 'c',
      lose: true,
      seen: 'seen-c',
    });
  });

  it('keeps what the user picked when the list is read anew, unless it is no longer what they saw', () => {
    const rows = (...items: CleanItem[]) =>
      cleanRows([{ own: at('desk'), list: { items, records: [] } }]);
    const known = (list: ReturnType<typeof rows>) =>
      new Map(list.map((r) => [r.key, r]));
    const before = rows(
      item('ready', 'ready'),
      item('unpicked', 'ready'),
      item('careful', 'careful', { loses: ['草稿.md'] }),
      item('changed', 'careful', { loses: ['草稿.md'] }),
      item('pinned', 'open'),
    );
    const said = new Set([
      'desk/ready',
      'desk/careful',
      'desk/changed',
      'desk/pinned',
      'box/away',
    ]);
    const now = rows(
      item('ready', 'ready'),
      item('unpicked', 'ready'),
      item('careful', 'careful', { loses: ['草稿.md'] }),
      item('changed', 'careful', { loses: ['草稿.md'], seen: 'more' }),
      item('pinned', 'open', { why: ['你把它置顶了'] }),
      item('new', 'ready'),
      item('new and careful', 'careful'),
    );
    expect(
      [...stillPicked(known(before), said, now, firstPicked(now))].sort(),
    ).toEqual(['box/away', 'desk/careful', 'desk/new', 'desk/ready']);
    // The first time only what is safe is picked.
    expect(
      [
        ...stillPicked(new Map(), new Set(), before, firstPicked(before)),
      ].sort(),
    ).toEqual(['desk/ready', 'desk/unpicked']);
  });

  it('leaves alone what is not looked into yet', () => {
    const rows = (...items: CleanItem[]) =>
      cleanRows([{ own: at('desk'), list: { items, records: [] } }]);
    const early = rows(item('a', 'checking'), item('b', 'ready'));
    expect(checked(early).map((r) => r.key)).toEqual(['desk/b']);
    expect([...firstPicked(early)]).toEqual(['desk/b']);
    const known = new Map(checked(early).map((r) => [r.key, r]));
    // The user took b out; a comes as if it had just been listed.
    const late = rows(
      item('a', 'ready'),
      item('b', 'ready'),
      item('c', 'careful', { loses: ['草稿.md'] }),
    );
    expect([...stillPicked(known, new Set(), late, firstPicked(late))]).toEqual(
      ['desk/a'],
    );
    // Looked into again, it keeps what they said of it.
    const again = rows(item('a', 'checking'), item('b', 'checking'));
    expect([
      ...stillPicked(known, new Set(['desk/b']), again, firstPicked(again)),
    ]).toEqual(['desk/b']);
  });

  it('takes replaced work that left nothing for safe, and nothing else', () => {
    const rows = cleanRows([
      {
        own: at('desk'),
        list: {
          items: [
            item('gone', 'open', { left_nothing: true }),
            item('open', 'open'),
            item('careful', 'careful', { left_nothing: true }),
            item('busy', 'busy', { left_nothing: true }),
          ],
          records: [],
        },
      },
    ]);
    expect([...firstPicked(decided(rows))]).toEqual(['desk/gone']);
    // Not where a rule is turned on.
    expect([...firstPicked(rows)]).toEqual([]);
  });

  it('remembers what the user took out', () => {
    const kept = new Map<string, string>();
    const store = {
      getItem: (k: string) => kept.get(k) ?? null,
      setItem: (k: string, v: string) => void kept.set(k, v),
    };
    expect(loadOut(store, 'work').size).toBe(0);
    saveOut(store, 'work', new Set(['desk/a']));
    saveOut(store, 'life', new Set(['desk/b']));
    expect([...loadOut(store, 'work')]).toEqual(['desk/a']);
    kept.set([...kept.keys()][0]!, '{"work":7');
    expect(loadOut(store, 'work').size).toBe(0);
  });

  it('says what is not measured yet instead of guessing', () => {
    const row = (over: Partial<CleanItem>): CleanRow => ({
      key: 'desk/a',
      own: at('desk'),
      item: item('a', 'ready', { folder: '/w/a', ...over }),
    });
    expect(rowMeta(row({ sizing: true }), false, now)).toContain('大小还在算');
    expect(rowMeta(row({ state: 'checking', sizing: true }), false, now)).toBe(
      '2 小时前结束',
    );
    expect(pickedText([row({ bytes: 3 << 20 }), row({ sizing: true })])).toBe(
      '已选 2 个，能腾出约 3 MB，还有 1 个的大小在算',
    );
  });

  it('leaves out what the user took out once others were cleaned', () => {
    const rows = ['kept', 'out', 'new'].map((key) => ({ key }) as CleanRow);
    const known = new Map(rows.slice(0, 2).map((r) => [r.key, r]));
    expect([
      ...pickedAfter(
        known,
        new Set(['kept', 'risky']),
        new Set(['kept', 'out', 'new']),
      ),
    ]).toEqual(['kept', 'new']);
  });

  it('says what would be gone and what stays', () => {
    expect(
      rowNotes(
        item('c', 'careful', {
          branch: 'fix/login',
          loses: ['没提交的新文件 1 个：草稿.txt'],
          unmerged: ['2 个提交还没合进主线：甲、乙'],
        }),
        now,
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
      'app · box · 2 小时前结束 · 约 1.5 GB',
    );
    expect(pickedText([row, row])).toBe('已选 2 个，能腾出约 3.0 GB');
    expect(pickedText([])).toBe('还没有勾选');
    expect(spaceText(0)).toBe('大小不详');
  });

  it('tells what came of it and who cleaned what', () => {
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
        />,
      );
    expect(head(() => {})).toContain('>清理</button>');
    expect(head()).not.toContain('清理');
  });
});

describe("rules of the user's own", () => {
  const usual: CleanMore = { idle_hours: 0, match: false };
  const rowsOf = (items: CleanItem[], drops = true) =>
    cleanRows([{ own: at('desk'), list: { items, records: [] }, drops }]);

  it('says how they are while folded, and asks before one that has more go', () => {
    expect(moreDesc(usual, true)).toBe(
      '没点“没问题”的、认不出合没合并的，都留着等你',
    );
    expect(moreDesc({ idle_hours: 168, match: true }, true)).toBe(
      '改过 2 项：没点“没问题”的，7 天后也清；认不出的，比对内容',
    );
    // Without cleaning by itself, only what the user cleans has a rule.
    expect(moreDesc({ idle_hours: 168, match: false }, false)).toBe(
      '认不出合没合并的，留着等你清',
    );
    expect(moreClean(usual, 168)).toBe(true);
    expect(moreClean({ ...usual, idle_hours: 720 }, 168)).toBe(true);
    expect(moreClean({ ...usual, idle_hours: 168 }, 720)).toBe(false);
    expect(moreClean({ ...usual, idle_hours: 168 }, 0)).toBe(false);
  });

  it('shows what a rule would let go, and none of it picked', () => {
    const rows = rowsOf([
      item('waits', 'open', { idle: true }),
      item('same', 'open', { matched: ['和主线里 12 月 26 日的「甲」一样'] }),
      item('same but busy', 'busy', { matched: ['x'] }),
      item('same with a draft', 'careful', { matched: ['x'], loses: ['y'] }),
      item('pinned', 'open', { why: ['你把它置顶了'] }),
    ]);
    const ids = (r: ReturnType<typeof askRows>) => r.map((x) => x.item.task_id);
    expect(ids(askRows({ idle: 168 }, rows))).toEqual(['waits']);
    expect(ids(askRows({ match: true }, rows))).toEqual(['same']);
    expect(firstPicked(rows).size).toBe(0);
    expect(askText({ match: true }).warn).toContain('认错');
    expect(askText({ idle: 720 }).ok).toBe('改成 30 天后清');
  });

  it('has a branch that is not merged go only when the user said so, where that can be taken back', () => {
    const open = item('c', 'careful', {
      branch: 'feat/home',
      unmerged: ['1 个提交还没合进主线：甲'],
      branch_unmerged: true,
    });
    const [row] = rowsOf([open]);
    const [old] = rowsOf([open], false);
    expect(pickOf(row)).not.toHaveProperty('drop_branch');
    expect(pickOf(row, true)).toMatchObject({ lose: true, drop_branch: true });
    expect(pickOf(old, true)).not.toHaveProperty('drop_branch');
    const [stash] = rowsOf([
      item('s', 'careful', { unmerged: ['储藏了 1 份改动（git stash）'] }),
    ]);
    expect(dropping(stash, true)).toBe(false);
    expect(rowNotes(open, now, true).at(-1)?.text).toBe(
      '分支 feat/home 也会删，留底到 1 月 27 日',
    );
    const sure = (drop: boolean) =>
      renderToStaticMarkup(
        <Sure
          rows={[
            row,
            { ...row, key: 'd', item: { ...open, loses: ['草稿.md'] } },
          ]}
          drop={drop}
          now={now}
          onConfirm={() => {}}
          onCancel={() => {}}
        />,
      );
    expect(sure(true)).toContain('2 个任务的分支会一起删');
    expect(sure(true)).toMatch(/能找回.*甲.*找不回来.*草稿\.md/);
    expect(sure(false)).toContain('有 1 个任务会丢东西');
    expect(sure(false)).not.toContain('留底');
  });

  it('says when one goes by itself and how long it can come back', () => {
    expect(
      rowNotes(
        item('w', 'open', {
          idle: true,
          auto_at: '2026-12-31T12:00:00Z',
          why: ['你还没在任务板上点“没问题”'],
        }),
        now,
      )[0].text,
    ).toBe('你还没在任务板上点“没问题”，12 月 31 日会自动清。想留着就把它置顶');
    const record = (over: Partial<CleanRecord>): CleanRecord => ({
      id: '1',
      task_id: 'a',
      category_id: 'work',
      title: 'a',
      at: '2026-12-28T11:30:00Z',
      by: 'user',
      ...over,
    });
    const kept_until = '2027-01-27T11:30:00Z';
    expect(recordNotes(record({ kept_until }), now)).toEqual([
      '没合并的分支也删了，留底到 1 月 27 日',
    ]);
    expect(recordNotes(record({ kept_until, matched: true }), now)).toEqual([
      '比对内容认出来的，留底到 1 月 27 日',
    ]);
    expect(
      recordNotes(record({ kept_until: '2026-12-01T00:00:00Z' }), now)[0],
    ).toContain('找不回来了');
    expect(recordNotes(record({ idle: true, lost: ['x'] }), now)).toEqual([
      '合并了，你一直没点“没问题”',
      '没留下：x',
    ]);
  });

  it('leaves out devices that do not know the rules, and names them', () => {
    const knows = [{ ...work()[0], clean_more: usual }];
    const categories = { desk: knows, box: work(), old: work(false) };
    const c = cleaners(own, categories, 'work');
    expect(c.ask.map((o) => o.at)).toEqual(['box', 'desk']);
    expect(c.more.map((o) => o.at)).toEqual(['desk']);
    expect(olderText(own, categories, 'work')).toMatch(/^box、old 的 Rift/);
    expect(olderText(own.slice(0, 1), {}, 'work')).toBe('');
  });

  it('keeps them folded, and marks nothing while all is as usual', () => {
    const html = renderToStaticMarkup(
      <CleanRules more={usual} on onAsk={() => {}} onChange={() => {}} />,
    );
    expect(html).toContain('更多规则');
    expect(html).not.toContain('比对内容');
    expect(html).not.toContain('改过');
  });
});
