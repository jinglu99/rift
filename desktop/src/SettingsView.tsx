import { type FormEvent, useState } from 'react';
import { DevicesSection } from './Devices';
import { type ProjectRef, ProjectSettings, ProjectsSection } from './Projects';
import { joinLink } from './join';
import type { ServiceState } from './rift';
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
      <div className="gh">通用</div>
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

export function SettingsView(props: {
  info: Info | null;
  online: boolean;
  service: ServiceState;
  devices: Device[];
  now: Date;
  onJoined: (info: Info) => void;
  onRefresh: () => void;
  projects: Record<string, Project[] | undefined>;
  onProjects: (device: string) => Promise<Project[] | null>;
  // A project to open straight away, e.g. from the sidebar's project menu.
  initialProject?: ProjectRef | null;
  hidden: ReadonlySet<string>;
  onUnhide: (p: ProjectRef) => void;
  notify: boolean;
  onNotify: (on: boolean) => void;
}) {
  const [open, setOpen] = useState<ProjectRef | null>(
    props.initialProject ?? null,
  );
  const project = open
    ? props.projects[open.device]?.find((p) => p.path === open.path)
    : undefined;
  if (open && project)
    return (
      <main className="main">
        <div className="head">
          <span className="title">项目设置</span>
        </div>
        <div className="page">
          <div className="inner">
            <ProjectSettings
              key={`${open.device}:${open.path}`}
              project={project}
              device={open.device}
              deviceName={
                open.device
                  ? (props.devices.find((d) => d.info.device_id === open.device)
                      ?.info.name ?? open.device)
                  : (props.info?.name ?? '本机')
              }
              onProjects={props.onProjects}
              onBack={() => setOpen(null)}
            />
          </div>
        </div>
      </main>
    );
  return (
    <main className="main">
      <div className="head">
        <span className="title">设置</span>
      </div>
      <div className="page">
        <div className="inner">
          <GeneralSection notify={props.notify} onNotify={props.onNotify} />
          <ServerSection
            info={props.info}
            onJoined={props.onJoined}
            onRefresh={props.onRefresh}
          />
          <ServiceSection
            info={props.info}
            online={props.online}
            service={props.service}
          />
          <ProjectsSection
            info={props.info}
            devices={props.devices}
            projects={props.projects}
            onProjects={props.onProjects}
            onOpen={setOpen}
            hidden={props.hidden}
            onUnhide={props.onUnhide}
          />
          <DevicesSection devices={props.devices} now={props.now} />
        </div>
      </div>
    </main>
  );
}
