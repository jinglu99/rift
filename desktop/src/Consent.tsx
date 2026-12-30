import './consent.css';
import { useContext, useLayoutEffect, useRef, useState } from 'react';
import {
  askedText,
  askNote,
  changeFor,
  hasMoved,
  settledText,
  type Thing,
} from '../../shared/board';
import { reachable, wentAway } from '../../shared/boardaway';
import type { Todo, TodoAnswer } from '../../shared/types';
import { AskThing } from './Board';
import { OtherTasks } from './Bosses';
import { Icon } from './Icon';
import { Markdown } from './Markdown';

// A click this soon after the words changed was meant for what stood there before.
const MOMENT = 800;

// Asks are what a boss wants the user's yes for, at the end of its conversation: the same things as on the board
// (decision 0221). They do not keep the user from going on talking.
export function Asks(props: {
  list: Thing[];
  // Those the user went on talking after.
  passed: (t: Thing) => boolean;
  online: (device: string) => boolean;
  deviceName: (device: string) => string;
  // The device answered with how the thing is now.
  onTodo: (device: string, t: Todo) => void;
  // onQuote has the next message say it is about this one, which approves nothing.
  onQuote?: (t: Thing) => void;
}) {
  const { list } = props;
  const [flipped, setFlipped] = useState<Record<string, boolean>>({});
  if (list.length === 0) return null;
  const waiting = list.filter((t) => t.wait === 'major');
  const first = waiting.find((t) => !props.passed(t));
  return (
    <section className="asks" aria-label="等你批准">
      {waiting.length > 1 && (
        <p className="asks-n">有 {waiting.length} 件事等你批准，互不影响</p>
      )}
      {list.map((t) => {
        const open = flipped[t.key] ?? t === first;
        return t.wait === 'major' ? (
          <AskCard
            key={t.key}
            t={t}
            open={open}
            online={reachable(t, props.online)}
            where={t.ask?.device_id ? props.deviceName(t.device) : ''}
            onFlip={() => setFlipped((f) => ({ ...f, [t.key]: !open }))}
            onTodo={props.onTodo}
            onQuote={props.onQuote && (() => props.onQuote!(t))}
          />
        ) : (
          <div key={t.key} className="answered" role="status">
            <span className="spin" />
            <span className="grow">
              <b>{t.title}</b>
              <small>
                {t.state === 'next' || t.state === 'doing'
                  ? '你批准了，正在安排开工…'
                  : '你没有批准，正在告诉它…'}
              </small>
            </span>
          </div>
        );
      })}
    </section>
  );
}

function AskCard(props: {
  t: Thing;
  open: boolean;
  online: boolean;
  where: string;
  onFlip: () => void;
  onTodo: (device: string, t: Todo) => void;
  onQuote?: () => void;
}) {
  const { t } = props;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [declining, setDeclining] = useState(false);
  const [whole, setWhole] = useState(false);
  const words = askedText(t);
  const [read, setRead] = useState(words);
  const [changed, setChanged] = useState(false);
  const since = useRef(0);
  const card = useRef<HTMLElement>(null);
  const flipped = useRef(false);
  // What the user opened is to be seen whole, with what can be done about it.
  useLayoutEffect(() => {
    if (flipped.current && props.open)
      card.current?.scrollIntoView({ block: 'nearest' });
  }, [props.open]);
  if (read !== words) {
    setRead(words);
    if (hasMoved(read, words)) setChanged(true);
    setError('');
  }
  useLayoutEffect(() => {
    if (changed) since.current = performance.now();
  }, [changed, words]);
  const fresh = () =>
    since.current > 0 && performance.now() - since.current < MOMENT;
  const approve = async () => {
    const req = changeFor(t, 'approve');
    if (busy || !req || fresh()) return;
    setBusy(true);
    setError('');
    const r = await window.rift.changeTodo(t.device, t.id, req);
    setBusy(false);
    if (r.ok) props.onTodo(t.device, r.data);
    else setError(r.error);
  };
  const brief = t.ask?.start?.request.text;
  return (
    <article
      ref={card}
      className={`ask${props.open ? '' : ' folded'}`}
      aria-label={t.title}
    >
      <button
        className="ask-h"
        aria-expanded={props.open}
        onClick={() => {
          flipped.current = true;
          props.onFlip();
        }}
      >
        <span className="ic">
          <i className="aw" />
        </span>
        <span className="grow">
          <b>{t.title}</b>
          <small>
            {props.open
              ? [askNote(t), props.where && `在「${props.where}」上`]
                  .filter(Boolean)
                  .join(' · ')
              : '等你批准'}
          </small>
        </span>
        <span className={`chev${props.open ? ' open' : ''}`}>
          <Icon name="chevron" size={12} />
        </span>
      </button>
      {props.open && (
        <div className="ask-b">
          {changed && (
            <p className="ask-new" role="status">
              内容刚改过，看一下最新的再决定
            </p>
          )}
          {t.text && (
            <div className="md">
              <Markdown text={t.text} />
            </div>
          )}
          <div className="ask-part risk">
            <b>为什么要你批准</b>
            <div className="md">
              <Markdown text={t.major ?? ''} />
            </div>
          </div>
          {t.why && (
            <div className="ask-part">
              <b>为什么要做</b>
              <div className="md">
                <Markdown text={t.why} />
              </div>
            </div>
          )}
          {brief && (
            <div className="ask-brief">
              <button aria-expanded={whole} onClick={() => setWhole(!whole)}>
                {whole ? '收起' : '看交给 Agent 的完整要求'}
              </button>
              {whole && (
                <div className="md">
                  <Markdown text={brief} />
                </div>
              )}
            </div>
          )}
          {error && (
            <div className="form-err" role="alert">
              {error}
            </div>
          )}
          <div className="acts">
            <button
              className="btn primary"
              disabled={busy || !props.online}
              onClick={() => void approve()}
            >
              批准
            </button>
            <button
              className="btn secondary"
              disabled={busy || !props.online}
              onClick={() => !fresh() && setDeclining(true)}
            >
              不批准
            </button>
            {props.onQuote && (
              <button className="btn ghost" onClick={props.onQuote}>
                <Icon name="quote" size={13} />
                引用
              </button>
            )}
          </div>
        </div>
      )}
      {declining && (
        <AskThing
          asking={{ thing: t, act: 'later' }}
          title={`不批准「${t.title}」？`}
          onCancel={() => setDeclining(false)}
          onDone={async (note, day) => {
            if (!props.online) return wentAway;
            const r = await window.rift.changeTodo(t.device, t.id, {
              version: t.version,
              state: 'later',
              note,
              remind_at: day,
            });
            if (!r.ok) return r.error;
            setDeclining(false);
            props.onTodo(t.device, r.data);
            return '';
          }}
        />
      )}
    </article>
  );
}

// Answered is what became of such a thing, where the user said it.
export function Answered(props: { answer: TodoAnswer; device: string }) {
  const { answer: a } = props;
  const { find, open } = useContext(OtherTasks);
  const there = a.task_id
    ? find(a.device_id || props.device, a.task_id)
    : undefined;
  const { text, bad } = settledText(a);
  return (
    <div className="answered">
      <span className={`ic${a.said === 'yes' && !bad ? ' done' : ' muted'}`}>
        <Icon name={bad ? 'alert' : a.said === 'yes' ? 'check' : 'close'} />
      </span>
      <span className="grow">
        <b>{a.title}</b>
        <small>{text}</small>
      </span>
      {there && <button onClick={() => open(there.key)}>打开会话</button>}
    </div>
  );
}
