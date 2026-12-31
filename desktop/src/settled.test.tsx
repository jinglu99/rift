import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import {
  actsOf,
  type Boards,
  cardText,
  changeFor,
  endOf,
  noteOf,
  partsOf,
  type Thing,
  waitText,
} from '../../shared/board';
import { bossesOf } from '../../shared/bosses';
import { panelRow, panelTasks } from '../../shared/bosspanel';
import { bossWork } from '../../shared/bosswork';
import {
  backNote,
  ownNote,
  readLong,
  sweepAll,
  sweepOf,
  takenHow,
  takenNow,
  takenWhy,
  wordsQuote,
} from '../../shared/settled';
import { conversation, type DeviceTask } from '../../shared/state';
import { turnEnds, turnTimes } from '../../shared/turns';
import type {
  Event,
  SettledNote,
  Task,
  Todo,
  TodoWords,
} from '../../shared/types';
import { OtherTasks } from './Bosses';
import { aTask } from './testtask';
import { TakenPart, Took } from './Took';

const now = new Date('2026-12-30T08:00:00Z');
const hours = (n: number) =>
  new Date(now.getTime() - n * 3_600_000).toISOString();
const words: TodoWords = {
  text: '就用第二版',
  message: '图标就用第二版。插件市场先不做',
  seq: 7,
  ts: hours(1),
  chat_id: 'b',
  chat: '小北',
  untried: '看不出用户是说试过、可以了',
};
const icon = (over: Partial<Todo> = {}): Thing => ({
  id: 'x',
  key: 'x',
  device: '',
  title: '新图标用哪版',
  state: 'done',
  column: 'done',
  shows: 'done',
  task_id: 't',
  result: '缩小后更清楚',
  created_at: hours(9),
  updated_at: hours(1),
  done_at: hours(1),
  version: 4,
  settled: { by: 'said', boss: '小北', words },
  ...over,
});
const seen = { settled: { by: 'seen' as const } };
const aside = (over: Partial<Todo> = {}) =>
  icon({
    state: 'later',
    column: 'later',
    shows: 'later',
    done_at: undefined,
    note: '你 12 月 30 日说“就用第二版”',
    ...over,
  });
const note = (over: Partial<SettledNote> = {}): SettledNote => ({
  id: 'x',
  title: '新图标用哪版',
  state: 'done',
  words,
  ...over,
});
const labels = (t: Thing) => {
  const { main, more } = actsOf(t);
  return [main, more].map((l) => l.map((a) => a.label).join());
};

describe('what a thing asks of the user', () => {
  const asks = (over: Partial<Todo>) =>
    icon({
      state: 'doing',
      column: 'you',
      shows: 'you',
      settled: undefined,
      ...over,
    });

  it('says whether it is to be tried, answered or looked at', () => {
    const tried = asks({ wait: 'test', ready: '付一次款' });
    expect(waitText(tried)).toBe('做好了，要你亲手试');
    expect(cardText(tried, now)).toBe('做好了，要你亲手试：付一次款');
    // Nobody wrote how to try it: riftd says to look at the result.
    const look = asks({
      wait: 'test',
      ready: '看一下它的结论，没问题就点“没问题”',
    });
    expect([waitText(look), cardText(look, now)]).toEqual([
      '做好了，你看一下',
      '做好了，你看一下',
    ]);
    expect(waitText(asks({ wait: 'ask' }))).toBe('有一步要你批准');
    expect(waitText(asks({ wait: 'stopped', halt: { why: 'error' } }))).toBe(
      '出错停下了',
    );
    expect(cardText(asks({ wait: 'major', major: '收不回来' }), now)).toBe(
      '收不回来',
    );
  });
});

