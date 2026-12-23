import type { TerminalEvent } from '../../../shared/terminal';

// What the terminal panel's status bar shows; live with no text hides it.
export type TerminalView = {
  state: 'connecting' | 'live' | 'error' | 'ended';
  text?: string;
  action?: string;
};

// terminalStatus folds one terminal event into the status bar; known is the shell this panel last saw.
export function terminalStatus(
  v: TerminalView,
  ev: TerminalEvent,
  known: string,
): TerminalView {
  switch (ev.type) {
    case 'connecting':
      return { state: 'connecting', text: '正在连接…' };
    case 'reconnecting':
      return { state: 'connecting', text: '连接断开，正在重连…' };
    case 'hello':
      if (known !== '' && known !== ev.session)
        return { state: 'live', text: '终端已重新开始' };
      if (ev.truncated) return { state: 'live', text: '较早的部分输出已丢弃' };
      return { state: 'live' };
    case 'replaced':
      return {
        state: 'ended',
        text: '终端在别处打开了',
        action: '在这里继续',
      };
    case 'exit':
      return {
        state: 'ended',
        text: `终端已退出（退出码 ${ev.code}）`,
        action: '重新打开',
      };
    case 'error':
      return { state: 'error', text: ev.error, action: '重试' };
    case 'data':
      return v;
  }
}
