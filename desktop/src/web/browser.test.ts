import { describe, expect, it, vi } from 'vitest';
import { browserNotifier, type NotificationCtor } from './browser';

function fakeN(permission: string, answer = 'granted') {
  const made: {
    title: string;
    o: unknown;
    n: { onclick: (() => void) | null; close: () => void };
  }[] = [];
  const N = class {
    static permission = permission;
    static requestPermission = vi.fn(async () => {
      N.permission = answer;
      return answer;
    });
    onclick: (() => void) | null = null;
    close = vi.fn();
    constructor(title: string, o: unknown) {
      made.push({ title, o, n: this });
    }
  };
  return {
    N: N as unknown as NotificationCtor & {
      requestPermission: ReturnType<typeof vi.fn>;
    },
    made,
  };
}

const note = { key: 'd1/t1', title: '完成', body: '任务完成了' };
const flush = () => new Promise((r) => setTimeout(r, 0));

describe('browserNotifier', () => {
  it('shows when allowed and opens the task on click', () => {
    const { N, made } = fakeN('granted');
    const focus = vi.fn();
    const click = vi.fn();
    browserNotifier(N, focus)(note, click);
    expect(made[0]).toMatchObject({
      title: '完成',
      o: { body: '任务完成了', tag: 'd1/t1' },
    });
    made[0].n.onclick!();
    expect(focus).toHaveBeenCalled();
    expect(click).toHaveBeenCalled();
  });

  it.each(['denied', 'default'])(
    'asks once, even when the answer is %s',
    async (answer) => {
      const { N, made } = fakeN('default', answer);
      const notify = browserNotifier(N, () => {});
      notify(note, () => {});
      await flush();
      notify(note, () => {});
      await flush();
      expect(N.requestPermission).toHaveBeenCalledTimes(1);
      expect(made).toHaveLength(0);
    },
  );

  it('shows the first notification once allowed', async () => {
    const { N, made } = fakeN('default', 'granted');
    browserNotifier(N, () => {})(note, () => {});
    await flush();
    expect(made).toHaveLength(1);
  });

  it('does nothing without the Notification API', () => {
    expect(() =>
      browserNotifier(undefined, () => {})(note, () => {}),
    ).not.toThrow();
  });
});
