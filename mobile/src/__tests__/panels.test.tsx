import type { Socket } from '@shared/terminal';
import type { Event, FileContent, Task } from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { BackHandler } from 'react-native';

import { withCtrl } from '@/components/terminal-view';
import { RiftError } from '@/rift/client';
import { fakeAppState } from '@/test-utils/app-state';
import { dev, task } from '@/test-utils/fixtures';
import { openInW, wait } from '@/test-utils/open-app';
import { phone, resize, tablet } from '@/test-utils/pages';

const mockCopied = jest.fn();
jest.mock('expo-clipboard', () => ({
  setStringAsync: async (t: string) => void mockCopied(t),
  getStringAsync: async () => 'ls\n',
}));

let seq = 0;
let gone: (() => boolean)[] = [];
beforeEach(() => {
  seq = 0;
  gone = [];
  mockCopied.mockReset();
  jest.useFakeTimers();
  jest.spyOn(BackHandler, 'addEventListener').mockImplementation((_, fn) => {
    gone.push(fn as () => boolean);
    return { remove: () => (gone = gone.filter((g) => g !== fn)) };
  });
});
afterEach(() => {
  jest.useRealTimers();
  jest.restoreAllMocks();
});
const back = () => act(async () => void gone.at(-1)?.());

const ev = (over: Partial<Event>): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type: 'status',
  ...over,
});
const open = async (
  events: Event[] = [],
  over: Partial<Task> = {},
  size: readonly [number, number] = phone,
) => {
  const f = await openInW({
    devices: [dev('nA', 'mbp', true)],
    url: '/task/nA/t1',
    size,
    prep: (f) => f.history('nA', 't1', events),
  });
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle', over) }),
  );
  return f;
};
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByLabelText(name));
const button = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));
const tool = async (name: string | RegExp) => {
  await press('更多操作');
  await button(name);
};
const on = '/v1/devices/nA/v1/tasks/t1';

const edit = (path: string, old: string, now: string): Event[] => {
  const id = `e${seq}`;
  return [
    ev({
      type: 'tool_call',
      tool: 'Edit',
      tool_use_id: id,
      input: { file_path: `/w/${path}`, old_string: old, new_string: now },
    }),
    ev({ type: 'tool_result', tool_use_id: id, text: 'ok' }),
  ];
};

describe('what was changed', () => {
  it('lists the files with their edits, and opens one', async () => {
    const f = await open([
      ...edit('src/a.ts', 'let a', 'const a'),
      ...edit('b.go', 'x', 'y\nz'),
    ]);
    f.client.readFile.mockResolvedValue({
      path: 'src/a.ts',
      size: 9,
      kind: 'text',
      text: 'const a = 1\n',
    });
    await tool('看改动');
    expect(screen.getByText('2 个文件，+3 −2')).toBeOnTheScreen();
    await button('src/a.ts，加 1 行，减 1 行');
    const diff = within(screen.getByLabelText('src/a.ts 的差异'));
    expect(diff.getByText('− let a')).toBeOnTheScreen();
    expect(diff.getByText('+ const a')).toBeOnTheScreen();
    await button('打开这个文件');
    expect(screen.getByText('const a = 1')).toBeOnTheScreen();
    expect(f.client.readFile).toHaveBeenCalledWith('nA', 't1', 'src/a.ts');
  });

  it('shows them side by side when asked to', async () => {
    await open(edit('a.ts', 'same\nold', 'same\nnew'));
    await tool('看改动');
    await button(/^a.ts/);
    expect(screen.getAllByText(/same/)).toHaveLength(1);
    await button('复制改前的');
    expect(mockCopied).toHaveBeenLastCalledWith('same\nold');
    await button('复制改后的');
    expect(mockCopied).toHaveBeenLastCalledWith('same\nnew');
    await button('左右分开');
    // What stays is on both sides.
    expect(screen.getAllByText(/same/)).toHaveLength(2);
    expect(screen.getByText('− old')).toBeOnTheScreen();
    expect(screen.getByText('+ new')).toBeOnTheScreen();
    await button('合在一起');
    expect(screen.getAllByText(/same/)).toHaveLength(1);
  });

  it('draws a long one in parts', async () => {
    await open(
      edit(
        'long.txt',
        '',
        Array.from({ length: 400 }, (_, i) => `n${i}`).join('\n'),
      ),
    );
    await tool('看改动');
    await button(/^long.txt/);
    expect(screen.queryByText('+ n399')).toBeNull();
    await button(/^再显示 \d+ 行$/);
    expect(screen.getByText('+ n399')).toBeOnTheScreen();
  });

  it('loads the whole history for the review when only the latest page is loaded', async () => {
    const edits = edit('src/old.ts', 'a', 'b');
    const filler = Array.from({ length: 100 }, (_, i) =>
      ev({ type: 'user_message', text: `消息 ${i}` }),
    );
    const f = await open([...edits, ...filler]);
    await tool('看改动');
    await wait();
    expect(f.stream('nA')?.earlier).toEqual(['t1@3']);
    expect(screen.getByText('1 个文件，+1 −1')).toBeOnTheScreen();
  });

  it('says when there is nothing', async () => {
    await open([ev({ type: 'user_message', text: '看看' })]);
    await tool('看改动');
    expect(screen.getByText('这个任务还没有改动文件。')).toBeOnTheScreen();
  });
});

