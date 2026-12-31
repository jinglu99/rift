import { splitMessage } from '@shared/pasted';
import { labelsOf, type Offer } from '@shared/projectref';
import type { Category, Project } from '@shared/types';
import { router } from 'expo-router';
import {
  act,
  fireEvent,
  renderHook,
  screen,
  within,
} from 'expo-router/testing-library';
import { isValidElement, type ReactNode, useState } from 'react';

import { useMention } from '@/rift/use-mention';
import { dev, task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const project = (path: string, more: Partial<Project> = {}): Project => ({
  path,
  name: path.split('/').pop()!,
  default_name: true,
  init_script: '',
  ...more,
});
const projects: Record<string, Project[]> = {
  nA: [
    project('/code/web-app', { repo: 'example.com/shop/web-app' }),
    project('/code/mall', {
      name: '商城',
      multi_repo: true,
      repos: ['shop-api', 'shop-web', 'admin'].map((name) => ({
        name,
        state: 'ready',
      })),
    }),
  ],
  nB: [project('/home/blog')],
};
const boss = task('b1', 'idle', {
  title: '小北',
  role: 'boss',
  category_id: 'work',
});

async function begin(url = '/task/nA/b1') {
  const work = {
    id: 'work',
    name: '工作',
    ways: { name: '小北' },
    matched: [],
    also: [],
  } as unknown as Category;
  const f = await openApp({
    devices: [
      dev('nA', '书房 Mac', true),
      dev('nB', '客厅电脑', true),
      dev('nOff', '旧电脑', false),
    ],
    url,
    prep: (f) => {
      f.client.projects.mockImplementation((d: string) =>
        Promise.resolve(projects[d] ?? []),
      );
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { ...work, projects: ['/code/web-app', '/code/mall'] },
      ]);
      f.reply('GET', '/v1/devices/nB/v1/categories', [
        { ...work, projects: ['/home/blog'] },
      ]);
    },
  });
  await act(async () => f.emit('nA', { kind: 'task', task: boss }));
  return f;
}

const box = () => screen.getByLabelText(/^(消息|告诉小北的事)$/);
const type = (text: string) => fireEvent.changeText(box(), text);
const list = () => screen.queryByLabelText('引用项目');
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));
const plain = (n: ReactNode): string =>
  Array.isArray(n)
    ? n.map(plain).join('')
    : isValidElement<{ children?: ReactNode }>(n)
      ? plain(n.props.children)
      : typeof n === 'string'
        ? n
        : '';
// written is what the input holds, with tags or without.
const written = () => box().props.value ?? plain(box().props.children);
const rows = () =>
  within(list()!)
    .getAllByRole('button')
    .map((b) => b.props.accessibilityLabel)
    .filter((l: string) => !l.startsWith('从'));
type Fake = Awaited<ReturnType<typeof begin>>;
const sent = (f: Fake) => {
  const [, , req] = (f.client.send as jest.Mock).mock.calls.at(-1);
  return splitMessage(req.text);
};

