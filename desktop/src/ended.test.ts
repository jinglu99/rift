import { describe, expect, it } from 'vitest';
import {
  actsOf,
  changeFor,
  columnsOf,
  endActOf,
  noteOf,
  type Thing,
} from '../../shared/board';
import { endedSince, inPlace, isEnded, withEnded } from '../../shared/ended';

const now = new Date('2026-12-30T12:00:00Z');
const at = (hours: number) =>
  new Date(now.getTime() - hours * 3_600_000).toISOString();
const finished = (id: string, hours: number, over: Partial<Thing> = {}) =>
  ({
    id,
    key: id,
    device: '',
    title: id,
    state: 'doing',
    column: 'now',
    shows: 'finished',
    task_id: `t-${id}`,
    created_at: at(9),
    updated_at: at(hours),
    version: 3,
    ...over,
  }) satisfies Thing;
const over = (t: Thing, done_at = at(0)): Thing => ({
  ...t,
  state: 'done',
  column: 'done',
  shows: 'done',
  updated_at: done_at,
  done_at,
  version: t.version + 1,
});
const keys = (list: Thing[]) => list.map((t) => t.key);

describe('what the user ends without a check', () => {
  const [a, b, c] = [finished('a', 1), finished('b', 2), finished('c', 3)];

  it('keeps its place until they leave, and says that nobody checked it', () => {
    const ended = withEnded({}, b, over(b));
    const cols = columnsOf(inPlace([a, over(b), c], ended));
    expect([keys(cols.finished), keys(cols.done)]).toEqual([
      ['a', 'b', 'c'],
      [],
    ]);
    const shown = cols.finished[1];
    expect(noteOf(shown, now)).toBe('已结束，没检查过，未必能用');
    // What takes it back is about how it is now.
    expect(endActOf(shown)).toBe('next');
    expect(changeFor(shown, 'next')).toMatchObject({
      version: 4,
      state: 'next',
    });
    // On the way back to the page it is where it belongs.
    const later = columnsOf(inPlace([a, over(b), c], endedSince(ended, ended)));
    expect([keys(later.finished), keys(later.done)]).toEqual([
      ['a', 'c'],
      ['b'],
    ]);
  });

  it('is where it was once that is taken back, though it has just changed', () => {
    const ended = withEnded({}, b, over(b));
    const back = { ...b, updated_at: at(0), version: 5 };
    const { finished } = columnsOf(inPlace([a, back, c], ended));
    expect(keys(finished)).toEqual(['a', 'b', 'c']);
    expect([noteOf(finished[1], now), endActOf(finished[1])]).toEqual([
      '还不能用，检查完叫你',
      'done',
    ]);
    expect(changeFor(finished[1], 'done')).toEqual({
      version: 5,
      state: 'done',
    });
    // At work again, it is nowhere but there.
    const going = { ...back, shows: 'now' } satisfies Thing;
    expect(keys(columnsOf(inPlace([going], ended)).now)).toEqual(['b']);
  });

  it('is not what ended in another way', () => {
    const looked = finished('d', 1, { column: 'you', shows: 'you' });
    expect(withEnded({}, looked, over(looked))).toEqual({});
    const aside = { ...b, state: 'later', column: 'later' } satisfies Thing;
    expect(withEnded({}, b, aside)).toEqual({});
    // Taken back, checked and then said to be fine: there is no longer anything to take back.
    const ended = withEnded({}, b, over(b, at(2)));
    expect(isEnded(ended, over(b, at(2)))).toBe(true);
    expect(isEnded(ended, over(b, at(1)))).toBe(false);
    expect(isEnded(ended, b)).toBe(false);
  });

  it('has a button of its own, and none among what is seldom wanted', () => {
    const { main, more } = actsOf(a);
    expect([main, more].map((l) => l.map((x) => x.act))).toEqual([
      ['open'],
      ['later', 'drop'],
    ]);
  });
});
