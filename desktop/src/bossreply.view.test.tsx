import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { conversation, type DeviceTask } from '../../shared/state';
import { turnEnds, turnTimes } from '../../shared/turns';
import type { Event, MessageFrom } from '../../shared/types';
import { FromBody, OtherTasks } from './Bosses';
import { Blocks } from './TaskView';
import { aTask } from './testtask';

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}) =>
  ({
    task_id: 'b1',
    seq: ++seq,
    ts: '2026-12-29T08:00:00Z',
    type,
    ...over,
  }) as Event;
const done = (task_id: string, title: string): MessageFrom => ({
  task_id,
  title,
  kind: 'done',
});
const none = () => {};
const tasks: Record<string, DeviceTask> = {
  t_a1: { ...aTask({ id: 't_a1', title: '登录' }), device: '', key: 't_a1' },
};
const draw = (el: React.ReactNode) =>
  renderToStaticMarkup(
    <OtherTasks.Provider
      value={{
        find: (_, id) => tasks[id],
        deviceName: () => '',
        online: () => true,
        open: none,
      }}
    >
      {el}
    </OtherTasks.Provider>,
  );
const show = (events: Event[], boss = true) => {
  const items = conversation(events);
  const ends = turnEnds(items, turnTimes(events).ended);
  return draw(
    <Blocks
      items={items}
      workdir="/w"
      device=""
      onOpen={none}
      onStep={none}
      ends={ends}
      boss={boss ? { name: '小北' } : undefined}
      quoting={{
        has: () => true,
        loading: null,
        turn: none,
        block: none,
        open: none,
      }}
    />,
  );
};
const count = (html: string, what: string) => html.split(what).length - 1;

const TWO =
  '都有结果了。\n\n## [登录修好了](rift-task:t_a1)\n好了\n\n## [短信换好了](rift-task:t_gone)\n换了';
const reply = (text: string, from?: MessageFrom[]) => {
  seq = 0;
  return [
    ev('user_message', { text: '怎么样', ...(from ? { from } : {}) }),
    ev('assistant_text', { text }),
    ev('turn_done'),
  ];
};

describe('what a boss says', () => {
  it('has a bubble for each thing, one way to quote each, and the way to its task', () => {
    const out = show(reply(TWO));
    expect(out.match(/class="bubble( md)?"/g)).toHaveLength(3);
    expect(out).toContain('<h3>登录修好了</h3>');
    expect(count(out, 'aria-label="引用这一件"')).toBe(2);
    // The other one is not there.
    expect(count(out, 'aria-label="打开任务「')).toBe(1);
    expect(out).toContain('aria-label="打开任务「登录」"');
    expect(out).not.toContain('rift-task');
    expect(out).toContain('引用全部');
    // Where it is and how far it was read goes by the whole reply.
    expect(count(out, 'data-key="2"')).toBe(1);
    expect(count(out, 'reply-who')).toBe(1);
  });

  it('is one bubble when it is about one thing, with the way to it by the time', () => {
    const out = show(reply('登录修好了。', [done('t_a1', '登录')]));
    expect(out.match(/class="bubble( md)?"/g)).toHaveLength(1);
    expect(out).not.toContain('引用全部');
    expect(out).toContain('aria-label="引用这次回复"');
    const foot = out.slice(out.indexOf('turn-end'));
    expect(foot).toContain('aria-label="打开任务「登录」"');
  });

  it('leads nowhere without a task', () => {
    expect(show(reply('好的。'))).not.toContain('打开任务');
    expect(show(reply('好的。', [done('t_gone', '短信')]))).not.toContain(
      '打开任务',
    );
  });

  it('leaves every other agent as it was', () => {
    const out = show(reply(TWO), false);
    expect(out).not.toContain('bubble');
    expect(out).not.toContain('reply-who');
    expect(out).toContain('<div class="say md" data-key="2">');
  });
});

describe('what the user had asked for', () => {
  const words = (seq: number, text: string) => ({
    seq,
    ts: '2026-12-29T01:12:00Z',
    text,
  });
  const told = (text: string, asked?: Event['asked']) => {
    seq = 0;
    return show([
      ev('user_message', {
        text: 'x',
        from: [done('t_a1', '登录'), done('t_gone', '短信')],
        asked,
      }),
      ev('assistant_text', { text }),
      ev('turn_done'),
    ]);
  };

  it('stands at the top of the bubble of each thing', () => {
    const out = told(TWO, [
      { task_id: 't_a1', words: [words(1, '登录页打开是白的')] },
      {
        task_id: 't_gone',
        words: [words(2, '短信换一家'), words(3, '要便宜的')],
      },
    ]);
    const [, first, second] = out.split('<section class="bubble"');
    expect(first).toContain('登录页打开是白的');
    expect(first.indexOf('登录页打开是白的')).toBeLessThan(
      first.indexOf('<h3>'),
    );
    expect(first).toContain('title="看原来的消息"');
    expect(second).toContain('短信换一家');
    expect(second).toContain('后来又补充 1 句');
    expect(second).not.toContain('要便宜的');
    expect(count(out, 'class="asked"')).toBe(2);
    // How far it was read still goes by the whole reply.
    expect(count(out, 'data-key="2"')).toBe(1);
    expect(count(out, 'aria-label="引用这一件"')).toBe(2);
  });

  it('is not there when nobody knows, as with a riftd from before', () => {
    expect(told(TWO)).not.toContain('class="asked"');
    expect(told('好了')).not.toContain('class="asked"');
  });

  it('shows nothing of the note that work was given away', () => {
    seq = 0;
    const events = [
      ev('user_message', { text: '查白屏' }),
      ev('asked', {
        asked: [{ task_id: 't_a1', words: [words(1, '查白屏')] }],
      }),
      ev('assistant_text', { text: '派出去了' }),
      ev('turn_done'),
    ];
    expect(count(show(events), '查白屏')).toBe(1);
  });
});

describe('the line about results', () => {
  const text =
    '【来自 Rift，不是用户说的】你派出的任务有结果了。\n\n## 「登录」（t_a1）这一轮做完了\n改好了三处\n\n## 「短信」（t_gone）这一轮做完了\n换了';
  it('lists each task, with the way to those that are there', () => {
    const from = [done('t_a1', '登录'), done('t_gone', '短信')];
    const out = draw(<FromBody from={from} text={text} device="" />);
    expect(count(out, 'class="report-n"')).toBe(2);
    expect(count(out, 'aria-label="打开任务「')).toBe(1);
    expect(out).not.toContain('改好了三处');
  });
  it('has at once what a single one said', () => {
    const one = text.slice(0, text.indexOf('\n\n## 「短信」'));
    const out = draw(
      <FromBody from={[done('t_a1', '登录')]} text={one} device="" />,
    );
    expect(out).toContain('改好了三处');
    expect(out).toContain('打开「登录」');
    expect(out).not.toContain('<h2>');
  });
});