const list = (path: string) => `${on}/files?path=${encodeURIComponent(path)}`;
const file = (name: string, size = 10) => ({ name, kind: 'file', size });
const text = (path: string, text: string): FileContent => ({
  path,
  size: text.length,
  kind: 'text',
  text,
});

describe('the files of the project', () => {
  it('are looked through a folder at a time, and back again', async () => {
    const f = await open();
    f.reply('GET', list(''), {
      path: '',
      entries: [
        { name: 'src', kind: 'dir', size: 0 },
        file('a.md', 2048),
        { name: 'link', kind: 'other', size: 0 },
      ],
      truncated: true,
    });
    f.reply('GET', list('src'), {
      path: 'src',
      entries: [file('b.ts')],
      truncated: false,
    });
    f.client.readFile.mockResolvedValue(text('src/b.ts', 'one\ntwo\n'));
    await tool('浏览文件');
    expect(screen.getByText('2 KB')).toBeOnTheScreen();
    expect(screen.getByLabelText('文件 link')).toBeDisabled();
    expect(screen.getByText(/只显示前 3 项/)).toBeOnTheScreen();
    await button('文件夹 src');
    await button('文件 b.ts');
    expect(screen.getByText('two')).toBeOnTheScreen();
    await press('复制全部');
    expect(mockCopied).toHaveBeenCalledWith('one\ntwo\n');
    // Folding the device leaves it open.
    await resize(tablet);
    expect(screen.getByText('two')).toBeOnTheScreen();
    await resize(phone);
    await back();
    expect(screen.getByLabelText('文件 b.ts')).toBeOnTheScreen();
    await press('返回上一层');
    expect(screen.getByLabelText('文件夹 src')).toBeOnTheScreen();
    await back();
    expect(screen.queryByLabelText('文件夹 src')).toBeNull();
    expect(screen.getByLabelText('消息')).toBeOnTheScreen();
  });

  it('say why they cannot be read, and are read again', async () => {
    const f = await open();
    f.reply('GET', list(''), new RiftError(403, '只有设备主人能看文件'));
    await tool('浏览文件');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '读不到这个文件夹：只有设备主人能看文件',
    );
    f.reply('GET', list(''), { path: '', entries: [], truncated: false });
    await button('重试');
    expect(screen.getByText('空文件夹。')).toBeOnTheScreen();
  });

  it('are opened from a reply that names one that is there, at its line', async () => {
    const f = await openInW({
      url: '/task/nA/t1',
      prep: (f) => {
        f.history('nA', 't1', [
          ev({ type: 'assistant_text', text: '见 `src/b.ts:2` 和 src/no.ts' }),
        ]);
        f.reply('GET', list('src'), {
          path: 'src',
          entries: [file('b.ts')],
          truncated: false,
        });
        f.client.readFile.mockResolvedValue(text('src/b.ts', 'one\ntwo\n'));
      },
    });
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    expect(screen.getAllByRole('link')).toHaveLength(1);
    await fireEvent.press(screen.getByRole('link'));
    expect(
      within(screen.getByLabelText('第 2 行')).getByText('two'),
    ).toBeOnTheScreen();
    await press('返回上一层');
    expect(screen.getByLabelText('文件 b.ts')).toBeOnTheScreen();
  });

  it.each<[string, FileContent, RegExp]>([
    ['binary', { path: 'x', size: 2048, kind: 'binary' }, /二进制文件（2 KB）/],
    [
      'too large',
      { path: 'x', size: 3 << 20, kind: 'too_large' },
      /文件太大（3.0 MB）/,
    ],
  ])('are not drawn when %s', async (_, got, says) => {
    const f = await open();
    f.reply('GET', list(''), {
      path: '',
      entries: [file('x')],
      truncated: false,
    });
    f.client.readFile.mockResolvedValue(got);
    await tool('浏览文件');
    await button('文件 x');
    expect(screen.getByText(says)).toBeOnTheScreen();
  });

  it('show Markdown as it looks, or as it is written', async () => {
    const f = await open();
    f.reply('GET', list(''), {
      path: '',
      entries: [file('a.md')],
      truncated: false,
    });
    f.client.readFile.mockResolvedValue(text('a.md', '# 标题\n'));
    await tool('浏览文件');
    await button('文件 a.md');
    expect(screen.getByText('标题')).toBeOnTheScreen();
    await button('看原文');
    expect(screen.getByText('# 标题')).toBeOnTheScreen();
  });
});

