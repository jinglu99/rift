import { joinMessage } from '@shared/pasted';
import type { Event } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { task } from '@/test-utils/fixtures';
import { openInW } from '@/test-utils/open-app';

const long = Array.from({ length: 30 }, (_, i) => `日志 ${i + 1}`).join('\n');
const whole = joinMessage({ text: '看下', pastes: [long] });

let seq = 0;
const ev = (over: Partial<Event>): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type: 'user_message',
  ...over,
});
beforeEach(() => {
  seq = 0;
  jest.useFakeTimers();
});
afterEach(() => void jest.useRealTimers());

const open = async (events: Event[] = []) => {
  const f = await openInW({
    url: '/task/nA/t1',
    prep: (f) => f.history('nA', 't1', events),
  });
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  return f;
};
const press = (name: string) => fireEvent.press(screen.getByLabelText(name));
const type = async (label: string, text: string) => {
  await fireEvent.changeText(screen.getByLabelText(label), text);
  await act(async () => jest.advanceTimersByTime(20));
};
const CARD = '查看复制的文本，30 行';

describe('a long pasted text', () => {
  it('becomes a card, and goes whole with what was typed', async () => {
    const f = await open();
    await type('消息', '看下');
    await type('消息', `看下${long}`);
    expect(screen.getByLabelText('消息').props.value).toBe('看下');
    await press(CARD);
    expect(screen.getByText(long)).toBeOnTheScreen();
    await press('关闭');
    await press('发送');
    expect(f.client.send).toHaveBeenCalledWith(
      'nA',
      't1',
      expect.objectContaining({ text: whole }),
    );
    expect(screen.queryByLabelText(CARD)).toBeNull();
    expect(screen.getByLabelText('消息').props.value).toBe('');
  });

  it('is a message by itself, can be left out, and can be put into the input', async () => {
    await open();
    await type('消息', long);
    expect(screen.getByLabelText('发送')).toBeOnTheScreen();
    await press('移除复制的文本');
    expect(screen.queryByLabelText('发送')).toBeNull();
    await type('消息', long);
    await press(CARD);
    await fireEvent.press(screen.getByText('放进输入框修改'));
    expect(screen.queryByLabelText(CARD)).toBeNull();
    expect(screen.getByLabelText('消息').props.value).toBe(long);
    // Changing it there does not take it out again.
    await type('消息', `${long}。`);
    expect(screen.getByLabelText('消息').props.value).toBe(`${long}。`);
  });

  it('stays when the message is refused', async () => {
    const f = await open();
    f.client.send.mockRejectedValueOnce(new Error('连不上'));
    await type('消息', long);
    await press('发送');
    expect(screen.getByLabelText(CARD)).toBeOnTheScreen();
  });

  it('is not sent when it is more than a device takes', async () => {
    const f = await open();
    await type('消息', '字'.repeat(400_000));
    await press('发送');
    expect(f.client.send).not.toHaveBeenCalled();
    expect(screen.getByText(/文字太长/)).toBeOnTheScreen();
  });

  it('is a card in the message that was sent, too', async () => {
    await open([ev({ text: whole })]);
    expect(screen.getByText('看下')).toBeOnTheScreen();
    expect(screen.queryByText(/pasted_text/)).toBeNull();
    await press(CARD);
    expect(screen.getByText(long)).toBeOnTheScreen();
  });

  it('stays with a queued message whose words are changed', async () => {
    const f = await open([
      ev({
        type: 'queue',
        queue: [{ id: 'q1', text: whole, created_at: '' }],
      }),
    ]);
    await fireEvent.press(
      screen.getByText('排队 1 条：看下 [复制的文本，30 行]'),
    );
    await fireEvent.press(screen.getByRole('button', { name: '编辑' }));
    expect(screen.getByLabelText('消息内容').props.value).toBe('看下');
    await type('消息内容', '改成这样');
    await fireEvent.press(screen.getByRole('button', { name: '保存' }));
    expect(f.client.queued).toHaveBeenCalledWith('nA', 't1', 'q1', {
      edit: joinMessage({ text: '改成这样', pastes: [long] }),
    });
  });

  it('goes with a new task, too', async () => {
    const f = await openInW({ url: '/new' });
    await type('要做的事', '看下');
    await type('要做的事', `看下${long}`);
    expect(screen.getByLabelText(CARD)).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('开始'));
    expect(f.client.createTask).toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ prompt: whole }),
    );
  });
});
