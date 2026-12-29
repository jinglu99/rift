import type { Category, Project } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';
import { Keyboard, Platform } from 'react-native';

import { blank, FORM } from '@/components/new-task';
import { keep } from '@/rift/kept';
import { dev, task } from '@/test-utils/fixtures';
import { hideKeyboard, showKeyboard } from '@/test-utils/keyboard';
import { openApp } from '@/test-utils/open-app';
import { resize, tablet } from '@/test-utils/pages';

// Android asks it for a photo that was taken while the app was closed.
jest.mock('expo-image-picker', () => ({
  getPendingResultAsync: async () => null,
}));

beforeEach(() => void jest.useFakeTimers());
afterEach(async () => {
  await hideKeyboard();
  jest.restoreAllMocks();
  jest.useRealTimers();
});

const ways = {
  name: '小北',
  style: 'steady',
  talk: '简短',
  batch: '由你判断',
  worker: 'claude-code',
  worker_mode: 'auto',
  hands: 4,
  wishes: [],
} as const;
const work = {
  id: 'work',
  name: '工作',
  projects: [],
  boss_task_id: 'b1',
  home_device_id: 'nA',
  bosses: [{ task_id: 'b1', device_id: 'nA', n: 1, ways }],
  ways,
  avatar: {},
} as unknown as Category;
const rift: Project = {
  path: '/w/rift',
  name: 'Rift',
  default_name: false,
  init_script: 'npm ci',
};

const open = async (p?: {
  size?: Parameters<typeof resize>[0];
  dir?: string;
}) => {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true), dev('nB', 'box', true)],
    url: `/new?device=nA&dir=${encodeURIComponent(p?.dir ?? 'chat:')}`,
    size: p?.size,
    prep: (f) => {
      f.client.projects.mockResolvedValue([rift]);
      f.reply('GET', '/v1/devices/nA/v1/categories', [work]);
      f.reply('GET', '/v1/devices/nA/v1/worktree-options?workdir=%2Fw%2Frift', {
        ok: true,
        default_branch: 'rift/1224',
        current: 'dev',
        has_changes: false,
      });
      f.reply(
        'GET',
        '/v1/devices/nA/v1/commands?agent=claude-code&workdir=%2Fw%2Frift',
        [{ name: 'review', description: '审查改动', argument_hint: '' }],
      );
    },
  });
  await act(async () =>
    f.emit('nA', {
      kind: 'task',
      task: task('b1', 'idle', {
        title: '小北',
        role: 'boss',
        category_id: 'work',
      }),
    }),
  );
  return f;
};

// Also behind a sheet, where a screen reader does not go.
const token = (what: string) =>
  screen.queryByRole('button', {
    name: new RegExp(`^${what}：`),
    includeHiddenElements: true,
  });
const folded = () =>
  screen.queryByRole('button', {
    name: /^选项，/,
    includeHiddenElements: true,
  });
const input = () => screen.getByLabelText(/^(要做的事|告诉小北的事)$/);

it('puts what can be chosen into one line while the keyboard is there', async () => {
  await open();
  expect(token('设备')).toBeOnTheScreen();
  expect(folded()).toBeNull();
  await showKeyboard();
  for (const what of ['设备', '项目', '模型', '权限'])
    expect(token(what)).toBeNull();
  expect(folded()).toHaveProp(
    'accessibilityLabel',
    '选项，设备 mbp，只是聊聊，模型 Claude Code · 默认模型，权限 自动',
  );
  expect(folded()).toHaveProp('accessibilityState', { expanded: false });
  for (const words of ['mbp ·', '只是聊聊 ·', '自动'])
    expect(screen.getByText(words)).toBeOnTheScreen();
  expect(screen.getByText('Claude Code · 默认模型')).toBeOnTheScreen();
  expect(screen.getByRole('button', { name: '开始' })).toBeOnTheScreen();
  await hideKeyboard();
  expect(token('权限')).toBeOnTheScreen();
  expect(folded()).toBeNull();
});

it('does the same on Android, which tells of the keyboard only once it is there', async () => {
  jest.replaceProperty(Platform, 'OS', 'android');
  await open();
  await showKeyboard();
  expect(folded()).toBeOnTheScreen();
  await hideKeyboard();
  expect(folded()).toBeNull();
});

it('opens them again by putting the keyboard away, and keeps what was written and put there', async () => {
  keep(FORM, { ...blank, prompt: '照这个改', pastes: ['一段很长的话'] });
  await open();
  await showKeyboard();
  const away = jest.spyOn(Keyboard, 'dismiss').mockImplementation(() => {});
  await fireEvent.press(folded()!);
  expect(away).toHaveBeenCalledTimes(1);
  await hideKeyboard();
  await fireEvent.press(token('设备')!);
  await fireEvent.press(screen.getByRole('radio', { name: 'box' }));
  await showKeyboard();
  expect(folded()?.props.accessibilityLabel).toMatch(/^选项，设备 box，/);
  expect(input()).toHaveDisplayValue('照这个改');
  expect(screen.getByLabelText(/^查看复制的文本/)).toBeOnTheScreen();
});