describe('asking beside the task', () => {
  const at = `${on}/side-questions`;
  const q = (over = {}) => ({
    id: 'q1',
    question: '为什么这样改',
    answer: '',
    status: 'pending',
    error: '',
    ...over,
  });

  it('shows the answer once it is there, and takes one question at a time', async () => {
    const f = await open();
    f.reply('GET', at, []);
    f.reply('POST', at, q());
    await tool(/^侧边追问/);
    expect(screen.getByLabelText('提问')).toBeDisabled();
    await fireEvent.changeText(screen.getByLabelText('追问'), '为什么这样改');
    f.reply('GET', at, [q()]);
    await press('提问');
    expect(f.client.run).toHaveBeenCalledWith(
      expect.objectContaining({ body: { question: '为什么这样改' } }),
    );
    expect(screen.getByText('思考中')).toBeOnTheScreen();
    await fireEvent.changeText(screen.getByLabelText('追问'), '还有');
    expect(screen.getByLabelText('提问')).toBeDisabled();
    f.reply('GET', at, [q({ status: 'answered', answer: '因为快' })]);
    await wait(1500);
    expect(screen.getByText('因为快')).toBeOnTheScreen();
    expect(screen.getByLabelText('提问')).not.toBeDisabled();
    expect(f.client.send).not.toHaveBeenCalled();
  });

  it('keeps the question when it was refused, and says why one was not answered', async () => {
    const f = await open();
    f.reply('GET', at, [q({ status: 'failed', error: '额度用完了' })]);
    f.reply('POST', at, new RiftError(409, '任务还没有开始'));
    await tool(/^侧边追问/);
    expect(screen.getByText('没有回答：额度用完了')).toBeOnTheScreen();
    await fireEvent.changeText(screen.getByLabelText('追问'), '在吗');
    await press('提问');
    expect(screen.getByRole('alert')).toHaveTextContent('任务还没有开始');
    expect(screen.getByLabelText('追问')).toHaveDisplayValue('在吗');
  });

  it('is not offered for an agent that cannot', async () => {
    await open([], { agent: 'agy' });
    await press('更多操作');
    expect(screen.queryByRole('button', { name: /侧边追问/ })).toBeNull();
  });
});