describe('a "#" in a message to a boss', () => {
  it('has it be about a project, whose name is a tag', async () => {
    const f = await begin();
    await type('看看');
    await type('看看#');
    expect(rows()).toEqual([
      'blog，在客厅电脑上。小北能派过去',
      'web-app，书房 Mac',
      '商城，项目组，3 个，点一下是整组',
    ]);
    await type('看看#web');
    expect(rows()).toEqual([
      'web-app，单独的项目，书房 Mac',
      'shop-web，商城里的，只引用这一个',
    ]);
    await press(/^web-app，/);
    expect(list()).toBeNull();
    expect(written()).toBe('看看「web-app」');
    expect(within(box()).getByText('web-app')).toBeTruthy();
    // It stands in the sentence, not above it.
    expect(screen.queryByLabelText('要发送的引用')).toBeNull();
    await type('看看「web-app」行不行');
    await press('发送');
    const { text, quotes } = sent(f);
    expect(text).toBe('看看「web-app」行不行');
    expect(quotes).toHaveLength(1);
    expect(quotes![0].text).toBe(
      '[web-app] 在「书房 Mac」上\n仓库 example.com/shop/web-app\n路径 /code/web-app',
    );
  });

  it('takes some of a group', async () => {
    const f = await begin();
    await type('#');
    await press('从商城里自选');
    expect(screen.getByText('3 个里选了 3 个')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '加整组' })).toBeOnTheScreen();
    await press('全不选');
    expect(screen.getByRole('button', { name: '先勾一个' })).toBeDisabled();
    await fireEvent.changeText(screen.getByLabelText('在商城里找'), 'ad');
    expect(screen.getAllByRole('checkbox')).toHaveLength(1);
    await fireEvent.press(screen.getByRole('checkbox', { name: 'admin' }));
    await fireEvent.changeText(screen.getByLabelText('在商城里找'), '');
    await fireEvent.press(screen.getByRole('checkbox', { name: 'shop-api' }));
    await press('加这 2 个');
    expect(written()).toBe('「商城 2 个」');
    await type('「商城 2 个」查一下');
    await press('发送');
    expect(sent(f).quotes![0].text).toContain(
      '路径 /code/mall/admin\n路径 /code/mall/shop-api',
    );
  });

  it('goes as one with its name, and never comes from what is typed', async () => {
    const f = await begin();
    await type('看');
    await type('看#');
    await press(/^blog，/);
    // One key takes out all of it.
    await type('看「blog');
    expect(written()).toBe('看');
    await type('看「blog」');
    await press('发送');
    expect(sent(f)).toEqual({ text: '看「blog」', pastes: [] });
  });

  it('opens nothing for a heading, a number or what is pasted', async () => {
    await begin();
    await type('#');
    expect(list()).not.toBeNull();
    await type('# ');
    expect(list()).toBeNull();
    await type('');
    await type('看');
    await type('看#');
    await type('看#1');
    expect(list()).toBeNull();
    await type('看#web-app');
    expect(list()).toBeNull();
    await type('看');
    await type('看#');
    await type('看#没有');
    expect(within(list()!).getByText('没有找到叫「没有」的项目')).toBeTruthy();
    expect(within(list()!).getByText(/「旧电脑」现在离线/)).toBeTruthy();
  });

  it('goes by the keys of a keyboard', async () => {
    const f = await begin();
    const native = () => screen.getAllByTestId('enter-sends').at(-1)!;
    const key = (key: string) =>
      fireEvent(native(), 'key', { nativeEvent: { key } });
    await type('#');
    expect(native().props.takesKeys).toEqual([
      'Escape',
      'ArrowUp',
      'ArrowDown',
    ]);
    await key('ArrowDown');
    await key('ArrowDown');
    await fireEvent(native(), 'enter');
    expect(f.client.send).not.toHaveBeenCalled();
    expect(written()).toBe('「web-app」');
    await type('「web-app」#');
    await key('ArrowUp');
    await fireEvent(box(), 'selectionChange', {
      nativeEvent: { selection: { start: 10, end: 10 } },
    });
    expect(native().props.takesKeys).toContain('ArrowRight');
    await key('ArrowRight');
    expect(screen.getByLabelText('在商城里找')).toBeOnTheScreen();
    await press('关闭弹窗');
    await key('Escape');
    expect(list()).toBeNull();
    expect(native().props.takesKeys).toEqual([]);
  });

  it('is behind the plus as well, and in no other conversation', async () => {
    const f = await begin();
    await press('附件和设置');
    await press(/^引用项目/);
    expect(written()).toBe('#');
    expect(list()).not.toBeNull();
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') });
      router.navigate('/task/nA/t1');
    });
    await type('看');
    await type('看#');
    expect(list()).toBeNull();
    await press('附件和设置');
    expect(screen.queryByRole('button', { name: /^引用项目/ })).toBeNull();
  });

  it('works on the page for something new, where a new agent has none', async () => {
    const f = await begin('/new');
    await fireEvent.press(screen.getByRole('radio', { name: /^小北/ }));
    await type('给');
    await type('给#');
    await press(/^blog，/);
    await type('给「blog」写个说明');
    await press('发给它');
    expect(labelsOf(sent(f).quotes)).toEqual(['blog']);
  });
});

it('shows the names of a sent message as tags that say what they are', async () => {
  const f = await begin();
  const text =
    '查一下「web-app」\n\n<quoted_message by="项目" chat="web-app" kind="project" note="只说明">\n[web-app] 在「书房 Mac」上\n仓库 example.com/shop/web-app\n路径 /code/web-app\n</quoted_message>';
  await act(async () =>
    f.emit('nA', {
      kind: 'event',
      event: {
        task_id: 'b1',
        seq: 1,
        ts: '2026-12-31T08:00:00Z',
        type: 'user_message',
        text,
      },
    } as never),
  );
  expect(screen.queryByText(/quoted_message|「web-app」/)).toBeNull();
  await fireEvent.press(screen.getByRole('button', { name: '项目 web-app' }));
  expect(screen.getByText('/code/web-app')).toBeOnTheScreen();
  expect(screen.getByText('仓库 example.com/shop/web-app')).toBeOnTheScreen();
});

it('puts the cursor behind the name, also when the text comes late', async () => {
  const go = jest.fn();
  const input = { current: { setSelection: go } } as unknown as Parameters<
    typeof useMention
  >[0]['input'];
  const offers: Offer[] = [
    { key: 'k', name: 'blog', label: 'blog', places: [] },
  ];
  const { result } = await renderHook(() => {
    const [text, setText] = useState('看，好');
    const mention = useMention({
      offers,
      labels: text.includes('「') ? ['blog'] : [],
      text,
      setText,
      input,
      onRefer: (o) => o.label,
    });
    return { text, setText, mention };
  });
  await act(async () => {
    result.current.mention.typed('看#，好');
    result.current.setText('看#，好');
  });
  await act(async () => result.current.mention.refer(offers[0]));
  expect(result.current.text).toBe('看「blog」，好');
  expect(go.mock.calls).toEqual([[7, 7]]);
  // The text took it along to somewhere else.
  await act(async () => result.current.mention.moved(9));
  await act(async () => result.current.mention.moved(7));
  expect(go.mock.calls).toEqual([
    [7, 7],
    [7, 7],
  ]);
  // Later on it is the user who moves it.
  await act(async () => jest.advanceTimersByTime(600));
  await act(async () => result.current.mention.moved(9));
  expect(go).toHaveBeenCalledTimes(2);
  // So is a name that went as one.
  await act(async () => {
    expect(result.current.mention.typed('看「blog，好')).toBe(true);
  });
  expect(result.current.text).toBe('看，好');
  expect(go).toHaveBeenLastCalledWith(1, 1);
});