describe('what is only there to be read', () => {
  const read = (over: Partial<Todo> = {}) =>
    icon({
      state: 'doing',
      column: 'you',
      shows: 'you',
      wait: 'test',
      settled: undefined,
      done_at: undefined,
      ready: '看一下它的结论，没问题就点“没问题”',
      ...over,
    });

  it('says that it goes by itself, or what there is to decide', () => {
    const goes = read({ decide: '', read: 'goes' });
    expect(noteOf(goes, now)).toContain('有结论了，看过就自动收走');
    expect(partsOf(goes)).toContainEqual([
      '怎么看',
      '看一下它的结论就行。看过 10 分钟后自动收走，不用点。',
    ]);
    const pick = read({ decide: '三张里用哪张' });
    expect(cardText(pick, now)).toBe('要你定：三张里用哪张');
    expect(partsOf(pick).slice(0, -1)).toEqual([['要你定', '三张里用哪张']]);
    expect(labels(pick)[0]).toBe('去看看,没问题');
    // Nobody can look at a task that is gone.
    expect(labels(read({ decide: '用哪张', task_id: undefined }))[0]).toBe(
      '没问题,还有问题',
    );
    // Its boss has yet to say, or riftd found something in it after all.
    expect(waitText(read({ unsaid: true }))).toBe('做好了，你看一下');
    expect(waitText(read({ decide: '' }))).toBe('做好了，你看一下');
  });

  it('has what was read long ago in one list, as far as it can go now', () => {
    const long = read({ read: 'long' });
    const list = [long, read({ read: 'goes' }), read(), icon()];
    expect(readLong(list, () => true)).toEqual([long]);
    expect(readLong(list, () => false)).toEqual([]);
    expect(sweepOf(long)).toEqual({ version: 4, state: 'done', read: true });
  });

  it('has all of that go, and says of what did not', async () => {
    const list = ['a', 'b', 'c'].map((id) => ({ ...read(), id }));
    const asked: string[] = [];
    const change = (why: Record<string, string>) => async (t: Thing) => {
      asked.push(t.id);
      return why[t.id] ?? null;
    };
    expect(await sweepAll(list, change({}))).toBe('');
    expect(await sweepAll(list, change({ b: '它刚变过' }))).toBe(
      '有 1 件没收走：它刚变过',
    );
    // One that did not go keeps none of the others.
    expect(asked.join('')).toBe('abcabc');
  });
});

