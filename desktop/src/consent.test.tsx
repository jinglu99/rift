import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import {
  asksIn,
  askedText,
  hasMoved,
  passedOver,
  settledText,
  type Thing,
} from '../../shared/board';
import { fromBody, fromText } from '../../shared/hub';
import { conversation, feed } from '../../shared/state';
import type { Event, Todo, TodoAnswer } from '../../shared/types';
import { Answered, Asks } from './Consent';

const todo = (id: string, over: Partial<Todo> = {}): Todo => ({
  id,
  title: `事情 ${id}`,
  text: '老用户要重新登录一次',
  major: '删掉的收不回来',
  state: 'next',
  created_at: '2026-12-28T08:00:00Z',
  updated_at: '2026-12-28T08:00:00Z',
  version: 2,
  column: 'you',
  wait: 'major',
  ask: { task_id: 't_boss' },
  ...over,
});
const thing = (id: string, over: Partial<Todo> = {}): Thing => ({
  ...todo(id, over),
  device: '',
  key: id,
});
const draw = (list: Thing[], passed = false) =>
  renderToStaticMarkup(
    <Asks
      list={list}
      passed={() => passed}
      online={() => true}
      deviceName={(d) => d}
      onTodo={() => {}}
    />,
  );

describe('asksIn', () => {
  const boss = { device: '', id: 't_boss' };
  it('finds what is asked in a conversation, whichever device keeps it, the first asked at the top', () => {
    const boards = {
      '': {
        todos: [
          todo('late', { created_at: '2026-12-28T09:00:00Z' }),
          todo('mine'),
          todo('ordinary', { wait: undefined, column: 'next', ask: undefined }),
          todo('elsewhere', { ask: { task_id: 't_other' } }),
          todo('told', { wait: undefined, state: 'later' }),
          todo('at it', {
            wait: undefined,
            created_at: '2026-12-28T10:00:00Z',
            ask: { task_id: 't_boss', answered: true },
          }),
        ],
      },
      d_box: {
        todos: [
          todo('far', {
            created_at: '2026-12-28T07:00:00Z',
            ask: { task_id: 't_boss', device_id: 'd_desk' },
          }),
          // The same id on another device is another conversation.
          todo('of the box'),
        ],
      },
    };
    expect(asksIn(boards, boss, 'd_desk').map((t) => t.id)).toEqual([
      'far',
      'mine',
      'late',
      'at it',
    ]);
    // On the web and the phone every device goes by its id.
    const { '': desk, ...rest } = boards;
    expect(
      asksIn({ ...rest, d_desk: desk }, { ...boss, device: 'd_desk' }, '').map(
        (t) => t.id,
      ),
    ).toEqual(['far', 'mine', 'late', 'at it']);
  });
});

describe('the card', () => {
  it('says what it is, what it risks and what can be done', () => {
    const html = draw([
      thing('a', {
        ask: {
          task_id: 't_boss',
          start: { request: { text: '先备份' } } as never,
        },
      }),
    ]);
    for (const s of [
      '事情 a',
      '老用户要重新登录一次',
      '删掉的收不回来',
      '你批准后马上开工',
      '看交给 Agent 的完整要求',
      '>批准<',
      '>不批准<',
    ])
      expect(html).toContain(s);
  });

  it('is there for each of several, one of them open', () => {
    const html = draw([thing('a'), thing('b')]);
    expect(html).toContain('有 2 件事等你批准');
    expect(html).toContain('事情 a');
    expect(html).toContain('事情 b');
    expect(html.match(/>批准</g)).toHaveLength(1);
  });

  it('takes one line once the user went on talking', () => {
    const html = draw([thing('a')], true);
    expect(html).toContain('事情 a');
    expect(html).toContain('等你批准');
    expect(html).not.toContain('>批准<');
  });

  it('cannot be clicked once it was answered', () => {
    const html = draw([
      thing('a', { wait: undefined, ask: { task_id: 't', answered: true } }),
    ]);
    expect(html).toContain('正在安排开工');
    expect(html).not.toContain('<button');
  });

  it('is not there without anything to ask', () => expect(draw([])).toBe(''));
});

