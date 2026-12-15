import {
  type FormEvent,
  type KeyboardEvent,
  useEffect,
  useRef,
  useState,
} from 'react';
import { DeviceDetail, DevicesSection } from './Devices';
import { Icon, type IconName } from './Icon';
import { type ProjectRef, ProjectSettings, ProjectsSection } from './Projects';
import {
  type SettingsAt,
  type SettingsCategory,
  categories,
  categoryLabel,
  searchSettings,
} from './settingsnav';
import { joinLink } from './join';
import type { ServiceState } from './rift';
import { sortDevices } from '../../shared/devices';
import { projectLabels } from '../../shared/projects';
import type { Device, Info, Project } from '../../shared/types';

function ServerSection({
  info,
  onJoined,
  onRefresh,
}: {
  info: Info | null;
  onJoined: (info: Info) => void;
  onRefresh: () => void;
}) {
  // The pasted text holds a join code: it lives only in this field and is cleared once used.
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const link = joinLink(text);
    if (!link) {
      setError(
        '没有找到邀请链接。请粘贴管理员发给你的整条链接，格式是“服务端地址#加入码”。',
      );
      return;
    }
    setBusy(true);
    setError('');
    const r = await window.rift.join(link);
    setBusy(false);
    if (r.ok) {
      setText('');
      onJoined(r.data);
      return;
    }
    setError(r.error);
    if (r.status === 409) onRefresh();
  };

  let body;
  if (!info) body = <div className="gr meta">正在读取…</div>;
  else if (info.server_url)
    body = (
      <div className="gr">
        <i className="nd" />
        <span className="mono">{`${info.server_url} · 已连接`}</span>
      </div>
    );
  else
    body = (
      <form className="gr stack" onSubmit={(e) => void submit(e)}>
        <div className="meta">
          这台电脑还没有加入
          Rift。把管理员发给你的邀请链接粘贴到这里，加入后就能在其他设备和手机上用这台电脑。
        </div>
        <div className="join-row">
          <input
            className="inp mono"
            aria-label="邀请链接"
            placeholder="https://服务端地址#加入码"
            value={text}
            spellCheck={false}
            autoComplete="off"
            onChange={(e) => setText(e.target.value)}
          />
          <button
            type="submit"
            className="btn primary"
            disabled={busy || !text.trim()}
          >
            {busy ? '正在加入…' : '加入'}
          </button>
        </div>
        {error && (
          <div className="form-err" role="alert">
            {error}
          </div>
        )}
      </form>
    );

  return (
    <section aria-label="服务端">
      <div className="gh">服务端</div>
      <div className="grp">{body}</div>
    </section>
  );
}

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
      </div>
      <div className="gh-note">
        关掉 Rift
        窗口后，后台服务照常运行，任务不会停，手机和其他设备也能继续用这台电脑。
      </div>
    </section>
  );
}