it('says all there is to choose in a project', async () => {
  await open({ dir: '/w/rift' });
  await fireEvent.press(token('worktree')!);
  await fireEvent.press(screen.getByRole('switch', { name: '新建 worktree' }));
  await fireEvent.press(screen.getByText('好了'));
  await fireEvent.press(token('权限')!);
  await fireEvent.press(screen.getByRole('switch', { name: '先出计划' }));
  await fireEvent.press(screen.getByLabelText('关闭弹窗'));
  await showKeyboard();
  expect(folded()).toHaveProp(
    'accessibilityLabel',
    '选项，设备 mbp，项目 Rift，模型 Claude Code · 默认模型，权限 自动，先出计划，新 worktree rift/1224，先跑初始化脚本',
  );
  expect(screen.getByText('自动，先出计划')).toBeOnTheScreen();
  expect(screen.getByText(/· 新 worktree$/)).toBeOnTheScreen();
});

it('looks the same for a boss, and changes between them without opening anything', async () => {
  await open();
  await fireEvent.changeText(input(), '登录怎么改');
  await showKeyboard();
  await fireEvent.press(screen.getByRole('radio', { name: '小北，工作' }));
  expect(screen.getByRole('radio', { name: '小北，工作' })).toBeChecked();
  expect(screen.getByText('发到你和小北的主对话里')).toBeOnTheScreen();
  expect(folded()).toBeNull();
  expect(input()).toHaveProp('accessibilityLabel', '告诉小北的事');
  expect(input()).toHaveDisplayValue('登录怎么改');
  await fireEvent.press(screen.getByRole('radio', { name: /^新的 Agent/ }));
  expect(folded()).toBeOnTheScreen();
  expect(input()).toHaveDisplayValue('登录怎么改');
  await hideKeyboard();
  await fireEvent.press(screen.getByRole('radio', { name: '小北，工作' }));
  expect(
    screen.getByText(/^发到你和小北的主对话里，它接着上次的说/),
  ).toBeOnTheScreen();
});

it('leaves them open for the bar that comes with a keyboard of its own', async () => {
  await open();
  await showKeyboard(69);
  expect(token('设备')).toBeOnTheScreen();
  expect(folded()).toBeNull();
});

it('leaves them open where there is room for all of it', async () => {
  // Upright, the page is as high as it ever is.
  await open({ size: [820, 1180] });
  await showKeyboard(350);
  expect(token('设备')).toBeOnTheScreen();
  await resize(tablet);
  await showKeyboard(400);
  expect(token('设备')).toBeNull();
});

it('puts them away on an unfolded phone too', async () => {
  await open({ size: [720, 800] });
  await showKeyboard(320);
  expect(folded()).toBeOnTheScreen();
});

it('stays as it is behind a sheet that is written in', async () => {
  await open({ dir: '/w/rift' });
  await fireEvent.press(token('worktree')!);
  await showKeyboard();
  expect(token('设备')).toBeOnTheScreen();
  expect(folded()).toBeNull();
});

it('knows of a keyboard that was there before it', async () => {
  await showKeyboard();
  await open();
  expect(folded()).toBeOnTheScreen();
});

it('gives the commands the place of the options while there are some', async () => {
  await open({ dir: '/w/rift' });
  await showKeyboard();
  await fireEvent.changeText(input(), '/re');
  expect(screen.getByLabelText('斜杠命令')).toBeOnTheScreen();
  expect(folded()).toBeNull();
  await fireEvent.press(screen.getByLabelText('/review，审查改动'));
  expect(folded()).toBeOnTheScreen();
});

it('keeps three lines for what is written, however large the text is', async () => {
  await open();
  const box = () => screen.getAllByTestId('enter-sends').at(-1)!;
  expect(box()).toHaveStyle({ minHeight: 121 });
  await resize([390, 844], 2);
  expect(box()).toHaveStyle({ minHeight: 226 });
});

it('leaves no comma to stand on a line of its own', async () => {
  await open({ dir: '/w/rift' });
  expect(screen.getByText('的')).toBeOnTheScreen();
  expect(screen.queryByText('里，')).toBeNull();
  await fireEvent.press(token('项目')!);
  await fireEvent.press(screen.getByRole('radio', { name: /^只是聊聊/ }));
  expect(screen.getByText('上')).toBeOnTheScreen();
  expect(screen.queryByText('，')).toBeNull();
});