describe('passedOver', () => {
  const at = (ts: string, from = false): Event =>
    ({
      type: 'user_message',
      ts,
      ...(from ? { from: [{ task_id: 't', title: 't', kind: 'done' }] } : {}),
    }) as Event;
  it('counts what the user wrote since it was asked or changed', () => {
    const t = thing('a', { updated_at: '2026-12-28T08:00:00Z' });
    expect(passedOver(t, [at('2026-12-28T07:59:00Z')])).toBe(false);
    expect(passedOver(t, [at('2026-12-28T08:01:00Z')])).toBe(true);
    expect(passedOver(t, [at('2026-12-28T08:01:00Z', true)])).toBe(false);
  });
});

it('knows when the user has to look again', () => {
  const t = thing('a');
  expect(askedText({ ...t, version: 9 })).toBe(askedText(t));
  for (const over of [
    { title: 'x' },
    { text: 'x' },
    { why: 'x' },
    { major: 'x' },
    { ask: { task_id: 't', start: { request: { text: 'x' } } as never } },
  ])
    expect(askedText({ ...t, ...over })).not.toBe(askedText(t));
});

it('is something else once what was there changes, not when the work is written down', () => {
  const at = (over: Partial<Thing>) => askedText({ ...thing('a'), ...over });
  const work = (text: string) => ({
    ask: { task_id: 't', start: { request: { text } } as never },
  });
  expect(hasMoved(at({}), at({}))).toBe(false);
  expect(hasMoved(at({}), at(work('先备份')))).toBe(false);
  expect(hasMoved(at(work('先备份')), at(work('不备份')))).toBe(true);
  expect(hasMoved(at({}), at({ major: '更危险' }))).toBe(true);
  expect(hasMoved(at({}), at({ why: '还有好处' }))).toBe(true);
});

describe('what became of it', () => {
  const answer: TodoAnswer = {
    id: 'todo_1',
    title: '删掉旧登录',
    said: 'yes',
    task_id: 't_1',
  };
  it.each([
    [{}, '已经开始做'],
    [{ task_id: undefined }, '等它安排开工'],
    [{ failed: true, note: '没有这个分支' }, '没能开始：没有这个分支'],
    [{ said: 'later' as const, note: '下周再说' }, '先放着：下周再说'],
    [{ said: 'no' as const }, '不做了'],
    [{ said: 'deleted' as const }, '删掉了'],
  ])('%j', (over, words) => {
    expect(settledText({ ...answer, ...over }).text).toContain(words);
    expect(
      renderToStaticMarkup(
        <Answered answer={{ ...answer, ...over }} device="" />,
      ),
    ).toContain(words);
  });

  const from = {
    task_id: 't_1',
    title: '删掉旧登录',
    kind: 'approved' as const,
    answer,
  };
  const told = (seq: number, type: Event['type'], text: string): Event => ({
    task_id: 't_boss',
    seq,
    ts: '',
    type,
    text,
    from: [from],
  });
  const word =
    '【来自 Rift，不是用户说的】用户在批准卡片或任务板上处理了你提出的事。\n\n- todo_1「删掉旧登录」：用户批准了。\n\n用户已经看到结果，最多用一句话回应，不用重复。';

  it('shows once, not again as what its agent is told', () => {
    const events = [
      told(1, 'notice', '你批准了'),
      told(2, 'user_message', word),
    ];
    expect(conversation(events).map((b) => b.kind)).toEqual(['note']);
    expect(feed(events).map((b) => b.kind)).toEqual(['note']);
  });

  it('shows as that when the line is not there', () => {
    expect(conversation([told(2, 'user_message', word)])).toHaveLength(1);
    expect(fromText([from], word)).toBe('你批准了「删掉旧登录」');
    expect(fromBody(word)).toBe('- todo_1「删掉旧登录」：用户批准了。');
  });
});