describe('what was taken away for the user', () => {
  it('is marked among what is over, with the words it went by', () => {
    expect(endOf(icon())).toEqual({
      how: 'done',
      tag: '替你收的',
      text: '你说“就用第二版”',
    });
    expect(endOf(icon(seen)).text).toBe('你看过，自动收走');
    // The user ended it themselves.
    expect(endOf(icon({ settled: undefined }))).toEqual({
      how: 'done',
      tag: '',
      text: '缩小后更清楚',
    });
    expect(takenWhy(icon({ settled: undefined }))).toBe('');
  });

  it('is taken back first, or sent on with what is wrong', () => {
    expect(labels(icon())).toEqual(['拿回来,还有问题', '打开会话,删除']);
    expect(labels(icon({ settled: undefined }))[0]).toBe('还有问题');
    expect(labels(aside())[0]).toBe('拿回来,改日期或原因');
    expect(labels(aside({ settled: undefined }))[0]).toBe(
      '拿出来做,改日期或原因',
    );
    expect(changeFor(icon(), 'next')).toEqual({
      version: 4,
      state: 'next',
      remind_at: '',
    });
    expect(backNote(icon())).toBe(
      '「拿回来」放回「等你」，之后只有你能结束它。',
    );
    // Its task is gone: there is nothing to look at any more.
    expect(backNote(icon({ task_id: undefined }))).toBe(
      '「拿回来」放回「接下来」。',
    );
  });

  it('says on its page what they wrote, where and when, and never why it was doubted', () => {
    const how = takenHow(icon(), now)!;
    expect(how.name).toBe('怎么结束的');
    expect(how.words!.text).toBe('图标就用第二版。插件市场先不做');
    expect(how.words!.where).toMatch(
      /^你在和小北的对话里说的，(今天|昨天) \d\d:\d\d$/,
    );
    expect(how.text).toBe('小北按这句话收走的，你没有亲手点过。');
    expect(JSON.stringify(how)).not.toContain(words.untried);
    // In a talk beside it, which has a name of its own.
    const talk = takenHow(icon(), now, true)!;
    expect(talk.words!.where).toContain('你在单独聊「小北」里说的');
    expect(talk.text).toContain('总管按这句话');
    expect(takenHow(aside(), now)!.name).toBe('怎么放下的');
    expect(takenHow(icon(seen), now)).toEqual({
      name: '怎么结束的',
      text: '只有结论，没有要你定的。你看过 10 分钟后自动收走的，你没有亲手点过。',
    });
    const swept = icon({ settled: { by: 'swept' } });
    expect(takenWhy(swept)).toBe('你早看过，一起收走的');
    expect(takenHow(swept, now)!.text).toContain('和别的一起收走的');

    // They had the board cleared: by their words, and it goes back to where it was.
    const cleared = icon({
      state: 'dropped',
      task_id: undefined,
      replaced_by: { id: 'y', title: '发布新版本' },
      settled: {
        by: 'swept',
        boss: '小北',
        words: { ...words, text: '清理任务板', message: '清理任务板' },
        state: 'later',
      },
    });
    expect(takenWhy(cleared)).toBe('你说“清理任务板”');
    expect(takenHow(cleared, now)).toMatchObject({
      name: '怎么结束的',
      words: { text: '清理任务板' },
    });
    expect(endOf(cleared).tag).toBe('被取代');
    expect(actsOf(cleared).main[0]).toEqual({
      act: 'next',
      label: '拿回来',
    });
    expect(changeFor(cleared, 'next')).toMatchObject({ state: 'next' });
    expect(backNote(cleared)).toBe('「拿回来」放回「暂时不做」。');
    expect(
      takenNow(
        {
          id: 'x',
          title: 'x',
          state: 'dropped',
          words: cleared.settled!.words!,
        },
        {
          boards: { '': { todos: [cleared] } },
          device: '',
          online: () => true,
        },
      ),
    ).toMatchObject({ state: '已结束', back: true });
    expect(takenHow(icon({ settled: undefined }), now)).toBeUndefined();
  });

  it('says the words once where riftd has them in the note as well', () => {
    expect(ownNote(aside())).toBe('');
    expect(partsOf(aside()).map(([n]) => n)).toEqual(['结果']);
    const more = aside({ note: '你 12 月 30 日说“就用第二版”。等下个月' });
    expect(partsOf(more)).toContainEqual(['备注', '等下个月']);
    expect(noteOf(aside(), now)).toBe('你 12 月 30 日说“就用第二版”');
    // Written by hand since.
    expect(ownNote(aside({ note: '他说“就用第二版”' }))).toBe(
      '他说“就用第二版”',
    );
  });
});

