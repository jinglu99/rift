import './took.css';
import { type ReactNode, useContext, useState } from 'react';
import type { Thing } from '../../shared/board';
import type { Quote } from '../../shared/quote';
import {
  longHead,
  notTakenBack,
  SWEEP,
  sweepAll,
  TAKE_BACK,
  takenHead,
  takenHow,
  theWords,
  wordsQuote,
} from '../../shared/settled';
import type { SettledNote, TodoWords } from '../../shared/types';
import { OtherTasks } from './Bosses';
import { Icon } from './Icon';

// Took is what a boss took off the board by the user's words, below what it said in that turn: which things, by which
// words and where they went, each to be taken back (decision 0271).
export function Took(props: {
  notes: SettledNote[];
  device: string;
  taskId: string;
  onOpen?: (q: Quote) => void;
}) {
  const { notes, onOpen } = props;
  return (
    <section className="took" aria-label={takenHead(notes.length)}>
      <header>
        <span className="ic muted">
          <Icon name="check" />
        </span>
        <b>{takenHead(notes.length)}</b>
      </header>
      {notes.map((n) => (
        <TookRow
          key={n.id}
          n={n}
          device={props.device}
          onWords={onOpen && (() => onOpen(wordsQuote(n.words, props.taskId)))}
        />
      ))}
    </section>
  );
}

function TookRow(props: {
  n: SettledNote;
  device: string;
  onWords?: () => void;
}) {
  const { n } = props;
  const { taken, takeBack, openThing } = useContext(OtherTasks);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const now = taken?.(n, props.device);
  const thing = now?.thing;
  const back = async () => {
    if (!thing || !takeBack || busy) return;
    setBusy(true);
    const why = await takeBack(thing);
    setError(why === null ? '' : notTakenBack(why));
    setBusy(false);
  };
  return (
    <div className="tkr">
      <span className="grow">
        {thing && openThing ? (
          <button className="tkr-b" onClick={() => openThing(thing)}>
            {thing.title || n.title}
          </button>
        ) : (
          <b>{n.title}</b>
        )}
        <small>
          {`你说“${n.words.text}”`}
          {props.onWords && (
            <button className="words" onClick={props.onWords}>
              {theWords}
            </button>
          )}
        </small>
        {error && (
          <small className="bad" role="alert">
            {error}
          </small>
        )}
      </span>
      {now && (
        <span className="tkr-end">
          <em>{now.state}</em>
          {now.back && (
            <button
              className="btn sm secondary"
              aria-label={`${TAKE_BACK}：${n.title}`}
              disabled={busy}
              onClick={() => void back()}
            >
              {TAKE_BACK}
            </button>
          )}
        </span>
      )}
    </div>
  );
}

// LongRead is what the user read before Rift took such things away by itself, in one line: children are the rows of it, for
// them to see which those are before they have all of it go.
export function LongRead(props: { list: Thing[]; children: ReactNode }) {
  const { list } = props;
  const { change } = useContext(OtherTasks);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  if (list.length === 0) return null;
  const sweep = async () => {
    if (busy || !change) return;
    setBusy(true);
    setError(await sweepAll(list, change));
    setBusy(false);
  };
  return (
    <div className="lread">
      <div className="lread-h">
        <button aria-expanded={open} onClick={() => setOpen(!open)}>
          <span className={`chev${open ? ' open' : ''}`}>
            <Icon name="chevron" size={12} />
          </span>
          <span className="grow">{longHead(list.length)}</span>
        </button>
        <button
          className="btn sm secondary"
          disabled={busy}
          onClick={() => void sweep()}
        >
          {SWEEP}
        </button>
      </div>
      {error && (
        <p className="bad" role="alert">
          {error}
        </p>
      )}
      {open && props.children}
    </div>
  );
}

// TakenPart says on the page of a thing how it was taken away for the user.
export function TakenPart(props: { t: Thing; now: Date }) {
  const { t, now } = props;
  const { find, toWords } = useContext(OtherTasks);
  const [error, setError] = useState('');
  const w = t.settled?.words;
  const talk = w && find(w.device_id || t.device, w.chat_id);
  const how = takenHow(t, now, talk?.role === 'boss_chat');
  if (!how) return null;
  const lead = (words: TodoWords) => setError(toWords?.(words, t.device) ?? '');
  return (
    <div className="bd-part">
      <b>{how.name}</b>
      {how.words && (
        <blockquote className="tk-q">
          <p>{how.words.text}</p>
          <small>
            {how.words.where}
            {w && toWords && (
              <button className="words" onClick={() => lead(w)}>
                {theWords}
              </button>
            )}
          </small>
        </blockquote>
      )}
      <p className="tk-by">{how.text}</p>
      {error && (
        <p className="bd-say bad" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}
