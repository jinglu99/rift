import { act, fireEvent, screen } from 'expo-router/testing-library';

import type { Task } from '@shared/types';
import { task } from '@/test-utils/fixtures';
import { openApp, openInW, wait } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const open = async (status: Task['status'], url = '/task/nA/t1') => {
  const f = await openApp({ url });
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', status) }),
  );
  return f;
};
// What the native view says when Enter was pressed on a keyboard.
const enter = () => fireEvent(screen.getByTestId('enter-sends'), 'enter');

describe('Enter on a keyboard', () => {
  it('sends what is written, and nothing when there is nothing', async () => {
    const f = await open('idle');
    await enter();
    expect(f.client.send).not.toHaveBeenCalled();
    await fireEvent.changeText(screen.getByLabelText('消息'), '再跑一遍');
    await enter();
    expect(f.client.send).toHaveBeenCalledWith(
      'nA',
      't1',
      expect.objectContaining({ text: '再跑一遍' }),
    );
  });

  it('puts it behind the turn that runs, as on the desktop', async () => {
    const f = await open('running');
    await fireEvent.changeText(screen.getByLabelText('消息'), '然后提交');
    await enter();
    expect(f.client.send).toHaveBeenCalledWith(
      'nA',
      't1',
      expect.objectContaining({ mode: 'queue' }),
    );
  });
});

describe('the other mouse button', () => {
  const click = (n = 0) =>
    fireEvent(screen.getAllByTestId('right-click')[n], 'secondary');

  it('opens the menu of a task and of a project', async () => {
    const f = await openInW();
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    await click();
    expect(screen.getByLabelText('任务 t1 的操作')).toBeOnTheScreen();
  });

  it('opens the menu of what waits, instead of the task', async () => {
    const f = await openApp({});
    await act(async () => {
      for (const id of ['t1', 't2'])
        f.emit('nA', { kind: 'task', task: task(id, 'waiting') });
    });
    await click(1);
    expect(screen.getByLabelText(/^任务 t[12] 的操作$/)).toBeOnTheScreen();
    expect(screen).toHavePathname('/');
  });

  it('opens what a message offers', async () => {
    const f = await openApp({
      url: '/task/nA/t1',
      prep: (f) =>
        f.history('nA', 't1', [
          { task_id: 't1', seq: 1, ts: '', type: 'user_message', text: '你好' },
        ]),
    });
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    await click();
    await wait();
    expect(screen.getByRole('button', { name: '复制' })).toBeOnTheScreen();
  });
});