describe('what the conversation says of it', () => {
  const state = (
    todos: Todo[] | undefined,
    n = note(),
    { more = false, online = true } = {},
  ) => {
    const s = takenNow(n, {
      boards: { '': todos && { todos, more_done: more } } as Boards,
      device: '',
      online: () => online,
    });
    return [s.state, s.back];
  };

  it('goes by the board, not by what was true then', () => {
    expect(state([icon()])).toEqual(['已结束', true]);
    expect(state([aside()], note({ state: 'later' }))).toEqual([
      '暂时不做',
      true,
    ]);
    const back = icon({
      state: 'doing',
      column: 'you',
      shows: 'you',
      settled: undefined,
      kept: true,
    });
    expect(state([back])).toEqual(['拿回来了，在「等你」', false]);
    // Then they ended it themselves.
    expect(state([icon({ settled: undefined, kept: true })])).toEqual([
      '现在在「已结束」',
      false,
    ]);
    // It went by other words later: this row has nothing to take back.
    const again = icon({
      settled: { by: 'said', words: { ...words, seq: 90 } },
    });
    expect(state([again])[1]).toBe(false);
    expect(state([icon(seen)])[1]).toBe(false);
  });

  it('says so when the board does not have it', () => {
    expect(state([])).toEqual(['不在任务板上了', false]);
    expect(state([], note(), { more: true })).toEqual([
      '已结束，在任务板上能找到',
      false,
    ]);
    // Everything put aside is on the board.
    expect(state([], note({ state: 'later' }), { more: true })[0]).toBe(
      '不在任务板上了',
    );
    // Its board has yet to come.
    expect(state(undefined)).toEqual(['已结束', false]);
    expect(state([icon()], note(), { online: false })).toEqual([
      '已结束，离线了，连上后才能拿回来',
      false,
    ]);
    expect(state(undefined, note(), { online: false })).toEqual([
      '已结束，那台设备离线了',
      false,
    ]);
  });

  const ev = (seq: number, type: Event['type'], over: Partial<Event> = {}) =>
    ({ seq, task_id: 'b', ts: hours(1), type, ...over }) as Event;

  it('puts all of a turn below what was said of it, above its end', () => {
    const market = note({ id: 'y', title: '插件市场要不要做', state: 'later' });
    const evs = [
      ev(1, 'user_message', { text: '图标就用第二版。插件市场先不做' }),
      ev(2, 'settled', { settled: note() }),
      ev(3, 'settled', { settled: market }),
      ev(4, 'assistant_text', { text: '好' }),
      ev(5, 'turn_done'),
      ev(6, 'user_message', { text: '还有吗' }),
      ev(7, 'assistant_text', { text: '没了' }),
      ev(8, 'turn_done'),
    ];
    const items = conversation(evs);
    expect(items.map((b) => b.kind)).toEqual([
      'user',
      'say',
      'settled',
      'user',
      'say',
    ]);
    expect(items[2]).toMatchObject({ notes: [note(), market] });
    const ends = turnEnds(items, turnTimes(evs).ended);
    expect([...ends.keys()]).toEqual(['settled:5', '7']);
    // Cut off before the answer, it still says what was taken away.
    const cut = [
      ...evs.slice(0, 3),
      ev(4, 'status', { status: 'interrupted' }),
    ];
    expect(conversation(cut).map((b) => b.kind)).toEqual([
      'user',
      'settled',
      'note',
    ]);
  });

  it('leads to where they said it, in another conversation when it was there', () => {
    expect(wordsQuote(words, 'b')).toMatchObject({
      seq: 7,
      text: words.message,
    });
    expect(wordsQuote(words, 'b')).not.toHaveProperty('task');
    expect(wordsQuote(words, 'other')).toMatchObject({ task: 'b' });
  });

  const others = (over: object) => ({
    find: () => undefined,
    deviceName: () => '',
    online: () => true,
    open: () => {},
    ...over,
  });

  it('shows each with its words, where it went and the way back', () => {
    const draw = (thing: Thing) =>
      renderToStaticMarkup(
        <OtherTasks.Provider
          value={others({
            taken: (n: SettledNote) =>
              takenNow(n, {
                boards: { '': { todos: [thing] } },
                device: '',
                online: () => true,
              }),
            takeBack: vi.fn(),
          })}
        >
          <Took notes={[note()]} device="" taskId="b" onOpen={() => {}} />
        </OtherTasks.Provider>,
      );
    const out = draw(icon());
    for (const s of [
      '按你说的收走 1 件',
      '新图标用哪版',
      '你说“就用第二版”',
      '看原话',
      '已结束',
      'aria-label="拿回来：新图标用哪版"',
    ])
      expect(out).toContain(s);
    expect(out).not.toContain(words.untried);
    const back = draw(
      icon({ settled: undefined, kept: true, state: 'doing', shows: 'you' }),
    );
    expect(back).toContain('拿回来了，在「等你」');
    expect(back).not.toContain('<button class="btn');
  });

  it('shows on the page of the thing how it ended', () => {
    const out = renderToStaticMarkup(
      <OtherTasks.Provider value={others({ toWords: () => '' })}>
        <TakenPart t={icon()} now={now} />
      </OtherTasks.Provider>,
    );
    expect(out).toContain('怎么结束的');
    expect(out).toContain('图标就用第二版。插件市场先不做');
    expect(out).toContain('看原话');
    expect(out).not.toContain(words.untried);
  });
});

