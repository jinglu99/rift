import { useEffect, useRef, useState } from 'react';
import type { AgentKind, SlashCommand } from '../../shared/types';
import {
  complete,
  matchCommands,
  shouldFetchCommands,
  slashKey,
} from '../../shared/slash';

// chat: a new chat with no folder yet; riftd reads its menu in the chat root.
export type SlashTarget = {
  device: string;
  agent: AgentKind;
  workdir: string;
  chat?: boolean;
};

// Slash command completion for a textarea: the list is fetched from the target's riftd once the agent and folder
// are known; when it cannot be fetched nothing opens, the text is sent as typed, and the next "/" tries again.
export function useSlash(
  target: SlashTarget,
  text: string,
  setText: (t: string) => void,
) {
  const key = `${target.device}\u0000${target.agent}\u0000${target.workdir}`;
  const [fetched, setFetched] = useState<{
    key: string;
    list: SlashCommand[];
  } | null>(null);
  const [failed, setFailed] = useState<string>();
  const loading = useRef<string>(undefined);
  const [index, setIndex] = useState(0);
  const [closed, setClosed] = useState(false);
  const typing = text.startsWith('/');

  // Fetched ahead of the first "/": a probe can take seconds. A result for a folder since left is dropped.
  useEffect(() => {
    const ready = Boolean(target.workdir || target.chat);
    if (
      !shouldFetchCommands({
        ready,
        key,
        typing,
        have: fetched?.key,
        loading: loading.current,
        failed,
      })
    )
      return;
    loading.current = key;
    void window.rift
      .commands(target.device, target.agent, target.workdir)
      .then((r) => {
        if (loading.current !== key) return;
        loading.current = undefined;
        if (r.ok) setFetched({ key, list: r.data });
        else setFailed(key);
      });
  }, [key, typing, failed]);

  useEffect(() => {
    setIndex(0);
    if (!typing) setClosed(false);
  }, [text]);

  const matches =
    fetched?.key === key ? matchCommands(fetched.list, text) : undefined;
  const items = !closed && matches ? matches : [];
  const selected = Math.min(index, items.length - 1);
  const pick = (c: SlashCommand) => setText(complete(c));

  const onKeyDown = (e: React.KeyboardEvent): boolean => {
    if (items.length === 0 || e.nativeEvent.isComposing) return false;
    if (e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return false;
    const a = slashKey(e.key, selected, items.length);
    if (!a) return false;
    e.preventDefault();
    e.stopPropagation();
    if (a.kind === 'move') setIndex(a.index);
    else if (a.kind === 'pick') pick(items[selected]);
    else setClosed(true);
    return true;
  };

  return { items, selected, pick, onKeyDown };
}

export function SlashMenu(props: {
  items: SlashCommand[];
  selected: number;
  onPick: (c: SlashCommand) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const first = props.items[0]?.name;
  // Only when the selection moves: the parent re-renders every second, which would pull a scrolled list back.
  useEffect(() => {
    box.current
      ?.querySelector('[aria-selected="true"]')
      ?.scrollIntoView({ block: 'nearest' });
  }, [props.selected, first]);
  if (props.items.length === 0) return null;
  return (
    <div className="slash" role="listbox" aria-label="斜杠命令" ref={box}>
      {props.items.map((c, i) => (
        <div
          key={c.name}
          role="option"
          aria-selected={i === props.selected}
          className={`slash-row${i === props.selected ? ' on' : ''}`}
          // Keeps focus in the textarea.
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => props.onPick(c)}
        >
          <span className="slash-name mono">/{c.name}</span>
          {c.argument_hint && (
            <span className="slash-hint mono">{c.argument_hint}</span>
          )}
          <span className="slash-desc">{c.description}</span>
        </div>
      ))}
    </div>
  );
}
