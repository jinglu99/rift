import { useState } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { choiceKey, loadChoice, type Room, withBoss } from './state';
import { useOpenBeside, usePanels } from './usePanels';

afterEach(() => vi.unstubAllGlobals());

describe('usePanels', () => {
  // What a task page builds from the update function (its link loader) must survive every new event.
  it('returns the same update function on every render', () => {
    vi.stubGlobal('window', {
      localStorage: { getItem: () => null, setItem: () => {} },
    });
    const seen: unknown[] = [];
    function Probe() {
      const [n, setN] = useState(0);
      seen.push(usePanels('d1', 't1')[1]);
      if (n < 2) setN(n + 1);
      return null;
    }
    renderToStaticMarkup(<Probe />);
    expect(seen).toHaveLength(3);
    expect(new Set(seen).size).toBe(1);
  });
});

describe('the panels beside a boss', () => {
  const store = () => {
    const kept: Record<string, string> = {};
    return {
      kept,
      getItem: (k: string) => kept[k] ?? null,
      setItem: (k: string, v: string) => void (kept[k] = v),
    };
  };
  // Draws once more after each thing done, as a click would.
  const run = (
    s: ReturnType<typeof store>,
    steps: {
      of?: string;
      on?: string;
      room: Room;
      does?: 'choose' | 'open' | 'shut';
    }[],
  ) => {
    vi.stubGlobal('window', { localStorage: s });
    const seen: boolean[] = [];
    function Probe() {
      const [n, setN] = useState(0);
      const step = steps[Math.floor(n / 2)] ?? steps[steps.length - 1];
      const b = useOpenBeside(step.of ?? 'work', step.on ?? 'b', step.room);
      if (n < steps.length * 2) {
        if (n % 2 === 0) {
          if (step.does === 'choose') b.choose();
          else if (step.does) b.show(step.does === 'open');
        } else seen.push(b.open);
        setN(n + 1);
      }
      return null;
    }
    renderToStaticMarkup(<Probe />);
    return seen;
  };

  it('show where they take nothing from the conversation, until the user says', () => {
    const s = store();
    expect(
      run(s, [{ room: 'wide' }, { room: 'some' }, { room: 'none' }]),
    ).toEqual([true, false, false]);
    expect(run(s, [{ room: 'wide', does: 'choose' }])).toEqual([false]);
    // Kept for windows as wide, and nothing else.
    expect(run(s, [{ room: 'wide' }, { room: 'some' }])).toEqual([
      false,
      false,
    ]);
    expect(run(s, [{ room: 'some', does: 'choose' }])).toEqual([true]);
    expect(run(s, [{ room: 'wide' }, { room: 'some' }])).toEqual([false, true]);
  });

  it('are the same in a talk, and of another boss their own', () => {
    const s = store();
    run(s, [{ room: 'wide', does: 'choose' }]);
    expect(run(s, [{ room: 'wide', on: 'talk' }])).toEqual([false]);
    expect(run(s, [{ room: 'wide', of: 'home' }])).toEqual([true]);
  });

  it('do not stay over the next conversation, and are no choice there', () => {
    const s = store();
    expect(
      run(s, [
        { room: 'none', on: 'b', does: 'choose' },
        { room: 'none', on: 'talk' },
      ]),
    ).toEqual([true, false]);
    expect(s.kept).toEqual({});
  });

  it('open for something to look up without that being a choice', () => {
    const s = store();
    expect(run(s, [{ room: 'some', does: 'open' }])).toEqual([true]);
    expect(run(s, [{ room: 'some' }])).toEqual([false]);
  });

  it('cope with what cannot be read', () => {
    const s = store();
    s.kept[choiceKey('work')] = '{"wide":"no","none":true';
    expect(run(s, [{ room: 'wide' }])).toEqual([true]);
    s.kept[choiceKey('work')] = '{"wide":"no","none":true,"some":true}';
    expect(loadChoice(s, 'work')).toEqual({ some: true });
  });

  it('have the page of the boss first, also with tabs from before', () => {
    const was = { open: false, tabs: ['files' as const], active: null };
    expect(withBoss(was)).toEqual({
      open: false,
      tabs: ['boss', 'files'],
      active: 'boss',
    });
    expect(withBoss(withBoss({ ...was, active: 'files' }))).toMatchObject({
      tabs: ['boss', 'files'],
      active: 'files',
    });
  });
});
