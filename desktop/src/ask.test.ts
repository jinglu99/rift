import { describe, expect, it } from 'vitest';
import type { Step } from '../../shared/state';
import {
  answerOf,
  buildAnswers,
  type Choice,
  emptyChoice,
  planOf,
  pickOption,
  pickOther,
  questionsOf,
  setOtherText,
  userStepStatus,
} from '../../shared/ask';

const input = {
  questions: [
    {
      question: '用哪种数据库？',
      header: '数据库',
      multiSelect: false,
      options: [
        { label: 'SQLite', description: '单文件' },
        { label: 'Postgres', description: '要部署' },
      ],
    },
    {
      question: '要哪些功能？',
      header: '功能',
      multiSelect: true,
      options: [{ label: '登录' }, { label: '搜索' }, { label: '导出' }],
    },
  ],
};
const [single, multi] = questionsOf(input);

describe('questionsOf', () => {
  it('reads questions and tolerates missing fields', () => {
    expect(single.header).toBe('数据库');
    expect(single.options[1]).toEqual({
      label: 'Postgres',
      description: '要部署',
    });
    expect(multi.multiSelect).toBe(true);
    expect(multi.options[0].description).toBe('');
    expect(questionsOf({})).toEqual([]);
    expect(questionsOf({ questions: [{ header: 'x' }, 3] })).toEqual([]);
  });
});

describe('choosing', () => {
  it('single choice keeps one option and drops other', () => {
    let c = pickOption(single, emptyChoice, 'SQLite');
    c = pickOption(single, c, 'Postgres');
    expect(answerOf(single, c)).toBe('Postgres');
    c = pickOther(single, c);
    expect(c.picked).toEqual([]);
    expect(answerOf(single, c)).toBeUndefined();
    c = setOtherText(c, '  MySQL ');
    expect(answerOf(single, c)).toBe('MySQL');
    c = pickOption(single, c, 'SQLite');
    expect(c.other).toBe(false);
    expect(answerOf(single, c)).toBe('SQLite');
  });

  it('multi choice toggles options and adds other text', () => {
    let c: Choice = pickOption(multi, emptyChoice, '登录');
    c = pickOption(multi, c, '导出');
    c = pickOption(multi, c, '登录');
    expect(answerOf(multi, c)).toEqual(['导出']);
    c = pickOther(multi, c);
    expect(answerOf(multi, c)).toBeUndefined();
    c = setOtherText(c, '通知');
    expect(answerOf(multi, c)).toEqual(['导出', '通知']);
    c = pickOther(multi, c);
    expect(answerOf(multi, c)).toEqual(['导出']);
    expect(answerOf(multi, pickOption(multi, c, '导出'))).toBeUndefined();
  });

  it('submits only when every question is answered', () => {
    const qs = [single, multi];
    const a = pickOption(single, emptyChoice, 'SQLite');
    expect(buildAnswers(qs, [a, emptyChoice])).toBeNull();
    expect(buildAnswers(qs, [a])).toBeNull();
    const b = pickOption(multi, emptyChoice, '搜索');
    expect(buildAnswers(qs, [a, b])).toEqual({
      '用哪种数据库？': 'SQLite',
      '要哪些功能？': ['搜索'],
    });
    expect(buildAnswers([], [])).toBeNull();
  });
});

describe('planOf', () => {
  it('reads the plan text', () => {
    expect(planOf({ plan: '## 计划' })).toBe('## 计划');
    expect(planOf({})).toBe('');
  });
});

describe('userStepStatus', () => {
  const step = (over: Partial<Step>): Step => ({
    kind: 'tool',
    key: '1',
    id: 'u1',
    tool: 'AskUserQuestion',
    input: {},
    state: 'running',
    ...over,
  });
  it('says how a question or plan ended', () => {
    expect(userStepStatus(step({}))).toBe('等你回答');
    expect(userStepStatus(step({ tool: 'ExitPlanMode' }))).toBe('等你确认');
    expect(userStepStatus(step({ answers: { q: 'a' } }))).toBe('已回答');
    expect(userStepStatus(step({ denied: '你拒绝了', deniedBy: 'user' }))).toBe(
      '已跳过',
    );
    expect(
      userStepStatus(
        step({ tool: 'ExitPlanMode', denied: '你拒绝了', deniedBy: 'user' }),
      ),
    ).toBe('已退回修改');
    expect(
      userStepStatus(
        step({ denied: '任务中断，已拒绝', deniedBy: 'interrupt' }),
      ),
    ).toBe('任务中断，已拒绝');
    expect(
      userStepStatus(
        step({ tool: 'ExitPlanMode', result: 'ok', state: 'done' }),
      ),
    ).toBe('已批准');
    expect(userStepStatus(step({ state: 'stopped' }))).toBe('没有完成');
    expect(userStepStatus(step({ isError: true, result: 'x' }))).toBe('出错');
  });
});
