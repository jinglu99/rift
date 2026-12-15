import type { Step } from './state';
import type { Answers } from './types';

// AskUserQuestion and ExitPlanMode ask the user instead of acting; riftd always waits for them.
export const askTool = 'AskUserQuestion';
export const planTool = 'ExitPlanMode';
// EnterPlanMode is Claude asking to plan first; riftd turns it into an approval (decision 0046).
export const enterPlanTool = 'EnterPlanMode';

export type Option = { label: string; description: string };
export type Question = {
  question: string;
  header: string;
  multiSelect: boolean;
  options: Option[];
};

const str = (v: unknown) => (typeof v === 'string' ? v : '');

// questionsOf reads AskUserQuestion's input; a question without text is dropped.
export function questionsOf(input: Record<string, unknown>): Question[] {
  const qs = Array.isArray(input.questions) ? input.questions : [];
  const out: Question[] = [];
  for (const q of qs) {
    if (!q || typeof q !== 'object') continue;
    const r = q as Record<string, unknown>;
    if (!str(r.question)) continue;
    const opts = Array.isArray(r.options) ? r.options : [];
    out.push({
      question: str(r.question),
      header: str(r.header),
      multiSelect: r.multiSelect === true,
      options: opts
        .filter(
          (o): o is Record<string, unknown> => !!o && typeof o === 'object',
        )
        .map((o) => ({ label: str(o.label), description: str(o.description) }))
        .filter((o) => o.label),
    });
  }
  return out;
}

// Choice is what the user picked for one question; other is the "其他" option with its own words.
export type Choice = { picked: string[]; other: boolean; otherText: string };
export const emptyChoice: Choice = { picked: [], other: false, otherText: '' };

export function pickOption(q: Question, c: Choice, label: string): Choice {
  if (!q.multiSelect) return { ...c, picked: [label], other: false };
  const picked = c.picked.includes(label)
    ? c.picked.filter((l) => l !== label)
    : [...c.picked, label];
  return { ...c, picked };
}

export function pickOther(q: Question, c: Choice): Choice {
  if (!q.multiSelect) return { ...c, picked: [], other: true };
  return { ...c, other: !c.other };
}

export const setOtherText = (c: Choice, otherText: string): Choice => ({
  ...c,
  otherText,
});

// answerOf is the answer sent for one question; undefined until it is answered.
export function answerOf(
  q: Question,
  c: Choice,
): string | string[] | undefined {
  const own = c.otherText.trim();
  if (c.other && !own) return undefined;
  if (!q.multiSelect) return c.other ? own : c.picked[0];
  const all = c.other ? [...c.picked, own] : c.picked;
  return all.length ? all : undefined;
}

// buildAnswers is the answers riftd takes, or null while some question is unanswered.
export function buildAnswers(
  qs: Question[],
  choices: Choice[],
): Answers | null {
  if (!qs.length) return null;
  const out: Answers = {};
  for (const [i, q] of qs.entries()) {
    const a = answerOf(q, choices[i] ?? emptyChoice);
    if (a === undefined) return null;
    out[q.question] = a;
  }
  return out;
}

// skipMessage tells Claude the user dismissed the questions, so it carries on without them.
export const skipMessage =
  '用户跳过了这些问题，没有回答。请按你自己的判断继续。';

// reviseMessage is sent when the user asks for a better plan without saying how.
export const reviseMessage = '用户希望继续完善这个计划，请改进后再提交。';

// directMessage is sent when the user declines planning without saying more.
export const directMessage = '用户不需要计划，请直接开始做。';

export const planOf = (input: Record<string, unknown>) => str(input.plan);

// userStepStatus is what a 提问 or 计划 step says in the conversation instead of the generic run state.
export function userStepStatus(step: Step): string {
  const plan = step.tool === planTool;
  if (step.denied) {
    if (step.deniedBy !== 'user') return step.denied;
    return plan ? '已退回修改' : '已跳过';
  }
  if (step.isError) return '出错';
  if (step.result !== undefined || step.answers)
    return plan ? '已批准' : '已回答';
  if (step.state === 'running') return plan ? '等你确认' : '等你回答';
  return '没有完成';
}
