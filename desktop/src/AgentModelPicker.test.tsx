import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { ModelPick, PickPlace } from '../../shared/agentpick';
import type { Info } from '../../shared/types';
import { ModelMenuBody } from './AgentModelPicker';

const info = (name: string, models: string[]): Info =>
  ({
    device_id: name,
    name,
    agents: [
      {
        kind: 'claude-code',
        installed: true,
        logged_in: true,
        models: models.map((id) => ({ id })),
      },
      { kind: 'agy', installed: false, logged_in: false },
    ],
  }) as unknown as Info;

const place: PickPlace = {
  execName: '这台电脑',
  hosts: [
    { id: '', name: '同执行设备', info: info('Mac', ['opus', 'sonnet']) },
    { id: 'd_astra', name: 'Astra', info: info('Astra', ['opus']) },
  ],
  providers: null,
  web: false,
};

const current: ModelPick = {
  agent: 'claude-code',
  host: '',
  provider_id: '',
  model: 'opus',
  effort: 'high',
};

const render = (over: Partial<Parameters<typeof ModelMenuBody>[0]> = {}) =>
  renderToStaticMarkup(
    <ModelMenuBody
      place={place}
      prefs={[]}
      current={current}
      way={null}
      onPick={() => {}}
      onEffort={() => {}}
      onManage={() => {}}
      state={{ agent: 'claude-code', open: {}, pending: null }}
      setState={() => {}}
      {...over}
    />,
  );

describe('ModelMenuBody', () => {
  it('lists models by quota with other devices folded, and the effort row', () => {
    const html = render();
    expect(html).toContain('这台电脑上登录的账号');
    expect(html).toContain('Astra 上登录的账号');
    expect(html).toMatch(
      /aria-label="Astra 上登录的账号"><button[^>]*aria-expanded="false"/,
    );
    expect(html.match(/class="am-model"/g)).toHaveLength(2);
    expect(html).toContain('推理强度');
    expect(html).toContain('未安装');
  });

  it('greys a model the task cannot have and offers a new task for it', () => {
    const pending: ModelPick = { ...current, host: 'd_astra' };
    const html = render({
      way: (p) =>
        p.host
          ? { go: 'no', note: '换到别的设备上的账号，要新开任务' }
          : { go: 'now' },
      state: { agent: 'claude-code', open: { 'login:d_astra': true }, pending },
      onNewTask: () => {},
    });
    expect(html).toContain('title="换到别的设备上的账号，要新开任务"');
    expect(html).toContain('am-model off');
    expect(html).toContain('另开一个任务');
    expect(html).not.toContain('换过去');
  });

  it('says what a switch comes to before it takes the word for it', () => {
    const pending: ModelPick = { ...current, model: 'sonnet' };
    const html = render({
      way: () => ({
        go: 'ask',
        title: '换成 Antigravity 接着做？',
        facts: [
          { strong: '前面的对话会发给 Google', text: '，包括你贴过的内容' },
        ],
        agent: true,
      }),
      state: { agent: 'claude-code', open: {}, pending },
      onNewTask: () => {},
    });
    expect(html).toContain('<b>前面的对话会发给 Google</b>，包括你贴过的内容');
    expect(html).toContain('换过去');
    expect(html).toContain('另开一个任务');
    expect(html).toContain('发下一句话时才交接');
    // The settings below wait until that is answered.
    expect(html).not.toContain('推理强度');
  });

  it('leads to what is in the way', () => {
    const html = render({
      way: () => ({
        go: 'no',
        title: 'Claude Code 正在回答',
        note: '等它答完，或者先让它停下，再换。',
        act: 'stop',
      }),
      state: {
        agent: 'claude-code',
        open: {},
        pending: { ...current, model: 'sonnet' },
      },
      onAct: () => {},
      onNewTask: () => {},
    });
    expect(html).toContain('>停下</button>');
    expect(html).not.toContain('另开一个任务');
  });

  it('has only the agent of a boss, and says why', () => {
    const html = render({
      only: { agent: 'claude-code', note: '总管目前只能用 Claude Code。' },
    });
    expect(html).not.toContain('Antigravity');
    expect(html).toContain('总管目前只能用 Claude Code。');
  });

  it('has no effort row for agy', () => {
    const html = render({
      current: { ...current, agent: 'agy', effort: '' },
      state: { agent: 'agy', open: {}, pending: null },
    });
    expect(html).not.toContain('推理强度');
  });
});
