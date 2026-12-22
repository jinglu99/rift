import { useState } from 'react';
import { PageHead } from './PageHead';
import { categoryDesc } from './settingsnav';
import { sortDevices } from '../../shared/devices';
import { projectLabels } from '../../shared/projects';
import type {
  AgentKind,
  AgentStartupEnv,
  Device,
  Info,
  Project,
  ProjectGroup,
} from '../../shared/types';
import { ProjectAgentEnvSection } from './AgentEnv';
import { isWeb } from './platform';
import { FolderPicker } from './FolderPicker';
import { Icon } from './Icon';
import { Menu } from './Menu';
import { groupSetting } from './projectgroup';
import { ProjectIcon } from './ProjectIcon';
import { hiddenKey } from './hidden';

export type ProjectRef = { device: string; path: string };

const baseName = (path: string) =>
  path
    .replace(/[\\/]+$/, '')
    .split(/[\\/]/)
    .pop() || path;

// ProjectsSection lists projects by device, this one first; other online devices are reached through this riftd.
export function ProjectsSection(props: {
  info: Info | null;
  devices: Device[];
  projects: Record<string, Project[] | undefined>;
  onProjects: (device: string) => Promise<Project[] | null>;
  onOpen: (p: ProjectRef) => void;
  // Projects hidden from the sidebar on this desktop; each gets a button to show it again.
  hidden: ReadonlySet<string>;
  onUnhide: (p: ProjectRef) => void;
}) {
  const [error, setError] = useState('');
  const remote = sortDevices(props.devices).filter((d) => !d.local);
  const web = isWeb();
  const groups = [
    ...(web
      ? []
      : [
          {
            id: '',
            name: props.info?.name ?? '本机',
            online: true,
            mine: true,
          },
        ]),
    ...remote.map((d) => ({
      id: d.info.device_id,
      name: d.info.name,
      online: d.online,
      mine: !!d.mine,
    })),
  ];
  const [picking, setPicking] = useState<{ id: string; name: string } | null>(
    null,
  );
  const addAt = async (device: string, path: string) => {
    const r = await window.rift.addWorkdirAt(device, path);
    if (!r.ok) return r.error;
    setPicking(null);
    await props.onProjects(device);
    return '';
  };

  const add = async () => {
    const r = await window.rift.addWorkdir();
    if (!r) return;
    if (!r.ok) {
      setError(r.error);
      return;
    }
    setError('');
    await props.onProjects('');
  };

  return (
    <section aria-label="项目">
      <PageHead title="项目" desc={categoryDesc('projects', web)}>
        {!web && (
          <button className="btn secondary" onClick={() => void add()}>
            <Icon name="plus" size={14} />
            添加项目…
          </button>
        )}
      </PageHead>
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
      {groups.map((g) => {
        const list = g.online ? (props.projects[g.id] ?? []) : [];
        const labels = projectLabels(list);
        return (
          <div
            key={g.id || 'local'}
            role="group"
            aria-label={`${g.name} 的项目`}
          >
            <div className="gh-sub">
              <Icon name={g.id ? 'server' : 'laptop'} size={14} />
              {g.name}
              {!g.id && <span className="meta">本机</span>}
              {!g.online && <span className="meta">离线</span>}
            </div>
            <div className="grp">
              {!g.online && (
                <div className="gr meta">设备上线后才能看到它的项目</div>
              )}
              {g.online && list.length === 0 && (
                <div className="gr meta">
                  {g.id ? '这台设备还没有项目' : '还没有项目'}
                </div>
              )}
              {[...list]
                .sort((a, b) => a.name.localeCompare(b.name))
                .map((p) => {
                  const row = (
                    <>
                      <ProjectIcon name={p.name} size={22} />
                      <span>{labels.get(p.path)}</span>
                      <span className="path grow">{p.path}</span>
                      <Icon name="chevron" size={12} />
                    </>
                  );
                  const open = () =>
                    props.onOpen({ device: g.id, path: p.path });
                  if (!props.hidden.has(hiddenKey(g.id, p.path)))
                    return (
                      <button
                        key={p.path}
                        className="gr prow"
                        title={p.path}
                        onClick={open}
                      >
                        {row}
                      </button>
                    );
                  return (
                    <div key={p.path} className="gr">
                      <button
                        className="prow prow-in"
                        title={p.path}
                        onClick={open}
                      >
                        {row}
                      </button>
                      <span className="meta">已从左侧栏隐藏</span>
                      <button
                        className="btn ghost"
                        aria-label={`取消隐藏 ${labels.get(p.path)}`}
                        onClick={() =>
                          props.onUnhide({ device: g.id, path: p.path })
                        }
                      >
                        取消隐藏
                      </button>
                    </div>
                  );
                })}
              {g.id && g.online && g.mine && (
                <button
                  className="gr prow"
                  aria-label={`在 ${g.name} 上添加项目`}
                  onClick={() => setPicking({ id: g.id, name: g.name })}
                >
                  <Icon name="plus" size={14} />
                  <span className="grow">添加项目…</span>
                </button>
              )}
            </div>
          </div>
        );
      })}
      <div className="gh-note">
        添加、移除项目和修改名称、初始化脚本，都可以在这里给任意一台自己的设备做。移除只取消登记，不删除那台设备上的文件。
      </div>
      {picking && (
        <FolderPicker
          device={picking.id}
          deviceName={picking.name}
          onPick={(path) => addAt(picking.id, path)}
          onCancel={() => setPicking(null)}
        />
      )}
    </section>
  );
}

