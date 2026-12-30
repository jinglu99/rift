import { useEffect, useState } from 'react';
import type { Switched, Way } from '../../shared/agentswitch';
import type { Fact } from '../../shared/recipient';
import { sizeText } from '../../shared/files';
import type { AttachmentRef } from '../../shared/types';
import { fetchAttachment } from './AttachmentViews';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { Markdown } from './Markdown';

// What the user sees of a conversation another agent goes on with (decision 0267).

const line = (f: Fact) => (
  <li key={f.text + (f.strong ?? '')}>
    {f.strong && <b>{f.strong}</b>}
    {f.text}
  </li>
);

// AskSwitch says at the foot of the model menu what the model chosen comes to, and takes the user's word.
export function AskSwitch(props: {
  way: Exclude<Way, { go: 'now' }>;
  busy?: boolean;
  onGo: () => void;
  onNewTask?: () => void;
  // Leads to what is in the way.
  onAct?: (act: NonNullable<Extract<Way, { go: 'no' }>['act']>) => void;
  onLimit?: (category: string) => void;
}) {
  const { way } = props;
  const act = way.go === 'no' ? way.act : undefined;
  const limit = way.go === 'no' ? way.category : undefined;
  return (
    <div className="am-ask" role="group" aria-label="换之前">
      {way.title && <h4>{way.title}</h4>}
      {way.go === 'ask' ? (
        <ul>{way.facts.map(line)}</ul>
      ) : (
        way.note && <p>{way.note}</p>
      )}
      <div className="am-acts">
        {way.go === 'ask' && (
          <button
            type="button"
            className="btn primary sm"
            disabled={props.busy}
            onClick={props.onGo}
          >
            换过去
          </button>
        )}
        {act && props.onAct && (
          <button
            type="button"
            className="btn secondary sm"
            onClick={() => props.onAct!(act)}
          >
            {
              {
                stop: '停下',
                answer: '去处理',
                background: '去看看',
                login: '去登录',
              }[act]
            }
          </button>
        )}
        {limit && props.onLimit && (
          <button
            type="button"
            className="btn secondary sm"
            onClick={() => props.onLimit!(limit)}
          >
            去改名单
          </button>
        )}
        {!act && props.onNewTask && (way.go === 'no' || way.agent) && (
          <button
            type="button"
            className="btn secondary sm"
            onClick={props.onNewTask}
          >
            另开一个任务
          </button>
        )}
        {way.go === 'ask' && way.agent && (
          <span className="mi-hint">发下一句话时才交接</span>
        )}
      </div>
    </div>
  );
}

// SwitchedLine stands where another agent goes on.
export function SwitchedLine(props: { of: Switched; onHandover?: () => void }) {
  const says = `从这里起由 ${props.of.to.name} 接着做`;
  return (
    <div className="newline swline" data-key={props.of.key}>
      <span>{says}</span>
      {props.of.handover && props.onHandover && (
        <button type="button" onClick={props.onHandover}>
          看交接内容
        </button>
      )}
    </div>
  );
}

// HandoverDialog shows what the agent was told of the conversation, and leads to the whole of it.
export function HandoverDialog(props: {
  device: string;
  taskId: string;
  of: Switched;
  onWhole: (a: AttachmentRef) => void;
  onClose: () => void;
}) {
  const { device, taskId } = props;
  const [brief, whole] = props.of.handover ?? [];
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    let live = true;
    if (!brief) return;
    void fetchAttachment(device, taskId, brief).then((r) => {
      if (!live) return;
      if (r.data?.kind === 'text') setText(r.data.text);
      else setError(r.error || '读不到交接内容');
    });
    return () => {
      live = false;
    };
  }, [device, taskId, brief]);
  return (
    <ConfirmDialog
      title={`交给 ${props.of.to.name} 的内容`}
      body={
        <div className="handed-text say md">
          {text ? <Markdown text={text} /> : !error && '读取中…'}
        </div>
      }
      error={error}
      confirmLabel="好了"
      only
      onConfirm={props.onClose}
      onCancel={props.onClose}
    >
      {whole && (
        <button
          type="button"
          className="handed-whole"
          onClick={() => props.onWhole(whole)}
        >
          <Icon name="file" size={15} />
          <span className="grow">完整原文，含每一步</span>
          <span className="mi-hint">{sizeText(whole.size)}</span>
        </button>
      )}
    </ConfirmDialog>
  );
}