function GeneralSection(props: {
  notify: boolean;
  onNotify: (on: boolean) => void;
}) {
  return (
    <section aria-label="通用">
      <div className="gh">通知</div>
      <div className="grp">
        <label className="gr">
          系统通知
          <input
            className="v"
            type="checkbox"
            checked={props.notify}
            onChange={(e) => props.onNotify(e.target.checked)}
          />
        </label>
      </div>
      <div className="gh-note">
        任务等你处理、完成或出错时提醒。想只让某个项目不提醒，在左侧栏这个项目的“更多操作”里开“消息免打扰”。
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
        <div className="gr">
          桌面端<span className="v mono">{version}</span>
        </div>
        <div className="gr">
          本机后台服务
          <span className="v mono">
            {info ? `riftd ${info.riftd_version}` : ''}
          </span>
        </div>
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
  projects: 'folder',
  devices: 'monitor',
  account: 'user',
  about: 'info',
};

// The settings view takes the place of the task sidebar: category navigation on the left, the category on the right.
export function SettingsView(props: {
  at: SettingsAt;
  onGo: (at: SettingsAt) => void;
  onBack: () => void;
  waiting: number;
  info: Info | null;
  online: boolean;
  service: ServiceState;
  devices: Device[];
  now: Date;
  onJoined: (info: Info) => void;
  onRefresh: () => void;
  projects: Record<string, Project[] | undefined>;
  onProjects: (device: string) => Promise<Project[] | null>;
  // Keys of projects hidden from the task sidebar; settings lists them with a way back.
  hidden: ReadonlySet<string>;
  onUnhide: (p: ProjectRef) => void;
  notify: boolean;
  onNotify: (on: boolean) => void;
}) {
  const { at } = props;
  const [query, setQuery] = useState('');
  // In the narrow icon rail the magnifier expands the navigation over the page to search.
  const [expanded, setExpanded] = useState(false);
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

  let crumb: { label: string; to: SettingsAt } | null = null;
  let title = categoryLabel(at.cat);
  let sub = '';
  let page;
  if ('project' in at && project) {
    crumb = { label: '项目', to: { cat: 'projects' } };
    title =
      projectLabels(props.projects[at.project.device] ?? []).get(
        project.path,
      ) ?? project.name;
    sub = deviceName(at.project.device);
    page = (
      <ProjectSettings
        key={`${at.project.device}:${at.project.path}`}
        project={project}
        device={at.project.device}
        onProjects={props.onProjects}
        onBack={() => props.onGo({ cat: 'projects' })}
      />
    );
  } else if ('device' in at && device) {
    crumb = { label: '设备', to: { cat: 'devices' } };
    title = device.info.name || device.info.device_id;
    page = (
      <DeviceDetail
        d={device}
        now={props.now}
        projects={props.projects[at.device]}
        onProject={(path) =>
          props.onGo({ cat: 'projects', project: { device: at.device, path } })
        }
      />
    );
  } else if (at.cat === 'general')
    page = (
      <>
        <GeneralSection notify={props.notify} onNotify={props.onNotify} />
        <ServiceSection
          info={props.info}
          online={props.online}
          service={props.service}
        />
      </>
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
  else if (at.cat === 'devices')
    page = (
      <DevicesSection
        devices={props.devices}
        now={props.now}
        onOpen={(id) => props.onGo({ cat: 'devices', device: id })}
      />
    );
  else if (at.cat === 'account')
    page = (
      <ServerSection
        info={props.info}
        onJoined={props.onJoined}
        onRefresh={props.onRefresh}
      />
    );
  else page = <AboutSection info={props.info} />;

  const onlineCount = props.devices.filter((d) => d.online).length;
  let group = 0;

  return (
    <>
      <aside
        className={`side snav${expanded ? ' open' : ''}`}
        aria-label="设置导航"
      >
        <div className="drag" />
        <button
          className="snav-back"
          aria-label="返回任务"
          title="返回任务（Esc）"
          onClick={props.onBack}
        >
          <Icon name="back" size={15} />
          <span className="lbl">返回任务</span>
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
            {categories.map((c) => {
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
                    {c.id === 'devices' && props.devices.length > 0 && (
                      <span className="snav-m lbl">{`${onlineCount} 台在线`}</span>
                    )}
                    <em className="snav-hint">{c.label}</em>
                  </button>
                </div>
              );
            })}
          </nav>
        )}
        <div className="snav-foot lbl">⌘, 打开设置 · Esc 返回</div>
      </aside>
      <main className="main">
        <div className="head">
          {crumb && (
            <button
              className="crumb"
              onClick={() => props.onGo(crumb.to)}
              aria-label={`返回${crumb.label}`}
            >
              <Icon name="back" size={15} />
              {crumb.label}
            </button>
          )}
          <span className="title">{title}</span>
          {sub && <span className="head-sub">{sub}</span>}
        </div>
        <div className="page">
          <div className="inner">{page}</div>
        </div>
      </main>
    </>
  );
}
