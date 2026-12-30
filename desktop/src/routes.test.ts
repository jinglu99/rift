import { describe, expect, it } from 'vitest';
import type { DeviceSettings } from '../../shared/types';
import { type Route, routes } from '../../shared/routes';

const T = '/v1/devices/n%2F1/v1/tasks/t%201';

describe('routes', () => {
  const cases: [
    string,
    Route | string | null | (Route | null)[],
    Route | string | null | (Route | null)[],
  ][] = [
    ['info', routes.info(), { method: 'GET', path: '/v1/info' }],
    [
      'device agent env on another device',
      routes.deviceAgentEnv('n/1'),
      { method: 'GET', path: '/v1/devices/n%2F1/v1/agent-env' },
    ],
    [
      'set device agent env locally',
      routes.setDeviceAgentEnv('', {
        agents: { 'claude-code': 'export HTTPS_PROXY=http://127.0.0.1:7890' },
      }),
      {
        method: 'PUT',
        path: '/v1/agent-env',
        body: {
          agents: { 'claude-code': 'export HTTPS_PROXY=http://127.0.0.1:7890' },
        },
      },
    ],
    [
      'test agent env on another device',
      routes.testAgentEnv('n/1', {
        agent: 'claude-code',
        scope: 'project',
        project_path: '/srv/a',
        script: 'export FOO=1',
      }),
      {
        method: 'POST',
        path: '/v1/devices/n%2F1/v1/agent-env/test',
        body: {
          agent: 'claude-code',
          scope: 'project',
          project_path: '/srv/a',
          script: 'export FOO=1',
        },
      },
    ],
    [
      'update project preserves agent_startup_env when present',
      routes.updateProject('n/1', {
        path: '/srv/a',
        name: 'A',
        init_script: '',
        agent_startup_env: { 'claude-code': { script: 'export X=1' } },
      }),
      {
        method: 'PUT',
        path: '/v1/devices/n%2F1/v1/projects',
        body: {
          path: '/srv/a',
          name: 'A',
          init_script: '',
          agent_startup_env: { 'claude-code': { script: 'export X=1' } },
        },
      },
    ],
    [
      'update project with who it is grouped with',
      routes.updateProject('', {
        path: '/srv/a',
        name: 'A',
        init_script: '',
        group: { mode: 'with', device_id: 'd1', path: '/srv/b' },
      }),
      {
        method: 'PUT',
        path: '/v1/projects',
        body: {
          path: '/srv/a',
          name: 'A',
          init_script: '',
          group: { mode: 'with', device_id: 'd1', path: '/srv/b' },
        },
      },
    ],
    [
      "a project group's default branch, also when it is cleared",
      routes.updateProject('', {
        path: '/srv/a',
        name: '',
        init_script: '',
        default_branch: '',
      }),
      {
        method: 'PUT',
        path: '/v1/projects',
        body: { path: '/srv/a', name: '', init_script: '', default_branch: '' },
      },
    ],
    [
      'a search for branches',
      routes.worktreeBranches('n/1', '/w d', '城市 a&b', 'name'),
      {
        method: 'GET',
        path: '/v1/devices/n%2F1/v1/worktree-branches?workdir=%2Fw%20d&q=%E5%9F%8E%E5%B8%82%20a%26b&sort=name',
      },
    ],
    [
      'a new project group on another device',
      routes.addRepos('n/1', { name: 'dev', urls: ['git@h:a/b'] }),
      {
        method: 'POST',
        path: '/v1/devices/n%2F1/v1/project-repos',
        body: { name: 'dev', urls: ['git@h:a/b'] },
      },
    ],
    [
      'a repository that is not to be downloaded after all',
      routes.removeRepo('', { path: '/srv/dev', name: 'b' }),
      {
        method: 'DELETE',
        path: '/v1/project-repos',
        body: { path: '/srv/dev', name: 'b' },
      },
    ],
    [
      'the rules of a project group on another device',
      routes.projectRules('n/1', '/srv/a b'),
      {
        method: 'GET',
        path: '/v1/devices/n%2F1/v1/project-rules?path=%2Fsrv%2Fa%20b',
      },
    ],
    [
      'saving rules sends which content they replace, and nothing else that was passed along',
      routes.saveProjectRules('', {
        path: '/srv/dev',
        file: 'AGENTS.md',
        text: '# x\n',
        version: 'v1',
        extra: 1,
      } as Parameters<typeof routes.saveProjectRules>[1]),
      {
        method: 'PUT',
        path: '/v1/project-rules',
        body: {
          path: '/srv/dev',
          file: 'AGENTS.md',
          text: '# x\n',
          version: 'v1',
        },
      },
    ],
    [
      'emptying rules says so',
      routes.saveProjectRules('', {
        path: '/srv/dev',
        file: 'CLAUDE.md',
        text: '',
        version: 'v1',
        clear: true,
      }),
      {
        method: 'PUT',
        path: '/v1/project-rules',
        body: {
          path: '/srv/dev',
          file: 'CLAUDE.md',
          text: '',
          version: 'v1',
          clear: true,
        },
      },
    ],
    [
      'folders from the home of another device',
      routes.folders('n/1', ''),
      { method: 'GET', path: '/v1/devices/n%2F1/v1/folders' },
    ],
    [
      'folders inside a path',
      routes.folders('n/1', '/home/a b&c'),
      {
        method: 'GET',
        path: '/v1/devices/n%2F1/v1/folders?path=%2Fhome%2Fa%20b%26c',
      },
    ],
    [
      'add a project on another device',
      routes.addWorkdirAt('n/1', '/home/x'),
      {
        method: 'POST',
        path: '/v1/devices/n%2F1/v1/workdirs',
        body: { path: '/home/x' },
      },
    ],
    [
      'login keeps only login fields',
      routes.login({
        login: 'a',
        password: 'p',
        extra: 1,
      } as unknown as Parameters<typeof routes.login>[0]),
      {
        method: 'POST',
        path: '/v1/login',
        body: { login: 'a', password: 'p' },
      },
    ],
    [
      'try direct',
      routes.setTryDirect('yes'),
      { method: 'PUT', path: '/v1/account/direct', body: { try_direct: true } },
    ],
    [
      'server allowlisted',
      routes.server('DELETE', 'devices/d_1'),
      { method: 'DELETE', path: '/v1/account/server/devices/d_1' },
    ],
    ['server refused', routes.server('POST', 'token'), null],
    [
      'library of another device',
      routes.extensions('n/1'),
      { method: 'GET', path: '/v1/devices/n%2F1/v1/extensions' },
    ],
    [
      'scan this device',
      routes.scanExtensions(''),
      { method: 'GET', path: '/v1/extensions/scan' },
    ],
    [
      'import keeps only string ids',
      routes.importExtensions('', ['a', 1]),
      {
        method: 'POST',
        path: '/v1/extensions/import',
        body: { ids: ['a', '1'] },
      },
    ],
    [
      'copy from another device',
      routes.importExtensionsFromDevice('n/1', 'd_2', ['x_1']),
      {
        method: 'POST',
        path: '/v1/devices/n%2F1/v1/extensions/import-from-device',
        body: { device_id: 'd_2', ids: ['x_1'] },
      },
    ],
    [
      'switch an entry to the agents named, dropping anything else',
      routes.setExtensionEnabled('', 'x/1', ['agy', 'codex', 1]),
      {
        method: 'PATCH',
        path: '/v1/extensions/x%2F1',
        body: { enabled_agents: ['agy'] },
      },
    ],
    [
      'switch an entry off',
      routes.setExtensionEnabled('', 'x/1', 'yes'),
      {
        method: 'PATCH',
        path: '/v1/extensions/x%2F1',
        body: { enabled_agents: [] },
      },
    ],
    [
      'remove an entry',
      routes.removeExtension('', 'x_1'),
      { method: 'DELETE', path: '/v1/extensions/x_1' },
    ],
    [
      'device settings of another device',
      routes.setDeviceSettings('n/1', { host_extensions: true }),
      {
        method: 'PUT',
        path: '/v1/devices/n%2F1/v1/device-settings',
        body: { host_extensions: true },
      },
    ],
    [
      // The host switch is per agent, and a change names only the agent it changes (decision 0123).
      'the host switch of one agent',
      routes.setDeviceSettings('', {
        host_extensions_agents: { 'claude-code': true },
      }),
      {
        method: 'PUT',
        path: '/v1/device-settings',
        body: { host_extensions_agents: { 'claude-code': true } },
      },
    ],
    [
      // Each section sends only what it changes, so it cannot undo another's (decision 0116).
      'a change carries only the fields it names',
      routes.setDeviceSettings('', {
        relay_providers: { p_1: false, p_2: 'no' },
        remote_terminal: 'off',
        remote_ports: 'off',
        keep_awake: 'on',
        extra: 1,
      } as unknown as DeviceSettings),
      {
        method: 'PUT',
        path: '/v1/device-settings',
        body: { relay_providers: { p_1: false } },
      },
    ],
    [
      'the proxy of one source on another device',
      routes.setDeviceSettings('n1', {
        proxies: {
          p_1: { mode: 'custom', url: 'http://h:1', has_password: true },
          'agent:agy': { mode: 'none' },
        },
      }),
      {
        method: 'PUT',
        path: '/v1/devices/n1/v1/device-settings',
        body: {
          proxies: {
            p_1: { mode: 'custom', url: 'http://h:1' },
            'agent:agy': { mode: 'none' },
          },
        },
      },
    ],
    [
      'a test of the proxy of an agent account',
      routes.testProxy('', {
        source: 'agent:claude-code',
        proxy: { mode: 'custom', url: 'http://h:1' },
      }),
      {
        method: 'POST',
        path: '/v1/proxy-test',
        body: {
          source: 'agent:claude-code',
          proxy: { mode: 'custom', url: 'http://h:1' },
        },
      },
    ],
    [
      'a device kept awake',
      routes.setDeviceSettings('n1', { keep_awake: true }),
      {
        method: 'PUT',
        path: '/v1/devices/n1/v1/device-settings',
        body: { keep_awake: true },
      },
    ],
    [
      'pages closed to other devices',
      routes.setDeviceSettings('n1', { remote_ports: false }),
      {
        method: 'PUT',
        path: '/v1/devices/n1/v1/device-settings',
        body: { remote_ports: false },
      },
    ],
    [
      'pages opened to people',
      [
        routes.portGrants('n1'),
        routes.putPortGrant('n1', { port: 3000, user_id: 'u_a' }),
        routes.removePortGrant('n1', 3000, 'u/a'),
      ],
      [
        { method: 'GET', path: '/v1/devices/n1/v1/port-grants' },
        {
          method: 'PUT',
          path: '/v1/devices/n1/v1/port-grants',
          body: { port: 3000, user_id: 'u_a' },
        },
        {
          method: 'DELETE',
          path: '/v1/devices/n1/v1/port-grants/3000/u%2Fa',
        },
      ],
    ],
    [
      'a page of a device shown by the server',
      routes.openPreview('n/1', 'http://localhost/a?b=1#c'),
      {
        method: 'POST',
        path: '/v1/account/server/previews',
        body: { device_id: 'n/1', port: 80, path: '/a?b=1#c' },
      },
    ],
    [
      'only plain http pages of a device go through the server',
      [
        routes.openPreview('n1', 'https://localhost:3000/'),
        routes.openPreview('n1', 'http://example.com/'),
      ],
      [null, null],
    ],
    [
      'a port of another device is asked of this one',
      routes.openPort('n/1', 3000),
      {
        method: 'POST',
        path: '/v1/port-maps',
        body: { device_id: 'n/1', port: 3000 },
      },
    ],
    [
      'and says whose page it is when that is known',
      routes.openPort('n/1', 3000, { task: 't 1', https: true }),
      {
        method: 'POST',
        path: '/v1/port-maps',
        body: { device_id: 'n/1', port: 3000, task_id: 't 1', https: true },
      },
    ],
    [
      'or that it was asked for by its number',
      routes.openPort('n/1', '5432', { manual: true }),
      {
        method: 'POST',
        path: '/v1/port-maps',
        body: { device_id: 'n/1', port: 5432, manual: true },
      },
    ],
    [
      'the ports open here',
      [routes.portMaps(), routes.closePort('a/b')],
      [
        { method: 'GET', path: '/v1/port-maps' },
        { method: 'DELETE', path: '/v1/port-maps/a%2Fb' },
      ],
    ],
    [
      'read-only folders of another device',
      routes.readDirs('n/1'),
      { method: 'GET', path: '/v1/devices/n%2F1/v1/read-dirs' },
    ],
    [
      'remove a read-only folder',
      routes.removeReadDir('', '/Users/me/.hotspot doc'),
      {
        method: 'DELETE',
        path: '/v1/read-dirs?path=%2FUsers%2Fme%2F.hotspot%20doc',
      },
    ],
    [
      'fork options on another device',
      routes.forkOptions('n/1', 't 1'),
      { method: 'GET', path: `${T}/fork-options` },
    ],
    [
      'fork on another device',
      routes.fork('n/1', 't 1', { at_seq: 7, client_msg_id: 'f1' }),
      {
        method: 'POST',
        path: `${T}/fork`,
        body: { at_seq: 7, client_msg_id: 'f1' },
      },
    ],
    [
      'rewind options on another device',
      routes.rewindOptions('n/1', 't 1', 12),
      { method: 'GET', path: `${T}/rewind-options?at_seq=12` },
    ],
    [
      'rewind on another device',
      routes.rewind('n/1', 't 1', {
        at_seq: 12,
        conversation: true,
        code: false,
      }),
      {
        method: 'POST',
        path: `${T}/rewind`,
        body: { at_seq: 12, conversation: true, code: false },
      },
    ],
    [
      'task effort on another device',
      routes.setEffort('n/1', 't 1', 'high'),
      { method: 'PUT', path: `${T}/effort`, body: { effort: 'high' } },
    ],
    [
      'task effort back to default',
      routes.setEffort('', 't', undefined),
      { method: 'PUT', path: '/v1/tasks/t/effort', body: { effort: '' } },
    ],
    [
      'server traversal refused',
      routes.server('GET', 'devices/../trust'),
      null,
    ],
    [
      'local projects',
      routes.projects(''),
      { method: 'GET', path: '/v1/projects' },
    ],
    [
      'remote project update',
      routes.updateProject('n/1', {
        path: '/p',
        name: 'n',
      } as Parameters<typeof routes.updateProject>[1]),
      {
        method: 'PUT',
        path: '/v1/devices/n%2F1/v1/projects',
        body: { path: '/p', name: 'n', init_script: '' },
      },
    ],
    [
      'add a provider',
      routes.createProvider('', { kind: 'local_model' } as never),
      { method: 'POST', path: '/v1/providers', body: { kind: 'local_model' } },
    ],
    [
      'add a provider on another device',
      routes.createProvider('n/1', { kind: 'local_model' } as never),
      {
        method: 'POST',
        path: '/v1/devices/n%2F1/v1/providers',
        body: { kind: 'local_model' },
      },
    ],
    [
      'edit a provider through a device',
      routes.updateProvider('n/1', 'p 1', {
        kind: 'api_anthropic',
        name: '网关',
        base_url: 'https://a.example.com',
        models: [],
        revision: 3,
      }),
      {
        method: 'PUT',
        path: '/v1/devices/n%2F1/v1/providers/p%201',
        body: {
          kind: 'api_anthropic',
          name: '网关',
          base_url: 'https://a.example.com',
          models: [],
          revision: 3,
        },
      },
    ],
    [
      'delete a provider through a device',
      routes.deleteProvider('n/1', 'a/b', '3.7'),
      {
        method: 'DELETE',
        path: '/v1/devices/n%2F1/v1/providers/a%2Fb?revision=3',
      },
    ],
    [
      'choose a route through a device',
      routes.setProviderRoute('n/1', 'p_1', {
        provider_id: 'p_1',
        device_id: 'd',
        mode: 'direct',
      }),
      {
        method: 'PUT',
        path: '/v1/devices/n%2F1/v1/providers/p_1/route',
        body: { provider_id: 'p_1', device_id: 'd', mode: 'direct' },
      },
    ],
    [
      'list provider models through a device',
      routes.listProviderModels('n/1', {
        provider_id: 'p_1',
        kind: 'api_anthropic',
        base_url: 'https://a.example.com',
      }),
      {
        method: 'POST',
        path: '/v1/devices/n%2F1/v1/providers/models',
        body: {
          provider_id: 'p_1',
          kind: 'api_anthropic',
          base_url: 'https://a.example.com',
        },
      },
    ],
    [
      'test a provider through a device',
      routes.testProvider('n/1', {
        provider_id: 'p_1',
        kind: 'local_model',
        base_url: 'http://127.0.0.1:11434',
        model: 'm',
      }),
      {
        method: 'POST',
        path: '/v1/devices/n%2F1/v1/providers/test',
        body: {
          provider_id: 'p_1',
          kind: 'local_model',
          base_url: 'http://127.0.0.1:11434',
          model: 'm',
        },
      },
    ],
    [
      'send',
      routes.send('n/1', 't 1', { text: 'hi', client_msg_id: 'm' }),
      {
        method: 'POST',
        path: `${T}/messages`,
        body: { text: 'hi', client_msg_id: 'm' },
      },
    ],
    [
      'upload to task',
      routes.attachmentUpload('n/1', 't 1'),
      `${T}/attachments`,
    ],
    [
      'upload to staging',
      routes.attachmentUpload('n/1', ''),
      '/v1/devices/n%2F1/v1/attachments',
    ],
    [
      'read attachment',
      routes.readAttachment('n/1', 't 1', 'a/1'),
      { method: 'GET', path: `${T}/attachments/a%2F1` },
    ],
    [
      'respond',
      routes.respond('n/1', 't 1', 'r 1', { decision: 'allow' } as never),
      {
        method: 'POST',
        path: `${T}/permissions/r%201`,
        body: { decision: 'allow' },
      },
    ],
    [
      'steer',
      routes.steerQueued('n/1', 't 1', 'q/1'),
      { method: 'POST', path: `${T}/queue/q%2F1/steer` },
    ],
    [
      'step anything but background stops',
      routes.stepAction('n/1', 't 1', 'u1', 'rm -rf'),
      { method: 'POST', path: `${T}/steps/u1/stop` },
    ],
    [
      'files',
      routes.listFiles('n/1', 't 1', 'a b/c'),
      { method: 'GET', path: `${T}/files?path=a%20b%2Fc` },
    ],
    [
      'plan only on true',
      routes.setPlanMode('n/1', 't 1', 'true'),
      { method: 'POST', path: `${T}/plan`, body: { plan: false } },
    ],
    [
      'archive confirms chat folder',
      routes.setArchived('n/1', 't 1', true),
      {
        method: 'POST',
        path: `${T}/archive`,
        body: { delete_chat_folder: true },
      },
    ],
    [
      'archive deleting the worktree',
      routes.setArchived('n/1', 't 1', true, true),
      {
        method: 'POST',
        path: `${T}/archive`,
        body: { delete_chat_folder: true, delete_worktree: true },
      },
    ],
    [
      'worktree status',
      routes.worktreeStatus('n/1', 't 1'),
      { method: 'GET', path: `${T}/worktree-status` },
    ],
    [
      'a model of another provider',
      routes.setProvider('n/1', 't 1', 'p_2', 'm'),
      {
        method: 'PUT',
        path: `${T}/provider`,
        body: { provider_id: 'p_2', model: 'm' },
      },
    ],
    ['one task', routes.task('n/1', 't 1'), { method: 'GET', path: T }],
    [
      'the branch a task is on',
      routes.taskGit('n/1', 't 1'),
      { method: 'GET', path: `${T}/git` },
    ],
    [
      'worktree options on another device',
      routes.worktreeOptions('n/1', '/w d'),
      {
        method: 'GET',
        path: '/v1/devices/n%2F1/v1/worktree-options?workdir=%2Fw%20d',
      },
    ],
    [
      'worktree root',
      routes.worktreeRoot(''),
      { method: 'GET', path: '/v1/worktree-root' },
    ],
    [
      'set worktree root on another device',
      routes.setWorktreeRoot('n/1', '/x'),
      {
        method: 'PUT',
        path: '/v1/devices/n%2F1/v1/worktree-root',
        body: { path: '/x' },
      },
    ],
    [
      'unarchive',
      routes.setArchived('n/1', 't 1', false),
      { method: 'POST', path: `${T}/unarchive` },
    ],
    [
      'commands',
      routes.commands('', 'claude', '/w d'),
      { method: 'GET', path: '/v1/commands?agent=claude&workdir=%2Fw+d' },
    ],
    [
      'search everywhere',
      routes.search('', 'x y'),
      { method: 'GET', path: '/v1/tasks/search?q=x+y' },
    ],
    [
      'search in a project’s folders',
      routes.search('n/1', 'x y', ['/w', '/w 2']),
      {
        method: 'GET',
        path: '/v1/devices/n%2F1/v1/tasks/search?q=x+y&workdir=%2Fw&workdir=%2Fw+2',
      },
    ],
    [
      'pin only on true',
      routes.setPinned('n/1', 't 1', 'true'),
      { method: 'PUT', path: `${T}/pinned`, body: { pinned: false } },
    ],
    [
      'pin',
      routes.setPinned('n/1', 't 1', true),
      { method: 'PUT', path: `${T}/pinned`, body: { pinned: true } },
    ],
    [
      'looked at and opened',
      routes.setSeen('n/1', 't 1', { seen_at: '1', opened_at: '2' }),
      {
        method: 'PUT',
        path: `${T}/seen`,
        body: { seen_at: '1', opened_at: '2' },
      },
    ],
    [
      'only looked at',
      routes.setSeen('n/1', 't 1', { seen_at: '1' }),
      { method: 'PUT', path: `${T}/seen`, body: { seen_at: '1' } },
    ],
    [
      'read as a whole',
      routes.setSeen('n/1', 't 1', { shown: [6, 9] }),
      { method: 'PUT', path: `${T}/seen`, body: { shown: [6, 9] } },
    ],
    [
      'delete, asking for nothing else to go',
      routes.deleteTask('n/1', 't 1'),
      { method: 'DELETE', path: T },
    ],
    [
      'delete with everything the user agreed to',
      routes.deleteTask('n/1', 't 1', {
        worktree: true,
        keepDirty: true,
        stopBackground: true,
      }),
      {
        method: 'DELETE',
        path: `${T}?delete_worktree=1&keep_dirty=1&stop_background=1`,
      },
    ],
    ['terminal', routes.terminal('n/1', 't 1'), `${T}/terminal`],
    ['events', routes.events('n/1'), '/v1/devices/n%2F1/v1/events'],
    [
      'task events',
      routes.taskEvents('n/1', 't 1', 20, 1000),
      { method: 'GET', path: `${T}/events?since=20&limit=1000` },
    ],
    [
      'device info',
      routes.deviceInfo('n/1'),
      { method: 'GET', path: '/v1/devices/n%2F1/v1/info' },
    ],
    [
      'install agent',
      routes.installAgent('n/1', 'claude-code'),
      {
        method: 'POST',
        path: '/v1/devices/n%2F1/v1/agents/claude-code/install',
      },
    ],
    [
      'install state here',
      routes.installState('', 'a/b'),
      { method: 'GET', path: '/v1/agents/a%2Fb/install' },
    ],
    [
      'agent login',
      routes.agentLogin('n/1', 'agy'),
      '/v1/devices/n%2F1/v1/agents/agy/login',
    ],
  ];
  it.each(cases)('%s', (_name, got, want) => expect(got).toEqual(want));
});
