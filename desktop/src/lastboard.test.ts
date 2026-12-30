import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  BoardKeeper,
  boardsOf,
  forgot,
  LAST_BOARD_KEY,
  packBoards,
  restored,
  type SeenBoards,
  tookBoard,
  unpackBoards,
  wentOff,
} from '../../shared/lastboard';
import { kindOf, partsOf, things } from '../../shared/board';
import { wasText } from '../../shared/boardaway';
import type { DeviceCategories } from '../../shared/bosses';
import type { Store } from '../../shared/lastseen';
import type { Category, Todo, TodoList } from '../../shared/types';

const now = new Date('2026-12-30T14:05:00');
const DAY = 86_400_000;
const later = (ms: number) => new Date(now.getTime() + ms);
const todo = (id: string, over: Partial<Todo> = {}): Todo => ({
  id,
  title: `事 ${id}`,
  state: 'next',
  created_at: '2026-12-29T08:00:00Z',
  updated_at: '2026-12-29T08:00:00Z',
  version: 2,
  column: 'next',
  ...over,
});
const list = (...todos: Todo[]): TodoList => ({ todos });
const nobody = () => false;
const on =
  (...ids: string[]) =>
  (d: string) =>
    d === '' || ids.includes(d);
const seen = (l: TodoList, over: Partial<SeenBoards['x']> = {}) => ({
  list: l,
  at: now.toISOString(),
  live: true,
  ...over,
});
const facts = { now, name: (d: string) => `${d} 的名字`, kind: () => '小北' };

describe('the boards of devices that come and go', () => {
  const box = { d1: seen(list(todo('a'))) };

  it('are as last seen while a device is away, with when that was', () => {
    const kept = wentOff(box, on(), { d1: later(60_000).getTime() });
    const b = boardsOf(kept, { online: on(), keeps: true, now: later(90_000) });
    expect(b.d1?.off).toEqual({ at: later(60_000).toISOString() });
    expect(things(b)[0].off?.at).toBe(later(60_000).toISOString());
  });

  it('are old at once, before anything has noted that the device went', () => {
    const b = boardsOf(box, { online: on(), keeps: true, now });
    expect(b.d1?.off).toBeTruthy();
  });

  it('stay old while it is back and has not said how things are', () => {
    const gone = wentOff(box, on(), {});
    const back = boardsOf(gone, { online: on('d1'), keeps: true, now });
    expect(back.d1?.off).toMatchObject({ back: true });
    const read = tookBoard(gone, 'd1', list(todo('b')), now, true);
    const b = boardsOf(read, { online: on('d1'), keeps: true, now });
    expect(b.d1?.off).toBeUndefined();
    expect(things(b).map((t) => t.id)).toEqual(['b']);
  });

  it('are not taken for new when the answer comes after the device went', () => {
    const late = tookBoard({}, 'd1', list(todo('a')), now, false);
    expect(
      boardsOf(late, { online: on('d1'), keeps: true, now }).d1?.off,
    ).toBeTruthy();
  });

  it('are not there at all where nothing is to be kept', () => {
    expect(boardsOf(box, { online: on(), keeps: false, now })).toEqual({});
    const back = wentOff(box, on(), {});
    expect(boardsOf(back, { online: on('d1'), keeps: false, now })).toEqual({});
  });

  it('are out of the way after a week, and gone after thirty days', () => {
    const gone = wentOff(box, on(), {});
    const at = (days: number) =>
      boardsOf(gone, {
        online: nobody,
        keeps: true,
        now: later(days * DAY + 60_000),
      }).d1;
    expect(at(6)?.off?.long).toBeUndefined();
    expect(at(7)?.off?.long).toBe(true);
    expect(at(29)?.off?.long).toBe(true);
    expect(at(30)).toBeUndefined();
  });

  it('are not said to be away before it is known which devices are there', () => {
    const gone = wentOff(box, on(), {});
    const b = boardsOf(gone, {
      online: nobody,
      known: false,
      keeps: true,
      now: later(9 * DAY),
    });
    expect(b.d1?.off).toEqual({ at: now.toISOString(), back: true });
  });

  it('are the same as before while nothing about them changed', () => {
    const gone: SeenBoards = {
      ...wentOff(box, on(), {}),
      d2: seen(list(todo('b'))),
    };
    const p = { online: on('d2'), keeps: true, now };
    const first = boardsOf(gone, p);
    expect(boardsOf(gone, { ...p, now: later(1), was: first })).toBe(first);
    const next = boardsOf(gone, { ...p, online: on('d1', 'd2'), was: first });
    expect(next.d1).not.toBe(first.d1);
    expect(next.d2).toBe(first.d2);
    expect(boardsOf(forgot(gone, ['d2']), { ...p, was: first })).not.toBe(
      first,
    );
  });

  it('leave alone what did not change, so that nothing is drawn again', () => {
    expect(wentOff(box, on('d1'), {})).toBe(box);
    expect(forgot(box, ['d9'])).toBe(box);
    expect(forgot(box, ['d1'])).toEqual({});
  });

  it('do not come back over what a device has said since', () => {
    const old = { d1: seen(list(todo('old')), { live: false }) };
    expect(restored(box, old)).toEqual(box);
    expect(restored({}, old)).toEqual(old);
  });
});

