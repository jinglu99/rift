import { useEffect, useMemo } from 'react';
import {
  buildAnswers,
  type Choice,
  emptyChoice,
  pickOption,
  pickOther,
  type Question,
  questionsOf,
  setOtherText,
} from '../../shared/ask';
import type { Step } from '../../shared/state';
import type { Answers } from '../../shared/types';
import { useDraft } from './drafts';
import './cards.css';

function QuestionBlock(props: {
  q: Question;
  choice: Choice;
  onChange: (c: Choice) => void;
}) {
  const { q, choice } = props;
  const role = q.multiSelect ? 'checkbox' : 'radio';
  return (
    <div className="ask-q" role="group" aria-label={q.question}>
      <div className="ask-head">
        {q.header && <span className="ask-tag">{q.header}</span>}
        <span className="ask-text">{q.question}</span>
        {q.multiSelect && <small>可多选</small>}
      </div>
      <div className="ask-opts">
        {q.options.map((o) => {
          const on = choice.picked.includes(o.label);
          return (
            <button
              key={o.label}
              role={role}
              aria-checked={on}
              className={`ask-opt${on ? ' on' : ''}`}
              onClick={() => props.onChange(pickOption(q, choice, o.label))}
            >
              <i className={q.multiSelect ? 'sq' : 'dot'} aria-hidden />
              <span className="l">{o.label}</span>
              {o.description && <span className="d">{o.description}</span>}
            </button>
          );
        })}
        <button
          role={role}
          aria-checked={choice.other}
          className={`ask-opt${choice.other ? ' on' : ''}`}
          onClick={() => props.onChange(pickOther(q, choice))}
        >
          <i className={q.multiSelect ? 'sq' : 'dot'} aria-hidden />
          <span className="l">其他</span>
          <span className="d">自己写一句</span>
        </button>
        {choice.other && (
          <input
            className="ask-own"
            autoFocus
            aria-label={`其他：${q.question}`}
            placeholder="写下你的回答"
            value={choice.otherText}
            onChange={(e) =>
              props.onChange(setOtherText(choice, e.target.value))
            }
          />
        )}
      </div>
    </div>
  );
}

// AskCard is where the user answers Claude's AskUserQuestion; every question must be answered to submit.
export function AskCard(props: {
  // Which request it is, to keep what is picked and written while the user is on another page.
  on: string;
  input: Record<string, unknown>;
  more: number;
  disabled: boolean;
  onSubmit: (answers: Answers) => void;
  onSkip: () => void;
}) {
  const qs = useMemo(() => questionsOf(props.input), [props.input]);
  const [choices, setChoices] = useDraft<Choice[]>(
    `ask ${props.on}`,
    qs.map(() => emptyChoice),
  );
  const answers = buildAnswers(qs, choices);
  const ready = !!answers && !props.disabled;
  const submit = () => {
    if (answers && !props.disabled) props.onSubmit(answers);
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Enter' && e.metaKey && !e.isComposing) {
        e.preventDefault();
        submit();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  return (
    <div className="dock-perm dock-card" role="region" aria-label="提问">
      <span className="ic" style={{ height: 20 }}>
        <i className="aw" />
      </span>
      <div style={{ minWidth: 0 }}>
        <div className="h">
          Claude 有问题想问你
          <small>
            任务暂停中，等你回答
            {props.more > 0 ? `（还有 ${props.more} 个）` : ''}
          </small>
        </div>
        <div className="card-body">
          {qs.map((q, i) => (
            <QuestionBlock
              key={q.question}
              q={q}
              choice={choices[i] ?? emptyChoice}
              onChange={(c) =>
                setChoices((cs) => cs.map((x, j) => (j === i ? c : x)))
              }
            />
          ))}
        </div>
        <div className="acts">
          <button className="btn primary" onClick={submit} disabled={!ready}>
            提交回答<span className="kbd">⌘↵</span>
          </button>
          <span style={{ flex: 1 }} />
          <button
            className="btn ghost"
            onClick={props.onSkip}
            disabled={props.disabled}
          >
            跳过
          </button>
        </div>
      </div>
    </div>
  );
}

const shown = (a: string | string[] | undefined) =>
  Array.isArray(a) ? a.join('、') : a;

// AskStepBody is the expanded 提问 step: each question with what the user answered.
export function AskStepBody({ step }: { step: Step }) {
  const qs = questionsOf(step.input);
  return (
    <div className="step-qa">
      {qs.map((q) => (
        <div key={q.question} className="qa">
          <div className="q">{q.question}</div>
          <div className="a">
            {shown(step.answers?.[q.question]) ??
              (step.denied ? '没有回答' : '等你回答')}
          </div>
        </div>
      ))}
    </div>
  );
}
