import { readFileSync } from 'node:fs';
import type { ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { DeviceTask } from '../../shared/state';
import type { Todo, Work, WorkList } from '../../shared/types';
import { type HereWork, worksHere } from '../../shared/workview';
import { OtherTasks } from './Bosses';
import {
  HeldDock,
  SideWorks,
  WaitsForFolder,
  workCall,
  WorkMade,
  workMenu,
  WorkPanel,
  Works,
} from './Works';

const { works: listed } = JSON.parse(
  readFileSync(
    new URL('../../shared/examples/works/list.json', import.meta.url),
    'utf8',
  ),
) as WorkList;
const [member, logo] = listed;

const at = '2027-01-01T08:00:00Z';
const task = (id: string, of: Partial<DeviceTask> = {}) =>
  ({
    id,
    key: id,
    device: '',
    title: id,
    status: 'idle',
    updated_at: at,
    last_error: '',
    ...of,
  }) as DeviceTask;
const todo = (id: string, of: Partial<Todo>) =>
  ({ id, title: id, column: 'now', updated_at: at, ...of }) as Todo;
const tasks = [
  task('t_talk1'),
  task('t_talk2'),
  task('t_web1', { status: 'running' }),
  task('t_shop1', { status: 'running' }),
  task('t_web2'),
  task('t_look1'),
  task('t_r1'),
  task('t_r2'),
];
const boards = {
  '': {
    todos: [
      todo('todo_web1', { task_id: 't_web1', title: '会员页加上年付价格' }),
      todo('todo_shop1', { task_id: 't_shop1' }),
      todo('todo_web2', { task_id: 't_web2', shows: 'next' }),
      todo('todo_look1', { task_id: 't_look1', shows: 'finished' }),
      todo('todo_mail1', { column: 'next' }),
      todo('todo_r1', { task_id: 't_r1', shows: 'finished' }),
      todo('todo_r2', {
        task_id: 't_r2',
        column: 'you',
        wait: 'test',
        ready: '1. 打开首页\n2. 换成深色',
      }),
    ],
  },
};
const here = (works: Work[] = [member, logo], live = true) =>
  worksHere({ seen: { '': { list: { works }, live } }, boards, tasks });
const online = () => true;

const draw = (el: ReactNode, works: HereWork[] = here(), off = false) =>
  renderToStaticMarkup(
    <OtherTasks.Provider
      value={{
        find: (_, id) => tasks.find((t) => t.id === id),
        deviceName: () => '书房 Mac',
        online,
        open: () => {},
      }}
    >
      <Works.Provider
        value={{
          works,
          bossOf: () => ({ name: '小北', off }),
          keeps: () => false,
          open: () => {},
          review: () => {},
          end: async () => null,
          letOthers: async () => null,
          archive: () => {},
        }}
      >
        {el}
      </Works.Provider>
    </OtherTasks.Provider>,
  );
const text = (html: string) =>
  html
    .replace(/<[^>]*>/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();

const side = (works: HereWork[], selected: string | null, notes?: string[]) =>
  draw(
    <SideWorks
      works={works}
      notes={notes ?? []}
      several={false}
      selected={selected}
      now={new Date(at)}
      online={online}
      unread={() => 0}
      unseen={() => false}
      editing={null}
      expanded={new Set()}
      onExpand={() => {}}
      onSelect={() => {}}
      onMenu={() => {}}
      onTaskMenu={() => {}}
      onRename={() => {}}
      onEdited={() => {}}
    />,
    works,
  );
const panel = (w: HereWork, off = false) =>
  draw(<WorkPanel w={w} onWrite={() => {}} onLeave={() => {}} />, [w], off);

describe('works in the sidebar', () => {
  it('are not there without one, and show tasks only of the one on screen', () => {
    expect(side([], null)).toBe('');
    expect(text(side(here(), null))).not.toContain('会员页加上年付价格');
    const open = text(side(here(), 't_talk1'));
    expect(open).toContain('会员页加上年付价格 web-app');
    expect(open).toContain('查看更多，还有 2 件');
    // Also while one of its tasks is what is on screen.
    expect(text(side(here(), 't_web1'))).toContain('会员页加上年付价格');
  });

  it('say what cannot be read, also with none to show', () => {
    expect(text(side([], null, ['读不出来']))).toBe('工作 读不出来');
  });
});

describe('the page beside the conversation of a work', () => {
  const [w, ready] = here();

  it('has the tasks, the projects and what was settled', () => {
    const said = text(panel(w));
    expect(said).toContain('2 个任务在做');
    expect(said).toContain('web-app 1 个任务在改，1 个在等');
    expect(said).toContain('设计文档 只看');
    expect(said).toContain('先合 shop-api，再合 web-app');
    expect(said).not.toContain('没问题');
  });

  it('has all steps of how to try it, with the buttons below them', () => {
    const html = panel(ready);
    expect(text(html)).toContain('一共 2 步 打开首页 换成深色');
    expect(html.indexOf('wk-foot')).toBeGreaterThan(0);
    expect(text(html)).toContain('没问题 还有问题');
    expect(workCall(ready, online)?.text).toBe('可以试了');
    expect(workCall(w, online)).toBeNull();
  });

  it('has nothing to do about one that is away or whose boss is given up', () => {
    const [away] = here([logo], false);
    expect(panel(away)).not.toContain('没问题');
    expect(text(panel(away))).toContain('离线了，这是它离线前的样子');
    expect(text(panel(ready, true))).toContain('小北停用了，这个工作只能看');
    expect(panel(ready, true)).not.toContain('没问题');
  });
});

describe('what else says something of a work', () => {
  it('is a card in the conversation of the boss, or a line once it is gone', () => {
    const made = (works: HereWork[]) =>
      text(
        draw(
          <WorkMade
            k="1"
            n={{ id: member.id, title: member.title, did: 'made' }}
            device=""
          />,
          works,
        ),
      );
    expect(made(here())).toContain('打开这个工作');
    expect(made(here())).toContain('单独改 worktree');
    expect(made(here())).toContain('只看 软链');
    // There is nothing to change about it yet.
    expect(made(here())).not.toContain('改一下');
    expect(made([])).toContain('上的 Rift 要更新，才能看这个工作');
  });

  it('leads to the conversation, but not from there', () => {
    const line = (here?: string) =>
      text(
        draw(
          <WorkMade
            k="1"
            n={{
              id: 'w_gone',
              title: '退款页',
              did: 'archived',
              talk_id: 't_talk1',
            }}
            device=""
            here={here}
          />,
        ),
      );
    expect(line('t_boss')).toContain('看对话');
    expect(line('t_talk1')).toBe('工作「退款页」归档了');
  });

  it('lets others go first only where some wait', () => {
    const holds = { work_id: member.id, place: 'web-app', halfway: true };
    const dock = (waiting?: number) =>
      draw(
        <HeldDock
          tasks={[task('t_web1', { holds: { ...holds, waiting } })]}
          disabled={false}
        />,
      );
    expect(text(dock(2))).toContain('后面有 2 个任务等它');
    expect(dock()).toBe('');
  });

  it('says what a message waits for', () => {
    const waits_for = {
      work_id: member.id,
      place: 'web-app',
      task_id: 't_web1',
      title: '会员页',
      halfway: true,
    };
    const said = text(draw(<WaitsForFolder task={task('x', { waits_for })} />));
    expect(said).toContain('「会员页」停在半路');
    expect(said).toContain('去看看');
    expect(draw(<WaitsForFolder task={task('x')} />)).toBe('');
  });

  it('offers nothing in a menu that cannot be done', () => {
    const [w] = here();
    const labels = (w: HereWork) =>
      workMenu(w, { onRename: () => {}, onArchive: () => {} }).flatMap((m) =>
        'label' in m ? [`${m.label}${m.disabled ? '（不能）' : ''}`] : [],
      );
    expect(labels(w)).toEqual(['重命名', '归档…', '复制文件夹路径']);
    expect(labels({ ...w, away: true })).toEqual([
      '重命名（不能）',
      '归档…（不能）',
      '复制文件夹路径',
    ]);
    expect(labels({ ...w, archived_at: at })).toEqual(['复制文件夹路径']);
  });
});