describe('what is kept of them', () => {
  const big = todo('q', {
    text: '把旧的短信服务换掉',
    why: '月底停用',
    project: '/srv/web',
    category_id: 'work',
    added_by: { task_id: 't9', title: '小北', kind: 'todo' as never },
    queue: {
      at: 3,
      ahead: 1,
      queued_at: '2026-12-29T09:00:00Z',
      start: {
        caller: {
          task_id: 't9',
          title: '小北',
          category_id: 'work',
          agent: 'claude-code',
          mode: 'all',
          said: '用户在对话里说的话',
        },
        request: { action: 'start', text: '总管写的完整要求' },
      },
    },
    ask: {
      task_id: 't9',
      start: {
        caller: {
          task_id: 't9',
          title: '小北',
          agent: 'claude-code',
          mode: 'all',
        },
        request: { action: 'start', text: '总管写的完整要求' },
      },
    },
  });
  const put = todo('p', {
    state: 'later',
    column: 'later',
    note: '下个月再说',
    settled: {
      by: 'said',
      boss: '小北',
      words: { text: '用户在对话里说的话', seq: 1, ts: '', chat_id: 'c' },
    },
  });
  const raw = (l: TodoList) =>
    packBoards('u1', { '': seen(list(todo('mine'))), d1: seen(l) }, facts);
  const back = (text: string | null, user = 'u1') => unpackBoards(text, user);

  it('comes back old, with what it was called and which boss it belongs to', () => {
    const got = back(raw(list(big)))!;
    expect(got.names).toEqual({ d1: 'd1 的名字' });
    expect(Object.keys(got.seen)).toEqual(['d1']);
    expect(got.seen.d1).toMatchObject({ at: now.toISOString(), live: false });
    const [t] = things(
      boardsOf(got.seen, { online: nobody, keeps: true, now }),
    );
    expect(t).toMatchObject({
      title: '事 q',
      text: '把旧的短信服务换掉',
      why: '月底停用',
      kind: '小北',
      version: 2,
    });
  });

  it('still knows what was on its way to another device', () => {
    const goes = todo('g', {
      moving: {
        device_id: 'd2',
        task_id: 't_1',
        at: '2026-12-29T09:00:00Z',
        from: 't9',
        unsure: true,
        device: '客厅电脑',
      },
    });
    const got = back(raw(list(goes)))!;
    const [t] = things(
      boardsOf(got.seen, { online: nobody, keeps: true, now }),
    );
    expect(wasText(t)).toBe('离线前：正在交给「客厅电脑」，断开了');
  });

  it('still knows where something is to be done that its device has no project for', () => {
    const far = todo('f', {
      place: {
        name: 'help-center',
        repo: 'code.example.com/acme/help-center',
        device_id: 'd2',
        path: '/srv/help-center',
        group: { mode: 'auto' },
        on: ['客厅电脑'],
      },
    });
    const text = raw(list(far));
    expect(text).not.toContain('code.example.com');
    const [t] = things(
      boardsOf(back(text)!.seen, { online: nobody, keeps: true, now }),
    );
    expect(partsOf(t)).toContainEqual(['在哪做', '在「客厅电脑」上做']);
  });

  it('is only what a card and its page show: no full request, nothing said in a conversation', () => {
    const text = raw(list(big, put));
    expect(text).not.toContain('总管写的完整要求');
    expect(text).not.toContain('用户在对话里说的话');
    expect(text).toContain('下个月再说');
    expect(text).not.toContain('mine');
  });

  it('leaves out a field nobody has thought about yet', () => {
    const text = raw(list({ ...todo('a'), token: 'sk-secret' } as Todo));
    expect(text).not.toContain('sk-secret');
  });

  it('is nothing of what is over, and at most a hundred of the rest, the most urgent first', () => {
    const many = Array.from({ length: 120 }, (_, i) => todo(`n${i}`));
    const got = back(
      raw(
        list(
          todo('over', { state: 'done', column: 'done' }),
          ...many,
          todo('asks', { column: 'you', wait: 'major' }),
        ),
      ),
    )!;
    const ids = got.seen.d1.list.todos.map((t) => t.id);
    expect(ids).toHaveLength(100);
    expect(ids[0]).toBe('asks');
    expect(ids).not.toContain('over');
  });

  it('keeps whose they were, also while nobody can say so', () => {
    const cats = {
      d1: [{ id: 'work', name: '', ways: { name: '小北' } } as Category],
    };
    const kinds = (c: DeviceCategories, from: SeenBoards) =>
      back(packBoards('u1', from, { ...facts, kind: (t) => kindOf(t, c) }))!
        .seen;
    const first = kinds(cats, { d1: seen(list(big, todo('none'))) });
    expect(first.d1.kinds).toEqual({ q: '小北' });
    expect(kinds({}, first).d1.kinds).toEqual({ q: '小北' });
  });

  it('keeps when it was seen while the device stays away', () => {
    const got = back(raw(list(todo('a'))))!;
    const again = packBoards('u1', got.seen, {
      ...facts,
      now: later(DAY),
      name: () => '',
      names: got.names,
    });
    expect(back(again)!.seen.d1.at).toBe(now.toISOString());
    expect(back(again)!.names.d1).toBe('d1 的名字');
  });

  it('is dropped after thirty days', () => {
    const got = back(raw(list(todo('a'))))!;
    expect(
      packBoards('u1', got.seen, { ...facts, now: later(31 * DAY) }),
    ).not.toContain('事 a');
  });

  it('is of one account', () => {
    expect(back(raw(list(todo('a'))), 'u2')).toBeNull();
  });

  it.each([
    ['nothing stored', null],
    ['not JSON', '{'],
    ['another shape', '[1]'],
    ['a device that is no object', '{"user":"u1","devices":{"d1":null}}'],
    ['no list', '{"user":"u1","devices":{"d1":{"at":"x"}}}'],
    [
      'no time',
      '{"user":"u1","devices":{"d1":{"at":"x","name":"b","todos":[]}}}',
    ],
  ])('starts empty with %s', (_what, text) => {
    expect(back(text)?.seen ?? {}).toEqual({});
  });
});

