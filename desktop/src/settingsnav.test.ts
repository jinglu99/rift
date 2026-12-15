import { describe, expect, it } from 'vitest';
import { categories, firstSettings, searchSettings } from './settingsnav';

const ctx = {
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
  it('opens in general once joined and in account before', () => {
    expect(firstSettings(true)).toEqual({ cat: 'general' });
    expect(firstSettings(false)).toEqual({ cat: 'account' });
  });
});

describe('categories', () => {
  it('does not show users before accounts exist', () => {
    expect(categories.map((c) => c.label)).toEqual([
      '通用',
      '项目',
      '设备',
      '账号',
      '关于',
    ]);
  });
});

describe('searchSettings', () => {
  const tests: { query: string; labels: string[] }[] = [
    { query: '开机', labels: ['开机自动启动'] },
    { query: '通知', labels: ['系统通知'] },
    { query: '提醒', labels: ['系统通知'] },
    { query: '脚本', labels: ['初始化脚本'] },
    { query: '加入', labels: ['添加设备', '服务端'] },
    { query: '版本', labels: ['版本'] },
    { query: 'CLAUDE', labels: ['Agent 登录状态'] },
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

  it('names the category of a setting', () => {
    expect(searchSettings('开机', ctx)[0]).toMatchObject({
      detail: '通用',
      at: { cat: 'general' },
    });
  });
});