describe('beside the conversation', () => {
  const t = (id: string, over: Partial<Task> = {}): DeviceTask => ({
    ...aTask({
      id,
      title: id,
      parent_task_id: 'b',
      active_at: hours(50),
      updated_at: hours(50),
      ...over,
    }),
    device: '',
    key: id,
  });
  const boss = t('b', {
    role: 'boss',
    category_id: 'work',
    parent_task_id: '',
  });
  const waiting = (over: Partial<Todo>) => {
    const [b] = bossesOf({
      tasks: [boss, t('t')],
      categories: {},
      order: [''],
      online: () => true,
      now,
    });
    const todo = icon({
      state: 'doing',
      column: 'you',
      shows: 'you',
      wait: 'test',
      settled: undefined,
      done_at: undefined,
      ...over,
    });
    const w = bossWork(b, { '': { todos: [todo] } }, () => true, {}, now);
    const { open, long, note } = panelTasks(w);
    const act = [...open, ...long].map(
      (r) =>
        panelRow(r, {
          boss: b,
          online: () => true,
          deviceName: () => '',
          doing: () => '',
          now,
        }).act?.label,
    );
    return [open.length, long.length, note, act[0]];
  };

  it('has each kind that waits with what there is to do about it', () => {
    expect(waiting({ ready: '付一次款' })).toEqual([
      1,
      0,
      '1 件等你',
      '没问题',
    ]);
    expect(waiting({ decide: '用哪张' })).toEqual([1, 0, '1 件等你', '去看看']);
    // It needs no click, but is still there to be read.
    expect(waiting({ decide: '', read: 'goes' })).toEqual([
      1,
      0,
      '1 件等你',
      undefined,
    ]);
    // In one line, and still counted.
    expect(waiting({ read: 'long' })).toEqual([0, 1, '1 件等你', '没问题']);
  });

  const rows = (todo: Todo, online = true) => {
    const [b] = bossesOf({
      tasks: [boss, t('t')],
      categories: {},
      order: [''],
      online: () => true,
      now,
    });
    const w = bossWork(b, { '': { todos: [todo] } }, () => online, {}, now);
    return panelTasks(w).done.map((r) => {
      const { look, text, act } = panelRow(r, {
        boss: b,
        online: () => online,
        deviceName: () => '',
        doing: () => '',
        now,
      });
      return [look, text, act?.does, act?.label];
    });
  };

  it('has what was taken away of late, however long ago it was worked on', () => {
    expect(rows(icon())).toEqual([
      ['done', '你说“就用第二版”', 'takeBack', '拿回来'],
    ]);
    expect(rows(icon(seen))).toEqual([
      ['done', '你看过，自动收走', 'takeBack', '拿回来'],
    ]);
    expect(rows(aside())).toEqual([
      ['still', '你说“就用第二版”，暂时不做', 'takeBack', '拿回来'],
    ]);
    // A day later it is on the board alone, like what the user ended long after the work.
    expect(rows(icon({ done_at: hours(25) }))).toEqual([]);
    expect(rows(icon({ settled: undefined }))).toEqual([]);
  });

  it('has no way back while the device is away', () => {
    expect(rows(icon(), false)).toEqual([
      [
        'done',
        '你说“就用第二版”，离线了，连上后才能拿回来',
        undefined,
        undefined,
      ],
    ]);
  });
});
