import { useContext, useEffect, useRef, useState } from 'react';
import type { Boss } from '../../shared/bosses';
import {
  canSendMessage,
  hasUploading,
  readyAttachmentIds,
} from '../../shared/attachments';
import { joinMessage, messageProblem } from '../../shared/pasted';
import { DraftStrip, useDraftAttachments } from './AttachmentViews';
import { Icon } from './Icon';
import { PastedStrip, pasteInto, typed } from './Pasted';
import { breakLine, enterDoes, sendHint, SendKeys } from './sendkey';
import { newId } from './uuid';

// TalkBox says something to a boss in its own conversation (decision 0213).
export function TalkBox(props: {
  boss: Boss;
  online: boolean;
  text: string;
  onText: (t: string) => void;
  // The long texts pasted into it.
  pastes: string[];
  onPastes: (to: string[] | ((all: string[]) => string[])) => void;
  // How many files are with it.
  onFiles: (n: number) => void;
  // False while another page covers it.
  shown: boolean;
  // It was said.
  onSaid: () => void;
}) {
  const { boss, text, pastes } = props;
  const message = joinMessage({ text, pastes });
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const sendKey = useContext(SendKeys);
  const att = useDraftAttachments(boss.device, boss.task.id, setError);
  const ref = useRef<HTMLTextAreaElement>(null);
  const { shown, onFiles } = props;
  useEffect(() => {
    if (shown) ref.current?.focus();
  }, [boss.key, shown]);
  const files = att.drafts.length;
  useEffect(() => {
    onFiles(files);
    return () => onFiles(0);
  }, [files, onFiles]);
  const disabled = busy || !props.online;

  const start = async () => {
    const ids = readyAttachmentIds(att.drafts);
    if (disabled || hasUploading(att.drafts) || (!message && ids.length === 0))
      return;
    const problem = messageProblem(message);
    if (problem) return setError(problem);
    setBusy(true);
    setError('');
    const sent = await window.rift.send(boss.device, boss.task.id, {
      text: message,
      client_msg_id: newId(),
      // It may be at something: this comes next then, as in its own conversation.
      ...(['running', 'waiting'].includes(boss.task.status)
        ? { mode: 'queue' as const }
        : {}),
      ...(ids.length > 0 ? { attachment_ids: ids } : {}),
    });
    setBusy(false);
    if (!sent.ok) return setError(sent.error);
    att.reset();
    props.onText('');
    props.onPastes([]);
    props.onSaid();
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
        <PastedStrip
          pastes={pastes}
          disabled={disabled}
          onChange={props.onPastes}
          onType={(p) => props.onText(typed(p)(text))}
        />
        <textarea
          ref={ref}
          value={text}
          aria-label={`告诉${boss.name}的事`}
          placeholder={`比如：登录改成手机号登录，再把说明文档补上。${sendHint(sendKey)}`}
          onChange={(e) => props.onText(e.target.value)}
          onPaste={pasteInto(att.onPaste, props.onPastes)}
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
            aria-label="发给它"
            disabled={disabled || !canSendMessage(message, att.drafts)}
            onClick={() => void start()}
          >
            <Icon name="up" size={16} />
          </button>
        </div>
      </div>
      <p className="whom-note">
        发到你和{boss.name}
        的主对话里，它接着上次的说，说定了就派活。想避开别的进展细聊一件事，在主对话的右侧栏“另开一段”。
      </p>
    </div>
  );
}
