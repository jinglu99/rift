import { describe, expect, it } from 'vitest';
import { PanelWindows } from './panelwindows';

function setup() {
  const made: { key: string; log: unknown[]; closed: () => void }[] = [];
  const lists: string[][] = [];
  const w = new PanelWindows(
    (key) => {
      const m = { key, log: [] as unknown[], closed: () => {} };
      made.push(m);
      return {
        show: () => void m.log.push('show'),
        close: () => m.closed(),
        send: (c) => void m.log.push(c),
        onClosed: (f) => void (m.closed = f),
      };
    },
    (keys) => void lists.push(keys),
  );
  return { w, made, lists };
}

describe('PanelWindows', () => {
  it('opens one window per task and brings it back to the front after that', () => {
    const { w, made, lists } = setup();
    w.show('a', null);
    w.show('b', null);
    w.show('a', null);
    expect(made.map((m) => m.key)).toEqual(['a', 'b']);
    expect(made[0].log).toEqual(['show']);
    expect(lists).toEqual([['a'], ['a', 'b']]);
  });

  it('keeps what it is told until it is ready, once', () => {
    const { w, made } = setup();
    w.show('a', 1);
    w.show('a', 2);
    expect(made[0].log).toEqual(['show']);
    expect(w.ready('a')).toEqual([1, 2]);
    expect(w.ready('a')).toEqual([]);
    w.show('a', 3);
    expect(made[0].log).toEqual(['show', 'show', 3]);
  });

  it('forgets a closed window, whoever closed it', () => {
    const { w, made, lists } = setup();
    w.show('a', 1);
    w.show('b', null);
    made[0].closed();
    w.close('b');
    w.close('nobody');
    expect(lists.slice(2)).toEqual([['b'], []]);
    expect(w.ready('a')).toEqual([]);
    w.show('a', null);
    expect(w.ready('a')).toEqual([]);
    w.closeAll();
    expect(w.keys()).toEqual([]);
  });
});
