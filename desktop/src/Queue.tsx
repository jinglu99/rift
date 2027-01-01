import { labelsOf } from '../../shared/projectref';
import { Tagged, Words } from './Tagged';
import { useContext, useRef, useState } from 'react';
import {
  joinMessage,
  messageLine,
  plainMessage,
  splitMessage,
} from '../../shared/pasted';
import type { Queue } from '../../shared/state';
import { waitingText } from '../../shared/hub';
import { Icon } from './Icon';
import { PastedStrip } from './Pasted';
import { type Home, QuoteStrip } from './Quotes';
import type { Quote } from '../../shared/quote';
import type { TaskWait } from '../../shared/types';
import { breakLine, enterDoes, SendKeys } from './sendkey';
import { WhenSent } from './Waits';

// What the composer's right-hand buttons do: an empty box during a turn stops it, text during a
// turn can be queued or steered into it, and otherwise text is simply sent.
export type ComposerMode = 'interrupt' | 'send' | 'queue';

export function composerMode(active: boolean, hasText: boolean): ComposerMode {
  if (!active) return 'send';
  return hasText ? 'queue' : 'interrupt';
}

// clearSent empties the box once a reply lands, unless it was typed into meanwhile: the denial shows
// through the event stream before its own reply comes back, and the next message may be typed already.
export function clearSent(sent: string) {
  return (cur: string) => (cur.trim() === sent ? '' : cur);
}

export type QueueActions = {
  edit: (id: string, text: string) => Promise<boolean>;
  withdraw: (id: string) => void;
  steer: (id: string) => void;
  resume: () => void;
};

// QueueList shows messages riftd holds until the running turn ends; each can be edited, withdrawn
// or sent into the turn now.
export function QueueList(props: {
  queue: Queue;
  home: Home;
  // What the task does nothing but wait for meanwhile.
  wait?: TaskWait;
  // It waits for another task to be done with the folder, which is said above this.
  held?: boolean;
  disabled: boolean;
  actions: QueueActions;
}) {
  const { queue, disabled, actions } = props;
  const sendKey = useContext(SendKeys);
  const input = useRef<HTMLTextAreaElement>(null);
  const [editing, setEditing] = useState<{
    id: string;
    text: string;
    pastes: string[];
    quotes?: Quote[];
    hasAtts: boolean;
  } | null>(null);
  if (queue.items.length === 0) return null;
  // A quote alone says nothing.
  const filled =
    !!editing &&
    (joinMessage({ ...editing, quotes: [] }) !== '' || editing.hasAtts);
  const save = async () => {
    if (!editing || !filled) return;
    if (await actions.edit(editing.id, joinMessage(editing))) setEditing(null);
  };
  return (
    <div className="queue" role="region" aria-label="排队的消息">
      <div className="qhead">
        <span className="grow tnum">
          {queue.paused ? (
            '排队的消息已暂停'
          ) : props.held ? (
            `排队中 ${queue.items.length} 条`
          ) : (
            <>
              {`排队中 ${queue.items.length} 条，`}
              <WhenSent wait={props.wait} />
            </>
          )}
        </span>
        {queue.paused && (
          <button
            className="btn secondary sm"
            onClick={actions.resume}
            disabled={disabled}
          >
            继续
          </button>
        )}
      </div>
      {queue.items.map((q, i) =>
        editing?.id === q.id ? (
          <div key={q.id} className="qrow editing">
            <span className="qn tnum">{i + 1}</span>
            <div className="qwords">
              <QuoteStrip
                quotes={editing.quotes ?? []}
                home={props.home}
                disabled={disabled}
                onRemove={(i) =>
                  setEditing({
                    ...editing,
                    quotes: editing.quotes?.filter((_, j) => j !== i),
                  })
                }
              />
              <PastedStrip
                pastes={editing.pastes}
                disabled={disabled}
                onChange={(pastes) => setEditing({ ...editing, pastes })}
              />
              <Tagged
                text={editing.text}
                labels={labelsOf(editing.quotes)}
                input={input}
              >
                <textarea
                  ref={input}
                  className="qedit"
                  aria-label="编辑排队的消息"
                  value={editing.text}
                  rows={2}
                  autoFocus
                  onChange={(e) =>
                    setEditing({ ...editing, text: e.target.value })
                  }
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing) return;
                    const does = enterDoes(e.nativeEvent, sendKey);
                    if (does === 'newline') breakLine(e);
                    else if (does) {
                      e.preventDefault();
                      void save();
                    } else if (e.key === 'Escape') setEditing(null);
                  }}
                />
              </Tagged>
            </div>
            <button
              className="btn primary sm"
              onClick={save}
              disabled={disabled || !filled}
            >
              保存
            </button>
            <button className="btn ghost sm" onClick={() => setEditing(null)}>
              取消
            </button>
          </div>
        ) : (
          <div key={q.id} className="qrow">
            <span className="qn tnum">{i + 1}</span>
            <span className="qt grow" title={plainMessage(q.text)}>
              <Words
                text={messageLine(waitingText(q))}
                labels={labelsOf(splitMessage(q.text).quotes)}
              />
              {q.attachments && q.attachments.length > 0 && (
                <span className="qatt">
                  <Icon name="paperclip" size={11} />
                  {q.attachments.map((a) => a.name).join('、')}
                </span>
              )}
            </span>
            <button
              className="qbtn"
              aria-label="编辑"
              title="编辑"
              onClick={() =>
                setEditing({
                  id: q.id,
                  ...splitMessage(q.text),
                  hasAtts: (q.attachments?.length ?? 0) > 0,
                })
              }
              disabled={disabled}
            >
              <Icon name="pen" size={13} />
            </button>
            {/* There is no turn to say it into before the folder is free. */}
            {!props.held && (
              <button
                className="qbtn text"
                onClick={() => actions.steer(q.id)}
                disabled={disabled}
              >
                立即插话
              </button>
            )}
            <button
              className="qbtn"
              aria-label="撤回"
              title="撤回"
              onClick={() => actions.withdraw(q.id)}
              disabled={disabled}
            >
              <Icon name="close" size={13} />
            </button>
          </div>
        ),
      )}
    </div>
  );
}
