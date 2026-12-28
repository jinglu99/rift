import { describe, expect, it } from 'vitest';
import {
  firstSettings,
  searchSettings,
  visibleCategories,
} from '../../shared/settingsnav';

const ctx = {
  client: 'desktop' as const,
  projects: [
    {
      device: '',
      path: '/Users/chen/code/web',
      name: '网站前端',
      where: 'mbp',
    },
    { device: 'd2', path: '/srv/build', name: 'build', where: 'gpu-box' },
  ],
  devices: [{ id: 'd2', name: 'gpu-box' }],
};

describe('firstSettings', () => {
  it('opens in general', () => {
    expect(firstSettings()).toEqual({ cat: 'general' });
  });
});

describe('categories', () => {
  it('shows users only to admins', () => {
    expect(visibleCategories(false, 'desktop').map((c) => c.label)).toEqual([
      '通用',
      '界面',
      '项目',
      '任务和对话',
      '设备',
      'Agent 配置',
      '总管',
      '模型供应商',
      '环境变量',
      '记忆',
      '账号',
      '关于',
    ]);
    expect(visibleCategories(true, 'web').map((c) => c.label)).toEqual([
      '通用',
      '界面',
      '项目',
      '任务和对话',
      '设备',
      'Agent 配置',
      '总管',
      '模型供应商',
      '环境变量',
      '记忆',
      '账号',
      '用户',
      '关于',
    ]);
  });
});

describe('on the phone', () => {
  it('leaves out variables, whose values are typed in on a computer', () => {
    expect(visibleCategories(true, 'phone').map((c) => c.label)).not.toContain(
      '环境变量',
    );
    expect(
      searchSettings('凭证', { ...ctx, client: 'phone' }).map((r) => r.label),
    ).toEqual([]);
    expect(searchSettings('凭证', ctx).map((r) => r.label)).toEqual([
      '环境变量',
    ]);
  });
});

describe('searchSettings', () => {
  const tests: { query: string; labels: string[] }[] = [
    { query: '开机', labels: ['开机自动启动'] },
    { query: '换行', labels: ['发送消息'] },
    { query: '审批', labels: ['默认权限模式'] },
    { query: '最近', labels: ['“最近”保留多久'] },
    { query: '字体', labels: ['界面字体', '代码字体', '对话字号'] },
    { query: '背景', labels: ['背景颜色'] },
    { query: 'chats', labels: ['对话文件夹'] },
    { query: '工作区', labels: ['工作区位置'] },
    { query: 'worktree', labels: ['工作区位置'] },
    { query: 'ollama', labels: ['模型供应商'] },
    { query: '通知', labels: ['系统通知'] },
    { query: '提醒', labels: ['系统通知'] },
    {
      query: '脚本',
      labels: [
        '初始化脚本',
        '项目 Agent 启动环境',
        'Agent 启动环境（设备默认）',
      ],
    },
    {
      query: '代理',
      labels: ['项目 Agent 启动环境', 'Agent 启动环境（设备默认）'],
    },
    {
      query: 'proxy',
      labels: ['项目 Agent 启动环境', 'Agent 启动环境（设备默认）'],
    },
    { query: '加入', labels: ['添加服务器'] },
    { query: '分享', labels: ['分享设备'] },
    { query: '密码', labels: ['修改密码'] },
    { query: '版本', labels: ['版本'] },
    {
      query: 'CLAUDE',
      labels: [
        'Agent 默认模型',
        'Agent 登录状态',
        '导入 Claude Code 以前的记忆',
      ],
    },
    { query: '网站', labels: ['网站前端'] },
    { query: '/srv', labels: ['build'] },
    { query: 'gpu', labels: ['gpu-box'] },
    { query: '没有这一项', labels: [] },
    { query: '   ', labels: [] },
  ];
  for (const t of tests)
    it(`finds "${t.query}"`, () => {
      expect(searchSettings(t.query, ctx).map((r) => r.label)).toEqual(
        t.labels,
      );
    });

  it('goes straight into the project and device sub-pages', () => {
    expect(searchSettings('网站', ctx)[0]).toEqual({
      label: '网站前端',
      detail: '项目 · mbp',
      at: {
        cat: 'projects',
        project: { device: '', path: '/Users/chen/code/web' },
      },
    });
    expect(searchSettings('gpu-box', ctx).at(-1)?.at).toEqual({
      cat: 'devices',
      device: 'd2',
    });
  });

  it.each(['批量', '清理', '会话'])(
    'finds where to clean up tasks by %s',
    (q) => {
      expect(searchSettings(q, ctx).map((r) => r.at)).toContainEqual({
        cat: 'sessions',
      });
    },
  );

  // The desktop app has it for its own computer in 通用; the others are no computer themselves.
  it.each([
    ['desktop', 'general'],
    ['web', 'devices'],
    ['phone', 'devices'],
  ] as const)('finds keeping a computer awake on %s in %s', (client, cat) => {
    for (const q of ['唤醒', '睡眠', '休眠'])
      expect(searchSettings(q, { ...ctx, client }).map((r) => r.at)).toEqual([
        { cat },
      ]);
  });

  it('finds user management only for admins', () => {
    expect(searchSettings('邀请', ctx).map((r) => r.label)).toEqual([]);
    expect(
      searchSettings('邀请', { ...ctx, admin: true }).map((r) => r.label),
    ).toEqual(['邀请用户']);
  });

  it('names the category of a setting', () => {
    expect(searchSettings('开机', ctx)[0]).toMatchObject({
      detail: '通用',
      at: { cat: 'general' },
    });
  });
});

describe('searchSettings on the web', () => {
  const ctx = {
    client: 'desktop' as const,
    projects: [],
    devices: [],
  };
  it.each([
    ['后台', ['本机后台服务'], []],
    ['开机', ['开机自动启动'], []],
    ['对话文件夹', ['对话文件夹'], []],
    ['工作区位置', ['工作区位置'], []],
    ['添加项目', ['添加项目'], []],
    ['通知', ['系统通知'], ['系统通知']],
  ])('%s', (q, desktop, web) => {
    expect(searchSettings(q, ctx).map((r) => r.label)).toEqual(desktop);
    expect(
      searchSettings(q, { ...ctx, client: 'web' as const }).map((r) => r.label),
    ).toEqual(web);
  });
});

describe('searchSettings on the phone', () => {
  const ctx = { client: 'phone' as const, projects: [], devices: [] };
  it.each([
    ['开机', []],
    ['回车', []],
    ['字体', ['对话字号']],
    ['背景', ['背景颜色']],
    ['添加项目', ['添加项目']],
    ['通知', ['系统通知']],
  ])('%s', (q, found) => {
    expect(searchSettings(q, ctx).map((r) => r.label)).toEqual(found);
  });
});

describe('agent settings', () => {
  it('are found by the words people use for them, on the web too', () => {
    for (const q of [
      '推理强度',
      'effort',
      '默认模型',
      '技能',
      'mcp',
      '启动环境',
    ])
      expect(
        searchSettings(q, { ...ctx, client: 'web' as const }).map((r) => r.at),
      ).toContainEqual({ cat: 'agents' });
  });
});
