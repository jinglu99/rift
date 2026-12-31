import './bossreply.css';
import { useContext, useMemo } from 'react';
import {
  type SaidFor,
  type Foot,
  laterParts,
  laterText,
  replyParts,
} from '../../shared/bossreply';
import type { Mark } from '../../shared/progress';
import type { Quote } from '../../shared/quote';
import { hideTasks } from '../../shared/tasklink';
import type { AskedWords, Avatar } from '../../shared/types';
import { OtherTasks, TaskButton } from './Bosses';
import { Face } from './Face';
import { Icon } from './Icon';
import { Markdown } from './Markdown';
import { AskedCards } from './Quotes';

export type Speaker = { name: string; avatar?: Avatar };

// BossReply is what a boss says in one go: each thing it reports in a bubble of its own (decision 0239). The whole keeps
// the key of the block, by which it is found and counts as read.
export function BossReply(props: {
  k: string;
  text: string;
  device: string;
  // Who speaks, where that has to be said.
  speaker?: Speaker;
  // Why the user hears of it, which stands in place of who speaks.
  mark?: Mark;
  // Puts all but a few of many things behind a line, which shows the rest.
  onRest?: () => void;
  // Quotes one part of it.
  onQuote?: (part: string) => void;
  // What the user had asked for, and the way to where they did.
  asks?: SaidFor;
  taskId?: string;
  onOpen?: (q: Quote) => void;
}) {
  const { text, speaker, device, onQuote, asks } = props;
  const { find } = useContext(OtherTasks);
  const cut = useMemo(() => replyParts(text), [text]);
  const lead = cut ? cut.lead : text;
  const later = props.onRest && cut ? laterParts(cut.parts) : undefined;
  const asked = (words?: AskedWords[]) =>
    words && (
      <AskedCards
        words={words}
        home={{ device, id: props.taskId ?? '' }}
        onOpen={props.onOpen}
      />
    );
  return (
    <div className="say reply" data-key={props.k}>
      {props.mark && <Marked mark={props.mark} />}
      {speaker && !props.mark && (
        <div className="reply-who">
          <Face name={speaker.name} avatar={speaker.avatar} size={22} />
          {speaker.name}
        </div>
      )}
      {lead.trim() && (
        <div className="bubble">
          {asked(asks?.all)}
          <div className="md">
            <Markdown text={hideTasks(lead)} />
          </div>
        </div>
      )}
      {cut?.parts.map((p, i) =>
        later?.has(i) ? null : (
          <section key={i} className="bubble" aria-label={p.title}>
            {asked(asks?.parts?.[i])}
            <div className="bubble-h">
              <h3>{p.title}</h3>
              {onQuote && (
                <button
                  className="q-act"
                  aria-label="引用这一件"
                  title="只引用这一件"
                  onClick={() => onQuote(p.text)}
                >
                  <Icon name="quote" size={13} />
                </button>
              )}
              <TaskButton ids={p.ids} find={(id) => find(device, id)} />
            </div>
            {p.body && (
              <div className="md">
                <Markdown text={hideTasks(p.body)} />
              </div>
            )}
          </section>
        ),
      )}
      {cut && !!later?.size && (
        <button className="reply-rest" onClick={props.onRest}>
          <i aria-hidden />
          <span>{laterText(cut.parts, later)}</span>
          <Icon name="chevron" size={12} />
        </button>
      )}
    </div>
  );
}

function Marked({ mark }: { mark: Mark }) {
  return (
    <div className={`reply-mark${mark.bad ? ' bad' : ''}`}>
      {mark.bad ? <Icon name="alert" size={14} /> : <i aria-hidden />}
      {mark.text}
    </div>
  );
}

// BossFoot is what the line at the end of a turn of a boss leads on to.
export function BossFoot(props: {
  foot: Foot;
  device: string;
  // Missing while the turn has no answer.
  quote?: { busy: boolean; go: () => void };
}) {
  const { foot, quote } = props;
  const { find } = useContext(OtherTasks);
  if (!quote) return null;
  return (
    <>
      <button
        className="q-all"
        aria-label={foot.several ? undefined : '引用这次回复'}
        title="引用这次回复"
        disabled={quote.busy}
        onClick={quote.go}
      >
        <Icon name="quote" size={13} />
        {foot.several ? '引用全部' : '引用'}
      </button>
      {foot.task && (
        <TaskButton ids={[foot.task]} find={(id) => find(props.device, id)} />
      )}
    </>
  );
}
