import { FitAddon } from '@xterm/addon-fit';
import { Terminal } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';
import { useEffect, useRef, useState } from 'react';
import { APPEARANCE_EVENT } from '../appearance';
import type { TerminalEvent } from '../rift';
import type { AgentKind } from '../../../shared/types';
import {
  terminalStatus,
  type TerminalView,
} from '../../../shared/terminalview';
import { newId } from '../uuid';

// Which shell each task's panel last saw, so a remount can tell a restarted terminal from the same one.
const sessions = new Map<string, string>();

// forgetTerminal is for a terminal the user closed on purpose: the next one is new, not "restarted".
export const forgetTerminal = (device: string, taskId: string) =>
  sessions.delete(`${device}/${taskId}`);

const cssVar = (name: string) =>
  getComputedStyle(document.documentElement).getPropertyValue(name).trim();

const colors = () => ({
  background: cssVar('--color-code'),
  foreground: cssVar('--color-ink'),
  cursor: cssVar('--color-ink'),
  selectionBackground: cssVar('--color-separator'),
});

// TerminalPanel is a shell in the task's project directory on its execution device (decision 0058),
// or, given login, the agent's own login command on that device (decision 0099).
export function TerminalPanel(props: {
  device: string;
  taskId: string;
  login?: AgentKind;
}) {
  const { device, taskId, login } = props;
  const box = useRef<HTMLDivElement>(null);
  const [view, setView] = useState<TerminalView>({
    state: 'connecting',
    text: '正在连接…',
  });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const key = login ? `${device}/login:${login}` : `${device}/${taskId}`;
    const term = new Terminal({
      fontFamily: cssVar('--font-mono'),
      fontSize: 12,
      cursorBlink: true,
      scrollback: 5000,
      theme: colors(),
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    fit.fit();
    const restyle = () => {
      term.options.fontFamily = cssVar('--font-mono');
      term.options.theme = colors();
      fit.fit();
    };
    window.addEventListener(APPEARANCE_EVENT, restyle);
    const handle = newId();
    const off = window.rift.onTerminal(handle, (ev: TerminalEvent) => {
      if (ev.type === 'data') {
        term.write(ev.data);
        return;
      }
      const known = sessions.get(key) ?? '';
      if (ev.type === 'hello') {
        if (known !== '' && known !== ev.session) term.reset();
        sessions.set(key, ev.session);
      }
      if (ev.type === 'exit') sessions.delete(key);
      setView((v) => terminalStatus(v, ev, known));
    });
    const input = term.onData((d) => window.rift.terminalInput(handle, d));
    const resized = term.onResize(({ cols, rows }) =>
      window.rift.resizeTerminal(handle, cols, rows),
    );
    let pending = 0;
    const ro = new ResizeObserver(() => {
      window.clearTimeout(pending);
      pending = window.setTimeout(() => fit.fit(), 100);
    });
    ro.observe(el);
    void (login
      ? window.rift.openAgentLogin(handle, device, login, term.cols, term.rows)
      : window.rift.openTerminal(
          handle,
          device,
          taskId,
          term.cols,
          term.rows,
          sessions.get(key) ?? '',
        ));
    term.focus();
    return () => {
      window.removeEventListener(APPEARANCE_EVENT, restyle);
      window.clearTimeout(pending);
      ro.disconnect();
      input.dispose();
      resized.dispose();
      off();
      void window.rift.detachTerminal(handle);
      term.dispose();
    };
  }, [device, taskId, login, attempt]);

  const again = () => {
    setView({ state: 'connecting', text: '正在连接…' });
    setAttempt((n) => n + 1);
  };

  return (
    <div className="term">
      {view.text && (
        <div
          className={`term-bar${view.state === 'error' ? ' bad' : ''}`}
          role="status"
        >
          <span>{view.text}</span>
          {view.action && (
            <button className="sbtn" onClick={again}>
              {view.action}
            </button>
          )}
        </div>
      )}
      <div className="term-box" ref={box} aria-label="终端" />
    </div>
  );
}
