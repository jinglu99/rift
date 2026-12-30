import './line.css';
import { useState } from 'react';
import type { Thing } from '../../shared/board';
import { reachable, wentAway } from '../../shared/boardaway';
import {
  type Hands,
  type LineAct,
  lineActs,
  lineAway,
  lineSteps,
  stopsOf,
  stopText,
  waitsAs,
} from '../../shared/line';
import type { HandTask, Todo } from '../../shared/types';
import { AskThing } from './Board';
import { Icon } from './Icon';
import { Markdown } from './Markdown';
import { Menu } from './Menu';

// What waits for room to begin, and the notice that none of it does (decision 0270).

// Line is what there is to know about all that waits, and what it takes to change it.
export type Line = {
  // All that is shown of it, in order.
  lined: Thing[];
  hands: Hands[];
  online: (device: string) => boolean;
  deviceName: (device: string) => string;
  // A device answered a change with how the thing is now.
  onTodo: (device: string, t: Todo) => void;
  now: Date;
};

// useLine does what the user picks for something in the line; says is what to show of it instead of where it stands.
export function useLine(t: Thing, onTodo: Line['onTodo']) {
  const [busy, setBusy] = useState<LineAct | null>(null);
  const [error, setError] = useState('');
  const [aside, setAside] = useState(false);
  const act = async (a: LineAct) => {
    if (t.off) return;
    setError('');
    if (a === 'later') return setAside(true);
    if (busy) return;
    setBusy(a);
    const r =
      a === 'start'
        ? await window.rift.startTodo(t.device, t.id, t.version)
        : await window.rift.moveTodo(t.device, t.id, {
            version: t.version,
            move: a,
          });
    setBusy(null);
    if (r.ok) onTodo(t.device, r.data);
    else setError(r.error);
  };
  const dialog = aside && (
    <AskThing
      asking={{ thing: t, act: 'later' }}
      onCancel={() => setAside(false)}
      onDone={async (note, remind_at) => {
        if (t.off) return wentAway;
        const r = await window.rift.changeTodo(t.device, t.id, {
          version: t.version,
          note,
          state: 'later',
          remind_at,
        });
        if (!r.ok) return r.error;
        setAside(false);
        onTodo(t.device, r.data);
        return '';
      }}
    />
  );
  return {
    act,
    busy: !!busy,
    error,
    dialog,
    says: busy === 'start' ? '正在开始…' : '',
  };
}

// LineMore is the button beside something in the line with what there is to do about it.
export function LineMore(props: {
  t: Thing;
  line: Line;
  busy: boolean;
  onAct: (a: LineAct) => void;
}) {
  const { t, line } = props;
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  const acts = lineActs(t, line.lined, line.hands);
  return (
    <>
      <button
        className={`ln-more${at ? ' on' : ''}`}
        aria-label={`更多：${t.title}`}
        aria-haspopup="menu"
        aria-expanded={!!at}
        disabled={props.busy}
        onClick={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setAt(at ? null : { x: r.right - 200, y: r.bottom + 4 });
        }}
      >
        <Icon name="more" />
      </button>
      {at && (
        <Menu
          x={at.x}
          y={at.y}
          label={t.title}
          items={acts.map((a) => ({
            label: a.label,
            icon: a.icon,
            hint: a.hint,
            apart: a.apart,
            onPick: () => props.onAct(a.act),
          }))}
          onClose={() => setAt(null)}
        />
      )}
    </>
  );
}

// lineSays is what stands below the title of something in the line, and whether something is wrong with it.
export function lineSays(t: Thing, line: Line): { text: string; bad: boolean } {
  return reachable(t, line.online)
    ? { text: waitsAs(t, line.hands), bad: !!t.queue?.stuck }
    : { text: lineAway(line.deviceName(t.device)), bad: false };
}

