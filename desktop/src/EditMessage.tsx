import { useContext, useRef, useState } from 'react';
import { ownFiles } from '../../shared/attachments';
import { joinMessage, messageProblem, splitMessage } from '../../shared/pasted';
import { labelsOf } from '../../shared/projectref';
import type { AttachmentRef } from '../../shared/types';
import { MessageAttachments } from './AttachmentViews';
import { PastedCards } from './Pasted';
import { QuoteCards } from './Quotes';
import { RewindFiles, useRewindOptions } from './RewindDialog';
import { breakLine, enterDoes, SendKeys } from './sendkey';
import { Tagged } from './Tagged';

// EditMessage stands in for a message while it is changed; sending it goes back to before the message first.
export function EditMessage(props: {
  device: string;
  taskId: string;
  seq: number;
  message: string;
  attachments: AttachmentRef[];
  // Why the task cannot go back right now.
  blocked?: string;
  busy: boolean;
  error: string;
  onOpenAttachment: (att: AttachmentRef) => void;
  onSend: (message: string, code: boolean) => void;
  onCancel: () => void;
}) {
  const [said] = useState(() => splitMessage(props.message));
  const [text, setText] = useState(said.text);
  const [restore, setRestore] = useState(true);
  const { opts, error: optsErr } = useRewindOptions(
    props.device,
    props.taskId,
    props.seq,
  );
  const sendKey = useContext(SendKeys);
  const input = useRef<HTMLTextAreaElement>(null);
  const { pastes, quotes } = said;
  const message = joinMessage({ text, pastes, quotes });
  const own = ownFiles(props.attachments, quotes);
  const empty = joinMessage({ text, pastes }) === '' && own.length === 0;
  const canRestore = !!opts?.code_ok && !!opts.files?.length;
  const problem =
    props.error ||
    props.blocked ||
    (optsErr && `没能检查：${optsErr}`) ||
    (opts && !opts.conversation_ok
      ? (opts.conversation_reason ?? '不能回退对话')
      : '') ||
    messageProblem(message);
  const canSend =
    !props.busy &&
    !props.blocked &&
    !!opts?.conversation_ok &&
    !messageProblem(message) &&
    !empty;
  const send = () => canSend && props.onSend(message, canRestore && restore);
  return (
    <div
      className="me-edit"
      role="group"
      aria-label="编辑后重试"
      onKeyDown={(e) => {
        if (e.key !== 'Escape' || e.nativeEvent.isComposing) return;
        e.preventDefault();
        e.stopPropagation();
        if (!props.busy) props.onCancel();
      }}
    >
      <QuoteCards
        quotes={quotes}
        home={{ device: props.device, id: props.taskId }}
      />
      {own.length > 0 && (
        <MessageAttachments
          device={props.device}
          taskId={props.taskId}
          attachments={own}
          onOpen={props.onOpenAttachment}
        />
      )}
      <PastedCards pastes={pastes} />
      <Tagged text={text} labels={labelsOf(quotes)} input={input}>
        <textarea
          ref={input}
          aria-label="修改这条消息"
          value={text}
          rows={2}
          autoFocus
          disabled={props.busy}
          onFocus={(e) => {
            const end = e.target.value.length;
            e.target.setSelectionRange(end, end);
          }}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            const does = enterDoes(e.nativeEvent, sendKey);
            if (does === 'newline') breakLine(e);
            else if (does) {
              e.preventDefault();
              send();
            }
          }}
        />
      </Tagged>
      {canRestore && (
        <>
          <label className="fork-opt">
            <input
              type="checkbox"
              checked={restore}
              disabled={props.busy}
              onChange={(e) => setRestore(e.target.checked)}
            />
            <span className="fork-opt-t">
              同时把 Claude 改过的文件恢复到这条消息发出之前
            </span>
          </label>
          {restore && <RewindFiles opts={opts} />}
        </>
      )}
      {opts?.conversation_ok && !opts.code_ok && (
        <div className="fork-opt-s">
          文件保持现在的样子：{opts.code_reason ?? '不能恢复文件'}
        </div>
      )}
      {problem && (
        <div className="err-line" role="alert">
          {problem}
        </div>
      )}
      <div className="me-edit-acts">
        <span className="fork-opt-s grow">
          {!opts && !optsErr
            ? '正在检查 Claude 改过的文件…'
            : '发送后，这条消息之后的对话会收起，Claude 不再记得。'}
        </span>
        <button
          className="btn ghost sm"
          disabled={props.busy}
          onClick={props.onCancel}
        >
          取消
        </button>
        <button className="btn primary sm" disabled={!canSend} onClick={send}>
          {props.busy ? '正在发送…' : '发送'}
        </button>
      </div>
    </div>
  );
}