describe('the terminal', () => {
  type Handlers = Record<string, ((...a: never[]) => void)[]>;
  const setup = async (over: Partial<Task> = {}) => {
    const socks: {
      path: string;
      sent: string[];
      say(ev: string, ...a: unknown[]): Promise<void>;
      closed: boolean;
    }[] = [];
    const page: string[] = [];
    globalThis.pageAsked = (js) => page.push(js);
    const f = await open([], over);
    f.client.connect.mockImplementation((path: string) => {
      const h: Handlers = {};
      const s = {
        path,
        sent: [] as string[],
        closed: false,
        say: (ev: string, ...a: unknown[]) =>
          act(async () => {
            for (const fn of h[ev] ?? []) fn(...(a as never[]));
            jest.advanceTimersByTime(20);
          }),
      };
      socks.push(s);
      return {
        on: (ev: string, fn: never) => void (h[ev] ??= []).push(fn),
        send: (d: Uint8Array | string) =>
          void s.sent.push(
            typeof d === 'string' ? d : new TextDecoder().decode(d),
          ),
        close: () => {
          s.closed = true;
        },
        terminate: () => {},
      } as unknown as Socket;
    });
    await tool('终端');
    const tell = (m: object) =>
      fireEvent(screen.getByTestId('terminal'), 'message', {
        nativeEvent: { data: JSON.stringify(m) },
      });
    await tell({ type: 'loaded' });
    await tell({ type: 'ready', cols: 40, rows: 20 });
    const hello = (o = {}) =>
      socks.at(-1)!.say(
        'message',
        new TextEncoder().encode(
          JSON.stringify({
            type: 'hello',
            session_id: 's1',
            offset: 0,
            ...o,
          }),
        ),
        false,
      );
    return { ...f, socks, page, tell, hello };
  };
  afterEach(() => {
    globalThis.pageAsked = undefined;
  });

  it('draws what the shell says and sends what is typed, also with Ctrl', async () => {
    const { socks, page, tell, hello } = await setup();
    expect(socks[0].path).toBe(`${on}/terminal?cols=40&rows=20`);
    expect(screen.getByText('正在连接…')).toBeOnTheScreen();
    await hello();
    expect(screen.queryByText('正在连接…')).toBeNull();
    await socks[0].say('message', new TextEncoder().encode('$ '), true);
    expect(page.at(-1)).toBe(`window.rift.write("${btoa('$ ')}");true;`);
    await tell({ type: 'input', data: 'l' });
    await button('Tab');
    await button('Ctrl');
    await tell({ type: 'input', data: 'c' });
    await tell({ type: 'input', data: 'c' });
    await button('粘贴');
    await tell({ type: 'size', cols: 80, rows: 10 });
    expect(socks[0].sent).toEqual([
      'l',
      '\t',
      '\u0003',
      'c',
      'ls\n',
      '{"type":"resize","cols":80,"rows":10}',
    ]);
    await tell({ type: 'text', selected: '', all: '$ ls' });
    expect(mockCopied).toHaveBeenCalledWith('$ ls');
  });

  it('goes on where it was after the app was put away', async () => {
    const app = fakeAppState();
    const { socks, hello } = await setup();
    await hello();
    await app.set('background');
    expect(socks[0].closed).toBe(true);
    await app.set('active');
    expect(socks).toHaveLength(2);
    expect(socks[1].path).toContain('session=s1');
    await hello({ session_id: 's2' });
    expect(screen.getByText('终端已重新开始')).toBeOnTheScreen();
  });

  it('says why the device refuses, and that it went on elsewhere', async () => {
    const { socks, hello } = await setup();
    await socks[0].say('unexpected-response', null, {
      statusCode: 403,
      on: (e: string, fn: (b?: Uint8Array) => void) =>
        e === 'data'
          ? fn(
              new TextEncoder().encode(
                '{"error":"这台设备不允许从其他设备打开终端"}',
              ),
            )
          : fn(),
    });
    expect(screen.getByRole('alert')).toHaveTextContent(
      '这台设备不允许从其他设备打开终端',
    );
    await button('重试');
    await hello();
    await socks[1].say('close', 4000);
    expect(screen.getByText('终端在别处打开了')).toBeOnTheScreen();
    await wait(60_000);
    expect(socks).toHaveLength(2);
    await button('在这里继续');
    expect(socks).toHaveLength(3);
  });

  it('leaves the shell running when it is closed, and ends it when asked to', async () => {
    const f = await setup();
    await f.hello();
    await back();
    expect(f.socks[0].closed).toBe(true);
    expect(f.client.run).not.toHaveBeenCalledWith(
      expect.objectContaining({ path: `${on}/terminal/close` }),
    );
    f.reply('POST', `${on}/terminal/close`, {});
    await tool('终端');
    await press('结束终端');
    await button('结束');
    expect(f.client.run).toHaveBeenLastCalledWith(
      expect.objectContaining({ path: `${on}/terminal/close` }),
    );
    expect(screen.queryByTestId('terminal')).toBeNull();
    // The next one is new, not one that was started over.
    await tool('终端');
    await f.tell({ type: 'ready', cols: 40, rows: 20 });
    await f.hello({ session_id: 's2' });
    expect(screen.queryByText('终端已重新开始')).toBeNull();
  });

  it('opens a new one after the shell has ended', async () => {
    const { socks, hello } = await setup();
    await hello();
    await socks[0].say(
      'message',
      new TextEncoder().encode('{"type":"exit","code":1}'),
      false,
    );
    expect(screen.getByText('终端已退出（退出码 1）')).toBeOnTheScreen();
    await button('重新打开');
    await hello({ session_id: 's2' });
    expect(screen.queryByText('终端已重新开始')).toBeNull();
  });

  it('is only for the owner of the task', async () => {
    await open([], { created_by: 'u2', created_by_name: '小陈' });
    await press('更多操作');
    expect(screen.queryByRole('button', { name: '终端' })).toBeNull();
  });
});

it('withCtrl makes control characters of letters only', () => {
  expect(['c', 'D', '[', '1', 'ls'].map(withCtrl)).toEqual([
    '\u0003',
    '\u0004',
    '\u001b',
    '1',
    'ls',
  ]);
});
