import {
  type KeyboardEvent,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from 'react';
import {
  AccountSection,
  DeviceAccountSection,
  MoreDevicesSection,
  UsersSection,
  useAccountDevices,
} from './AccountViews';
import { accountDeviceFor } from '../../shared/account';
import { AgentSettingsPage } from './AgentSettings';
import { DeviceDetail, Switch } from './DeviceDetail';
import { DevicesSection } from './Devices';
import type { Appearance } from './appearance';
import { AppearanceSection } from './AppearanceSection';
import { modeDesc } from '../../shared/defaultmode';
import type { MemoryAt } from '../../shared/memory';
import { modeName } from '../../shared/format';
import { sendDesc, type SendKey, sendKeys } from './sendkey';
import { Segmented, SettingRow } from './SettingRow';
import { useWindowWidth } from './SideHandle';
import { EnvVarPage, EnvVarsSection } from './EnvVars';
import { Icon, type IconName } from './Icon';
import { AppVersion } from './AppUpdate';
import { type ProjectRef, ProjectSettings, ProjectsSection } from './Projects';
import { RulesPage } from './ProjectRules';
import { memoryCrumb, MemorySettings } from './Memory';
import { ProviderEditorPage, ProvidersSection } from './Providers';
import { EnvVarsSignIn, SignInSection } from './KeptSettings';
import { BossSettings } from './BossSettings';
import { PageHead } from './PageHead';
import { SessionsPage, type SessionsProps } from './Sessions';
import { clientKind, isWeb } from './platform';
import {
  type SettingsAt,
  type SettingsCategory,
  visibleCategories,
  categoryDesc,
  categoryLabel,
  searchSettings,
} from '../../shared/settingsnav';
import {
  recentChoices,
  recentDesc,
  recentLabel,
} from '../../shared/sessionlist';
import type { ServiceState } from './rift';
import type { Reply } from './riftd';
import { keepAwakeText, sortDevices } from '../../shared/devices';
import { type ListedProject, projectLabels } from '../../shared/projects';
import type { DeviceCategories } from '../../shared/bosses';
import { type DeviceTask, taskKey } from '../../shared/state';
import type {
  Category,
  Device,
  DeviceSettings,
  Info,
  LocalAccount,
  MemoryScopeView,
  PermissionMode,
  Project,
} from '../../shared/types';

function ServiceSection({
  info,
  online,
  service,
}: {
  info: Info | null;
  online: boolean;
  service: ServiceState;
}) {
  const managed = service.state === 'ready' && service.managed;
  // Absent where this computer cannot be kept awake.
  const [awake, setAwake] = useState<boolean>();
  const [error, setError] = useState('');
  const apply = (r: Reply<DeviceSettings>) => {
    if (r.ok) setAwake(r.data.keep_awake);
    setError(r.ok ? '' : r.error);
  };
  useEffect(() => {
    if (online) void window.rift.deviceSettings('').then(apply);
  }, [online]);
  return (
    <section aria-label="本机后台服务">
      <div className="gh">本机后台服务</div>
      <div className="grp">
        <div className="gr">
          <i className={`nd${online ? '' : ' off'}`} />
          {online ? '后台服务运行中' : '后台服务没有响应'}
          <span className="v mono">
            {info ? `riftd ${info.riftd_version}` : ''}
          </span>
        </div>
        <div className="gr">
          开机自动启动
          <span className="v">{managed ? '已开启' : '未开启'}</span>
        </div>
        {awake !== undefined && (
          <SettingRow label={keepAwakeText.label} desc={keepAwakeText.note}>
            <Switch
              label={keepAwakeText.label}
              checked={awake}
              disabled={!online}
              onChange={(on) =>
                void window.rift
                  .setDeviceSettings('', { keep_awake: on })
                  .then(apply)
              }
            />
          </SettingRow>
        )}
      </div>
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
      <div className="gh-note">
        关掉 Rift
        窗口后，后台服务照常运行，任务不会停，手机和其他设备也能继续用这台电脑。
      </div>
    </section>
  );
}

type FolderRoot = { path: string; default: boolean };

// A folder riftd makes things in on this computer: shown, picked and put back to the default.
function RootSection(props: {
  title: string;
  note: string;
  online: boolean;
  load: () => Promise<Reply<FolderRoot>>;
  pick: () => Promise<Reply<FolderRoot> | null>;
  reset: () => Promise<Reply<FolderRoot>>;
}) {
  const { online, load } = props;
  const [root, setRoot] = useState<FolderRoot | null>(null);
  const [error, setError] = useState('');
  const apply = (r: Reply<FolderRoot> | null) => {
    if (!r) return;
    if (r.ok) setRoot(r.data);
    setError(r.ok ? '' : r.error);
  };
  useEffect(() => {
    if (online) void load().then(apply);
  }, [online, load]);
  return (
    <section aria-label={props.title}>
      <div className="gh">{props.title}</div>
      <div className="grp">
        <div className="gr">
          <span className="mono">{root?.path ?? ''}</span>
          {root?.default && <span className="v">默认</span>}
        </div>
        <div className="gr">
          <button
            className="btn secondary"
            onClick={() => void props.pick().then(apply)}
          >
            选择…
          </button>
          {root && !root.default && (
            <button
              className="btn ghost"
              onClick={() => void props.reset().then(apply)}
            >
              恢复默认
            </button>
          )}
        </div>
      </div>
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
      <div className="gh-note">{props.note}</div>
    </section>
  );
}

const chatRoot = () => window.rift.chatRoot('');
const worktreeRoot = () => window.rift.worktreeRoot('');

// RootSections are where new chats and new worktrees of this computer go.
function RootSections({ online }: { online: boolean }) {
  return (
    <>
      <RootSection
        title="对话文件夹"
        note="新对话的文件夹建在这里。换位置不会搬动已有的对话。"
        online={online}
        load={chatRoot}
        pick={() => window.rift.pickChatRoot()}
        reset={() => window.rift.setChatRoot('', '')}
      />
      <RootSection
        title="单独的文件夹"
        note="任务另外拿一份项目出来改时（git worktree），新的都放在这里。换位置不会搬动已有的。不能选项目里面或对话文件夹里面的文件夹。"
        online={online}
        load={worktreeRoot}
        pick={() => window.rift.pickWorktreeRoot()}
        reset={() => window.rift.setWorktreeRoot('', '')}
      />
    </>
  );
}

function GeneralSection(props: {
  notify: boolean;
  onNotify: (on: boolean) => void;
  // Whether the icon in the Dock has how many answers of bosses are unread.
  dock: boolean;
  onDock: (on: boolean) => void;
}) {
  const web = isWeb() && typeof Notification !== 'undefined';
  const [permission, setPermission] = useState(() =>
    web ? Notification.permission : 'granted',
  );
  return (
    <section aria-label="通用">
      <div className="gh">通知</div>
      <div className="grp">
        <label className="gr">
          {web ? '浏览器通知' : '系统通知'}
          <input
            className="v"
            type="checkbox"
            checked={props.notify}
            onChange={(e) => {
              const on = e.target.checked;
              // Asked from the click itself: browsers ignore permission requests made later on their own.
              if (web && on && Notification.permission === 'default')
                void Notification.requestPermission().then(setPermission);
              props.onNotify(on);
            }}
          />
        </label>
        {!isWeb() && navigator.userAgent.includes('Mac') && (
          <label className="gr">
            程序坞图标上显示总管的未读数
            <input
              className="v"
              type="checkbox"
              checked={props.dock}
              onChange={(e) => props.onDock(e.target.checked)}
            />
          </label>
        )}
      </div>
      {web && props.notify && permission === 'denied' && (
        <div className="gh-note">
          浏览器不允许这个网站发通知，要在浏览器的网站设置里允许后才能收到。
        </div>
      )}
      <div className="gh-note">
        任务等你处理、做完一轮或出错时提醒。想只让某个项目不提醒，在左侧栏这个项目的“更多操作”里开“消息免打扰”。
      </div>
    </section>
  );
}

const REPO = 'https://github.com/jinglu99/rift';

function AboutSection({ info }: { info: Info | null }) {
  const [version, setVersion] = useState('');
  useEffect(() => {
    void window.rift.appVersion().then(setVersion);
  }, []);
  return (
    <section aria-label="关于">
      <div className="about">
        <div className="about-logo">R</div>
        <div>
          <div className="about-t">Rift</div>
          <div className="meta">在任何地方使用你所有的设备和 Agent</div>
        </div>
      </div>
      <div className="grp">
        <AppVersion name={isWeb() ? '网页版' : '桌面端'} version={version} />
        {!isWeb() && (
          <div className="gr">
            本机后台服务
            <span className="v mono">
              {info ? `riftd ${info.riftd_version}` : ''}
            </span>
          </div>
        )}
      </div>
      <div className="gh">帮助</div>
      <div className="grp">
        <button
          className="gr prow"
          onClick={() => void window.rift.openExternal(REPO)}
        >
          使用说明
          <span className="grow" />
          <Icon name="external" size={14} />
        </button>
        <button
          className="gr prow"
          onClick={() => void window.rift.openExternal(`${REPO}/issues`)}
        >
          反馈问题
          <span className="grow" />
          <Icon name="external" size={14} />
        </button>
      </div>
    </section>
  );
}

const icons: Record<SettingsCategory, IconName> = {
  general: 'settings',
  appearance: 'font',
  projects: 'folder',
  sessions: 'messages',
  devices: 'monitor',
  agents: 'tool',
  bosses: 'plan',
  providers: 'bot',
  envvars: 'key',
  memory: 'bookmark',
  account: 'user',
  users: 'users',
  about: 'info',
};

const ownHead = new Set<SettingsCategory>([
  'bosses',
  'memory',
  'appearance',
  'projects',
  'devices',
  'agents',
  'providers',
  'envvars',
]);

// Narrower than this, the navigation is a column of icons; the same as in app.css.
const RAIL = 860;

// The settings view takes the place of the task sidebar: category navigation on the left, the category on the right.
export function SettingsView(props: {
  at: SettingsAt;
  onGo: (at: SettingsAt) => void;
  onClose: () => void;
  // The buttons in the row of the window's own.
  nav: ReactNode;
  waiting: number;
  info: Info | null;
  online: boolean;
  service: ServiceState;
  devices: Device[];
  now: Date;
  account: LocalAccount;
  // Called after logging out: riftd has cleared this account's state.
  onAccountChanged: () => void;
  // Opens the login page, from being used without an account.
  onLogin: () => void;
  projects: Record<string, Project[] | undefined>;
  // Also those of devices that are offline since before the start, as last seen: to group with, not to open.
  listed: Record<string, ListedProject[] | undefined>;
  // The devices that have projects, in the order to show them, and this device's own id.
  order: string[];
  self: string;
  deviceName: (device: string) => string;
  onProjects: (device: string) => Promise<Project[] | null>;
  // Keys of projects hidden from the task sidebar; settings lists them with a way back.
  hidden: ReadonlySet<string>;
  onUnhide: (p: ProjectRef) => void;
  notify: boolean;
  onNotify: (on: boolean) => void;
  // Whether the icon in the Dock has how many answers of bosses are unread.
  dock: boolean;
  onDock: (on: boolean) => void;
  sendKey: SendKey;
  onSendKey: (k: SendKey) => void;
  defaultMode: PermissionMode;
  onDefaultMode: (m: PermissionMode) => void;
  recentHours: number;
  onRecentHours: (hours: number) => void;
  appearance: Appearance;
  onAppearance: (a: Appearance) => void;
  sessions: SessionsProps;
  tasks: Record<string, DeviceTask>;
  categories: DeviceCategories;
  onCategories: (device: string, list: Category[]) => void;
  onOpenTask: (key: string) => void;
}) {
  const { at } = props;
  const me = props.account.account;
  const admin = Boolean(me?.is_admin);
  const loggedIn = props.account.logged_in;
  const acct = useAccountDevices(loggedIn);
  const [query, setQuery] = useState('');
  // In the narrow icon rail the magnifier expands the navigation over the page to search.
  const [expanded, setExpanded] = useState(false);
  // Its icons are too narrow for the window's buttons, which get a row of their own above it all.
  const rail = useWindowWidth() < RAIL;
  const find = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (expanded) find.current?.focus();
  }, [expanded]);
  const localName = props.info?.name ?? '本机';
  const deviceName = (id: string) =>
    id
      ? (props.devices.find((d) => d.info.device_id === id)?.info.name ?? id)
      : localName;

  const results = searchSettings(query, {
    projects: Object.entries(props.projects).flatMap(([device, list]) => {
      const labels = projectLabels(list ?? []);
      return (list ?? []).map((p) => ({
        device,
        path: p.path,
        name: labels.get(p.path) ?? p.name,
        where: deviceName(device),
      }));
    }),
    devices: sortDevices(props.devices).map((d) => ({
      id: d.local ? '' : d.info.device_id,
      name: d.info.name || d.info.device_id,
    })),
    admin,
    client: clientKind(),
  });

  const go = (next: SettingsAt) => {
    setQuery('');
    setExpanded(false);
    props.onGo(next);
  };

  const searchKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      setQuery('');
      setExpanded(false);
      e.currentTarget.blur();
    } else if (e.key === 'Enter' && results[0]) go(results[0].at);
  };

  const project =
    'project' in at
      ? props.projects[at.project.device]?.find(
          (p) => p.path === at.project.path,
        )
      : undefined;
  const device =
    'device' in at
      ? sortDevices(props.devices).find((d) =>
          at.device ? d.info.device_id === at.device : d.local,
        )
      : undefined;

  const mine = device ? accountDeviceFor(acct.list, device) : undefined;

  // Provider pages name themselves once riftd has answered.
  const [providerTitle, setProviderTitle] = useState('');
  const [envVarTitle, setEnvVarTitle] = useState('');
  // The crumbs of the memory pages name a project, which only the device knows.
  const memoryOn = at.cat === 'memory' && 'on' in at ? at.on : '';
  const inMemory = at.cat === 'memory' && 'scope' in at && !!at.scope;
  const [memoryScopes, setMemoryScopes] = useState<MemoryScopeView[]>([]);
  useEffect(() => {
    if (inMemory)
      void window.rift
        .memoryScopes(memoryOn)
        .then((r) => r.ok && setMemoryScopes(r.data));
  }, [inMemory, memoryOn]);
  const user = me?.user_id ?? '';
  let crumb: { label: string; to: SettingsAt; sep?: boolean } | null = null;
  let title = categoryLabel(at.cat);
  let sub = '';
  let titleInPage = false;
  let page;
  if ('project' in at && project) {
    const { device: on, path } = at.project;
    const label =
      projectLabels(props.projects[on] ?? []).get(path) ?? project.name;
    const there = props.devices.find((d) => d.info.device_id === on);
    const info = on ? there?.info : props.info;
    crumb = { label: '项目', to: { cat: 'projects' } };
    title = label;
    sub = deviceName(on);
    if (at.rules && project.multi_repo) {
      crumb = { label, to: { cat: 'projects', project: at.project } };
      title = '规范';
      page = (
        <RulesPage
          key={`rules:${on}:${path}`}
          project={project}
          device={on}
          online={!on || !!there?.online}
          edits={!!info?.edits_rules}
          agents={info?.agents ?? undefined}
        />
      );
    } else
      page = (
        <ProjectSettings
          key={`${at.project.device}:${at.project.path}`}
          project={project}
          device={at.project.device}
          deviceName={deviceName(at.project.device)}
          listed={props.listed}
          order={props.order}
          self={props.self}
          nameOf={props.deviceName}
          onProjects={props.onProjects}
          onBack={() => props.onGo({ cat: 'projects' })}
          editsRules={!!info?.edits_rules}
          onRules={() =>
            props.onGo({ cat: 'projects', project: at.project, rules: true })
          }
          onOpenDevice={() =>
            props.onGo({ cat: 'devices', device: at.project.device })
          }
        />
      );
  } else if ('provider' in at) {
    crumb = { label: '模型供应商', to: { cat: 'providers' }, sep: true };
    title =
      providerTitle || (at.provider === 'new' ? '添加供应商' : '编辑供应商');
    page = (
      <ProviderEditorPage
        key={at.provider}
        id={at.provider}
        info={props.info}
        devices={props.devices}
        onTitle={setProviderTitle}
        onDone={() => props.onGo({ cat: 'providers' })}
      />
    );
  } else if ('envvar' in at) {
    crumb = { label: '环境变量', to: { cat: 'envvars' }, sep: true };
    title = envVarTitle || '环境变量';
    page = (
      <EnvVarPage
        key={at.envvar}
        id={at.envvar}
        devices={props.devices}
        onTitle={setEnvVarTitle}
        onDone={() => props.onGo({ cat: 'envvars' })}
      />
    );
  } else if (at.cat === 'memory') {
    const where: MemoryAt = 'on' in at ? at : { on: '' };
    const c = memoryCrumb(where, memoryScopes);
    if (c) {
      crumb = { label: c.back, to: { cat: 'memory', ...c.to }, sep: true };
      title = c.title;
    }
    page = (
      <MemorySettings
        at={where}
        devices={props.devices}
        now={props.now}
        onGo={(to) => props.onGo({ cat: 'memory', ...to })}
      />
    );
  } else if ('device' in at && device) {
    crumb = { label: '设备', to: { cat: 'devices' } };
    title = device.info.name || device.info.device_id;
    // The device page puts its name, with its rename, in the page.
    titleInPage = true;
    page = (
      <DeviceDetail
        key={at.device}
        d={device}
        now={props.now}
        devices={props.devices}
        projects={props.projects[at.device]}
        onProject={(path) =>
          props.onGo({ cat: 'projects', project: { device: at.device, path } })
        }
        onProjects={props.onProjects}
        onProviders={() => props.onGo({ cat: 'providers' })}
        onAgentSettings={(agent) =>
          props.onGo({ cat: 'agents', agent, host: at.device })
        }
        onRenamed={() => void acct.reload()}
      >
        {me && mine && (
          <DeviceAccountSection
            key={mine.device_id}
            device={mine}
            me={me}
            onRemoved={() => {
              void acct.reload();
              props.onGo({ cat: 'devices' });
            }}
          />
        )}
      </DeviceDetail>
    );
  } else if (at.cat === 'general')
    page = (
      <>
        <GeneralSection
          notify={props.notify}
          onNotify={props.onNotify}
          dock={props.dock}
          onDock={props.onDock}
        />
        <section aria-label="输入">
          <div className="gh">输入</div>
          <div className="grp">
            <SettingRow label="发送消息" desc={sendDesc[props.sendKey]}>
              <Segmented
                label="发送消息"
                value={props.sendKey}
                options={sendKeys}
                onPick={props.onSendKey}
              />
            </SettingRow>
          </div>
        </section>
        <section aria-label="新建任务">
          <div className="gh">新建任务</div>
          <div className="grp">
            <SettingRow
              label="默认权限模式"
              desc={`${modeName[props.defaultMode]}：${modeDesc[props.defaultMode]}`}
            >
              <Segmented
                label="默认权限模式"
                value={props.defaultMode}
                options={Object.entries(modeName) as [PermissionMode, string][]}
                onPick={props.onDefaultMode}
              />
            </SettingRow>
          </div>
          <div className="gh-note">
            新建时还可以改，已有的任务不受影响。Agent
            向你提问，或者先出计划等你确认时，哪种模式都会等你。
          </div>
        </section>
        <section aria-label="任务列表">
          <div className="gh">任务列表</div>
          <div className="grp">
            <SettingRow label={recentLabel}>
              <Segmented
                label={recentLabel}
                value={String(props.recentHours)}
                options={recentChoices.map(([h, name]) => [String(h), name])}
                onPick={(h) => props.onRecentHours(Number(h))}
              />
            </SettingRow>
          </div>
          <div className="gh-note">{recentDesc}</div>
        </section>
        {!isWeb() && <RootSections online={props.online} />}
        {!isWeb() && (
          <ServiceSection
            info={props.info}
            online={props.online}
            service={props.service}
          />
        )}
      </>
    );
  else if (at.cat === 'appearance')
    page = (
      <AppearanceSection
        value={props.appearance}
        onChange={props.onAppearance}
      />
    );
  else if (at.cat === 'projects')
    page = (
      <ProjectsSection
        info={props.info}
        devices={props.devices}
        projects={props.projects}
        onProjects={props.onProjects}
        onOpen={(p) => props.onGo({ cat: 'projects', project: p })}
        hidden={props.hidden}
        onUnhide={props.onUnhide}
      />
    );
  else if (at.cat === 'sessions') page = <SessionsPage {...props.sessions} />;
  else if (at.cat === 'devices')
    page = (
      <DevicesSection
        devices={props.devices}
        now={props.now}
        onOpen={(id) => props.onGo({ cat: 'devices', device: id })}
      >
        {loggedIn && (
          <MoreDevicesSection
            acct={acct}
            devices={props.devices}
            now={props.now}
          />
        )}
      </DevicesSection>
    );
  else if (at.cat === 'agents')
    page = (
      <AgentSettingsPage
        agent={'agent' in at ? at.agent : 'claude-code'}
        host={'agent' in at ? at.host : undefined}
        onGo={(agent, host) => props.onGo({ cat: 'agents', agent, host })}
        user={user}
        devices={props.devices}
        projects={props.projects}
        onProjects={props.onProjects}
        onProject={(device, path) =>
          props.onGo({ cat: 'projects', project: { device, path } })
        }
        onSetup={(device, agent, need) =>
          props.onGo({ cat: 'providers', setup: { device, agent, need } })
        }
      />
    );
  else if (at.cat === 'bosses')
    page = (
      <BossSettings
        first={'boss' in at ? at.boss : undefined}
        devices={props.devices}
        projects={props.listed}
        same={props.sessions.same}
        tasks={props.tasks}
        categories={props.categories}
        now={props.now}
        onRead={props.onCategories}
        onProjects={props.onProjects}
        onOpenTask={(device, id) => props.onOpenTask(taskKey(device, id))}
      />
    );
  else if (at.cat === 'providers')
    page = (
      <ProvidersSection
        info={props.info}
        devices={props.devices}
        setup={'setup' in at ? at.setup : undefined}
        onOpen={(id) => props.onGo({ cat: 'providers', provider: id })}
      />
    );
  else if (at.cat === 'envvars' && !loggedIn)
    page = <EnvVarsSignIn onLogin={props.onLogin} />;
  else if (at.cat === 'envvars')
    page = (
      <EnvVarsSection
        devices={props.devices}
        onOpen={(id) => props.onGo({ cat: 'envvars', envvar: id })}
      />
    );
  else if (at.cat === 'account' && !loggedIn)
    page = <SignInSection onLogin={props.onLogin} />;
  else if (at.cat === 'account')
    page = (
      <AccountSection acct={props.account} onChanged={props.onAccountChanged} />
    );
  else if (at.cat === 'users')
    page = me?.is_admin ? <UsersSection me={me} /> : null;
  else page = <AboutSection info={props.info} />;

  // Pages with their own main action draw their head themselves, so the button stays inside their section.
  if (!crumb && !ownHead.has(at.cat))
    page = (
      <>
        <PageHead title={title} desc={categoryDesc(at.cat, clientKind())} />
        {page}
      </>
    );

  const onlineCount = props.devices.filter((d) => d.online).length;
  const projectCount = Object.values(props.projects).reduce(
    (n, l) => n + (l?.length ?? 0),
    0,
  );
  const navMeta = (c: SettingsCategory) => {
    if (c === 'devices' && props.devices.length > 0)
      return `${onlineCount} 台在线`;
    if (c === 'projects' && projectCount > 0) return String(projectCount);
    if (c === 'sessions' && props.sessions.tasks.length > 0)
      return String(props.sessions.tasks.length);
    if (c === 'users') return '管理员';
    return '';
  };
  let group = 0;

  return (
    <>
      {rail && <div className="set-top">{props.nav}</div>}
      <aside
        className={`side snav${expanded ? ' open' : ''}`}
        aria-label="设置导航"
      >
        {!rail && <div className="drag">{props.nav}</div>}
        <button
          className="snav-back"
          aria-label="关闭设置"
          title="关闭设置（Esc）"
          onClick={props.onClose}
        >
          <Icon name="close" size={15} />
          <span className="lbl">关闭设置</span>
          {props.waiting > 0 && (
            <>
              <span className="snav-wait lbl">
                <i />
                {props.waiting} 个等你处理
              </span>
              <i className="snav-dot" />
            </>
          )}
        </button>
        <div className="snav-h lbl">设置</div>
        <div className="snav-search">
          <button
            className="snav-mag"
            aria-label="搜索设置"
            title="搜索设置"
            onClick={() => setExpanded(true)}
          >
            <Icon name="search" size={16} />
          </button>
          <label className="snav-find lbl">
            <Icon name="search" size={14} />
            <input
              aria-label="搜索设置"
              placeholder="搜索设置"
              ref={find}
              value={query}
              spellCheck={false}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={searchKey}
              onBlur={(e) => {
                const inside = e.currentTarget
                  .closest('aside')
                  ?.contains(e.relatedTarget as Node | null);
                if (!query && !inside) setExpanded(false);
              }}
            />
          </label>
        </div>
        {query.trim() ? (
          <div className="snav-list" role="list" aria-label="搜索结果">
            {results.length === 0 && (
              <div className="snav-none">没有找到相关设置</div>
            )}
            {results.map((r, i) => (
              <button
                key={i}
                role="listitem"
                className="snav-res"
                onClick={() => go(r.at)}
              >
                <span>{r.label}</span>
                <span className="meta">{r.detail}</span>
              </button>
            ))}
          </div>
        ) : (
          <nav className="snav-list" aria-label="设置分类">
            {visibleCategories(admin, clientKind()).map((c) => {
              const sep = c.group !== group;
              group = c.group;
              return (
                <div key={c.id} className="snav-item">
                  {sep && <div className="snav-sep" />}
                  <button
                    className={`snav-i${c.id === at.cat ? ' on' : ''}`}
                    aria-label={c.label}
                    aria-current={c.id === at.cat ? 'page' : undefined}
                    onClick={() => go({ cat: c.id })}
                  >
                    <Icon name={icons[c.id]} size={16} />
                    <span className="lbl">{c.label}</span>
                    {navMeta(c.id) && (
                      <span className="snav-m lbl">{navMeta(c.id)}</span>
                    )}
                    <em className="snav-hint">{c.label}</em>
                  </button>
                </div>
              );
            })}
          </nav>
        )}
        <div className="snav-foot lbl">⌘, 打开设置 · Esc 关闭</div>
      </aside>
      <main className="main">
        <div className={`head${crumb ? '' : ' bare'}`}>
          {crumb && (
            <button
              className={`crumb${crumb.sep ? ' flat' : ''}`}
              onClick={() => props.onGo(crumb.to)}
              aria-label={`返回${crumb.label}`}
            >
              {!crumb.sep && <Icon name="back" size={15} />}
              {crumb.label}
            </button>
          )}
          {crumb?.sep && <span className="crumb-sep">/</span>}
          {crumb && !titleInPage && <span className="title">{title}</span>}
          {sub && <span className="head-sub">{sub}</span>}
        </div>
        <div className="page">
          <div className={`inner${at.cat === 'sessions' ? ' wide' : ''}`}>
            {page}
          </div>
        </div>
      </main>
    </>
  );
}
