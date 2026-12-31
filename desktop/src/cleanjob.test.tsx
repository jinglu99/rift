import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { ownDevices } from '../../shared/bosspage';
import {
  batchOf,
  freedText,
  type JobAt,
  jobAt,
  jobGoing,
  jobResult,
  stepText,
} from '../../shared/cleanjob';
import type { CleanJob, CleanJobItem, Device } from '../../shared/types';
import { BossHead, CleanedLine } from './Bosses';
import { setTold, wasTold } from './cleanjobs';
import { aTask } from './testtask';

const own = ownDevices(
  ['desk', 'box', 'rack'].map(
    (id) =>
      ({
        mine: true,
        online: true,
        kind: 'computer',
        info: { device_id: id, name: id },
      }) as Device,
  ),
  '',
);
const on = (at: string) => own.find((o) => o.at === at)!;
const items = (...states: CleanJobItem['state'][]): CleanJobItem[] =>
  states.map((state, n) => ({
    task_id: `t${n}`,
    title: `事 ${n}`,
    state,
    ...(state === 'cleaned' ? { bytes: 1 << 30 } : {}),
    ...(state === 'left' ? { why: '它又开始做事了' } : {}),
  }));
const job = (
  at: string,
  from: string,
  list: CleanJobItem[],
  over: Partial<CleanJob> = {},
): JobAt => ({
  own: on(at),
  job: {
    id: `${at}-${from}`,
    at: `2026-12-31T${from}:00Z`,
    items: list,
    ...over,
  },
});

describe('what is being cleaned', () => {
  it('counts what was begun together as one, on all devices', () => {
    const old = job('box', '08:00', items('cleaned'), {
      ended: 'done',
      ended_at: '2026-12-31T08:05:00Z',
    });
    const a = job('desk', '10:00', items('cleaned', 'left', 'cleaning'));
    const b = job('rack', '10:00', items('cleaned', 'cleaned'), {
      ended: 'done',
      ended_at: '2026-12-31T10:01:00Z',
    });
    const batch = batchOf([old, a, b]);
    expect(batch.map((j) => j.own.at)).toEqual(['desk', 'rack']);
    expect(jobGoing(batch)).toBe(true);
    expect(jobAt(batch)).toEqual({ at: 5, of: 5 });
    expect(freedText(batch)).toBe('，已经腾出约 3.0 GB');
    expect(jobGoing([old])).toBe(false);
    expect(batchOf([])).toEqual([]);
  });

  it('never says that something was cleaned that was not', () => {
    const said = (ended: CleanJob['ended'], ...s: CleanJobItem['state'][]) =>
      jobResult([job('desk', '10:00', items(...s), { ended })]);
    const done = said('done', 'cleaned', 'left');
    expect(done.title).toBe('清了 1 个，腾出约 1.0 GB。1 个没清，都留着：');
    expect(done.left.map((l) => l.text)).toEqual(['「事 1」：它又开始做事了']);
    expect(said('done', 'left').title).toBe('一个也没清。1 个没清，都留着：');
    expect(said('stopped', 'cleaned', 'untouched', 'untouched').title).toBe(
      '你停下了：清了 1 个，腾出约 1.0 GB。还有 2 个没轮到，都没动。',
    );
    const cut = said('cut', 'cleaned', 'untouched');
    expect(cut.title).toContain('清到一半 Rift 重启了：清了 1 个');
    expect(cut.next).toContain('勾上再点一次“清理”');
    for (const state of ['waiting', 'cleaning', 'left', 'untouched'] as const)
      expect(stepText(items(state)[0]!)).not.toContain('清好');
  });

  it('is told once, and shown beside the boss while it goes on', () => {
    const kept = new Map<string, string>();
    const store = {
      getItem: (k: string) => kept.get(k) ?? null,
      setItem: (k: string, v: string) => void kept.set(k, v),
    };
    const batch = [job('desk', '10:00', items('cleaned'), { ended: 'done' })];
    expect(wasTold(store, batch)).toBe(false);
    setTold(store, batch);
    expect(wasTold(store, batch)).toBe(true);
    expect(wasTold(store, [...batch, job('box', '10:00', items('left'))])).toBe(
      false,
    );

    const head = (cleaning?: { at: number; of: number }) =>
      renderToStaticMarkup(
        <BossHead
          task={{ ...aTask({ role: 'boss' }), key: 'desk/t', device: 'desk' }}
          disabled={false}
          cleaning={cleaning}
          onClean={() => {}}
          onSettings={() => {}}
        />,
      );
    expect(head({ at: 3, of: 12 })).toContain('正在清理');
    expect(head()).not.toContain('正在清理');
  });

  it('leaves a line in the conversation', () => {
    expect(
      renderToStaticMarkup(<CleanedLine text="你清理了 1 个已结束的任务" />),
    ).toContain('你清理了 1 个已结束的任务。');
  });
});