export function ProjectSettings(props: {
  project: Project;
  device: string;
  deviceName?: string;
  // Every device's projects, their order and this device's own id, for choosing who lists show this one with.
  projects: Record<string, Project[] | undefined>;
  order: string[];
  self: string;
  nameOf: (device: string) => string;
  onProjects: (device: string) => Promise<Project[] | null>;
  onBack: () => void;
  onOpenDevice?: () => void;
}) {
  const { project, device } = props;
  const local = device === '';
  const [name, setName] = useState(project.default_name ? '' : project.name);
  const [script, setScript] = useState(project.init_script ?? '');
  const [agentEnv, setAgentEnv] = useState<
    Partial<Record<AgentKind, AgentStartupEnv>>
  >(project.agent_startup_env ?? {});
  // The group picked here and not saved yet.
  const [group, setGroup] = useState<ProjectGroup>();
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [saved, setSaved] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const grouping = groupSetting({
    project,
    device,
    group: group ?? project.group ?? { mode: 'auto' },
    projects: props.projects,
    order: props.order,
    self: props.self,
    deviceName: props.nameOf,
    onPick: (g) => {
      setGroup(g);
      setSaved(false);
    },
  });
  const fallback = baseName(project.path);
  const shown = name.trim() || fallback;

  const save = async (nextName: string) => {
    setBusy(true);
    setError('');
    setSaved(false);
    const r = await window.rift.updateProject(device, {
      path: project.path,
      name: nextName.trim() ? nextName : '',
      init_script: script,
      agent_startup_env: agentEnv,
      ...(group ? { group } : {}),
    });
    setBusy(false);
    if (!r.ok) {
      setError(r.error);
      return;
    }
    setName(r.data.default_name ? '' : r.data.name);
    setAgentEnv(r.data.agent_startup_env ?? {});
    setSaved(true);
    await props.onProjects(device);
    setGroup(undefined);
  };

  const remove = async () => {
    setBusy(true);
    const r = await window.rift.removeWorkdir(props.device, project.path);
    setBusy(false);
    if (!r.ok) {
      setError(r.error);
      return;
    }
    await props.onProjects(props.device);
    props.onBack();
  };

  return (
    <section aria-label="项目设置">
      <div className="grp">
        <div className="gr stack">
          <div className="pfield">
            <label htmlFor="project-name">名称</label>
            <div className="row">
              <ProjectIcon name={shown} size={28} />
              <input
                id="project-name"
                className="inp"
                value={name}
                placeholder={fallback}
                maxLength={40}
                onChange={(e) => {
                  setName(e.target.value);
                  setSaved(false);
                }}
              />
              {name !== '' && (
                <button
                  className="btn ghost"
                  disabled={busy}
                  onClick={() => {
                    setName('');
                    void save('');
                  }}
                >
                  恢复默认
                </button>
              )}
            </div>
          </div>
          <div className="pfield">
            <label>路径</label>
            <div className="row">
              <span className="mono grow" aria-label="项目路径">
                {project.path}
              </span>
              {local && (
                <button
                  className="btn ghost"
                  onClick={() => void window.rift.showInFolder(project.path)}
                >
                  在访达中显示
                </button>
              )}
            </div>
          </div>
          <div className="pfield">
            <label id="project-group-label" htmlFor="project-group">
              在列表里和谁合成一组
            </label>
            <div className="meta">
              {project.group
                ? grouping.hint
                : '这台设备的 Rift 版本太旧，更新后才能改。'}
            </div>
            <button
              id="project-group"
              className="inp drop"
              aria-labelledby="project-group-label project-group"
              aria-haspopup="menu"
              aria-expanded={menu !== null}
              disabled={!project.group}
              // Keeps the outside-click handler from closing the menu just before this click toggles it.
              onMouseDown={(e) => e.stopPropagation()}
              onClick={(e) => {
                const r = e.currentTarget.getBoundingClientRect();
                setMenu(menu ? null : { x: r.left, y: r.bottom + 4 });
              }}
            >
              <span>{grouping.label}</span>
              <Icon name="down" size={13} />
            </button>
            {menu && (
              <Menu
                x={menu.x}
                y={menu.y}
                label="在列表里和谁合成一组"
                items={grouping.menu}
                onClose={() => setMenu(null)}
              />
            )}
          </div>
          <div className="pfield">
            <label htmlFor="project-script">初始化脚本</label>
            <textarea
              id="project-script"
              className="inp mono"
              value={script}
              spellCheck={false}
              placeholder="npm install"
              onChange={(e) => {
                setScript(e.target.value);
                setSaved(false);
              }}
            />
            <div className="meta">
              每个新任务开始前在项目目录里运行，比如安装依赖、拉最新代码。
            </div>
          </div>
          <div className="aenv-sep" />
          <ProjectAgentEnvSection
            device={device}
            deviceName={props.deviceName || (local ? '本机' : device)}
            projectPath={project.path}
            value={agentEnv}
            onChange={(next) => {
              setAgentEnv(next);
              setSaved(false);
            }}
            onOpenDevice={props.onOpenDevice}
          />
          {error && (
            <div className="form-err" role="alert">
              {error}
            </div>
          )}
          <div className="row" style={{ display: 'flex', gap: 8 }}>
            <button
              className="btn primary"
              disabled={busy}
              onClick={() => void save(name)}
            >
              保存
            </button>
            {saved && <span className="meta">已保存</span>}
          </div>
        </div>
      </div>
      <div className="grp" style={{ marginTop: 16 }}>
        <div className="gr">
          {confirming ? (
            <>
              <span className="grow meta">
                移除后 Agent 不能再访问这个目录，已有的任务不会删除。
              </span>
              <button
                className="btn ghost"
                onClick={() => setConfirming(false)}
              >
                取消
              </button>
              <button
                className="btn danger"
                disabled={busy}
                onClick={() => void remove()}
              >
                确定移除
              </button>
            </>
          ) : (
            <button
              className="btn ghost danger"
              onClick={() => setConfirming(true)}
            >
              移除项目
            </button>
          )}
        </div>
      </div>
    </section>
  );
}
