import { act, fireEvent } from '@testing-library/react-native';
import { Stack } from 'expo-router';
import { renderRouter, screen } from 'expo-router/testing-library';
import { AppState, type AppStateStatus } from 'react-native';

import IndexScreen from '@/app/index';
import JoinScreen from '@/app/join';
import WelcomeScreen from '@/app/welcome';
import type { Fetch } from '@/rift/client';
import type { NodeAddress, RiftNode } from '@/rift/node';
import { RiftProvider } from '@/rift/session';
import { TasksProvider } from '@/rift/tasks';

jest.mock('react-native-safe-area-context', () => {
  const actual = jest.requireActual('react-native-safe-area-context');
  const { View } = require('react-native');
  return { ...actual, SafeAreaView: View };
});

const addr: NodeAddress = { url: 'http://127.0.0.1:5', secret: 's' };
const noFetch: Fetch = () => Promise.reject(new Error('no network in tests'));

function fakeNode(joined: boolean) {
  const node = {
    joined: jest.fn(() => joined),
    start: jest.fn<Promise<NodeAddress>, [string]>(() => Promise.resolve(addr)),
    resume: jest.fn(),
  } satisfies RiftNode;
  return node;
}

async function open(node: RiftNode, initialUrl = '/') {
  const Layout = () => (
    <RiftProvider node={node} fetch={noFetch}>
      <TasksProvider>
        <Stack screenOptions={{ headerShown: false }} />
      </TasksProvider>
    </RiftProvider>
  );
  await renderRouter(
    {
      _layout: Layout,
      index: IndexScreen,
      welcome: WelcomeScreen,
      join: JoinScreen,
      devices: () => null,
      scan: () => null,
    },
    { initialUrl },
  );
}

const joinUrl = '/join?server=http%3A%2F%2F192.168.0.8%3A18080&code=abc';

describe('first launch', () => {
  it('sends an unjoined phone to the welcome screen', async () => {
    const node = fakeNode(false);
    await open(node);
    expect(screen).toHavePathname('/welcome');
    expect(node.start).not.toHaveBeenCalled();
  });

  it('rejects a pasted text that is not a join link', async () => {
    await open(fakeNode(false), '/welcome');
    await fireEvent.press(screen.getByText('粘贴加入链接'));
    await fireEvent.changeText(
      screen.getByLabelText('加入链接'),
      'https://example.com',
    );
    await fireEvent.press(screen.getByText('下一步'));
    expect(screen.getByRole('alert')).toHaveTextContent(/rift:\/\/join/);
    expect(screen).toHavePathname('/welcome');
  });

  it('opens the join screen for a pasted link', async () => {
    await open(fakeNode(false), '/welcome');
    await fireEvent.press(screen.getByText('粘贴加入链接'));
    await fireEvent.changeText(
      screen.getByLabelText('加入链接'),
      'rift://join?code=abc&server=http%3A%2F%2F192.168.0.8%3A18080',
    );
    await fireEvent.press(screen.getByText('下一步'));
    expect(screen).toHavePathname('/join');
    expect(screen.getByText('http://192.168.0.8:18080')).toBeOnTheScreen();
  });
});

describe('join link', () => {
  it('joins only after the user confirms the server', async () => {
    const node = fakeNode(false);
    await open(node, joinUrl);
    expect(screen.getByText('http://192.168.0.8:18080')).toBeOnTheScreen();
    expect(node.start).not.toHaveBeenCalled();
    await fireEvent.press(screen.getByText('加入'));
    expect(node.start).toHaveBeenCalledWith(
      'rift://join?code=abc&server=http%3A%2F%2F192.168.0.8%3A18080',
    );
    expect(screen).toHavePathname('/');
    expect(screen.getByText('正在读取设备…')).toBeOnTheScreen();
  });

  it('shows why joining failed and stays on the join screen', async () => {
    const node = fakeNode(false);
    node.start.mockRejectedValueOnce(
      new Error(
        'rejected.\n→ Caused by: 加入码无效或已过期，请在电脑上重新生成二维码',
      ),
    );
    await open(node, joinUrl);
    await fireEvent.press(screen.getByText('加入'));
    expect(screen.getByRole('alert')).toHaveTextContent(
      '加入码无效或已过期，请在电脑上重新生成二维码',
    );
    expect(screen).toHavePathname('/join');
  });

  it('refuses an incomplete link', async () => {
    const node = fakeNode(false);
    await open(node, '/join?server=http%3A%2F%2Fa.b');
    expect(screen.getByText(/链接不完整/)).toBeOnTheScreen();
    expect(screen.queryByText('加入')).toBeNull();
  });

  it('does not join a phone that already joined', async () => {
    const node = fakeNode(true);
    await open(node, joinUrl);
    expect(screen.getByText(/已经加入过/)).toBeOnTheScreen();
    expect(node.start).toHaveBeenCalledTimes(1);
    expect(node.start).toHaveBeenCalledWith('');
  });
});

describe('later launches', () => {
  it('comes online without a link and retries after a failure', async () => {
    const node = fakeNode(true);
    node.start.mockRejectedValueOnce(new Error('连接 tailnet 失败'));
    await open(node);
    expect(screen.getByRole('alert')).toHaveTextContent('连接 tailnet 失败');
    await fireEvent.press(screen.getByText('重试'));
    expect(node.start).toHaveBeenCalledTimes(2);
    expect(screen.getByText('正在读取设备…')).toBeOnTheScreen();
  });

  it('tells the node when the app returns to the foreground', async () => {
    let listener: ((s: AppStateStatus) => void) | undefined;
    const spy = jest
      .spyOn(AppState, 'addEventListener')
      .mockImplementation((_type, l) => {
        listener = l;
        return { remove: jest.fn() };
      });
    const node = fakeNode(true);
    await open(node);
    act(() => listener?.('background'));
    expect(node.resume).not.toHaveBeenCalled();
    act(() => listener?.('active'));
    expect(node.resume).toHaveBeenCalledTimes(1);
    spy.mockRestore();
  });
});
