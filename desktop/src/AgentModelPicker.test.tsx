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
      check={null}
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

  it('greys a model a running task cannot switch to and offers a new task for it', () => {
    const pending: ModelPick = { ...current, host: 'd_astra' };
    const html = render({
      check: (p) =>
        p.host
          ? { ok: false, note: '换到别的设备上的账号，要新开任务' }
          : { ok: true, note: '' },
      state: { agent: 'claude-code', open: { 'login:d_astra': true }, pending },
      onNewTask: () => {},
    });
    expect(html).toContain('title="换到别的设备上的账号，要新开任务"');
    expect(html).toContain('am-model off');
    expect(html).toContain('用「Claude Code · opus · Astra」新开任务');
  });

  it('has no effort row for agy', () => {
    const html = render({
      current: { ...current, agent: 'agy', effort: '' },
      state: { agent: 'agy', open: {}, pending: null },
    });
    expect(html).not.toContain('推理强度');
  });
});
