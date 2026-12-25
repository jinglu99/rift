import { useContext, useEffect, useRef, useState } from 'react';
import type { Boss } from '../../shared/bosses';
import {
  canSendMessage,
  hasUploading,
  readyAttachmentIds,
} from '../../shared/attachments';
import { messageProblem } from '../../shared/pasted';
import type { Task } from '../../shared/types';
import { DraftStrip, useDraftAttachments } from './AttachmentViews';
import { Icon } from './Icon';
import { breakLine, enterDoes, sendHint, SendKeys } from './sendkey';
import { newId } from './uuid';

// TalkBox begins a conversation with a boss about one thing, beside its own (decision 0204).
export function TalkBox(props: {
  boss: Boss;
  online: boolean;
  text: string;
  onText: (t: string) => void;
  onCreated: (t: Task, device: string) => void;
}) {
  const { boss, text } = props;
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const sendKey = useContext(SendKeys);
  const att = useDraftAttachments(boss.device, '', setError);
  const ref = useRef<HTMLTextAreaElement>(null);
  // Made already when only the message did not get through: sending again must not begin another one.
  const made = useRef<Task>(undefined);
  useEffect(() => ref.current?.focus(), [boss.key]);
  const disabled = busy || !props.online;

  const start = async () => {
    const t = text.trim();
    const ids = readyAttachmentIds(att.drafts);
    if (disabled || hasUploading(att.drafts) || (!t && ids.length === 0))
      return;
    const problem = messageProblem(t);
    if (problem) return setError(problem);
    setBusy(true);
    setError('');
    if (!made.current) {
      const r = await window.rift.startBossChat(
        boss.device,
        boss.task.category_id ?? '',
      );
      if (!r.ok) {
        setBusy(false);
        return setError(r.error);
      }
      made.current = r.data;
    }
    const task = made.current;
    const sent = await window.rift.send(boss.device, task.id, {
      text: t,
      client_msg_id: newId(),
      ...(ids.length > 0 ? { attachment_ids: ids } : {}),
    });
    setBusy(false);
    if (!sent.ok) return setError(sent.error);
    att.reset();
    props.onText('');
    props.onCreated(task, boss.device);
  };

  return (
    <div className="big">
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
      <div
        className={`box${att.dragging ? ' dropping' : ''}`}
        {...att.dragProps}
      >
        <DraftStrip
          drafts={att.drafts}
          disabled={disabled}
          onRemove={att.remove}
        />
        <textarea
          ref={ref}
          value={text}
          aria-label={`想和${boss.name}聊的事`}
          placeholder={`比如：登录想整个改一版，你觉得该怎么改？${sendHint(sendKey)}`}
          onChange={(e) => props.onText(e.target.value)}
          onPaste={att.onPaste}
          onKeyDown={(e) => {
            const does = enterDoes(e.nativeEvent, sendKey);
            if (does === 'newline') breakLine(e);
            else if (does) {
              e.preventDefault();
              void start();
            }
          }}
        />
        <div className="bar">
          <div className="opts">
            <button
              type="button"
              className="pick"
              aria-label="添加附件"
              title="添加图片或文件"
              disabled={disabled}
              onClick={() => void att.pick()}
            >
              <Icon name="paperclip" size={14} />
            </button>
          </div>
          <button
            className="send"
            aria-label="开始聊"
            disabled={disabled || !canSendMessage(text.trim(), att.drafts)}
            onClick={() => void start()}
          >
            <Icon name="up" size={16} />
          </button>
        </div>
      </div>
      <p className="whom-note">
        这是单独的一段对话，只聊你说的事，别的进度和审批不会进来。{boss.name}
        知道之前的来龙去脉，聊定后你确认了才会去安排。
      </p>
    </div>
  );
}
