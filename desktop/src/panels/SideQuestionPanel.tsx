import { useCallback, useContext, useEffect, useState } from 'react';
import type { SideQuestion } from '../../../shared/types';
import { Icon } from '../Icon';
import { Markdown } from '../Markdown';
import { breakLine, enterDoes, sendHint, SendKeys } from '../sendkey';
import { usePoll } from './usePoll';

// SideQuestionPanel asks questions about the task without touching its conversation; answers
// come back only here and stay with the task.
export function SideQuestionPanel(props: { device: string; taskId: string }) {
  const { device, taskId } = props;
  const sendKey = useContext(SendKeys);
  const [list, setList] = useState<SideQuestion[]>([]);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const load = useCallback(async () => {
    const r = await window.rift.sideQuestions(device, taskId);
    if (r.ok) setList(r.data);
    else setError(r.error || '读不到追问记录');
  }, [device, taskId]);
  useEffect(() => {
    void load();
  }, [load]);
  const waiting = list.some((q) => q.status === 'pending');
  usePoll(() => void load(), 1500, waiting);

  const ask = async () => {
    const q = text.trim();
    if (!q || busy) return;
    setBusy(true);
    setError('');
    try {
      const r = await window.rift.askSide(device, taskId, q);
      if (!r.ok) {
        setError(r.error || '没能提问');
        return;
      }
      setText('');
      setList((l) => [...l, r.data]);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <div className="pbody sq" aria-label="追问记录">
        {list.length === 0 && (
          <div className="insp-empty">
            基于主任务的上下文提一个问题，回答只显示在这里，不会打断主任务
          </div>
        )}
        {list.map((q) => (
          <div key={q.id} className="sqitem">
            <div className="me">{q.question}</div>
            {q.status === 'pending' && (
              <div className="sqwait" role="status">
                <span className="spin" aria-hidden />
                思考中
              </div>
            )}
            {q.status === 'answered' && (
              <div className="say md">
                <Markdown text={q.answer} />
              </div>
            )}
            {q.status === 'failed' && (
              <div className="perr">没有回答：{q.error}</div>
            )}
          </div>
        ))}
      </div>
      <div className="sqask">
        <div className="sqbox">
          <textarea
            aria-label="追问"
            placeholder={`问一个和主任务有关的问题，${sendHint(sendKey)}`}
            rows={2}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              const does = enterDoes(e.nativeEvent, sendKey);
              if (does === 'newline') breakLine(e);
              else if (does) {
                e.preventDefault();
                void ask();
              }
            }}
          />
          <button
            className="send"
            aria-label="提问"
            disabled={busy || waiting || !text.trim()}
            onClick={() => void ask()}
          >
            <Icon name="up" size={16} />
          </button>
        </div>
        {error && (
          <div className="perr" role="alert">
            {error}
          </div>
        )}
      </div>
    </>
  );
}