// LinedCard is something in the line among the cards.
export function LinedCard(props: {
  t: Thing;
  line: Line;
  on: boolean;
  onOpen: () => void;
}) {
  const { t, line } = props;
  const { act, busy, dialog, says, ...last } = useLine(t, line.onTodo);
  const { text, bad } = lineSays(t, line);
  const online = reachable(t, line.online);
  // Why it could not be changed is old news once its device is away.
  const error = online && last.error;
  const wrong = !!error || (bad && !says);
  return (
    <article className={`bd-card slim lined${props.on ? ' on' : ''}`}>
      <button className="bd-card-open" onClick={props.onOpen}>
        <b>{t.title}</b>
        <small
          className={wrong ? 'bad' : undefined}
          role={error ? 'alert' : undefined}
        >
          {wrong ? (
            <Icon name="alert" size={13} />
          ) : online && !says ? (
            <i className="n">{(t.queue?.ahead ?? 0) + 1}</i>
          ) : (
            <i className="bd-dash" />
          )}
          <span>{error || says || text}</span>
        </small>
      </button>
      {online && <LineMore t={t} line={line} busy={busy} onAct={act} />}
      {dialog}
    </article>
  );
}

// LineSteps is where something in the line stands, on its own page; says goes before that.
export function LineSteps(props: { t: Thing; line: Line; says: string }) {
  const { t, line } = props;
  const online = reachable(t, line.online);
  const { who, sent, at, bad, next } = lineSteps(
    t,
    line.lined,
    line.hands,
    line.now,
  );
  return (
    <>
      <ul className="bd-steps lined" aria-label="进展">
        <li className="done">
          <Icon name="check" size={13} />
          {sent}
        </li>
        <li className={bad ? 'bad' : 'on'}>
          {bad ? <Icon name="alert" size={13} /> : <i className="bd-dash" />}
          {props.says || at}
        </li>
        {(next || !online) && (
          <li>
            <i className="bd-dash" />
            {online ? next : lineAway(line.deviceName(t.device))}
          </li>
        )}
      </ul>
      <Asked t={t} who={who} />
    </>
  );
}

// Asked is all that a boss wrote of what is to be done; it is kept while that waits, and after it was taken out.
export function Asked({ t, who }: { t: Thing; who: string }) {
  const text = t.queue?.start.request.text;
  return (
    text && (
      <details className="bd-more">
        <summary>
          <Icon name="chevron" size={12} />
          {who}写的完整要求
        </summary>
        <div className="md">
          <Markdown text={text} />
        </div>
      </details>
    )
  );
}

// StopCards says above all else why nothing begins by itself, with the way to have it go on.
export function StopCards(props: {
  hands: Hands[];
  lined: Thing[];
  now: Date;
  onOpenTask: (t: HandTask, device: string) => void;
}) {
  return props.hands.flatMap((h) =>
    stopsOf(h).map((s) => {
      const [broke] = s.tasks ?? [];
      const says = stopText(s, h, props.lined, props.now);
      return (
        <StopCard
          key={`${h.device} ${h.category_id} ${s.why} ${s.at ?? ''}`}
          {...says}
          own={s.why === 'user'}
          go={async () => {
            const r = await window.rift.setQueue(h.device, h.category_id, true);
            return r.ok ? '' : r.error;
          }}
          onLook={broke && (() => props.onOpenTask(broke, h.device))}
        />
      );
    }),
  );
}

function StopCard(props: {
  title: string;
  text: string;
  // The user did it themselves.
  own: boolean;
  // Resolves with why it did not work, or ''.
  go: () => Promise<string>;
  onLook?: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  return (
    <section className="stopq" aria-label={props.title}>
      <span className={props.own ? 'ic muted' : 'ic err'}>
        <Icon name={props.own ? 'square' : 'alert'} size={16} />
      </span>
      <div className="w">
        <b>{props.title}</b>
        <small>{props.text}</small>
        {error && (
          <small className="bad" role="alert">
            {error}
          </small>
        )}
      </div>
      <div className="a">
        {props.onLook && (
          <button className="btn sm primary" onClick={props.onLook}>
            去看看
          </button>
        )}
        <button
          className={`btn sm ${props.onLook ? 'secondary' : 'primary'}`}
          disabled={busy}
          onClick={() => {
            setBusy(true);
            void props.go().then((e) => {
              setError(e);
              setBusy(false);
            });
          }}
        >
          接着开始
        </button>
      </div>
    </section>
  );
}