describe('BoardKeeper', () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());
  const memory = (first?: string) => {
    const data: Record<string, string> = first
      ? { [LAST_BOARD_KEY]: first }
      : {};
    const store: Store = {
      getItem: (k) => data[k] ?? null,
      setItem: (k, v) => void (data[k] = v),
      removeItem: (k) => void delete data[k],
    };
    return { data, store };
  };
  const text = (who: string) =>
    packBoards(who, { d1: seen(list(todo('a'))) }, facts);

  it('brings back what the account saw, and deletes it once nobody is logged in', async () => {
    const m = memory(text('u1'));
    const k = new BoardKeeper(m.store);
    expect((await k.open('u1'))?.seen.d1.list.todos[0].id).toBe('a');
    expect(await k.open('')).toBeNull();
    expect(m.data).toEqual({});
  });

  it("deletes what is another account's before anything new is stored", async () => {
    const m = memory(text('u1'));
    expect(await new BoardKeeper(m.store).open('u2')).toBeNull();
    expect(m.data).toEqual({});
  });

  it('stores nothing without a store, as on the web', async () => {
    const k = new BoardKeeper(null);
    expect(await k.open('u1')).toBeNull();
    k.changed(text);
    vi.advanceTimersByTime(10_000);
    k.flush();
  });
});
