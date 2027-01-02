import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import {
  hubDetail,
  hubToolLabel,
  makeWorkTool,
  startInWorkTool,
  waitingText,
} from '../../shared/hub';
import type { Notice } from '../../shared/notice';
import { routes } from '../../shared/routes';
import { EventCursor } from '../../shared/sse';
import { conversation, initialState, reduce } from '../../shared/state';
import type {
  Event,
  MessageFrom,
  Task,
  TodoColumn,
  TodoWait,
  WorkStand,
} from '../../shared/types';
import { joined, partOfTask, standOf, type WorkPart } from '../../shared/works';

const cases = JSON.parse(
  readFileSync(
    new URL('../../shared/examples/works/stands.json', import.meta.url),
    'utf8',
  ),
) as { name: string; ended: boolean; parts: WorkPart[]; stand: WorkStand }[];

describe('where a work stands, as riftd has it', () => {
  it.each(cases)('$name', ({ ended, parts, stand }) => {
    expect(standOf(ended, parts)).toEqual(stand);
  });
});

const columns = JSON.parse(
  readFileSync(
    new URL('../../shared/examples/works/columns.json', import.meta.url),
    'utf8',
  ),
) as { name: string; task: Task; column: TodoColumn; wait?: TodoWait }[];

describe('where a task that is not on the board stands, as riftd has it', () => {
  it.each(columns)('$name', ({ task, column, wait }) => {
    expect(partOfTask(task)).toMatchObject({ column, wait });
  });
});

describe('two parts of a work that different devices know', () => {
  it.each<[string, WorkStand, WorkStand, WorkStand]>([
    [
      'it goes on with what waits for room',
      { column: 'you', wait: 'test', ready: '打开首页', done: 2 },
      { column: 'now', waiting: 1 },
      { column: 'now', waiting: 1, done: 2 },
    ],
    [
      'what the user has to see to comes first',
      { column: 'now', doing: 1 },
      { column: 'you', wait: 'major', todo_ids: ['x'] },
      { column: 'you', wait: 'major', todo_ids: ['x'], doing: 1 },
    ],
    [
      'of both the more urgent',
      { column: 'you', wait: 'stopped', task_ids: ['a'] },
      { column: 'you', wait: 'ask', task_ids: ['b'] },
      { column: 'you', wait: 'ask', task_ids: ['a', 'b'] },
    ],
  ])('%s', (_, a, b, both) => {
    expect(joined(a, b)).toEqual(both);
  });
});

describe('what a device says of its works', () => {
  it('has them read again, also after the connection was gone', () => {
    const got: Notice[] = [];
    const cursor = new EventCursor((n) => got.push(n));
    cursor.feed('event: works\ndata: {}\n\n');
    expect(got).toEqual([{ kind: 'works' }]);
    const once = reduce(initialState, {
      type: 'notice',
      notice: { kind: 'works', device: 'd1' },
    });
    expect(once.works).toEqual({ d1: 1 });
    const back = reduce(once, {
      type: 'notice',
      notice: { kind: 'synced', device: 'd1', task_ids: [] },
    });
    expect(back.works).toEqual({ d1: 2 });
  });

  it('has a place of its own in the conversation of the boss', () => {
    const made = JSON.parse(
      readFileSync(
        new URL('../../shared/examples/works/event-made.json', import.meta.url),
        'utf8',
      ),
    ) as Event;
    expect(conversation([made])).toEqual([
      { kind: 'work', key: '42', note: made.work },
    ]);
  });

  it('asks for them and changes them by these routes', () => {
    expect(routes.works('d1', true)).toEqual({
      method: 'GET',
      path: '/v1/devices/d1/v1/works?archived=1',
    });
    expect(routes.changeWork('', 'w_1', { version: 2, title: 'x' })).toEqual({
      method: 'PATCH',
      path: '/v1/works/w_1',
      body: { version: 2, title: 'x' },
    });
    expect(routes.endWork('', 'w_1', 2).body).toEqual({ version: 2 });
    expect(routes.archiveWork('', 'w_1', 2).body).toEqual({ version: 2 });
    expect(routes.archiveWork('', 'w_1', 2, true)).toEqual({
      method: 'POST',
      path: '/v1/works/w_1/archive',
      body: { version: 2, confirm: true },
    });
    expect(routes.letOthers('d1', 't_1').path).toBe(
      '/v1/devices/d1/v1/tasks/t_1/let-others',
    );
  });
});

describe('what a boss does with works', () => {
  const call = (seq: number, tool: string, input: object, result: string) =>
    [
      { type: 'tool_call', seq, tool, input, tool_use_id: `u${seq}` },
      {
        type: 'tool_result',
        seq: seq + 1,
        tool_use_id: `u${seq}`,
        text: result,
      },
    ] as unknown as Event[];

  it('is told in words, and what it gives away there as anywhere', () => {
    const made = conversation([
      ...call(1, startInWorkTool, {}, '已派出：t_0a1b「会员页」。'),
      { type: 'turn_done', seq: 3 } as Event,
    ]);
    expect(made.at(-1)).toMatchObject({ kind: 'handed', ids: ['t_0a1b'] });
    for (const t of [makeWorkTool, startInWorkTool, 'mcp__rift__change_work'])
      expect(hubToolLabel(t)).toMatch(/工作/);
    expect(
      hubDetail(makeWorkTool, {
        title: '会员能买年付',
        goal: '能买一年',
        projects: [
          { project: 'web-app', how: 'copy' },
          { project: '设计文档', how: 'look' },
        ],
      }),
    ).toBe('会员能买年付\n\n能买一年\n\n要改：web-app\n\n只看：设计文档');
  });

  it('shows of what waits only what it asks for', () => {
    const text =
      '账单页加年付\n\n## 这件事在工作「会员能买年付」里\n- 要做成：x';
    const from = [{ task_id: 't_talk1', title: '小北' }] as MessageFrom[];
    expect(waitingText({ text, from })).toBe('账单页加年付');
    // What the user wrote is theirs.
    expect(waitingText({ text })).toBe(text);
    // So is any other part of what another task wrote.
    const parts = '账单页加年付\n\n## 要求\n别动旧的价格';
    expect(waitingText({ text: parts, from })).toBe(parts);
    expect(
      waitingText({
        text: `${parts}\n\n## 这件事在工作「会员能买年付」里\n- 要做成：x`,
        from,
      }),
    ).toBe(parts);
  });
});
