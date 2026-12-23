import { createContext } from 'react';

// How a message is sent from the keyboard on this computer, kept in localStorage.
export type SendKey = 'enter' | 'cmd';
const KEY = 'rift.send_key';

export const SendKeys = createContext<SendKey>('enter');

export function loadSendKey(s: Pick<Storage, 'getItem'>): SendKey {
  try {
    return s.getItem(KEY) === 'cmd' ? 'cmd' : 'enter';
  } catch {
    return 'enter';
  }
}

export function saveSendKey(s: Pick<Storage, 'setItem'>, k: SendKey): void {
  try {
    s.setItem(KEY, k);
  } catch {
    // The choice still holds for this session when storage is full or unavailable.
  }
}

type Keys = Pick<
  KeyboardEvent,
  'key' | 'shiftKey' | 'altKey' | 'metaKey' | 'ctrlKey' | 'isComposing'
>;

// enterDoes is what pressing Enter in a message box means: send, steer (cut into the running turn), a line break, or
// null for a key that is none of these.
export function enterDoes(
  e: Keys,
  k: SendKey,
): 'send' | 'steer' | 'newline' | null {
  if (e.key !== 'Enter' || e.isComposing) return null;
  const cmd = e.metaKey || e.ctrlKey;
  if (cmd) {
    if (k === 'enter') return 'steer';
    return e.shiftKey ? 'steer' : 'send';
  }
  return k === 'enter' && !e.shiftKey && !e.altKey ? 'send' : 'newline';
}

// breakLine puts in the line break ⌥Enter asks for, which not every platform does by itself; undo still works.
export function breakLine(e: {
  altKey: boolean;
  preventDefault: () => void;
}): void {
  if (!e.altKey) return;
  e.preventDefault();
  document.execCommand('insertText', false, '\n');
}

export const sendHint = (k: SendKey) =>
  k === 'enter' ? '回车发送，⇧回车换行' : '⌘回车发送，回车换行';

export const sendKeys: [SendKey, string][] = [
  ['enter', '回车发送'],
  ['cmd', '⌘回车发送'],
];
export const sendDesc: Record<SendKey, string> = {
  enter: '⇧回车或 ⌥回车换行；任务运行时，⌘回车立刻插话',
  cmd: '回车换行；任务运行时，⌘⇧回车立刻插话',
};
