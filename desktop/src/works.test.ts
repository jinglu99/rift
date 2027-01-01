import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import type { Notice } from '../../shared/notice';
import { routes } from '../../shared/routes';
import { EventCursor } from '../../shared/sse';
import { conversation, initialState, reduce } from '../../shared/state';
import type { Event, WorkStand } from '../../shared/types';
import { standOf, type WorkPart } from '../../shared/works';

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
        new URL(
          '../../shared/examples/works/event-made.json',
          import.meta.url,
        ),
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
